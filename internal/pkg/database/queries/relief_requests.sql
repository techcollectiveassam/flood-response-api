-- name: CreateReliefRequest :one
INSERT INTO relief_requests (
    disaster_id,
    category_id,
    description,
    urgency,
    people_count,
    location,
    address,
    contact_mobile,
    requester_name
)
VALUES (
    $1,
    $2,
    $3,
    $4,
    $5,
    CASE
        WHEN NULLIF(sqlc.arg(location)::text, '') IS NOT NULL
        THEN ST_SetSRID(ST_GeomFromGeoJSON(sqlc.arg(location)::text), 4326)::geography
    END,
    $6,
    $7,
    $8
)
RETURNING id,
          ref_id,
          disaster_id,
          category_id,
          description,
          urgency,
          status,
          people_count,
          COALESCE(ST_AsGeoJSON(location::geometry)::text, '') AS location,
          address,
          contact_mobile,
          requester_name,
          created_by,
          created_at,
          updated_at;

-- name: GetReliefRequestByRefID :one
SELECT r.id,
       r.ref_id,
       r.disaster_id,
       d.ref_id AS disaster_ref_id,
       r.category_id,
       c.code AS category_code,
       c.name AS category_name,
       r.description,
       r.urgency,
       r.status,
       r.people_count,
       COALESCE(ST_AsGeoJSON(r.location::geometry)::text, '') AS location,
       r.address,
       r.contact_mobile,
       r.requester_name,
       r.created_by,
       r.created_at,
       r.updated_at
FROM relief_requests r
JOIN disasters d ON d.id = r.disaster_id
JOIN relief_request_categories c ON c.id = r.category_id
WHERE r.ref_id = $1;
