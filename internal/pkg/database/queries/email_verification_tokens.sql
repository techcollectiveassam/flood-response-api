-- name: CreateEmailVerificationToken :one
INSERT INTO email_verification_tokens (
    user_id,
    email,
    purpose,
    token_hash,
    expires_at
)
VALUES (
    $1,
    $2,
    $3,
    $4,
    $5
)
RETURNING id, user_id, email, purpose, token_hash, expires_at, used_at, created_at;

-- name: GetEmailVerificationTokenByHashAndPurpose :one
SELECT id, user_id, email, purpose, token_hash, expires_at, used_at, created_at
FROM email_verification_tokens
WHERE token_hash = $1
  AND purpose = $2;

-- name: UseEmailVerificationToken :one
UPDATE email_verification_tokens
SET used_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND purpose = $2
  AND used_at IS NULL
  AND expires_at > CURRENT_TIMESTAMP
RETURNING id, user_id, email, purpose, token_hash, expires_at, used_at, created_at;
