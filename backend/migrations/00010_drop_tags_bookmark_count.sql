-- +goose Up
ALTER TABLE tags DROP COLUMN bookmark_count;

-- +goose Down
ALTER TABLE tags ADD COLUMN bookmark_count INTEGER NOT NULL DEFAULT 0;
