-- +goose Up
CREATE TABLE pages (
    id          UUID  PRIMARY KEY,
    url         TEXT  NOT NULL UNIQUE,
    title       VARCHAR(255),
    description TEXT,
    favicon_url TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE pages;
