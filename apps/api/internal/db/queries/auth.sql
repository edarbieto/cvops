-- name: GetUserByIdentity :one
SELECT u.*
FROM users u
JOIN identities i ON i.user_id = u.id
WHERE i.provider = $1 AND i.subject = $2;

-- name: UserEmailExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE lower(email) = lower(@email::text));

-- name: CreateUser :one
INSERT INTO users (id, email, display_name, avatar_url)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: UpdateUserProfile :exec
-- A provider that sends no name or photo leaves the ones already stored.
UPDATE users
SET display_name = COALESCE($2, display_name), avatar_url = COALESCE($3, avatar_url), updated_at = now()
WHERE id = $1;

-- name: CreateIdentity :exec
INSERT INTO identities (id, user_id, provider, subject, email)
VALUES ($1, $2, $3, $4, $5);

-- name: ListIdentitiesByUser :many
SELECT provider, subject, email
FROM identities
WHERE user_id = $1
ORDER BY created_at;

-- name: GetIdentityOwner :one
SELECT user_id FROM identities WHERE provider = $1 AND subject = $2;

-- name: UpdateIdentityEmail :exec
UPDATE identities SET email = $3, updated_at = now() WHERE provider = $1 AND subject = $2;

-- name: LockUser :exec
-- Serialises changes to one user's identities (link, unlink).
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: DeleteIdentity :execrows
-- Never the last one: a user keeps at least one way to sign in.
DELETE FROM identities AS i
WHERE i.user_id = @user_id AND i.provider = @provider
  AND (SELECT count(*) FROM identities AS o WHERE o.user_id = @user_id) > 1;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at, user_agent)
VALUES ($1, $2, $3, $4);

-- name: GetSessionUser :one
SELECT u.*, s.expires_at AS session_expires_at, s.last_seen_at AS session_last_seen_at
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: TouchSession :exec
UPDATE sessions
SET last_seen_at = now(), expires_at = $2
WHERE token_hash = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= now();

-- name: SetUserSettings :exec
UPDATE users SET ui_locale = $2, editor_view = $3, yaml_wrap = $4, diff_view = $5, updated_at = now() WHERE id = $1;
