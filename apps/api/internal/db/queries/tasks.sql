-- Task queue queries (ADR-003). Claiming, retries and reaping live in engine-worker.

-- name: CreateTask :one
INSERT INTO tasks (id, user_id, kind, payload, max_attempts)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: NotifyTaskQueued :exec
SELECT pg_notify('tasks_new', @task_id::text);
