-- name: GetBookmarkByID :one
SELECT * FROM bookmarks WHERE id = $1;

-- name: ListBookmarksByUserID :many
SELECT * FROM bookmarks
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: ListPublicBookmarksByUsername :many
SELECT b.* FROM bookmarks b
JOIN users u ON u.id = b.user_id
WHERE u.name = $1 AND b.is_public = TRUE
ORDER BY b.created_at DESC
LIMIT $2 OFFSET $3;

-- name: CreateBookmark :one
INSERT INTO bookmarks (id, user_id, page_id, tags, rate, is_public)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateBookmark :one
UPDATE bookmarks
SET tags      = $2,
    rate      = $3,
    is_public = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteBookmark :exec
DELETE FROM bookmarks WHERE id = $1;
