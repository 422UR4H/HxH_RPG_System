-- +goose Up
-- Visão parcial do movimento continua distinguindo saída e chegada.
ALTER TABLE actions ADD COLUMN move_recorded boolean NOT NULL DEFAULT false;
CREATE TABLE action_move_viewers (
    action_uuid uuid NOT NULL REFERENCES actions(uuid) ON DELETE CASCADE,
    match_uuid uuid NOT NULL REFERENCES matches(uuid),
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL,
    verdict text NOT NULL CHECK(verdict IN ('full','left')),
    PRIMARY KEY (action_uuid,player_uuid)
);
CREATE INDEX action_move_viewers_match ON action_move_viewers(match_uuid,player_uuid,action_uuid);
CREATE INDEX action_move_viewers_player ON action_move_viewers(player_uuid);

ALTER TABLE master_actions ADD CONSTRAINT master_action_match UNIQUE(uuid,match_uuid);
CREATE TABLE master_action_viewers (
    master_action_uuid uuid NOT NULL,
    match_uuid uuid NOT NULL,
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL,
    verdict text NOT NULL CHECK(verdict IN ('full','left')),
    PRIMARY KEY (master_action_uuid,player_uuid),
    FOREIGN KEY (master_action_uuid,match_uuid) REFERENCES master_actions(uuid,match_uuid) ON DELETE CASCADE
);
CREATE INDEX master_action_viewers_match ON master_action_viewers(match_uuid,player_uuid,master_action_uuid);
CREATE INDEX master_action_viewers_player ON master_action_viewers(player_uuid);

CREATE TABLE turn_landing_viewers (
    turn_uuid uuid NOT NULL REFERENCES turns(uuid) ON DELETE CASCADE,
    character_uuid uuid NOT NULL,
    match_uuid uuid NOT NULL REFERENCES matches(uuid),
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL,
    verdict text NOT NULL CHECK(verdict IN ('full','left')),
    PRIMARY KEY (turn_uuid,character_uuid,player_uuid)
);
CREATE INDEX turn_landing_viewers_match ON turn_landing_viewers(match_uuid,player_uuid,turn_uuid);
CREATE INDEX turn_landing_viewers_player ON turn_landing_viewers(player_uuid);

-- Um alvo pode ter fugido do golpe inicial ou de um contra-ataque.
-- +goose StatementBegin
DO $$
DECLARE
    r record;
    c record;
    rid uuid;
    tab text;
BEGIN
    tab:='actions';
    FOR r IN SELECT a.uuid,a.move_views,s.match_uuid,COALESCE(a.opened_at,t.finished_at) AS instant
        FROM actions a JOIN turns t ON t.uuid=a.turn_uuid JOIN rounds ro ON ro.uuid=t.round_uuid
        JOIN scenes s ON s.uuid=ro.scene_uuid WHERE a.move_views IS NOT NULL LOOP
        rid:=r.uuid;
        INSERT INTO action_move_viewers SELECT r.uuid,r.match_uuid,key::uuid,r.instant,value FROM jsonb_each_text(r.move_views);
        UPDATE actions SET move_recorded=true WHERE uuid=r.uuid;
    END LOOP;
    tab:='master_actions';
    FOR r IN SELECT uuid,match_uuid,happened_at,views FROM master_actions WHERE views<>'{}' LOOP
        rid:=r.uuid;
        INSERT INTO master_action_viewers SELECT r.uuid,r.match_uuid,key::uuid,r.happened_at,value FROM jsonb_each_text(r.views);
    END LOOP;
    tab:='turns';
    FOR r IN SELECT t.uuid,t.finished_at,t.resolution,s.match_uuid FROM turns t JOIN rounds ro ON ro.uuid=t.round_uuid
        JOIN scenes s ON s.uuid=ro.scene_uuid WHERE t.resolution::text LIKE '%"landingViews"%' LOOP
        rid:=r.uuid;
        FOR c IN SELECT value AS result,ARRAY['characters',(pos-1)::text,'escape','landingViews'] AS path
                FROM jsonb_array_elements(r.resolution->'characters') WITH ORDINALITY AS t(value,pos)
            UNION ALL SELECT value->'result',ARRAY['counterattacks',(pos-1)::text,'result','escape','landingViews']
                FROM jsonb_array_elements(r.resolution->'counterattacks') WITH ORDINALITY AS t(value,pos) LOOP
            IF r.resolution#>c.path IS NULL THEN CONTINUE; END IF;
            INSERT INTO turn_landing_viewers
                SELECT r.uuid,(c.result->>'targetId')::uuid,r.match_uuid,key::uuid,r.finished_at,value
                FROM jsonb_each_text(r.resolution#>c.path)
                ON CONFLICT(turn_uuid,character_uuid,player_uuid) DO NOTHING;
            IF (SELECT jsonb_object_agg(player_uuid,verdict) FROM turn_landing_viewers
                WHERE turn_uuid=r.uuid AND character_uuid=(c.result->>'targetId')::uuid) IS DISTINCT FROM r.resolution#>c.path THEN
                RAISE EXCEPTION 'Pousos divergentes da mesma ficha';
            END IF;
            r.resolution:=r.resolution#-c.path;
        END LOOP;
        IF r.resolution::text LIKE '%"landingViews":%' THEN RAISE EXCEPTION 'Pouso sem alvo'; END IF;
        UPDATE turns SET resolution=r.resolution WHERE uuid=r.uuid;
    END LOOP;
EXCEPTION WHEN OTHERS THEN
    RAISE EXCEPTION 'Projeção ilegível em % (%): %',tab,rid,SQLERRM;
END $$;
-- +goose StatementEnd
ALTER TABLE actions DROP COLUMN move_views;
ALTER TABLE master_actions DROP COLUMN views;

-- +goose Down
ALTER TABLE actions ADD COLUMN move_views jsonb;
ALTER TABLE master_actions ADD COLUMN views jsonb NOT NULL DEFAULT '{}';
UPDATE actions a SET move_views=COALESCE((SELECT jsonb_object_agg(player_uuid,verdict)
    FROM action_move_viewers WHERE action_uuid=a.uuid),'{}') WHERE move_recorded;
UPDATE master_actions a SET views=COALESCE((SELECT jsonb_object_agg(player_uuid,verdict)
    FROM master_action_viewers WHERE master_action_uuid=a.uuid),'{}');
-- +goose StatementBegin
DO $$
DECLARE
    r record;
    c record;
    views jsonb;
BEGIN
    FOR r IN SELECT uuid,resolution FROM turns t WHERE EXISTS (SELECT FROM turn_landing_viewers WHERE turn_uuid=t.uuid) LOOP
        FOR c IN SELECT value AS result,ARRAY['characters',(pos-1)::text,'escape','landingViews'] AS path
                FROM jsonb_array_elements(r.resolution->'characters') WITH ORDINALITY AS t(value,pos)
            UNION ALL SELECT value->'result',ARRAY['counterattacks',(pos-1)::text,'result','escape','landingViews']
                FROM jsonb_array_elements(r.resolution->'counterattacks') WITH ORDINALITY AS t(value,pos) LOOP
            IF c.result#>'{escape,landing}' IS NOT NULL OR c.result#>'{escape,escaped}'='true' THEN
                SELECT jsonb_object_agg(player_uuid,verdict) INTO views FROM turn_landing_viewers
                    WHERE turn_uuid=r.uuid AND character_uuid=(c.result->>'targetId')::uuid;
                IF views IS NOT NULL THEN r.resolution:=jsonb_set(r.resolution,c.path,views); END IF;
            END IF;
        END LOOP;
        UPDATE turns SET resolution=r.resolution WHERE uuid=r.uuid;
    END LOOP;
END $$;
-- +goose StatementEnd
DROP TABLE action_move_viewers,master_action_viewers,turn_landing_viewers;
ALTER TABLE master_actions DROP CONSTRAINT master_action_match;
ALTER TABLE actions DROP COLUMN move_recorded;
