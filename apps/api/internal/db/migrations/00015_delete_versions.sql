-- +goose Up
-- Versions can be deleted (ADR-006). Numbers are never reused: each CV keeps the last
-- number it gave, so a deleted version's number does not come back for another content.
ALTER TABLE cvs ADD COLUMN last_version_number int NOT NULL DEFAULT 0;
UPDATE cvs c SET last_version_number = coalesce((SELECT max(number) FROM cv_versions v WHERE v.cv_id = c.id), 0);

-- A job application whose version was deleted keeps its status and job description, and
-- no longer points at a version.
ALTER TABLE job_descriptions DROP CONSTRAINT job_descriptions_check1;

-- +goose Down
ALTER TABLE job_descriptions ADD CONSTRAINT job_descriptions_check1
    CHECK (status = 'saved' OR cv_version_id IS NOT NULL) NOT VALID;
ALTER TABLE cvs DROP COLUMN last_version_number;
