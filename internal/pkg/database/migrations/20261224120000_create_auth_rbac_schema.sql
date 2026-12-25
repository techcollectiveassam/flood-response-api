-- +goose Up
CREATE TYPE organization_type AS ENUM (
    'ngo',
    'government',
    'community_group',
    'other'
);

CREATE TYPE organization_status AS ENUM (
    'pending',
    'approved',
    'rejected',
    'suspended'
);

CREATE TYPE role_scope AS ENUM (
    'tenant',
    'organization',
    'community'
);

CREATE TYPE volunteer_verification_status AS ENUM (
    'pending',
    'verified',
    'rejected'
);

CREATE TYPE organization_membership_status AS ENUM (
    'pending',
    'active',
    'suspended',
    'removed'
);

CREATE TYPE email_verification_purpose AS ENUM (
    'registration',
    'password_reset',
    'email_change'
);

CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,

    email VARCHAR(255) NOT NULL UNIQUE,
    mobile VARCHAR(20) NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,

    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    deleted_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE roles (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(255) NOT NULL,
    scope role_scope NOT NULL,

    UNIQUE (name, scope),
    UNIQUE (id, scope)
);

CREATE TABLE permissions (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(255) NOT NULL UNIQUE,
    description TEXT
);

CREATE TABLE role_permissions (
    role_id BIGINT NOT NULL REFERENCES roles(id),
    permission_id BIGINT NOT NULL REFERENCES permissions(id),

    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE organizations (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(255) NOT NULL,
    type organization_type NOT NULL,
    status organization_status NOT NULL DEFAULT 'pending',
    default_role_id BIGINT NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT fk_organization_default_role
        FOREIGN KEY (default_role_id)
        REFERENCES roles(id)
);

-- Tenant users and administrators
CREATE TABLE tenant_members (
    id BIGSERIAL PRIMARY KEY,

    user_id BIGINT NOT NULL UNIQUE REFERENCES users(id),
    role_id BIGINT NOT NULL REFERENCES roles(id),

    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Volunteer registration
CREATE TABLE volunteers (
    id BIGSERIAL PRIMARY KEY,

    user_id BIGINT NOT NULL UNIQUE REFERENCES users(id),

    verification_status volunteer_verification_status NOT NULL DEFAULT 'pending',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Organization membership and role
CREATE TABLE organization_memberships (
    id BIGSERIAL PRIMARY KEY,

    organization_id BIGINT NOT NULL REFERENCES organizations(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    role_id BIGINT NOT NULL REFERENCES roles(id),

    status organization_membership_status NOT NULL DEFAULT 'pending',

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,

    UNIQUE (organization_id, user_id)
);

CREATE INDEX organization_memberships_user_id_idx
    ON organization_memberships (user_id);

CREATE TABLE email_verification_tokens (
    id BIGSERIAL PRIMARY KEY,

    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    email VARCHAR(255) NOT NULL,
    purpose email_verification_purpose NOT NULL,

    token_hash TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CHECK (purpose <> 'email_change' OR user_id IS NOT NULL)
);

CREATE UNIQUE INDEX email_verification_tokens_token_hash_key
    ON email_verification_tokens (token_hash);
CREATE INDEX email_verification_tokens_user_id_idx
    ON email_verification_tokens (user_id);

CREATE TABLE refresh_tokens (
    id BIGSERIAL PRIMARY KEY,

    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,

    token_hash TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX refresh_tokens_token_hash_key ON refresh_tokens (token_hash);
CREATE INDEX refresh_tokens_user_id_idx ON refresh_tokens (user_id);

-- PostgreSQL does not allow constant values in composite FOREIGN KEY column
-- lists, so role scope is enforced with triggers. Role locks serialize the
-- singleton checks for tenant superuser and organization owner.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION validate_tenant_member_role()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    assigned_name TEXT;
    assigned_scope role_scope;
BEGIN
    SELECT name, scope INTO assigned_name, assigned_scope
    FROM roles
    WHERE id = NEW.role_id
    FOR UPDATE;

    IF assigned_name IS NULL THEN
        RETURN NEW;
    END IF;

    IF assigned_scope <> 'tenant' THEN
        RAISE EXCEPTION 'role % must have tenant scope for tenant_members', NEW.role_id;
    END IF;

    IF assigned_name = 'tenant_superuser' AND EXISTS (
        SELECT 1
        FROM tenant_members
        WHERE role_id = NEW.role_id
          AND id <> NEW.id
    ) THEN
        RAISE EXCEPTION 'only one tenant superuser is allowed'
            USING ERRCODE = '23505';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER tenant_members_role_check
BEFORE INSERT OR UPDATE OF role_id ON tenant_members
FOR EACH ROW
EXECUTE FUNCTION validate_tenant_member_role();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION validate_organization_default_role()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    assigned_name TEXT;
    assigned_scope role_scope;
BEGIN
    SELECT name, scope INTO assigned_name, assigned_scope
    FROM roles
    WHERE id = NEW.default_role_id;

    IF assigned_name IS NULL THEN
        RETURN NEW;
    END IF;

    IF assigned_scope <> 'organization' THEN
        RAISE EXCEPTION 'default role % must have organization scope', NEW.default_role_id;
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER organizations_default_role_check
BEFORE INSERT OR UPDATE OF default_role_id ON organizations
FOR EACH ROW
EXECUTE FUNCTION validate_organization_default_role();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION validate_organization_membership_role()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    assigned_name TEXT;
    assigned_scope role_scope;
BEGIN
    SELECT name, scope INTO assigned_name, assigned_scope
    FROM roles
    WHERE id = NEW.role_id
    FOR UPDATE;

    IF assigned_name IS NULL THEN
        RETURN NEW;
    END IF;

    IF assigned_scope <> 'organization' THEN
        RAISE EXCEPTION 'role % must have organization scope for organization_memberships', NEW.role_id;
    END IF;

    IF assigned_name = 'org_owner' AND EXISTS (
        SELECT 1
        FROM organization_memberships
        WHERE organization_id = NEW.organization_id
          AND role_id = NEW.role_id
          AND id <> NEW.id
    ) THEN
        RAISE EXCEPTION 'only one organization owner is allowed per organization'
            USING ERRCODE = '23505';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER organization_memberships_role_check
BEFORE INSERT OR UPDATE OF role_id, organization_id ON organization_memberships
FOR EACH ROW
EXECUTE FUNCTION validate_organization_membership_role();

-- +goose Down
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS email_verification_tokens;
DROP TABLE IF EXISTS organization_memberships;
DROP TABLE IF EXISTS volunteers;
DROP TABLE IF EXISTS tenant_members;
DROP TABLE IF EXISTS organizations;
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS users;

DROP FUNCTION IF EXISTS validate_organization_membership_role();
DROP FUNCTION IF EXISTS validate_organization_default_role();
DROP FUNCTION IF EXISTS validate_tenant_member_role();

DROP TYPE IF EXISTS organization_membership_status;
DROP TYPE IF EXISTS email_verification_purpose;
DROP TYPE IF EXISTS volunteer_verification_status;
DROP TYPE IF EXISTS role_scope;
DROP TYPE IF EXISTS organization_status;
DROP TYPE IF EXISTS organization_type;
