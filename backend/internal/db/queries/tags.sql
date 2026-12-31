-- name: GetTagsByBookmarkID :many
SELECT t.* FROM tags t
JOIN bookmark_tags bt ON bt.tag_id = t.id
WHERE bt.bookmark_id = $1
ORDER BY t.name;

-- name: GetOrCreateTag :one
INSERT INTO tags (id, name)
VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE SET
    name       = EXCLUDED.name,
    updated_at = NOW()
RETURNING *;

-- name: GetOrCreateTags :many
-- Upserts tags in name order to avoid lock-order deadlocks and returns them
-- sorted by the database collation (outer ORDER BY). Updates updated_at so
-- concurrent orphan cleanup re-evaluating under EvalPlanQual leaves the tag
-- alone instead of cascading away a newly inserted bookmark_tags row.
WITH upserted AS (
    INSERT INTO tags (id, name)
    SELECT i.id, n.name
    FROM UNNEST(@ids::uuid[]) WITH ORDINALITY AS i(id, ord)
    JOIN UNNEST(@names::text[]) WITH ORDINALITY AS n(name, ord) USING (ord)
    ORDER BY n.name
    ON CONFLICT (name) DO UPDATE SET
        name       = EXCLUDED.name,
        updated_at = NOW()
    RETURNING *
)
SELECT * FROM upserted ORDER BY name;

-- name: ListTagsByUserID :many
SELECT t.* FROM tags t
WHERE EXISTS (
    SELECT 1 FROM bookmark_tags bt
    JOIN bookmarks b ON b.id = bt.bookmark_id
    WHERE bt.tag_id = t.id AND b.user_id = @user_id
)
AND starts_with(t.name, @q::text)
ORDER BY t.name;

-- name: DeleteOrphanTags :execrows
-- Deletes tags not referenced by any bookmark_tags row whose updated_at is
-- older than @grace_seconds. FOR UPDATE SKIP LOCKED avoids blocking on
-- concurrent writes; paired with updated_at = NOW() in GetOrCreateTag(s), this
-- prevents deleting a tag that is concurrently being linked (which would
-- silently cascade-delete the new bookmark_tags row).
WITH candidates AS (
    SELECT t.id
    FROM tags t
    WHERE NOT EXISTS (
        SELECT 1 FROM bookmark_tags bt WHERE bt.tag_id = t.id
    )
      AND t.updated_at < NOW() - make_interval(secs => @grace_seconds::double precision)
    FOR UPDATE SKIP LOCKED
)
DELETE FROM tags t
USING candidates c
WHERE t.id = c.id;

-- name: ListManagedTagsByUserIDByName :many
SELECT
    t.id,
    t.name,
    COUNT(bt.bookmark_id)::bigint AS bookmark_count,
    t.created_at,
    t.updated_at
FROM tags t
JOIN bookmark_tags bt ON bt.tag_id = t.id
JOIN bookmarks b ON b.id = bt.bookmark_id
WHERE b.user_id = @user_id
  AND (@pattern::text = '' OR t.name ILIKE @pattern::text ESCAPE '\')
GROUP BY t.id
ORDER BY t.name ASC;

-- name: ListManagedTagsByUserIDByCount :many
SELECT
    t.id,
    t.name,
    COUNT(bt.bookmark_id)::bigint AS bookmark_count,
    t.created_at,
    t.updated_at
FROM tags t
JOIN bookmark_tags bt ON bt.tag_id = t.id
JOIN bookmarks b ON b.id = bt.bookmark_id
WHERE b.user_id = @user_id
  AND (@pattern::text = '' OR t.name ILIKE @pattern::text ESCAPE '\')
GROUP BY t.id
ORDER BY bookmark_count DESC, t.name ASC;

-- name: GetManagedTagByIDAndUserID :one
SELECT
    t.id,
    t.name,
    COUNT(bt.bookmark_id)::bigint AS bookmark_count,
    t.created_at,
    t.updated_at
FROM tags t
JOIN bookmark_tags bt ON bt.tag_id = t.id
JOIN bookmarks b ON b.id = bt.bookmark_id
WHERE t.id = @tag_id AND b.user_id = @user_id
GROUP BY t.id;

-- name: GetTagsByNames :many
SELECT * FROM tags
WHERE name = ANY(@names::text[])
ORDER BY name;

-- name: GetTagsByIDsAndUserID :many
SELECT t.* FROM tags t
WHERE t.id = ANY(@tag_ids::uuid[])
  AND EXISTS (
      SELECT 1 FROM bookmark_tags bt
      JOIN bookmarks b ON b.id = bt.bookmark_id
      WHERE bt.tag_id = t.id AND b.user_id = @user_id
  )
ORDER BY t.name;

-- name: GetTagByNameAndUserID :one
SELECT t.* FROM tags t
WHERE t.name = @name
  AND EXISTS (
      SELECT 1 FROM bookmark_tags bt
      JOIN bookmarks b ON b.id = bt.bookmark_id
      WHERE bt.tag_id = t.id AND b.user_id = @user_id
  );
