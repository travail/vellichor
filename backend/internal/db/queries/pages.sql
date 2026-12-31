-- name: GetPageByURL :one
SELECT * FROM pages WHERE url = $1;

-- name: GetOrCreatePage :one
-- Keeps an existing page's metadata (title, description, favicon_url, meta_status).
-- Updates updated_at so concurrent orphan cleanup re-evaluating under EvalPlanQual
-- sees the row as recently touched and leaves it alone.
INSERT INTO pages (id, url)
VALUES ($1, $2)
ON CONFLICT (url) DO UPDATE SET
    url        = EXCLUDED.url,
    updated_at = NOW()
RETURNING *;

-- name: ClaimPendingPages :many
-- Atomically leases up to @row_limit pending pages whose retry time has arrived
-- by setting meta_next_retry_at to NOW() + lease_seconds, so concurrent
-- workers and polls never fetch the same page twice and crashed leases expire
-- automatically.
WITH candidates AS (
    SELECT id
    FROM pages
    WHERE meta_status = 'pending'
      AND (meta_next_retry_at IS NULL OR meta_next_retry_at <= NOW())
    ORDER BY meta_next_retry_at NULLS FIRST, created_at ASC
    LIMIT @row_limit
    FOR UPDATE SKIP LOCKED
)
UPDATE pages p
SET meta_next_retry_at = NOW() + make_interval(secs => @lease_seconds::double precision),
    updated_at         = NOW()
FROM candidates c
WHERE p.id = c.id
RETURNING p.*;

-- name: UpdatePageMetaSucceeded :one
-- Updates metadata columns with newly fetched non-NULL values while preserving
-- existing values when a fetched field is NULL. Marks the page as fetched.
-- Pass NULL, not an empty string, for a value that was not found.
UPDATE pages
SET title              = COALESCE(sqlc.narg('title'), title),
    description        = COALESCE(sqlc.narg('description'), description),
    favicon_url        = COALESCE(sqlc.narg('favicon_url'), favicon_url),
    meta_status        = 'fetched',
    meta_attempts      = 0,
    meta_next_retry_at = NULL,
    meta_fetched_at    = NOW(),
    updated_at         = NOW()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: UpdatePageMetaFailed :one
-- Records a failed fetch attempt. Transitions to 'failed' immediately when
-- @permanent is true or once attempts reach @max_attempts; otherwise keeps
-- 'pending' and schedules the next retry using @backoff_seconds (1-indexed
-- by the new attempt count, falling back to the last element, or 600s if empty).
UPDATE pages
SET meta_attempts      = meta_attempts + 1,
    meta_status        = CASE
        WHEN @permanent::boolean OR meta_attempts + 1 >= @max_attempts::smallint THEN 'failed'
        ELSE 'pending'
    END,
    meta_next_retry_at = CASE
        WHEN @permanent::boolean OR meta_attempts + 1 >= @max_attempts::smallint THEN NULL
        ELSE NOW() + make_interval(
            secs => COALESCE(
                (@backoff_seconds::double precision[])[meta_attempts + 1],
                (@backoff_seconds::double precision[])[array_length(@backoff_seconds::double precision[], 1)],
                600.0
            )
        )
    END,
    meta_fetched_at    = NOW(),
    updated_at         = NOW()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: RequestPageMetaRefresh :one
-- Schedules a manual metadata refresh when allowed:
--   - fetched/failed pages after a 1-minute cooldown since meta_fetched_at
--   - pending pages only when waiting on backoff (meta_attempts > 0 and
--     meta_next_retry_at beyond the lease window) after the 1-minute cooldown
-- Returns no rows when skipped due to cooldown, initial queue wait, or active lease.
UPDATE pages
SET meta_status        = 'pending',
    meta_attempts      = 0,
    meta_next_retry_at = NULL,
    updated_at         = NOW()
WHERE id = sqlc.arg('id')
  AND (
        (meta_status IN ('fetched', 'failed')
            AND (meta_fetched_at IS NULL OR meta_fetched_at < NOW() - INTERVAL '1 minute'))
     OR (meta_status = 'pending'
            AND meta_attempts > 0
            AND meta_next_retry_at > NOW() + make_interval(secs => @lease_seconds::double precision)
            AND (meta_fetched_at IS NULL OR meta_fetched_at < NOW() - INTERVAL '1 minute'))
  )
RETURNING *;

-- name: UpdatePageMetaIfEmpty :one
-- Fills only the metadata columns that are still NULL. Used by test fixtures
-- and kept for callers that must not overwrite existing values.
UPDATE pages
SET title       = COALESCE(title, sqlc.narg('title')),
    description = COALESCE(description, sqlc.narg('description')),
    favicon_url = COALESCE(favicon_url, sqlc.narg('favicon_url')),
    updated_at  = NOW()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: DeleteOrphanPages :execrows
-- Deletes pages not referenced by any bookmark whose updated_at is older than
-- @grace_seconds. FOR UPDATE SKIP LOCKED avoids blocking on concurrent writes;
-- paired with updated_at = NOW() in GetOrCreatePage, this prevents deleting a
-- page that is concurrently being bookmarked.
WITH candidates AS (
    SELECT p.id
    FROM pages p
    WHERE NOT EXISTS (
        SELECT 1 FROM bookmarks b WHERE b.page_id = p.id
    )
      AND p.updated_at < NOW() - make_interval(secs => @grace_seconds::double precision)
    FOR UPDATE SKIP LOCKED
)
DELETE FROM pages p
USING candidates c
WHERE p.id = c.id;

-- name: CountPagesByMetaStatus :many
SELECT meta_status, COUNT(*)::bigint AS count
FROM pages
GROUP BY meta_status;
