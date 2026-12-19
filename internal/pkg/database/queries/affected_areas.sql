-- name: CreateAffectedArea :one
INSERT INTO affected_areas (
    description,
    disaster_id,
    location,
    geom,
    latitude,
    longitude,
    severity,
    centroid,
    verification_status
)
VALUES (
    $1,
    $2,
    $3,
    ST_SetSRID(ST_GeomFromGeoJSON(NULLIF($4::text, '')), 4326),
    $5,
    $6,
    $7,
    COALESCE(
        ST_Centroid(ST_SetSRID(ST_GeomFromGeoJSON(NULLIF($4::text, '')), 4326)),
        CASE WHEN ST_MakePoint($6, $5) IS NOT NULL
             THEN ST_SetSRID(ST_MakePoint($6, $5), 4326)
        END
    ),
    $8
)
RETURNING id, ref_id, description, disaster_id, location,
          COALESCE(ST_AsGeoJSON(geom)::text, '') AS geometry,
          latitude, longitude, severity, verification_status, report_count;

-- name: UpdateAreaSeverity :one
UPDATE affected_areas
SET severity = $2::affected_area_severity,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING severity;

-- name: IncrementReportCount :one
UPDATE affected_areas
SET report_count = report_count + 1,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING report_count;

-- name: ListAffectedAreas :many
SELECT a.id, a.ref_id, a.description, a.disaster_id, d.ref_id AS disaster_ref_id, a.location,
       COALESCE(ST_AsGeoJSON(a.geom)::text, '') AS geometry,
       a.latitude, a.longitude, a.severity, a.verification_status, a.report_count,
       COUNT(*) OVER() AS total_count
FROM affected_areas a
JOIN disasters d ON d.id = a.disaster_id
ORDER BY a.created_at DESC
LIMIT $1 OFFSET $2;

-- name: GetAffectedAreaByRefID :one
SELECT a.id, a.ref_id, a.description, a.disaster_id, d.ref_id AS disaster_ref_id, a.location,
       COALESCE(ST_AsGeoJSON(a.geom)::text, '') AS geometry,
       a.latitude, a.longitude, a.severity, a.verification_status, a.report_count
FROM affected_areas a
JOIN disasters d ON d.id = a.disaster_id
WHERE a.ref_id = $1;

-- name: ListAffectedAreasMap :many
-- The `location` label column is deliberately not selected: for text-source
-- reports locationLabel copies the free-text description in verbatim, and the
-- table does not record the source, so the label cannot be shown publicly
-- without risking that disclosure.
SELECT a.ref_id, d.ref_id AS disaster_ref_id,
       CASE
           WHEN a.geom IS NOT NULL
                AND NOT ST_IsEmpty(ST_SimplifyPreserveTopology(a.geom, $7::double precision))
               THEN ST_AsGeoJSON(ST_SimplifyPreserveTopology(a.geom, $7::double precision))::jsonb
           WHEN a.centroid IS NOT NULL
               THEN ST_AsGeoJSON(a.centroid)::jsonb
           WHEN a.geom IS NOT NULL
               THEN ST_AsGeoJSON(a.geom)::jsonb
       END AS geometry,
       a.severity::text AS severity,
       a.verification_status::text AS verification_status,
       a.report_count,
       COUNT(*) OVER () AS matching_total
FROM affected_areas a
JOIN disasters d ON d.id = a.disaster_id
WHERE a.disaster_id = $1
  AND a.verification_status = ANY($2::text[]::affected_area_verification_status[])
  -- Centroid matching applies only to areas without drawn geometry; a
  -- polygon whose centroid merely falls in the viewport (e.g. in a hole)
  -- must not inflate matching_total without intersecting it.
  AND (ST_Intersects(a.geom, ST_MakeEnvelope($3, $4, $5, $6, 4326))
       OR (a.geom IS NULL
           AND ST_Intersects(a.centroid, ST_MakeEnvelope($3, $4, $5, $6, 4326))))
ORDER BY CASE a.severity
             WHEN 'critical' THEN 4
             WHEN 'high' THEN 3
             WHEN 'medium' THEN 2
             WHEN 'low' THEN 1
             ELSE 0
         END DESC,
         a.report_count DESC, a.created_at DESC, a.id DESC
LIMIT $8;
