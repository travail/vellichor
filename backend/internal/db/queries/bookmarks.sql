-- name: CreateBookmark :one
INSERT INTO bookmarks (id, user_id, page_id, rate, note, custom_title, custom_description, is_public)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetBookmarkIDByUserIDAndPageID :one
SELECT id FROM bookmarks
WHERE user_id = @user_id AND page_id = @page_id;

-- name: GetBookmarkIDByUserIDAndURLs :one
SELECT b.id FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.user_id = @user_id AND p.url = ANY(@urls::text[])
ORDER BY b.created_at ASC, b.id ASC
LIMIT 1;

-- name: GetBookmarkWithPageByIDAndUserIDForUpdate :one
-- Same columns as GetBookmarkWithPageByIDAndUserID. FOR UPDATE OF b locks the
-- bookmarks row only: pages rows are shared by every user who bookmarked the
-- same URL, and locking them would make unrelated requests wait.
SELECT
    b.id                 AS bookmark_id,
    b.rate,
    b.note,
    b.custom_title,
    b.custom_description,
    b.is_public,
    b.read_at,
    b.archived_at,
    b.is_pinned,
    b.created_at         AS bookmark_created_at,
    b.updated_at         AS bookmark_updated_at,
    p.id                 AS page_id,
    p.url                AS page_url,
    p.title              AS page_title,
    p.description        AS page_description,
    p.favicon_url        AS page_favicon_url,
    p.meta_status        AS page_meta_status
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.id = @id AND b.user_id = @user_id
FOR UPDATE OF b;

-- name: GetBookmarkWithPageByUserIDAndURLsForUpdate :one
-- Finds the oldest existing bookmark matching any candidate URL and locks only
-- the bookmarks row so concurrent imports can safely merge or skip.
SELECT
    b.id                 AS bookmark_id,
    b.rate,
    b.note,
    b.custom_title,
    b.custom_description,
    b.is_public,
    b.created_at         AS bookmark_created_at,
    b.updated_at         AS bookmark_updated_at,
    p.id                 AS page_id,
    p.url                AS page_url,
    p.title              AS page_title,
    p.description        AS page_description,
    p.favicon_url        AS page_favicon_url,
    p.meta_status        AS page_meta_status
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.user_id = @user_id AND p.url = ANY(@urls::text[])
ORDER BY b.created_at ASC, b.id ASC
LIMIT 1
FOR UPDATE OF b;

-- name: GetBookmarkWithPageByUserIDAndURLForUpdate :one
-- Finds an existing bookmark by owner and normalized page URL and locks only
-- the bookmarks row so concurrent imports can safely merge or skip.
SELECT
    b.id                 AS bookmark_id,
    b.rate,
    b.note,
    b.custom_title,
    b.custom_description,
    b.is_public,
    b.created_at         AS bookmark_created_at,
    b.updated_at         AS bookmark_updated_at,
    p.id                 AS page_id,
    p.url                AS page_url,
    p.title              AS page_title,
    p.description        AS page_description,
    p.favicon_url        AS page_favicon_url,
    p.meta_status        AS page_meta_status
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.user_id = @user_id AND p.url = @url
FOR UPDATE OF b;

-- name: UpdateBookmarkRateNoteAndVisibility :one
-- Updates the owner-scoped mutable fields of a bookmark. Tags live in bookmark_tags.
UPDATE bookmarks
SET rate               = @rate,
    note               = @note,
    custom_title       = @custom_title,
    custom_description = @custom_description,
    is_public          = @is_public,
    updated_at         = NOW()
WHERE id = @id AND user_id = @user_id
RETURNING updated_at;

-- name: UpdateBookmarkStatus :one
-- Updates owner-only reading queue flags (read_at, archived_at, is_pinned)
-- and returns the bookmark joined with its page. Existing timestamps are
-- preserved when setting is_read/is_archived to true.
UPDATE bookmarks b
SET read_at = CASE
        WHEN sqlc.narg('is_read')::boolean IS NULL THEN b.read_at
        WHEN sqlc.narg('is_read')::boolean THEN COALESCE(b.read_at, NOW())
        ELSE NULL
    END,
    archived_at = CASE
        WHEN sqlc.narg('is_archived')::boolean IS NULL THEN b.archived_at
        WHEN sqlc.narg('is_archived')::boolean THEN COALESCE(b.archived_at, NOW())
        ELSE NULL
    END,
    is_pinned = COALESCE(sqlc.narg('is_pinned')::boolean, b.is_pinned),
    updated_at = NOW()
FROM pages p
WHERE b.id = @id
  AND b.user_id = @user_id
  AND p.id = b.page_id
RETURNING
    b.id                 AS bookmark_id,
    b.rate,
    b.note,
    b.custom_title,
    b.custom_description,
    b.is_public,
    b.read_at,
    b.archived_at,
    b.is_pinned,
    b.created_at         AS bookmark_created_at,
    b.updated_at         AS bookmark_updated_at,
    p.id                 AS page_id,
    p.url                AS page_url,
    p.title              AS page_title,
    p.description        AS page_description,
    p.favicon_url        AS page_favicon_url,
    p.meta_status        AS page_meta_status;

-- name: DeleteBookmarkByIDAndUserID :execrows
DELETE FROM bookmarks WHERE id = @id AND user_id = @user_id;

-- name: LockBookmarkIDsByIDsAndUserID :many
SELECT id FROM bookmarks
WHERE user_id = @user_id AND id = ANY(@ids::uuid[])
ORDER BY id
FOR UPDATE;

-- name: LockBookmarkIDsByTagIDsAndUserID :many
SELECT b.id FROM bookmarks b
WHERE b.user_id = @user_id
  AND EXISTS (
      SELECT 1 FROM bookmark_tags bt
      WHERE bt.bookmark_id = b.id
        AND bt.tag_id = ANY(@tag_ids::uuid[])
  )
ORDER BY b.id
FOR UPDATE;

-- name: TouchBookmarksUpdatedAt :exec
UPDATE bookmarks
SET updated_at = NOW()
WHERE user_id = @user_id AND id = ANY(@ids::uuid[]);

-- name: BulkUpdateBookmarkVisibility :execrows
UPDATE bookmarks
SET is_public  = @is_public,
    updated_at = NOW()
WHERE user_id = @user_id
  AND id = ANY(@ids::uuid[])
  AND is_public IS DISTINCT FROM @is_public;

-- name: BulkDeleteBookmarks :execrows
DELETE FROM bookmarks
WHERE user_id = @user_id AND id = ANY(@ids::uuid[]);
