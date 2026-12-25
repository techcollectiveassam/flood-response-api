-- name: CreatePermission :one
INSERT INTO permissions (
    name,
    description
)
VALUES (
    $1,
    $2
)
RETURNING id, name, description;

-- name: GetPermissionByName :one
SELECT id, name, description
FROM permissions
WHERE name = $1;

-- name: ListPermissions :many
SELECT id, name, description
FROM permissions
ORDER BY name;

-- name: AssignPermissionToRole :one
INSERT INTO role_permissions (
    role_id,
    permission_id
)
VALUES (
    $1,
    $2
)
RETURNING role_id, permission_id;

-- name: RemovePermissionFromRole :exec
DELETE FROM role_permissions
WHERE role_id = $1 AND permission_id = $2;

-- name: ListUserPermissionNames :many
SELECT DISTINCT p.name
FROM (
    SELECT tm.role_id
    FROM tenant_members tm
    WHERE tm.user_id = $1
      AND tm.is_active = TRUE
    UNION
    SELECT om.role_id
    FROM organization_memberships om
    WHERE om.user_id = $1
      AND om.status = 'active'
    UNION
    SELECT r.id
    FROM volunteers v
    JOIN roles r ON r.name = 'volunteer' AND r.scope = 'community'
    WHERE v.user_id = $1
      AND v.is_active = TRUE
) assigned_roles
JOIN role_permissions rp ON rp.role_id = assigned_roles.role_id
JOIN permissions p ON p.id = rp.permission_id
ORDER BY p.name;

-- name: ListUserOrganizationPermissionNames :many
SELECT DISTINCT p.name
FROM organization_memberships m
JOIN role_permissions rp ON rp.role_id = m.role_id
JOIN permissions p ON p.id = rp.permission_id
WHERE m.user_id = $1
  AND m.organization_id = $2
  AND m.status = 'active'
ORDER BY p.name;
