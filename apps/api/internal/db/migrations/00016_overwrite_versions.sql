-- +goose Up
-- A version can be overwritten with the draft (ADR-006, 2026-12-21): its base content and
-- message change, its number, translations, job applications and share links stay.
-- updated_at is when it was last saved; outdated marks a translation made from the base
-- content as it was before an overwrite, until it is translated again or saved by hand.
ALTER TABLE cv_versions ADD COLUMN updated_at timestamptz;
UPDATE cv_versions SET updated_at = created_at;
ALTER TABLE cv_versions ALTER COLUMN updated_at SET NOT NULL, ALTER COLUMN updated_at SET DEFAULT now();

ALTER TABLE cv_version_contents ADD COLUMN outdated boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE cv_version_contents DROP COLUMN outdated;
ALTER TABLE cv_versions DROP COLUMN updated_at;
