-- +goose Up
-- Corrige vínculos órfãos deixados por exclusões anteriores à criação da chave estrangeira.
UPDATE character_sheets AS s
SET campaign_uuid = NULL
WHERE s.campaign_uuid IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM campaigns AS c WHERE c.uuid = s.campaign_uuid);

ALTER TABLE character_sheets
    ADD CONSTRAINT character_sheets_campaign_uuid_fkey
    FOREIGN KEY (campaign_uuid) REFERENCES campaigns(uuid) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE character_sheets DROP CONSTRAINT character_sheets_campaign_uuid_fkey;
