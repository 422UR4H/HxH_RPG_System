-- +goose Up
ALTER TABLE match_boards DROP CONSTRAINT match_boards_pkey,
    ADD PRIMARY KEY (match_uuid, map_uuid);
ALTER TABLE matches
    ADD COLUMN active_map_uuid uuid REFERENCES maps(uuid) ON DELETE RESTRICT,
    ADD COLUMN map_revision bigint NOT NULL DEFAULT 0 CHECK (map_revision >= 0);
CREATE INDEX idx_matches_active_map ON matches(active_map_uuid);

-- A legacy detached board was never visible. Only the actual attachment
-- can open a started match, including the fallback after a failed first save.
UPDATE matches m SET active_map_uuid = mm.map_uuid
FROM match_maps mm
WHERE m.uuid = mm.match_uuid AND m.game_start_at IS NOT NULL;

-- Legacy detach/reattach could leave a snapshot and fog from an unrelated
-- map. They must not become "visited" or be inherited on a first visit.
DELETE FROM match_boards b WHERE NOT EXISTS (
    SELECT 1 FROM match_maps mm
    WHERE mm.match_uuid = b.match_uuid AND mm.map_uuid = b.map_uuid
);
DELETE FROM player_memories p WHERE NOT EXISTS (
    SELECT 1 FROM match_maps mm
    WHERE mm.match_uuid = p.match_id AND mm.map_uuid = p.map_id
);

-- +goose Down
-- Refuse lossy downgrades, even when a mapless start has only one board.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM matches WHERE map_revision > 0)
       OR EXISTS (SELECT 1 FROM match_boards GROUP BY match_uuid HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'Cannot downgrade visited maps without losing match state';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE matches DROP COLUMN active_map_uuid, DROP COLUMN map_revision;
ALTER TABLE match_boards DROP CONSTRAINT match_boards_pkey, ADD PRIMARY KEY (match_uuid);
