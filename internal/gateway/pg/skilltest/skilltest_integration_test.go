//go:build integration

package pgskilltest_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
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
	return &skilltest.Check{
		ID: uuid.New(), CharacterID: sheet,
		Origin:  skilltest.Origin{Kind: skilltest.OriginRequest, BatchID: batch},
		Subject: skilltest.Subject{Skill: enum.Tact, Face: statuseffect.TouchFace("palm")},
		Difficulty: skilltest.Difficulty{
			Value: 17, Dice: []enum.DieSides{enum.D6, enum.D8}, Rolled: []int{4, 5},
		},
		Condition: action.RollCondition{Bias: -1, Modifier: 3, Description: "chuva"},
		Failure: skilltest.Failure{
			Statuses: []statuseffect.Draft{{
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
			}},
			Damage: &skilltest.Damage{
				Fixed: 2, Dice: []enum.DieSides{enum.D10}, Rolled: []int{7},
				Defendable: true, HalfOnSuccess: true,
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

		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil); err != nil {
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

	t.Run("keeps check order and batch order", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seed(t, pool)
		at := now()
		first := newBatch(fx, 1, at, fx.sheetB, fx.sheetA, fx.sheetB)
		second := newBatch(fx, 1, at.Add(time.Minute), fx.sheetA)
		if err := repo.Write(ctx, []skilltest.Batch{second, first}, nil, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil); err != nil {
			t.Fatalf("write v1: %v", err)
		}
		next := b.Clone()
		next.Version = 2
		next.Checks[0].State = skilltest.StateRolled
		next.Checks[0].Attempts = action.RollAttempts{Primary: []int{8}}
		next.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at}}
		if err := repo.Write(ctx, []skilltest.Batch{next}, nil, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{newer}, nil, nil); err != nil {
			t.Fatalf("write v5: %v", err)
		}
		older := newer.Clone()
		older.Version = 4
		older.Checks[0].State = skilltest.StateAwaiting
		if err := repo.Write(ctx, []skilltest.Batch{older}, nil, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{open, done}, nil, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{b}, []statuseffect.Write{{Effect: bad}}, nil); err == nil {
			t.Fatal("write succeeded with a status the database refuses")
		}
		if n := count(t, `SELECT count(*) FROM skill_test_batches`); n != 0 {
			t.Fatalf("batch rows = %d, want 0 after the rollback", n)
		}

		good := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.sheetA, Kind: statuseffect.KindProne, AppliedAt: at, UpdatedAt: at}
		if err := repo.Write(ctx, []skilltest.Batch{b}, []statuseffect.Write{{Effect: good}}, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{b}, nil, nil); err != nil {
			t.Fatalf("write: %v", err)
		}
		next := b.Clone()
		next.Version = 2
		next.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: fx.player, GrantedAt: at.Add(time.Hour)}}
		if err := repo.Write(ctx, []skilltest.Batch{next}, nil, nil); err != nil {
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
		if err := repo.Write(ctx, []skilltest.Batch{newBatch(fx, 1, now(), fx.sheetA)}, nil, nil); err != nil {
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
	t1 := &skilltest.Check{
		ID: uuid.New(), CharacterID: fx.sheetA, Origin: origin,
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
