-- +goose Up
-- Tailoring a saved version to a job application with AI (ADR-014) runs as a task.
ALTER TABLE tasks DROP CONSTRAINT tasks_kind_check,
    ADD CONSTRAINT tasks_kind_check CHECK (kind IN ('export', 'translate', 'import', 'tailor'));

-- +goose Down
DELETE FROM tasks WHERE kind = 'tailor';
ALTER TABLE tasks DROP CONSTRAINT tasks_kind_check,
    ADD CONSTRAINT tasks_kind_check CHECK (kind IN ('export', 'translate', 'import'));
