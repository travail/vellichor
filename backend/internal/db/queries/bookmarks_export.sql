-- name: ListAllBookmarksWithPageByUserID :many
-- Every bookmark of a user with its page, oldest first, without paging. Used by
-- the export. Tags are loaded separately with GetTagsByBookmarkIDs: aggregating
-- them here with array_agg would yield {NULL} for a bookmark without tags.
SELECT
    b.id                                       AS bookmark_id,
    b.created_at                               AS bookmark_created_at,
    b.updated_at                               AS bookmark_updated_at,
    p.url                                      AS page_url,
    COALESCE(b.custom_title, p.title)          AS page_title,
    COALESCE(b.custom_description, p.description) AS page_description
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.user_id = @user_id
ORDER BY b.created_at ASC, b.id ASC;
