-- +goose Up
CREATE INDEX sos_requests_geom_gist_idx ON sos_requests USING GIST (geom);
CREATE INDEX sos_requests_map_idx ON sos_requests (disaster_id, status, created_at DESC, id DESC);
CREATE INDEX affected_areas_map_idx ON affected_areas (disaster_id, verification_status, created_at DESC, id DESC);

-- +goose Down
DROP INDEX IF EXISTS affected_areas_map_idx;
DROP INDEX IF EXISTS sos_requests_map_idx;
DROP INDEX IF EXISTS sos_requests_geom_gist_idx;
