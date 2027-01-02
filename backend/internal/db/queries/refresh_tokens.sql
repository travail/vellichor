-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (id, family_id, user_id, token_hash, expires_at, user_agent, ip_address)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetRefreshTokenByHashForUpdate :one
SELECT * FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: ConsumeRefreshToken :execrows
UPDATE refresh_tokens
SET consumed_at = NOW()
WHERE id = $1 AND consumed_at IS NULL AND revoked_at IS NULL;

-- name: RevokeRefreshTokenFamily :exec
UPDATE refresh_tokens
SET revoked_at = COALESCE(revoked_at, NOW())
WHERE family_id = $1 AND revoked_at IS NULL;

-- name: RevokeActiveRefreshTokenFamily :execrows
UPDATE refresh_tokens AS rt
SET revoked_at = COALESCE(rt.revoked_at, NOW())
WHERE rt.user_id = $1
  AND rt.family_id = $2
  AND rt.revoked_at IS NULL
  AND EXISTS (
      SELECT 1 FROM refresh_tokens AS active
      WHERE active.user_id = $1
        AND active.family_id = $2
        AND active.consumed_at IS NULL
        AND active.revoked_at IS NULL
        AND active.expires_at > NOW()
  );

-- name: RevokeUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = COALESCE(revoked_at, NOW())
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: RevokeOtherUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = COALESCE(revoked_at, NOW())
WHERE user_id = $1
  AND family_id <> $2
  AND revoked_at IS NULL;

-- name: ListActiveSessionsByUserID :many
WITH active AS (
    SELECT DISTINCT ON (rt.family_id)
        rt.family_id,
        rt.user_agent,
        rt.ip_address,
        rt.created_at AS last_active_at,
        rt.expires_at
    FROM refresh_tokens AS rt
    WHERE rt.user_id = $1
      AND rt.consumed_at IS NULL
      AND rt.revoked_at IS NULL
      AND rt.expires_at > NOW()
    ORDER BY rt.family_id, rt.created_at DESC
),
starts AS (
    SELECT rt.family_id, MIN(rt.created_at)::timestamptz AS created_at
    FROM refresh_tokens AS rt
    WHERE rt.user_id = $1
      AND rt.revoked_at IS NULL
    GROUP BY rt.family_id
)
SELECT
    a.family_id,
    a.user_agent,
    a.ip_address,
    s.created_at,
    a.last_active_at,
    a.expires_at
FROM active AS a
JOIN starts AS s ON s.family_id = a.family_id
ORDER BY a.last_active_at DESC;

-- name: DeleteExpiredOrRevokedRefreshTokens :exec
DELETE FROM refresh_tokens
WHERE expires_at < NOW()
   OR (revoked_at IS NOT NULL AND revoked_at < NOW() - INTERVAL '7 days');
