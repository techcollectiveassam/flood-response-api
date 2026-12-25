-- name: CreateOrganizationMembership :one
INSERT INTO organization_memberships (
    organization_id,
    user_id,
    role_id
)
VALUES (
    $1,
    $2,
    $3
)
RETURNING id, organization_id, user_id, role_id, status, created_at, updated_at;

-- name: GetOrganizationMembership :one
SELECT id, organization_id, user_id, role_id, status, created_at, updated_at
FROM organization_memberships
WHERE organization_id = $1 AND user_id = $2;

-- name: UpdateOrganizationMembershipRole :one
UPDATE organization_memberships
SET role_id = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE organization_id = $1 AND user_id = $2
RETURNING id, organization_id, user_id, role_id, status, created_at, updated_at;

-- name: UpdateOrganizationMembershipStatus :one
UPDATE organization_memberships
SET status = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE organization_id = $1 AND user_id = $2
RETURNING id, organization_id, user_id, role_id, status, created_at, updated_at;

-- name: ListUserOrganizations :many
SELECT o.id, o.name, o.type, o.status, o.default_role_id, o.created_at, o.updated_at,
       m.role_id, r.name AS role_name, m.status AS membership_status
FROM organization_memberships m
JOIN organizations o ON o.id = m.organization_id
JOIN roles r ON r.id = m.role_id
WHERE m.user_id = $1
ORDER BY o.name, o.id;

-- name: ListOrganizationMembers :many
SELECT u.id, u.email, u.is_active, u.deleted_at, u.created_at, u.updated_at,
       m.id AS membership_id, m.role_id, r.name AS role_name, m.status AS membership_status
FROM organization_memberships m
JOIN users u ON u.id = m.user_id
JOIN roles r ON r.id = m.role_id
WHERE m.organization_id = $1
ORDER BY u.created_at DESC, u.id DESC;

-- name: RemoveOrganizationMembership :exec
DELETE FROM organization_memberships
WHERE organization_id = $1 AND user_id = $2;
