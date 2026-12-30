//go:build integration

package pgclock_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	pgst "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgse "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	pgmatchevent "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchevent"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/google/uuid"
)

// 23:59:59 tem que sobreviver à ida e volta mesmo com a sessão do banco num fuso diferente:
// a coluna é TIMESTAMP, e o relógio da história é relógio de parede, não instante.
func TestClockSnapshotNaiveRoundTrip(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	master := pgtest.InsertTestUser(t, pool, "gm1", "gm1@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Camp")
	matchUUID, _ := uuid.Parse(pgtest.InsertTestMatch(t, pool, master, camp, "M"))

	storyAt := time.Date(2000, 1, 1, 23, 59, 59, 0, time.UTC)
	limit := time.Date(2000, 1, 1, 23, 59, 58, 0, time.UTC)
	snap := clock.Snapshot{StoryAt: &storyAt, LimitAt: &limit, LimitReason: clock.LimitTurn}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SET LOCAL TIME ZONE 'America/Belem'`); err != nil {
		t.Fatal(err)
	}
	if err := pgclock.UpsertTx(ctx, tx, matchUUID, snap, time.Now()); err != nil {
		t.Fatalf("UpsertTx: %v", err)
	}
	got, err := pgclock.LoadFrom(ctx, tx, matchUUID)
	if err != nil || got == nil {
		t.Fatalf("LoadFrom = %v, %v", got, err)
	}
	if !got.StoryAt.Equal(storyAt) || !got.LimitAt.Equal(limit) || got.LimitReason != clock.LimitTurn || got.Running {
		t.Errorf("round trip in Belem = %+v story %v limit %v", got, got.StoryAt, got.LimitAt)
	}
	var wall string
	if err := tx.QueryRow(ctx, `SELECT story_at::text FROM match_clocks WHERE match_uuid=$1`, matchUUID).Scan(&wall); err != nil {
		t.Fatal(err)
	}
	if wall != "2000-01-01 23:59:59" {
		t.Errorf("stored wall clock = %q", wall)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// e, já commitado, o Load do repositório (outra conexão) lê o mesmo
	loaded, err := pgclock.NewRepository(pool).Load(ctx, matchUUID)
	if err != nil || loaded == nil || !loaded.StoryAt.Equal(storyAt) {
		t.Errorf("Load = %+v, %v", loaded, err)
	}
	if none, err := pgclock.NewRepository(pool).Load(ctx, uuid.New()); err != nil || none != nil {
		t.Errorf("Load of unknown match = %v, %v, want nil", none, err)
	}
}

func TestClockRepositorySaveLoadAndMerge(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	master := pgtest.InsertTestUser(t, pool, "gm2", "gm2@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Camp")
	matchStr := pgtest.InsertTestMatch(t, pool, master, camp, "M")
	matchUUID := uuid.MustParse(matchStr)
	sceneStr := pgtest.InsertTestScene(t, pool, matchStr, "Battle")
	roundStr := pgtest.InsertTestRound(t, pool, sceneStr, "Free")
	repo := pgclock.NewRepository(pool)
	events := pgmatchevent.NewRepository(pool)

	at := time.Date(2000, 1, 1, 8, 0, 0, 0, time.UTC)
	ev := matchevent.Event{
		UUID: uuid.New(), MatchUUID: matchUUID, SceneUUID: uuid.MustParse(sceneStr),
		RoundUUID: uuid.MustParse(roundStr), Kind: matchevent.KindRoundModeChanged,
		Payload: json.RawMessage(`{"a":1}`), CreatedAt: time.Now().UTC(),
	}
	if err := repo.Save(ctx, matchUUID, clock.Snapshot{StoryAt: &at, LimitAt: &at, LimitReason: clock.LimitStart}, &appmatch.ClockEvent{Event: ev}, appmatch.RoundCloseWrites{}); err != nil {
		t.Fatalf("Save with event: %v", err)
	}
	got, err := repo.Load(ctx, matchUUID)
	if err != nil || got == nil || !got.StoryAt.Equal(at) {
		t.Fatalf("Load = %+v, %v", got, err)
	}

	later := at.Add(time.Hour)
	merged := ev
	merged.Payload = json.RawMessage(`{"a":2}`)
	if err := repo.Save(ctx, matchUUID, clock.Snapshot{StoryAt: &later, LimitAt: &at, LimitReason: clock.LimitStart}, &appmatch.ClockEvent{Event: merged, MergeInto: ev.UUID}, appmatch.RoundCloseWrites{}); err != nil {
		t.Fatalf("Save with merge: %v", err)
	}
	list, err := events.ListByMatch(ctx, matchUUID)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListByMatch = %d events, %v; want 1", len(list), err)
	}
	var p map[string]int
	if err := json.Unmarshal(list[0].Payload, &p); err != nil || p["a"] != 2 {
		t.Errorf("payload after merge = %s", list[0].Payload)
	}

	// updated_at vem do Go (o instante do Save), não do now() do banco
	var updatedAt time.Time
	if err := pool.QueryRow(ctx, `SELECT updated_at FROM match_clocks WHERE match_uuid = $1`, matchUUID).Scan(&updatedAt); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(updatedAt); d < -time.Minute || d > time.Minute {
		t.Errorf("updated_at = %v, want about now", updatedAt)
	}
}

// Uma partida de verdade, com relógio e evento próprios, tenta fundir no evento da primeira:
// erro, o payload do evento da primeira não muda e o relógio da segunda não avança (mesma
// transação).
func TestClockMergeIsScopedToTheMatch(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	master := pgtest.InsertTestUser(t, pool, "gm3", "gm3@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Camp")
	repo := pgclock.NewRepository(pool)
	events := pgmatchevent.NewRepository(pool)
	at := time.Date(2000, 1, 1, 8, 0, 0, 0, time.UTC)

	seed := func(name, payload string) (uuid.UUID, matchevent.Event) {
		t.Helper()
		matchStr := pgtest.InsertTestMatch(t, pool, master, camp, name)
		matchUUID := uuid.MustParse(matchStr)
		sceneStr := pgtest.InsertTestScene(t, pool, matchStr, "Battle")
		roundStr := pgtest.InsertTestRound(t, pool, sceneStr, "Free")
		ev := matchevent.Event{
			UUID: uuid.New(), MatchUUID: matchUUID, SceneUUID: uuid.MustParse(sceneStr),
			RoundUUID: uuid.MustParse(roundStr), Kind: matchevent.KindClockAdjusted,
			Payload: json.RawMessage(payload), CreatedAt: time.Now().UTC(),
		}
		snap := clock.Snapshot{StoryAt: &at, LimitAt: &at, LimitReason: clock.LimitStart}
		if err := repo.Save(ctx, matchUUID, snap, &appmatch.ClockEvent{Event: ev}, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatalf("Save %s: %v", name, err)
		}
		return matchUUID, ev
	}
	first, firstEv := seed("First", `{"deltaSeconds":60}`)
	second, secondEv := seed("Second", `{"deltaSeconds":5}`)

	later := at.Add(time.Hour)
	hijack := secondEv
	hijack.Payload = json.RawMessage(`{"deltaSeconds":999}`)
	err := repo.Save(ctx, second, clock.Snapshot{StoryAt: &later, LimitAt: &at, LimitReason: clock.LimitStart},
		&appmatch.ClockEvent{Event: hijack, MergeInto: firstEv.UUID}, appmatch.RoundCloseWrites{})
	if err == nil {
		t.Fatal("merging into another match's event must fail")
	}

	list, err := events.ListByMatch(ctx, first)
	if err != nil || len(list) != 1 {
		t.Fatalf("first match events = %d, %v; want 1", len(list), err)
	}
	var p map[string]int
	if err := json.Unmarshal(list[0].Payload, &p); err != nil || len(p) != 1 || p["deltaSeconds"] != 60 {
		t.Errorf("first match's event payload = %s, want unchanged", list[0].Payload)
	}
	got, err := repo.Load(ctx, second)
	if err != nil || got == nil || !got.StoryAt.Equal(at) {
		t.Errorf("second match's clock = %+v, %v; want still at %v (rolled back)", got, err, at)
	}
}

// A marca "cobrado até" (E1) vai e volta no retrato; sem ela gravada (linha anterior à marca),
// o retrato volta sem marca e o relógio reconstruído lê o StoryAt.
func TestClockChargedThroughRoundTrip(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	master := pgtest.InsertTestUser(t, pool, "gm4", "gm4@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Camp")
	repo := pgclock.NewRepository(pool)
	at := time.Date(2000, 1, 1, 8, 0, 0, 0, time.UTC)
	mark := at.Add(-30 * time.Second)

	tests := []struct {
		name string
		mark *time.Time
		want time.Time // o ChargedThrough do relógio reconstruído
	}{
		{"with mark", &mark, mark},
		{"without mark", nil, at},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matchUUID := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, tt.name))
			snap := clock.Snapshot{StoryAt: &at, LimitAt: &at, LimitReason: clock.LimitStart, ChargedThrough: tt.mark}
			if err := repo.Save(ctx, matchUUID, snap, nil, appmatch.RoundCloseWrites{}); err != nil {
				t.Fatalf("Save: %v", err)
			}
			got, err := repo.Load(ctx, matchUUID)
			if err != nil || got == nil {
				t.Fatalf("Load = %v, %v", got, err)
			}
			switch {
			case tt.mark == nil && got.ChargedThrough != nil:
				t.Errorf("ChargedThrough = %v, want nil", got.ChargedThrough)
			case tt.mark != nil && (got.ChargedThrough == nil || !got.ChargedThrough.Equal(*tt.mark)):
				t.Errorf("ChargedThrough = %v, want %v", got.ChargedThrough, *tt.mark)
			}
			if c := clock.Reconstruct(*got).ChargedThrough(); !c.Equal(tt.want) {
				t.Errorf("reconstructed ChargedThrough = %v, want %v", c, tt.want)
			}
		})
	}

	t.Run("rewind inside a proven empty tail survives reload", func(t *testing.T) {
		id := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Empty tail"))
		c := clock.NewAt(at)
		c.MarkCharged(at.Add(time.Second))
		c.MarkEmptyThrough(at.Add(time.Minute))
		reload := func() {
			if err := repo.Save(ctx, id, c.Snapshot(at), nil, appmatch.RoundCloseWrites{}); err != nil {
				t.Fatal(err)
			}
			got, err := repo.Load(ctx, id)
			if err != nil || got == nil {
				t.Fatalf("Load = %v, %v", got, err)
			}
			c = clock.Reconstruct(*got)
		}
		reload()
		to := at.Add(2 * time.Second)
		c.RewindEmpty(to)
		reload()
		if got := c.ChargedThrough(); !got.Equal(to) {
			t.Fatalf("mark = %v, want %v", got, to)
		}
		c.RewindEmpty(at)
		if got := c.ChargedThrough(); !got.Equal(to) {
			t.Fatalf("rewound across paid second: %v", got)
		}
	})

	// O upsert troca a marca (o caminho de toda gravação de match_clocks).
	t.Run("upsert moves the mark", func(t *testing.T) {
		matchUUID := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Upsert"))
		first := clock.NewAt(at)
		if err := repo.Save(ctx, matchUUID, first.Snapshot(time.Now()), nil, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatal(err)
		}
		first.MarkCharged(at.Add(-time.Second)) // não recua: fica no início
		later := at.Add(10 * time.Second)
		if _, err := first.Set(later, false, time.Now()); err != nil {
			t.Fatal(err)
		}
		first.MarkCharged(later)
		if err := repo.Save(ctx, matchUUID, first.Snapshot(time.Now()), nil, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatal(err)
		}
		got, err := repo.Load(ctx, matchUUID)
		if err != nil || got == nil || got.ChargedThrough == nil || !got.ChargedThrough.Equal(later) {
			t.Errorf("Load = %+v, %v; want mark %v", got, err, later)
		}
	})
}

func TestFreezingRoundTrip(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	master := pgtest.InsertTestUser(t, pool, "gm-cold", "gm-cold@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Cold")
	mid := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Cold"))
	sheet := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &camp, "Cold"))
	at := time.Now().UTC().Truncate(time.Microsecond)
	tick := statustick.Charge{ID: uuid.New(), MatchID: mid, SceneID: uuid.New(), RoundID: uuid.New(), Cause: statustick.CauseClock, From: at, To: at.Add(29 * time.Second), CreatedAt: at}
	e := statuseffect.Effect{ID: uuid.New(), CharacterID: sheet, Kind: statuseffect.KindFreezing, AppliedAt: at, UpdatedAt: at, Params: statuseffect.Params{Intensity: 5, Cold: statuseffect.ColdState{Mode: "cold", Elapsed: 29}}}
	op := func(e statuseffect.Effect) statuseffect.Write {
		return statuseffect.Write{Effect: e, Event: &statuseffect.Event{ID: uuid.New(), Change: statuseffect.ChangeEdited, MatchID: mid, SceneID: tick.SceneID, RoundID: tick.RoundID, TickID: &tick.ID, HappenedAt: tick.To}}
	}
	writes := appmatch.RoundCloseWrites{StatusEffects: []statuseffect.Write{op(e)}, Automatic: appmatch.AutomaticWrites{MatchID: mid, Charges: []statustick.Charge{tick}}}
	clockRepo := pgclock.NewRepository(pool)
	repo := pgse.NewRepository(pool)
	snap := clock.Snapshot{StoryAt: &tick.To, LimitAt: &at, LimitReason: clock.LimitStart, ChargedThrough: &tick.To}
	writes.Automatic.Tests = []skilltest.Check{{ID: uuid.New(), Origin: skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: uuid.New()}, CharacterID: sheet, State: skilltest.StateRolled, Producer: skilltest.ProducerSystem, Against: &e.ID, ResolvedAt: &at}}
	if err := clockRepo.Save(ctx, mid, snap, nil, writes); err == nil {
		t.Fatal("missing tick accepted")
	}
	if rows, err := repo.ListEventsByMatch(ctx, mid); err != nil || len(rows) != 0 {
		t.Fatalf("rollback: %v %v", rows, err)
	}
	// Persistir 29 segundos sem teste e recarregar antes do ponto seguinte.
	testsAtBoundary := writes.Automatic.Tests
	writes.Automatic.Tests = nil
	writes.Automatic.Charges[0] = tick
	if err := clockRepo.Save(ctx, mid, snap, nil, writes); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.ListBySheets(ctx, []uuid.UUID{sheet})
	mark, clockErr := clockRepo.Load(ctx, mid)
	if err != nil || clockErr != nil || mark == nil || mark.ChargedThrough == nil || !mark.ChargedThrough.Equal(tick.To) || len(loaded[sheet]) != 1 || loaded[sheet][0].Params.Cold.Elapsed != 29 {
		t.Fatalf("reload: %+v, %+v, %v, %v", loaded, mark, err, clockErr)
	}
	e = loaded[sheet][0]
	firstTick := tick.ID
	tick.ID = uuid.New()
	tick.From = tick.To
	tick.To = tick.To.Add(time.Second)
	writes.Automatic.Charges[0] = tick
	writes.Automatic.Tests = testsAtBoundary
	writes.Automatic.Tests[0].Origin.TickID = tick.ID
	if n := statuseffect.AdvanceCold(&e.Params, 1); n != 1 {
		t.Fatalf("points = %d", n)
	}
	e.Params.Cold.Bar++
	writes.StatusEffects = []statuseffect.Write{op(e)}
	for range 2 {
		if err := clockRepo.Save(ctx, mid, snap, nil, writes); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.ListEventsByMatch(ctx, mid)
	if err != nil || len(rows) != 2 || rows[0].Effect.Params.Cold.Elapsed != 29 || rows[1].Effect.Params.Cold != e.Params.Cold {
		t.Fatalf("events = %+v %v", rows, err)
	}
	for i, r := range rows {
		if r.Event.TickID == nil || *r.Event.TickID != []uuid.UUID{firstTick, tick.ID}[i] {
			t.Fatal("missing event tick")
		}
	}
	tests, err := pgst.NewRepository(pool).ListAutomaticForMatch(ctx, mid)
	if err != nil || len(tests) != 1 || tests[0].Origin.TickID != tick.ID {
		t.Fatalf("tests = %+v %v", tests, err)
	}
	// O fechamento tardio do turno só acrescenta o evento anterior ao salto.
	older := op(e)
	older.Event.TickID = nil
	older.Event.HappenedAt = at.Add(-time.Second)
	older.Effect.Params.Cold.Bar = 0
	older.EventOnly = true
	if err := repo.Write(ctx, []statuseffect.Write{older}, nil); err != nil {
		t.Fatal(err)
	}
	events, err := repo.ListEventsByMatch(ctx, mid)
	if err != nil || len(events) != 3 || events[0].Event.ID != older.Event.ID {
		t.Fatalf("late event: %+v %v", events, err)
	}
	live, err := repo.ListBySheets(ctx, []uuid.UUID{sheet})
	if err != nil || len(live[sheet]) != 1 || live[sheet][0].Params.Cold != e.Params.Cold {
		t.Fatalf("live = %+v %v", live, err)
	}
}
