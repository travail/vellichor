-- +goose Up
ALTER TABLE bookmarks DROP COLUMN tags;

-- +goose Down
ALTER TABLE bookmarks ADD COLUMN tags TEXT;
