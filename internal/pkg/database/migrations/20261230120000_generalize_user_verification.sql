-- +goose Up
-- replacing the email-only email_verified_at stamp. 
CREATE TYPE user_verified_via AS ENUM ('email', 'mobile', 'invite', 'manual', 'bootstrap');

ALTER TABLE users
    ADD COLUMN verified_at TIMESTAMPTZ,
    ADD COLUMN verified_via user_verified_via,
    ADD COLUMN verified_by BIGINT REFERENCES users(id) ON DELETE RESTRICT;

ALTER TABLE users DROP COLUMN email_verified_at;

ALTER TABLE users
    ADD CONSTRAINT users_verified_consistency CHECK (
        (verified_at IS NULL AND verified_via IS NULL)
        OR (verified_at IS NOT NULL AND verified_via IS NOT NULL)
    ),
    ADD CONSTRAINT users_verified_by_human_only CHECK (
        (verified_via IN ('manual', 'invite') IS TRUE AND verified_by IS NOT NULL)
        OR (verified_via IN ('manual', 'invite') IS NOT TRUE AND verified_by IS NULL)
    ),
    ADD CONSTRAINT users_verified_by_not_self CHECK (
        verified_by IS NULL OR verified_by <> id
    );

-- Privileged membership now also requires a verified account, not just an
-- email. Missing user: let the FK check report it (23503).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION require_user_email()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    user_email TEXT;
    user_verified_at TIMESTAMPTZ;
BEGIN
    -- FOR UPDATE serializes with non-key user updates that clear email/verified.
    SELECT email, verified_at INTO user_email, user_verified_at
    FROM users WHERE id = NEW.user_id FOR UPDATE;

    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    IF user_email IS NULL OR btrim(user_email) = '' THEN
        RAISE EXCEPTION 'user % has no email; privileged role membership requires an email', NEW.user_id
            USING ERRCODE = '23514';
    END IF;

    IF user_verified_at IS NULL THEN
        RAISE EXCEPTION 'user % is not verified; privileged role membership requires a verified account', NEW.user_id
            USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- Block clearing email OR verification of a privileged member.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_privileged_email_removal()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF (NEW.email IS NOT NULL AND btrim(NEW.email) <> '')
        AND NEW.verified_at IS NOT NULL THEN
        RETURN NEW;
    END IF;

    IF EXISTS (SELECT 1 FROM tenant_members WHERE user_id = NEW.id)
        OR EXISTS (SELECT 1 FROM organization_memberships WHERE user_id = NEW.id) THEN
        RAISE EXCEPTION 'user % has a privileged role membership and requires an email and a verified account', NEW.id
            USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER users_email_required_for_privileged ON users;
CREATE TRIGGER users_email_required_for_privileged
BEFORE UPDATE OF email, verified_at, verified_via ON users
FOR EACH ROW
EXECUTE FUNCTION prevent_privileged_email_removal();

-- +goose Down
DROP TRIGGER IF EXISTS users_email_required_for_privileged ON users;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS users_verified_consistency,
    DROP CONSTRAINT IF EXISTS users_verified_by_human_only,
    DROP CONSTRAINT IF EXISTS users_verified_by_not_self;

ALTER TABLE users ADD COLUMN email_verified_at TIMESTAMPTZ;
UPDATE users SET email_verified_at = verified_at WHERE verified_via IN ('email', 'bootstrap');

ALTER TABLE users DROP COLUMN verified_by;
ALTER TABLE users DROP COLUMN verified_via;
ALTER TABLE users DROP COLUMN verified_at;

DROP TYPE IF EXISTS user_verified_via;

-- Restore the email-only trigger functions.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION require_user_email()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    user_email TEXT;
BEGIN
    SELECT email INTO user_email FROM users WHERE id = NEW.user_id FOR UPDATE;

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
