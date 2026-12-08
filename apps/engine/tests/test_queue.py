from __future__ import annotations

import threading
import uuid
from datetime import timedelta

import psycopg
from psycopg.types.json import Jsonb

from cvops_engine import queue


def enqueue(conn: psycopg.Connection, kind: str = "export", max_attempts: int = 3) -> uuid.UUID:
    task_id = uuid.uuid4()
    conn.execute(
        "INSERT INTO tasks (id, kind, payload, max_attempts) VALUES (%s, %s, %s, %s)",
        (task_id, kind, Jsonb({"n": 1}), max_attempts),
    )
    return task_id


def row(conn: psycopg.Connection, task_id: uuid.UUID) -> dict:
    cur = conn.cursor(row_factory=psycopg.rows.dict_row)
    return cur.execute(
        "SELECT *, run_after > now() AS delayed FROM tasks WHERE id = %s", (task_id,)
    ).fetchone()


def test_backoff_doubles_and_is_capped() -> None:
    base = timedelta(seconds=10)
    assert [queue.backoff(n, base).total_seconds() for n in (1, 2, 3)] == [10, 20, 40]
    assert queue.backoff(30, base) == queue.MAX_BACKOFF


def test_claim_takes_oldest_and_locks_it(conn: psycopg.Connection) -> None:
    first, second = enqueue(conn), enqueue(conn)

    task = queue.claim(conn, "w1")

    assert task is not None and task.id == first
    assert task.attempts == 1 and task.payload == {"n": 1}
    r = row(conn, first)
    assert r["status"] == "running" and r["locked_by"] == "w1" and r["locked_at"] is not None
    assert row(conn, second)["status"] == "queued"


def test_claim_skips_tasks_scheduled_later(conn: psycopg.Connection) -> None:
    task_id = enqueue(conn)
    conn.execute("UPDATE tasks SET run_after = now() + interval '1 hour' WHERE id = %s", (task_id,))

    assert queue.claim(conn, "w1") is None


def test_concurrent_claims_never_share_a_task(database_url: str) -> None:
    total, workers = 200, 8
    with psycopg.connect(database_url, autocommit=True) as setup:
        ids = {enqueue(setup) for _ in range(total)}

    claimed: list[uuid.UUID] = []
    lock = threading.Lock()
    start = threading.Barrier(workers)

    def work(n: int) -> None:
        with psycopg.connect(database_url, autocommit=True) as c:
            start.wait()
            while (task := queue.claim(c, f"w{n}")) is not None:
                with lock:
                    claimed.append(task.id)

    threads = [threading.Thread(target=work, args=(n,)) for n in range(workers)]
    for t in threads:
        t.start()
    for t in threads:
        t.join(timeout=30)

    assert len(claimed) == total
    assert set(claimed) == ids


def test_complete_stores_result_and_notifies(conn: psycopg.Connection, database_url: str) -> None:
    task_id = enqueue(conn)
    task = queue.claim(conn, "w1")

    with psycopg.connect(database_url, autocommit=True) as listener:
        listener.execute("LISTEN tasks_done")
        assert queue.complete(conn, task, "w1", {"artifact_id": "a1"})
        notes = list(listener.notifies(timeout=2, stop_after=1))

    assert [n.payload for n in notes] == [str(task_id)]
    r = row(conn, task_id)
    assert r["status"] == "done" and r["result"] == {"artifact_id": "a1"}
    assert r["locked_by"] is None


def test_fail_requeues_with_backoff_until_attempts_run_out(conn: psycopg.Connection) -> None:
    task_id = enqueue(conn, max_attempts=2)

    task = queue.claim(conn, "w1")
    assert queue.fail(conn, task, "w1", "boom") == "queued"
    r = row(conn, task_id)
    assert r["error"] == "boom" and r["delayed"] and r["locked_by"] is None
    assert queue.claim(conn, "w1") is None  # still backing off

    conn.execute("UPDATE tasks SET run_after = now() WHERE id = %s", (task_id,))
    task = queue.claim(conn, "w1")
    assert task.attempts == 2
    assert queue.fail(conn, task, "w1", "boom again") == "failed"
    assert row(conn, task_id)["status"] == "failed"


def test_fail_without_retry_is_final(conn: psycopg.Connection) -> None:
    task_id = enqueue(conn)
    task = queue.claim(conn, "w1")

    assert queue.fail(conn, task, "w1", "unknown kind", retry=False) == "failed"
    assert row(conn, task_id)["attempts"] == 1


def test_stale_worker_cannot_finish_a_reclaimed_task(conn: psycopg.Connection) -> None:
    task_id = enqueue(conn)
    stale = queue.claim(conn, "w1")
    conn.execute("UPDATE tasks SET locked_at = now() - interval '1 hour' WHERE id = %s", (task_id,))
    assert queue.reap(conn) == 1
    fresh = queue.claim(conn, "w2")

    assert not queue.complete(conn, stale, "w1", {})
    assert queue.fail(conn, stale, "w1", "late") is None
    assert queue.complete(conn, fresh, "w2", {})
    assert row(conn, task_id)["status"] == "done"


def test_reap_requeues_expired_locks_and_fails_exhausted_tasks(conn: psycopg.Connection) -> None:
    expired, exhausted, fresh = enqueue(conn), enqueue(conn, max_attempts=1), enqueue(conn)
    for _ in range(3):
        queue.claim(conn, "w1")
    conn.execute(
        "UPDATE tasks SET locked_at = now() - interval '10 minutes' WHERE id = ANY(%s)",
        ([expired, exhausted],),
    )

    assert queue.reap(conn) == 2

    assert row(conn, expired)["status"] == "queued"
    assert row(conn, exhausted)["status"] == "failed"
    assert row(conn, fresh)["status"] == "running"


def test_reap_uses_the_kind_timeout(conn: psycopg.Connection) -> None:
    translate = enqueue(conn, kind="translate")
    queue.claim(conn, "w1")
    conn.execute(
        "UPDATE tasks SET locked_at = now() - interval '20 minutes' WHERE id = %s", (translate,)
    )

    assert queue.reap(conn) == 0  # translate allows 30 minutes


def test_purge_deletes_only_old_finished_tasks(conn: psycopg.Connection) -> None:
    old_done, old_queued, new_done = enqueue(conn), enqueue(conn), enqueue(conn)
    conn.execute("UPDATE tasks SET status = 'done' WHERE id = ANY(%s)", ([old_done, new_done],))
    conn.execute(
        "UPDATE tasks SET updated_at = now() - interval '31 days' WHERE id = ANY(%s)",
        ([old_done, old_queued],),
    )

    assert queue.purge(conn) == 1
    remaining = {r[0] for r in conn.execute("SELECT id FROM tasks").fetchall()}
    assert remaining == {old_queued, new_done}
