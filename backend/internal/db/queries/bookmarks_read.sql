-- name: CountBookmarksByUserID :one
-- The filter conditions must stay identical to ListBookmarksWithPageByUserID so
-- that total matches the listed rows. q is a LIKE pattern (callers escape
-- \, % and _); every filter is skipped when its parameter is NULL.
--
-- The q predicate is split per table so PostgreSQL can combine the pg_trgm GIN
-- indexes on pages(title, description, url) and bookmarks(note) via BitmapOr.
-- custom_title and custom_description are evaluated after filtering by user_id
-- without dedicated pg_trgm indexes, which is acceptable for typical per-user
-- bookmark counts and avoids extra write overhead on bookmarks.
-- For very short patterns (< 3 trigrams) or low selectivity, PostgreSQL may
-- still choose a B-tree or sequential scan.
SELECT count(*)
FROM bookmarks b
JOIN pages p ON p.id = b.page_id
WHERE b.user_id = @user_id
  AND (sqlc.narg('q')::text IS NULL OR (
        b.note               ILIKE '%' || sqlc.narg('q') || '%'
     OR b.custom_title       ILIKE '%' || sqlc.narg('q') || '%'
     OR b.custom_description ILIKE '%' || sqlc.narg('q') || '%'
     OR b.page_id IN (
          SELECT p2.id
          FROM pages p2
          WHERE p2.title       ILIKE '%' || sqlc.narg('q') || '%'
             OR p2.description ILIKE '%' || sqlc.narg('q') || '%'
             OR p2.url         ILIKE '%' || sqlc.narg('q') || '%'
        )))
  AND (sqlc.narg('tag')::text IS NULL OR EXISTS (
        SELECT 1 FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
        WHERE bt.bookmark_id = b.id AND t.name = sqlc.narg('tag')))
  AND (sqlc.narg('min_rate')::smallint IS NULL OR b.rate >= sqlc.narg('min_rate'))
  AND (sqlc.narg('is_read')::boolean IS NULL
       OR (sqlc.narg('is_read')::boolean IS TRUE AND b.read_at IS NOT NULL)
       OR (sqlc.narg('is_read')::boolean IS FALSE AND b.read_at IS NULL))
  AND (sqlc.narg('is_archived')::boolean IS NULL
       OR (sqlc.narg('is_archived')::boolean IS TRUE AND b.archived_at IS NOT NULL)
       OR (sqlc.narg('is_archived')::boolean IS FALSE AND b.archived_at IS NULL))
  AND (sqlc.narg('is_pinned')::boolean IS NULL OR b.is_pinned = sqlc.narg('is_pinned')::boolean);

-- name: ListBookmarksWithPageByUserID :many
-- id is the tie-breaker so that pages stay stable when created_at collides.
-- The filter conditions must stay identical to CountBookmarksByUserID.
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
WHERE b.user_id = @user_id
  AND (sqlc.narg('q')::text IS NULL OR (
        b.note               ILIKE '%' || sqlc.narg('q') || '%'
     OR b.custom_title       ILIKE '%' || sqlc.narg('q') || '%'
     OR b.custom_description ILIKE '%' || sqlc.narg('q') || '%'
     OR b.page_id IN (
          SELECT p2.id
          FROM pages p2
          WHERE p2.title       ILIKE '%' || sqlc.narg('q') || '%'
             OR p2.description ILIKE '%' || sqlc.narg('q') || '%'
             OR p2.url         ILIKE '%' || sqlc.narg('q') || '%'
        )))
  AND (sqlc.narg('tag')::text IS NULL OR EXISTS (
        SELECT 1 FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
        WHERE bt.bookmark_id = b.id AND t.name = sqlc.narg('tag')))
  AND (sqlc.narg('min_rate')::smallint IS NULL OR b.rate >= sqlc.narg('min_rate'))
  AND (sqlc.narg('is_read')::boolean IS NULL
       OR (sqlc.narg('is_read')::boolean IS TRUE AND b.read_at IS NOT NULL)
       OR (sqlc.narg('is_read')::boolean IS FALSE AND b.read_at IS NULL))
  AND (sqlc.narg('is_archived')::boolean IS NULL
       OR (sqlc.narg('is_archived')::boolean IS TRUE AND b.archived_at IS NOT NULL)
       OR (sqlc.narg('is_archived')::boolean IS FALSE AND b.archived_at IS NULL))
  AND (sqlc.narg('is_pinned')::boolean IS NULL OR b.is_pinned = sqlc.narg('is_pinned')::boolean)
ORDER BY b.is_pinned DESC, b.created_at DESC, b.id DESC
LIMIT @row_limit OFFSET @row_offset;

-- name: GetBookmarkWithPageByIDAndUserID :one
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
WHERE b.id = @id AND b.user_id = @user_id;

-- name: CountPublicBookmarksByUserID :one
SELECT count(*) FROM bookmarks WHERE user_id = $1 AND is_public;

-- name: ListPublicBookmarksWithPageByUserID :many
-- Same columns as ListBookmarksWithPageByUserID, restricted to public bookmarks.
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
WHERE b.user_id = @user_id AND b.is_public
ORDER BY b.created_at DESC, b.id DESC
LIMIT @row_limit OFFSET @row_offset;

-- name: GetTagsByBookmarkIDs :many
SELECT bt.bookmark_id, t.id, t.name, t.created_at, t.updated_at
FROM bookmark_tags bt
JOIN tags t ON t.id = bt.tag_id
WHERE bt.bookmark_id = ANY(@bookmark_ids::uuid[])
ORDER BY bt.bookmark_id, t.name;
