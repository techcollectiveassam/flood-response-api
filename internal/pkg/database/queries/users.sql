-- name: CreateUser :one
INSERT INTO users (
    email,
    mobile,
    password_hash
)
VALUES (
    $1,
    $2,
    $3
)
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at;

-- name: GetUserByID :one
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at
FROM users
WHERE id = $1;

-- name: GetUserByEmail :one
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at
FROM users
WHERE email = $1;

-- name: GetUserByMobile :one
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at
FROM users
WHERE mobile = $1;

-- name: ListUsers :many
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at
FROM users
WHERE deleted_at IS NULL
ORDER BY created_at DESC, id DESC;

-- name: UpdateUser :one
UPDATE users
SET email = $2,
    mobile = $3,
    is_active = $4,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at;

-- name: UpdateUserEmailVerifiedAt :one
UPDATE users
SET email_verified_at = CURRENT_TIMESTAMP,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at;

-- name: UpdateUserPassword :one
UPDATE users
SET password_hash = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at;

-- name: DeactivateUser :one
UPDATE users
SET is_active = FALSE,
    deleted_at = CURRENT_TIMESTAMP,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, email_verified_at;
