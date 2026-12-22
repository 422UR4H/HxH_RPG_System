// internal/gateway/pg/map/delete_map.go
package pgmap

import (
	"context"
	"errors"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func (r *Repository) DeleteMap(ctx context.Context, id uuid.UUID) error {
	const query = `DELETE FROM maps WHERE uuid = $1`
	_, err := r.q.Exec(ctx, query, id)
	if err != nil {
		var pgErr *pgconn.PgError
		// ON DELETE RESTRICT retorna 23503 no PostgreSQL 16 e 23001 no 18.
		if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23001") {
			switch pgErr.ConstraintName {
			case "match_maps_map_uuid_fkey", "match_boards_map_uuid_fkey", "matches_active_map_uuid_fkey":
				return repository.ErrMapInUse
			}
		}
		return fmt.Errorf("excluir mapa: %w", err)
	}
	return nil
}
