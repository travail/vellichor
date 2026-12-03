-- name: ListTags :many
SELECT * FROM tags
WHERE ($1::text IS NULL OR name LIKE $1 || '%')
ORDER BY name;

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

-- name: IncrementTagBookmarkCount :exec
UPDATE tags SET bookmark_count = bookmark_count + 1, updated_at = NOW()
WHERE id = $1;

-- name: DecrementTagBookmarkCount :exec
UPDATE tags SET bookmark_count = GREATEST(bookmark_count - 1, 0), updated_at = NOW()
WHERE id = $1;

-- name: ListTagsByUserID :many
SELECT t.* FROM tags t
WHERE EXISTS (
    SELECT 1 FROM bookmark_tags bt
    JOIN bookmarks b ON b.id = bt.bookmark_id
    WHERE bt.tag_id = t.id AND b.user_id = @user_id
)
AND starts_with(t.name, @q::text)
ORDER BY t.name;
