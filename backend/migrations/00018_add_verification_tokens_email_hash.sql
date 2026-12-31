-- +goose Up
ALTER TABLE verification_tokens
    ADD COLUMN email_hash VARCHAR(64);

CREATE INDEX idx_verification_tokens_signup_email_hash
    ON verification_tokens (email_hash)
    WHERE purpose = 'signup';

-- +goose Down
DROP INDEX idx_verification_tokens_signup_email_hash;

ALTER TABLE verification_tokens
    DROP COLUMN email_hash;
