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

-- name: UpsertPage :one
INSERT INTO pages (id, url, title, description, favicon_url)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (url) DO UPDATE
    SET title       = EXCLUDED.title,
        description = EXCLUDED.description,
        favicon_url = EXCLUDED.favicon_url,
        updated_at  = NOW()
RETURNING *;
