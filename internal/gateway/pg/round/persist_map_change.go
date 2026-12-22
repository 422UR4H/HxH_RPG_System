package round

import (
	"context"
	"fmt"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	pgmatchevent "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchevent"
	"github.com/google/uuid"
)

// PersistMapChange compares both origin and revision so even A → B → A
// invalidates outstanding requests. Ordinary board writes never move this pointer.
func (r *Repository) PersistMapChange(ctx context.Context, d appmatch.MapChangeData) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin map change: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	id := d.Destination.MatchUUID
	var origin *uuid.UUID
	if d.Origin != nil {
		if d.Origin.MatchUUID != id {
			return fmt.Errorf("origin belongs to another match")
		}
		origin = &d.Origin.MapUUID
	}
	tag, err := tx.Exec(ctx, `
        UPDATE matches m SET active_map_uuid=$2, map_revision=map_revision+1
        WHERE m.uuid=$1 AND game_start_at IS NOT NULL AND game_end_at IS NULL
          AND map_revision=$3 AND active_map_uuid IS NOT DISTINCT FROM $4::uuid
          AND active_map_uuid IS DISTINCT FROM $2
          AND EXISTS (SELECT 1 FROM maps WHERE uuid=$2 AND campaign_uuid=m.campaign_uuid)`,
		id, d.Destination.MapUUID, d.ExpectedRevision, origin)
	if err != nil {
		return fmt.Errorf("activate map: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("stale or invalid map change")
	}
	boards := pgmatchboard.NewRepository(tx)
	if d.Origin != nil {
		if err := boards.Save(ctx, d.Origin); err != nil {
			return err
		}
	}
	if err := boards.Save(ctx, d.Destination); err != nil {
		return err
	}
	memories := fog.NewPlayerMemoryRepository(tx)
	for _, m := range d.Memories {
		if m.MatchID != id || (m.MapID != d.Destination.MapUUID && (origin == nil || m.MapID != *origin)) {
			return fmt.Errorf("memory belongs to another board")
		}
		if err := memories.Upsert(ctx, m); err != nil {
			return err
		}
	}
	for _, end := range d.UnwrittenRoundEnds {
		if err := ensureSceneAndRound(ctx, tx, id, end.Scene, end.Round); err != nil {
			return err
		}
	}
	p := d.Plan
	if p.OldScene != nil {
		if err := ensureSceneAndRound(ctx, tx, id, p.OldScene, p.OldRound); err != nil {
			return err
		}
	}
	if err := ensureSceneAndRound(ctx, tx, id, p.Scene, p.Round); err != nil {
		return err
	}
	// A cobrança antes do relógio: o retrato leva a marca dela, e as linhas que ela referencia (a
	// cena e o round antigos, os fins pendentes) já foram garantidas acima.
	if err := pgclock.WriteChargeTx(ctx, tx, id, d.Charge); err != nil {
		return err
	}
	if err := pgclock.UpsertTx(ctx, tx, id, p.Clock, time.Now()); err != nil {
		return err
	}
	events := pgmatchevent.NewRepository(tx)
	for _, ev := range d.Events {
		if err := events.Insert(ctx, ev); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

var _ appmatch.IMapChangeRepository = (*Repository)(nil)
