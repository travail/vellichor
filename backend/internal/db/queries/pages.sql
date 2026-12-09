-- name: GetPageByID :one
SELECT * FROM pages WHERE id = $1;

-- name: GetPageByURL :one
SELECT * FROM pages WHERE url = $1;

-- name: GetOrCreatePage :one
-- Unlike UpsertPage, an existing row keeps its metadata (title, description,
-- favicon_url). The no-op DO UPDATE is needed so RETURNING yields the row.
INSERT INTO pages (id, url)
VALUES ($1, $2)
ON CONFLICT (url) DO UPDATE SET url = EXCLUDED.url
RETURNING *;

-- name: UpdatePageMetaIfEmpty :one
-- Fills only the metadata columns that are still NULL, so a page shared by
-- many users never has a stored value overwritten. Pass NULL, not an empty
-- string, for a value that was not found: COALESCE would store '' and the
-- column would no longer count as empty.
UPDATE pages
SET title       = COALESCE(title, sqlc.narg('title')),
    description = COALESCE(description, sqlc.narg('description')),
    favicon_url = COALESCE(favicon_url, sqlc.narg('favicon_url')),
    updated_at  = NOW()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: UpsertPage :one
INSERT INTO pages (id, url, title, description, favicon_url)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (url) DO UPDATE
    SET title       = EXCLUDED.title,
        description = EXCLUDED.description,
        favicon_url = EXCLUDED.favicon_url,
        updated_at  = NOW()
RETURNING *;
