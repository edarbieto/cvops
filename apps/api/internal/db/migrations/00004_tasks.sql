-- +goose Up
-- Background work queue (ADR-003). The API enqueues; engine-worker claims with
-- FOR UPDATE SKIP LOCKED and is woken by NOTIFY tasks_new.
CREATE TABLE tasks (
    id           uuid        PRIMARY KEY,
    user_id      uuid        REFERENCES users (id) ON DELETE CASCADE,
    kind         text        NOT NULL CHECK (kind IN ('export', 'translate')),
    payload      jsonb       NOT NULL,
    status       text        NOT NULL DEFAULT 'queued'
                             CHECK (status IN ('queued', 'running', 'done', 'failed')),
    attempts     int         NOT NULL DEFAULT 0,
    max_attempts int         NOT NULL DEFAULT 3 CHECK (max_attempts > 0),
    run_after    timestamptz NOT NULL DEFAULT now(),
    locked_at    timestamptz,
    locked_by    text,
    result       jsonb,
    error        text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tasks_queued_idx ON tasks (created_at) WHERE status = 'queued';
CREATE INDEX tasks_running_idx ON tasks (locked_at) WHERE status = 'running';
CREATE INDEX tasks_user_id_created_at_idx ON tasks (user_id, created_at);

-- +goose Down
DROP TABLE tasks;
