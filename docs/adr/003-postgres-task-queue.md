# ADR-003: PostgreSQL as the task queue

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

Exports (PDF, PNG, Typst, Markdown, HTML) and translations must run outside the request
path: the API answers "accepted" immediately and the client is notified when the result
is ready. Expected volume is a few tasks per minute at ~1000 users. What carries the tasks?

### Decision drivers

- Fewest containers for self-hosters
- Transactional consistency (create version + enqueue translations atomically)
- Producers in Go, consumers in Python
- Low latency notification to the client

## Considered Options

| Option | Description |
|--------|-------------|
| A | `tasks` table claimed with `SELECT … FOR UPDATE SKIP LOCKED`, woken by `LISTEN/NOTIFY` |
| B | Redis (lists/streams) |
| C | RabbitMQ |

## Decision Outcome

Chosen option: **A**, because it adds zero infrastructure and lets the API enqueue tasks
in the same transaction that writes the data they depend on.

Mechanics:
- API inserts into `tasks` (status `queued`) and runs `NOTIFY tasks_new` in the same tx.
- Workers `LISTEN tasks_new` and also poll every 5 s as a safety net; claim with
  `UPDATE tasks SET status='running', locked_at=now(), locked_by=$worker, attempts=attempts+1
   WHERE id = (SELECT id FROM tasks WHERE status='queued' AND run_after <= now()
   ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING *`.
- On finish the worker updates the row and `NOTIFY tasks_done, '<task_id>'`; the API's
  single listener fans out to SSE subscribers.
- Retries: exponential backoff via `run_after`, `max_attempts` per kind; a reaper requeues
  `running` tasks whose `locked_at` is older than the kind's timeout.
- Retention: finished tasks older than 30 days are deleted by a periodic job.

### Implementation notes (M3)

- Enqueue: `apps/api/internal/tasks`. `NOTIFY tasks_new` carries the task id; workers
  only use it as a wake-up signal. `max_attempts` per kind is set by the API (3 for both).
- Worker: `apps/engine/src/cvops_engine/queue.py` and `worker.py`, started with
  `cvops-engine worker`. `WORKER_CONCURRENCY` threads (default 2), each with its own
  connection; one listener thread holds `LISTEN tasks_new` and runs the reaper and the
  retention purge every minute.
- Per-kind policy in the worker: export lock timeout 2 min, retry backoff 10 s doubling;
  translate 30 min (language models on CPU are slow) and 30 s. Backoff is capped at 1 h.
- Finishing or failing a task only updates a row still `running` under the same
  `locked_by`, so a worker whose lock was reaped cannot overwrite the next run.
- `tasks_done` is notified when a task reaches `done` or `failed` (not on a retry).
- A handler raising `PermanentError`, or a kind with no handler, fails the task without
  retrying.

### Positive consequences

- One datastore to back up; task history is queryable SQL.
- Atomic enqueue avoids "version saved but translation never queued".

### Negative consequences

- Polling + NOTIFY is less efficient than a broker at high throughput (irrelevant at target scale).
- Hand-written queue semantics (claim, retry, reap) need tests.

### Revisit trigger

Sustained > 50 tasks/s, or need for fan-out/pub-sub patterns beyond task processing.
Next step would be Redis, not RabbitMQ.

## Pros and Cons of the Options

### A — PostgreSQL

- Good, because no new service and transactional enqueue.
- Bad, because queue logic is ours to maintain.

### B — Redis

- Good, because simple and fast; could also hold sessions/rate limits.
- Bad, because one more stateful service and no transaction with Postgres writes.

### C — RabbitMQ

- Good, because full-featured routing, acks, DLQs.
- Bad, because heaviest to operate; features unused at this scale.

## Links

- [db-schema.md — tasks](../contracts/db-schema.md#tasks)
