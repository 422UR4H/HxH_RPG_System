// internal/gateway/pg/matchboard/copy.go
package pgmatchboard

import (
	"context"

	"fmt"

	"github.com/google/uuid"

	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
)

// Copy replaces every destination snapshot and its memories. The source
// is read by a single statement, even under READ COMMITTED.
func (r *Repository) Copy(ctx context.Context, src, dst uuid.UUID) error {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return fmt.Errorf("copy match board begin tx: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		_ = tx.Rollback(ctx) // no-op after Commit
	}()

	if src == dst {
		return fmt.Errorf("cannot copy a board onto itself")
	}
	if err := NewRepository(tx).Clear(ctx, dst); err != nil {
		return err
	}
	const query = `
        WITH copied AS (
            INSERT INTO match_boards (match_uuid,map_uuid,grid,bg,pieces,walls,updated_at)
            SELECT $1,map_uuid,grid,bg,pieces,walls,updated_at FROM match_boards WHERE match_uuid=$2
            RETURNING map_uuid
        ), memories AS (
            INSERT INTO player_memories (id,match_id,map_id,player_id,seen_features,updated_at)
            SELECT gen_random_uuid(),$1,m.map_id,m.player_id,m.seen_features,m.updated_at
            FROM player_memories m JOIN copied c ON c.map_uuid=m.map_id WHERE m.match_id=$2
        )
        SELECT count(*) FROM copied`
	var n int
	if err := tx.QueryRow(ctx, query, dst, src).Scan(&n); err != nil {
		return fmt.Errorf("copy match snapshots: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("copy match board: source match %s has no board row", src)
	}
	return tx.Commit(ctx)
}

// Clear is invoked inside the attachment/detachment transaction.
func (r *Repository) Clear(ctx context.Context, id uuid.UUID) error {
	if err := r.Delete(ctx, id); err != nil {
		return err
	}
	return fog.NewPlayerMemoryRepository(r.q).DeleteByMatch(ctx, id)
}
