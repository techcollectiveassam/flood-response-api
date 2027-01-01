-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (
    user_id,
    session_id,
    token_hash,
    expires_at
)
VALUES (
    $1,
    $2,
    $3,
    $4
)
RETURNING id, user_id, session_id, token_hash, expires_at, revoked_at, created_at;

-- name: GetRefreshTokenByHash :one
SELECT id, user_id, session_id, token_hash, expires_at, revoked_at, created_at
FROM refresh_tokens
WHERE token_hash = $1;

-- name: RevokeRefreshToken :one
UPDATE refresh_tokens
SET revoked_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND revoked_at IS NULL
  AND expires_at > CURRENT_TIMESTAMP
RETURNING id, user_id, session_id, token_hash, expires_at, revoked_at, created_at;

-- name: RevokeUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = CURRENT_TIMESTAMP
WHERE user_id = $1
  AND revoked_at IS NULL;

-- name: RevokeSessionRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = CURRENT_TIMESTAMP
WHERE session_id = $1
  AND revoked_at IS NULL;
