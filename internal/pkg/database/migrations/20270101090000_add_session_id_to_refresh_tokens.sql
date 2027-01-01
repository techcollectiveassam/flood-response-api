-- +goose Up
-- Stable per-session identifier that survives refresh-token rotation, so
-- logout can revoke the whole session rather than a single token.
ALTER TABLE refresh_tokens
    ADD COLUMN session_id UUID NOT NULL DEFAULT gen_random_uuid();

CREATE INDEX refresh_tokens_session_id_idx ON refresh_tokens (session_id);

-- +goose Down
DROP INDEX IF EXISTS refresh_tokens_session_id_idx;
ALTER TABLE refresh_tokens DROP COLUMN session_id;
