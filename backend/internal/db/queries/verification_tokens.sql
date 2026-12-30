-- name: CreateVerificationToken :one
INSERT INTO verification_tokens (id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetVerificationTokenByHash :one
SELECT * FROM verification_tokens WHERE token_hash = $1;

-- name: DeleteVerificationToken :execrows
DELETE FROM verification_tokens WHERE id = $1;

-- name: DeleteExpiredVerificationTokens :exec
DELETE FROM verification_tokens WHERE expires_at < NOW();
