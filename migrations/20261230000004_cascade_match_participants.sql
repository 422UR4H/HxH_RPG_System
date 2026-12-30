-- +goose Up
-- O mestre pode adicionar um NPC antes de iniciar a partida.
ALTER TABLE match_participants
    DROP CONSTRAINT match_participants_match_uuid_fkey,
    ADD CONSTRAINT match_participants_match_uuid_fkey
        FOREIGN KEY (match_uuid) REFERENCES matches(uuid) ON DELETE CASCADE;

-- +goose Down
-- A descida restaura a restrição sem recriar os vínculos já excluídos.
ALTER TABLE match_participants
    DROP CONSTRAINT match_participants_match_uuid_fkey,
    ADD CONSTRAINT match_participants_match_uuid_fkey
        FOREIGN KEY (match_uuid) REFERENCES matches(uuid);
