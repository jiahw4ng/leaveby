-- A saved place is a places row with a saved_label (UC10). Deleting one only
-- clears the label: past trips may refer to the row.

-- name: ListSavedPlaces :many
SELECT p.id, p.saved_label::text AS saved_label, p.label, p.lat, p.lng, p.address, p.postal_code
FROM places p
JOIN users u ON u.id = p.user_id
WHERE u.telegram_user_id = $1 AND p.saved_label IS NOT NULL
ORDER BY p.id;

-- name: CountSavedPlaces :one
SELECT count(*) AS total,
       count(*) FILTER (WHERE lower(saved_label) = lower(sqlc.arg(label)::text)) AS with_label
FROM places
WHERE user_id = sqlc.arg(user_id) AND saved_label IS NOT NULL;

-- name: InsertSavedPlace :one
INSERT INTO places (user_id, saved_label, label, lat, lng, address, postal_code)
VALUES (sqlc.arg(user_id), sqlc.arg(saved_label)::text, sqlc.arg(label), sqlc.arg(lat), sqlc.arg(lng), sqlc.arg(address), sqlc.arg(postal_code))
RETURNING id;

-- name: UnsavePlace :exec
UPDATE places SET saved_label = NULL WHERE id = $1 AND user_id = $2;

-- name: UserHasPlace :one
SELECT EXISTS (SELECT 1 FROM places WHERE id = $1 AND user_id = $2);
