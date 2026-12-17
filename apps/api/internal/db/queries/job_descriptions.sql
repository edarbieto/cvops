-- All queries filter by user_id: another user's job description behaves as missing.

-- name: ResolveVersionLocale :one
-- The version of one of the user's CVs, and whether it has content in that locale.
SELECT v.id,
       EXISTS (SELECT 1 FROM cv_version_contents vc
               WHERE vc.version_id = v.id AND vc.locale = @locale::text AND vc.content IS NOT NULL)::boolean AS has_locale
FROM cv_versions v
JOIN cvs c ON c.id = v.cv_id
WHERE v.cv_id = @cv_id AND v.number = @number AND c.user_id = @user_id;

-- name: CreateJobDescription :exec
INSERT INTO job_descriptions (id, user_id, cv_id, cv_version_id, locale, company, title, url,
                              description, status, notes)
VALUES (@id, @user_id, @cv_id, sqlc.narg(cv_version_id), sqlc.narg(locale), @company, @title,
        sqlc.narg(url), sqlc.narg(description), @status, sqlc.narg(notes));

-- name: GetJobDescription :one
SELECT j.*, c.title AS cv_title, v.number AS version_number
FROM job_descriptions j
JOIN cvs c ON c.id = j.cv_id
LEFT JOIN cv_versions v ON v.id = j.cv_version_id
WHERE j.id = @id AND j.user_id = @user_id;

-- name: ListJobDescriptions :many
SELECT j.*, c.title AS cv_title, v.number AS version_number
FROM job_descriptions j
JOIN cvs c ON c.id = j.cv_id
LEFT JOIN cv_versions v ON v.id = j.cv_version_id
WHERE j.user_id = @user_id
  AND (sqlc.narg(cv_id)::uuid IS NULL OR j.cv_id = sqlc.narg(cv_id)::uuid)
  AND (sqlc.narg(status)::text IS NULL OR j.status = sqlc.narg(status)::text)
  AND (sqlc.narg(q)::text IS NULL
       OR j.company ILIKE '%' || sqlc.narg(q)::text || '%'
       OR j.title ILIKE '%' || sqlc.narg(q)::text || '%')
ORDER BY j.status_changed_at DESC, j.id DESC;

-- name: UpdateJobDescription :execrows
UPDATE job_descriptions
SET cv_id             = @cv_id,
    cv_version_id     = sqlc.narg(cv_version_id),
    locale            = sqlc.narg(locale),
    company           = @company,
    title             = @title,
    url               = sqlc.narg(url),
    description       = sqlc.narg(description),
    status_changed_at = CASE WHEN status <> @status THEN now() ELSE status_changed_at END,
    status            = @status,
    notes             = sqlc.narg(notes),
    updated_at        = now()
WHERE id = @id AND user_id = @user_id;

-- name: LinkJobDescriptionVersion :exec
-- Points a job application at another version of its CV (a tailoring saved for it).
UPDATE job_descriptions
SET cv_version_id = @cv_version_id, locale = @locale, updated_at = now()
WHERE id = @id AND user_id = @user_id AND cv_id = @cv_id;

-- name: DeleteJobDescription :execrows
DELETE FROM job_descriptions WHERE id = @id AND user_id = @user_id;
