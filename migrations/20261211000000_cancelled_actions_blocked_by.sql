-- +goose Up
-- +goose StatementBegin
BEGIN;

-- A causa de um cancelamento por status (plano 2026-12-09): os tipos de status que tiraram a ação
-- da fila, fixados no instante do cancelamento (uma revelação posterior não os muda).
-- blocked_by é o que o mestre vê: todos os tipos. blocked_by_owner é o que o dono da ação via
-- naquele instante (statuseffect.Listed) — '{}' quando ele não via nenhum, nunca NULL se houve
-- causa. As duas ficam NULL quando o cancelamento não foi por status (cancel_action do próprio
-- jogador ou do mestre), inclusive em toda linha gravada antes desta migração.
ALTER TABLE cancelled_actions ADD COLUMN IF NOT EXISTS blocked_by       TEXT[];
ALTER TABLE cancelled_actions ADD COLUMN IF NOT EXISTS blocked_by_owner TEXT[];

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
BEGIN;
ALTER TABLE cancelled_actions DROP COLUMN IF EXISTS blocked_by_owner;
ALTER TABLE cancelled_actions DROP COLUMN IF EXISTS blocked_by;
COMMIT;
-- +goose StatementEnd
