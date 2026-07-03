-- name: CreateBookmarkTag :exec
INSERT INTO bookmark_tags (bookmark_id, tag_id) VALUES ($1, $2);

-- name: DeleteBookmarkTagsByBookmarkID :exec
DELETE FROM bookmark_tags WHERE bookmark_id = $1;
