-- name: CreateSOSRequest :one
INSERT INTO sos_requests (
    disaster_id,
    geom,
    reporter_mobile,
    message
)
VALUES (
    $1,
    ST_SetSRID(ST_GeomFromGeoJSON(NULLIF($2::text, '')), 4326),
    $3,
    $4
)
RETURNING id,
          tracking_id,
          disaster_id,
          COALESCE(ST_AsGeoJSON(geom)::text, '') AS geometry,
          reporter_mobile, message, status, report_count, created_at, updated_at;

-- name: FindSOSDuplicate :one
SELECT id,
       tracking_id,
       disaster_id,
       COALESCE(ST_AsGeoJSON(geom)::text, '') AS geometry,
       reporter_mobile, message, status, report_count, created_at, updated_at
FROM sos_requests
WHERE disaster_id = $1
  AND status IN ('reported', 'active')
  AND (
        ($2::text <> '' AND reporter_mobile = $2)
        OR (
            $2::text = ''
            AND geom IS NOT NULL
            AND CASE
                WHEN $3::text <> '' THEN ST_DWithin(
                    geom::geography,
                    ST_SetSRID(ST_GeomFromGeoJSON($3::text), 4326)::geography,
                    $4::double precision
                )
                ELSE FALSE
            END
        )
      )
ORDER BY CASE WHEN $2::text <> '' AND reporter_mobile = $2 THEN 0 ELSE 1 END,
         created_at DESC, id DESC
LIMIT 1;

-- name: IncrementSOSReportCount :one
UPDATE sos_requests
SET report_count = report_count + 1,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id,
          tracking_id,
          disaster_id,
          COALESCE(ST_AsGeoJSON(geom)::text, '') AS geometry,
          reporter_mobile, message, status, report_count, created_at, updated_at;

-- name: ListSOSRequests :many
SELECT id,
       tracking_id,
       disaster_id,
       COALESCE(ST_AsGeoJSON(geom)::text, '') AS geometry,
       reporter_mobile, message, status, report_count, created_at, updated_at,
       COUNT(*) OVER() AS total_count
FROM sos_requests
ORDER BY created_at DESC, id DESC
LIMIT $1 OFFSET $2;

-- name: GetSOSRequestByTrackingID :one
SELECT id,
       tracking_id,
       disaster_id,
       COALESCE(ST_AsGeoJSON(geom)::text, '') AS geometry,
       reporter_mobile, message, status, report_count, created_at, updated_at
FROM sos_requests
WHERE tracking_id = $1;

-- name: ListSOSMapPoints :many
SELECT ROUND(ST_X(geom)::numeric, 3)::double precision AS longitude,
       ROUND(ST_Y(geom)::numeric, 3)::double precision AS latitude,
       status::text AS status,
       report_count,
       created_at,
       COUNT(*) OVER () AS matching_total
FROM sos_requests
WHERE disaster_id = $1
  AND status = ANY($2::text[]::sos_status[])
  AND geom IS NOT NULL
  -- Viewport membership is decided on the masked (~100 m) point, never the
  -- precise geom, so bbox probing cannot reveal more than the 3-decimal
  -- output. The expanded-envelope conjunct only keeps the GiST index useful;
  -- the masked predicate is authoritative for inclusion.
  AND ST_Intersects(geom, ST_MakeEnvelope($3 - 0.001, $4 - 0.001, $5 + 0.001, $6 + 0.001, 4326))
  AND ST_Intersects(
        ST_SetSRID(ST_MakePoint(ROUND(ST_X(geom)::numeric, 3), ROUND(ST_Y(geom)::numeric, 3)), 4326),
        ST_MakeEnvelope($3, $4, $5, $6, 4326))
ORDER BY created_at DESC, id DESC
LIMIT $7;

-- name: ListSOSMapClusters :many
SELECT COUNT(*) AS point_count,
       ROUND(AVG(ST_X(s.geom))::numeric, 3)::double precision AS longitude,
       ROUND(AVG(ST_Y(s.geom))::numeric, 3)::double precision AS latitude,
       CAST(SUM(COUNT(*)) OVER () AS bigint) AS matching_total
FROM (
    -- Cluster membership uses the same masked points as the point query, so
    -- viewport probing cannot recover precise locations at low zoom either.
    SELECT ST_SetSRID(ST_MakePoint(ROUND(ST_X(geom)::numeric, 3), ROUND(ST_Y(geom)::numeric, 3)), 4326) AS geom,
           $7::double precision AS cell
    FROM sos_requests
    WHERE disaster_id = $1
      AND status = ANY($2::text[]::sos_status[])
      AND geom IS NOT NULL
      AND ST_Intersects(geom, ST_MakeEnvelope($3 - 0.001, $4 - 0.001, $5 + 0.001, $6 + 0.001, 4326))
      AND ST_Intersects(
            ST_SetSRID(ST_MakePoint(ROUND(ST_X(geom)::numeric, 3), ROUND(ST_Y(geom)::numeric, 3)), 4326),
            ST_MakeEnvelope($3, $4, $5, $6, 4326))
) s
GROUP BY ST_SnapToGrid(s.geom, s.cell, s.cell)
-- Tie-break on the rounded centroid, then the grid cell itself (unique per
-- group), so LIMIT and the weak ETag over the payload are deterministic.
ORDER BY point_count DESC, longitude, latitude,
         ST_X(ST_SnapToGrid(s.geom, s.cell, s.cell)),
         ST_Y(ST_SnapToGrid(s.geom, s.cell, s.cell))
LIMIT $8;