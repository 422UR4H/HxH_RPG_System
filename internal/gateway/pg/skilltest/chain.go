// internal/gateway/pg/skilltest/chain.go
package pgskilltest

import (
	"context"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// WriteChains grava as correntes de testes das ações e reações de um turno, na transação do
// fechamento. Tem que rodar DEPOIS das linhas de actions: o teste referencia a ação
// (skill_tests.action_uuid) e os passos vão em actions.chain, escrito sobre a linha existente.
//
// O ordinal de um teste é o índice dele em Chain.Tests (ou em FeintChecks, no de finta); a ordem
// real de acontecer vem dos passos. HappenedAt, GuardEffectID e WasBroken só vivem no turno e não
// são gravados. Um personagem ou jogador que já não existe é pulado, como no lote.
func WriteChains(ctx context.Context, tx pgx.Tx, matchUUID uuid.UUID, chains []skilltest.Chain) error {
	for i := range chains {
		ch := &chains[i]
		steps, err := encodeSteps(ch.Steps)
		if err != nil {
			return fmt.Errorf("marshal chain of action %s: %w", ch.ActionID, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE actions SET chain = $2 WHERE uuid = $1`, ch.ActionID, steps); err != nil {
			return fmt.Errorf("update chain of action %s: %w", ch.ActionID, err)
		}
		for ord, c := range ch.Tests {
			if err := writeChainCheck(ctx, tx, matchUUID, ch, ord, c); err != nil {
				return err
			}
		}
		for ord, c := range ch.FeintChecks {
			if err := writeChainCheck(ctx, tx, matchUUID, ch, ord, c); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeChainCheck(
	ctx context.Context, tx pgx.Tx, matchUUID uuid.UUID, ch *skilltest.Chain, ordinal int, c *skilltest.Check,
) error {
	body, err := encodeCheck(c)
	if err != nil {
		return fmt.Errorf("marshal skill test %s: %w", c.ID, err)
	}
	const q = `
		INSERT INTO skill_tests
			(uuid, batch_uuid, match_uuid, character_sheet_uuid, ordinal, state, body, origin_kind, action_uuid)
		SELECT $1, NULL, $2, $3, $4, $5, $6, $7, $8
		WHERE EXISTS (SELECT 1 FROM character_sheets WHERE uuid = $3)
		ON CONFLICT (uuid) DO UPDATE SET
			ordinal = EXCLUDED.ordinal, state = EXCLUDED.state, body = EXCLUDED.body
	`
	tag, err := tx.Exec(ctx, q, c.ID, matchUUID, c.CharacterID, ordinal, string(c.State), body,
		string(c.Origin.Kind), ch.ActionID)
	if err != nil {
		return fmt.Errorf("upsert chain skill test %s: %w", c.ID, err)
	}
	if tag.RowsAffected() == 0 { // ficha apagada: o teste é pulado
		return nil
	}
	if readers := c.OppositionViewers(); len(readers) > 0 {
		// A oposição tem leitores próprios. O teste pode ser público e a CD secreta.
		if _, err := tx.Exec(ctx, `INSERT INTO skill_hold_viewers(test_uuid,match_uuid,player_uuid,granted_at,ordinal)
			SELECT $1,$2,p,COALESCE($3,a.opened_at,t.finished_at),pos FROM actions a JOIN turns t ON t.uuid=a.turn_uuid
			CROSS JOIN unnest($4::uuid[]) WITH ORDINALITY readers(p,pos)
			WHERE a.uuid=$5 ON CONFLICT(test_uuid,player_uuid) DO NOTHING`, c.ID, matchUUID, c.ResolvedAt, readers, ch.ActionID); err != nil {
			return fmt.Errorf("gravar leitores da disputa %s: %w", c.ID, err)
		}
	}
	return writeViewers(ctx, tx, matchUUID, c)
}

// ListChainsForMatch devolve as correntes gravadas da partida, por id da ação (ou da reação).
// Os testes voltam na ordem do ordinal; os de finta, separados em FeintChecks. Os automáticos
// que moram na ação (o atordoamento do golpe) ficam de fora: são lidos por ListAutomaticForMatch.
func (r *Repository) ListChainsForMatch(ctx context.Context, matchUUID uuid.UUID) (map[uuid.UUID]skilltest.Chain, error) {
	rows, err := r.q.Query(ctx, `
		SELECT a.uuid, a.actor_uuid, a.react_to_uuid IS NOT NULL, a.chain
		FROM actions a
		JOIN turns t  ON t.uuid = a.turn_uuid
		JOIN rounds ro ON ro.uuid = t.round_uuid
		JOIN scenes s ON s.uuid = ro.scene_uuid
		WHERE s.match_uuid = $1 AND a.chain IS NOT NULL`, matchUUID)
	if err != nil {
		return nil, fmt.Errorf("list chains: %w", err)
	}
	defer rows.Close()

	out := map[uuid.UUID]skilltest.Chain{}
	var ids []uuid.UUID
	for rows.Next() {
		ch := skilltest.Chain{Origin: skilltest.OriginAction}
		var isReaction bool
		var raw []byte
		if err := rows.Scan(&ch.ActionID, &ch.ActorID, &isReaction, &raw); err != nil {
			return nil, fmt.Errorf("scan chain: %w", err)
		}
		if isReaction {
			ch.Origin = skilltest.OriginReaction
		}
		if ch.Steps, err = decodeSteps(raw); err != nil {
			return nil, fmt.Errorf("decode chain of action %s: %w", ch.ActionID, err)
		}
		out[ch.ActionID] = ch
		ids = append(ids, ch.ActionID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chains: %w", err)
	}
	rows.Close()
	if len(ids) == 0 {
		return out, nil
	}

	trows, err := r.q.Query(ctx, `
		SELECT uuid, action_uuid, character_sheet_uuid, body,
		       ARRAY(SELECT player_uuid FROM skill_hold_viewers v WHERE v.test_uuid=t.uuid AND
		                 v.granted_at<=COALESCE((t.body->>'resolvedAt')::timestamptz,v.granted_at) ORDER BY v.ordinal)
		FROM skill_tests t
		WHERE action_uuid = ANY($1) AND origin_kind <> 'automatic'
		ORDER BY action_uuid, ordinal`, ids)
	if err != nil {
		return nil, fmt.Errorf("list chain skill tests: %w", err)
	}
	defer trows.Close()
	byID := map[uuid.UUID]*skilltest.Check{}
	var testIDs []uuid.UUID
	for trows.Next() {
		c := &skilltest.Check{}
		var actionID uuid.UUID
		var body []byte
		var readers []uuid.UUID
		if err := trows.Scan(&c.ID, &actionID, &c.CharacterID, &body, &readers); err != nil {
			return nil, fmt.Errorf("scan chain skill test: %w", err)
		}
		if err := decodeCheck(body, c); err != nil {
			return nil, fmt.Errorf("decode chain skill test %s: %w", c.ID, err)
		}
		if len(readers) > 0 {
			if c.Hold != nil {
				c.Hold.Viewers = readers
			} else if c.Against != nil && !c.NoDifficulty {
				c.ThingViewers = readers
			}
		}
		c.Origin.ActionID = actionID
		ch := out[actionID]
		if c.Origin.Kind == skilltest.OriginFeint {
			ch.FeintChecks = append(ch.FeintChecks, c)
		} else {
			ch.Tests = append(ch.Tests, c)
		}
		out[actionID] = ch
		byID[c.ID] = c
		testIDs = append(testIDs, c.ID)
	}
	if err := trows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chain skill tests: %w", err)
	}
	trows.Close()
	if err := r.attachViewers(ctx, testIDs, byID); err != nil {
		return nil, err
	}
	return out, nil
}
