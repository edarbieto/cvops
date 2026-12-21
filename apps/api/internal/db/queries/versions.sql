-- Version queries. Callers check CV ownership first (GetCV / LockDraft filter by user).

-- name: LockDraft :one
-- Serializes version saves, restores and discards on the CV's draft.
SELECT d.*, c.primary_locale
FROM cv_drafts d
JOIN cvs c ON c.id = d.cv_id
WHERE d.cv_id = @cv_id AND d.locale = c.primary_locale AND c.user_id = @user_id
FOR UPDATE OF d;

-- name: NextVersionNumber :one
-- Numbers are never reused, even after a version is deleted (00015).
UPDATE cvs SET last_version_number = last_version_number + 1 WHERE id = $1
RETURNING last_version_number;

-- name: CreateVersion :one
INSERT INTO cv_versions (id, cv_id, number, message, committed_locale, engine_version)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: CreateVersionContent :exec
INSERT INTO cv_version_contents (version_id, locale, content, content_sha256, origin, translation_status)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: SetDraftBase :exec
-- base_version_id: the version the draft is tied to and compared with; new_version: saving
-- makes a new version instead of overwriting the base.
UPDATE cv_drafts SET base_version_id = @base_version_id, new_version = @new_version
WHERE cv_id = @cv_id AND locale = (SELECT primary_locale FROM cvs WHERE id = @cv_id);

-- name: ReplaceDraftContent :one
UPDATE cv_drafts
SET content = @content, revision = revision + 1, updated_at = now()
WHERE cv_id = @cv_id AND locale = (SELECT primary_locale FROM cvs WHERE id = @cv_id)
RETURNING revision;

-- name: GetVersionContentByID :one
SELECT content FROM cv_version_contents WHERE version_id = $1 AND locale = $2;

-- name: ListVersions :many
-- locales: the base content first, then the translations. same_as_draft (base only): the
-- saved draft holds exactly this content, so restoring the version would change nothing.
-- origin: the base content is stored as 'manual' (migration 00009) and reported as 'base';
-- 'carried' (never written now) counts as machine or manual by provider.
SELECT v.*,
       (SELECT jsonb_agg(jsonb_build_object(
                   'locale', vc.locale, 'origin', CASE WHEN vc.locale = c.primary_locale THEN 'base' WHEN vc.origin <> 'carried' THEN vc.origin WHEN vc.provider IS NULL THEN 'manual' ELSE 'machine' END,
                   'translation_status', vc.translation_status, 'outdated', vc.outdated,
                   'revision', vc.revision, 'updated_at', vc.updated_at,
                   'same_as_draft', CASE WHEN vc.locale = c.primary_locale
                                         THEN coalesce(vc.content = d.content, false) END)
                 ORDER BY vc.locale <> c.primary_locale, vc.locale)
        FROM cv_version_contents vc
        JOIN cvs c ON c.id = v.cv_id
        LEFT JOIN cv_drafts d ON d.cv_id = v.cv_id AND d.locale = c.primary_locale
        WHERE vc.version_id = v.id)::jsonb AS locales,
       (SELECT count(*) FROM job_descriptions j WHERE j.cv_version_id = v.id)::int AS applications,
       (SELECT count(*) FROM share_links s WHERE s.cv_version_id = v.id)::int AS share_links
FROM cv_versions v
WHERE v.cv_id = $1
ORDER BY v.number DESC;

-- name: GetVersion :one
SELECT v.*,
       (SELECT jsonb_agg(jsonb_build_object(
                   'locale', vc.locale, 'origin', CASE WHEN vc.locale = c.primary_locale THEN 'base' WHEN vc.origin <> 'carried' THEN vc.origin WHEN vc.provider IS NULL THEN 'manual' ELSE 'machine' END,
                   'translation_status', vc.translation_status, 'outdated', vc.outdated,
                   'revision', vc.revision, 'updated_at', vc.updated_at)
                 ORDER BY vc.locale <> c.primary_locale, vc.locale)
        FROM cv_version_contents vc JOIN cvs c ON c.id = v.cv_id
        WHERE vc.version_id = v.id)::jsonb AS locales
FROM cv_versions v
WHERE v.cv_id = $1 AND v.number = $2;

-- name: GetVersionContent :one
SELECT vc.version_id, vc.content, (CASE WHEN vc.locale = c.primary_locale THEN 'base' WHEN vc.origin <> 'carried' THEN vc.origin WHEN vc.provider IS NULL THEN 'manual' ELSE 'machine' END)::text AS origin,
       vc.translation_status, vc.outdated, vc.revision, vc.provider, vc.updated_at
FROM cv_versions v
JOIN cvs c ON c.id = v.cv_id
JOIN cv_version_contents vc ON vc.version_id = v.id
WHERE v.cv_id = @cv_id AND v.number = @number AND vc.locale = @locale;

-- name: VersionUsage :one
SELECT (SELECT count(*) FROM job_descriptions j WHERE j.cv_version_id = @version_id::uuid)::int AS applications,
       (SELECT count(*) FROM share_links s WHERE s.cv_version_id = @version_id::uuid)::int AS share_links;

-- name: UnlinkVersionApplications :exec
UPDATE job_descriptions SET cv_version_id = NULL, locale = NULL, updated_at = now()
WHERE cv_version_id = @version_id::uuid;

-- name: DeleteVersionShareLinks :exec
DELETE FROM share_links WHERE cv_version_id = @version_id::uuid;

-- name: DeleteVersion :exec
-- Its contents go with it; a draft based on it is rebased by the caller.
DELETE FROM cv_versions WHERE id = @id;

-- name: LatestVersionID :one
SELECT id FROM cv_versions WHERE cv_id = @cv_id ORDER BY number DESC LIMIT 1;

-- name: OverwriteVersion :exec
UPDATE cv_versions SET message = @message, engine_version = @engine_version, updated_at = now()
WHERE id = @id;

-- name: OverwriteVersionBase :exec
-- The base content takes the draft (MarkTranslationsOutdated follows).
UPDATE cv_version_contents
SET content = @content, content_sha256 = @content_sha256, revision = revision + 1, updated_at = now()
WHERE version_id = @version_id AND locale = @locale;

-- name: MarkTranslationsOutdated :exec
UPDATE cv_version_contents SET outdated = true
WHERE version_id = @version_id AND locale <> @base_locale;

-- name: PendingTranslations :one
SELECT count(*)::int FROM cv_version_contents
WHERE version_id = @version_id AND translation_status = 'pending';
