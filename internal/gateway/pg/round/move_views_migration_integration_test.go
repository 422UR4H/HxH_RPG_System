//go:build integration

package round_test

import (
	"math"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	"github.com/google/uuid"
)

func TestMoveViewsMigrationPreservesEmptyRecording(t *testing.T) {
	ctx := t.Context()
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	fx := seedMatchAndSheets(t, pool)
	repo := roundrepo.NewRepository(pool)
	at := time.Now().UTC().Truncate(time.Microsecond)
	var ids [2]uuid.UUID
	for i := range ids {
		move := &action.Move{Category: enum.Dash, From: &[3]int{i, 1, 0}, Position: [3]int{i + 1, 1, 0}}
		act := action.NewAction(fx.attackerSheet, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, move, nil, nil, nil, nil, nil)
		ids[i] = act.GetID()
		turn := turnentity.NewTurn(*act)
		turn.SetOpenedAt(at)
		at = at.Add(time.Second)
		turn.Close(at)
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			MatchUUID: fx.matchUUID, Scene: fx.scene, Round: fx.round, Action: act, Turn: turn,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// O primeiro movimento não teve registro. O segundo teve registro sem leitores.
	const before = 20261223000003
	pgtest.MigrateTo(t, before)
	if _, err := pool.Exec(ctx, `UPDATE actions SET move_views = CASE WHEN uuid = $2 THEN '{}'::jsonb END
		WHERE uuid IN ($1, $2)`, ids[0], ids[1]); err != nil {
		t.Fatal(err)
	}

	for pass := 1; pass <= 2; pass++ {
		if pass == 2 {
			pgtest.MigrateTo(t, before)
		}
		var restored bool
		if err := pool.QueryRow(ctx, `SELECT a.move_views IS NULL AND b.move_views IS NOT DISTINCT FROM '{}'::jsonb
			FROM actions a, actions b WHERE a.uuid = $1 AND b.uuid = $2`, ids[0], ids[1]).Scan(&restored); err != nil || !restored {
			t.Fatalf("antes da subida %d, esperava NULL e {}: %v", pass, err)
		}
		pgtest.MigrateTo(t, math.MaxInt64)
		scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
		if err != nil || len(scenes) != 1 || len(scenes[0].Rounds) != 1 || len(scenes[0].Rounds[0].Turns) != 2 {
			t.Fatalf("subida %d, esperava dois turnos no mesmo round: %v", pass, err)
		}
		for i, turn := range scenes[0].Rounds[0].Turns {
			recorded := i == 1
			var flag bool
			var readers int
			if err := pool.QueryRow(ctx, `SELECT move_recorded, (SELECT count(*) FROM action_move_viewers WHERE action_uuid = $1)
				FROM actions WHERE uuid = $1`, ids[i]).Scan(&flag, &readers); err != nil {
				t.Fatal(err)
			}
			if flag != recorded || readers != 0 || (turn.MoveViews != nil) != recorded || len(turn.MoveViews) != 0 {
				t.Fatalf("subida %d, ação %s: registro %t, leitores %d, histórico %#v", pass, ids[i], flag, readers, turn.MoveViews)
			}
			if turn.Action.GetID() != ids[i] || turn.Action.Move == nil || turn.Action.Move.Position != [3]int{i + 1, 1, 0} {
				t.Fatalf("subida %d, movimento %s perdido: %+v", pass, ids[i], turn.Action.Move)
			}
		}
	}
}
