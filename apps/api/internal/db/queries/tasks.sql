-- Task queue queries (ADR-003). Claiming, retries and reaping live in engine-worker.

-- name: CreateTask :one
INSERT INTO tasks (id, user_id, kind, payload, max_attempts)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: NotifyTaskQueued :exec
SELECT pg_notify('tasks_new', @task_id::text);

-- name: CreateDoneTask :one
-- Records an export served from cache, so the user is granted the artifact like any
-- export they ran (artifact access goes through the user's tasks).
INSERT INTO tasks (id, user_id, kind, payload, status, result)
VALUES ($1, $2, $3, $4, 'done', $5)
RETURNING *;

-- name: GetUserTask :one
SELECT * FROM tasks WHERE id = $1 AND user_id = $2;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = $1;

-- name: CountActiveUserTasksOfKind :one
SELECT count(*)::int FROM tasks
WHERE user_id = @user_id::uuid AND kind = @kind AND status IN ('queued', 'running');

-- name: CountActiveUserTasks :one
-- Tasks of this user still queued or running.
SELECT count(*)::int FROM tasks WHERE user_id = @user_id::uuid AND status IN ('queued', 'running');
