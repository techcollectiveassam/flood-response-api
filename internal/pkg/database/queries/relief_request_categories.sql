-- name: GetReliefRequestCategory :one
SELECT id, disaster_id, code, name
FROM relief_request_categories
WHERE disaster_id = $1
  AND is_active
  AND deleted_at IS NULL
  AND CASE
      WHEN sqlc.arg(category_code)::text <> '' THEN code = sqlc.arg(category_code)
      ELSE id = sqlc.arg(category_id)
  END
LIMIT 1;
