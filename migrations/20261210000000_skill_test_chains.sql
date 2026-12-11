-- migrations/20261210000000_skill_test_chains.sql
-- +goose Up
-- +goose StatementBegin
BEGIN;

-- Fase 2 dos testes de perícia: o teste também pode morar numa ação ou reação (a "corrente"),
-- não só num lote do mestre. O contêiner é um OU outro: batch_uuid (pedido do mestre) ou
-- action_uuid (ação/reação dona). origin_kind diz qual: 'request' = lote; 'action', 'reaction'
-- e 'feint' (o teste do alvo contra a finta) = ação.
ALTER TABLE skill_tests ALTER COLUMN batch_uuid DROP NOT NULL;
ALTER TABLE skill_tests ADD COLUMN origin_kind VARCHAR(16) NOT NULL DEFAULT 'request';
ALTER TABLE skill_tests ADD COLUMN action_uuid UUID REFERENCES actions(uuid) ON DELETE CASCADE;
ALTER TABLE skill_tests ADD CONSTRAINT skill_tests_container CHECK (
  (origin_kind = 'request' AND batch_uuid IS NOT NULL AND action_uuid IS NULL) OR
  (origin_kind <> 'request' AND batch_uuid IS NULL AND action_uuid IS NOT NULL));
CREATE INDEX idx_skill_tests_action ON skill_tests(action_uuid) WHERE action_uuid IS NOT NULL;

-- Os passos da corrente, em ordem: [{kind, testId?}]. NULL = a ação não tem corrente.
ALTER TABLE actions ADD COLUMN chain JSONB;

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
BEGIN;
ALTER TABLE actions DROP COLUMN IF EXISTS chain;
DROP INDEX IF EXISTS idx_skill_tests_action;
-- Os testes de corrente não têm batch_uuid: saem antes para o NOT NULL poder voltar.
DELETE FROM skill_tests WHERE batch_uuid IS NULL;
ALTER TABLE skill_tests DROP CONSTRAINT IF EXISTS skill_tests_container;
ALTER TABLE skill_tests DROP COLUMN IF EXISTS action_uuid;
ALTER TABLE skill_tests DROP COLUMN IF EXISTS origin_kind;
ALTER TABLE skill_tests ALTER COLUMN batch_uuid SET NOT NULL;
COMMIT;
-- +goose StatementEnd
