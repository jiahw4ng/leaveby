-- Recurring trips (UC11), with their places as they are now.

-- name: ListRecurringTrips :many
SELECT r.id, r.arrive_minute, r.days, r.next_arrive_by, r.origin_place_id, r.dest_place_id,
       o.label AS from_label, o.lat AS from_lat, o.lng AS from_lng,
       o.address AS from_address, o.postal_code AS from_postal_code,
       d.label AS to_label, d.lat AS to_lat, d.lng AS to_lng,
       d.address AS to_address, d.postal_code AS to_postal_code
FROM recurring_trips r
JOIN users u ON u.id = r.user_id
JOIN places o ON o.id = r.origin_place_id
JOIN places d ON d.id = r.dest_place_id
WHERE u.telegram_user_id = $1
ORDER BY r.id;

-- name: GetRecurringTrip :one
SELECT r.id, r.arrive_minute, r.days, r.next_arrive_by, r.origin_place_id, r.dest_place_id,
       o.label AS from_label, o.lat AS from_lat, o.lng AS from_lng,
       o.address AS from_address, o.postal_code AS from_postal_code,
       d.label AS to_label, d.lat AS to_lat, d.lng AS to_lng,
       d.address AS to_address, d.postal_code AS to_postal_code,
       u.telegram_user_id
FROM recurring_trips r
JOIN users u ON u.id = r.user_id
JOIN places o ON o.id = r.origin_place_id
JOIN places d ON d.id = r.dest_place_id
WHERE r.id = $1;

-- name: CountRecurringTrips :one
SELECT count(*) FROM recurring_trips WHERE user_id = $1;

-- name: InsertRecurringTrip :one
INSERT INTO recurring_trips (user_id, origin_place_id, dest_place_id, arrive_minute, days, next_arrive_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id;

-- AdvanceRecurringTrip moves on from one arrival to the next. It changes
-- nothing if that was done already.
-- name: AdvanceRecurringTrip :execrows
UPDATE recurring_trips SET next_arrive_by = sqlc.arg(next_arrive_by)
WHERE id = sqlc.arg(id) AND next_arrive_by = sqlc.arg(done);

-- CancelRecurringTrips cancels the trips of a series that are still to leave.
-- name: CancelRecurringTrips :exec
UPDATE trips SET status = 'cancelled'
WHERE recurring_trip_id = $1 AND status = 'scheduled' AND latest_departure > now();

-- name: DeleteRecurringTrip :execrows
DELETE FROM recurring_trips WHERE id = $1 AND user_id = $2;

-- name: GetTripOfArrival :one
SELECT id FROM trips WHERE recurring_trip_id = $1 AND arrive_by = $2;
