-- +goose Up
CREATE TABLE demo_datasets (
    dataset_key     VARCHAR(100) PRIMARY KEY,
    dataset_version VARCHAR(100) NOT NULL,
    source_url      TEXT NOT NULL,
    source_sha256   CHAR(64) NOT NULL,
    seed_sha256     CHAR(64) NOT NULL,
    applied_at      TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    metadata        JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE TABLE demo_records (
    dataset_key VARCHAR(100) NOT NULL
        REFERENCES demo_datasets(dataset_key) ON DELETE CASCADE,
    entity_type VARCHAR(64) NOT NULL,
    entity_id   TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (dataset_key, entity_type, entity_id)
);

CREATE INDEX demo_records_entity_idx ON demo_records (entity_type, entity_id);

-- +goose Down
-- Rows seeded by `make demo-setup` are not created by a migration, so rolling
-- the tracking tables back must remove the tracked rows first. This keeps
-- `make migrate-down` from orphaning demo data in application tables.
DELETE FROM relief_requests
WHERE ref_id IN (
    SELECT entity_id::uuid FROM demo_records WHERE entity_type = 'relief_request'
);

DELETE FROM sos_requests
WHERE tracking_id IN (
    SELECT entity_id::uuid FROM demo_records WHERE entity_type = 'sos_request'
);

DELETE FROM affected_area_reports
WHERE ref_id IN (
    SELECT entity_id::uuid FROM demo_records WHERE entity_type = 'affected_area_report'
);

DELETE FROM affected_areas
WHERE ref_id IN (
    SELECT entity_id::uuid FROM demo_records WHERE entity_type = 'affected_area'
);

DELETE FROM relief_request_categories
WHERE id IN (
    SELECT entity_id::integer FROM demo_records WHERE entity_type = 'relief_request_category'
);

DELETE FROM command_centers
WHERE id IN (
    SELECT entity_id::integer FROM demo_records WHERE entity_type = 'command_center'
);

DELETE FROM disasters
WHERE ref_id IN (
    SELECT entity_id::uuid FROM demo_records WHERE entity_type = 'disaster'
);

DROP INDEX IF EXISTS demo_records_entity_idx;
DROP TABLE IF EXISTS demo_records;
DROP TABLE IF EXISTS demo_datasets;
