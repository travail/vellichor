-- name: CreateVerificationToken :one
INSERT INTO verification_tokens (id, token_hash, purpose, user_id, email_hash, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetVerificationTokenByHash :one
SELECT * FROM verification_tokens WHERE token_hash = $1;

-- name: DeleteVerificationToken :execrows
DELETE FROM verification_tokens WHERE id = $1;

-- name: DeleteSignupVerificationTokensByEmailHash :exec
DELETE FROM verification_tokens WHERE purpose = 'signup' AND email_hash = $1;

-- name: DeleteUserVerificationTokensByPurpose :exec
DELETE FROM verification_tokens WHERE user_id = $1 AND purpose = $2;

-- name: DeleteUserVerificationTokens :exec
DELETE FROM verification_tokens WHERE user_id = $1;

-- name: DeleteExpiredVerificationTokens :exec
DELETE FROM verification_tokens WHERE expires_at < NOW();
