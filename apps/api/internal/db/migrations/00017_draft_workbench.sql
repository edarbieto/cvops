-- +goose Up
-- The draft is a workbench tied to one version (ADR-006, 2026-12-21): restoring a version
-- makes it the draft's base, and saving defaults to overwriting it. new_version marks a
-- draft started from the latest version to become a new one. Existing drafts are tied to
-- their base, the latest version.
ALTER TABLE cv_drafts ADD COLUMN new_version boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE cv_drafts DROP COLUMN new_version;
