-- name: ListFirstBookmarksForExportByUserID :many
-- First page of a user's bookmarks for streaming export, oldest first.
-- Tags are loaded separately per page with GetTagsByBookmarkIDs: aggregating
-- them here with array_agg would yield {NULL} for a bookmark without tags.
SELECT
    b.id                                          AS bookmark_id,
    b.created_at                                  AS bookmark_created_at,
    b.updated_at                                  AS bookmark_updated_at,
    p.url                                         AS page_url,
    COALESCE(b.custom_title, p.title)             AS page_title,
    COALESCE(b.custom_description, p.description) AS page_description
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.user_id = @user_id
ORDER BY b.created_at ASC, b.id ASC
LIMIT @page_size;

-- name: ListNextBookmarksForExportByUserID :many
-- Subsequent pages of a user's bookmarks after the given (created_at, id) cursor.
SELECT
    b.id                                          AS bookmark_id,
    b.created_at                                  AS bookmark_created_at,
    b.updated_at                                  AS bookmark_updated_at,
    p.url                                         AS page_url,
    COALESCE(b.custom_title, p.title)             AS page_title,
    COALESCE(b.custom_description, p.description) AS page_description
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.user_id = @user_id
  AND (b.created_at, b.id) > (@after_created_at::timestamptz, @after_id::uuid)
ORDER BY b.created_at ASC, b.id ASC
LIMIT @page_size;
