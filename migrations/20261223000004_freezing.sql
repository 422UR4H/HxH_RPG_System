-- +goose Up
-- A intensidade antiga não mede o frio. Só o estado ativo e as consequências
-- ainda pendentes começam no nível 1. Eventos e testes resolvidos são históricos.
UPDATE character_status_effects
SET params = '{"intensity":1,"cold":{"mode":"cold","bar":0,"step":0}}'::jsonb
WHERE kind = 'freezing' AND NOT (params ? 'cold');

UPDATE skill_tests AS t
SET body = jsonb_set(body, '{failure,statuses}', (
    SELECT jsonb_agg(
        CASE WHEN draft->>'kind' = 'freezing' AND NOT (draft->'params' ? 'cold' IS TRUE)
             THEN jsonb_set(draft, '{params}', '{"intensity":1,"cold":{"mode":"cold","bar":0,"step":0}}'::jsonb)
             ELSE draft END ORDER BY pos)
    FROM jsonb_array_elements(t.body #> '{failure,statuses}') WITH ORDINALITY AS d(draft, pos)
))
WHERE state IN ('awaiting','swapRequested')
  AND body #> '{failure,statuses}' @> '[{"kind":"freezing"}]'::jsonb;

-- +goose Down
-- A versão antiga não representa a escada. Restaura a intensidade padrão antiga.
UPDATE character_status_effects SET params = '{"intensity":10}'::jsonb WHERE kind = 'freezing';
UPDATE character_status_effects SET params = params - 'coldSource' - 'coldTouch'
WHERE params ? 'coldSource';
UPDATE skill_tests AS t
SET body = jsonb_set(body, '{failure,statuses}', (
    SELECT jsonb_agg(
        CASE WHEN draft->>'kind' = 'freezing'
             THEN jsonb_set(draft, '{params}', '{"intensity":10}'::jsonb)
             ELSE draft END ORDER BY pos)
    FROM jsonb_array_elements(t.body #> '{failure,statuses}') WITH ORDINALITY AS d(draft, pos)
))
WHERE state IN ('awaiting','swapRequested')
  AND body #> '{failure,statuses}' @> '[{"kind":"freezing"}]'::jsonb;
