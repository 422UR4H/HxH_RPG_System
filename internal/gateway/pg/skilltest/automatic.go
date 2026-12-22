// internal/gateway/pg/skilltest/automatic.go
package pgskilltest

import (
	"context"
	"errors"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// WriteAutomaticTx grava os testes automáticos (E9) na transação de quem chama (o fechamento de
// turno, de round, o relógio, a troca de cena, o lote): os testes e o que os causou ficam
// duráveis juntos ou não ficam. O contêiner de cada um é o único id não nulo de Origin (TickID,
// ActionID ou BatchID) e tem que já estar gravado nessa transação: a linha do livro de cobranças
// antes, a ação antes, o lote antes.
//
// Upsert por uuid (uma gravação que se cura na próxima não duplica); os leitores entram como os
// da corrente (a primeira concessão fica). O ordinal é o índice em checks. Um personagem ou
// jogador que já não existe é pulado, como no lote.
// Um uuid já gravado por outra origem (lote, corrente) é recusado: o upsert nunca o reescreve.
func WriteAutomaticTx(ctx context.Context, tx pgx.Tx, matchID uuid.UUID, checks []skilltest.Check) error {
	for i := range checks {
		c := &checks[i]
		if c.Origin.Kind != skilltest.OriginAutomatic {
			return fmt.Errorf("skill test %s: origin %q is not automatic", c.ID, c.Origin.Kind)
		}
		body, err := encodeCheck(c)
		if err != nil {
			return fmt.Errorf("marshal automatic skill test %s: %w", c.ID, err)
		}
		const q = `
			INSERT INTO skill_tests
				(uuid, batch_uuid, action_uuid, tick_uuid, match_uuid, character_sheet_uuid,
				 ordinal, state, body, origin_kind)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
			WHERE EXISTS (SELECT 1 FROM character_sheets WHERE uuid = $6)
			ON CONFLICT (uuid) DO UPDATE SET
				ordinal = EXCLUDED.ordinal, state = EXCLUDED.state, body = EXCLUDED.body
			WHERE skill_tests.origin_kind = $10
		`
		tag, err := tx.Exec(ctx, q, c.ID, nilUUID(c.Origin.BatchID), nilUUID(c.Origin.ActionID),
			nilUUID(c.Origin.TickID), matchID, c.CharacterID, i, string(c.State), body,
			string(skilltest.OriginAutomatic))
		if err != nil {
			return fmt.Errorf("upsert automatic skill test %s: %w", c.ID, err)
		}
		if tag.RowsAffected() == 0 {
			// O upsert só reescreve um automático: um teste de lote ou de corrente com o mesmo uuid
			// é recusado, nunca sobrescrito. Fora isso, ficha apagada: o teste é pulado.
			var origin string
			err := tx.QueryRow(ctx, `SELECT origin_kind FROM skill_tests WHERE uuid = $1`, c.ID).Scan(&origin)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				continue
			case err != nil:
				return fmt.Errorf("check origin of skill test %s: %w", c.ID, err)
			default:
				return fmt.Errorf("skill test %s: stored origin %q is not automatic", c.ID, origin)
			}
		}
		if err := writeViewers(ctx, tx, matchID, c); err != nil {
			return err
		}
	}
	return nil
}

// ListAutomaticForMatch devolve os testes automáticos da partida (para o histórico), cada um com
// o contêiner em Origin (TickID, ActionID ou BatchID) e os leitores. Ordem: por contêiner e, nele,
// pelo ordinal.
func (r *Repository) ListAutomaticForMatch(ctx context.Context, matchUUID uuid.UUID) ([]skilltest.Check, error) {
	rows, err := r.q.Query(ctx, `
		SELECT uuid, character_sheet_uuid, batch_uuid, action_uuid, tick_uuid, body
		FROM skill_tests
		WHERE match_uuid = $1 AND origin_kind = 'automatic'
		ORDER BY COALESCE(tick_uuid, action_uuid, batch_uuid), ordinal`, matchUUID)
	if err != nil {
		return nil, fmt.Errorf("list automatic skill tests: %w", err)
	}
	defer rows.Close()

	var out []*skilltest.Check
	byID := map[uuid.UUID]*skilltest.Check{}
	var ids []uuid.UUID
	for rows.Next() {
		c := &skilltest.Check{}
		var batchID, actionID, tickID *uuid.UUID
		var body []byte
		if err := rows.Scan(&c.ID, &c.CharacterID, &batchID, &actionID, &tickID, &body); err != nil {
			return nil, fmt.Errorf("scan automatic skill test: %w", err)
		}
		if err := decodeCheck(body, c); err != nil {
			return nil, fmt.Errorf("decode automatic skill test %s: %w", c.ID, err)
		}
		// O contêiner vem das colunas (a fonte da verdade); o body só guarda o do lote.
		c.Origin = skilltest.Origin{Kind: skilltest.OriginAutomatic}
		if batchID != nil {
			c.Origin.BatchID = *batchID
		}
		if actionID != nil {
			c.Origin.ActionID = *actionID
		}
		if tickID != nil {
			c.Origin.TickID = *tickID
		}
		out = append(out, c)
		byID[c.ID] = c
		ids = append(ids, c.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate automatic skill tests: %w", err)
	}
	rows.Close()
	if len(ids) > 0 {
		if err := r.attachViewers(ctx, ids, byID); err != nil {
			return nil, err
		}
	}
	list := make([]skilltest.Check, 0, len(out))
	for _, c := range out {
		list = append(list, *c)
	}
	return list, nil
}

// nilUUID grava uuid.Nil como NULL.
func nilUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
