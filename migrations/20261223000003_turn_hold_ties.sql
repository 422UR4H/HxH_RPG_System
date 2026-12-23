-- +goose Up
-- O empate sobrevive à remoção do teste, mas só se o turno fechar.
ALTER TABLE turns ADD COLUMN tied_holds jsonb
    CHECK (jsonb_typeof(tied_holds) = 'array');

-- +goose Down
ALTER TABLE turns DROP COLUMN tied_holds;
