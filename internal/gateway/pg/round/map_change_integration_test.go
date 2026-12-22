//go:build integration

package round_test

import (
	"context"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestPersistMapChange(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	master := pgtest.InsertTestUser(t, pool, "gm-change", "gm-change@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Change")
	id := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Match"))
	newBoard := func(name string) *matchboard.Board {
		return &matchboard.Board{MapUUID: uuid.MustParse(pgtest.InsertTestMap(t, pool, camp, name)), MatchUUID: id, Grid: mapentity.DefaultGrid()}
	}
	a, b := newBoard("Forest"), newBoard("City")
	if _, err := pool.Exec(ctx, "UPDATE matches SET game_start_at=$2 WHERE uuid=$1", id, time.Now()); err != nil {
		t.Fatal(err)
	}
	boards := pgmatchboard.NewRepository(pool)
	plan := &matchsession.MapChangePlan{Scene: scene.NewScene(enum.Battle, ""), Round: round.NewRound(enum.Free)}
	arrival := matchevent.Event{UUID: uuid.New(), MatchUUID: id, SceneUUID: plan.Scene.GetID(), RoundUUID: plan.Round.GetID(), Kind: "mapEntered", CreatedAt: time.Now()}
	d := appmatch.MapChangeData{Destination: a, Plan: plan, Events: []matchevent.Event{arrival, arrival}}
	if err := repo.PersistMapChange(ctx, d); err == nil {
		t.Fatal("duplicate history event should roll back")
	}
	if rev, visited, err := boards.MapState(ctx, id); err != nil || rev != 0 || len(visited) != 0 {
		t.Fatalf("partial save %d %v %v", rev, visited, err)
	}
	if c, err := pgclock.LoadFrom(ctx, pool, id); err != nil || c != nil {
		t.Fatalf("partial clock %v %v", c, err)
	}
	d.Events = d.Events[:1]
	if err := repo.PersistMapChange(ctx, d); err != nil {
		t.Fatal(err)
	}
	d.Events[0].UUID = uuid.New()
	d.Origin, d.Destination = a, b
	if err := repo.PersistMapChange(ctx, d); err == nil {
		t.Fatal("stale revision accepted")
	}
	d.ExpectedRevision = 1
	if err := repo.PersistMapChange(ctx, d); err != nil {
		t.Fatal(err)
	}
	if rev, visited, err := boards.MapState(ctx, id); err != nil || rev != 2 || len(visited) != 2 {
		t.Fatalf("wrong state %d %v %v", rev, visited, err)
	}
	if active, err := boards.Get(ctx, id); err != nil || active == nil || active.MapUUID != b.MapUUID {
		t.Fatalf("wrong active board %+v %v", active, err)
	}
}
