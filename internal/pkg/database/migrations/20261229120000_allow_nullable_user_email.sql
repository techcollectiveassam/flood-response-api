-- +goose Up
-- Email stays on users (identity-level login identifier), but becomes
-- optional: volunteers may register with mobile only. Privileged roles
-- (tenant_members, organization_memberships) still require an email,
-- enforced by triggers below (cross-table rule, like the role-scope checks).
ALTER TABLE users ALTER COLUMN email DROP NOT NULL;

ALTER TABLE users DROP CONSTRAINT users_email_key;

CREATE UNIQUE INDEX users_email_key ON users (email) WHERE email IS NOT NULL;

ALTER TABLE users
    ADD CONSTRAINT users_email_nonempty CHECK (email IS NULL OR btrim(email) <> '');

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION require_user_email()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    user_email TEXT;
BEGIN
    -- FOR UPDATE serializes with non-key user updates that clear email.
    SELECT email INTO user_email FROM users WHERE id = NEW.user_id FOR UPDATE;

    -- Missing user: let the foreign-key check report it (23503), not us.
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    IF user_email IS NULL OR btrim(user_email) = '' THEN
        RAISE EXCEPTION 'user % has no email; privileged role membership requires an email', NEW.user_id
            USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER tenant_members_email_required
BEFORE INSERT OR UPDATE OF user_id ON tenant_members
FOR EACH ROW
EXECUTE FUNCTION require_user_email();

CREATE TRIGGER organization_memberships_email_required
BEFORE INSERT OR UPDATE OF user_id ON organization_memberships
FOR EACH ROW
EXECUTE FUNCTION require_user_email();

-- Block clearing (or blanking) the email of a user who already holds a
-- privileged membership: membership triggers alone would be bypassed by
-- a later UPDATE on users.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_privileged_email_removal()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.email IS NOT NULL AND btrim(NEW.email) <> '' THEN
        RETURN NEW;
    END IF;

    IF EXISTS (SELECT 1 FROM tenant_members WHERE user_id = NEW.id)
        OR EXISTS (SELECT 1 FROM organization_memberships WHERE user_id = NEW.id) THEN
        RAISE EXCEPTION 'user % has a privileged role membership and requires an email', NEW.id
            USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER users_email_required_for_privileged
BEFORE UPDATE OF email ON users
FOR EACH ROW
EXECUTE FUNCTION prevent_privileged_email_removal();

-- +goose Down
DROP TRIGGER IF EXISTS users_email_required_for_privileged ON users;
DROP FUNCTION IF EXISTS prevent_privileged_email_removal();

DROP TRIGGER IF EXISTS tenant_members_email_required ON tenant_members;
DROP TRIGGER IF EXISTS organization_memberships_email_required ON organization_memberships;
DROP FUNCTION IF EXISTS require_user_email();

ALTER TABLE users DROP CONSTRAINT users_email_nonempty;

DROP INDEX users_email_key;

-- Fails while any user has a NULL email: SET NOT NULL has no value to fill.
-- Rolling back therefore requires a data decision first (delete or assign
-- emails to mobile-only accounts). The UNIQUE constraint itself tolerates
-- any number of NULLs.
ALTER TABLE users
    ADD CONSTRAINT users_email_key UNIQUE (email);

ALTER TABLE users ALTER COLUMN email SET NOT NULL;
