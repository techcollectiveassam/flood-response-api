-- name: CreateVolunteer :one
INSERT INTO volunteers (
    user_id
)
VALUES (
    $1
)
RETURNING id, user_id, verification_status, is_active, created_at;

-- name: GetVolunteerByUserID :one
SELECT id, user_id, verification_status, is_active, created_at
FROM volunteers
WHERE user_id = $1;

-- name: ListVolunteers :many
SELECT id, user_id, verification_status, is_active, created_at
FROM volunteers
ORDER BY created_at DESC, id DESC;

-- name: UpdateVolunteerVerificationStatus :one
UPDATE volunteers
SET verification_status = $2
WHERE user_id = $1
RETURNING id, user_id, verification_status, is_active, created_at;

-- name: SetVolunteerActive :one
UPDATE volunteers
SET is_active = $2
WHERE user_id = $1
RETURNING id, user_id, verification_status, is_active, created_at;
