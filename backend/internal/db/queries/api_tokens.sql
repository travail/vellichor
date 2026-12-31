-- name: LockUserForAPITokenCreate :one
SELECT id FROM users
WHERE id = $1
FOR UPDATE;

-- name: CountActiveAPITokensByUserID :one
SELECT COUNT(*)::bigint FROM api_tokens
WHERE user_id = $1
  AND revoked_at IS NULL
  AND (expires_at IS NULL OR expires_at > $2);

-- name: CreateAPIToken :one
INSERT INTO api_tokens (
    id,
    user_id,
    name,
    token_prefix,
    token_hash,
    scopes,
    expires_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListAPITokensByUserID :many
SELECT * FROM api_tokens
WHERE user_id = $1
ORDER BY created_at DESC, id DESC;

-- name: GetAPITokenByHash :one
SELECT * FROM api_tokens
WHERE token_hash = $1;

-- name: TouchAPITokenLastUsed :exec
UPDATE api_tokens
SET last_used_at = NOW()
WHERE id = $1
  AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '1 minute');

-- name: RevokeAPITokenByIDAndUserID :execrows
UPDATE api_tokens
SET revoked_at = COALESCE(revoked_at, NOW())
WHERE id = $1 AND user_id = $2;
