-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserTokenVersion :one
SELECT token_version FROM users WHERE id = $1;

-- name: IncrementUserTokenVersion :exec
UPDATE users
SET token_version = token_version + 1, updated_at = NOW()
WHERE id = $1;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUserByGoogleSub :one
SELECT * FROM users WHERE google_sub = $1;

-- name: GetUserByName :one
SELECT * FROM users WHERE name = $1;

-- name: LinkGoogleSub :one
-- Sets google_sub only while it is still unset, so two concurrent callbacks
-- cannot overwrite each other; no row is returned when it was already set.
UPDATE users
SET google_sub = $2, updated_at = NOW()
WHERE id = $1 AND google_sub IS NULL
RETURNING *;

-- name: UnlinkGoogleSub :one
UPDATE users
SET google_sub = NULL, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CreateUser :one
INSERT INTO users (id, name, email, password_hash, google_sub)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: UpdateUserName :one
UPDATE users
SET name = $2, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateUserEmail :one
UPDATE users
SET email = $2, token_version = token_version + 1, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateUserPassword :one
UPDATE users
SET password_hash = $2, token_version = token_version + 1, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = $1;
