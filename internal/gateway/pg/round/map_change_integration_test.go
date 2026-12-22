//go:build integration

package round_test

import (
	"context"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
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

// A cobrança dos status que a troca de mapa causou vai na transação dela (fase 3 dos testes, PR 2):
// a linha do livro no round da troca e a marca "cobrado até" no relógio; uma cobrança que não
// grava desfaz a troca inteira.
func TestPersistMapChangeCarriesTheCharge(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	master := pgtest.InsertTestUser(t, pool, "gm-charge-map", "gm-charge-map@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "ChargeMap")
	id := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Match"))
	sheet := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &camp, "victim"))
	if _, err := pool.Exec(ctx, "UPDATE matches SET game_start_at=$2 WHERE uuid=$1", id, time.Now()); err != nil {
		t.Fatal(err)
	}
	dest := &matchboard.Board{MapUUID: uuid.MustParse(pgtest.InsertTestMap(t, pool, camp, "Ponte")), MatchUUID: id, Grid: mapentity.DefaultGrid()}
	story := time.Date(2000, 1, 1, 0, 0, 20, 0, time.UTC)
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	real := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	plan := &matchsession.MapChangePlan{
		Scene: scene.NewScene(enum.Roleplay, ""), Round: round.NewRound(enum.Free),
		Clock: clock.Snapshot{StoryAt: &story, LimitAt: &start, LimitReason: clock.LimitStart, ChargedThrough: &story},
	}
	charge := statustick.Charge{
		ID: uuid.New(), MatchID: id, SceneID: plan.Scene.GetID(), RoundID: plan.Round.GetID(), Cause: statustick.CauseClock,
		From: start, To: story, CreatedAt: real,
		Characters: []statustick.CharacterCharge{{CharacterID: sheet, Losses: []statustick.Loss{{At: story, HP: 20}}}},
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Uma cobrança que não grava (um teste automático de uma cobrança que não existe) desfaz tudo.
	orphan := skilltest.Check{
		ID: uuid.New(), CharacterID: sheet, Origin: skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: uuid.New()},
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
		State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll, NoDifficulty: true,
		Cause: skilltest.CauseClock, ResolvedAt: &real,
	}
	d := appmatch.MapChangeData{Destination: dest, Plan: plan, Charge: appmatch.RoundCloseWrites{
		Automatic: appmatch.AutomaticWrites{MatchID: id, Charges: []statustick.Charge{charge}, Tests: []skilltest.Check{orphan}},
	}}
	if err := repo.PersistMapChange(ctx, d); err == nil {
		t.Fatal("a charge that cannot be written did not roll the map change back")
	}
	if n := count(`SELECT count(*) FROM matches WHERE uuid = $1 AND map_revision = 0 AND active_map_uuid IS NULL`, id); n != 1 {
		t.Fatal("the map change survived a failed charge")
	}
	if c, err := pgclock.LoadFrom(ctx, pool, id); err != nil || c != nil {
		t.Fatalf("partial clock %+v %v", c, err)
	}

	d.Charge.Automatic.Tests = nil
	if err := repo.PersistMapChange(ctx, d); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM status_ticks WHERE uuid = $1 AND round_uuid = $2 AND cause = 'clock'`, charge.ID, plan.Round.GetID()); n != 1 {
		t.Fatalf("charge rows = %d, want the charge on the map change's round", n)
	}
	c, err := pgclock.LoadFrom(ctx, pool, id)
	if err != nil || c == nil || c.ChargedThrough == nil || !c.ChargedThrough.Equal(story) || !c.StoryAt.Equal(story) {
		t.Fatalf("clock = %+v (%v), want story and mark at 00:00:20", c, err)
	}
}
