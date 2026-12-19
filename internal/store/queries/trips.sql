-- Trips keep no itinerary (design: Storing trips). A user's current trip is
-- looked up by Telegram user ID, through users.

-- GetCurrentTrip is the user's scheduled trip, or else the last one whose
-- latest departure passed, which they may be on. A trip that ended with a
-- fallback message is left out: its route no longer arrives on time.
-- name: GetCurrentTrip :one
SELECT t.id, t.arrive_by, t.route_key, t.latest_departure, t.safe_departure,
       t.first_board_at, t.board_deadline, t.rail_stations, t.alert_at,
       o.label AS from_label, o.lat AS from_lat, o.lng AS from_lng,
       o.address AS from_address, o.postal_code AS from_postal_code,
       d.label AS to_label, d.lat AS to_lat, d.lng AS to_lng,
       d.address AS to_address, d.postal_code AS to_postal_code
FROM trips t
JOIN users u ON u.id = t.user_id
JOIN places o ON o.id = t.origin_place_id
JOIN places d ON d.id = t.dest_place_id
WHERE u.telegram_user_id = $1 AND t.status IN ('scheduled', 'expired') AND t.fallback_sent_at IS NULL
ORDER BY (t.status = 'scheduled') DESC, t.id DESC
LIMIT 1;

-- CloseScheduledTrip ends the user's scheduled trip, if any, before a new
-- one is saved: expired if its latest departure has passed, else cancelled.
-- name: CloseScheduledTrip :exec
UPDATE trips
SET status = CASE WHEN latest_departure <= now() THEN 'expired' ELSE 'cancelled' END
WHERE user_id = $1 AND status = 'scheduled';

-- CancelTrip cancels a trip of the user that is still scheduled.
-- name: CancelTrip :execrows
UPDATE trips SET status = 'cancelled'
WHERE trips.id = sqlc.arg(trip_id) AND status = 'scheduled'
  AND user_id = (SELECT u.id FROM users u WHERE u.telegram_user_id = sqlc.arg(telegram_user_id));

-- name: InsertTrip :one
INSERT INTO trips (user_id, origin_place_id, dest_place_id, arrive_by, route_key,
                   latest_departure, safe_departure, first_board_at, board_deadline,
                   rail_stations, alert_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id;

-- GetTripForRecheck loads a trip by ID for the RecheckTrip job, whatever its
-- status, with what the job needs of its user: where to send messages, the
-- lead time the alert is due by, and the preferences a re-route plans with.
-- name: GetTripForRecheck :one
SELECT t.id, t.status, t.arrive_by, t.route_key, t.latest_departure, t.safe_departure,
       t.first_board_at, t.board_deadline, t.rail_stations, t.alert_at, t.alert_sent_at,
       t.alert_message_id, t.leave_now_sent_at, t.fallback_sent_at,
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

-- MoveAlert moves the alert of the user's scheduled trip to a new lead time,
-- and returns the trip. It returns none if there is no trip to come, or its
-- alert has been sent.
-- name: MoveAlert :one
UPDATE trips
SET alert_at = latest_departure - make_interval(mins => sqlc.arg(lead_minutes)::integer)
WHERE user_id = sqlc.arg(user_id) AND status = 'scheduled'
  AND alert_sent_at IS NULL AND latest_departure > now()
RETURNING id, latest_departure, alert_at;

-- name: MarkAlertSent :exec
UPDATE trips SET alert_sent_at = $2, alert_message_id = $3 WHERE id = $1;

-- ExpireTrip ends a scheduled trip whose latest departure has passed. A trip
-- already ended keeps its status.
-- name: ExpireTrip :exec
UPDATE trips SET status = 'expired' WHERE id = $1 AND status = 'scheduled';

-- UpdateTripPlan saves what a recheck found: moved times, or a new route.
-- name: UpdateTripPlan :exec
UPDATE trips
SET route_key = $2, latest_departure = $3, safe_departure = $4, first_board_at = $5,
    board_deadline = $6, rail_stations = $7, alert_at = $8
WHERE id = $1;

-- name: MarkLeaveNowSent :exec
UPDATE trips SET leave_now_sent_at = $2 WHERE id = $1;

-- name: MarkFallbackSent :exec
UPDATE trips SET fallback_sent_at = $2 WHERE id = $1;

-- name: InsertTripCheck :exec
INSERT INTO trip_checks (trip_id, checked_at, kind, live, outcome, latest_departure)
VALUES ($1, $2, $3, $4, $5, $6);
