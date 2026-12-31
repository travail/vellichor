-- +goose Up
ALTER TABLE verification_tokens
    ADD COLUMN purpose VARCHAR(32) NOT NULL DEFAULT 'signup',
    ADD COLUMN user_id UUID REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE verification_tokens
    ADD CONSTRAINT verification_tokens_purpose_check
        CHECK (purpose IN ('signup', 'password_reset', 'email_change')),
    ADD CONSTRAINT verification_tokens_purpose_user_id_check
        CHECK ((purpose = 'signup' AND user_id IS NULL) OR (purpose <> 'signup' AND user_id IS NOT NULL));

CREATE INDEX idx_verification_tokens_user_id_purpose
    ON verification_tokens (user_id, purpose);

-- +goose Down
DROP INDEX idx_verification_tokens_user_id_purpose;

ALTER TABLE verification_tokens
    DROP CONSTRAINT verification_tokens_purpose_user_id_check,
    DROP CONSTRAINT verification_tokens_purpose_check;

ALTER TABLE verification_tokens
    DROP COLUMN user_id,
    DROP COLUMN purpose;
