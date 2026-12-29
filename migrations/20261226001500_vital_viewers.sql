-- +goose Up
CREATE TABLE match_vital_settings (
    match_uuid uuid PRIMARY KEY REFERENCES matches(uuid) ON DELETE CASCADE,
    all_pcs boolean NOT NULL,
    changed_at timestamptz NOT NULL
);

CREATE TABLE vital_grants (
    match_uuid uuid NOT NULL REFERENCES match_vital_settings(match_uuid) ON DELETE CASCADE,
    character_uuid uuid NOT NULL REFERENCES character_sheets(uuid) ON DELETE CASCADE,
    mode text NOT NULL CHECK (mode IN ('public', 'owner', 'players')),
    granted_at timestamptz NOT NULL,
    PRIMARY KEY (match_uuid, character_uuid)
);
CREATE INDEX vital_grants_character_idx ON vital_grants(character_uuid);

CREATE TABLE vital_grant_viewers (
    match_uuid uuid NOT NULL,
    character_uuid uuid NOT NULL,
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    PRIMARY KEY (match_uuid, character_uuid, player_uuid),
    FOREIGN KEY (match_uuid, character_uuid)
        REFERENCES vital_grants(match_uuid, character_uuid) ON DELETE CASCADE
);
CREATE INDEX vital_viewers_player_idx ON vital_grant_viewers(player_uuid);
CREATE INDEX vital_viewers_match_player_idx ON vital_grant_viewers(match_uuid, player_uuid, character_uuid);

-- +goose Down
DROP TABLE vital_grant_viewers;
DROP TABLE vital_grants;
DROP TABLE match_vital_settings;
