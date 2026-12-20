-- +goose Up
CREATE INDEX idx_match_maps_map_uuid ON match_maps(map_uuid);
CREATE INDEX idx_match_boards_map_uuid ON match_boards(map_uuid);

-- +goose Down
DROP INDEX idx_match_boards_map_uuid;
DROP INDEX idx_match_maps_map_uuid;
