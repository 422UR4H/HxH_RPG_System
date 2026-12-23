-- +goose Up
-- Sem FK porque a soltura remove o efeito na mesma transação.
ALTER TABLE actions ADD COLUMN release_effect_id uuid
    CHECK (release_effect_id IS NULL OR (react_to_uuid IS NULL AND type = 'release'));

-- +goose Down
ALTER TABLE actions DROP COLUMN release_effect_id;
