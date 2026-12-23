-- Places the user saved under a label of their own, such as "Work" (UC10).
-- places.label stays the place's name.

-- +goose Up
ALTER TABLE places ADD COLUMN saved_label text; -- NULL unless saved
CREATE UNIQUE INDEX places_user_saved_label
    ON places (user_id, lower(saved_label)) WHERE saved_label IS NOT NULL;

-- +goose Down
DROP INDEX places_user_saved_label;
ALTER TABLE places DROP COLUMN saved_label;
