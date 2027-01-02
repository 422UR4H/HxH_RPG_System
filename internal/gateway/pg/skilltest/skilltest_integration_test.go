//go:build integration

package pgskilltest_test

import (
	"context"
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgse "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	pgstatustick "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statustick"
)

func now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

func intPtr(v int) *int              { return &v }
func boolPtr(v bool) *bool           { return &v }
func timePtr(v time.Time) *time.Time { return &v }

type fixture struct {
	match, master, player uuid.UUID
	sheetA, sheetB        uuid.UUID
}

func seed(t *testing.T, pool *pgxpool.Pool) fixture {
	t.Helper()
	master := pgtest.InsertTestUser(t, pool, "gm-st", "gm-st@test.com", "pass")
	player := pgtest.InsertTestUser(t, pool, "pl-st", "pl-st@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "CampST")
	match := pgtest.InsertTestMatch(t, pool, master, camp, "MatchST")
	a := pgtest.InsertTestCharacterSheet(t, pool, &player, nil, &camp, "Gon")
	b := pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &camp, "Npc")
	return fixture{
		match: uuid.MustParse(match), master: uuid.MustParse(master), player: uuid.MustParse(player),
		sheetA: uuid.MustParse(a), sheetB: uuid.MustParse(b),
	}
}

// fullCheck preenche todos os campos que a ida e volta precisa devolver.
func fullCheck(batch, sheet, viewer uuid.UUID, at time.Time) *skilltest.Check {
	swap := skilltest.Subject{Attribute: enum.Agility}
	holder := uuid.New()
	against := uuid.New()
	return &skilltest.Check{
		ID: uuid.New(), CharacterID: sheet,
		Against: &against, Cause: "skillTest", Leftover: 4,
		Origin:  skilltest.Origin{Kind: skilltest.OriginRequest, BatchID: batch},
		Subject: skilltest.Subject{Skill: enum.Tact, Face: statuseffect.TouchFace("palm")},
		Difficulty: skilltest.Difficulty{
			Value: 17, Dice: []enum.DieSides{enum.D6, enum.D8}, Rolled: []int{4, 5},
		},
		Condition: action.RollCondition{Bias: -1, Modifier: 3, Description: "chuva"},
		Failure: skilltest.Failure{
			Statuses: []statuseffect.Draft{{
				Kind: statuseffect.KindFreezing, Params: statuseffect.ParamsInput{Cold: &statuseffect.ColdState{Mode: "warmed", Bar: 30, Step: 5}},
			}, {
				Kind: statuseffect.KindBleeding, Alias: "corte",
				Params:   statuseffect.ParamsInput{Intensity: intPtr(2), Disadvantage: intPtr(1)},
				Audience: &statuseffect.Audience{Players: []uuid.UUID{viewer}},
			}, {
				Kind: statuseffect.KindSense, Sense: statuseffect.Sense("sight"),
				Params: statuseffect.ParamsInput{
					Level: statuseffect.SenseLevel("blind"), Domains: []statuseffect.Domain{"physical"},
					Faces:    []statuseffect.TouchFace{"palm"},
					Injuries: map[statuseffect.Domain]statuseffect.InjuryLevel{"physical": "light"},
				},
			}, {
				Kind: statuseffect.KindRestrained,
				Params: statuseffect.ParamsInput{
					RestrainedBy:     statuseffect.RestraintThing,
					Difficulty:       &statuseffect.DifficultyInput{Dice: []int{10, 10}},
					RolledDifficulty: &statuseffect.Difficulty{Value: 17, Dice: []int{10, 10}, Rolled: []int{9, 8}},
					DisplayMode:      statuseffect.DisplayHidden,
				},
			}, {
				Kind: statuseffect.KindRestrained,
				Params: statuseffect.ParamsInput{
					RestrainedBy:     statuseffect.RestraintThing,
					Difficulty:       &statuseffect.DifficultyInput{Value: intPtr(12)},
					RolledDifficulty: &statuseffect.Difficulty{Value: 12},
				},
			}, {
				Kind: statuseffect.KindRestrained,
				Params: statuseffect.ParamsInput{
					RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder,
				},
			}, {
				Kind:       statuseffect.KindUnconscious,
				BringAlong: map[statuseffect.Kind]bool{statuseffect.KindProne: false},
			}, {
				Kind:   statuseffect.KindSlowed,
				Params: statuseffect.ParamsInput{Disadvantage: intPtr(3)},
			}, {
				Kind: statuseffect.KindSense, Sense: statuseffect.Sense("hearing"),
				Params: statuseffect.ParamsInput{
					Exit: statuseffect.ExitRecovery, Points: intPtr(12),
					RecoveryTest: &statuseffect.TestRef{Skill: enum.Tact, Face: statuseffect.TouchFace("palm")},
				},
			}, {
				Kind: statuseffect.KindInjured,
				Params: statuseffect.ParamsInput{
					Injuries:     map[statuseffect.Domain]statuseffect.InjuryLevel{"attack": "hurt"},
					InjuryLevels: map[statuseffect.Domain]int{"attack": 3},
				},
			}},
			Damage: &skilltest.Damage{
				Fixed: 2, Dice: []enum.DieSides{enum.D10}, Rolled: []int{7},
				Defendable: true,
			},
		},
		Attempts: action.RollAttempts{Primary: []int{3, 9}, Extra: []int{12}},
		Producer: skilltest.ProducerSystem,
		State:    skilltest.StateSwapRequested,
		SwapTo:   &swap,
		Outcome: &service.RollOutcome{
			SkillName: "Tact", SkillValue: 4, Dice: []int{9}, DiceTotal: 9, Bias: -1, Modifier: 3,
			Passive: true, Total: 16, IsCritical: true, IsCriticalFailure: true,
			Rolled: []int{3, 9, 12}, AutoFailed: true,
		},
		AutoFailKinds: []statuseffect.Kind{statuseffect.KindStunned},
		Consequence: &skilltest.Consequence{
			Applied: []uuid.UUID{uuid.New()}, Skipped: []statuseffect.Kind{statuseffect.KindProne},
			Damage: &skilltest.DamageResult{
				Raw: 9, Defense: 3, Final: 6, NewHP: 14,
				DefenseRoll: &service.RollOutcome{SkillName: "Defense", Dice: []int{5}, Total: 3, Rolled: []int{5}},
			},
			Died: true,
		},
		Viewers:    []skilltest.Viewer{{PlayerID: viewer, GrantedAt: at.Add(time.Second)}},
		ResolvedAt: timePtr(at.Add(2 * time.Second)),
	}
}

func newBatch(fx fixture, version int, at time.Time, sheets ...uuid.UUID) skilltest.Batch {
	b := skilltest.Batch{
		ID: uuid.New(), MatchID: fx.match, MasterID: fx.master,
		SceneID: uuid.New(), RoundID: uuid.New(),
		Display: skilltest.DisplayAfterRoll, Public: true, CreatedAt: at, Version: version,
	}
	for _, s := range sheets {
		b.Checks = append(b.Checks, &skilltest.Check{
			ID: uuid.New(), CharacterID: s,
			Origin:  skilltest.Origin{Kind: skilltest.OriginRequest, BatchID: b.ID},
			Subject: skilltest.Subject{Skill: enum.Vitality}, Difficulty: skilltest.Difficulty{Value: 15},
			Producer: skilltest.ProducerSystem, State: skilltest.StateAwaiting,
		})
	}
	return b
}

func TestSkillTestRepository(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgskilltest.NewRepository(pool)
	ctx := context.Background()

	count := func(t *testing.T, q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	t.Run("write and load open", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		b := newBatch(fx, 3, at, fx.sheetA, fx.sheetB)
		turn := uuid.New()
		b.TurnID = &turn
		b.Display, b.Public, b.Passive = skilltest.DisplayHidden, false, true
		b.Checks[0] = fullCheck(b.ID, fx.sheetA, fx.player, at)
		b.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at.Add(time.Second)}}

		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.LoadOpen(ctx, fx.match)
		if err != nil {
			t.Fatalf("load open: %v", err)
		}
		if len(got) != 1 || !reflect.DeepEqual(got[0], b) {
			t.Fatalf("round trip differs:\n got  %+v\n want %+v\n got check  %+v\n want check %+v",
				got, b, got[0].Checks[0], b.Checks[0])
		}
		all, err := repo.ListForMatch(ctx, fx.match)
		if err != nil || len(all) != 1 || !reflect.DeepEqual(all[0], b) {
			t.Fatalf("list for match = %+v (%v), want the same batch", all, err)
		}
	})

	// O halfOnSuccess saiu (dono, 2026-12-22): uma linha gravada antes, que ainda tenha a chave,
	// decodifica igual (a chave é ignorada).
	t.Run("a stored halfOnSuccess key is ignored on read", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		b := newBatch(fx, 1, at, fx.sheetA)
		b.Checks[0] = fullCheck(b.ID, fx.sheetA, fx.player, at)
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		if _, err := pool.Exec(ctx,
			`UPDATE skill_tests SET body = jsonb_set(body, '{failure,damage,halfOnSuccess}', 'true') WHERE uuid = $1`,
			b.Checks[0].ID); err != nil {
			t.Fatalf("plant the old key: %v", err)
		}
		got, err := repo.LoadOpen(ctx, fx.match)
		if err != nil {
			t.Fatalf("load open: %v", err)
		}
		if len(got) != 1 || !reflect.DeepEqual(got[0], b) {
			t.Fatalf("old row decodes differently:\n got  %+v\n want %+v", got, b)
		}
	})

	t.Run("the failure's stun rides the batch as an automatic test", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		b := newBatch(fx, 1, at, fx.sheetA)
		b.Checks[0] = fullCheck(b.ID, fx.sheetA, fx.player, at)
		stun := autoCheck(fx, skilltest.Origin{BatchID: b.ID}, "skillTest", at)
		stun.Leftover = 0
		b.Checks[0].Consequence.Stun = &stun
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.ListAutomaticForMatch(ctx, fx.match)
		if err != nil || len(got) != 1 || got[0].ID != stun.ID || got[0].Origin.BatchID != b.ID {
			t.Fatalf("automatic tests = %+v (%v), want the stun in the batch", got, err)
		}
		if n := count(t, `SELECT count(*) FROM skill_tests WHERE batch_uuid = $1`, b.ID); n != 2 {
			t.Fatalf("rows in the batch = %d, want the check and its stun", n)
		}
		// O lote relido não confunde o teste automático com um teste do pedido.
		open, err := repo.LoadOpen(ctx, fx.match)
		if err != nil || len(open) != 1 || len(open[0].Checks) != 1 {
			t.Fatalf("load open = %+v (%v), want the batch with its one check", open, err)
		}
	})

	t.Run("keeps check order and batch order", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		first := newBatch(fx, 1, at, fx.sheetB, fx.sheetA, fx.sheetB)
		second := newBatch(fx, 1, at.Add(time.Minute), fx.sheetA)
		if err := repo.Write(ctx, []skilltest.Batch{second, first}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.LoadOpen(ctx, fx.match)
		if err != nil || len(got) != 2 {
			t.Fatalf("load open = %d batches (%v), want 2", len(got), err)
		}
		if got[0].ID != first.ID || got[1].ID != second.ID {
			t.Fatalf("batches out of created_at order")
		}
		for i, c := range got[0].Checks {
			if c.ID != first.Checks[i].ID {
				t.Fatalf("check %d out of the original order", i)
			}
		}
	})

	t.Run("newer version replaces the whole snapshot", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		b := newBatch(fx, 1, at, fx.sheetA)
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write v1: %v", err)
		}
		next := b.Clone()
		next.Version = 2
		next.Checks[0].State = skilltest.StateRolled
		next.Checks[0].Attempts = action.RollAttempts{Primary: []int{8}}
		next.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at}}
		if err := repo.Write(ctx, []skilltest.Batch{next}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write v2: %v", err)
		}
		got, _ := repo.LoadOpen(ctx, fx.match)
		if len(got) != 1 || !reflect.DeepEqual(got[0], next) {
			t.Fatalf("got %+v, want %+v", got, next)
		}
		if n := count(t, `SELECT count(*) FROM skill_tests`); n != 1 {
			t.Fatalf("test rows = %d, want 1 (upsert by uuid)", n)
		}
	})

	t.Run("older version does not overwrite", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		newer := newBatch(fx, 5, at, fx.sheetA)
		newer.Checks[0].State = skilltest.StateRolled
		if err := repo.Write(ctx, []skilltest.Batch{newer}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write v5: %v", err)
		}
		older := newer.Clone()
		older.Version = 4
		older.Checks[0].State = skilltest.StateAwaiting
		if err := repo.Write(ctx, []skilltest.Batch{older}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write v4: %v", err)
		}
		got, _ := repo.LoadOpen(ctx, fx.match)
		if len(got) != 1 || got[0].Version != 5 || got[0].Checks[0].State != skilltest.StateRolled {
			t.Fatalf("older snapshot overwrote the newer: %+v", got)
		}
	})

	t.Run("concluded is not open", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		open := newBatch(fx, 1, at, fx.sheetA)
		done := newBatch(fx, 2, at.Add(time.Minute), fx.sheetA)
		done.ConcludedAt, done.RollMissing = timePtr(at.Add(time.Hour)), boolPtr(false)
		if err := repo.Write(ctx, []skilltest.Batch{open, done}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.LoadOpen(ctx, fx.match)
		if err != nil || len(got) != 1 || got[0].ID != open.ID {
			t.Fatalf("load open = %+v (%v), want only the open batch", got, err)
		}
		all, err := repo.ListForMatch(ctx, fx.match)
		if err != nil || len(all) != 2 || !reflect.DeepEqual(all[1], done) {
			t.Fatalf("list for match = %+v (%v), want both, the concluded one intact", all, err)
		}
	})

	t.Run("statuses and batch in one transaction", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		b := newBatch(fx, 1, at, fx.sheetA)
		bad := statuseffect.Effect{
			ID: uuid.New(), CharacterID: fx.sheetA, Kind: statuseffect.Kind(strings.Repeat("x", 40)), // > VARCHAR(32)
			AppliedAt: at, UpdatedAt: at,
		}
		if err := repo.Write(ctx, []skilltest.Batch{b}, []statuseffect.Write{{Effect: bad}}, nil, appmatch.AutomaticWrites{}); err == nil {
			t.Fatal("write succeeded with a status the database refuses")
		}
		if n := count(t, `SELECT count(*) FROM skill_test_batches`); n != 0 {
			t.Fatalf("batch rows = %d, want 0 after the rollback", n)
		}

		good := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.sheetA, Kind: statuseffect.KindProne, AppliedAt: at, UpdatedAt: at}
		if err := repo.Write(ctx, []skilltest.Batch{b}, []statuseffect.Write{{Effect: good}}, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		if n := count(t, `SELECT count(*) FROM character_status_effects WHERE uuid = $1`, good.ID); n != 1 {
			t.Fatalf("status rows = %d, want 1", n)
		}
		if n := count(t, `SELECT count(*) FROM skill_test_batches`); n != 1 {
			t.Fatalf("batch rows = %d, want 1", n)
		}
	})

	t.Run("deleted sheet is skipped", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		b := newBatch(fx, 1, now(), fx.sheetA, fx.sheetB)
		if _, err := pool.Exec(ctx, `DELETE FROM character_sheets WHERE uuid = $1`, fx.sheetB); err != nil {
			t.Fatalf("delete sheet: %v", err)
		}
		b.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: now()}}
		b.Checks[1].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: now()}}
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, _ := repo.LoadOpen(ctx, fx.match)
		if len(got) != 1 || len(got[0].Checks) != 1 || got[0].Checks[0].CharacterID != fx.sheetA {
			t.Fatalf("got %+v, want the batch with only the live sheet's test", got)
		}
	})

	t.Run("deleted match skips the batch", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		b := newBatch(fx, 1, now(), fx.sheetA)
		if _, err := pool.Exec(ctx, `DELETE FROM matches WHERE uuid = $1`, fx.match); err != nil {
			t.Fatalf("delete match: %v", err)
		}
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		if n := count(t, `SELECT count(*) FROM skill_test_batches`) + count(t, `SELECT count(*) FROM skill_tests`); n != 0 {
			t.Fatalf("rows = %d, want 0", n)
		}
	})

	t.Run("viewers are inserted once", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		b := newBatch(fx, 1, at, fx.sheetA)
		b.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at}}
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		next := b.Clone()
		next.Version = 2
		next.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at.Add(time.Hour)}}
		if err := repo.Write(ctx, []skilltest.Batch{next}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write again: %v", err)
		}
		got, _ := repo.LoadOpen(ctx, fx.match)
		if v := got[0].Checks[0].Viewers; len(v) != 1 || !v[0].GrantedAt.Equal(at) {
			t.Fatalf("viewers = %+v, want the first grant kept", v)
		}
	})

	t.Run("other matches do not mix", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		if err := repo.Write(ctx, []skilltest.Batch{newBatch(fx, 1, now(), fx.sheetA)}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := repo.LoadOpen(ctx, uuid.New())
		if err != nil || len(got) != 0 {
			t.Fatalf("load open of another match = %+v (%v), want none", got, err)
		}
	})
}

// chainFixture grava (via PersistTurnClose) um turno com uma ação do personagem A e devolve a
// corrente montada: [move, test(sem CD), test(CD 15, derruba), attack] + um teste de finta do
// personagem B com um leitor.
func chainFixture(fx fixture, actionID uuid.UUID, at time.Time) skilltest.Chain {
	origin := skilltest.Origin{Kind: skilltest.OriginAction, ActionID: actionID}
	against := uuid.New()
	t1 := &skilltest.Check{
		ID: uuid.New(), CharacterID: fx.sheetA, Origin: origin, Against: &against,
		Subject: skilltest.Subject{Skill: enum.Vitality}, NoDifficulty: true,
		Display: skilltest.DisplayHidden, Public: false,
		Producer: skilltest.ProducerPlayer, State: skilltest.StateRolled,
		Attempts: action.RollAttempts{Primary: []int{4}},
		Outcome:  &service.RollOutcome{SkillName: "Vitality", Total: 12, Dice: []int{4}, Rolled: []int{4}},
	}
	yes := true
	t2 := &skilltest.Check{
		ID: uuid.New(), CharacterID: fx.sheetA, Origin: origin,
		Subject: skilltest.Subject{Attribute: enum.Agility}, Difficulty: skilltest.Difficulty{Value: 15},
		Display: skilltest.DisplayAfterRoll, Public: true, Bonus: -3, BreaksOverride: &yes, Breaks: true,
		Producer: skilltest.ProducerSystem, State: skilltest.StateSkipped,
		Viewers: []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at.Add(time.Second)}},
	}
	feint := &skilltest.Check{
		ID: uuid.New(), CharacterID: fx.sheetB,
		Origin:  skilltest.Origin{Kind: skilltest.OriginFeint, ActionID: actionID},
		Subject: skilltest.Subject{Skill: enum.Tact}, Difficulty: skilltest.Difficulty{Value: 11},
		Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
		Viewers: []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at.Add(2 * time.Second)}},
	}
	return skilltest.Chain{
		ActionID: actionID, ActorID: fx.sheetA, Origin: skilltest.OriginAction,
		Steps: []skilltest.Step{
			{Kind: skilltest.StepMove},
			{Kind: skilltest.StepTest, TestID: t1.ID},
			{Kind: skilltest.StepTest, TestID: t2.ID},
			{Kind: skilltest.StepAttack},
		},
		Tests: []*skilltest.Check{t1, t2}, FeintChecks: []*skilltest.Check{feint},
	}
}

func persistTurn(t *testing.T, repo *roundrepo.Repository, fx fixture, chains func(actionID uuid.UUID) []skilltest.Chain) uuid.UUID {
	t.Helper()
	sc := sceneentity.NewScene(enum.Battle, "Arena")
	rnd := roundentity.NewRound(enum.Free)
	act := action.NewAction(fx.sheetA, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	copyAct := *act
	tr := turnentity.NewTurn(copyAct)
	tr.Close(time.Now())
	err := repo.PersistTurnClose(context.Background(), appmatch.TurnCloseData{
		Scene: sc, Round: rnd, Turn: tr, Action: act, MatchUUID: fx.match, Chains: chains(act.GetID()),
	})
	if err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}
	return act.GetID()
}

func TestChainsRoundTrip(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	at := now()
	var want skilltest.Chain
	actionID := persistTurn(t, roundrepo.NewRepository(pool), fx, func(id uuid.UUID) []skilltest.Chain {
		want = chainFixture(fx, id, at)
		return []skilltest.Chain{want}
	})

	got, err := pgskilltest.NewRepository(pool).ListChainsForMatch(context.Background(), fx.match)
	if err != nil {
		t.Fatalf("ListChainsForMatch: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 chain, got %d", len(got))
	}
	if !reflect.DeepEqual(got[actionID], want) {
		t.Errorf("chain differs:\n got  %+v\n want %+v", got[actionID], want)
	}

	// Os testes de corrente não aparecem nos lotes.
	open, err := pgskilltest.NewRepository(pool).LoadOpen(context.Background(), fx.match)
	if err != nil || len(open) != 0 {
		t.Errorf("LoadOpen = %v, %v; want empty", open, err)
	}
}

func TestChainCheckConstraint(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	ctx := context.Background()
	actionID := persistTurn(t, roundrepo.NewRepository(pool), fx, func(uuid.UUID) []skilltest.Chain { return nil })

	insert := func(origin string, batch, act *uuid.UUID) error {
		_, err := pool.Exec(ctx, `
			INSERT INTO skill_tests (uuid, batch_uuid, match_uuid, character_sheet_uuid, ordinal, state, body, origin_kind, action_uuid)
			VALUES ($1, $2, $3, $4, 0, 'awaiting', '{}', $5, $6)`,
			uuid.New(), batch, fx.match, fx.sheetA, origin, act)
		return err
	}
	if err := insert("action", nil, nil); err == nil {
		t.Error("a chain test without action_uuid must be refused")
	}
	other := uuid.New()
	if err := insert("action", &other, &actionID); err == nil {
		t.Error("a chain test with batch_uuid must be refused")
	}
	if err := insert("reaction", nil, &actionID); err != nil {
		t.Errorf("a valid chain test must be accepted: %v", err)
	}
}

// autoCheck é um teste automático (E9) no contêiner dado.
func autoCheck(fx fixture, origin skilltest.Origin, cause string, at time.Time) skilltest.Check {
	against := uuid.New()
	origin.Kind = skilltest.OriginAutomatic
	return skilltest.Check{
		ID: uuid.New(), CharacterID: fx.sheetA, Origin: origin,
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Difficulty: skilltest.Difficulty{Value: 20},
		Producer: skilltest.ProducerSystem, State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll,
		Attempts: action.RollAttempts{Primary: []int{3, 5}},
		Outcome:  &service.RollOutcome{SkillName: "Tenacity", SkillValue: 4, Dice: []int{3, 5}, DiceTotal: 8, Total: 12, Rolled: []int{3, 5}},
		Against:  &against, Cause: skilltest.Cause(cause), Leftover: 5, NoDifficulty: cause != "hit",
		Viewers:    []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at}},
		ResolvedAt: timePtr(at),
	}
}

func TestAutomaticSkillTests(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	ctx := context.Background()
	repo := pgskilltest.NewRepository(pool)
	fx := seed(t, pool)
	at := now()

	// os três contêineres: a cobrança, a ação do golpe e o lote da falha
	tick := statustick.Charge{
		ID: uuid.New(), MatchID: fx.match, SceneID: uuid.New(), RoundID: uuid.New(),
		Cause: statustick.CauseRound, From: time.Date(2000, 1, 1, 8, 0, 0, 0, time.UTC),
		To: time.Date(2000, 1, 1, 8, 0, 1, 0, time.UTC), CreatedAt: at,
	}
	var chain skilltest.Chain
	actionID := persistTurn(t, roundrepo.NewRepository(pool), fx, func(id uuid.UUID) []skilltest.Chain {
		chain = chainFixture(fx, id, at)
		return []skilltest.Chain{chain}
	})
	batch := newBatch(fx, 1, at, fx.sheetB)
	if err := repo.Write(ctx, []skilltest.Batch{batch}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
		t.Fatalf("write batch: %v", err)
	}

	fromTick := autoCheck(fx, skilltest.Origin{TickID: tick.ID}, "round", at)
	fromTick2 := autoCheck(fx, skilltest.Origin{TickID: tick.ID}, "round", at)
	fromTick2.Against = nil // o atordoamento que passou não tem efeito
	fromHit := autoCheck(fx, skilltest.Origin{ActionID: actionID}, "hit", at)
	fromHit.Leftover = 0
	fromBatch := autoCheck(fx, skilltest.Origin{BatchID: batch.ID}, "skillTest", at)
	fromBatch.Leftover = 0
	want := []skilltest.Check{fromTick, fromTick2, fromHit, fromBatch}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := pgstatustick.WriteTx(ctx, tx, []statustick.Charge{tick}, nil, time.Time{}); err != nil {
		t.Fatalf("write tick: %v", err)
	}
	if err := pgskilltest.WriteAutomaticTx(ctx, tx, fx.match, want); err != nil {
		t.Fatalf("WriteAutomaticTx: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	got, err := repo.ListAutomaticForMatch(ctx, fx.match)
	if err != nil {
		t.Fatalf("ListAutomaticForMatch: %v", err)
	}
	byID := map[uuid.UUID]skilltest.Check{}
	for _, c := range got {
		byID[c.ID] = c
	}
	if len(got) != len(want) {
		t.Fatalf("got %d automatic tests, want %d", len(got), len(want))
	}
	for _, w := range want {
		if g := byID[w.ID]; !reflect.DeepEqual(g, w) {
			t.Errorf("automatic test (%s) differs:\n got  %+v\n want %+v", w.Cause, g, w)
		}
	}
	// Os automáticos não entram na corrente nem no lote que os contêm.
	chains, err := repo.ListChainsForMatch(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(chains[actionID], chain) {
		t.Errorf("chain with an automatic test = %+v, %v; want %+v", chains[actionID], err, chain)
	}
	open, err := repo.LoadOpen(ctx, fx.match)
	if err != nil || len(open) != 1 || len(open[0].Checks) != 1 || open[0].Checks[0].ID != batch.Checks[0].ID {
		t.Errorf("batch with an automatic test = %+v, %v", open, err)
	}

	// Gravar de novo (a cura de uma gravação que falhou) não duplica.
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(ctx) //nolint:errcheck
	if err := pgskilltest.WriteAutomaticTx(ctx, tx2, fx.match, want); err != nil {
		t.Fatal(err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if again, _ := repo.ListAutomaticForMatch(ctx, fx.match); len(again) != len(want) {
		t.Errorf("after rewrite: %d tests, want %d", len(again), len(want))
	}

	// Um teste que não é automático é recusado pelo escritor.
	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx3.Rollback(ctx) //nolint:errcheck
	bad := fromTick
	bad.ID, bad.Origin.Kind = uuid.New(), skilltest.OriginRequest
	if err := pgskilltest.WriteAutomaticTx(ctx, tx3, fx.match, []skilltest.Check{bad}); err == nil {
		t.Error("a non-automatic test must be refused")
	}

	// O upsert não reescreve um teste de outra origem com o mesmo uuid (o do lote): recusa, e a
	// linha do lote fica como estava.
	tx4, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx4.Rollback(ctx) //nolint:errcheck
	clash := fromBatch
	clash.ID = batch.Checks[0].ID
	if err := pgskilltest.WriteAutomaticTx(ctx, tx4, fx.match, []skilltest.Check{clash}); err == nil {
		t.Error("an automatic upsert over a batch test must be refused")
	}
	_ = tx4.Rollback(ctx)
	var origin, state string
	if err := pool.QueryRow(ctx, `SELECT origin_kind, state FROM skill_tests WHERE uuid = $1`, batch.Checks[0].ID).
		Scan(&origin, &state); err != nil {
		t.Fatal(err)
	}
	if origin != string(skilltest.OriginRequest) || state != string(batch.Checks[0].State) {
		t.Errorf("batch test after the refused upsert: origin %q state %q, want %q %q",
			origin, state, skilltest.OriginRequest, batch.Checks[0].State)
	}
}

func TestAutomaticCheckConstraint(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	ctx := context.Background()
	actionID := persistTurn(t, roundrepo.NewRepository(pool), fx, func(uuid.UUID) []skilltest.Chain { return nil })
	batch := newBatch(fx, 1, now())
	if err := pgskilltest.NewRepository(pool).Write(ctx, []skilltest.Batch{batch}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
		t.Fatal(err)
	}
	tickID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO status_ticks (uuid, match_uuid, scene_uuid, round_uuid, cause, story_from, story_to, body, created_at)
		VALUES ($1, $2, $3, $4, 'round', '2000-01-01 08:00:00', '2000-01-01 08:00:01', '{}', $5)`,
		tickID, fx.match, uuid.New(), uuid.New(), now()); err != nil {
		t.Fatal(err)
	}

	insert := func(origin string, batchID, act, tick *uuid.UUID) error {
		_, err := pool.Exec(ctx, `
			INSERT INTO skill_tests (uuid, batch_uuid, match_uuid, character_sheet_uuid, ordinal, state, body, origin_kind, action_uuid, tick_uuid)
			VALUES ($1, $2, $3, $4, 0, 'rolled', '{}', $5, $6, $7)`,
			uuid.New(), batchID, fx.match, fx.sheetA, origin, act, tick)
		return err
	}
	b := batch.ID
	tests := []struct {
		name            string
		origin          string
		batch, act, tck *uuid.UUID
		ok              bool
	}{
		{"automatic without container", "automatic", nil, nil, nil, false},
		{"automatic with two containers", "automatic", &b, &actionID, nil, false},
		{"automatic in a tick", "automatic", nil, nil, &tickID, true},
		{"automatic in an action", "automatic", nil, &actionID, nil, true},
		{"automatic in a batch", "automatic", &b, nil, nil, true},
		{"request with a tick", "request", &b, nil, &tickID, false},
		{"chain test with a tick", "action", nil, &actionID, &tickID, false},
		{"tick on a non-automatic test", "action", nil, nil, &tickID, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := insert(tt.origin, tt.batch, tt.act, tt.tck)
			if tt.ok && err != nil {
				t.Errorf("must be accepted: %v", err)
			}
			if !tt.ok && err == nil {
				t.Error("must be refused")
			}
		})
	}
}

// I-2 da revisão final: a gravação de uma cobrança fora do relógio (flushSkillTests) leva a marca
// "cobrado até" junto do livro — só sobe, e uma cobrança devolvida não conta.
func TestWriteRaisesChargedThrough(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	ctx := context.Background()
	repo := pgskilltest.NewRepository(pool)
	fx := seed(t, pool)
	at := now()
	base := time.Date(2000, 1, 1, 8, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx,
		`INSERT INTO match_clocks (match_uuid, story_at, charged_through) VALUES ($1, $2, $2)`,
		fx.match, base); err != nil {
		t.Fatal(err)
	}
	mark := func() time.Time {
		var got time.Time
		if err := pool.QueryRow(ctx, `SELECT charged_through FROM match_clocks WHERE match_uuid = $1`, fx.match).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got.UTC()
	}
	charge := func(from, to time.Time) statustick.Charge {
		return statustick.Charge{
			ID: uuid.New(), MatchID: fx.match, SceneID: uuid.New(), RoundID: uuid.New(),
			Cause: statustick.CauseClock, From: from, To: to, CreatedAt: at,
		}
	}
	write := func(w appmatch.AutomaticWrites) {
		w.MatchID = fx.match
		if err := repo.Write(ctx, nil, nil, nil, w); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	c1 := charge(base, base.Add(3*time.Second))
	refunded := charge(base.Add(3*time.Second), base.Add(9*time.Second))
	write(appmatch.AutomaticWrites{Charges: []statustick.Charge{c1, refunded}, Refunded: []uuid.UUID{refunded.ID}, RefundedAt: at})
	if got, want := mark(), base.Add(3*time.Second); !got.Equal(want) {
		t.Errorf("charged_through = %v, want %v (raised to the last non-refunded charge)", got, want)
	}

	write(appmatch.AutomaticWrites{Charges: []statustick.Charge{charge(base, base.Add(time.Second))}})
	if got, want := mark(), base.Add(3*time.Second); !got.Equal(want) {
		t.Errorf("charged_through = %v, want %v (never lowered)", got, want)
	}
}

func TestEscapeHoldHistory(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	at := now()
	hold := &skilltest.HoldContest{HolderID: fx.sheetB, Grab: service.RollOutcome{SkillName: "Grab", Total: 18, Dice: []int{7, 8}, Rolled: []int{7, 8}}, Tied: true, Viewers: []uuid.UUID{fx.player}}
	actionID := persistTurn(t, roundrepo.NewRepository(pool), fx, func(id uuid.UUID) []skilltest.Chain {
		c := chainFixture(fx, id, at)
		ck := c.Tests[0]
		ck.Hold = hold
		ck.ResolvedAt = &at
		ck.NoDifficulty = false
		ck.Difficulty.Value = 18
		ck.Outcome.Total = 18
		return []skilltest.Chain{c}
	})
	got, err := pgskilltest.NewRepository(pool).ListChainsForMatch(context.Background(), fx.match)
	if err != nil {
		t.Fatal(err)
	}
	ck := got[actionID].Tests[0]
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM skill_hold_viewers WHERE test_uuid=$1 AND player_uuid=$2 AND granted_at=$3`, ck.ID, fx.player, at).Scan(&count); err != nil || count != 1 {
		t.Fatalf("oposição sem prova de leitura %d, %v", count, err)
	}
	if !reflect.DeepEqual(ck.Hold, hold) {
		t.Fatalf("tied hold lost: %+v", ck.Hold)
	}
}

func TestFreezingMigration(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	pgtest.MigrateTo(t, 20261223000003)
	ctx := context.Background()
	fx := seed(t, pool)
	at := now()
	repo := pgskilltest.NewRepository(pool)
	effects := pgse.NewRepository(pool)
	b := newBatch(fx, 1, at, fx.sheetA, fx.sheetB)
	for _, c := range b.Checks {
		c.Failure.Statuses = []statuseffect.Draft{{Kind: statuseffect.KindFreezing, Params: statuseffect.ParamsInput{Intensity: intPtr(10)}}}
	}
	b.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at}}
	b.Checks[1].State = skilltest.StateRolled
	b.Checks[1].ResolvedAt = &at
	if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
		t.Fatal(err)
	}
	// O formato anterior tem listas JSON, antes das relações de visibilidade.
	effectID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO character_status_effects(uuid,character_sheet_uuid,kind,params,applied_at,updated_at)
		VALUES($1,$2,'freezing','{"intensity":10}',$3,$3)`, effectID, fx.sheetA, at); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO status_effect_events(uuid,effect_uuid,character_sheet_uuid,match_uuid,scene_uuid,round_uuid,change,snapshot,listing,views,happened_at)
		VALUES($1,$2,$3,$4,$5,$6,'applied','{"kind":"freezing","params":{"intensity":10}}','{"players":[]}','{}',$7)`,
		uuid.New(), effectID, fx.sheetA, fx.match, b.SceneID, b.RoundID, at); err != nil {
		t.Fatal(err)
	}
	pgtest.MigrateTo(t, math.MaxInt64)
	live, err := effects.ListBySheets(ctx, []uuid.UUID{fx.sheetA})
	if err != nil || len(live[fx.sheetA]) != 1 || live[fx.sheetA][0].Params.Cold != (statuseffect.ColdState{Mode: "cold"}) || live[fx.sheetA][0].Params.Intensity != 1 {
		t.Fatalf("migration = %+v, %v", live, err)
	}
	history, err := effects.ListEventsByMatch(ctx, fx.match)
	if err != nil || len(history) != 1 || history[0].Effect.Params.Intensity != 10 || history[0].Effect.Params.Cold.Mode != "" {
		t.Fatalf("history = %+v, %v", history, err)
	}
	batches, err := repo.LoadOpen(ctx, fx.match)
	if err != nil || len(batches) != 1 || batches[0].ID != b.ID || len(batches[0].Checks) != len(b.Checks) {
		t.Fatalf("batch: %v, %v", batches, err)
	}
	for i, c := range batches[0].Checks {
		want := b.Checks[i]
		if c.ID != want.ID || c.CharacterID != want.CharacterID || c.Origin.BatchID != b.ID ||
			c.State != want.State || !reflect.DeepEqual(c.Viewers, want.Viewers) {
			t.Fatalf("vínculos do teste %d após a migração: %+v", i, c)
		}
		if len(c.Failure.Statuses) != 1 || c.Failure.Statuses[0].Kind != statuseffect.KindFreezing {
			t.Fatalf("falha do teste %d após a migração: %+v", i, c.Failure)
		}
		p := c.Failure.Statuses[0].Params
		if p.Intensity == nil {
			t.Fatalf("intensidade ausente no teste %d", i)
		}
		if c.State == skilltest.StateAwaiting {
			if p.Cold == nil || p.Cold.Mode != "cold" || *p.Intensity != 1 {
				t.Fatalf("pending = %+v", p)
			}
		} else if p.Cold != nil || *p.Intensity != 10 {
			t.Fatalf("resolved = %+v", p)
		}
	}
}

func TestPhase4HistoryChargedStrike(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	at := now()
	actionID := persistTurn(t, roundrepo.NewRepository(pool), fx, func(id uuid.UUID) []skilltest.Chain {
		ck := &skilltest.Check{
			ID: uuid.New(), CharacterID: fx.sheetA, Origin: skilltest.Origin{Kind: skilltest.OriginAction, ActionID: id},
			Subject: skilltest.Subject{Skill: enum.Charge}, Difficulty: skilltest.Difficulty{Value: 30},
			Display: skilltest.DisplayAfterRoll, Producer: skilltest.ProducerPlayer, State: skilltest.StateRolled,
			Outcome: &service.RollOutcome{SkillName: "Charge", Total: 17}, ResolvedAt: &at,
			Viewers:      []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at}},
			ChargePoints: 20, ChargeBonus: 7, ChargeShortfall: 13, StrikeSpeed: 31,
		}
		return []skilltest.Chain{{
			ActionID: id, ActorID: fx.sheetA, Origin: skilltest.OriginAction,
			Steps: []skilltest.Step{{Kind: skilltest.StepTest, TestID: ck.ID}, {Kind: skilltest.StepAttack}},
			Tests: []*skilltest.Check{ck},
		}}
	})
	got, err := pgskilltest.NewRepository(pool).ListChainsForMatch(context.Background(), fx.match)
	if err != nil {
		t.Fatal(err)
	}
	tests := got[actionID].Tests
	if len(tests) != 1 {
		t.Fatalf("expected one charge check, got %d", len(tests))
	}
	ck := tests[0]
	if ck.ChargePoints != 20 || ck.ChargeBonus != 7 || ck.ChargeShortfall != 13 || ck.StrikeSpeed != 31 || ck.Breaks {
		t.Fatalf("charged strike lost in history: %+v", ck)
	}
	if len(ck.Viewers) != 1 || ck.Viewers[0].PlayerID != fx.player || !ck.Viewers[0].GrantedAt.Equal(at) {
		t.Fatalf("wrong viewers: %+v", ck.Viewers)
	}
}

// O GET relê as duas permissões do banco. A declaração do teste público e a revelação
// posterior do efeito não provam que o jogador podia ler a CD quando tentou sair.
func TestRestraintDifficultyInMatchHistory(t *testing.T) {
	testRestraintHistory(t, false)
}

func TestRestraintDifficultyInCounterattackHistory(t *testing.T) {
	testRestraintHistory(t, true)
}

func testRestraintHistory(t *testing.T, counterattack bool) {
	t.Helper()
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	fx := seed(t, pool)
	ctx := t.Context()
	at := now()
	other := uuid.MustParse(pgtest.InsertTestUser(t, pool, "other", "other@test.com", "pass"))
	pgtest.InsertTestMatchParticipant(t, pool, fx.match.String(), fx.sheetA.String(), at)
	if _, err := pool.Exec(ctx, "UPDATE matches SET is_public=true WHERE uuid=$1", fx.match); err != nil {
		t.Fatal(err)
	}

	act := action.NewAction(fx.sheetA, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	effect := uuid.New()
	ck := &skilltest.Check{
		ID: uuid.New(), CharacterID: fx.sheetA, Origin: skilltest.Origin{Kind: skilltest.OriginAction, ActionID: act.GetID()},
		Subject: skilltest.Subject{Skill: enum.Force}, Against: &effect, Difficulty: skilltest.Difficulty{Value: 20},
		Public: true, Display: skilltest.DisplayExplicit, Producer: skilltest.ProducerPlayer, State: skilltest.StateRolled,
		Outcome: &service.RollOutcome{SkillName: "Force", Total: 16, Dice: []int{8, 8}}, ResolvedAt: &at,
		Viewers:      []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at}, {PlayerID: other, GrantedAt: at}},
		ThingViewers: []uuid.UUID{fx.player},
	}
	turn := turnentity.NewTurn(*act)
	final := skilltest.StepAttack
	res := &service.TurnResolution{IsSettled: true, ActionResult: service.RollResult{SkillName: "Accuracy", Total: 13, DiceRolled: []int{6, 7}, Margin: intPtr(2)}}
	totals := []string{`"total":13`, `"margin":2`}
	if counterattack {
		// A reação abriu antes de o mestre acrescentar Forçar durante a suspensão.
		act = action.NewAction(fx.sheetB, []uuid.UUID{fx.sheetA}, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)
		strike := action.NewAction(fx.sheetA, []uuid.UUID{fx.sheetB}, act.GetID(), nil, action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)
		strike.ReactionKind = action.ReactCounterattack
		turn = turnentity.NewTurn(*act)
		turn.AddReaction(strike)
		if !turn.OpenReactionAt(strike.GetID(), at.Add(-time.Second)) {
			t.Fatal("counterattack never opened")
		}
		ck.Origin = skilltest.Origin{Kind: skilltest.OriginReaction, ActionID: strike.GetID()}
		ck.Display = skilltest.DisplayAfterRoll
		final = skilltest.StepReaction
		res.ActionResult = service.RollResult{SkillName: "Accuracy", Total: 11, DiceRolled: []int{6, 7}}
		res.Counterattacks = []service.CounterattackResult{{
			ActionID: strike.GetID(), ActorID: fx.sheetA,
			Result: service.CharacterResult{TargetID: fx.sheetB, Hit: service.RollOutcome{Total: 13}},
		}}
		totals = []string{`"hitTotal":13`}
	}
	turn.Close(at)
	rounds := roundrepo.NewRepository(pool)
	if err := rounds.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sceneentity.NewScene(enum.Battle, "Arena"), Round: roundentity.NewRound(enum.Free),
		Turn: turn, Action: act, MatchUUID: fx.match,
		Resolution: res,
		Chains: []skilltest.Chain{{
			ActionID: ck.Origin.ActionID, ActorID: fx.sheetA, Origin: ck.Origin.Kind,
			Tests: []*skilltest.Check{ck}, Steps: []skilltest.Step{{Kind: skilltest.StepTest, TestID: ck.ID}, {Kind: final}},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	effects := pgse.NewRepository(pool)
	uc := appmatch.NewGetMatchHistoryUC(pgmatch.NewRepository(pool), rounds, pgsheet.NewRepository(pool), nil, nil, nil).
		WithChains(pgskilltest.NewRepository(pool)).WithStatusEffectEvents(effects).WithStatusEffectReveals(effects)
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	check := func(label string, player uuid.UUID, visible bool) {
		t.Helper()
		resp := api.GetCtx(context.WithValue(ctx, auth.UserIDKey, player), "/matches/"+fx.match.String()+"/history")
		body := resp.Body.String()
		if resp.Code != http.StatusOK {
			t.Fatalf("%s: HTTP %d: %s", label, resp.Code, body)
		}
		for _, field := range []string{`"against":"` + effect.String() + `"`, `"total":16`, `"passed":false`, `"dice":[8,8]`, `"diceRolled":[6,7]`} {
			if !strings.Contains(body, field) {
				t.Errorf("%s: missing %s: %s", label, field, body)
			}
		}
		for _, field := range append([]string{`"difficulty":`, `"margin":-4`, `"breaks":false`}, totals...) {
			if strings.Contains(body, field) != visible {
				t.Errorf("%s: expected visible=%t for %s", label, visible, field)
			}
		}
	}
	check("master", fx.master, true)
	check("owner", fx.player, true)
	var readers int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM skill_hold_viewers WHERE test_uuid=$1 AND player_uuid=$2 AND granted_at=$3`, ck.ID, fx.player, at).Scan(&readers); err != nil || readers != 1 {
		t.Errorf("missing reader at settlement: %d, %v", readers, err)
	}
	check("other", other, false)
	if err := effects.InsertReveal(ctx, fx.match, effect, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	check("after reveal", other, false)
	if _, err := pool.Exec(ctx, `INSERT INTO skill_hold_viewers(test_uuid,match_uuid,player_uuid,granted_at,ordinal)
        VALUES ($1,$2,$3,$4,2)`, ck.ID, fx.match, other, at.Add(time.Microsecond)); err != nil {
		t.Fatal(err)
	}
	check("late grant", other, false)
	if _, err := pool.Exec(ctx, `DELETE FROM skill_hold_viewers WHERE test_uuid=$1`, ck.ID); err != nil {
		t.Fatal(err)
	}
	check("legacy", fx.player, false)
}
