-- +goose Up
ALTER TABLE bookmarks
    ADD COLUMN read_at     TIMESTAMPTZ,
    ADD COLUMN archived_at TIMESTAMPTZ,
    ADD COLUMN is_pinned   BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE bookmarks
    DROP COLUMN IF EXISTS is_pinned,
    DROP COLUMN IF EXISTS archived_at,
    DROP COLUMN IF EXISTS read_at;
