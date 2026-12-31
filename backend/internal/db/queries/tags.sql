-- name: GetTagsByBookmarkID :many
SELECT t.* FROM tags t
JOIN bookmark_tags bt ON bt.tag_id = t.id
WHERE bt.bookmark_id = $1
ORDER BY t.name;

-- name: GetOrCreateTag :one
INSERT INTO tags (id, name)
VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
RETURNING *;

-- name: GetOrCreateTags :many
-- Upserts tags in name order to avoid lock-order deadlocks and returns them
-- sorted by the database collation (outer ORDER BY).
WITH upserted AS (
    INSERT INTO tags (id, name)
    SELECT i.id, n.name
    FROM UNNEST(@ids::uuid[]) WITH ORDINALITY AS i(id, ord)
    JOIN UNNEST(@names::text[]) WITH ORDINALITY AS n(name, ord) USING (ord)
    ORDER BY n.name
    ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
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
