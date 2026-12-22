package pgmatchmap

import (
	"context"
	"errors"
	"fmt"
	"time"

	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/matchmap/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) GetMatchMap(ctx context.Context, matchUUID uuid.UUID) (*entity.MatchMap, error) {
	const query = `
		SELECT mm.map_uuid::text, mm.attached_at, m.active_map_uuid::text
        FROM matches m LEFT JOIN match_maps mm ON mm.match_uuid = m.uuid
        WHERE m.uuid = $1 AND (mm.map_uuid IS NOT NULL OR m.active_map_uuid IS NOT NULL)
	`
	var initial, active *string
	var attachedAt *time.Time
	err := r.q.QueryRow(ctx, query, matchUUID).Scan(&initial, &attachedAt, &active)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, repository.ErrMatchMapNotFound
		}
		return nil, fmt.Errorf("get match map: %w", err)
	}
	out := &entity.MatchMap{MatchUUID: matchUUID.String()}
	if initial != nil {
		out.MapUUID = *initial
		out.AttachedAt = *attachedAt
	}
	if active != nil {
		out.ActiveMapUUID = *active
	}
	return out, nil
}
