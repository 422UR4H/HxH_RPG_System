-- migrations/20261222000001_status_ticks.sql
-- +goose Up
-- +goose StatementBegin
BEGIN;

-- Fase 3 dos testes de perícia, PR 2: o que roda sozinho.
--
-- "Cobrado até" (E1): a marca da partida, no relógio. Todo segundo da história até ela já foi
-- cobrado. NULL = linha anterior a ela: a sessão lê o story_at no lugar (nada antes é cobrado).
ALTER TABLE match_clocks ADD COLUMN charged_through TIMESTAMP;

-- O livro de cobranças (E5): uma linha por cobrança (um fechamento de round disputado, um salto
-- do relógio, um segundo de tempo real em que algo aconteceu).
-- cause: 'round' · 'clock' · 'realTime'. story_from/story_to: o trecho da história cobrado
-- (TIMESTAMP ingênuo, como o relógio).
-- body = por personagem, a Vida perdida segundo a segundo (só os segundos com perda) e se o Morto
--        entrou ali, no formato de armazenamento do gateway.
-- refunded_at: o instante real em que o mestre devolveu a Vida dela ao recuar o relógio (E6);
-- NULL = não devolvida.
-- scene/round sem FK, como em skill_test_batches: a gravação fora de turno não garante as linhas.
CREATE TABLE IF NOT EXISTS status_ticks (
  uuid         UUID        PRIMARY KEY,
  match_uuid   UUID        NOT NULL REFERENCES matches(uuid) ON DELETE CASCADE,
  scene_uuid   UUID        NOT NULL,
  round_uuid   UUID        NOT NULL,
  cause        VARCHAR(16) NOT NULL,
  story_from   TIMESTAMP   NOT NULL,
  story_to     TIMESTAMP   NOT NULL,
  body         JSONB       NOT NULL,
  refunded_at  TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_status_ticks_match_to ON status_ticks(match_uuid, story_to);

-- O teste automático (E9): o contêiner é exatamente um de batch_uuid (o lote da falha de um
-- teste), action_uuid (a ação do golpe) ou tick_uuid (a cobrança).
ALTER TABLE skill_tests ADD COLUMN tick_uuid UUID REFERENCES status_ticks(uuid) ON DELETE CASCADE;
ALTER TABLE skill_tests DROP CONSTRAINT skill_tests_container;
ALTER TABLE skill_tests ADD CONSTRAINT skill_tests_container CHECK (
  (origin_kind = 'request' AND batch_uuid IS NOT NULL AND action_uuid IS NULL AND tick_uuid IS NULL) OR
  (origin_kind = 'automatic' AND num_nonnulls(batch_uuid, action_uuid, tick_uuid) = 1) OR
  (origin_kind NOT IN ('request', 'automatic')
    AND batch_uuid IS NULL AND action_uuid IS NOT NULL AND tick_uuid IS NULL));
CREATE INDEX idx_skill_tests_tick ON skill_tests(tick_uuid) WHERE tick_uuid IS NOT NULL;
CREATE INDEX idx_skill_tests_automatic ON skill_tests(match_uuid) WHERE origin_kind = 'automatic';

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
BEGIN;
-- Os testes automáticos não cabem no CHECK antigo: saem antes de ele voltar.
DELETE FROM skill_tests WHERE origin_kind = 'automatic';
DROP INDEX IF EXISTS idx_skill_tests_automatic;
DROP INDEX IF EXISTS idx_skill_tests_tick;
ALTER TABLE skill_tests DROP CONSTRAINT IF EXISTS skill_tests_container;
ALTER TABLE skill_tests DROP COLUMN IF EXISTS tick_uuid;
ALTER TABLE skill_tests ADD CONSTRAINT skill_tests_container CHECK (
  (origin_kind = 'request' AND batch_uuid IS NOT NULL AND action_uuid IS NULL) OR
  (origin_kind <> 'request' AND batch_uuid IS NULL AND action_uuid IS NOT NULL));
DROP TABLE IF EXISTS status_ticks;
ALTER TABLE match_clocks DROP COLUMN IF EXISTS charged_through;
COMMIT;
-- +goose StatementEnd
