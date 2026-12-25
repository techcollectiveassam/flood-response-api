-- name: CreateOrganization :one
INSERT INTO organizations (
    name,
    type,
    default_role_id
)
VALUES (
    $1,
    $2,
    $3
)
RETURNING id, name, type, status, default_role_id, created_at, updated_at;

-- name: GetOrganizationByID :one
SELECT id, name, type, status, default_role_id, created_at, updated_at
FROM organizations
WHERE id = $1;

-- name: ListOrganizations :many
SELECT id, name, type, status, default_role_id, created_at, updated_at
FROM organizations
ORDER BY name, id;

-- name: UpdateOrganization :one
UPDATE organizations
SET name = $2,
    type = $3,
    status = $4,
    default_role_id = $5,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, name, type, status, default_role_id, created_at, updated_at;
