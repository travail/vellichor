-- +goose Up
CREATE TABLE bookmarks (
    id         UUID        PRIMARY KEY,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    page_id    UUID        NOT NULL REFERENCES pages(id),
    tags       TEXT,
    rate       SMALLINT    CHECK (rate >= 1 AND rate <= 5),
    is_public  BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE bookmarks;
