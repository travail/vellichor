-- name: CountBookmarksByUserID :one
SELECT count(*) FROM bookmarks WHERE user_id = $1;

-- name: ListBookmarksWithPageByUserID :many
-- id is the tie-breaker so that pages stay stable when created_at collides.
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
WHERE b.user_id = @user_id
ORDER BY b.created_at DESC, b.id DESC
LIMIT @row_limit OFFSET @row_offset;

-- name: GetBookmarkWithPageByIDAndUserID :one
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
WHERE b.id = @id AND b.user_id = @user_id;

-- name: CountPublicBookmarksByUserID :one
SELECT count(*) FROM bookmarks WHERE user_id = $1 AND is_public;

-- name: ListPublicBookmarksWithPageByUserID :many
-- Same columns as ListBookmarksWithPageByUserID, restricted to public bookmarks.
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
WHERE b.user_id = @user_id AND b.is_public
ORDER BY b.created_at DESC, b.id DESC
LIMIT @row_limit OFFSET @row_offset;

-- name: GetTagsByBookmarkIDs :many
SELECT bt.bookmark_id, t.id, t.name, t.created_at, t.updated_at
FROM bookmark_tags bt
JOIN tags t ON t.id = bt.tag_id
WHERE bt.bookmark_id = ANY(@bookmark_ids::uuid[])
ORDER BY bt.bookmark_id, t.name;
