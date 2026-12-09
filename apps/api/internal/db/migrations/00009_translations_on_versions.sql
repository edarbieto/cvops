-- +goose Up
-- Translations hang off saved versions (ADR-007). A CV has one base language and one
-- draft, in it; each version holds its base content and zero or more translations, made
-- by machine on request or by hand, edited in place and saved explicitly.
--
-- Additive only (migrations policy): what this model no longer uses stays in place and
-- unread. cv_locales keeps one row per CV language the draft references; cv_drafts keeps
-- its locale column, always the base language for new drafts; the translation_memory
-- table and the leaf_origins and needs_review columns are left unused. The base content
-- of a version is stored with origin 'manual' (as before) and reported as 'base'.

-- The supported languages (also listed in the API and the web app). NOT VALID: rows
-- created before the list existed are not rechecked.
ALTER TABLE cvs
    ADD CONSTRAINT cvs_primary_locale_check
    CHECK (primary_locale IN ('en', 'es', 'de', 'fr', 'pt', 'it')) NOT VALID;

-- Optimistic concurrency for edits of a translation (the base never changes).
ALTER TABLE cv_version_contents ADD COLUMN revision bigint NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE cv_version_contents DROP COLUMN revision;
ALTER TABLE cvs DROP CONSTRAINT cvs_primary_locale_check;
