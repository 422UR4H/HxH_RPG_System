package match

import (
	"context"
	"errors"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// LoadPerceptionRules lê os cortes e todas as escolhas no mesmo retrato.
func (r *Repository) LoadPerceptionRules(ctx context.Context, id uuid.UUID) (skilltest.PerceptionRules, error) {
	var rules skilltest.PerceptionRules
	err := r.q.QueryRow(ctx, `
 SELECT p.cuts, p.steps, p.walls, COALESCE(
   (SELECT jsonb_object_agg(s.character_uuid,s.sense)
      FROM match_perception_senses s WHERE s.match_uuid=p.match_uuid), '{}'::jsonb)
 FROM match_perception_rules p WHERE p.match_uuid=$1`, id).Scan(&rules.Cuts, &rules.Steps, &rules.Walls, &rules.Senses)
	if errors.Is(err, pgx.ErrNoRows) {
		return skilltest.DefaultPerceptionRules(), nil
	}
	if err != nil {
		return rules, fmt.Errorf("ler regras de percepção: %w", err)
	}
	return rules, rules.Validate()
}

// SavePerceptionRules substitui o conjunto inteiro. O vínculo da ficha com a
// partida também é conferido pelo banco, antes de confirmar os novos cortes.
func (r *Repository) SavePerceptionRules(ctx context.Context, id uuid.UUID, rules skilltest.PerceptionRules) error {
	if err := rules.Validate(); err != nil {
		return err
	}
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return fmt.Errorf("iniciar gravação da percepção: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `
 INSERT INTO match_perception_rules (match_uuid,cuts,steps,walls)
 VALUES ($1,$2,$3,$4)
 ON CONFLICT (match_uuid) DO UPDATE SET cuts=EXCLUDED.cuts, steps=EXCLUDED.steps, walls=EXCLUDED.walls`,
		id, rules.Cuts, rules.Steps, rules.Walls)
	if err != nil {
		return fmt.Errorf("gravar regras de percepção: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM match_perception_senses WHERE match_uuid=$1`, id); err != nil {
		return fmt.Errorf("limpar sentidos da partida: %w", err)
	}
	if len(rules.Senses) > 0 {
		ids := make([]uuid.UUID, 0, len(rules.Senses))
		senses := make([]string, 0, len(rules.Senses))
		for char, sense := range rules.Senses {
			ids = append(ids, char)
			senses = append(senses, string(sense))
		}
		_, err = tx.Exec(ctx, `
   INSERT INTO match_perception_senses (match_uuid, character_uuid, sense)
   SELECT $1, character_uuid, sense FROM unnest($2::uuid[], $3::text[]) AS choices(character_uuid,sense)`, id, ids, senses)
		if err != nil {
			return fmt.Errorf("gravar sentidos da partida: %w", err)
		}
	}
	return tx.Commit(ctx)
}
