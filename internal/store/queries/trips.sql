-- Trips keep no itinerary (design: Storing trips). A user's trips are looked
-- up by Telegram user ID, through users.

-- ListUpcomingTrips is the user's trips that are scheduled or under way: past
-- their latest departure, but not yet at their arrival time. A trip that ended
-- with a fallback message is left out: its route no longer arrives on time.
-- name: ListUpcomingTrips :many
SELECT t.id, t.arrive_by, t.route_key, t.latest_departure, t.safe_departure,
       t.first_board_at, t.board_deadline, t.rail_stations, t.alert_at,
       COALESCE(t.recurring_trip_id, 0)::bigint AS recurring_trip_id,
       o.label AS from_label, o.lat AS from_lat, o.lng AS from_lng,
       o.address AS from_address, o.postal_code AS from_postal_code,
       d.label AS to_label, d.lat AS to_lat, d.lng AS to_lng,
       d.address AS to_address, d.postal_code AS to_postal_code
FROM trips t
JOIN users u ON u.id = t.user_id
JOIN places o ON o.id = t.origin_place_id
JOIN places d ON d.id = t.dest_place_id
WHERE u.telegram_user_id = sqlc.arg(telegram_user_id) AND t.arrive_by > sqlc.arg(now)
  AND t.status IN ('scheduled', 'expired') AND t.fallback_sent_at IS NULL
ORDER BY t.latest_departure, t.id;

-- GetTrip is one trip of the user, under the same conditions but for the
-- arrival time, which may have passed.
-- name: GetTrip :one
SELECT t.id, t.arrive_by, t.route_key, t.latest_departure, t.safe_departure,
       t.first_board_at, t.board_deadline, t.rail_stations, t.alert_at,
       COALESCE(t.recurring_trip_id, 0)::bigint AS recurring_trip_id,
       o.label AS from_label, o.lat AS from_lat, o.lng AS from_lng,
       o.address AS from_address, o.postal_code AS from_postal_code,
       d.label AS to_label, d.lat AS to_lat, d.lng AS to_lng,
       d.address AS to_address, d.postal_code AS to_postal_code
FROM trips t
JOIN users u ON u.id = t.user_id
JOIN places o ON o.id = t.origin_place_id
JOIN places d ON d.id = t.dest_place_id
WHERE u.telegram_user_id = sqlc.arg(telegram_user_id) AND t.id = sqlc.arg(trip_id)
  AND t.status IN ('scheduled', 'expired') AND t.fallback_sent_at IS NULL;

-- ListTripsUsingPlace is the user's upcoming trips that start or end at one
-- of their places.
-- name: ListTripsUsingPlace :many
SELECT t.id, t.arrive_by, t.route_key, t.latest_departure, t.safe_departure,
       t.first_board_at, t.board_deadline, t.rail_stations, t.alert_at,
       COALESCE(t.recurring_trip_id, 0)::bigint AS recurring_trip_id,
       o.label AS from_label, o.lat AS from_lat, o.lng AS from_lng,
       o.address AS from_address, o.postal_code AS from_postal_code,
       d.label AS to_label, d.lat AS to_lat, d.lng AS to_lng,
       d.address AS to_address, d.postal_code AS to_postal_code
FROM trips t
JOIN users u ON u.id = t.user_id
JOIN places o ON o.id = t.origin_place_id
JOIN places d ON d.id = t.dest_place_id
WHERE u.telegram_user_id = sqlc.arg(telegram_user_id) AND t.arrive_by > sqlc.arg(now)
  AND t.status IN ('scheduled', 'expired') AND t.fallback_sent_at IS NULL
  AND (t.origin_place_id = sqlc.arg(place_id) OR t.dest_place_id = sqlc.arg(place_id))
ORDER BY t.latest_departure, t.id;

-- LockUser makes other transactions that save a trip or place for the user, or
-- delete a place, wait for this one, so what it checked first still holds.
-- name: LockUser :exec
SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE;

-- CountTripsToCome counts the user's scheduled trips. One whose latest
-- departure has passed is over, though its job may not have expired it yet.
-- name: CountTripsToCome :one
SELECT count(*) FROM trips
WHERE user_id = $1 AND status = 'scheduled' AND latest_departure > now();

-- CancelTrip cancels a trip of the user that is still scheduled.
-- name: CancelTrip :execrows
UPDATE trips SET status = 'cancelled'
WHERE trips.id = sqlc.arg(trip_id) AND status = 'scheduled'
  AND user_id = (SELECT u.id FROM users u WHERE u.telegram_user_id = sqlc.arg(telegram_user_id));

-- name: InsertTrip :one
INSERT INTO trips (user_id, origin_place_id, dest_place_id, arrive_by, route_key,
                   latest_departure, safe_departure, first_board_at, board_deadline,
                   rail_stations, alert_at, recurring_trip_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id;

-- GetTripForRecheck loads a trip by ID for the RecheckTrip job, whatever its
-- status, with what the job needs of its user: where to send messages, the
-- lead time the alert is due by, and the preferences a re-route plans with.
-- name: GetTripForRecheck :one
SELECT t.id, t.status, t.arrive_by, t.route_key, t.latest_departure, t.safe_departure,
       t.first_board_at, t.board_deadline, t.rail_stations, t.alert_at, t.alert_sent_at,
       t.alert_message_id, t.leave_now_sent_at, t.fallback_sent_at, t.plan_version,
       u.telegram_user_id, u.telegram_chat_id, u.lead_minutes,
       u.bus_on, u.mrt_on, u.lrt_on, u.fare_type, u.buffer_minutes, u.max_walk_m,
       COALESCE(t.origin_place_id = u.home_place_id, false)::boolean AS from_home,
       o.label AS from_label, o.lat AS from_lat, o.lng AS from_lng,
       o.address AS from_address, o.postal_code AS from_postal_code,
       d.label AS to_label, d.lat AS to_lat, d.lng AS to_lng,
       d.address AS to_address, d.postal_code AS to_postal_code
FROM trips t
JOIN users u ON u.id = t.user_id
JOIN places o ON o.id = t.origin_place_id
JOIN places d ON d.id = t.dest_place_id
WHERE t.id = $1;

-- MoveAlerts moves the unsent alerts of the user's trips to come to a new
-- lead time, and returns those trips.
-- name: MoveAlerts :many
UPDATE trips
SET alert_at = latest_departure - make_interval(mins => sqlc.arg(lead_minutes)::integer)
WHERE user_id = sqlc.arg(user_id) AND status = 'scheduled'
  AND alert_sent_at IS NULL AND latest_departure > now()
RETURNING id, latest_departure, alert_at;

-- The updates below are the RecheckTrip job's. Each changes nothing if the
-- trip was planned again (ReplanTrip) since the job loaded it.

-- name: MarkAlertSent :execrows
UPDATE trips SET alert_sent_at = $3, alert_message_id = $4 WHERE id = $1 AND plan_version = $2;

-- ExpireTrip ends a scheduled trip whose latest departure has passed. A trip
-- already ended keeps its status.
-- name: ExpireTrip :execrows
UPDATE trips SET status = CASE WHEN status = 'scheduled' THEN 'expired' ELSE status END
WHERE id = $1 AND plan_version = $2;

-- UpdateTripPlan saves what a recheck found: moved times, or a new route.
-- name: UpdateTripPlan :execrows
UPDATE trips
SET route_key = $3, latest_departure = $4, safe_departure = $5, first_board_at = $6,
    board_deadline = $7, rail_stations = $8, alert_at = $9
WHERE id = $1 AND plan_version = $2;

-- ReplanTrip saves a new plan for a scheduled trip whose start or destination
-- moved. Messages already sent were about the old plan, so they are due again.
-- name: ReplanTrip :execrows
UPDATE trips
SET route_key = sqlc.arg(route_key), latest_departure = sqlc.arg(latest_departure), safe_departure = sqlc.narg(safe_departure), first_board_at = sqlc.arg(first_board_at),
    board_deadline = sqlc.narg(board_deadline), rail_stations = sqlc.arg(rail_stations), alert_at = sqlc.arg(alert_at),
    alert_sent_at = NULL, alert_message_id = NULL, leave_now_sent_at = NULL,
    plan_version = plan_version + 1
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND status = 'scheduled'
  AND (origin_place_id = sqlc.arg(place_id)::bigint OR dest_place_id = sqlc.arg(place_id)::bigint);

-- name: MarkLeaveNowSent :execrows
UPDATE trips SET leave_now_sent_at = $3 WHERE id = $1 AND plan_version = $2;

-- name: MarkFallbackSent :execrows
UPDATE trips SET fallback_sent_at = $3 WHERE id = $1 AND plan_version = $2;

-- name: InsertTripCheck :exec
INSERT INTO trip_checks (trip_id, checked_at, kind, live, outcome, latest_departure)
VALUES ($1, $2, $3, $4, $5, $6);
