package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestRetargetKeepsDefenseDicePerTargetForOneTurn(t *testing.T) {
	f := newChainFixture(t)
	actor, target, other := f.chars[0], f.chars[1], f.chars[2]
	for _, id := range []uuid.UUID{target, other} {
		changeStatus(f.s, id, effectOf(id, statuseffect.KindOpenGuard, statuseffect.Params{}))
	}
	openPunch := func(face int) *turn.Turn {
		t.Helper()
		a := attackOn(actor, target)
		a.Attack.Weapon = nil
		f.src.face = 4
		mustEnqueue(t, f.s, f.players[0], a)
		f.src.face = face
		return mustOpen(t, f.s)
	}
	tn := openPunch(5)
	retarget := func(id uuid.UUID) {
		t.Helper()
		ma := action.NewMasterAction()
		ma.ActionID = tn.ActionRef().GetID()
		ma.TargetID = []uuid.UUID{id}
		if _, err := f.s.ApplyMasterAction(ma, f.master); err != nil {
			t.Fatal(err)
		}
	}
	editDefense := func(cond action.RollCondition) {
		t.Helper()
		ma := action.NewMasterAction()
		ma.ActionID = tn.SeatedFor(target).GetID()
		ma.Conditions = []action.ConditionEdit{{Field: action.FieldDefense, Condition: cond}}
		if _, err := f.s.ApplyMasterAction(ma, f.master); err != nil {
			t.Fatal(err)
		}
	}

	prior := f.s.ResolveTurn(tn).CharacterResults[0]
	if prior.Defense.Total != 10 || prior.EffectiveDamage != 2 {
		t.Fatalf("initial result = %+v", prior)
	}
	editDefense(action.RollCondition{Bias: 1, Modifier: 1})
	if got := f.s.ResolveTurn(tn).CharacterResults[0].Defense.Total; got != 11 {
		t.Fatalf("edited defense = %d, want 11", got)
	}
	f.src.face = 7
	retarget(other)
	if got := f.s.ResolveTurn(tn).CharacterResults[0].Defense.Total; got != 14 {
		t.Fatalf("other target defense = %d, want 14", got)
	}
	rolls := f.src.rolls
	f.src.face = 9
	retarget(target)
	after := f.s.ResolveTurn(tn).CharacterResults[0]
	if after.Defense.Total != 10 || after.EffectiveDamage != 2 || after.Returned != nil || f.src.rolls != rolls {
		t.Fatalf("defense = %d, damage = %d, return = %+v, new rolls = %d", after.Defense.Total, after.EffectiveDamage, after.Returned, f.src.rolls-rolls)
	}
	// O extra ainda deixa a Defesa abaixo do dano, sem rolar uma Defesa de retorno.
	f.src.face = 6
	editDefense(action.RollCondition{Bias: 2})
	if got := f.s.ResolveTurn(tn).CharacterResults[0].Defense.Rolled; !slices.Equal(got, []int{5, 5, 5, 6}) || f.src.rolls != rolls+1 {
		t.Fatalf("defense dice = %v, new rolls = %d, want only one extra", got, f.src.rolls-rolls)
	}
	retarget(other)
	if got := f.s.ResolveTurn(tn).CharacterResults[0].Defense.Total; got != 14 {
		t.Fatalf("other target defense after retarget = %d, want 14", got)
	}
	if _, err := f.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	next := openPunch(8)
	if got := f.s.ResolveTurn(next).CharacterResults[0].Defense.Total; got != 16 {
		t.Fatalf("next turn defense = %d, want 16", got)
	}
}

func TestDefenseSurvivesReactionAndStatusChanges(t *testing.T) {
	for _, mode := range []string{"escape", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			f := newChainFixture(t)
			actor, b := f.chars[0], f.chars[1]
			guard := effectOf(b, statuseffect.KindOpenGuard, statuseffect.Params{})
			changeStatus(f.s, b, guard)
			a := attackOn(actor, b)
			a.Attack.Weapon = nil
			f.src.face = 4
			mustEnqueue(t, f.s, f.players[0], a)
			f.src.face = 5
			tn := mustOpen(t, f.s)
			before := f.s.ResolveTurn(tn).CharacterResults[0]
			f.src.face = 9
			if mode == "escape" {
				r := action.NewAction(b, nil, a.GetID(), nil, action.ActionSpeed{}, nil, &action.Move{Category: enum.Dash, Position: [3]int{1, 1, 0}}, nil, nil, &action.Dodge{RollCheck: action.RollCheck{SkillName: enum.Reflex.String()}}, nil, nil)
				r.ReactionKind = action.ReactEscape
				if _, _, err := f.s.AttachReactionWithChain(f.players[1], r, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
					t.Fatal(err)
				}
				ck := f.s.Chain(r.GetID()).Tests[0]
				if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: ck.Outcome.Total + 10}}); err != nil {
					t.Fatal(err)
				}
			} else {
				changeStatus(f.s, b, guard, effectOf(b, statuseffect.KindParalyzed, statuseffect.Params{Domains: []statuseffect.Domain{statuseffect.DomainDefense}}))
				f.s.ResolveTurn(tn)
				changeStatus(f.s, b, guard)
			}
			after := f.s.ResolveTurn(tn).CharacterResults[0]
			if before.Defense.Total != 10 || after.Defense.Total != 10 || after.EffectiveDamage != 2 || after.Returned != nil {
				t.Errorf("defense %v -> %v, applied damage %d -> %d, return %+v", before.Defense.Rolled, after.Defense.Rolled, before.EffectiveDamage, after.EffectiveDamage, after.Returned)
			}
		})
	}
}
