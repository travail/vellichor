-- +goose Up
ALTER TABLE bookmarks
    ADD COLUMN note TEXT CHECK (char_length(note) <= 2000);

-- +goose Down
ALTER TABLE bookmarks DROP COLUMN note;
