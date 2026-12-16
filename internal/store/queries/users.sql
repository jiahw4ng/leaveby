-- name: GetUser :one
SELECT u.id, u.telegram_user_id, u.telegram_chat_id, u.home_place_id,
       u.bus_on, u.mrt_on, u.lrt_on, u.fare_type, u.buffer_minutes, u.lead_minutes, u.max_walk_m,
       p.label AS home_label, p.lat AS home_lat, p.lng AS home_lng,
       p.address AS home_address, p.postal_code AS home_postal_code
FROM users u
LEFT JOIN places p ON p.id = u.home_place_id
WHERE u.telegram_user_id = $1;

-- name: UpsertUser :one
INSERT INTO users (telegram_user_id, telegram_chat_id, bus_on, mrt_on, lrt_on, fare_type, buffer_minutes, lead_minutes, max_walk_m)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (telegram_user_id) DO UPDATE SET
    telegram_chat_id = EXCLUDED.telegram_chat_id,
    bus_on           = EXCLUDED.bus_on,
    mrt_on           = EXCLUDED.mrt_on,
    lrt_on           = EXCLUDED.lrt_on,
    fare_type        = EXCLUDED.fare_type,
    buffer_minutes   = EXCLUDED.buffer_minutes,
    lead_minutes     = EXCLUDED.lead_minutes,
    max_walk_m       = EXCLUDED.max_walk_m
RETURNING id, home_place_id;

-- name: InsertPlace :one
INSERT INTO places (user_id, label, lat, lng, address, postal_code)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id;

-- name: SetUserHome :exec
UPDATE users SET home_place_id = $2 WHERE id = $1;
