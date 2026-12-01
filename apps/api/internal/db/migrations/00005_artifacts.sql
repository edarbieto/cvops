-- +goose Up
-- Exported files, written by engine-worker under ARTIFACTS_DIR and served by the API.
-- Content-addressed: one row per (YAML hash, format, engine version), shared by every
-- export of identical content. Access is granted per user through their export tasks.
CREATE TABLE artifacts (
    id             uuid        PRIMARY KEY,
    content_sha256 bytea       NOT NULL,
    format         text        NOT NULL CHECK (format IN ('pdf', 'png', 'typst', 'markdown', 'html')),
    engine_version text        NOT NULL,
    path           text        NOT NULL,
    media_type     text        NOT NULL,
    size_bytes     bigint      NOT NULL,
    task_id        uuid        REFERENCES tasks (id) ON DELETE SET NULL,
    expires_at     timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (content_sha256, format, engine_version)
);
CREATE INDEX artifacts_expires_at_idx ON artifacts (expires_at) WHERE expires_at IS NOT NULL;
-- Download authorization looks up the user's tasks by the artifact they produced.
CREATE INDEX tasks_result_artifact_id_idx ON tasks ((result ->> 'artifact_id'))
    WHERE result ? 'artifact_id';

-- +goose Down
DROP INDEX tasks_result_artifact_id_idx;
DROP TABLE artifacts;
