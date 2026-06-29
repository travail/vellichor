-- +goose Up
CREATE TABLE tags (
    id             UUID         PRIMARY KEY,
    name           VARCHAR(100) NOT NULL UNIQUE,
    bookmark_count INTEGER      NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE tags;
