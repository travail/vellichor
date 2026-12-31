-- +goose Up
ALTER TABLE pages
    ADD COLUMN meta_status        TEXT NOT NULL DEFAULT 'pending'
        CHECK (meta_status IN ('pending', 'fetched', 'failed')),
    ADD COLUMN meta_attempts      SMALLINT NOT NULL DEFAULT 0,
    ADD COLUMN meta_next_retry_at TIMESTAMPTZ,
    ADD COLUMN meta_fetched_at    TIMESTAMPTZ;

UPDATE pages
SET meta_status = 'fetched',
    meta_fetched_at = updated_at
WHERE title IS NOT NULL
   OR description IS NOT NULL
   OR favicon_url IS NOT NULL;

CREATE INDEX idx_pages_meta_pending
    ON pages (meta_next_retry_at NULLS FIRST, created_at)
    WHERE meta_status = 'pending';

ALTER TABLE bookmarks
    ADD COLUMN custom_title       VARCHAR(255),
    ADD COLUMN custom_description TEXT CHECK (char_length(custom_description) <= 1000);

-- +goose Down
ALTER TABLE bookmarks
    DROP COLUMN custom_description,
    DROP COLUMN custom_title;

DROP INDEX IF EXISTS idx_pages_meta_pending;

ALTER TABLE pages
    DROP COLUMN meta_fetched_at,
    DROP COLUMN meta_next_retry_at,
    DROP COLUMN meta_attempts,
    DROP COLUMN meta_status;
