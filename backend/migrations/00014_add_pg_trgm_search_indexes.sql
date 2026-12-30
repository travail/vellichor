-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- goose runs migrations inside a transaction by default, so CONCURRENTLY cannot
-- be used here; writes to pages and bookmarks are briefly blocked during build.
CREATE INDEX idx_pages_title_trgm ON pages USING gin (title gin_trgm_ops);
CREATE INDEX idx_pages_description_trgm ON pages USING gin (description gin_trgm_ops);
CREATE INDEX idx_pages_url_trgm ON pages USING gin (url gin_trgm_ops);
CREATE INDEX idx_bookmarks_note_trgm ON bookmarks USING gin (note gin_trgm_ops);

-- +goose Down
-- Keep pg_trgm extension installed to avoid breaking other dependents.
DROP INDEX idx_bookmarks_note_trgm;
DROP INDEX idx_pages_url_trgm;
DROP INDEX idx_pages_description_trgm;
DROP INDEX idx_pages_title_trgm;
