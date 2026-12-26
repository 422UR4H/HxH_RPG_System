-- +goose Up
-- +goose StatementBegin
BEGIN;

-- Uma ocorrência tipada, mesmo quando não há ação, CD ou comparação. A âncora é
-- histórica: retirar Escondido não apaga a tentativa nem exige um efeito ativo.
CREATE TABLE IF NOT EXISTS perception_observations (
    uuid UUID PRIMARY KEY,
    sequence BIGINT GENERATED ALWAYS AS IDENTITY,
    match_uuid UUID NOT NULL REFERENCES matches(uuid) ON DELETE CASCADE,
    turn_uuid UUID REFERENCES turns(uuid) ON DELETE CASCADE,
    action_uuid UUID REFERENCES actions(uuid) ON DELETE CASCADE,
    actor_uuid UUID NOT NULL REFERENCES character_sheets(uuid) ON DELETE CASCADE,
    effect_uuid UUID,
    kind TEXT NOT NULL CHECK (kind IN ('stealth', 'search', 'ambush')),
    occurred_at TIMESTAMPTZ NOT NULL,
    everyone BOOLEAN NOT NULL,
    body JSONB NOT NULL,
    UNIQUE (match_uuid, uuid),
    -- A primeira falha automática expõe a ficha antes de nascer Escondido.
    CHECK (kind <> 'stealth' OR effect_uuid IS NOT NULL
           OR (body #>> '{stealth,body,outcome,autoFailed}') IS NOT DISTINCT FROM 'true'),
    CHECK (kind = 'stealth' OR NOT everyone)
);
CREATE INDEX IF NOT EXISTS idx_perception_observations_history
    ON perception_observations (match_uuid, occurred_at, sequence);
CREATE INDEX IF NOT EXISTS idx_perception_observations_latest
    ON perception_observations (match_uuid, effect_uuid, occurred_at DESC, sequence DESC)
    WHERE kind = 'stealth';
CREATE INDEX IF NOT EXISTS idx_perception_observations_turn ON perception_observations (turn_uuid);
CREATE INDEX IF NOT EXISTS idx_perception_observations_action ON perception_observations (action_uuid);
CREATE INDEX IF NOT EXISTS idx_perception_observations_actor ON perception_observations (actor_uuid);

CREATE TABLE IF NOT EXISTS perception_grants (
    match_uuid UUID NOT NULL,
    observation_uuid UUID NOT NULL,
    player_uuid UUID NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    granted_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (observation_uuid, player_uuid),
    FOREIGN KEY (match_uuid, observation_uuid)
        REFERENCES perception_observations(match_uuid, uuid) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_perception_grants_player
    ON perception_grants (player_uuid, match_uuid, observation_uuid);

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
BEGIN;
DROP TABLE IF EXISTS perception_grants;
DROP TABLE IF EXISTS perception_observations;
COMMIT;
-- +goose StatementEnd
