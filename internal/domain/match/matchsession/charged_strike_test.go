package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestChargedStrikeChain(t *testing.T) {
	for _, points := range []int{0, 1, 10, 11} {
		f := newChainFixture(t)
		a := attackOn(f.chars[0], f.chars[1])
		spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{&points}}
		before := f.src.rolls
		err := f.s.EnqueueActionWithChain(f.players[0], a, spec)
		if points == 0 || points > 10 {
			if err == nil || f.src.rolls != before {
				t.Fatal("invalid charge accepted or rolled")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		ck := f.s.Chain(a.GetID()).Tests[0]
		totalTo(t, f, ck, points)
		mustOpenNext(t, f.s)
		if ck.ChargeShortfall != 10 || ck.ChargeBonus != 0 || ck.Breaks || a.Chain.Skipped || ck.StrikeSpeed != a.Speed.Result {
			t.Fatalf("test %+v action %+v", ck, a.Chain)
		}
		guard := false
		for _, e := range f.s.StatusEffectsOf(f.chars[0]) {
			if e.Kind == statuseffect.KindOpenGuard {
				guard = true
			}
		}
		if !guard {
			t.Fatal("missing guard")
		}
	}
}

func TestChargedStrikeLimitsAndAutomaticSuccess(t *testing.T) {
	f := newChainFixture(t)
	id := f.chars[0]
	sheet := f.sheets[id]
	v := 0
	for i := 0; i < 100 && v < 47; i++ {
		if err := sheet.IncreaseExpForSkill(experience.NewUpgradeCascade(sheet.GetPhysicalSkills()[enum.Charge].GetNextLvlBaseExp()), enum.Charge); err != nil {
			t.Fatal(err)
		}
		v, _ = sheet.GetValueForTestOfSkill(enum.Charge)
	}
	if v < 47 {
		t.Fatalf("fixture only reached %d", v)
	}
	weak := effectOf(id, statuseffect.KindWeakened, statuseffect.Params{Penalty: v - 46})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(f.s, id, weak)
	for _, points := range []int{0, 1, 36, 37, 50, 56, 57} {
		a := attackOn(id, f.chars[1])
		spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{&points}}
		before := f.src.rolls
		err := f.s.EnqueueActionWithChain(f.players[0], a, spec)
		if points == 0 || points == 57 {
			if err == nil || f.src.rolls != before {
				t.Fatalf("charge %d accepted or rolled", points)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		ck := f.s.Chain(a.GetID()).Tests[0]
		dice := 0
		if points > 36 {
			dice = 2
		}
		if ck.Difficulty.Value != points+10 || len(ck.Attempts.Primary) != dice || ck.Outcome.Total != 46+5*dice || ck.StrikeSpeed != a.Speed.Result+ck.ChargeBonus || a.Chain.ChargePoints != points {
			t.Fatalf("%d: %+v, action %+v", points, ck.Outcome, a.Chain)
		}
		if points == 50 && (a.Chain.ChargeBonus != 46 || a.Chain.Bonus != -4) {
			t.Fatalf("charge 50: %+v", a.Chain)
		}
	}
}

func TestChargedStrikeDeclaration(t *testing.T) {
	for _, name := range []string{"legacy", "ranged", "grab", "two charges", "wrong skill", "against", "after attack", "intervening test", "missing attack"} {
		t.Run(name, func(t *testing.T) {
			f := newChainFixture(t)
			a := attackOn(f.chars[0], f.chars[1])
			spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{intp(1)}}
			switch name {
			case "legacy":
				a.Attack.Charge = &action.RollCheck{}
			case "ranged":
				bow := enum.Bow
				a.Attack.Weapon = &bow
			case "grab":
				a.Attack.Weapon = nil
				a.Attack.Grab = "simple"
			case "two charges":
				spec.Tests = f.subjects(enum.Charge, enum.Charge)
				spec.ChargePoints = append(spec.ChargePoints, intp(1))
			case "wrong skill":
				spec.Tests = f.subjects(enum.Force)
			case "against":
				e := burning(f.chars[1], 8, 0)
				setEffects(f.s, f.chars[1], e)
				spec.Against = []uuid.UUID{e.ID}
			case "after attack":
				spec.Steps = []matchsession.ChainStepSpec{{Kind: skilltest.StepAttack}, {Kind: skilltest.StepTest}}
			case "intervening test":
				spec.Tests = f.subjects(enum.Charge, enum.Force)
			case "missing attack":
				a = bareAction(f.chars[0])
			}
			before := f.src.rolls
			if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err == nil || f.src.rolls != before {
				t.Fatalf("invalid declaration: %v", err)
			}
		})
	}
}

func TestChargedStrikeEdits(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Charge, enum.Charge), ChargePoints: []*int{nil, intp(8)}}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	c := f.s.Chain(a.GetID())
	ordinary, special := c.Tests[0], c.Tests[1]
	if !ordinary.NoDifficulty || special.NoDifficulty {
		t.Fatal("ordinary charge affected")
	}
	if _, _, err := f.s.EditChainTest(ordinary.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 20}}); err != nil {
		t.Fatal(err)
	}
	if !a.Chain.Skipped || a.Chain.ChargePoints != 8 || special.ChargeBonus != 0 || special.StrikeSpeed != 0 {
		t.Fatal("earlier break changed cost or delivered strike")
	}
	mustOpenNext(t, f.s)
	before := f.src.rolls
	if _, _, err := f.s.ReorderChain(a.GetID(), []skilltest.Step{c.Steps[1], c.Steps[0], c.Steps[2]}); err == nil {
		t.Fatal("reordered past another test")
	}
	if _, _, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Force}, 2, matchsession.ChainTestEdit{}); err == nil {
		t.Fatal("interposed a test")
	}
	if _, _, err := f.s.EditChainTest(special.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 1}}); err == nil || f.src.rolls != before {
		t.Fatal("changed charge CD or rolled")
	}
	if _, _, _, err := f.s.RemoveChainTest(ordinary.ID); err != nil {
		t.Fatal(err)
	}
	if special.ChargeShortfall != 8 || special.StrikeSpeed == 0 || before != f.src.rolls {
		t.Fatal("lost charge on recalculation")
	}
	if _, _, _, err := f.s.RemoveChainTest(special.ID); err != nil {
		t.Fatal(err)
	}
	if _, ck, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Charge}, 0, matchsession.ChainTestEdit{ChargePoints: intp(5)}); err != nil || ck.ChargePoints != 5 {
		t.Fatalf("add charge: %v", err)
	}
}

func TestChargedStrikeGuardOwnership(t *testing.T) {
	for _, existing := range []bool{false, true} {
		f := newChainFixture(t)
		actor := f.chars[0]
		original := 0
		if existing {
			original = 1
			setEffects(f.s, actor, effectOf(actor, statuseffect.KindOpenGuard, statuseffect.Params{}))
		}
		a := attackOn(actor, f.chars[1])
		if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{intp(10)}}); err != nil {
			t.Fatal(err)
		}
		c := f.s.Chain(a.GetID())
		ck := c.Tests[0]
		if len(f.s.StatusEffectsOf(actor)) != original {
			t.Fatal("preview altered guard")
		}
		h := mustOpenNext(t, f.s).OpenedChain
		if len(f.s.StatusEffectsOf(actor)) != 1 || (c.GuardEffectID != nil) == existing || len(h.Writes) != 1-original {
			t.Fatal("wrong ownership")
		}
		before := f.src.rolls
		totalTo(t, f, ck, 11)
		if len(f.s.StatusEffectsOf(actor)) != original || f.src.rolls != before || ck.ChargeShortfall != 9 || ck.Breaks {
			t.Fatal("guard not restored or dice changed")
		}
		totalTo(t, f, ck, 7)
		if ck.ChargeShortfall != 13 || ck.Breaks || len(f.s.StatusEffectsOf(actor)) != 1 ||
			(c.GuardEffectID != nil) == existing || f.src.rolls != before {
			t.Fatal("shortfall above ten must open guard without breaking or rerolling")
		}
	}
}

func TestChargedStrikeAllowsMovementAndInteractionBeforeAttack(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	a.Move = &action.Move{Category: enum.Dash, Position: [3]int{1, 1, 0}}
	a.Interact = &action.Interact{}
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{intp(5)}, Steps: []matchsession.ChainStepSpec{{Kind: skilltest.StepTest}, {Kind: skilltest.StepMove}, {Kind: skilltest.StepInteract}, {Kind: skilltest.StepAttack}}}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	if a.Chain.Bonus != -5 || a.Chain.Skipped || a.Chain.InteractSkipped || a.Chain.MoveSkipped {
		t.Fatalf("unexpected charge: %+v", a.Chain)
	}
}
