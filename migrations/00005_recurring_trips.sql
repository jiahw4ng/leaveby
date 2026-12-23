-- Trips that repeat on chosen days of the week (UC11). Each day's trip is an
-- ordinary trips row, planned a few hours ahead by the PlanRecurring job:
-- Google's terms forbid storing a route for later weeks.

-- +goose Up
CREATE TABLE recurring_trips (
    id               bigserial PRIMARY KEY,
    user_id          bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    origin_place_id  bigint NOT NULL REFERENCES places(id),
    dest_place_id    bigint NOT NULL REFERENCES places(id),
    arrive_minute    smallint NOT NULL CHECK (arrive_minute BETWEEN 0 AND 1439), -- minutes after midnight, SGT
    days             smallint NOT NULL CHECK (days BETWEEN 1 AND 127), -- a bit per day, 64 for Monday to 1 for Sunday
    next_arrive_by   timestamptz NOT NULL, -- the arrival to be planned next
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (origin_place_id <> dest_place_id)
);
CREATE INDEX recurring_trips_user ON recurring_trips (user_id);

ALTER TABLE trips ADD COLUMN recurring_trip_id bigint REFERENCES recurring_trips(id) ON DELETE SET NULL;
-- One trip per arrival, however often its job is retried.
CREATE UNIQUE INDEX trips_recurring_arrival ON trips (recurring_trip_id, arrive_by) WHERE recurring_trip_id IS NOT NULL;

-- +goose Down
DROP INDEX trips_recurring_arrival;
ALTER TABLE trips DROP COLUMN recurring_trip_id;
DROP TABLE recurring_trips;
