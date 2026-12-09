-- +goose Up
ALTER TABLE bookmarks
    ADD CONSTRAINT bookmarks_user_id_page_id_key UNIQUE (user_id, page_id);

-- +goose Down
ALTER TABLE bookmarks DROP CONSTRAINT bookmarks_user_id_page_id_key;
