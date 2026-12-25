-- name: CreateRole :one
INSERT INTO roles (
    name,
    scope
)
VALUES (
    $1,
    $2
)
RETURNING id, name, scope;

-- name: GetRoleByID :one
SELECT id, name, scope
FROM roles
WHERE id = $1;

-- name: GetRoleByNameAndScope :one
SELECT id, name, scope
FROM roles
WHERE name = $1 AND scope = $2;

-- name: ListRoles :many
SELECT id, name, scope
FROM roles
ORDER BY scope, name;

-- name: ListRolePermissionNames :many
SELECT p.name
FROM role_permissions rp
JOIN permissions p ON p.id = rp.permission_id
WHERE rp.role_id = $1
ORDER BY p.name;
