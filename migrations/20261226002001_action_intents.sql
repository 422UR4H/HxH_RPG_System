-- +goose Up
-- A declaração sobrevive ao fechamento. O resultado secreto fica fora da ação.
ALTER TABLE actions
    ADD COLUMN stealth boolean NOT NULL DEFAULT false,
    ADD COLUMN search text CHECK (search IN ('Vision', 'Hearing', 'Smell', 'Tact'));

-- +goose Down
ALTER TABLE actions DROP COLUMN search, DROP COLUMN stealth;
