-- Owner queries filter by the CV's user_id: another user's link behaves as missing.

-- name: ResolveShareVersion :one
-- The pinned version (when number is given) or the latest version with content in the
-- locale, of one of the user's CVs.
SELECT v.id, v.number, vc.content_sha256, c.title
FROM cvs c
JOIN cv_versions v ON v.cv_id = c.id
JOIN cv_version_contents vc ON vc.version_id = v.id AND vc.locale = @locale::text AND vc.content IS NOT NULL
WHERE c.id = @cv_id AND c.user_id = @user_id
  AND (sqlc.narg(number)::int IS NULL OR v.number = sqlc.narg(number)::int)
ORDER BY v.number DESC
LIMIT 1;

-- name: CreateShareLink :exec
INSERT INTO share_links (id, cv_id, token, locale, cv_version_id)
VALUES (@id, @cv_id, @token, @locale, sqlc.narg(cv_version_id));

-- name: ListShareLinks :many
SELECT s.*, v.number AS version_number
FROM share_links s
JOIN cvs c ON c.id = s.cv_id
LEFT JOIN cv_versions v ON v.id = s.cv_version_id
WHERE s.cv_id = @cv_id AND c.user_id = @user_id
ORDER BY s.created_at DESC;

-- name: GetShareLink :one
SELECT s.*, v.number AS version_number
FROM share_links s
JOIN cvs c ON c.id = s.cv_id
LEFT JOIN cv_versions v ON v.id = s.cv_version_id
WHERE s.id = @id AND c.user_id = @user_id;

-- name: UpdateShareLink :exec
UPDATE share_links
SET locale = @locale, cv_version_id = sqlc.narg(cv_version_id), enabled = @enabled, updated_at = now()
WHERE id = @id;

-- name: DeleteShareLink :execrows
DELETE FROM share_links s
USING cvs c
WHERE s.id = @id AND c.id = s.cv_id AND c.user_id = @user_id;

-- name: GetPublicShare :one
-- An enabled link and the version it shows now, with the owner (who pays for exports).
SELECT s.id, s.locale, c.user_id, v.id AS version_id, v.number, vc.content_sha256
FROM share_links s
JOIN cvs c ON c.id = s.cv_id
JOIN LATERAL (
    SELECT v.id, v.number
    FROM cv_versions v
    JOIN cv_version_contents vc ON vc.version_id = v.id AND vc.locale = s.locale AND vc.content IS NOT NULL
    WHERE v.cv_id = s.cv_id AND (s.cv_version_id IS NULL OR v.id = s.cv_version_id)
    ORDER BY v.number DESC
    LIMIT 1
) v ON true
JOIN cv_version_contents vc ON vc.version_id = v.id AND vc.locale = s.locale
WHERE s.token = @token AND s.enabled;

-- name: CountShareView :exec
UPDATE share_links SET view_count = view_count + 1 WHERE id = @id;

-- name: ActiveExportExists :one
-- An export of this content and format already queued or running.
SELECT EXISTS (
    SELECT 1 FROM tasks
    WHERE kind = 'export' AND status IN ('queued', 'running')
      AND payload ->> 'content_sha256' = @content_sha256::text AND payload ->> 'format' = @format::text
)::boolean;

-- name: LatestArtifact :one
-- The newest artifact of this content and format, from any engine version, that stays
-- valid long enough to serve; its expiry is extended so links in use keep it.
UPDATE artifacts
SET expires_at = CASE WHEN expires_at IS NULL THEN NULL ELSE now() + @ttl::interval END
WHERE id = (
    SELECT a.id FROM artifacts a
    WHERE a.content_sha256 = @content_sha256 AND a.format = @format
      AND (a.expires_at IS NULL OR a.expires_at > now() + interval '1 hour')
    ORDER BY a.created_at DESC
    LIMIT 1
)
RETURNING *;

-- name: RecentExportFailure :one
-- The latest export of this content and format failed permanently within the window,
-- with nothing queued or running since: retrying on every visit would only fail again.
SELECT EXISTS (
    SELECT 1 FROM (
        SELECT status, updated_at FROM tasks
        WHERE kind = 'export'
          AND payload ->> 'content_sha256' = @content_sha256::text AND payload ->> 'format' = @format::text
        ORDER BY created_at DESC
        LIMIT 1
    ) last
    WHERE last.status = 'failed' AND last.updated_at > now() - @within::interval
)::boolean;
