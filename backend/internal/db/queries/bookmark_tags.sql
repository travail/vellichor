-- name: CreateBookmarkTag :exec
INSERT INTO bookmark_tags (bookmark_id, tag_id) VALUES ($1, $2);

-- name: CreateBookmarkTags :exec
INSERT INTO bookmark_tags (bookmark_id, tag_id)
SELECT @bookmark_id, UNNEST(@tag_ids::uuid[])
ON CONFLICT (bookmark_id, tag_id) DO NOTHING;

-- name: DeleteBookmarkTag :exec
DELETE FROM bookmark_tags WHERE bookmark_id = $1 AND tag_id = $2;

-- name: DeleteBookmarkTags :exec
DELETE FROM bookmark_tags
WHERE bookmark_id = @bookmark_id
  AND tag_id = ANY(@tag_ids::uuid[]);
