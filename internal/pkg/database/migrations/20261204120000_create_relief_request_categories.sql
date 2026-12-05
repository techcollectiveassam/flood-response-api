-- +goose Up
CREATE TABLE relief_request_categories (
    id SERIAL PRIMARY KEY,

    disaster_id INTEGER NOT NULL REFERENCES disasters(id) ON DELETE RESTRICT,

    code VARCHAR(64) NOT NULL,
    name VARCHAR(255) NOT NULL,
    description TEXT,

    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ,

    UNIQUE (disaster_id, code),

    -- Required for the composite FK from relief_requests, ensuring a request's
    -- category belongs to the same disaster as the request.
    UNIQUE (id, disaster_id)
);

-- Names can be reused after a category is soft-deleted.
CREATE UNIQUE INDEX relief_request_categories_disaster_name_key
    ON relief_request_categories (disaster_id, name)
    WHERE deleted_at IS NULL;

CREATE INDEX relief_request_categories_disaster_active_idx
    ON relief_request_categories (disaster_id, is_active)
    WHERE deleted_at IS NULL;

-- Category codes are immutable once created.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_relief_request_category_code_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.code IS DISTINCT FROM OLD.code THEN
        RAISE EXCEPTION 'relief_request_categories.code is immutable';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER relief_request_categories_code_immutable
BEFORE UPDATE ON relief_request_categories
FOR EACH ROW
EXECUTE FUNCTION prevent_relief_request_category_code_change();

-- +goose Down
DROP TRIGGER IF EXISTS relief_request_categories_code_immutable ON relief_request_categories;
DROP TABLE IF EXISTS relief_request_categories;
DROP FUNCTION IF EXISTS prevent_relief_request_category_code_change();
