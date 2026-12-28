-- +goose Up
-- A FK do efeito ativo só existe na lista da ficha. A história sobrevive à remoção do efeito.
CREATE TABLE action_concealments (
    action_uuid uuid NOT NULL REFERENCES actions(uuid) ON DELETE CASCADE,
    character_uuid uuid NOT NULL,
    match_uuid uuid NOT NULL REFERENCES matches(uuid),
    effect_uuid uuid NOT NULL CHECK (effect_uuid <> '00000000-0000-0000-0000-000000000000'),
    effective_at timestamptz NOT NULL,
    late_target boolean NOT NULL,
    revealed boolean NOT NULL DEFAULT false,
    PRIMARY KEY (action_uuid, character_uuid),
    UNIQUE (action_uuid, character_uuid, match_uuid)
);
CREATE INDEX action_concealments_match ON action_concealments(match_uuid, action_uuid);
CREATE INDEX action_concealments_reveal ON action_concealments(effect_uuid, effective_at);
CREATE TABLE action_viewers (
    action_uuid uuid NOT NULL,
    character_uuid uuid NOT NULL,
    match_uuid uuid NOT NULL,
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL,
    ordinal int NOT NULL,
    PRIMARY KEY (action_uuid, character_uuid, player_uuid),
    FOREIGN KEY (action_uuid, character_uuid, match_uuid)
        REFERENCES action_concealments(action_uuid, character_uuid, match_uuid) ON DELETE CASCADE
);
CREATE INDEX action_viewers_match ON action_viewers(match_uuid, player_uuid, action_uuid);
CREATE INDEX action_viewers_player ON action_viewers(player_uuid);

ALTER TABLE character_status_effects ADD COLUMN audience_mode text NOT NULL DEFAULT 'default'
    CHECK (audience_mode IN ('default','everyone','owner','selected'));
CREATE TABLE status_effect_viewers (
    effect_uuid uuid NOT NULL REFERENCES character_status_effects(uuid) ON DELETE CASCADE,
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    ordinal int NOT NULL,
    PRIMARY KEY(effect_uuid,player_uuid)
);
CREATE INDEX status_effect_viewers_player ON status_effect_viewers(player_uuid,effect_uuid);

ALTER TABLE status_effect_events
    ADD CONSTRAINT status_event_match UNIQUE(uuid,match_uuid),
    ADD COLUMN audience_mode text NOT NULL DEFAULT 'default' CHECK (audience_mode IN ('default','everyone','owner','selected')),
    ADD COLUMN lists_everyone boolean NOT NULL DEFAULT false,
    ADD COLUMN holder_recorded boolean NOT NULL DEFAULT false,
    ADD COLUMN controller_recorded boolean NOT NULL DEFAULT false,
    ADD COLUMN holder_hidden_by uuid,
    ADD COLUMN controller_hidden_by uuid,
    ADD COLUMN revealed boolean NOT NULL DEFAULT false;
CREATE INDEX status_events_reveal ON status_effect_events(effect_uuid,happened_at);
-- Cada posição conserva uma lista independente, inclusive quando a mesma pessoa
-- aparece em várias delas. Um bloqueio ou uma posição jamais valem como visão.
CREATE TABLE status_event_viewers (
    event_uuid uuid NOT NULL,
    match_uuid uuid NOT NULL,
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    granted_at timestamptz,
    hidden_by uuid,
    audience_pos int,
    listing_pos int,
    holder_pos int,
    controller_pos int,
    CHECK (hidden_by IS NULL OR granted_at IS NULL),
    PRIMARY KEY(event_uuid,player_uuid),
    FOREIGN KEY(event_uuid,match_uuid) REFERENCES status_effect_events(uuid,match_uuid) ON DELETE CASCADE
);
CREATE INDEX status_event_viewers_match ON status_event_viewers(match_uuid,player_uuid,event_uuid);
CREATE INDEX status_event_viewers_player ON status_event_viewers(player_uuid);
CREATE INDEX status_event_viewers_hidden ON status_event_viewers(hidden_by) WHERE hidden_by IS NOT NULL;

ALTER TABLE skill_tests ADD CONSTRAINT skill_test_match UNIQUE(uuid,match_uuid);
CREATE TABLE skill_hold_viewers (
    test_uuid uuid NOT NULL,
    match_uuid uuid NOT NULL REFERENCES matches(uuid),
    player_uuid uuid NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL,
    ordinal int NOT NULL,
    PRIMARY KEY(test_uuid,player_uuid),
    FOREIGN KEY(test_uuid,match_uuid) REFERENCES skill_tests(uuid,match_uuid) ON DELETE CASCADE
);
CREATE INDEX skill_hold_viewers_match ON skill_hold_viewers(match_uuid,player_uuid,test_uuid);
CREATE INDEX skill_hold_viewers_player ON skill_hold_viewers(player_uuid);

-- Um só agrupamento de papéis para a migração e para as gravações novas.
-- +goose StatementBegin
CREATE FUNCTION write_event_viewers(
    event_id uuid, match_id uuid, instant timestamptz,
    seen uuid[], blocked uuid[], blockers uuid[], audience uuid[], listed uuid[], holders uuid[], controllers uuid[]
) RETURNS void LANGUAGE sql AS $$
    INSERT INTO status_event_viewers(event_uuid,match_uuid,player_uuid,granted_at,hidden_by,
        audience_pos,listing_pos,holder_pos,controller_pos)
    SELECT event_id,match_id,p,CASE WHEN p=ANY(seen) THEN instant END, blockers[array_position(blocked,p)],
        array_position(audience,p),array_position(listed,p),array_position(holders,p),array_position(controllers,p)
    FROM (SELECT DISTINCT unnest(seen || blocked || audience || listed || holders || controllers) p) readers;
$$;
-- +goose StatementEnd

-- Conversores temporários estritos. UUID inválido, leitor inexistente ou formato
-- ambíguo aborta a transação com a identificação do registro de origem.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.visibility_mode(a jsonb) RETURNS text LANGUAGE plpgsql AS $$
BEGIN
    IF a IS NULL THEN RETURN 'default';
    ELSIF a='{"everyone":true}' THEN RETURN 'everyone';
    ELSIF a='{"owner":true}' THEN RETURN 'owner';
    ELSIF a-'players'='{}' AND jsonb_typeof(a->'players')='array' THEN RETURN 'selected';
    ELSE RAISE EXCEPTION 'Lista de visibilidade ambígua: %',a;
    END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.visibility_ids(a jsonb) RETURNS uuid[] LANGUAGE plpgsql AS $$
DECLARE ids uuid[];
BEGIN
    ids := ARRAY(SELECT value::uuid FROM jsonb_array_elements_text(a));
    IF cardinality(ids)<>(SELECT count(DISTINCT p) FROM unnest(ids) p) THEN
        RAISE EXCEPTION 'Lista com leitor nulo ou repetido: %',a;
    END IF;
    RETURN ids;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    r record;
    h record;
    at_time timestamptz;
    ids uuid[];
    seen uuid[];
    blocked uuid[];
    blockers uuid[];
    tab text;
    n int;
    rid uuid;
BEGIN
    tab:='actions';
    FOR r IN SELECT a.uuid,a.hidden_from,s.match_uuid,
            COALESCE(a.opened_at,CASE WHEN a.react_to_uuid IS NULL THEN t.created_at ELSE t.finished_at END) AS instant
        FROM actions a JOIN turns t ON t.uuid=a.turn_uuid JOIN rounds ro ON ro.uuid=t.round_uuid
        JOIN scenes s ON s.uuid=ro.scene_uuid WHERE a.hidden_from IS NOT NULL LOOP
        rid:=r.uuid;
        FOR h IN SELECT * FROM jsonb_each(r.hidden_from) LOOP
            IF jsonb_typeof(h.value->'perceivedBy') IS DISTINCT FROM 'array'
               OR h.value - ARRAY['effect','perceivedBy','targetedAt'] <> '{}'
               OR (h.value ? 'targetedAt' AND h.value->>'targetedAt' IS NULL) THEN
                RAISE EXCEPTION 'Restrição ilegível para %',h.key;
            END IF;
            at_time:=COALESCE((h.value->>'targetedAt')::timestamptz,r.instant);
            INSERT INTO action_concealments(action_uuid,character_uuid,match_uuid,effect_uuid,effective_at,late_target)
            VALUES(r.uuid,h.key::uuid,r.match_uuid,(h.value->>'effect')::uuid,at_time,h.value ? 'targetedAt');
            ids:=pg_temp.visibility_ids(h.value->'perceivedBy');
            INSERT INTO action_viewers SELECT r.uuid,h.key::uuid,r.match_uuid,p,at_time,pos
                FROM unnest(ids) WITH ORDINALITY AS t(p,pos);
            GET DIAGNOSTICS n = ROW_COUNT;
            IF n<>cardinality(ids) THEN RAISE EXCEPTION 'Leitores da ação incompletos'; END IF;
        END LOOP;
    END LOOP;
    tab:='character_status_effects';
    FOR r IN SELECT uuid,audience FROM character_status_effects WHERE audience IS NOT NULL LOOP
        rid:=r.uuid;
        UPDATE character_status_effects SET audience_mode=pg_temp.visibility_mode(r.audience) WHERE uuid=r.uuid;
        ids:=pg_temp.visibility_ids(r.audience->'players');
        INSERT INTO status_effect_viewers SELECT r.uuid,p,pos FROM unnest(ids) WITH ORDINALITY AS t(p,pos);
        GET DIAGNOSTICS n = ROW_COUNT;
        IF n<>cardinality(ids) THEN RAISE EXCEPTION 'Leitores do efeito incompletos'; END IF;
    END LOOP;
    tab:='status_effect_events';
    FOR r IN SELECT * FROM status_effect_events LOOP
        rid:=r.uuid;
        -- Na volta de um Down restaurar o que a versão anterior não sabia projetar.
        IF r.snapshot ? 'visibilityV5' THEN
            r.views:=COALESCE(r.snapshot#>'{visibilityV5,views}',r.views);
            r.hidden_from:=COALESCE(r.snapshot#>'{visibilityV5,hiddenFrom}',r.hidden_from);
            IF r.snapshot#>'{visibilityV5,controllerId}' IS NOT NULL THEN
                r.snapshot:=jsonb_set(r.snapshot,'{params,controllerId}',r.snapshot#>'{visibilityV5,controllerId}');
            END IF;
            IF r.snapshot#>'{visibilityV5,holderRecorded}'='false' THEN
                r.snapshot:=r.snapshot-'holderViewers';
            END IF;
        END IF;
        IF jsonb_typeof(r.snapshot) <> 'object' OR pg_temp.visibility_mode(r.listing) NOT IN ('selected','everyone')
            OR EXISTS (SELECT 1 FROM jsonb_each(r.views) WHERE value <> '"full"') THEN
            RAISE EXCEPTION 'Retrato, visão ou lista resolvida ilegível';
        END IF;
        seen:=ARRAY(SELECT key::uuid FROM jsonb_each(r.views));
        SELECT array_agg(key::uuid ORDER BY key),array_agg(value::uuid ORDER BY key)
            INTO blocked,blockers FROM jsonb_each_text(r.hidden_from);
        IF array_position(blockers,NULL) IS NOT NULL THEN RAISE EXCEPTION 'Bloqueio sem efeito'; END IF;
        UPDATE status_effect_events SET audience_mode=pg_temp.visibility_mode(r.snapshot->'audience'),
            lists_everyone=r.listing='{"everyone":true}',holder_recorded=r.snapshot ? 'holderViewers',
            controller_recorded=r.snapshot#>'{visibilityV5,controllerViewers}' IS NOT NULL,
            holder_hidden_by=(r.snapshot#>>'{visibilityV5,holderHiddenBy}')::uuid,
            controller_hidden_by=(r.snapshot#>>'{visibilityV5,controllerHiddenBy}')::uuid,
            snapshot=r.snapshot-'audience'-'holderViewers'-'visibilityV5' WHERE uuid=r.uuid;
        PERFORM write_event_viewers(r.uuid,r.match_uuid,r.happened_at,seen,blocked,blockers,
            pg_temp.visibility_ids(r.snapshot#>'{audience,players}'),pg_temp.visibility_ids(r.listing->'players'),
            pg_temp.visibility_ids(r.snapshot->'holderViewers'),
            pg_temp.visibility_ids(r.snapshot#>'{visibilityV5,controllerViewers}'));
        SELECT count(*) INTO n FROM status_event_viewers WHERE event_uuid=r.uuid AND (granted_at IS NOT NULL OR hidden_by IS NOT NULL);
        IF n<>cardinality(seen)+COALESCE(cardinality(blocked),0) THEN RAISE EXCEPTION 'Visões do evento incompletas'; END IF;
    END LOOP;
    tab:='skill_tests';
    FOR r IN SELECT st.uuid,st.match_uuid,st.body,
            COALESCE((st.body->>'resolvedAt')::timestamptz,a.opened_at,t.finished_at) AS instant
        FROM skill_tests st LEFT JOIN actions a ON a.uuid=st.action_uuid LEFT JOIN turns t ON t.uuid=a.turn_uuid
        WHERE st.body#>'{hold,viewers}' IS NOT NULL LOOP
        rid:=r.uuid;
        ids:=pg_temp.visibility_ids(r.body#>'{hold,viewers}');
        INSERT INTO skill_hold_viewers SELECT r.uuid,r.match_uuid,p,r.instant,pos
            FROM unnest(ids) WITH ORDINALITY AS t(p,pos);
        UPDATE skill_tests SET body=body#-'{hold,viewers}' WHERE uuid=r.uuid;
    END LOOP;
EXCEPTION WHEN OTHERS THEN
    RAISE EXCEPTION 'Visibilidade ilegível em % (%): %',tab,rid,SQLERRM;
END $$;
-- +goose StatementEnd

-- A marca pública dispensa só a prova de visão do próprio fato. Preservar
-- a lista original, a resolvida (última por seq), referências e âncora.
-- +goose StatementBegin
CREATE FUNCTION compact_visibility(effect_id uuid, cutoff timestamptz) RETURNS void LANGUAGE sql AS $$
    WITH published AS (
        UPDATE action_concealments SET revealed=true
        WHERE effect_uuid=effect_id AND effective_at<=cutoff AND NOT revealed
        RETURNING action_uuid,character_uuid
    )
    DELETE FROM action_viewers v USING published p
        WHERE v.action_uuid=p.action_uuid AND v.character_uuid=p.character_uuid;

    WITH published AS (
        UPDATE status_effect_events SET revealed=true
        WHERE effect_uuid=effect_id AND happened_at<=cutoff AND NOT revealed RETURNING uuid
    ), retained AS (
        UPDATE status_event_viewers v SET granted_at=NULL,hidden_by=NULL
        FROM published p WHERE v.event_uuid=p.uuid AND
        COALESCE(v.audience_pos,v.listing_pos,v.holder_pos,v.controller_pos) IS NOT NULL
    )
    DELETE FROM status_event_viewers v USING published p WHERE v.event_uuid=p.uuid AND
        COALESCE(v.audience_pos,v.listing_pos,v.holder_pos,v.controller_pos) IS NULL;
$$;
-- +goose StatementEnd
SELECT compact_visibility(effect_uuid,max(revealed_at)) FROM status_effect_reveals GROUP BY effect_uuid;

ALTER TABLE actions DROP COLUMN hidden_from;
ALTER TABLE character_status_effects DROP COLUMN audience;
ALTER TABLE status_effect_events DROP COLUMN listing, DROP COLUMN views, DROP COLUMN hidden_from;

-- +goose Down
DROP INDEX status_events_reveal;
ALTER TABLE actions ADD COLUMN hidden_from jsonb;
ALTER TABLE character_status_effects ADD COLUMN audience jsonb;
ALTER TABLE status_effect_events ADD COLUMN listing jsonb, ADD COLUMN views jsonb, ADD COLUMN hidden_from jsonb;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.old_audience(mode text, ids uuid[]) RETURNS jsonb LANGUAGE sql AS $$
    SELECT CASE mode WHEN 'owner' THEN '{"owner":true}'::jsonb WHEN 'everyone' THEN '{"everyone":true}'::jsonb
        WHEN 'selected' THEN jsonb_build_object('players',COALESCE(ids,'{}'::uuid[])) END;
$$;
-- +goose StatementEnd
UPDATE character_status_effects e SET audience=pg_temp.old_audience(audience_mode,
    ARRAY(SELECT player_uuid FROM status_effect_viewers WHERE effect_uuid=e.uuid ORDER BY ordinal));
UPDATE actions a SET hidden_from=(
    SELECT jsonb_object_agg(c.character_uuid,jsonb_strip_nulls(jsonb_build_object(
        'effect',c.effect_uuid,'targetedAt',CASE WHEN c.late_target THEN c.effective_at END,
        'perceivedBy',ARRAY(SELECT player_uuid FROM action_viewers v WHERE v.action_uuid=c.action_uuid
            AND v.character_uuid=c.character_uuid AND v.granted_at<=c.effective_at ORDER BY v.ordinal))))
    FROM action_concealments c WHERE c.action_uuid=a.uuid);
UPDATE status_effect_events e SET
    listing=pg_temp.old_audience(CASE WHEN lists_everyone THEN 'everyone' ELSE 'selected' END,
        ARRAY(SELECT player_uuid FROM status_event_viewers WHERE event_uuid=e.uuid AND listing_pos IS NOT NULL ORDER BY listing_pos)),
    views=COALESCE((SELECT jsonb_object_agg(player_uuid,'full'::text) FROM status_event_viewers
        WHERE event_uuid=e.uuid AND granted_at<=e.happened_at),'{}'),
    hidden_from=(SELECT jsonb_object_agg(player_uuid,hidden_by) FROM status_event_viewers
        WHERE event_uuid=e.uuid AND hidden_by IS NOT NULL),
    snapshot=snapshot || CASE WHEN audience_mode='default' THEN '{}'::jsonb ELSE
        jsonb_build_object('audience',pg_temp.old_audience(audience_mode,ARRAY(SELECT player_uuid FROM status_event_viewers
            WHERE event_uuid=e.uuid AND audience_pos IS NOT NULL ORDER BY audience_pos))) END
        || CASE WHEN holder_recorded THEN jsonb_build_object('holderViewers',ARRAY(SELECT player_uuid FROM status_event_viewers
            WHERE event_uuid=e.uuid AND holder_pos IS NOT NULL ORDER BY holder_pos)) ELSE '{}'::jsonb END;
-- O leitor antigo usa a última lista até no ícone e envia controllerId
-- sem conferência. Na volta, oferecemos a ele só o que já podia mostrar.
-- O retrato reserva os dados originais para a próxima subida.
UPDATE status_effect_events e SET
    snapshot=(snapshot#-'{params,controllerId}')
      || CASE WHEN NOT holder_recorded AND snapshot#>'{params,holderId}' IS NOT NULL
          THEN '{"holderViewers":[]}'::jsonb ELSE '{}'::jsonb END
      || jsonb_build_object('visibilityV5',jsonb_strip_nulls(jsonb_build_object(
          'controllerId',snapshot#>'{params,controllerId}',
          'holderRecorded',holder_recorded,'holderHiddenBy',holder_hidden_by,
          'controllerHiddenBy',controller_hidden_by,
          'controllerViewers',CASE WHEN controller_recorded THEN ARRAY(SELECT player_uuid FROM status_event_viewers
              WHERE event_uuid=e.uuid AND controller_pos IS NOT NULL ORDER BY controller_pos) END,
          'views',CASE WHEN snapshot->>'kind'='hidden' THEN views END,
          'hiddenFrom',CASE WHEN snapshot->>'kind'='hidden' THEN hidden_from END))),
    views=CASE WHEN snapshot->>'kind'='hidden' AND NOT lists_everyone THEN
        COALESCE((SELECT jsonb_object_agg(key,value) FROM jsonb_each(e.views) WHERE (e.listing->'players') ? key),'{}')
        ELSE views END,
    hidden_from=CASE WHEN snapshot->>'kind'='hidden' AND NOT lists_everyone THEN
        (SELECT jsonb_object_agg(key,value) FROM jsonb_each(e.hidden_from) WHERE (e.listing->'players') ? key)
        ELSE hidden_from END
WHERE snapshot->>'kind'='hidden' OR snapshot#>'{params,controllerId}' IS NOT NULL OR snapshot#>'{params,holderId}' IS NOT NULL;
ALTER TABLE status_effect_events ALTER COLUMN listing SET NOT NULL, ALTER COLUMN views SET NOT NULL;
UPDATE skill_tests s SET body=jsonb_set(body,'{hold,viewers}',to_jsonb(ARRAY(SELECT player_uuid FROM skill_hold_viewers
    WHERE test_uuid=s.uuid ORDER BY ordinal))) WHERE body ? 'hold';
DROP FUNCTION compact_visibility, write_event_viewers;
DROP TABLE action_viewers,action_concealments,status_effect_viewers,status_event_viewers,skill_hold_viewers;
ALTER TABLE skill_tests DROP CONSTRAINT skill_test_match;
ALTER TABLE character_status_effects DROP COLUMN audience_mode;
ALTER TABLE status_effect_events DROP CONSTRAINT status_event_match,DROP COLUMN audience_mode,DROP COLUMN lists_everyone,
    DROP COLUMN holder_recorded,DROP COLUMN controller_recorded,DROP COLUMN holder_hidden_by,DROP COLUMN controller_hidden_by,DROP COLUMN revealed;
