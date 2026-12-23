-- plan_version counts how often a trip was planned again because its start or
-- destination moved, so a recheck that began before then cannot save over the
-- new plan.

-- +goose Up
ALTER TABLE trips ADD COLUMN plan_version integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE trips DROP COLUMN plan_version;
