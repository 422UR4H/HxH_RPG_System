-- migrations/20261220000000_status_event_tick.sql
-- +goose Up
-- +goose StatementBegin
BEGIN;

-- Fase 3 dos testes de perícia, PR 2: o evento de status que uma cobrança causou (a Cura ou a
-- recuperação desceu a intensidade ou os pontos, o efeito zerou, a perda matou) leva o uuid da
-- cobrança (status_ticks) — o `tickId` do histórico. NULL = o evento não veio de uma cobrança.
-- Sem FK, como scene/round/turn/action desta tabela: a linha do livro vai na mesma transação.
ALTER TABLE status_effect_events ADD COLUMN tick_uuid UUID;

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
BEGIN;
ALTER TABLE status_effect_events DROP COLUMN IF EXISTS tick_uuid;
COMMIT;
-- +goose StatementEnd
