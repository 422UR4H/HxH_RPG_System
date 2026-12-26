-- +goose Up
CREATE TABLE match_perception_rules (
    match_uuid uuid PRIMARY KEY REFERENCES matches(uuid) ON DELETE CASCADE,
    cuts integer[] NOT NULL CHECK (
        array_dims(cuts) = '[1:3]' AND cardinality(cuts) = 3 AND array_position(cuts, NULL) IS NULL
        AND 0 < cuts[1] AND cuts[1] < cuts[2] AND cuts[2] < cuts[3]
    ),
    steps integer[] NOT NULL CHECK (
        array_dims(steps) = '[1:4]' AND cardinality(steps) = 4 AND array_position(steps, NULL) IS NULL
        AND 0 <= ALL(steps)
    ),
    walls integer[] NOT NULL CHECK (
        array_dims(walls) = '[1:3]' AND cardinality(walls) = 3 AND array_position(walls, NULL) IS NULL
        AND 0 <= ALL(walls)
    )
);

CREATE TABLE match_perception_senses (
    match_uuid uuid NOT NULL REFERENCES match_perception_rules(match_uuid) ON DELETE CASCADE,
    character_uuid uuid NOT NULL,
    sense text NOT NULL CHECK (sense IN ('Vision', 'Hearing', 'Smell', 'Tact', 'best')),
    PRIMARY KEY (match_uuid, character_uuid),
    FOREIGN KEY (match_uuid, character_uuid)
        REFERENCES match_participants(match_uuid, character_sheet_uuid) ON DELETE CASCADE
);
CREATE INDEX match_perception_senses_character_idx ON match_perception_senses(character_uuid);

-- +goose Down
DROP TABLE match_perception_senses;
DROP TABLE match_perception_rules;
