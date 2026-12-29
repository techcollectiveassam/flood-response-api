-- +goose Up
INSERT INTO roles (name, scope) VALUES
    ('tenant_superuser', 'tenant'),
    ('org_owner', 'organization'),
    ('org_admin', 'organization'),
    ('volunteer', 'community');

INSERT INTO permissions (name, description) VALUES
    ('organizations:create', 'Create organizations.'),
    ('organizations:update', 'Update organizations in scope.'),
    ('users:manage', 'Invite, create, update, and deactivate users in scope.'),
    ('roles:assign', 'Assign and remove allowed roles in scope.'),
    ('roles:manage', 'Define roles and map permissions to roles.'),
    ('command_center:view', 'View the command center.'),
    ('command_center:manage', 'Create and update command center data.');

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM (VALUES
    ('tenant_superuser', 'organizations:create'),
    ('tenant_superuser', 'organizations:update'),
    ('tenant_superuser', 'users:manage'),
    ('tenant_superuser', 'roles:assign'),
    ('tenant_superuser', 'roles:manage'),
    ('tenant_superuser', 'command_center:view'),
    ('tenant_superuser', 'command_center:manage'),
    ('org_owner', 'organizations:update'),
    ('org_owner', 'users:manage'),
    ('org_owner', 'roles:assign'),
    ('org_owner', 'command_center:view'),
    ('org_admin', 'users:manage'),
    ('org_admin', 'roles:assign'),
    ('org_admin', 'command_center:view'),
    ('volunteer', 'command_center:view')
) AS mapping(role_name, permission_name)
JOIN roles r ON r.name = mapping.role_name
JOIN permissions p ON p.name = mapping.permission_name;

-- +goose Down
DELETE FROM organization_memberships;

DELETE FROM tenant_members;

DELETE FROM organizations;

DELETE FROM role_permissions
WHERE role_id IN (
    SELECT id FROM roles
    WHERE name IN ('tenant_superuser', 'org_owner', 'org_admin', 'volunteer')
)
OR permission_id IN (
    SELECT id FROM permissions
    WHERE name IN (
        'organizations:create',
        'organizations:update',
        'users:manage',
        'roles:assign',
        'roles:manage',
        'command_center:view',
        'command_center:manage'
    )
);

DELETE FROM permissions
WHERE name IN (
    'organizations:create',
    'organizations:update',
    'users:manage',
    'roles:assign',
    'roles:manage',
    'command_center:view',
    'command_center:manage'
);

DELETE FROM roles
WHERE name IN ('tenant_superuser', 'org_owner', 'org_admin', 'volunteer');