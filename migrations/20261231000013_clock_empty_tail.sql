-- +goose Up
-- NULL preserva a incerteza dos relógios e das cobranças já gravados.
ALTER TABLE match_clocks ADD COLUMN empty_since TIMESTAMP
    CHECK (empty_since <= charged_through);
ALTER TABLE status_ticks ADD COLUMN previous_empty_since TIMESTAMP
    CHECK (previous_empty_since <= story_from);
ALTER TABLE status_ticks ADD COLUMN last_activity_at TIMESTAMP
    CHECK (last_activity_at > story_from AND last_activity_at <= story_to);

-- +goose Down
ALTER TABLE status_ticks DROP COLUMN last_activity_at;
ALTER TABLE status_ticks DROP COLUMN previous_empty_since;
ALTER TABLE match_clocks DROP COLUMN empty_since;
