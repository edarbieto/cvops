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

-- name: LockCVForVersion :exec
-- Serializes version saves across the locales of one CV (version numbers, carried content).
SELECT id FROM cvs WHERE id = $1 FOR UPDATE;

-- name: GetLatestVersionContent :one
-- The newest version and its content in one locale (every version holds the primary).
SELECT v.id, vc.content
FROM cv_versions v
JOIN cv_version_contents vc ON vc.version_id = v.id AND vc.locale = @locale
WHERE v.cv_id = @cv_id
ORDER BY v.number DESC
LIMIT 1;

-- name: CarryVersionContents :exec
-- Copies the finished content of every other current locale into a new version.
INSERT INTO cv_version_contents
    (version_id, locale, content, content_sha256, origin, translation_status, leaf_origins, needs_review, provider)
SELECT @to_version_id, vc.locale, vc.content, vc.content_sha256, 'carried', vc.translation_status,
       vc.leaf_origins, vc.needs_review, vc.provider
FROM cv_version_contents vc
JOIN cv_locales l ON l.cv_id = @cv_id AND l.locale = vc.locale
WHERE vc.version_id = @from_version_id AND vc.locale <> @except_locale AND vc.content IS NOT NULL;

-- name: RememberManualTranslations :exec
-- Records a secondary-locale save in the translation memory (ADR-007): text that differs
-- from what the memory holds becomes a manual translation. Hashes must be unique.
INSERT INTO translation_memory (id, cv_id, locale, source_hash, source_text, target_text, origin)
SELECT gen_random_uuid(), @cv_id, @locale,
       unnest(@source_hashes::bytea[]), unnest(@source_texts::text[]), unnest(@target_texts::text[]), 'manual'
ON CONFLICT (cv_id, locale, source_hash) DO UPDATE
SET source_text = EXCLUDED.source_text, target_text = EXCLUDED.target_text,
    origin = 'manual', provider = NULL, updated_at = now()
WHERE translation_memory.target_text IS DISTINCT FROM EXCLUDED.target_text;

-- name: ListTranslationMemory :many
SELECT * FROM translation_memory WHERE cv_id = $1 AND locale = $2 ORDER BY source_text;
