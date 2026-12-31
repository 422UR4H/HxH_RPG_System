//go:build integration

package pgstatuseffect_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
)

func now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

func prone(sheet uuid.UUID, at time.Time) statuseffect.Effect {
	return statuseffect.Effect{
		ID: uuid.New(), CharacterID: sheet, Kind: statuseffect.KindProne,
		AppliedAt: at, UpdatedAt: at,
	}
}

func TestWrite(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	setup := func(t *testing.T) uuid.UUID {
		pgtest.TruncateAll(t, pool)
		player := pgtest.InsertTestUser(t, pool, "pl-se", "pl-se@test.com", "pass")
		return uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &player, nil, nil, "Gon"))
	}
	total := func(t *testing.T) int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM character_status_effects`).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	t.Run("upsert inserts then updates", func(t *testing.T) {
		sheet := setup(t)
		at := now()
		e := statuseffect.Effect{
			ID: uuid.New(), CharacterID: sheet, Kind: statuseffect.KindBleeding,
			Params:    statuseffect.Params{Intensity: 1},
			Alias:     "corte",
			Audience:  &statuseffect.Audience{Everyone: true},
			AppliedAt: at, UpdatedAt: at,
		}
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: e}}, nil); err != nil {
			t.Fatalf("insert: %v", err)
		}
		edited := e
		edited.Params.Intensity = 3
		edited.Alias = ""
		edited.Audience = nil
		edited.AppliedAt = at.Add(time.Hour) // imutável: deve ser ignorado
		edited.UpdatedAt = at.Add(2 * time.Hour)
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: edited}}, nil); err != nil {
			t.Fatalf("update: %v", err)
		}
		got, err := repo.ListBySheets(ctx, []uuid.UUID{sheet})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		want := edited
		want.AppliedAt = at
		if len(got[sheet]) != 1 || !reflect.DeepEqual(got[sheet][0], want) {
			t.Fatalf("got %+v, want %+v", got[sheet], want)
		}
	})

	t.Run("owner audience round trips without players", func(t *testing.T) {
		sheet := setup(t)
		e := prone(sheet, now())
		e.Audience = &statuseffect.Audience{Owner: true}
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: e}}, nil); err != nil {
			t.Fatalf("insert: %v", err)
		}
		got, err := repo.ListBySheets(ctx, []uuid.UUID{sheet})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(got[sheet]) != 1 || !reflect.DeepEqual(got[sheet][0].Audience, &statuseffect.Audience{Owner: true}) {
			t.Fatalf("audience = %+v, want {Owner:true} with nil Players", got[sheet])
		}
	})

	t.Run("delete removes and is idempotent", func(t *testing.T) {
		sheet := setup(t)
		e := prone(sheet, now())
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: e}}, nil); err != nil {
			t.Fatalf("insert: %v", err)
		}
		del := []statuseffect.Write{{Delete: true, Effect: statuseffect.Effect{ID: e.ID}}}
		if err := repo.Write(ctx, del, nil); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if err := repo.Write(ctx, del, nil); err != nil {
			t.Fatalf("second delete: %v", err)
		}
		if n := total(t); n != 0 {
			t.Fatalf("rows = %d, want 0", n)
		}
	})

	t.Run("ops apply in order", func(t *testing.T) {
		sheet := setup(t)
		a, b := prone(sheet, now()), prone(sheet, now())
		// A e B têm a mesma identidade: só cabe B se A for apagado antes.
		err := repo.Write(ctx, []statuseffect.Write{
			{Effect: a},
			{Delete: true, Effect: statuseffect.Effect{ID: a.ID}},
			{Effect: b},
		}, nil)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		got, _ := repo.ListBySheets(ctx, []uuid.UUID{sheet})
		if len(got[sheet]) != 1 || got[sheet][0].ID != b.ID {
			t.Fatalf("got %+v, want only B", got[sheet])
		}
	})

	t.Run("same identity with another uuid replaces the row", func(t *testing.T) {
		sheet := setup(t)
		old := prone(sheet, now())
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: old}}, nil); err != nil {
			t.Fatalf("first write: %v", err)
		}
		fresh := prone(sheet, now().Add(time.Minute))
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: fresh}}, nil); err != nil {
			t.Fatalf("second write: %v", err)
		}
		got, _ := repo.ListBySheets(ctx, []uuid.UUID{sheet})
		if len(got[sheet]) != 1 || got[sheet][0].ID != fresh.ID {
			t.Fatalf("got %+v, want only the last write", got[sheet])
		}
	})

	t.Run("a deleted sheet is skipped, not an error", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		player := pgtest.InsertTestUser(t, pool, "pl-se-del", "pl-se-del@test.com", "pass")
		alive := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &player, nil, nil, "Gon"))
		err := repo.Write(ctx, []statuseffect.Write{
			{Effect: prone(uuid.New(), now())}, // ficha apagada
			{Effect: prone(alive, now())},
		}, nil)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		if n := total(t); n != 1 {
			t.Fatalf("rows = %d, want 1 (only the live sheet)", n)
		}
	})

	t.Run("atomic", func(t *testing.T) {
		sheet := setup(t)
		err := repo.Write(ctx, []statuseffect.Write{
			{Effect: prone(sheet, now())},
			{Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: sheet,
				Kind: statuseffect.Kind(strings.Repeat("x", 40)), AppliedAt: now(), UpdatedAt: now()}}, // kind > VARCHAR(32)
		}, nil)
		if err == nil {
			t.Fatal("expected an error")
		}
		if n := total(t); n != 0 {
			t.Fatalf("rows = %d, want 0", n)
		}
	})

	t.Run("write carries bars in the same transaction", func(t *testing.T) {
		sheet := setup(t)
		hp := func(t *testing.T) (min, curr, max int) {
			t.Helper()
			if err := pool.QueryRow(ctx,
				`SELECT health_min_pts, health_curr_pts, health_max_pts FROM character_sheets WHERE uuid = $1`,
				sheet).Scan(&min, &curr, &max); err != nil {
				t.Fatalf("read hp: %v", err)
			}
			return min, curr, max
		}
		bars := func(curr int) []appmatch.SheetStatusBars {
			return []appmatch.SheetStatusBars{{
				CharacterID: sheet,
				Health:      status.ReconstructBar(-16, curr, 40),
				Stamina:     status.ReconstructBar(0, 10, 10),
				Aura:        status.ReconstructBar(0, 5, 5),
			}}
		}

		if err := repo.Write(ctx, []statuseffect.Write{{Effect: prone(sheet, now())}}, bars(-16)); err != nil {
			t.Fatalf("write: %v", err)
		}
		if n := total(t); n != 1 {
			t.Fatalf("rows = %d, want 1", n)
		}
		if lo, cur, hi := hp(t); lo != -16 || cur != -16 || hi != 40 {
			t.Fatalf("hp = %d/%d/%d, want -16/-16/40", lo, cur, hi)
		}

		// Uma barra que o banco recusa (fora de INT) desfaz também o efeito: uma transação só.
		err := repo.Write(ctx, []statuseffect.Write{{Effect: statuseffect.Effect{
			ID: uuid.New(), CharacterID: sheet, Kind: statuseffect.KindBleeding,
			Params: statuseffect.Params{Intensity: 1}, AppliedAt: now(), UpdatedAt: now(),
		}}}, bars(1<<40))
		if err == nil {
			t.Fatal("expected an error from the bar write")
		}
		if n := total(t); n != 1 {
			t.Fatalf("rows = %d, want 1 — the failed bar must roll the status back", n)
		}
		if _, cur, _ := hp(t); cur != -16 {
			t.Fatalf("hp = %d, want -16 untouched", cur)
		}

		// Só barras, sem efeitos: também grava.
		adjusted := bars(3)
		adjusted[0].Stamina = status.ReconstructBar(0, 0, 10)
		adjusted[0].Aura = status.ReconstructBar(0, 4, 5)
		if err := repo.Write(ctx, nil, adjusted); err != nil {
			t.Fatalf("bars only: %v", err)
		}
		if _, cur, _ := hp(t); cur != 3 {
			t.Fatalf("hp = %d, want 3", cur)
		}
		var sp, aura int
		if err := pool.QueryRow(ctx,
			`SELECT stamina_curr_pts, aura_curr_pts FROM character_sheets WHERE uuid = $1`,
			sheet).Scan(&sp, &aura); err != nil {
			t.Fatalf("read stamina and aura: %v", err)
		}
		if sp != 0 || aura != 4 {
			t.Fatalf("stamina=%d aura=%d, want 0 and 4", sp, aura)
		}
	})

	t.Run("runs inside an outer transaction", func(t *testing.T) {
		sheet := setup(t)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := pgstatuseffect.NewRepository(tx).Write(ctx,
			[]statuseffect.Write{{Effect: prone(sheet, now())}}, nil); err != nil {
			t.Fatalf("write in tx: %v", err)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if n := total(t); n != 0 {
			t.Fatalf("rows = %d, want 0", n)
		}
	})
}

func TestListBySheets(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	t.Run("groups by sheet and orders", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		player := pgtest.InsertTestUser(t, pool, "pl-se2", "pl-se2@test.com", "pass")
		s1 := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &player, nil, nil, "Gon"))
		s2 := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &player, nil, nil, "Killua"))
		s3 := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &player, nil, nil, "Kurapika"))
		at := now()
		late := prone(s1, at.Add(time.Minute))
		early := statuseffect.Effect{ID: uuid.New(), CharacterID: s1, Kind: statuseffect.KindAirborne, AppliedAt: at, UpdatedAt: at}
		other := prone(s2, at)
		unrelated := prone(s3, at)
		err := repo.Write(ctx, []statuseffect.Write{{Effect: late}, {Effect: early}, {Effect: other}, {Effect: unrelated}}, nil)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListBySheets(ctx, []uuid.UUID{s1, s2})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(got) != 2 || len(got[s1]) != 2 || len(got[s2]) != 1 {
			t.Fatalf("grouping wrong: %+v", got)
		}
		if got[s1][0].ID != early.ID || got[s1][1].ID != late.ID {
			t.Fatalf("order wrong: %+v", got[s1])
		}
	})

	t.Run("empty input", func(t *testing.T) {
		got, err := repo.ListBySheets(ctx, nil)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %v, %v; want empty non-nil map", got, err)
		}
	})

	t.Run("round-trips every params field", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		player := pgtest.InsertTestUser(t, pool, "pl-se3", "pl-se3@test.com", "pass")
		sheet := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &player, nil, nil, "Gon"))
		ctrl := uuid.New()
		at := now()
		other := pgtest.InsertTestUser(t, pool, "pl-se4", "pl-se4@test.com", "pass")
		full := Full(sheet, at, ctrl, uuid.MustParse(player), uuid.MustParse(other))
		if err := repo.Write(ctx, full, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListBySheets(ctx, []uuid.UUID{sheet})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		byID := map[uuid.UUID]statuseffect.Effect{}
		for _, e := range got[sheet] {
			byID[e.ID] = e
		}
		for _, w := range full {
			if !reflect.DeepEqual(byID[w.Effect.ID], w.Effect) {
				t.Errorf("kind %s: got %+v, want %+v", w.Effect.Kind, byID[w.Effect.ID], w.Effect)
			}
		}
	})
}

// Full devolve efeitos que, juntos, usam todos os campos de Params, as duas variantes e as
// três formas de audiência.
func Full(sheet uuid.UUID, at time.Time, ctrl, p1, p2 uuid.UUID) []statuseffect.Write {
	mk := func(k statuseffect.Kind, f func(*statuseffect.Effect)) statuseffect.Write {
		e := statuseffect.Effect{ID: uuid.New(), CharacterID: sheet, Kind: k, AppliedAt: at, UpdatedAt: at}
		f(&e)
		return statuseffect.Write{Effect: e}
	}
	return []statuseffect.Write{
		mk(statuseffect.KindParalyzed, func(e *statuseffect.Effect) {
			e.Params = statuseffect.Params{Domains: statuseffect.AllDomains(), Points: 4, Irresistible: true}
			e.Audience = &statuseffect.Audience{Players: []uuid.UUID{p1, p2}}
		}),
		mk(statuseffect.KindInjured, func(e *statuseffect.Effect) {
			e.Params = statuseffect.Params{Injuries: map[statuseffect.Domain]statuseffect.InjuryLevel{
				statuseffect.DomainAttack: statuseffect.InjuryHurt,
				statuseffect.DomainDodge:  statuseffect.InjuryDisabled,
			}, InjuryLevels: map[statuseffect.Domain]int{statuseffect.DomainAttack: 1, statuseffect.DomainDodge: 4}}
			e.Audience = &statuseffect.Audience{Players: []uuid.UUID{}}
		}),
		mk(statuseffect.KindSlowed, func(e *statuseffect.Effect) { e.Params = statuseffect.Params{Penalty: 2} }),
		mk(statuseffect.KindSense, func(e *statuseffect.Effect) {
			e.Sense = statuseffect.SenseTact
			e.Params = statuseffect.Params{
				Level: statuseffect.SenseImpaired, Disadvantage: 1,
				Faces: []statuseffect.TouchFace{statuseffect.FaceBalance, statuseffect.FaceTouch},
				Exit:  statuseffect.ExitRecovery, Points: 12,
				RecoveryTest: statuseffect.TestRef{Skill: enum.Tact, Face: statuseffect.FaceBalance},
			}
		}),
		mk(statuseffect.KindWeakened, func(e *statuseffect.Effect) {
			e.Aptitude = statuseffect.AptitudeMental
			e.Params = statuseffect.Params{
				Disadvantage: 1, Exit: statuseffect.ExitRecovery, Points: 3,
				RecoveryTest: statuseffect.TestRef{Attribute: enum.Resilience},
			}
			e.Alias = "fadiga"
		}),
		mk(statuseffect.KindBleeding, func(e *statuseffect.Effect) {
			e.Params = statuseffect.Params{Intensity: 13, Reserve: 7}
		}),
		mk(statuseffect.KindCompelled, func(e *statuseffect.Effect) {
			e.Params = statuseffect.Params{Conduct: "obedecer o mestre"}
		}),
		mk(statuseffect.KindControlled, func(e *statuseffect.Effect) {
			e.Params = statuseffect.Params{ControllerID: &ctrl}
			e.Audience = &statuseffect.Audience{Everyone: true}
		}),
	}
}

// eventFixture monta mestre, jogador, ficha e partida para os testes de evento.
type eventFixture struct {
	player, sheet, match uuid.UUID
}

func newEventFixture(t *testing.T, pool *pgxpool.Pool, tag string) eventFixture {
	t.Helper()
	pgtest.TruncateAll(t, pool)
	master := pgtest.InsertTestUser(t, pool, "gm-"+tag, "gm-"+tag+"@test.com", "pass")
	player := pgtest.InsertTestUser(t, pool, "pl-"+tag, "pl-"+tag+"@test.com", "pass")
	campaign := pgtest.InsertTestCampaign(t, pool, master, "Camp "+tag)
	match := pgtest.InsertTestMatch(t, pool, master, campaign, "Match "+tag)
	sheet := pgtest.InsertTestCharacterSheet(t, pool, &player, nil, nil, "Gon")
	return eventFixture{player: uuid.MustParse(player), sheet: uuid.MustParse(sheet), match: uuid.MustParse(match)}
}

func (f eventFixture) event(change statuseffect.Change, at time.Time) *statuseffect.Event {
	return &statuseffect.Event{
		ID: uuid.New(), Change: change, MatchID: f.match, SceneID: uuid.New(), RoundID: uuid.New(),
		Listing:    statuseffect.Audience{Everyone: true},
		Views:      map[uuid.UUID]masteraction.View{f.player: masteraction.ViewFull},
		HappenedAt: at,
	}
}

func countEvents(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM status_effect_events`).Scan(&n); err != nil {
		t.Fatalf("count events: %v", err)
	}
	return n
}

func TestListDeathRemovals(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	f := newEventFixture(t, pool, "revive")
	owner := f.player.String()
	sheet := func(name string) uuid.UUID {
		return uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &owner, nil, nil, name))
	}
	absent, prone, applied, elsewhere := sheet("Absent"), sheet("Prone"), sheet("Applied"), sheet("Elsewhere")
	campaign := pgtest.InsertTestCampaign(t, pool, owner, "Other")
	other := uuid.MustParse(pgtest.InsertTestMatch(t, pool, owner, campaign, "Other"))
	at := now()
	op := func(match, id uuid.UUID, kind statuseffect.Kind, change statuseffect.Change) statuseffect.Write {
		ev := f.event(change, at)
		ev.MatchID = match
		return statuseffect.Write{
			Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: id, Kind: kind, AppliedAt: at, UpdatedAt: at},
			Event:  ev, Delete: change == statuseffect.ChangeRemoved,
		}
	}
	err := repo.Write(t.Context(), []statuseffect.Write{
		op(f.match, f.sheet, statuseffect.KindDead, statuseffect.ChangeRemoved),
		op(f.match, f.sheet, statuseffect.KindDead, statuseffect.ChangeRemoved),
		op(f.match, absent, statuseffect.KindDead, statuseffect.ChangeRemoved),
		op(f.match, prone, statuseffect.KindProne, statuseffect.ChangeRemoved),
		op(f.match, applied, statuseffect.KindDead, statuseffect.ChangeApplied),
		op(other, elsewhere, statuseffect.KindDead, statuseffect.ChangeRemoved),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{f.sheet, prone, applied, elsewhere}
	got, err := repo.ListDeathRemovals(t.Context(), f.match, ids)
	if err != nil || len(got) != 1 || got[0] != f.sheet {
		t.Fatalf("removed deaths = %v (%v), want only %s once", got, err, f.sheet)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := repo.ListDeathRemovals(ctx, f.match, nil); err != nil || len(got) != 0 {
		t.Errorf("empty roster = %v (%v), want no query", got, err)
	}
	if _, err := repo.ListDeathRemovals(ctx, f.match, ids); err == nil {
		t.Error("expected the cancelled read to fail")
	}
}

func TestWriteEvents(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	t.Run("event rides its op", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev1")
		at := now()
		ctrl := uuid.New()
		e := statuseffect.Effect{
			ID: uuid.New(), CharacterID: f.sheet, Kind: statuseffect.KindControlled,
			Params: statuseffect.Params{ControllerID: &ctrl}, Alias: "marionete",
			Audience:  &statuseffect.Audience{Players: []uuid.UUID{f.player}},
			AppliedAt: at, UpdatedAt: at,
		}
		ev := f.event(statuseffect.ChangeApplied, at)
		ev.Listing = statuseffect.Audience{Players: []uuid.UUID{}}
		action, hid := uuid.New(), uuid.New()
		other := uuid.MustParse(pgtest.InsertTestUser(t, pool, "ev1-other", "ev1-other@test.com", "pass"))
		ev.ActionID = &action
		ev.HiddenFrom = map[uuid.UUID]uuid.UUID{other: hid}
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: e, Event: ev}}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("events = %d, want 1", len(got))
		}
		if !reflect.DeepEqual(got[0].Effect, e) {
			t.Errorf("snapshot = %+v, want %+v", got[0].Effect, e)
		}
		want := *ev
		if !reflect.DeepEqual(got[0].Event, want) {
			t.Errorf("event = %+v, want %+v", got[0].Event, want)
		}
		if got[0].Event.TurnID != nil {
			t.Errorf("turn = %v, want nil", got[0].Event.TurnID)
		}
		if live, _ := repo.ListBySheets(ctx, []uuid.UUID{f.sheet}); len(live[f.sheet]) != 1 {
			t.Errorf("effect row missing: %+v", live)
		}
	})

	t.Run("snapshot carries the phase 3 PR 2 params", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev-pr2")
		at := now()
		e := statuseffect.Effect{
			ID: uuid.New(), CharacterID: f.sheet, Kind: statuseffect.KindSense, Sense: statuseffect.SenseVision,
			Params: statuseffect.Params{
				Level: statuseffect.SenseImpaired, Disadvantage: 1, Exit: statuseffect.ExitRecovery, Points: 9,
				RecoveryTest: statuseffect.TestRef{Skill: enum.Tenacity},
			},
			AppliedAt: at, UpdatedAt: at,
		}
		b := statuseffect.Effect{
			ID: uuid.New(), CharacterID: f.sheet, Kind: statuseffect.KindBleeding,
			Params: statuseffect.Params{Intensity: 4, Reserve: 9}, AppliedAt: at, UpdatedAt: at,
		}
		ops := []statuseffect.Write{
			{Effect: e, Event: f.event(statuseffect.ChangeApplied, at)},
			{Effect: b, Event: f.event(statuseffect.ChangeApplied, at.Add(time.Millisecond))},
		}
		if err := repo.Write(ctx, ops, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil || len(got) != 2 {
			t.Fatalf("list = %d, %v", len(got), err)
		}
		if !reflect.DeepEqual(got[0].Effect, e) || !reflect.DeepEqual(got[1].Effect, b) {
			t.Errorf("snapshots = %+v / %+v, want %+v / %+v", got[0].Effect, got[1].Effect, e, b)
		}
	})

	// Um efeito gravado antes do PR 2 (sem os campos novos) lê como antes: saída "" (= cause),
	// sem teste, sem níveis, reserva 0.
	t.Run("params written before phase 3 PR 2 read as before", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev-old")
		at := now()
		id := uuid.New()
		if _, err := pool.Exec(ctx, `
			INSERT INTO character_status_effects
				(uuid, character_sheet_uuid, kind, variant, params, alias, applied_at, updated_at)
			VALUES ($1, $2, 'sense', 'vision', '{"level":"impaired","disadvantage":1}', '', $3, $3)`,
			id, f.sheet, at); err != nil {
			t.Fatalf("insert old row: %v", err)
		}
		live, err := repo.ListBySheets(ctx, []uuid.UUID{f.sheet})
		if err != nil || len(live[f.sheet]) != 1 {
			t.Fatalf("list = %+v, %v", live, err)
		}
		p := live[f.sheet][0].Params
		if p.Exit != "" || p.EffectiveExit() != statuseffect.ExitCause || p.RecoveryTest != (statuseffect.TestRef{}) ||
			p.InjuryLevels != nil || p.Reserve != 0 {
			t.Errorf("old params = %+v", p)
		}
	})

	t.Run("missing blocker and action read as nil", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev1b")
		ev := f.event(statuseffect.ChangeApplied, now())
		ev.HiddenFrom = map[uuid.UUID]uuid.UUID{} // vazio grava NULL, como ausente
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: prone(f.sheet, now()), Event: ev}}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		var hiddenNull, actionNull bool
		if err := pool.QueryRow(ctx,
			`SELECT NOT EXISTS (SELECT FROM status_event_viewers WHERE hidden_by IS NOT NULL),action_uuid IS NULL FROM status_effect_events`).Scan(&hiddenNull, &actionNull); err != nil {
			t.Fatalf("read: %v", err)
		}
		if !hiddenNull || !actionNull {
			t.Fatalf("hidden_from NULL=%v action_uuid NULL=%v, want both SQL NULL", hiddenNull, actionNull)
		}
		got, _ := repo.ListEventsByMatch(ctx, f.match)
		if len(got) != 1 || got[0].Event.HiddenFrom != nil || got[0].Event.ActionID != nil {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("a failing op writes no event", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev2")
		bad := statuseffect.Effect{ID: uuid.New(), CharacterID: f.sheet,
			Kind: statuseffect.Kind(strings.Repeat("x", 40)), AppliedAt: now(), UpdatedAt: now()}
		err := repo.Write(ctx, []statuseffect.Write{
			{Effect: prone(f.sheet, now()), Event: f.event(statuseffect.ChangeApplied, now())},
			{Effect: bad, Event: f.event(statuseffect.ChangeApplied, now())},
		}, nil)
		if err == nil {
			t.Fatal("expected an error")
		}
		if n := countEvents(t, pool); n != 0 {
			t.Fatalf("events = %d, want 0", n)
		}
	})

	t.Run("a skipped sheet skips its event", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev3")
		gone := prone(uuid.New(), now())
		err := repo.Write(ctx, []statuseffect.Write{
			{Effect: gone, Event: f.event(statuseffect.ChangeApplied, now())},
			{Delete: true, Effect: gone, Event: f.event(statuseffect.ChangeRemoved, now())},
			{Effect: prone(f.sheet, now()), Event: f.event(statuseffect.ChangeApplied, now())},
		}, nil)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		if n := countEvents(t, pool); n != 1 {
			t.Fatalf("events = %d, want 1 (only the live sheet)", n)
		}
	})

	t.Run("a deleted match skips its event", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev3b")
		ev := f.event(statuseffect.ChangeApplied, now())
		ev.MatchID = uuid.New()
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: prone(f.sheet, now()), Event: ev}}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		if n := countEvents(t, pool); n != 0 {
			t.Fatalf("events = %d, want 0", n)
		}
	})

	t.Run("a repeated event id is ignored", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev4")
		w := statuseffect.Write{Effect: prone(f.sheet, now()), Event: f.event(statuseffect.ChangeApplied, now())}
		if err := repo.Write(ctx, []statuseffect.Write{w}, nil); err != nil {
			t.Fatalf("first: %v", err)
		}
		if err := repo.Write(ctx, []statuseffect.Write{w}, nil); err != nil {
			t.Fatalf("second: %v", err)
		}
		if n := countEvents(t, pool); n != 1 {
			t.Fatalf("events = %d, want 1", n)
		}
	})

	t.Run("runs inside an outer transaction", func(t *testing.T) {
		f := newEventFixture(t, pool, "ev5")
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := pgstatuseffect.NewRepository(tx).Write(ctx, []statuseffect.Write{
			{Effect: prone(f.sheet, now()), Event: f.event(statuseffect.ChangeApplied, now())}}, nil); err != nil {
			t.Fatalf("write in tx: %v", err)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if n := countEvents(t, pool); n != 0 {
			t.Fatalf("events = %d, want 0", n)
		}
	})
}

func TestListEventsByMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	t.Run("orders by happened_at then seq", func(t *testing.T) {
		f := newEventFixture(t, pool, "le1")
		at := now()
		e := prone(f.sheet, at)
		late := f.event(statuseffect.ChangeEdited, at.Add(time.Minute))
		first := f.event(statuseffect.ChangeApplied, at)
		second := f.event(statuseffect.ChangeEdited, at) // mesmo instante: vale a ordem de gravação
		if err := repo.Write(ctx, []statuseffect.Write{
			{Effect: e, Event: late}, {Effect: e, Event: first}, {Effect: e, Event: second},
		}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(got) != 3 || got[0].Event.ID != first.ID || got[1].Event.ID != second.ID || got[2].Event.ID != late.ID {
			t.Fatalf("order wrong: %+v", got)
		}
	})

	t.Run("only that match", func(t *testing.T) {
		f := newEventFixture(t, pool, "le2")
		master := pgtest.InsertTestUser(t, pool, "gm-le2b", "gm-le2b@test.com", "pass")
		campaign := pgtest.InsertTestCampaign(t, pool, master, "Camp le2b")
		otherMatch := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, campaign, "Other"))
		mine := f.event(statuseffect.ChangeApplied, now())
		theirs := f.event(statuseffect.ChangeApplied, now())
		theirs.MatchID = otherMatch
		if err := repo.Write(ctx, []statuseffect.Write{
			{Effect: prone(f.sheet, now()), Event: mine},
			{Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: f.sheet, Kind: statuseffect.KindAirborne,
				AppliedAt: now(), UpdatedAt: now()}, Event: theirs},
		}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil || len(got) != 1 || got[0].Event.ID != mine.ID {
			t.Fatalf("got %+v, %v", got, err)
		}
	})

	t.Run("hold removal keeps empty and populated viewer lists distinct from manual events", func(t *testing.T) {
		f := newEventFixture(t, pool, "hold")
		holder := uuid.New()
		for _, readers := range [][]uuid.UUID{nil, {}, {f.player}} {
			e := statuseffect.Effect{ID: uuid.New(), CharacterID: f.sheet, Kind: statuseffect.KindRestrained,
				Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder}, AppliedAt: now(), UpdatedAt: now()}
			ev := f.event(statuseffect.ChangeRemoved, now())
			ev.HolderViewers = readers
			if err := repo.Write(ctx, []statuseffect.Write{
				{Effect: e}, {Delete: true, Effect: e, Event: ev},
			}, nil); err != nil {
				t.Fatal(err)
			}
			got, err := repo.ListEventsByMatch(ctx, f.match)
			if err != nil || len(got) == 0 || !reflect.DeepEqual(got[len(got)-1].Event.HolderViewers, readers) {
				t.Fatalf("expected readers %#v, got %+v, %v", readers, got, err)
			}
		}
	})

	t.Run("removed keeps its snapshot", func(t *testing.T) {
		f := newEventFixture(t, pool, "le3")
		e := statuseffect.Effect{ID: uuid.New(), CharacterID: f.sheet, Kind: statuseffect.KindBleeding,
			Params: statuseffect.Params{Intensity: 2}, Alias: "corte", AppliedAt: now(), UpdatedAt: now()}
		if err := repo.Write(ctx, []statuseffect.Write{
			{Effect: e, Event: f.event(statuseffect.ChangeApplied, now())},
			{Delete: true, Effect: e, Event: f.event(statuseffect.ChangeRemoved, now().Add(time.Second))},
		}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil || len(got) != 2 {
			t.Fatalf("got %+v, %v", got, err)
		}
		if got[1].Event.Change != statuseffect.ChangeRemoved || !reflect.DeepEqual(got[1].Effect, e) {
			t.Fatalf("removed = %+v, want snapshot %+v", got[1], e)
		}
		if live, _ := repo.ListBySheets(ctx, []uuid.UUID{f.sheet}); len(live[f.sheet]) != 0 {
			t.Fatalf("effect row still there: %+v", live)
		}
	})

	t.Run("an undecodable row is skipped", func(t *testing.T) {
		f := newEventFixture(t, pool, "le4")
		good := f.event(statuseffect.ChangeApplied, now())
		bad := f.event(statuseffect.ChangeApplied, now())
		if err := repo.Write(ctx, []statuseffect.Write{
			{Effect: prone(f.sheet, now()), Event: good}, {Effect: prone(f.sheet, now()), Event: bad},
		}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		if _, err := pool.Exec(ctx, `UPDATE status_effect_events SET snapshot = '[1]' WHERE uuid = $1`, bad.ID); err != nil {
			t.Fatalf("corrupt: %v", err)
		}
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil || len(got) != 1 || got[0].Event.ID != good.ID {
			t.Fatalf("got %+v, %v", got, err)
		}
	})

	t.Run("no events is an empty list", func(t *testing.T) {
		f := newEventFixture(t, pool, "le5")
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %v, %v", got, err)
		}
	})
}

func TestLatestListings(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	t.Run("latest across matches", func(t *testing.T) {
		f := newEventFixture(t, pool, "ll1")
		master := pgtest.InsertTestUser(t, pool, "gm-ll1b", "gm-ll1b@test.com", "pass")
		campaign := pgtest.InsertTestCampaign(t, pool, master, "Camp ll1b")
		matchB := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, campaign, "B"))
		e := prone(f.sheet, now())
		inA := f.event(statuseffect.ChangeApplied, now())
		inA.Listing = statuseffect.Audience{Players: []uuid.UUID{}}
		inB := f.event(statuseffect.ChangeEdited, now().Add(time.Minute))
		inB.MatchID = matchB
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: e, Event: inA}, {Effect: e, Event: inB}}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.LatestListings(ctx, []uuid.UUID{e.ID, uuid.New()})
		if err != nil {
			t.Fatalf("latest: %v", err)
		}
		if len(got) != 1 || !got[e.ID].Everyone {
			t.Fatalf("got %+v, want everyone for the effect only", got)
		}
	})

	t.Run("same happened_at resolved by seq", func(t *testing.T) {
		f := newEventFixture(t, pool, "ll2")
		at := now()
		e := prone(f.sheet, at)
		a := f.event(statuseffect.ChangeApplied, at)
		b := f.event(statuseffect.ChangeEdited, at)
		b.Listing = statuseffect.Audience{Players: []uuid.UUID{f.player}}
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: e, Event: a}, {Effect: e, Event: b}}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.LatestListings(ctx, []uuid.UUID{e.ID})
		if err != nil {
			t.Fatalf("latest: %v", err)
		}
		if l := got[e.ID]; l.Everyone || len(l.Players) != 1 || l.Players[0] != f.player {
			t.Fatalf("got %+v, want [player]", l)
		}
	})

	t.Run("an empty list round-trips as master only", func(t *testing.T) {
		f := newEventFixture(t, pool, "ll3")
		e := prone(f.sheet, now())
		ev := f.event(statuseffect.ChangeApplied, now())
		ev.Listing = statuseffect.Audience{Players: []uuid.UUID{}}
		if err := repo.Write(ctx, []statuseffect.Write{{Effect: e, Event: ev}}, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, _ := repo.LatestListings(ctx, []uuid.UUID{e.ID})
		l, ok := got[e.ID]
		if !ok || l.Everyone || l.Players == nil || len(l.Players) != 0 {
			t.Fatalf("got %+v (%v), want players []", l, ok)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		got, err := repo.LatestListings(ctx, nil)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %v, %v", got, err)
		}
	})
}

func TestReveals(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	t.Run("revealed at is the max across matches and rows", func(t *testing.T) {
		f := newEventFixture(t, pool, "rv1")
		master := pgtest.InsertTestUser(t, pool, "gm-rv1b", "gm-rv1b@test.com", "pass")
		campaign := pgtest.InsertTestCampaign(t, pool, master, "Camp rv1b")
		matchB := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, campaign, "B"))
		eff, other := uuid.New(), uuid.New()
		t0 := now()
		for _, r := range []struct {
			m  uuid.UUID
			id uuid.UUID
			at time.Time
		}{
			{f.match, eff, t0}, {matchB, eff, t0.Add(time.Hour)}, {f.match, eff, t0.Add(time.Minute)},
			{f.match, other, t0.Add(2 * time.Hour)},
		} {
			if err := repo.InsertReveal(ctx, r.m, r.id, r.at); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
		got, err := repo.RevealedAt(ctx, []uuid.UUID{eff, uuid.New()})
		if err != nil {
			t.Fatalf("revealed at: %v", err)
		}
		if len(got) != 1 || !got[eff].Equal(t0.Add(time.Hour)) {
			t.Fatalf("got %v, want only the effect at t0+1h", got)
		}
	})

	t.Run("empty input is a non-nil empty map", func(t *testing.T) {
		got, err := repo.RevealedAt(ctx, nil)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %v, %v", got, err)
		}
	})

	t.Run("cascade with the match", func(t *testing.T) {
		f := newEventFixture(t, pool, "rv2")
		eff := uuid.New()
		if err := repo.InsertReveal(ctx, f.match, eff, now()); err != nil {
			t.Fatalf("insert: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM matches WHERE uuid = $1`, f.match); err != nil {
			t.Fatalf("delete match: %v", err)
		}
		got, err := repo.RevealedAt(ctx, []uuid.UUID{eff})
		if err != nil || len(got) != 0 {
			t.Fatalf("got %v, %v, want the reveal gone with its match", got, err)
		}
	})
}

// TestRevealableInMatch (revisão final do PR 2, achado 3): um efeito é revelável numa partida
// quando tem evento em QUALQUER partida e a ficha dele participa desta — um Escondido aplicado
// na partida A e ainda ativo na B é revelável pelo mestre da B; o de uma ficha fora da B, não.
func TestRevealableInMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	f := newEventFixture(t, pool, "he1")
	master := pgtest.InsertTestUser(t, pool, "gm-he1b", "gm-he1b@test.com", "pass")
	campaign := pgtest.InsertTestCampaign(t, pool, master, "Camp he1b")
	matchB := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, campaign, "B"))
	matchC := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, campaign, "C"))
	// A ficha participa da partida do evento (A) e da B; não da C.
	pgtest.InsertTestMatchParticipant(t, pool, f.match.String(), f.sheet.String(), now())
	pgtest.InsertTestMatchParticipant(t, pool, matchB.String(), f.sheet.String(), now())
	e := prone(f.sheet, now())
	if err := repo.Write(ctx, []statuseffect.Write{{Effect: e, Event: f.event(statuseffect.ChangeApplied, now())}}, nil); err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, c := range []struct {
		name  string
		match uuid.UUID
		eff   uuid.UUID
		want  bool
	}{
		{"event in the match, sheet a participant", f.match, e.ID, true},
		{"event in another match, sheet a participant here", matchB, e.ID, true},
		{"sheet not a participant here", matchC, e.ID, false},
		{"unknown effect", f.match, uuid.New(), false},
		{"nil effect", f.match, uuid.Nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := repo.RevealableInMatch(ctx, c.match, c.eff)
			if err != nil || got != c.want {
				t.Fatalf("got %v, %v, want %v", got, err, c.want)
			}
		})
	}
}

// Versões do goose em volta da migração dos parâmetros da fase 3 (níveis, intensidade, Preso).
const (
	beforeParamsLevels = 20261212000001
	paramsLevels       = 20261213000000
)

func intPtr(v int) *int { return &v }

// rawJSON lê uma coluna JSON por SQL cru, já decodificada para comparar sem ordem de chaves.
func rawJSON(t *testing.T, pool *pgxpool.Pool, q string, args ...any) any {
	t.Helper()
	var raw []byte
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&raw); err != nil {
		t.Fatalf("raw json %q: %v", q, err)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	return v
}

func decoded(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("unmarshal %s: %v", s, err)
	}
	return v
}

// TestStatusParamsMigration desce o banco para antes da migração 20261213000000, grava linhas no
// formato antigo por SQL cru (efeito, evento, teste com status na falha), sobe e lê pelos
// repositórios; depois desce de novo e confere o formato antigo de volta.
func TestStatusParamsMigration(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	tests := pgskilltest.NewRepository(pool)
	ctx := context.Background()
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })

	f := newEventFixture(t, pool, "mig")
	pgtest.MigrateTo(t, beforeParamsLevels)

	at := now()
	type oldEffect struct {
		id      uuid.UUID
		kind    statuseffect.Kind
		variant string
		params  string
	}
	olds := []oldEffect{
		{uuid.New(), statuseffect.KindBleeding, "", `{"hpPerRound": 1}`},
		{uuid.New(), statuseffect.KindSense, string(statuseffect.SenseVision), `{"level": "impaired", "disadvantage": true}`},
		{uuid.New(), statuseffect.KindWeakened, string(statuseffect.AptitudeMental), `{"disadvantage": false, "penalty": 2}`},
		{uuid.New(), statuseffect.KindSlowed, "", `{"penalty": 2}`},
		{uuid.New(), statuseffect.KindRestrained, "", `{}`},
	}
	for i, o := range olds {
		if _, err := pool.Exec(ctx, `
			INSERT INTO character_status_effects
				(uuid, character_sheet_uuid, kind, variant, params, applied_at, updated_at)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6, $6)`,
			o.id, f.sheet, string(o.kind), o.variant, o.params, at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("insert old effect %s: %v", o.kind, err)
		}
	}
	eventSnapshot := func(kind statuseffect.Kind, params string) string {
		return `{"id": "` + uuid.NewString() + `", "characterId": "` + f.sheet.String() + `", "kind": "` +
			string(kind) + `", "params": ` + params + `, "appliedAt": "2026-12-01T00:00:00Z", "updatedAt": "2026-12-01T00:00:00Z"}`
	}
	insertEvent := func(snapshot string, happened time.Time) uuid.UUID {
		t.Helper()
		id := uuid.New()
		if _, err := pool.Exec(ctx, `
			INSERT INTO status_effect_events
				(uuid, effect_uuid, character_sheet_uuid, match_uuid, scene_uuid, round_uuid, change,
				 snapshot, listing, views, happened_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'applied', $7::jsonb, '{"everyone": true}', '{}', $8)`,
			id, uuid.New(), f.sheet, f.match, uuid.New(), uuid.New(), snapshot, happened); err != nil {
			t.Fatalf("insert old event: %v", err)
		}
		return id
	}
	bleedEvent := insertEvent(eventSnapshot(statuseffect.KindBleeding, `{"hpPerRound": 2}`), at)
	slowEvent := insertEvent(eventSnapshot(statuseffect.KindSlowed, `{"penalty": 3}`), at.Add(time.Second))

	batchID, testID := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO skill_test_batches (uuid, match_uuid, scene_uuid, round_uuid, version, body, created_at)
		VALUES ($1, $2, $3, $4, 1, $5::jsonb, $6)`,
		batchID, f.match, uuid.New(), uuid.New(),
		`{"display": "afterRoll", "public": true, "passive": false, "masterId": "`+uuid.NewString()+
			`", "createdAt": "2026-12-01T00:00:00Z", "version": 1}`, at); err != nil {
		t.Fatalf("insert old batch: %v", err)
	}
	checkBody := `{"originKind": "request", "originBatchId": "` + batchID.String() + `",
		"subject": {"skill": "Vitality"}, "difficulty": {"value": 15}, "producer": "system", "state": "awaiting",
		"failure": {"statuses": [
			{"kind": "bleeding", "params": {"hpPerRound": 3}},
			{"kind": "sense", "sense": "hearing", "params": {"level": "impaired", "disadvantage": true}},
			{"kind": "weakened", "aptitude": "mental", "params": {"disadvantage": false, "penalty": 1}},
			{"kind": "slowed", "params": {"penalty": 1}},
			{"kind": "restrained", "params": {}}
		]}}`
	if _, err := pool.Exec(ctx, `
		INSERT INTO skill_tests (uuid, batch_uuid, match_uuid, character_sheet_uuid, ordinal, state, body)
		VALUES ($1, $2, $3, $4, 0, 'awaiting', $5::jsonb)`,
		testID, batchID, f.match, f.sheet, checkBody); err != nil {
		t.Fatalf("insert old skill test: %v", err)
	}

	pgtest.MigrateTo(t, math.MaxInt64)

	t.Run("effects read in the new shape", func(t *testing.T) {
		got, err := repo.ListBySheets(ctx, []uuid.UUID{f.sheet})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		want := []statuseffect.Params{
			{Intensity: 10},
			{Level: statuseffect.SenseImpaired, Disadvantage: 1},
			{Penalty: 2},
			{Disadvantage: 1},
			{RestrainedBy: statuseffect.RestraintThing},
		}
		if len(got[f.sheet]) != len(want) {
			t.Fatalf("got %d effects, want %d", len(got[f.sheet]), len(want))
		}
		for i, e := range got[f.sheet] {
			if e.ID != olds[i].id || !reflect.DeepEqual(e.Params, want[i]) {
				t.Errorf("%s: got %+v, want %+v", olds[i].kind, e.Params, want[i])
			}
		}
	})

	t.Run("event snapshots read in the new shape", func(t *testing.T) {
		// A leitura dos eventos é a de hoje (tick_uuid, 20261222000002): o banco sobe até o fim.
		pgtest.MigrateTo(t, math.MaxInt64)
		got, err := repo.ListEventsByMatch(ctx, f.match)
		if err != nil {
			t.Fatalf("list events: %v", err)
		}
		want := map[uuid.UUID]statuseffect.Params{
			bleedEvent: {Intensity: 20},
			slowEvent:  {Disadvantage: 1},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d events, want %d", len(got), len(want))
		}
		for _, rec := range got {
			if !reflect.DeepEqual(rec.Effect.Params, want[rec.Event.ID]) {
				t.Errorf("event %s: got %+v, want %+v", rec.Event.ID, rec.Effect.Params, want[rec.Event.ID])
			}
		}
	})

	t.Run("failure statuses read in the new shape", func(t *testing.T) {
		batches, err := tests.ListForMatch(ctx, f.match)
		if err != nil {
			t.Fatalf("list skill tests: %v", err)
		}
		if len(batches) != 1 || len(batches[0].Checks) != 1 {
			t.Fatalf("got %+v", batches)
		}
		want := []statuseffect.ParamsInput{
			{Intensity: intPtr(30)},
			{Level: statuseffect.SenseImpaired, Disadvantage: intPtr(1)},
			// No rascunho, ausente = padrão 1: o false vira 0 para não passar a aplicar 1 nível.
			{Penalty: intPtr(1), Disadvantage: intPtr(0)},
			{Disadvantage: intPtr(1)},
			{RestrainedBy: statuseffect.RestraintThing},
		}
		statuses := batches[0].Checks[0].Failure.Statuses
		if len(statuses) != len(want) {
			t.Fatalf("got %d statuses, want %d", len(statuses), len(want))
		}
		for i, d := range statuses {
			if !reflect.DeepEqual(d.Params, want[i]) {
				t.Errorf("%s: got %+v, want %+v", d.Kind, d.Params, want[i])
			}
		}
	})

	t.Run("down restores the old shape", func(t *testing.T) {
		// Uma linha já no formato novo, que o Down também precisa levar ao antigo.
		kilPlayer := f.player.String()
		other := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &kilPlayer, nil, nil, "Kil"))
		if _, err := pool.Exec(ctx, `
			INSERT INTO character_status_effects
				(uuid, character_sheet_uuid, kind, variant, params, applied_at, updated_at)
			VALUES ($1, $2, 'bleeding', '', '{"intensity": 25}', $4, $4),
			       ($3, $2, 'restrained', '', $5::jsonb, $4, $4)`,
			uuid.New(), other, uuid.New(), at,
			`{"by": "thing", "difficulty": {"value": 17, "dice": [10, 10], "rolled": [9, 8]}, "difficultyDisplayMode": "hidden"}`,
		); err != nil {
			t.Fatalf("insert new-shape effects: %v", err)
		}
		pgtest.MigrateTo(t, beforeParamsLevels)
		defer pgtest.MigrateTo(t, paramsLevels)

		effectParams := func(sheet uuid.UUID, kind statuseffect.Kind) any {
			return rawJSON(t, pool, `SELECT params FROM character_status_effects
				WHERE character_sheet_uuid = $1 AND kind = $2`, sheet, string(kind))
		}
		for _, c := range []struct {
			sheet uuid.UUID
			kind  statuseffect.Kind
			want  string
		}{
			{f.sheet, statuseffect.KindBleeding, `{"hpPerRound": 1}`},
			{f.sheet, statuseffect.KindSense, `{"level": "impaired", "disadvantage": true}`},
			{f.sheet, statuseffect.KindWeakened, `{"penalty": 2}`},
			{f.sheet, statuseffect.KindSlowed, `{"penalty": 1}`},
			{f.sheet, statuseffect.KindRestrained, `{}`},
			{other, statuseffect.KindBleeding, `{"hpPerRound": 2}`},
			{other, statuseffect.KindRestrained, `{}`},
		} {
			if got := effectParams(c.sheet, c.kind); !reflect.DeepEqual(got, decoded(t, c.want)) {
				t.Errorf("%s: got %v, want %s", c.kind, got, c.want)
			}
		}
		if got := rawJSON(t, pool, `SELECT snapshot->'params' FROM status_effect_events WHERE uuid = $1`, bleedEvent); !reflect.DeepEqual(got, decoded(t, `{"hpPerRound": 2}`)) {
			t.Errorf("bleeding event: got %v", got)
		}
		if got := rawJSON(t, pool, `SELECT snapshot->'params' FROM status_effect_events WHERE uuid = $1`, slowEvent); !reflect.DeepEqual(got, decoded(t, `{"penalty": 1}`)) {
			t.Errorf("slowed event: got %v", got)
		}
		got := rawJSON(t, pool, `
			SELECT jsonb_agg(s->'params' ORDER BY o)
			FROM skill_tests, jsonb_array_elements(body->'failure'->'statuses') WITH ORDINALITY AS a(s, o)
			WHERE uuid = $1`, testID)
		want := decoded(t, `[{"hpPerRound": 3}, {"level": "impaired", "disadvantage": true}, {"disadvantage": false, "penalty": 1}, {"penalty": 1}, {}]`)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("failure statuses: got %v, want %v", got, want)
		}
	})
}

// TestStatusParamsRoundTrip grava e lê os parâmetros novos: Preso por coisa com CD rolada, por
// personagem com quem segura, Lento em níveis e intensidade — no efeito e no retrato do evento.
func TestStatusParamsRoundTrip(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatuseffect.NewRepository(pool)
	ctx := context.Background()

	f := newEventFixture(t, pool, "rt")
	kilPlayer := f.player.String()
	other := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &kilPlayer, nil, nil, "Kil"))
	holder := uuid.New()
	at := now()
	mk := func(sheet uuid.UUID, k statuseffect.Kind, p statuseffect.Params, i int) statuseffect.Write {
		ts := at.Add(time.Duration(i) * time.Second)
		return statuseffect.Write{
			Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: sheet, Kind: k, Params: p, AppliedAt: ts, UpdatedAt: ts},
			Event:  f.event(statuseffect.ChangeApplied, ts),
		}
	}
	ops := []statuseffect.Write{
		mk(f.sheet, statuseffect.KindRestrained, statuseffect.Params{
			RestrainedBy: statuseffect.RestraintThing,
			Difficulty:   &statuseffect.Difficulty{Value: 17, Dice: []int{10, 10}, Rolled: []int{9, 8}},
			DisplayMode:  statuseffect.DisplayAfterRoll,
		}, 0),
		mk(f.sheet, statuseffect.KindSlowed, statuseffect.Params{Disadvantage: 2}, 1),
		mk(f.sheet, statuseffect.KindBleeding, statuseffect.Params{Intensity: 15}, 2),
		mk(other, statuseffect.KindRestrained, statuseffect.Params{
			RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder,
		}, 3),
	}
	if err := repo.Write(ctx, ops, nil); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := repo.ListBySheets(ctx, []uuid.UUID{f.sheet, other})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	all := append(got[f.sheet], got[other]...)
	if len(all) != len(ops) {
		t.Fatalf("got %d effects, want %d", len(all), len(ops))
	}
	for i, e := range all {
		if !reflect.DeepEqual(e, ops[i].Effect) {
			t.Errorf("effect %d: got %+v, want %+v", i, e, ops[i].Effect)
		}
	}
	events, err := repo.ListEventsByMatch(ctx, f.match)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != len(ops) {
		t.Fatalf("got %d events, want %d", len(events), len(ops))
	}
	for i, rec := range events {
		if !reflect.DeepEqual(rec.Effect.Params, ops[i].Effect.Params) {
			t.Errorf("event %d: got %+v, want %+v", i, rec.Effect.Params, ops[i].Effect.Params)
		}
	}
}

func TestVisibilityMigration(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	ctx := context.Background()
	f := newEventFixture(t, pool, "visibility")
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	pgtest.MigrateTo(t, 20261223000004)
	at := now()
	effect, event, hidden := uuid.New(), uuid.New(), uuid.New()
	other := uuid.MustParse(pgtest.InsertTestUser(t, pool, "other", "other@test.com", "pass"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO character_status_effects(uuid,character_sheet_uuid,kind,audience,applied_at,updated_at)
		VALUES($1,$2,'prone','{"owner":true}',$3,$3)`, effect, f.sheet, at)
	exec(`INSERT INTO status_effect_events(uuid,effect_uuid,character_sheet_uuid,match_uuid,scene_uuid,round_uuid,change,
		snapshot,listing,views,hidden_from,happened_at) VALUES($1,$2,$3,$4,$5,$6,'applied',
		'{"kind":"prone","params":{},"audience":{"players":[]},"holderViewers":[]}',
		jsonb_build_object('players',jsonb_build_array($7::uuid)), jsonb_build_object($7::text,'full'),
		jsonb_build_object($8::text,$9::uuid),$10)`, event, effect, f.sheet, f.match, uuid.New(), uuid.New(), f.player, other.String(), hidden, at)
	pgtest.MigrateTo(t, math.MaxInt64)
	repo := pgstatuseffect.NewRepository(pool)
	live, err := repo.ListBySheets(ctx, []uuid.UUID{f.sheet})
	if err != nil || len(live[f.sheet]) != 1 || !live[f.sheet][0].Audience.Owner {
		t.Fatalf("efeito ativo %+v, %v", live, err)
	}
	records, err := repo.ListEventsByMatch(ctx, f.match)
	if err != nil || len(records) != 1 {
		t.Fatalf("histórico %+v, %v", records, err)
	}
	rec := records[0]
	if rec.Effect.Audience == nil || rec.Effect.Audience.Players == nil || len(rec.Effect.Audience.Players) != 0 || rec.Event.HolderViewers == nil || rec.Event.HiddenFrom[other] != hidden || rec.Event.Views[f.player] != masteraction.ViewFull || !rec.Event.Listing.Lists(f.player) || rec.Event.Listing.Lists(other) {
		t.Fatalf("evento migrado %+v", rec)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_event_viewers WHERE event_uuid=$1 AND
		((granted_at=$2 AND player_uuid=$3) OR (granted_at IS NULL AND hidden_by=$4 AND player_uuid=$5))`, event, at, f.player, hidden, other).Scan(&n); err != nil || n != 2 {
		t.Fatalf("provas de acesso %d, %v", n, err)
	}
	pgtest.MigrateTo(t, 20261223000004)
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT snapshot->'holderViewers'='[]'::jsonb AND snapshot->'audience'='{"players":[]}'::jsonb AND
		views->>$1='full' AND hidden_from->>$2=$3 AND listing->'players'->>0=$1 FROM status_effect_events WHERE uuid=$4`, f.player.String(), other.String(), hidden.String(), event).Scan(&ok); err != nil || !ok {
		t.Fatalf("volta dos leitores %v, %v", ok, err)
	}
}

// A primeira operação conserva a transação aberta até o PostgreSQL confirmar
// que a segunda está esperando por ela. Sem disputa real a ordem não é provada.
func TestRevealRacePreservesEventRoles(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	for _, tc := range []struct {
		name         string
		publishFirst bool
	}{{"publish before write", true}, {"write before publish", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newEventFixture(t, pool, "race")
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			at := now()
			other := uuid.MustParse(pgtest.InsertTestUser(t, pool, "race-other", "race-other@test.com", "pass"))
			control, hiddenBy, anchor := uuid.New(), uuid.New(), uuid.New()
			e := prone(f.sheet, at)
			e.Kind = statuseffect.KindControlled
			e.Params.ControllerID = &control
			e.Audience = &statuseffect.Audience{Owner: true}
			ev := f.event(statuseffect.ChangeApplied, at)
			ev.ActionID = &anchor
			ev.Listing = statuseffect.Audience{Players: []uuid.UUID{f.player}}
			ev.Views[other] = masteraction.ViewFull
			ev.ControllerViewers = []uuid.UUID{f.player}
			ev.ControllerHiddenBy = &hiddenBy
			write := func(repo *pgstatuseffect.Repository) error {
				return repo.Write(ctx, []statuseffect.Write{{Effect: e, Event: ev}}, nil)
			}
			publish := func(repo *pgstatuseffect.Repository) error { return repo.InsertReveal(ctx, f.match, e.ID, at) }
			first, second := write, publish
			if tc.publishFirst {
				first, second = publish, write
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if err := first(pgstatuseffect.NewRepository(tx)); err != nil {
				t.Fatal(err)
			}
			waiter, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			waiterPID := int(waiter.Conn().PgConn().PID())
			done := make(chan error, 1)
			go func() {
				defer waiter.Release()
				done <- second(pgstatuseffect.NewRepository(waiter))
			}()
			for {
				select {
				case err := <-done:
					t.Fatalf("a segunda operação não esperou: %v", err)
				case <-time.After(5 * time.Millisecond):
				}
				var blocked bool
				if err := pool.QueryRow(ctx, `SELECT $1::int=ANY(pg_blocking_pids($2))`, int(tx.Conn().PgConn().PID()), waiterPID).Scan(&blocked); err != nil {
					t.Fatal(err)
				}
				if blocked {
					break
				}
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			repo := pgstatuseffect.NewRepository(pool)
			events, err := repo.ListEventsByMatch(ctx, f.match)
			if err != nil || len(events) != 1 {
				t.Fatalf("eventos %v, %v", events, err)
			}
			got := events[0]
			if got.AnchorStored || !got.Event.Revealed || len(got.Event.Views) != 0 || got.Event.ActionID == nil || *got.Event.ActionID != anchor ||
				got.Event.ControllerHiddenBy == nil || *got.Event.ControllerHiddenBy != hiddenBy ||
				!reflect.DeepEqual(got.Event.ControllerViewers, ev.ControllerViewers) || !reflect.DeepEqual(got.Effect.Audience, e.Audience) {
				t.Fatalf("perdeu papéis da referência: %+v", got)
			}
			latest, err := repo.LatestListings(ctx, []uuid.UUID{e.ID})
			if err != nil || !reflect.DeepEqual(latest[e.ID], ev.Listing) {
				t.Fatalf("última lista %+v, %v", latest, err)
			}
			var rows int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_event_viewers WHERE event_uuid=$1`, ev.ID).Scan(&rows); err != nil || rows != 1 {
				t.Fatalf("leitores redundantes: %d, %v", rows, err)
			}
			later := f.event(statuseffect.ChangeEdited, at.Add(time.Microsecond))
			later.HiddenFrom = map[uuid.UUID]uuid.UUID{other: hiddenBy}
			if err := repo.Write(ctx, []statuseffect.Write{{Effect: e, Event: later}}, nil); err != nil {
				t.Fatal(err)
			}
			if err := publish(repo); err != nil {
				t.Fatal(err)
			}
			gotLater, err := repo.ListEventsByMatch(ctx, f.match)
			if err != nil || len(gotLater) != 2 || gotLater[1].Event.Revealed || gotLater[1].Event.HiddenFrom[other] != hiddenBy {
				t.Fatalf("evento seguinte %+v, %v", gotLater, err)
			}
		})
	}
}

func TestVisibilityDowngradeKeepsReferencesPrivate(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	ctx := context.Background()
	f := newEventFixture(t, pool, "reverse")
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	repo := pgstatuseffect.NewRepository(pool)
	at := now()
	controller, hiddenBy := uuid.New(), uuid.New()
	control := prone(f.sheet, at)
	control.Kind = statuseffect.KindControlled
	control.Params.ControllerID = &controller
	ev := f.event(statuseffect.ChangeApplied, at)
	ev.ControllerViewers = []uuid.UUID{}
	ev.ControllerHiddenBy = &hiddenBy
	hidden := prone(f.sheet, at)
	hidden.Kind = statuseffect.KindHidden
	icon := f.event(statuseffect.ChangeApplied, at)
	icon.Listing = statuseffect.Audience{Players: []uuid.UUID{}}
	if err := repo.Write(ctx, []statuseffect.Write{{Effect: control, Event: ev}, {Effect: hidden, Event: icon}}, nil); err != nil {
		t.Fatal(err)
	}
	pgtest.MigrateTo(t, 20261223000004)
	var leaked bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM status_effect_events WHERE
		(uuid=$1 AND snapshot#>'{params,controllerId}' IS NOT NULL) OR (uuid=$2 AND views ? $3))`, ev.ID, icon.ID, f.player.String()).Scan(&leaked); err != nil || leaked {
		t.Errorf("a versão anterior receberia acesso novo: %v, %v", leaked, err)
	}
	pgtest.MigrateTo(t, math.MaxInt64)
	got, err := repo.ListEventsByMatch(ctx, f.match)
	if err != nil || len(got) != 2 || got[0].Effect.Params.ControllerID == nil || *got[0].Effect.Params.ControllerID != controller || got[0].Event.ControllerViewers == nil || got[0].Event.ControllerHiddenBy == nil || *got[0].Event.ControllerHiddenBy != hiddenBy {
		t.Fatalf("perdeu o registro da referência: %+v, %v", got, err)
	}
}

func TestVisibilityMigrationRepeatsOnSameConnection(t *testing.T) {
	pgtest.SetupTestDB(t).Close()
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	pgtest.MigrateTo(t, 20261226001000)

	// As funções de pg_temp sobrevivem ao commit enquanto a conexão estiver aberta.
	db, err := sql.Open("pgx", pgtest.GetDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	db.SetMaxOpenConns(1)

	const dir = "../../../../migrations"
	for i := range 2 {
		if err := goose.UpTo(db, dir, 20261226001100); err != nil {
			t.Fatalf("subida %d: %v", i+1, err)
		}
		if err := goose.Down(db, dir); err != nil {
			t.Fatalf("descida %d: %v", i+1, err)
		}
	}
}

func TestVisibilityMigrationRejectsAmbiguousData(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	ctx := context.Background()
	f := newEventFixture(t, pool, "invalid")
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	pgtest.MigrateTo(t, 20261223000004)
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO character_status_effects(uuid,character_sheet_uuid,kind,audience,applied_at,updated_at)
		VALUES($1,$2,'prone','{"everyone":true,"players":[]}', $3,$3)`, id, f.sheet, now()); err != nil {
		t.Fatal(err)
	}
	defer pgtest.TruncateAll(t, pool)
	db, err := sql.Open("pgx", pgtest.GetDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	err = goose.Up(db, "../../../../migrations")
	if err == nil || !strings.Contains(err.Error(), id.String()) {
		t.Fatalf("faltou identificar a lista ambígua: %v", err)
	}
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT audience='{"everyone":true,"players":[]}'::jsonb AND to_regclass('status_effect_viewers') IS NULL
		FROM character_status_effects WHERE uuid=$1`, id).Scan(&ok); err != nil || !ok {
		t.Fatalf("a falha não desfez a migração: %v, %v", ok, err)
	}
}
