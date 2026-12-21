-- Translations of saved versions (ADR-007). Callers check CV ownership first.

-- name: GetVersionID :one
SELECT id FROM cv_versions WHERE cv_id = @cv_id AND number = @number;

-- name: LockVersionContent :one
-- Serializes requests on one translation (create, translate again, edit, delete).
SELECT * FROM cv_version_contents
WHERE version_id = @version_id AND locale = @locale
FOR UPDATE;

-- name: CreateTranslation :exec
INSERT INTO cv_version_contents (version_id, locale, content, content_sha256, origin, translation_status, provider)
VALUES (@version_id, @locale, sqlc.narg(content), sqlc.narg(content_sha256), @origin, @translation_status, sqlc.narg(provider));

-- name: RequeueTranslation :exec
-- Translate an existing translation again: its content is replaced when the task ends.
UPDATE cv_version_contents
SET content = NULL, content_sha256 = NULL, origin = 'machine', translation_status = 'pending',
    provider = NULL, outdated = false, revision = revision + 1, updated_at = now()
WHERE version_id = @version_id AND locale = @locale;

-- name: ResetToCopy :exec
-- Start an existing translation over as a copy of the base content.
UPDATE cv_version_contents
SET content = @content, content_sha256 = @content_sha256, origin = 'manual', translation_status = 'none',
    provider = NULL, outdated = false, revision = revision + 1, updated_at = now()
WHERE version_id = @version_id AND locale = @locale;

-- name: SaveTranslation :one
-- Optimistic concurrency: only applies when the client saw the current revision. Saving by
-- hand is the user's review, so an outdated translation is outdated no more.
UPDATE cv_version_contents
SET content = @content, content_sha256 = @content_sha256, outdated = false, revision = revision + 1, updated_at = now()
WHERE version_id = @version_id AND locale = @locale
  AND locale <> (SELECT c.primary_locale FROM cv_versions v JOIN cvs c ON c.id = v.cv_id WHERE v.id = @version_id)
  AND content IS NOT NULL AND revision = @if_revision
RETURNING *;

-- name: DeleteTranslation :execrows
DELETE FROM cv_version_contents
WHERE version_id = @version_id AND locale = @locale
  AND locale <> (SELECT c.primary_locale FROM cv_versions v JOIN cvs c ON c.id = v.cv_id WHERE v.id = @version_id);

-- name: TranslationUsage :one
-- Job descriptions sent with this translation, and share links pinned to it.
SELECT (SELECT count(*) FROM job_descriptions j
        WHERE j.cv_version_id = @version_id::uuid AND j.locale = @locale::text)::int AS applications,
       (SELECT count(*) FROM share_links s
        WHERE s.cv_version_id = @version_id AND s.locale = @locale)::int AS share_links;

-- name: AITokensThisMonth :one
-- Model tokens the user's finished AI tasks used this calendar month, whatever their kind
-- (the AI quota's usage, ADR-014): every AI task records them as result.tokens.
SELECT coalesce(sum((result ->> 'tokens')::bigint), 0)::bigint
FROM tasks
WHERE user_id = $1 AND status = 'done' AND result ? 'tokens'
  AND created_at >= date_trunc('month', now());
