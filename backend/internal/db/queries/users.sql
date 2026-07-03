-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUserByGoogleSub :one
SELECT * FROM users WHERE google_sub = $1;

-- name: GetUserByName :one
SELECT * FROM users WHERE name = $1;

-- name: CreateUser :one
INSERT INTO users (id, name, email, password_hash, google_sub)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;
