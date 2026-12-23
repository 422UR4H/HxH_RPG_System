-- +goose Up
-- A perícia declarada na reação sobrevive mesmo quando a esquiva evita a disputa.
ALTER TABLE actions ADD COLUMN grab_resistance text
    CHECK (grab_resistance IS NULL OR
           (reaction_kind IS NOT NULL AND grab_resistance IN ('Force', 'Sneak')));

-- +goose Down
ALTER TABLE actions DROP COLUMN grab_resistance;
