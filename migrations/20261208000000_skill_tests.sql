-- migrations/20261208000000_skill_tests.sql
-- +goose Up
-- +goose StatementBegin
BEGIN;

-- Lotes de testes de perícia/atributo pedidos pelo mestre. O lote é gravado como retrato: cada
-- mudança gera o lote inteiro e a gravação é upsert, só se a version for maior que a gravada
-- (um retrato velho nunca sobrescreve um novo).
--
-- body = a configuração do lote (modo de mostrar, Público, Passivo, mestre, criação,
--        conclusão, "rolar quem falta", version) no formato de armazenamento do gateway.
-- scene/round/turn sem FK, como em status_effect_events: a gravação fora de turno não garante
-- as linhas, e uma FK recusada envenenaria a fila de cura para sempre. turn_uuid NULL = o
-- pedido foi feito sem turno aberto.
-- concluded_at NULL = lote aberto (o que a sessão recarrega quando nasce).
CREATE TABLE IF NOT EXISTS skill_test_batches (
  uuid          UUID        PRIMARY KEY,
  match_uuid    UUID        NOT NULL REFERENCES matches(uuid) ON DELETE CASCADE,
  scene_uuid    UUID        NOT NULL,
  round_uuid    UUID        NOT NULL,
  turn_uuid     UUID,
  version       INT         NOT NULL,
  concluded_at  TIMESTAMPTZ,
  body          JSONB       NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_skill_test_batches_match
  ON skill_test_batches(match_uuid, created_at);
CREATE INDEX IF NOT EXISTS idx_skill_test_batches_open
  ON skill_test_batches(match_uuid) WHERE concluded_at IS NULL;

-- Um teste por personagem do lote. body = o teste inteiro (CD, condição, falha, dados, resultado,
-- consequência...); state fica numa coluna só para consulta. ordinal guarda a ordem original
-- dos testes dentro do lote.
CREATE TABLE IF NOT EXISTS skill_tests (
  uuid                  UUID        PRIMARY KEY,
  batch_uuid            UUID        NOT NULL REFERENCES skill_test_batches(uuid) ON DELETE CASCADE,
  match_uuid            UUID        NOT NULL,
  character_sheet_uuid  UUID        NOT NULL REFERENCES character_sheets(uuid) ON DELETE CASCADE,
  ordinal               INT         NOT NULL,
  state                 VARCHAR(16) NOT NULL,
  body                  JSONB       NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_skill_tests_batch ON skill_tests(batch_uuid);

-- Quem vê cada teste (jogadores; o mestre sempre vê e não entra). granted_at é o "quem vê daqui
-- para frente": uma linha concedida depois (a finta da fase 2) tem o próprio instante.
CREATE TABLE IF NOT EXISTS skill_test_viewers (
  test_uuid    UUID        NOT NULL REFERENCES skill_tests(uuid) ON DELETE CASCADE,
  player_uuid  UUID        NOT NULL REFERENCES users(uuid) ON DELETE CASCADE,
  match_uuid   UUID        NOT NULL,
  granted_at   TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (test_uuid, player_uuid)
);
CREATE INDEX IF NOT EXISTS idx_skill_test_viewers_player
  ON skill_test_viewers(match_uuid, player_uuid);

-- Preferências do usuário. Hoje uma só: o padrão de "rolar quem falta" ao concluir um lote
-- (sem linha = ligado).
CREATE TABLE IF NOT EXISTS user_preferences (
  user_uuid               UUID        PRIMARY KEY REFERENCES users(uuid) ON DELETE CASCADE,
  skill_test_roll_missing BOOLEAN     NOT NULL DEFAULT TRUE,
  updated_at              TIMESTAMPTZ NOT NULL
);

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
BEGIN;
DROP TABLE IF EXISTS user_preferences;
DROP TABLE IF EXISTS skill_test_viewers;
DROP TABLE IF EXISTS skill_tests;
DROP TABLE IF EXISTS skill_test_batches;
COMMIT;
-- +goose StatementEnd
