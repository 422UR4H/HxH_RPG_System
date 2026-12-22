-- migrations/20261223000000_skill_tests_drop_half_on_success.sql
-- +goose Up
-- +goose StatementBegin
BEGIN;

-- O "Metade no sucesso" saiu (dono, 2026-12-22): quem passa no teste não leva dano nenhum. A
-- opção morava só no dano da falha de um teste, skill_tests.body->'failure'->'damage'->'halfOnSuccess'
-- (gravada com omitempty: só aparece quando era true). Tira a chave; o resto do dano fica.
-- Idempotente: reexecutar não encontra mais a chave. O gateway já ignora a chave numa linha
-- que ainda a tenha.
UPDATE skill_tests
SET body = jsonb_set(body, '{failure,damage}', (body->'failure'->'damage') - 'halfOnSuccess')
WHERE jsonb_typeof(body->'failure'->'damage') = 'object'
  AND body->'failure'->'damage' ? 'halfOnSuccess';

COMMIT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Nada a desfazer: a marca tirada não pode ser restaurada (não se sabe quais testes a tinham), e
-- o código não a lê mais.
SELECT 1;
-- +goose StatementEnd
