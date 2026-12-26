package match

import (
	"context"
	"fmt"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// SaveVitalViewers substitui a configuração da partida em uma transação. O atalho não
// enumera os PJs e uma concessão pública não precisa de uma linha por jogador.
func (r *Repository) SaveVitalViewers(ctx context.Context, id uuid.UUID, v matchsession.VitalViewers) error {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `INSERT INTO match_vital_settings (match_uuid, all_pcs, changed_at)
		VALUES ($1,$2,$3) ON CONFLICT (match_uuid) DO UPDATE SET
		all_pcs=excluded.all_pcs, changed_at=excluded.changed_at`, id, v.AllPCs, v.ChangedAt); err != nil {
		return fmt.Errorf("gravar atalho das barras: %w", err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM vital_grants WHERE match_uuid=$1`, id); err != nil {
		return err
	}
	for character, g := range v.Characters {
		mode := "players"
		if g.Audience.Everyone {
			mode = "public"
		} else if g.Audience.Owner {
			mode = "owner"
		}
		if _, err = tx.Exec(ctx, `INSERT INTO vital_grants (match_uuid,character_uuid,mode,granted_at)
			VALUES ($1,$2,$3,$4)`, id, character, mode, g.GrantedAt); err != nil {
			return fmt.Errorf("gravar acesso às barras: %w", err)
		}
		if len(g.Audience.Players) > 0 {
			if _, err = tx.Exec(ctx, `INSERT INTO vital_grant_viewers (match_uuid,character_uuid,player_uuid)
				SELECT $1,$2,unnest($3::uuid[])`, id, character, g.Audience.Players); err != nil {
				return fmt.Errorf("gravar leitores das barras: %w", err)
			}
		}
	}
	return tx.Commit(ctx)
}

// LoadVitalViewers lê o atalho e as escolhas individuais no mesmo retrato, inclusive
// quando ainda não existe nenhuma escolha individual.
func (r *Repository) LoadVitalViewers(ctx context.Context, id uuid.UUID) (matchsession.VitalViewers, error) {
	var v matchsession.VitalViewers
	rows, err := r.q.Query(ctx, `SELECT s.all_pcs, s.changed_at, g.character_uuid, g.mode, g.granted_at, p.player_uuid
		FROM match_vital_settings s
		LEFT JOIN vital_grants g USING (match_uuid)
		LEFT JOIN vital_grant_viewers p USING (match_uuid, character_uuid)
		WHERE s.match_uuid=$1 ORDER BY g.character_uuid,p.player_uuid`, id)
	if err != nil {
		return v, fmt.Errorf("ler acesso às barras: %w", err)
	}
	defer rows.Close()
	v.Characters = make(map[uuid.UUID]matchsession.VitalGrant)
	for rows.Next() {
		var char, player *uuid.UUID
		var mode *string
		var granted *time.Time
		if err := rows.Scan(&v.AllPCs, &v.ChangedAt, &char, &mode, &granted, &player); err != nil {
			return matchsession.VitalViewers{}, err
		}
		if char == nil {
			continue
		}
		g := v.Characters[*char]
		g.GrantedAt = *granted
		switch *mode {
		case "owner":
			g.Audience.Owner = true
		case "public":
			g.Audience.Everyone = true
		case "players":
			if player != nil {
				g.Audience.Players = append(g.Audience.Players, *player)
			}
		default:
			return matchsession.VitalViewers{}, fmt.Errorf("modo de acesso às barras inválido para %s", *char)
		}
		v.Characters[*char] = g
	}
	return v, rows.Err()
}
