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
INSERT INTO bookmarks (id, user_id, page_id, tags, rate, note, is_public)
VALUES ($1, $2, $3, $4, $5, $6, $7)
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

-- name: GetBookmarkWithPageByIDAndUserIDForUpdate :one
-- Same columns as GetBookmarkWithPageByIDAndUserID. FOR UPDATE OF b locks the
-- bookmarks row only: pages rows are shared by every user who bookmarked the
-- same URL, and locking them would make unrelated requests wait.
SELECT
    b.id          AS bookmark_id,
    b.rate,
    b.note,
    b.is_public,
    b.created_at  AS bookmark_created_at,
    b.updated_at  AS bookmark_updated_at,
    p.id          AS page_id,
    p.url         AS page_url,
    p.title       AS page_title,
    p.description AS page_description,
    p.favicon_url AS page_favicon_url
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.id = @id AND b.user_id = @user_id
FOR UPDATE OF b;

-- name: UpdateBookmarkRateNoteAndVisibility :one
-- Unlike UpdateBookmark, it is scoped to the owner and leaves the legacy
-- bookmarks.tags column alone (tags live in bookmark_tags).
UPDATE bookmarks
SET rate       = @rate,
    note       = @note,
    is_public  = @is_public,
    updated_at = NOW()
WHERE id = @id AND user_id = @user_id
RETURNING updated_at;

-- name: DeleteBookmarkByIDAndUserID :exec
DELETE FROM bookmarks WHERE id = @id AND user_id = @user_id;
