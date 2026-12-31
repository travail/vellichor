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

-- name: LinkTagToBookmarks :many
INSERT INTO bookmark_tags (bookmark_id, tag_id)
SELECT UNNEST(@bookmark_ids::uuid[]), @tag_id
ON CONFLICT (bookmark_id, tag_id) DO NOTHING
RETURNING bookmark_id;

-- name: LinkTagsToBookmarks :many
INSERT INTO bookmark_tags (bookmark_id, tag_id)
SELECT b.bookmark_id, t.tag_id
FROM UNNEST(@bookmark_ids::uuid[]) AS b(bookmark_id)
CROSS JOIN UNNEST(@tag_ids::uuid[]) AS t(tag_id)
ON CONFLICT (bookmark_id, tag_id) DO NOTHING
RETURNING bookmark_id;

-- name: UnlinkTagsFromBookmarks :many
DELETE FROM bookmark_tags
WHERE bookmark_id = ANY(@bookmark_ids::uuid[])
  AND tag_id = ANY(@tag_ids::uuid[])
RETURNING bookmark_id;
