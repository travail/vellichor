-- name: CreateOAuthState :exec
INSERT INTO oauth_states (nonce_hash, expires_at)
VALUES ($1, $2);

-- name: ConsumeOAuthState :one
DELETE FROM oauth_states
WHERE nonce_hash = $1 AND expires_at > NOW()
RETURNING nonce_hash;

-- name: DeleteExpiredOAuthStates :exec
DELETE FROM oauth_states
WHERE expires_at < NOW();
