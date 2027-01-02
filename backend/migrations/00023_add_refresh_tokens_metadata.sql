-- +goose Up
ALTER TABLE refresh_tokens
    ADD COLUMN user_agent VARCHAR(512) NOT NULL DEFAULT '',
    ADD COLUMN ip_address VARCHAR(45) NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE refresh_tokens
    DROP COLUMN ip_address,
    DROP COLUMN user_agent;
