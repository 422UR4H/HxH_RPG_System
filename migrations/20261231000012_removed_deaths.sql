-- +goose Up
-- A retomada da sessão só precisa identificar as fichas que perderam Morto.
CREATE INDEX idx_status_effect_events_removed_deaths
    ON status_effect_events (match_uuid, character_sheet_uuid)
    WHERE change = 'removed' AND snapshot->>'kind' = 'dead';

-- +goose Down
DROP INDEX idx_status_effect_events_removed_deaths;
