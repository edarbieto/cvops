"""engine-worker: runs queued tasks with one handler per task kind (ADR-003).

Threads:
* ``concurrency`` worker threads, each with its own connection, drain the queue and then
  sleep until woken or until ``poll_interval`` passes (safety net for missed NOTIFYs).
* one listener thread holds ``LISTEN tasks_new``, wakes the workers on every notification
  and runs maintenance (reap expired locks, purge old tasks) every ``maintenance_interval``.

A handler gets the worker's connection (autocommit) and the task, and returns the task
result (stored as JSON) or raises. ``PermanentError`` fails the task at once; any other
exception is retried with backoff until attempts run out. ``maintenance`` callables run
with the reaper (e.g. expired artifact cleanup).
"""

from __future__ import annotations

import logging
import os
import socket
import threading
import time
from collections.abc import Callable
from typing import Any

import psycopg

from cvops_engine import queue
from cvops_engine.queue import Task

logger = logging.getLogger(__name__)

Handler = Callable[[psycopg.Connection, Task], dict[str, Any] | None]
Maintenance = Callable[[psycopg.Connection], None]

NEW_CHANNEL = "tasks_new"
RECONNECT_DELAY = 5.0


class PermanentError(Exception):
    """A failure that retrying cannot fix (bad payload, unsupported input)."""


def process(
    conn: psycopg.Connection, task: Task, worker_id: str, handlers: dict[str, Handler]
) -> None:
    """Run one claimed task and record its outcome."""
    handler = handlers.get(task.kind)
    if handler is None:
        queue.fail(conn, task, worker_id, f"no handler for task kind {task.kind!r}", retry=False)
        logger.error("task %s: no handler for kind %s", task.id, task.kind)
        return
    try:
        result = handler(conn, task)
    except PermanentError as exc:
        queue.fail(conn, task, worker_id, str(exc), retry=False)
        logger.warning("task %s (%s) failed permanently: %s", task.id, task.kind, exc)
    except Exception as exc:
        status = queue.fail(conn, task, worker_id, f"{type(exc).__name__}: {exc}")
        logger.exception("task %s (%s) failed, now %s", task.id, task.kind, status)
    else:
        if not queue.complete(conn, task, worker_id, result):
            logger.warning("task %s finished after its lock was reaped; result dropped", task.id)


def run_once(conn: psycopg.Connection, worker_id: str, handlers: dict[str, Handler]) -> bool:
    """Claim and process one task. Returns False when the queue had nothing runnable."""
    task = queue.claim(conn, worker_id)
    if task is None:
        return False
    process(conn, task, worker_id, handlers)
    return True


class Worker:
    def __init__(
        self,
        database_url: str,
        handlers: dict[str, Handler],
        *,
        maintenance: list[Maintenance] | None = None,
        concurrency: int = 2,
        poll_interval: float = 5.0,
        maintenance_interval: float = 60.0,
    ) -> None:
        if concurrency < 1:
            raise ValueError("concurrency must be at least 1")
        self.database_url = database_url
        self.handlers = handlers
        self.maintenance = maintenance or []
        self.concurrency = concurrency
        self.poll_interval = poll_interval
        self.maintenance_interval = maintenance_interval
        self._stop = threading.Event()
        self._wake = threading.Event()
        self._threads: list[threading.Thread] = []
        self._id = f"{socket.gethostname()}:{os.getpid()}"

    def start(self) -> None:
        self._threads = [threading.Thread(target=self._listen, name="listener", daemon=True)]
        self._threads += [
            threading.Thread(target=self._work, args=(f"{self._id}:{n}",), name=f"worker-{n}")
            for n in range(self.concurrency)
        ]
        for t in self._threads:
            t.start()
        logger.info("worker %s started with %d threads", self._id, self.concurrency)

    def request_stop(self) -> None:
        """Ask threads to stop after their current task; safe to call from a signal handler."""
        self._stop.set()
        self._wake.set()

    def stop(self, timeout: float | None = None) -> None:
        """Request a stop and wait for the threads."""
        self.request_stop()
        for t in self._threads:
            t.join(timeout)

    def wait(self) -> None:
        for t in self._threads:
            t.join()

    def _connect(self) -> psycopg.Connection:
        return psycopg.connect(self.database_url, autocommit=True)

    def _work(self, worker_id: str) -> None:
        while not self._stop.is_set():
            try:
                with self._connect() as conn:
                    while not self._stop.is_set():
                        # Clear before draining: a NOTIFY during the drain sets it again.
                        self._wake.clear()
                        while not self._stop.is_set() and run_once(conn, worker_id, self.handlers):
                            pass
                        self._wake.wait(self.poll_interval)
            except psycopg.Error as exc:
                # Connection loss, or the schema is not migrated yet: retry after a pause.
                logger.warning("%s: database error: %s", worker_id, exc)
                self._stop.wait(RECONNECT_DELAY)

    def _listen(self) -> None:
        next_maintenance = 0.0
        while not self._stop.is_set():
            try:
                with self._connect() as conn:
                    conn.execute(f"LISTEN {NEW_CHANNEL}")
                    self._wake.set()  # catch up on anything queued while disconnected
                    while not self._stop.is_set():
                        for _ in conn.notifies(timeout=1.0, stop_after=1):
                            self._wake.set()
                        if time.monotonic() >= next_maintenance:
                            self._maintain(conn)
                            next_maintenance = time.monotonic() + self.maintenance_interval
            except psycopg.Error as exc:
                logger.warning("listener: database error: %s", exc)
                self._stop.wait(RECONNECT_DELAY)

    def _maintain(self, conn: psycopg.Connection) -> None:
        reaped = queue.reap(conn)
        purged = queue.purge(conn)
        if reaped:
            self._wake.set()
            logger.warning("requeued or failed %d tasks with expired locks", reaped)
        if purged:
            logger.info("purged %d finished tasks", purged)
        for job in self.maintenance:
            try:
                job(conn)
            except psycopg.Error:
                raise
            except Exception:
                logger.exception("maintenance job %s failed", getattr(job, "__name__", job))
