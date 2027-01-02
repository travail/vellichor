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
  AND (sqlc.narg('tags')::text[] IS NULL
       OR cardinality(sqlc.narg('tags')::text[]) = 0
       OR (sqlc.arg('tag_mode')::text = 'or' AND EXISTS (
           SELECT 1 FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
           WHERE bt.bookmark_id = b.id AND t.name = ANY(sqlc.narg('tags')::text[])
       ))
       OR (sqlc.arg('tag_mode')::text = 'and' AND (
           SELECT COUNT(DISTINCT t.name) FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
           WHERE bt.bookmark_id = b.id AND t.name = ANY(sqlc.narg('tags')::text[])
       ) = cardinality(sqlc.narg('tags')::text[])))
  AND (sqlc.narg('untagged')::boolean IS NULL
       OR (sqlc.narg('untagged')::boolean IS TRUE AND NOT EXISTS (
           SELECT 1 FROM bookmark_tags bt WHERE bt.bookmark_id = b.id
       ))
       OR (sqlc.narg('untagged')::boolean IS FALSE AND EXISTS (
           SELECT 1 FROM bookmark_tags bt WHERE bt.bookmark_id = b.id
       )))
  AND (sqlc.narg('min_rate')::smallint IS NULL OR b.rate >= sqlc.narg('min_rate'))
  AND (sqlc.narg('is_public')::boolean IS NULL OR b.is_public = sqlc.narg('is_public')::boolean)
  AND (sqlc.narg('is_read')::boolean IS NULL
       OR (sqlc.narg('is_read')::boolean IS TRUE AND b.read_at IS NOT NULL)
       OR (sqlc.narg('is_read')::boolean IS FALSE AND b.read_at IS NULL))
  AND (sqlc.narg('is_archived')::boolean IS NULL
       OR (sqlc.narg('is_archived')::boolean IS TRUE AND b.archived_at IS NOT NULL)
       OR (sqlc.narg('is_archived')::boolean IS FALSE AND b.archived_at IS NULL))
  AND (sqlc.narg('is_pinned')::boolean IS NULL OR b.is_pinned = sqlc.narg('is_pinned')::boolean)
  AND (sqlc.narg('meta_status')::text IS NULL OR p.meta_status = sqlc.narg('meta_status')::text)
  AND (sqlc.narg('domain')::text IS NULL
       OR lower(substring(p.url FROM '^[a-zA-Z][a-zA-Z0-9+.-]*://(?:[^/@?#]+@)?(\[[^\]]+\]|[^/:?#]+)')) = sqlc.narg('domain')::text);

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
  AND (sqlc.narg('tags')::text[] IS NULL
       OR cardinality(sqlc.narg('tags')::text[]) = 0
       OR (sqlc.arg('tag_mode')::text = 'or' AND EXISTS (
           SELECT 1 FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
           WHERE bt.bookmark_id = b.id AND t.name = ANY(sqlc.narg('tags')::text[])
       ))
       OR (sqlc.arg('tag_mode')::text = 'and' AND (
           SELECT COUNT(DISTINCT t.name) FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
           WHERE bt.bookmark_id = b.id AND t.name = ANY(sqlc.narg('tags')::text[])
       ) = cardinality(sqlc.narg('tags')::text[])))
  AND (sqlc.narg('untagged')::boolean IS NULL
       OR (sqlc.narg('untagged')::boolean IS TRUE AND NOT EXISTS (
           SELECT 1 FROM bookmark_tags bt WHERE bt.bookmark_id = b.id
       ))
       OR (sqlc.narg('untagged')::boolean IS FALSE AND EXISTS (
           SELECT 1 FROM bookmark_tags bt WHERE bt.bookmark_id = b.id
       )))
  AND (sqlc.narg('min_rate')::smallint IS NULL OR b.rate >= sqlc.narg('min_rate'))
  AND (sqlc.narg('is_public')::boolean IS NULL OR b.is_public = sqlc.narg('is_public')::boolean)
  AND (sqlc.narg('is_read')::boolean IS NULL
       OR (sqlc.narg('is_read')::boolean IS TRUE AND b.read_at IS NOT NULL)
       OR (sqlc.narg('is_read')::boolean IS FALSE AND b.read_at IS NULL))
  AND (sqlc.narg('is_archived')::boolean IS NULL
       OR (sqlc.narg('is_archived')::boolean IS TRUE AND b.archived_at IS NOT NULL)
       OR (sqlc.narg('is_archived')::boolean IS FALSE AND b.archived_at IS NULL))
  AND (sqlc.narg('is_pinned')::boolean IS NULL OR b.is_pinned = sqlc.narg('is_pinned')::boolean)
  AND (sqlc.narg('meta_status')::text IS NULL OR p.meta_status = sqlc.narg('meta_status')::text)
  AND (sqlc.narg('domain')::text IS NULL
       OR lower(substring(p.url FROM '^[a-zA-Z][a-zA-Z0-9+.-]*://(?:[^/@?#]+@)?(\[[^\]]+\]|[^/:?#]+)')) = sqlc.narg('domain')::text)
ORDER BY
    b.is_pinned DESC,
    CASE WHEN sqlc.arg('sort_by')::text = 'created_asc'  THEN b.created_at END ASC,
    CASE WHEN sqlc.arg('sort_by')::text = 'created_desc' THEN b.created_at END DESC,
    CASE WHEN sqlc.arg('sort_by')::text = 'updated_asc'  THEN b.updated_at END ASC,
    CASE WHEN sqlc.arg('sort_by')::text = 'updated_desc' THEN b.updated_at END DESC,
    CASE WHEN sqlc.arg('sort_by')::text = 'rate_asc'     THEN b.rate END ASC NULLS LAST,
    CASE WHEN sqlc.arg('sort_by')::text = 'rate_desc'    THEN b.rate END DESC NULLS LAST,
    b.created_at DESC,
    b.id DESC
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
