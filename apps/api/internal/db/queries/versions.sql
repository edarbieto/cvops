-- Version queries. Callers check CV ownership first (GetCV / LockDraft filter by user).

-- name: LockDraft :one
-- Serializes version saves, restores and discards on one draft.
SELECT d.*
FROM cv_drafts d
JOIN cvs c ON c.id = d.cv_id
WHERE d.cv_id = @cv_id AND d.locale = @locale AND c.user_id = @user_id
FOR UPDATE OF d;

-- name: NextVersionNumber :one
SELECT (coalesce(max(number), 0) + 1)::int FROM cv_versions WHERE cv_id = $1;

-- name: CreateVersion :one
INSERT INTO cv_versions (id, cv_id, number, message, committed_locale, engine_version)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: CreateVersionContent :exec
INSERT INTO cv_version_contents (version_id, locale, content, content_sha256, origin, translation_status)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: SetDraftBase :exec
UPDATE cv_drafts SET base_version_id = @base_version_id
WHERE cv_id = @cv_id AND locale = @locale;

-- name: ReplaceDraftContent :one
UPDATE cv_drafts
SET content = @content, revision = revision + 1, updated_at = now()
WHERE cv_id = @cv_id AND locale = @locale
RETURNING revision;

-- name: GetVersionContentByID :one
SELECT content FROM cv_version_contents WHERE version_id = $1 AND locale = $2;

-- name: ListVersions :many
-- same_as_draft: the saved draft of that locale holds exactly this content, so restoring
-- the version would change nothing.
SELECT v.*,
       (SELECT jsonb_agg(jsonb_build_object('locale', vc.locale, 'translation_status', vc.translation_status,
                                            'same_as_draft', coalesce(vc.content = d.content, false))
                         ORDER BY vc.locale)
        FROM cv_version_contents vc
        LEFT JOIN cv_drafts d ON d.cv_id = v.cv_id AND d.locale = vc.locale
        WHERE vc.version_id = v.id)::jsonb AS locales,
       (SELECT count(*) FROM job_descriptions j WHERE j.cv_version_id = v.id)::int AS applications
FROM cv_versions v
WHERE v.cv_id = $1
ORDER BY v.number DESC;

-- name: GetVersion :one
SELECT v.*,
       (SELECT jsonb_agg(jsonb_build_object('locale', vc.locale, 'translation_status', vc.translation_status,
                                            'needs_review', vc.needs_review)
                         ORDER BY vc.locale)
        FROM cv_version_contents vc WHERE vc.version_id = v.id)::jsonb AS locales
FROM cv_versions v
WHERE v.cv_id = $1 AND v.number = $2;

-- name: GetVersionContent :one
SELECT vc.content, vc.translation_status
FROM cv_versions v
JOIN cv_version_contents vc ON vc.version_id = v.id
WHERE v.cv_id = @cv_id AND v.number = @number AND vc.locale = @locale;
