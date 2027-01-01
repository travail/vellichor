-- +goose NO TRANSACTION
-- +goose Up
-- CREATE INDEX CONCURRENTLY cannot run inside a transaction. If a build fails
-- midway, PostgreSQL leaves an INVALID index behind and IF NOT EXISTS would
-- silently succeed on retry; see docs/operations.md for recovery via
-- pg_index.indisvalid = false and DROP INDEX CONCURRENTLY.
SET lock_timeout = '5s';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_bookmarks_user_id_active_pinned_created_at_id
    ON bookmarks (user_id, is_pinned DESC, created_at DESC, id DESC)
    WHERE archived_at IS NULL;
RESET lock_timeout;

-- +goose Down
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS idx_bookmarks_user_id_active_pinned_created_at_id;
RESET lock_timeout;
