-- name: CreateTenant :one
INSERT INTO tenants (
    name,
    description,
    contact_email,
    contact_no
)
VALUES (
    $1,
    $2,
    $3,
    $4
)
RETURNING id, name, description, contact_email, contact_no, created_at, updated_at;

-- name: GetTenant :one
SELECT id, name, description, contact_email, contact_no, created_at, updated_at
FROM tenants
ORDER BY id ASC
LIMIT 1;
