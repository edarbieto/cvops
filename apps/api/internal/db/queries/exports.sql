-- Export queries. Ownership is part of every lookup (404 for other users' data).

-- name: GetOwnedVersionContent :one
SELECT v.id AS version_id, c.title, vc.content
FROM cvs c
JOIN cv_versions v ON v.cv_id = c.id
JOIN cv_version_contents vc ON vc.version_id = v.id
WHERE c.id = @cv_id AND c.user_id = @user_id AND v.number = @number AND vc.locale = @locale;

-- name: GetOwnedDraftContent :one
SELECT c.title, d.content
FROM cvs c
-- The draft only exists in the CV's base language.
JOIN cv_drafts d ON d.cv_id = c.id AND d.locale = c.primary_locale
WHERE c.id = @cv_id AND c.user_id = @user_id AND c.primary_locale = @locale;

-- name: ReuseArtifact :one
-- A cached artifact that stays valid long enough to download; extends its expiry like the
-- worker does. Expiring ones are left to the worker, which regenerates them.
UPDATE artifacts
SET expires_at = CASE WHEN expires_at IS NULL THEN NULL ELSE now() + @ttl::interval END
WHERE content_sha256 = @content_sha256 AND format = @format AND engine_version = @engine_version
  AND (expires_at IS NULL OR expires_at > now() + interval '1 hour')
RETURNING *;

-- name: GetUserArtifact :one
-- The artifact and the file name of the user's latest export that produced it.
SELECT a.*, coalesce(t.payload ->> 'filename', '')::text AS filename
FROM artifacts a
JOIN LATERAL (
    SELECT payload FROM tasks
    WHERE user_id = @user_id::uuid AND result ? 'artifact_id' AND result ->> 'artifact_id' = a.id::text
    ORDER BY created_at DESC
    LIMIT 1
) t ON true
WHERE a.id = @id::uuid;
