-- +goose Up
UPDATE users u
SET email_verified_at = CURRENT_TIMESTAMP
FROM tenant_members tm
JOIN roles r ON r.id = tm.role_id
WHERE tm.user_id = u.id
  AND tm.is_active = TRUE
  AND r.name = 'tenant_superuser'
  AND r.scope = 'tenant'
  AND u.email_verified_at IS NULL;

-- +goose Down
UPDATE users u
SET email_verified_at = NULL
FROM tenant_members tm
JOIN roles r ON r.id = tm.role_id
WHERE tm.user_id = u.id
  AND tm.is_active = TRUE
  AND r.name = 'tenant_superuser'
  AND r.scope = 'tenant';
