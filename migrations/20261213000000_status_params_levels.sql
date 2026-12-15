-- migrations/20261213000000_status_params_levels.sql
-- +goose Up
-- +goose StatementBegin
BEGIN;

-- Fase 3 dos testes de perícia, PR 1: os parâmetros gravados dos efeitos de status mudam de forma.
--   hpPerRound: n        -> intensity: n*10 (10 de intensidade = 1 de Vida por round)
--   disadvantage: true   -> disadvantage: 1 (níveis); disadvantage: false -> chave removida no
--                           efeito e no evento, 0 no rascunho da falha (lá ausente = padrão 1)
--   Lento (slowed)       -> {"disadvantage": 1} (a penalidade sai; o Lento passou a ser desvantagem)
-- O Preso sem "by" continua sem ele: o gateway o lê como "thing".
-- Os parâmetros moram em três lugares, todos no formato de armazenamento do gateway:
-- character_status_effects.params, status_effect_events.snapshot->'params' e os status da falha
-- de um teste, skill_tests.body->'failure'->'statuses'[i]->'params' (skill_test_batches.body
-- não guarda status). Idempotente: reexecutar não encontra mais a forma antiga.
CREATE OR REPLACE FUNCTION pg_temp.status_params_up(p JSONB, kind TEXT) RETURNS JSONB AS $f$
BEGIN
  IF p IS NULL OR jsonb_typeof(p) <> 'object' THEN
    RETURN p;
  END IF;
  IF p ? 'hpPerRound' THEN
    p := (p - 'hpPerRound') || jsonb_build_object('intensity', (p->>'hpPerRound')::int * 10);
  END IF;
  IF jsonb_typeof(p->'disadvantage') = 'boolean' THEN
    IF (p->>'disadvantage')::boolean THEN
      p := jsonb_set(p, '{disadvantage}', '1'::jsonb);
    ELSE
      p := p - 'disadvantage';
    END IF;
  END IF;
  IF kind = 'slowed' AND NOT (p ? 'disadvantage') THEN
    p := '{"disadvantage": 1}'::jsonb;
  END IF;
  RETURN p;
END;
$f$ LANGUAGE plpgsql;

-- Os status da falha são rascunhos (ParamsInput): neles a desvantagem ausente vale o padrão (antes
-- true, agora 1 nível). Por isso o false do rascunho vira 0 e fica, em vez de sair; ausente segue
-- ausente. Os outros booleanos do rascunho (irresistible: ausente = false) não mudam de forma.
CREATE OR REPLACE FUNCTION pg_temp.draft_params_up(p JSONB, kind TEXT) RETURNS JSONB AS $f$
BEGIN
  IF jsonb_typeof(p) = 'object' AND p->'disadvantage' = 'false'::jsonb THEN
    p := jsonb_set(p, '{disadvantage}', '0'::jsonb);
  END IF;
  RETURN pg_temp.status_params_up(p, kind);
END;
$f$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION pg_temp.failure_statuses_up(statuses JSONB) RETURNS JSONB AS $f$
  SELECT COALESCE(jsonb_agg(
           CASE WHEN jsonb_typeof(s) = 'object' AND s ? 'params'
             THEN jsonb_set(s, '{params}', pg_temp.draft_params_up(s->'params', s->>'kind'))
             ELSE s END
           ORDER BY o), '[]'::jsonb)
  FROM jsonb_array_elements(statuses) WITH ORDINALITY AS a(s, o);
$f$ LANGUAGE sql;

UPDATE character_status_effects SET params = pg_temp.status_params_up(params, kind)
WHERE params IS DISTINCT FROM pg_temp.status_params_up(params, kind);

UPDATE status_effect_events
SET snapshot = jsonb_set(snapshot, '{params}', pg_temp.status_params_up(snapshot->'params', snapshot->>'kind'))
WHERE jsonb_typeof(snapshot->'params') = 'object'
  AND snapshot->'params' IS DISTINCT FROM pg_temp.status_params_up(snapshot->'params', snapshot->>'kind');

UPDATE skill_tests
SET body = jsonb_set(body, '{failure,statuses}', pg_temp.failure_statuses_up(body->'failure'->'statuses'))
WHERE jsonb_typeof(body->'failure'->'statuses') = 'array';

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
BEGIN;

-- O inverso: intensity -> hpPerRound = max(1, intensity/10); níveis >= 1 -> true (0 sai; no rascunho
-- da falha, 0 -> false); Lento ->
-- {"penalty": 1}. O que a forma antiga não tinha sai: by, holderId, difficulty,
-- difficultyDisplayMode e o bringAlong dos status da falha.
CREATE OR REPLACE FUNCTION pg_temp.status_params_down(p JSONB, kind TEXT) RETURNS JSONB AS $f$
BEGIN
  IF p IS NULL OR jsonb_typeof(p) <> 'object' THEN
    RETURN p;
  END IF;
  IF p ? 'intensity' THEN
    p := (p - 'intensity') || jsonb_build_object('hpPerRound', greatest(1, (p->>'intensity')::int / 10));
  END IF;
  IF jsonb_typeof(p->'disadvantage') = 'number' THEN
    IF (p->>'disadvantage')::int >= 1 THEN
      p := jsonb_set(p, '{disadvantage}', 'true'::jsonb);
    ELSE
      p := p - 'disadvantage';
    END IF;
  END IF;
  p := p - 'by' - 'holderId' - 'difficulty' - 'difficultyDisplayMode';
  IF kind = 'slowed' THEN
    p := '{"penalty": 1}'::jsonb;
  END IF;
  RETURN p;
END;
$f$ LANGUAGE plpgsql;

-- No rascunho, 0 nível volta a ser false (a chave fica); ausente segue ausente.
CREATE OR REPLACE FUNCTION pg_temp.draft_params_down(p JSONB, kind TEXT) RETURNS JSONB AS $f$
BEGIN
  IF jsonb_typeof(p) = 'object' AND jsonb_typeof(p->'disadvantage') = 'number'
     AND (p->>'disadvantage')::int = 0 THEN
    p := jsonb_set(p, '{disadvantage}', 'false'::jsonb);
  END IF;
  RETURN pg_temp.status_params_down(p, kind);
END;
$f$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION pg_temp.failure_statuses_down(statuses JSONB) RETURNS JSONB AS $f$
  SELECT COALESCE(jsonb_agg(
           CASE WHEN jsonb_typeof(s) = 'object' AND s ? 'params'
             THEN jsonb_set(s - 'bringAlong', '{params}', pg_temp.draft_params_down(s->'params', s->>'kind'))
             WHEN jsonb_typeof(s) = 'object' THEN s - 'bringAlong'
             ELSE s END
           ORDER BY o), '[]'::jsonb)
  FROM jsonb_array_elements(statuses) WITH ORDINALITY AS a(s, o);
$f$ LANGUAGE sql;

UPDATE character_status_effects SET params = pg_temp.status_params_down(params, kind)
WHERE params IS DISTINCT FROM pg_temp.status_params_down(params, kind);

UPDATE status_effect_events
SET snapshot = jsonb_set(snapshot, '{params}', pg_temp.status_params_down(snapshot->'params', snapshot->>'kind'))
WHERE jsonb_typeof(snapshot->'params') = 'object'
  AND snapshot->'params' IS DISTINCT FROM pg_temp.status_params_down(snapshot->'params', snapshot->>'kind');

UPDATE skill_tests
SET body = jsonb_set(body, '{failure,statuses}', pg_temp.failure_statuses_down(body->'failure'->'statuses'))
WHERE jsonb_typeof(body->'failure'->'statuses') = 'array';

COMMIT;
-- +goose StatementEnd
