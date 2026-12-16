"""PostgreSQL task queue: claim, finish, retry and reap (ADR-003).

The API inserts tasks and notifies ``tasks_new``. Workers claim one task at a time with
``FOR UPDATE SKIP LOCKED`` so concurrent workers never get the same row. Finishing a task
notifies ``tasks_done`` with its id, in the same transaction as the status change.

Finish/fail statements only touch a row still ``running`` under the caller's worker id:
a worker whose lock was reaped (and the task claimed again) cannot overwrite the new run.

Connections passed in must be in autocommit mode; functions that write more than one
statement open their own transaction.
"""

from __future__ import annotations

import uuid
from dataclasses import dataclass
from datetime import timedelta
from typing import Any

import psycopg
from psycopg.types.json import Jsonb

DONE_CHANNEL = "tasks_done"
RETENTION = timedelta(days=30)
MAX_BACKOFF = timedelta(hours=1)
MAX_ERROR_CHARS = 2000


@dataclass(frozen=True)
class KindPolicy:
    """Per-kind lock timeout (reaper) and base retry delay (doubles per attempt)."""

    timeout: timedelta
    backoff: timedelta


POLICIES: dict[str, KindPolicy] = {
    "export": KindPolicy(timeout=timedelta(minutes=2), backoff=timedelta(seconds=10)),
    # Language models on CPU can take minutes per CV; the lock must outlive a slow run.
    "translate": KindPolicy(timeout=timedelta(minutes=30), backoff=timedelta(seconds=30)),
    "import": KindPolicy(timeout=timedelta(minutes=10), backoff=timedelta(seconds=30)),
    "tailor": KindPolicy(timeout=timedelta(minutes=10), backoff=timedelta(seconds=30)),
}


@dataclass(frozen=True)
class Task:
    id: uuid.UUID
    user_id: uuid.UUID | None
    kind: str
    payload: dict[str, Any]
    attempts: int
    max_attempts: int


def backoff(attempts: int, base: timedelta) -> timedelta:
    """Delay before the next run after ``attempts`` failed runs: base, 2·base, 4·base, …"""
    return min(base * 2 ** max(attempts - 1, 0), MAX_BACKOFF)


def claim(conn: psycopg.Connection, worker_id: str) -> Task | None:
    """Lock the oldest runnable task for ``worker_id``, or return None if there is none."""
    row = conn.execute(
        """
        UPDATE tasks
        SET status = 'running', locked_at = now(), locked_by = %(worker)s,
            attempts = attempts + 1, updated_at = now()
        WHERE id = (
            SELECT id FROM tasks
            WHERE status = 'queued' AND run_after <= now()
            ORDER BY created_at
            FOR UPDATE SKIP LOCKED
            LIMIT 1
        )
        RETURNING id, user_id, kind, payload, attempts, max_attempts
        """,
        {"worker": worker_id},
    ).fetchone()
    return Task(*row) if row else None


def complete(
    conn: psycopg.Connection, task: Task, worker_id: str, result: dict[str, Any] | None
) -> bool:
    """Mark ``task`` done. Returns False if this worker no longer holds it."""
    with conn.transaction():
        row = conn.execute(
            """
            UPDATE tasks
            SET status = 'done', result = %(result)s, error = NULL,
                locked_at = NULL, locked_by = NULL, updated_at = now()
            WHERE id = %(id)s AND status = 'running' AND locked_by = %(worker)s
            RETURNING id
            """,
            {"id": task.id, "worker": worker_id, "result": Jsonb(result or {})},
        ).fetchone()
        if row:
            _notify_done(conn, task.id)
    return row is not None


def fail(
    conn: psycopg.Connection, task: Task, worker_id: str, error: str, *, retry: bool = True
) -> str | None:
    """Record a failed run. The task is queued again with backoff while it has attempts
    left and ``retry`` is set; otherwise it becomes ``failed``. Returns the new status, or
    None if this worker no longer holds the task."""
    retrying = retry and task.attempts < task.max_attempts
    delay = backoff(task.attempts, _policy(task.kind).backoff)
    with conn.transaction():
        row = conn.execute(
            """
            UPDATE tasks
            SET status = %(status)s, error = %(error)s,
                run_after = now() + %(delay)s,
                locked_at = NULL, locked_by = NULL, updated_at = now()
            WHERE id = %(id)s AND status = 'running' AND locked_by = %(worker)s
            RETURNING status
            """,
            {
                "id": task.id,
                "worker": worker_id,
                "status": "queued" if retrying else "failed",
                "error": error[:MAX_ERROR_CHARS],
                "delay": delay if retrying else timedelta(0),
            },
        ).fetchone()
        if row is None:
            return None
        if row[0] == "failed":
            _notify_done(conn, task.id)
    return row[0]


def reap(conn: psycopg.Connection) -> int:
    """Requeue ``running`` tasks whose lock outlived their kind's timeout (the worker died
    or hung). Tasks with no attempts left become ``failed``. Returns how many were reaped."""
    kinds = list(POLICIES)
    timeouts = [POLICIES[k].timeout for k in kinds]
    with conn.transaction():
        rows = conn.execute(
            """
            UPDATE tasks t
            SET status = CASE WHEN t.attempts >= t.max_attempts THEN 'failed' ELSE 'queued' END,
                error = 'worker lock timed out', run_after = now(),
                locked_at = NULL, locked_by = NULL, updated_at = now()
            FROM unnest(%(kinds)s::text[], %(timeouts)s::interval[]) AS p(kind, timeout)
            WHERE t.kind = p.kind AND t.status = 'running' AND t.locked_at < now() - p.timeout
            RETURNING t.id, t.status
            """,
            {"kinds": kinds, "timeouts": timeouts},
        ).fetchall()
        for task_id, status in rows:
            if status == "failed":
                _notify_done(conn, task_id)
    return len(rows)


def purge(conn: psycopg.Connection, older_than: timedelta = RETENTION) -> int:
    """Delete finished tasks last updated more than ``older_than`` ago."""
    cur = conn.execute(
        """
        DELETE FROM tasks
        WHERE status IN ('done', 'failed') AND updated_at < now() - %(age)s
        """,
        {"age": older_than},
    )
    return cur.rowcount


def _policy(kind: str) -> KindPolicy:
    return POLICIES.get(kind, POLICIES["export"])


def _notify_done(conn: psycopg.Connection, task_id: uuid.UUID) -> None:
    conn.execute("SELECT pg_notify(%s, %s)", (DONE_CHANNEL, str(task_id)))
