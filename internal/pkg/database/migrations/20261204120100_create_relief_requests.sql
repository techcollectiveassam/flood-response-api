-- +goose Up
CREATE TYPE relief_request_urgency AS ENUM (
    'low',
    'medium',
    'high'
);

CREATE TYPE relief_request_status AS ENUM (
    'pending',
    'acknowledged',
    'in_progress',
    'resolved',
    'rejected',
    'closed'
);

CREATE TABLE relief_requests (
    id BIGSERIAL PRIMARY KEY,

    ref_id UUID NOT NULL DEFAULT gen_random_uuid(),

    disaster_id INTEGER NOT NULL REFERENCES disasters(id) ON DELETE RESTRICT,
    category_id INTEGER NOT NULL,

    description TEXT,

    urgency relief_request_urgency NOT NULL,
    status relief_request_status NOT NULL DEFAULT 'pending',

    people_count INTEGER,

    location GEOGRAPHY(Point, 4326),

    address TEXT,
    contact_mobile VARCHAR(50),
    requester_name VARCHAR(255),

    created_by VARCHAR(255),

    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,

    -- Ensures the category belongs to the same disaster as the request.
    CONSTRAINT relief_requests_category_disaster_fkey
        FOREIGN KEY (category_id, disaster_id)
        REFERENCES relief_request_categories (id, disaster_id)
        ON DELETE RESTRICT
);

CREATE UNIQUE INDEX relief_requests_ref_id_key
    ON relief_requests (ref_id);

CREATE INDEX relief_requests_disaster_id_idx
    ON relief_requests (disaster_id);

CREATE INDEX relief_requests_category_id_idx
    ON relief_requests (category_id);

CREATE INDEX relief_requests_location_geography_idx
    ON relief_requests USING GIST (location);

-- +goose Down
DROP TABLE IF EXISTS relief_requests;
DROP TYPE IF EXISTS relief_request_urgency;
DROP TYPE IF EXISTS relief_request_status;
