-- Secondary locales and their translations (ADR-007). Callers check CV ownership first.

-- name: ListSecondaryLocales :many
SELECT l.locale FROM cv_locales l
JOIN cvs c ON c.id = l.cv_id
WHERE l.cv_id = $1 AND l.locale <> c.primary_locale
ORDER BY l.locale;

-- name: CreatePendingContent :exec
INSERT INTO cv_version_contents (version_id, locale, content, origin, translation_status)
VALUES ($1, $2, NULL, 'machine', 'pending');

-- name: DeleteCVLocale :execrows
DELETE FROM cv_locales WHERE cv_id = $1 AND locale = $2;

-- name: TranslationCharsThisMonth :one
-- Characters sent to the provider for the user this calendar month (the quota's usage).
SELECT coalesce(sum((result ->> 'chars')::int), 0)::int
FROM tasks
WHERE user_id = $1 AND kind = 'translate' AND status = 'done'
  AND created_at >= date_trunc('month', now());

-- name: ResetFailedTranslation :one
-- A failed translation goes back to pending before it is enqueued again.
UPDATE cv_version_contents vc
SET translation_status = 'pending', updated_at = now()
FROM cv_versions v
WHERE vc.version_id = v.id AND v.cv_id = @cv_id AND v.number = @number
  AND vc.locale = @locale AND vc.translation_status = 'failed'
RETURNING vc.version_id;

-- name: MarkReviewed :one
-- Drops the given YAML paths from needs_review and returns what is left.
UPDATE cv_version_contents vc
SET needs_review = coalesce((SELECT jsonb_agg(p ORDER BY p)
                             FROM jsonb_array_elements_text(vc.needs_review) AS p
                             WHERE p <> ALL(@paths::text[])), '[]'::jsonb),
    updated_at = now()
FROM cv_versions v
WHERE vc.version_id = v.id AND v.cv_id = @cv_id AND v.number = @number AND vc.locale = @locale
RETURNING vc.needs_review;
