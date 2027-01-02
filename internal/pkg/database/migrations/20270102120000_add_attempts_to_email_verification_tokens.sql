-- +goose Up
-- Failed redemption attempts per code. The verify endpoint increments this
-- on a wrong code and burns the token (used_at) at the limit, so a 6-digit
-- code cannot be brute-forced within its TTL.
ALTER TABLE email_verification_tokens
    ADD COLUMN attempts INT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE email_verification_tokens DROP COLUMN attempts;
