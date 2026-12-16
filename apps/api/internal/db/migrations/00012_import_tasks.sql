-- +goose Up
-- AI import of an uploaded CV (PDF or image) into YAML (ADR-014) runs as a task.
ALTER TABLE tasks DROP CONSTRAINT tasks_kind_check,
    ADD CONSTRAINT tasks_kind_check CHECK (kind IN ('export', 'translate', 'import'));

-- +goose Down
DELETE FROM tasks WHERE kind = 'import';
ALTER TABLE tasks DROP CONSTRAINT tasks_kind_check,
    ADD CONSTRAINT tasks_kind_check CHECK (kind IN ('export', 'translate'));
