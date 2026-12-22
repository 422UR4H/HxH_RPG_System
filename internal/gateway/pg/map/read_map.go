// internal/gateway/pg/map/read_map.go
package pgmap

import (
	"context"
	"errors"
	"fmt"

	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) GetMap(ctx context.Context, id uuid.UUID) (*entity.TacticalMap, error) {
	const query = `
		SELECT uuid, campaign_uuid, name, description,
		       fog_mode, grid, bg, pieces, walls, decorations, items,
		       created_at, updated_at
		FROM maps WHERE uuid = $1
	`
	row := r.q.QueryRow(ctx, query, id)
	m := &pgModel{}
	err := row.Scan(
		&m.ID, &m.CampaignID, &m.Name, &m.Description,
		&m.FogMode, &m.Grid, &m.Bg, &m.Pieces, &m.Walls, &m.Decorations, &m.Items,
		&m.CreatedAt, &m.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, repository.ErrMapNotFound
		}
		return nil, fmt.Errorf("get map: %w", err)
	}
	return toEntity(m)
}

func (r *Repository) HasAcceptedEnrollmentForMap(ctx context.Context, mapID, playerID uuid.UUID) (bool, error) {
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM (
                SELECT match_uuid FROM match_maps WHERE map_uuid=$1
                UNION ALL
                SELECT uuid FROM matches WHERE active_map_uuid=$1
            ) mm
			JOIN enrollments e ON e.match_uuid = mm.match_uuid
			JOIN character_sheets cs ON cs.uuid = e.character_sheet_uuid
			WHERE cs.player_uuid = $2 AND e.status = 'accepted'
		)
	`
	var accepted bool
	if err := r.q.QueryRow(ctx, query, mapID, playerID).Scan(&accepted); err != nil {
		return false, fmt.Errorf("consultar inscrição aceita para o mapa: %w", err)
	}
	return accepted, nil
}
