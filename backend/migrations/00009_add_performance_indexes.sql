-- +goose Up
CREATE INDEX idx_bookmarks_user_id_created_at_id ON bookmarks (user_id, created_at DESC, id DESC);
CREATE INDEX idx_bookmark_tags_tag_id ON bookmark_tags (tag_id);
CREATE INDEX idx_verification_tokens_expires_at ON verification_tokens (expires_at);

-- +goose Down
DROP INDEX idx_verification_tokens_expires_at;
DROP INDEX idx_bookmark_tags_tag_id;
DROP INDEX idx_bookmarks_user_id_created_at_id;
