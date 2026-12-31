-- +goose NO TRANSACTION
-- +goose Up
-- CREATE INDEX CONCURRENTLY cannot run inside a transaction. If a build fails
-- midway, PostgreSQL leaves an INVALID index behind and IF NOT EXISTS would
-- silently succeed on retry; see docs/operations.md for recovery via
-- pg_index.indisvalid = false and DROP INDEX CONCURRENTLY.
SET lock_timeout = '5s';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_bookmarks_page_id
    ON bookmarks (page_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_bookmarks_public_user_created_at_id
    ON bookmarks (user_id, created_at DESC, id DESC)
    WHERE is_public;
RESET lock_timeout;

-- +goose Down
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS idx_bookmarks_public_user_created_at_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_bookmarks_page_id;
RESET lock_timeout;
