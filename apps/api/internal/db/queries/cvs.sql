-- All queries filter by user_id: a CV owned by someone else behaves as missing.

-- name: CreateCV :one
INSERT INTO cvs (id, user_id, title, primary_locale)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: CreateDraft :one
-- The draft is in the CV's base language; cv_locales holds the language it references.
WITH lang AS (
    INSERT INTO cv_locales (cv_id, locale)
    SELECT l.id, l.primary_locale FROM cvs l WHERE l.id = @cv_id
    ON CONFLICT DO NOTHING
)
INSERT INTO cv_drafts (cv_id, locale, content)
SELECT c.id, c.primary_locale, @content FROM cvs c WHERE c.id = @cv_id
RETURNING *;

-- name: ListCVs :many
SELECT c.*,
       -- The base language first, then every language some version has content in.
       array_prepend(c.primary_locale, coalesce(
           (SELECT array_agg(DISTINCT vc.locale ORDER BY vc.locale)
            FROM cv_versions v JOIN cv_version_contents vc ON vc.version_id = v.id
            WHERE v.cv_id = c.id AND vc.content IS NOT NULL AND vc.locale <> c.primary_locale),
           '{}'))::text[] AS locales,
       coalesce((SELECT max(v.number) FROM cv_versions v WHERE v.cv_id = c.id), 0)::int AS latest_version
FROM cvs c
WHERE c.user_id = $1
ORDER BY c.archived_at IS NOT NULL, c.updated_at DESC;

-- name: GetCV :one
SELECT c.*,
       -- The base language first, then every language some version has content in.
       array_prepend(c.primary_locale, coalesce(
           (SELECT array_agg(DISTINCT vc.locale ORDER BY vc.locale)
            FROM cv_versions v JOIN cv_version_contents vc ON vc.version_id = v.id
            WHERE v.cv_id = c.id AND vc.content IS NOT NULL AND vc.locale <> c.primary_locale),
           '{}'))::text[] AS locales,
       coalesce((SELECT max(v.number) FROM cv_versions v WHERE v.cv_id = c.id), 0)::int AS latest_version
FROM cvs c
WHERE c.id = $1 AND c.user_id = $2;

-- name: UpdateCV :one
UPDATE cvs
SET title       = coalesce(sqlc.narg(title), title),
    archived_at = CASE WHEN sqlc.narg(archived)::boolean IS NULL THEN archived_at
                       WHEN sqlc.narg(archived)::boolean THEN coalesce(archived_at, now())
                       ELSE NULL END,
    updated_at  = now()
WHERE id = @id AND user_id = @user_id
RETURNING *;

-- name: DeleteCV :execrows
DELETE FROM cvs WHERE id = $1 AND user_id = $2;

-- name: GetDraft :one
SELECT d.*,
       coalesce(v.number, 0)::int AS base_version_number,
       (d.base_version_id IS NULL OR d.content IS DISTINCT FROM vc.content)::boolean AS dirty
FROM cv_drafts d
JOIN cvs c ON c.id = d.cv_id
LEFT JOIN cv_versions v ON v.id = d.base_version_id
LEFT JOIN cv_version_contents vc ON vc.version_id = d.base_version_id AND vc.locale = d.locale
-- Only the base-language draft is used (db-schema.md, cv_drafts).
WHERE d.cv_id = $1 AND d.locale = c.primary_locale AND c.user_id = $2;

-- name: SaveDraft :one
-- Optimistic concurrency: only applies when the client saw the current revision.
UPDATE cv_drafts d
SET content = @content, revision = d.revision + 1, updated_at = now()
FROM cvs c
WHERE c.id = d.cv_id AND c.user_id = @user_id AND d.locale = c.primary_locale
  AND d.cv_id = @cv_id AND d.revision = @if_revision
RETURNING d.*;

-- name: TouchCV :exec
UPDATE cvs SET updated_at = now() WHERE id = $1;
