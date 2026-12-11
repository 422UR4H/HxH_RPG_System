-- migrations/20261212000001_cancelled_actions_denied.sql
-- +goose Up
-- Negada pelo mestre: a ação só de teste que perdeu o único teste na fila (fase 2 dos testes de
-- perícia). Cancelamentos antigos ficam false.
ALTER TABLE cancelled_actions ADD COLUMN denied BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE cancelled_actions DROP COLUMN denied;
