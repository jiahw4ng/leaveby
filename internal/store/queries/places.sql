-- A saved place is a places row with a saved_label (UC10). Deleting one only
-- clears the label: past trips may refer to the row.

-- name: ListSavedPlaces :many
SELECT p.id, p.saved_label::text AS saved_label, p.label, p.lat, p.lng, p.address, p.postal_code
FROM places p
JOIN users u ON u.id = p.user_id
WHERE u.telegram_user_id = $1 AND p.saved_label IS NOT NULL
ORDER BY p.id;

-- CountSavedPlaces counts the user's saved places, and those but except_id
-- with a label.
-- name: CountSavedPlaces :one
SELECT count(*) AS total,
       count(*) FILTER (WHERE lower(saved_label) = lower(sqlc.arg(label)::text) AND id <> sqlc.arg(except_id)) AS with_label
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

-- name: RenamePlace :execrows
UPDATE places SET saved_label = sqlc.arg(saved_label)::text
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND saved_label IS NOT NULL;

-- DetachTrips gives the trips that start or end at a place, but those in
-- kept, a copy of it of their own, so that moving the place leaves them as
-- they were.
-- name: DetachTrips :exec
WITH copy AS (
    INSERT INTO places (user_id, label, lat, lng, address, postal_code)
    SELECT p.user_id, p.label, p.lat, p.lng, p.address, p.postal_code
    FROM places p
    WHERE p.id = sqlc.arg(place_id) AND p.user_id = sqlc.arg(user_id)
      AND EXISTS (SELECT 1 FROM trips t
                  WHERE (t.origin_place_id = p.id OR t.dest_place_id = p.id)
                    AND t.id <> ALL(sqlc.arg(kept)::bigint[]))
    RETURNING id
)
UPDATE trips t
SET origin_place_id = CASE WHEN t.origin_place_id = sqlc.arg(place_id) THEN copy.id ELSE t.origin_place_id END,
    dest_place_id   = CASE WHEN t.dest_place_id = sqlc.arg(place_id) THEN copy.id ELSE t.dest_place_id END
FROM copy
WHERE (t.origin_place_id = sqlc.arg(place_id) OR t.dest_place_id = sqlc.arg(place_id))
  AND t.id <> ALL(sqlc.arg(kept)::bigint[]);

-- MovePlace changes where the user's home or a saved place is.
-- name: MovePlace :execrows
UPDATE places p SET label = $3, lat = $4, lng = $5, address = $6, postal_code = $7
WHERE p.id = $1 AND p.user_id = $2
  AND (p.saved_label IS NOT NULL OR p.id = (SELECT u.home_place_id FROM users u WHERE u.id = $2));
