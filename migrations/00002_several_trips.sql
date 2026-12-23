-- A user may have several scheduled trips at once (UC02). The most allowed,
-- bot.MaxScheduledTrips, is checked when a trip is saved.

-- +goose Up
DROP INDEX one_scheduled_trip_per_user;
CREATE INDEX trips_user_scheduled ON trips (user_id) WHERE status = 'scheduled';

-- +goose Down
DROP INDEX trips_user_scheduled;
-- Only one scheduled trip per user fits the old index: keep the newest.
UPDATE trips t SET status = 'cancelled'
WHERE t.status = 'scheduled'
  AND EXISTS (SELECT 1 FROM trips n WHERE n.user_id = t.user_id AND n.status = 'scheduled' AND n.id > t.id);
CREATE UNIQUE INDEX one_scheduled_trip_per_user
    ON trips (user_id) WHERE status = 'scheduled';
