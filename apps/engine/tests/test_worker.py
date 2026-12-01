from __future__ import annotations

import threading
import time
import uuid

import psycopg
from psycopg.types.json import Jsonb

from cvops_engine import worker
from cvops_engine.queue import Task


def enqueue(conn: psycopg.Connection, kind: str = "export") -> uuid.UUID:
    task_id = uuid.uuid4()
    with conn.transaction():
        conn.execute(
            "INSERT INTO tasks (id, kind, payload) VALUES (%s, %s, %s)",
            (task_id, kind, Jsonb({"format": "pdf"})),
        )
        conn.execute("SELECT pg_notify('tasks_new', %s)", (str(task_id),))
    return task_id


def status(conn: psycopg.Connection, task_id: uuid.UUID) -> tuple[str, str | None]:
    return conn.execute("SELECT status, error FROM tasks WHERE id = %s", (task_id,)).fetchone()


def test_run_once_completes_task_with_handler_result(conn: psycopg.Connection) -> None:
    task_id = enqueue(conn)
    seen: list[Task] = []

    def handler(conn: psycopg.Connection, task: Task) -> dict:
        seen.append(task)
        return {"artifact_id": "a1"}

    assert worker.run_once(conn, "w1", {"export": handler})
    assert not worker.run_once(conn, "w1", {"export": handler})

    assert [t.payload for t in seen] == [{"format": "pdf"}]
    assert status(conn, task_id) == ("done", None)


def test_handler_exception_is_retried(conn: psycopg.Connection) -> None:
    task_id = enqueue(conn)

    def handler(conn: psycopg.Connection, task: Task) -> dict:
        raise RuntimeError("engine crashed")

    worker.run_once(conn, "w1", {"export": handler})

    assert status(conn, task_id) == ("queued", "RuntimeError: engine crashed")


def test_permanent_error_and_unknown_kind_fail_at_once(conn: psycopg.Connection) -> None:
    bad_payload, no_handler = enqueue(conn), enqueue(conn, kind="translate")

    def handler(conn: psycopg.Connection, task: Task) -> dict:
        raise worker.PermanentError("unsupported format")

    worker.run_once(conn, "w1", {"export": handler})
    worker.run_once(conn, "w1", {"export": handler})

    assert status(conn, bad_payload) == ("failed", "unsupported format")
    assert status(conn, no_handler) == ("failed", "no handler for task kind 'translate'")


def test_worker_is_woken_by_notify(conn: psycopg.Connection, database_url: str) -> None:
    done = threading.Event()

    def handler(conn: psycopg.Connection, task: Task) -> dict:
        done.set()
        return {}

    # A long poll interval: only the NOTIFY can wake the worker in time.
    w = worker.Worker(database_url, {"export": handler}, concurrency=2, poll_interval=60)
    w.start()
    try:
        time.sleep(0.5)  # let threads drain the empty queue and start waiting
        task_id = enqueue(conn)
        assert done.wait(5), "worker did not pick up the task"
        deadline = time.monotonic() + 5
        while status(conn, task_id)[0] != "done" and time.monotonic() < deadline:
            time.sleep(0.05)
        assert status(conn, task_id) == ("done", None)
    finally:
        w.stop(timeout=10)
    assert not any(t.is_alive() for t in w._threads)


def test_cli_worker_requires_database_url(monkeypatch) -> None:
    import pytest

    from cvops_engine import cli

    monkeypatch.delenv("DATABASE_URL", raising=False)
    with pytest.raises(SystemExit, match="DATABASE_URL is required"):
        cli.main(["worker"])
