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
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by;

-- name: GetUserByID :one
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by
FROM users
WHERE id = $1;

-- name: LockUserForUpdate :one
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: GetUserByEmail :one
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by
FROM users
WHERE email = $1;

-- name: GetUserByMobile :one
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by
FROM users
WHERE mobile = $1;

-- name: ListUsers :many
SELECT id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by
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
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by;

-- name: MarkUserVerified :one
UPDATE users
SET verified_at = CURRENT_TIMESTAMP,
    verified_via = $2,
    verified_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND verified_at IS NULL
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by;

-- name: UpdateUserPassword :one
UPDATE users
SET password_hash = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by;

-- name: DeactivateUser :one
UPDATE users
SET is_active = FALSE,
    deleted_at = CURRENT_TIMESTAMP,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, email, mobile, password_hash, is_active, deleted_at, created_at, updated_at, verified_at, verified_via, verified_by;
