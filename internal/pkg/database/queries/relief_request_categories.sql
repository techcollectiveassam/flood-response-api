-- name: GetReliefRequestCategoryByCode :one
SELECT id, disaster_id, code, name
FROM relief_request_categories
WHERE disaster_id = $1
  AND code = $2
  AND is_active
  AND deleted_at IS NULL;
