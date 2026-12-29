-- name: CreateTenantMember :one
INSERT INTO tenant_members (
    user_id,
    role_id
)
VALUES (
    $1,
    $2
)
RETURNING id, user_id, role_id, is_active, created_at;

-- name: ExistsTenantSuperuser :one
SELECT EXISTS (
    SELECT 1
    FROM tenant_members tm
    JOIN roles r ON r.id = tm.role_id
    WHERE r.name = 'tenant_superuser'
      AND r.scope = 'tenant'
);

-- name: GetTenantMemberByID :one
SELECT id, user_id, role_id, is_active, created_at
FROM tenant_members
WHERE id = $1;

-- name: GetTenantMemberByUserID :one
SELECT id, user_id, role_id, is_active, created_at
FROM tenant_members
WHERE user_id = $1;

-- name: ListTenantMembers :many
SELECT id, user_id, role_id, is_active, created_at
FROM tenant_members
ORDER BY created_at DESC, id DESC;

-- name: UpdateTenantMemberRole :one
UPDATE tenant_members
SET role_id = $2
WHERE id = $1
RETURNING id, user_id, role_id, is_active, created_at;

-- name: SetTenantMemberActive :one
UPDATE tenant_members
SET is_active = $2
WHERE id = $1
RETURNING id, user_id, role_id, is_active, created_at;

-- name: DeleteTenantMember :exec
DELETE FROM tenant_members
WHERE id = $1;
