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
RETURNING id, user_id, email, purpose, token_hash, expires_at, used_at, created_at, attempts;

-- name: GetEmailVerificationTokenByHashAndPurpose :one
SELECT id, user_id, email, purpose, token_hash, expires_at, used_at, created_at, attempts
FROM email_verification_tokens
WHERE token_hash = $1
  AND purpose = $2;

-- name: UseEmailVerificationToken :one
UPDATE email_verification_tokens
SET used_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND purpose = $2
  AND used_at IS NULL
  AND expires_at > clock_timestamp()
RETURNING id, user_id, email, purpose, token_hash, expires_at, used_at, created_at, attempts;

-- name: GetLatestActiveEmailVerificationToken :one
SELECT id, user_id, email, purpose, token_hash, expires_at, used_at, created_at, attempts
FROM email_verification_tokens
WHERE user_id = $1
  AND email = $2
  AND purpose = $3
  AND used_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: GetLatestEmailVerificationToken :one
SELECT id, user_id, email, purpose, token_hash, expires_at, used_at, created_at, attempts
FROM email_verification_tokens
WHERE user_id = $1
  AND email = $2
  AND purpose = $3
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: InvalidateEmailVerificationTokens :exec
UPDATE email_verification_tokens
SET used_at = CURRENT_TIMESTAMP
WHERE user_id = $1
  AND email = $2
  AND purpose = $3
  AND used_at IS NULL;

-- name: CountEmailVerificationTokensSince :one
SELECT count(*)
FROM email_verification_tokens
WHERE user_id = $1
  AND email = $2
  AND purpose = $3
  AND created_at >= $4;

-- name: RecordFailedEmailVerificationAttempt :one
UPDATE email_verification_tokens
SET attempts = attempts + 1,
    used_at = CASE WHEN attempts + 1 >= $2 THEN CURRENT_TIMESTAMP ELSE used_at END
WHERE id = $1
  AND used_at IS NULL
RETURNING id, user_id, email, purpose, token_hash, expires_at, used_at, created_at, attempts;
