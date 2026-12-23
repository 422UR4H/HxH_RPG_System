package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

func TestGrabInput(t *testing.T) {
	f := newDefaultFixture(t)
	a := attackBy(f.b, f.c)
	a.Attack.Weapon = nil
	a.Attack.Grab = "simple"
	before := f.source.rolls
	for _, targets := range [][]uuid.UUID{nil, {f.b}, {uuid.New()}, {f.c, f.attacker}} {
		a.TargetID = targets
		if err := f.session.EnqueueAction(f.playerB, a); err == nil || f.source.rolls != before {
			t.Fatalf("accepted or rolled invalid targets %v", targets)
		}
	}
	a.TargetID = []uuid.UUID{f.c}
	if err := f.session.EnqueueAction(f.playerB, a); err != nil || !a.Attack.Damage.Attempts.IsEmpty() || a.Attack.Hit.SkillName != "Quickness" {
		t.Fatalf("invalid grab %+v %v", a.Attack, err)
	}
}

func TestGrabResistanceInput(t *testing.T) {
	f := newDefaultFixture(t)
	a := f.turn.ActionRef()
	a.Attack.Grab = "targeted"
	a.Attack.Weapon = nil
	a.TargetID = []uuid.UUID{f.b}
	r := action.NewAction(f.b, nil, a.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{}, nil, nil)
	r.ReactionKind = action.ReactDodge
	before := f.source.rolls
	for _, skill := range []string{"", "Accuracy"} {
		r.GrabResistance = skill
		if _, err := f.session.AttachReaction(f.playerB, r); err == nil || f.source.rolls != before {
			t.Fatalf("accepted or rolled %q", skill)
		}
	}
	r.GrabResistance = "Sneak"
	if _, err := f.session.AttachReaction(f.playerB, r); err != nil || f.turn.ReactionRef(r.GetID()).GrabResistance != "Sneak" {
		t.Fatalf("reaction %v", err)
	}
}

func TestGrabEditsAreAtomic(t *testing.T) {
	f := newDefaultFixture(t)
	a := f.turn.ActionRef()
	a.Attack.Grab = "targeted"
	a.Attack.Weapon = nil
	veto := true
	ma := action.NewMasterAction()
	ma.ActionID = a.GetID()
	ma.VetoRestraint = &veto
	skill := "Quickness"
	ma.HitSkill = &skill
	ma.TargetID = []uuid.UUID{f.b, f.c}
	if _, err := f.session.ApplyMasterAction(ma, f.master); err == nil || a.Attack.VetoRestraint || a.Attack.Hit.SkillName != "Accuracy" {
		t.Fatal("invalid targets mutated the grab")
	}
	ma.TargetID = []uuid.UUID{f.c}
	if _, err := f.session.ApplyMasterAction(ma, f.master); err != nil || !a.Attack.VetoRestraint || a.Attack.Hit.SkillName != skill {
		t.Fatalf("edit %v, attack %+v", err, a.Attack)
	}
	skill = "bad"
	veto = false
	if _, err := f.session.ApplyMasterAction(ma, f.master); err == nil || !a.Attack.VetoRestraint || a.Attack.Hit.SkillName != "Quickness" {
		t.Fatal("invalid skill mutated the grab")
	}
}

func TestGrabRejectsResistanceOutsideActiveReaction(t *testing.T) {
	for _, tc := range []struct {
		name string
		grab string
		kind action.ReactionKind
	}{
		{"ordinary blow", "", action.ReactDodge},
		{"explicit refusal", "simple", action.ReactNothing},
		{"passive reaction", "simple", action.ReactDefault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDefaultFixture(t)
			a := f.turn.ActionRef()
			a.Attack.Grab = tc.grab
			a.Attack.Weapon = nil
			a.TargetID = []uuid.UUID{f.b}
			r := action.NewAction(f.b, nil, a.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
			r.ReactionKind = tc.kind
			r.GrabResistance = "Force"
			before := f.source.rolls
			if _, err := f.session.AttachReaction(f.playerB, r); err == nil || f.source.rolls != before {
				t.Fatal("unexpected resistance")
			}
			if tc.grab != "" {
				r.GrabResistance = ""
				if _, err := f.session.AttachReaction(f.playerB, r); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestGrabCrushDefenseSurvivesRefusal(t *testing.T) {
	f := newDefaultFixture(t)
	a := f.turn.ActionRef()
	a.Attack.Grab = "targeted"
	a.Attack.Weapon = nil
	a.TargetID = []uuid.UUID{f.b}
	seated := f.seatedOf(t, f.b)
	f.edit(t, seated.GetID(), action.FieldDefense, action.RollCondition{Modifier: 3})
	r, err := f.react(t, f.playerB, f.b, action.ReactNothing)
	if err != nil {
		t.Fatal(err)
	}
	live := f.turn.ReactionRef(r.GetID())
	if live.DefaultDefense == nil || live.DefaultDefense.Context.Condition == nil || live.DefaultDefense.Context.Condition.Modifier != 3 {
		t.Fatal("lost crush defense edit")
	}
	f.edit(t, r.GetID(), action.FieldDefense, action.RollCondition{Modifier: 7})
	if live.DefaultDefense.Context.Condition.Modifier != 7 {
		t.Fatal("could not edit crush defense")
	}
}

func TestGrabDefenseEditsAfterReset(t *testing.T) {
	s, tn, target, player := openGrabForSettlement(t)
	r := reactionBy(target, tn.ActionRef().GetID(), action.ReactNothing)
	if _, err := s.AttachReaction(player, r); err != nil {
		t.Fatal(err)
	}
	ma := action.NewMasterAction()
	ma.ActionID = r.GetID()
	for _, modifier := range []int{3, 0, 7} {
		ma.Conditions = []action.ConditionEdit{{Field: action.FieldDefense, Condition: action.RollCondition{Modifier: modifier}}}
		if _, err := s.ApplyMasterAction(ma, player); err != nil {
			t.Fatal(err)
		}
		if got := s.ResolveTurn(tn).CharacterResults[0].DefenseApplied; got != 11+modifier {
			t.Fatalf("defense %d", got)
		}
	}
}
