-- name: CreateBookmarkIfAbsent :one
-- Used by the bookmark import. Unlike CreateBookmark it takes the timestamps
-- (the file's ADD_DATE) and leaves an existing (user_id, page_id) alone: no row
-- comes back when the user has already bookmarked the page. The legacy
-- bookmarks.tags column stays NULL (tags live in bookmark_tags).
INSERT INTO bookmarks (id, user_id, page_id, is_public, created_at, updated_at)
VALUES (@id, @user_id, @page_id, FALSE, @created_at, @created_at)
ON CONFLICT (user_id, page_id) DO NOTHING
RETURNING *;

-- name: IncrementTagBookmarkCountBy :exec
-- Adds n to the count of one tag, for callers that link many bookmarks to the
-- same tag in one transaction.
UPDATE tags SET bookmark_count = bookmark_count + @n::int, updated_at = NOW()
WHERE id = @id;
