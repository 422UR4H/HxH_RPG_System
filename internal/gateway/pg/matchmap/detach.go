package pgmatchmap

import (
	"context"
	"fmt"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

func (r *Repository) DetachMap(ctx context.Context, matchUUID uuid.UUID) error {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := lockLobby(ctx, tx, matchUUID); err != nil {
		return err
	}
	const query = `DELETE FROM match_maps WHERE match_uuid = $1`
	tag, err := tx.Exec(ctx, query, matchUUID)
	if err != nil {
		return fmt.Errorf("detach match map: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return repository.ErrMatchMapNotFound
	}
	if err := pgmatchboard.NewRepository(tx).Clear(ctx, matchUUID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
