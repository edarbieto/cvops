-- The account's own data, for GET /me/export and DELETE /me.

-- name: ExportAccount :one
-- The user, their sign-in identities and their job applications.
SELECT jsonb_build_object(
           'user', to_jsonb(u),
           'identities', coalesce(
               (SELECT jsonb_agg(jsonb_build_object(
                           'provider', i.provider, 'email', i.email, 'created_at', i.created_at)
                         ORDER BY i.created_at)
                FROM identities i WHERE i.user_id = u.id), '[]'),
           'applications', coalesce(
               (SELECT jsonb_agg(to_jsonb(j) - 'user_id'
                                 || jsonb_build_object('version', v.number)
                         ORDER BY j.created_at)
                FROM job_descriptions j
                LEFT JOIN cv_versions v ON v.id = j.cv_version_id
                WHERE j.user_id = u.id), '[]')
       )::jsonb AS account
FROM users u
WHERE u.id = $1;

-- name: ExportCVs :many
-- Each CV with its versions (and their languages), share links and draft.
SELECT c.id, c.title,
       (to_jsonb(c) - 'user_id' || jsonb_build_object(
           'versions', coalesce(
               (SELECT jsonb_agg(jsonb_build_object(
                           'number', v.number, 'message', v.message,
                           'engine_version', v.engine_version, 'created_at', v.created_at,
                           'locales', (SELECT jsonb_agg(jsonb_build_object(
                                                'locale', vc.locale,
                                                'origin', CASE WHEN vc.locale = c.primary_locale THEN 'base'
                                                               WHEN vc.origin <> 'carried' THEN vc.origin
                                                               WHEN vc.provider IS NULL THEN 'manual'
                                                               ELSE 'machine' END,
                                                'translation_status', vc.translation_status,
                                                'updated_at', vc.updated_at)
                                              ORDER BY vc.locale <> c.primary_locale, vc.locale)
                                       FROM cv_version_contents vc WHERE vc.version_id = v.id))
                         ORDER BY v.number)
                FROM cv_versions v WHERE v.cv_id = c.id), '[]'),
           'share_links', coalesce(
               (SELECT jsonb_agg(jsonb_build_object(
                           'token', s.token, 'locale', s.locale, 'version', sv.number,
                           'enabled', s.enabled, 'view_count', s.view_count,
                           'created_at', s.created_at)
                         ORDER BY s.created_at)
                FROM share_links s
                LEFT JOIN cv_versions sv ON sv.id = s.cv_version_id
                WHERE s.cv_id = c.id), '[]')
       ))::jsonb AS meta,
       d.content AS draft
FROM cvs c
LEFT JOIN cv_drafts d ON d.cv_id = c.id AND d.locale = c.primary_locale
WHERE c.user_id = $1
ORDER BY c.created_at;

-- name: ExportVersionContents :many
-- The YAML of every version: base content and translations with content.
SELECT v.cv_id, v.number, vc.locale, vc.content::text AS content
FROM cvs c
JOIN cv_versions v ON v.cv_id = c.id
JOIN cv_version_contents vc ON vc.version_id = v.id
WHERE c.user_id = $1 AND vc.content IS NOT NULL
ORDER BY v.cv_id, v.number, vc.locale;

-- name: ExpireUserArtifacts :exec
-- Generated files only this user's tasks point at go with the account: engine-worker's
-- maintenance deletes expired artifacts and their files. Files of tasks already purged
-- expire on their own within ARTIFACT_TTL.
UPDATE artifacts a SET expires_at = now()
WHERE a.id IN (SELECT (t.result ->> 'artifact_id')::uuid FROM tasks t
               WHERE t.user_id = @user_id AND t.result ? 'artifact_id')
  AND NOT EXISTS (SELECT 1 FROM tasks o
                  WHERE o.result ->> 'artifact_id' = a.id::text
                    AND o.user_id IS DISTINCT FROM @user_id);

-- name: DeleteUser :execrows
-- Everything else the user owns cascades: identities, sessions, CVs with their drafts,
-- versions, translations and share links, job applications and tasks.
DELETE FROM users WHERE id = $1;
