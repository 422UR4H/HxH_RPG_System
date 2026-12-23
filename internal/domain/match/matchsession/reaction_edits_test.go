package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func prepareGrabReaction(t *testing.T) (*chainFixture, *action.Action) {
	t.Helper()
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	a.Attack.Weapon = nil
	a.Attack.Grab = "targeted"
	f.src.face = 9
	if err := f.s.EnqueueAction(f.players[0], a); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, f.s)
	f.src.face = 3
	r := action.NewAction(f.chars[1], nil, a.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{RollCheck: action.RollCheck{SkillName: enum.Reflex.String()}}, nil, nil)
	r.ReactionKind = action.ReactDodge
	r.GrabResistance = "Force"
	return f, r
}

func TestReactionCountsInheritedManualChecks(t *testing.T) {
	f, r := prepareGrabReaction(t)
	r.ReactionKind, r.Dodge = action.ReactRepel, nil
	r.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: enum.Repel.String()}}
	queued := attackOn(f.chars[1], f.chars[0])
	if err := f.s.EnqueueAction(f.players[1], queued); err != nil {
		t.Fatal(err)
	}
	seated := f.s.GetActiveRound().CurrentTurn().SeatedFor(f.chars[1])
	if _, _, _, err := f.s.AddChainTest(seated.GetID(), skilltest.Subject{Skill: enum.Vision}, 0, matchsession.ChainTestEdit{}); err != nil {
		t.Fatal(err)
	}
	spec := &matchsession.ChainSpec{}
	for i := 0; i < 10; i++ {
		spec.Tests = append(spec.Tests, skilltest.Subject{Skill: enum.Acrobatics})
	}
	before := f.src.rolls
	if _, _, err := f.s.AttachReactionWithChain(f.players[1], r, spec); err == nil || f.src.rolls != before || f.s.Chain(seated.GetID()) == nil {
		t.Fatalf("expected atomic rejection, got %v and %d new rolls", err, f.src.rolls-before)
	}
	if _, speeds := f.s.BarState(f.chars[1], action.BarAction); len(speeds) != 0 || !f.s.IsQueued(queued.GetID()) {
		t.Fatal("rejected reaction spent a bar or consumed an action")
	}
	spec.Tests = spec.Tests[:9]
	if _, _, err := f.s.AttachReactionWithChain(f.players[1], r, spec); err != nil {
		t.Fatal(err)
	}
	if f.s.IsQueued(queued.GetID()) {
		t.Fatal("accepted repel did not consume the queued attack")
	}
	if c := f.s.Chain(r.GetID()); len(c.Tests) != 10 || len(c.Declared.Tests) != 9 {
		t.Fatal("wrong inherited or declared count")
	}
}

func TestClosedReactionPreservesRequiredEvasion(t *testing.T) {
	for _, tc := range []struct {
		kind   action.ReactionKind
		copies int
	}{
		{action.ReactClosedDodge, 1}, {action.ReactClosedEscape, 1},
		{action.ReactClosedDodge, 2}, {action.ReactClosedEscape, 2},
	} {
		kind := tc.kind
		t.Run(kind.String(), func(t *testing.T) {
			f, r := prepareGrabReaction(t)
			r.ReactionKind = kind
			if kind.Displaces() {
				r.Move = &action.Move{}
			}
			for range tc.copies {
				r.Skills = append(r.Skills, action.Skill{SkillName: enum.Evasion.String(), RollCheck: action.RollCheck{SkillName: enum.Evasion.String()}})
			}
			if _, err := f.s.AttachReaction(f.players[1], r); err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
				t.Fatal(err)
			}
			master := uuid.New()
			setEvasion := func(mod int) {
				t.Helper()
				_, err := f.s.ApplyMasterAction(&action.MasterAction{ActionID: r.GetID(), Conditions: []action.ConditionEdit{{SkillName: enum.Evasion.String(), Condition: action.RollCondition{Modifier: mod}}}}, master)
				if err != nil {
					t.Fatal(err)
				}
			}
			setEvasion(-20)
			before := f.src.rolls
			out, err := f.s.ApplyMasterAction(&action.MasterAction{ActionID: r.GetID(), Skills: []action.Skill{}}, master)
			if err != nil || out == nil || len(out.DiceShort) > 0 || f.src.rolls != before {
				t.Fatalf("incomplete edit or reroll: %v, %d new rolls", err, f.src.rolls-before)
			}
			live := f.s.GetActiveRound().CurrentTurn().ReactionRef(r.GetID())
			if cond := live.Skills[0].Context.Condition; cond == nil || cond.Modifier != -20 {
				t.Fatalf("lost evasion condition: %+v", cond)
			}
			setEvasion(0)
			if live.Skills[0].Context.Condition != nil {
				t.Error("failed to clear evasion condition")
			}
			tr, err := f.s.CloseOpenTurn()
			if err != nil || len(tr.ClosedResolution.DiceShort) > 0 || tr.ClosedResolution.CharacterResults[0].Grab.Grab.Total == 0 {
				t.Fatalf("incomplete grab on close: %v", err)
			}
		})
	}
}

func TestBrokenReactionPreviewsRolledCrushDefense(t *testing.T) {
	f, r := prepareGrabReaction(t)
	if _, _, err := f.s.AttachReactionWithChain(f.players[1], r, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(r.GetID()).Tests[0]
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: ck.Outcome.Total + 10}}); err != nil {
		t.Fatal(err)
	}
	before := f.s.ResolveTurn(f.s.GetActiveRound().CurrentTurn()).CharacterResults[0]
	_, out, err := f.s.OpenReaction(r.GetID())
	if err != nil {
		t.Fatal(err)
	}
	after := out.CharacterResults[0]
	if before.DefenseApplied != 6 || before.EffectiveDamage != after.EffectiveDamage {
		t.Errorf("preview %d with defense %d, opened %d with defense %d", before.EffectiveDamage, before.DefenseApplied, after.EffectiveDamage, after.DefenseApplied)
	}
}

func TestRetargetAfterOpeningIgnoresFormerDefender(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	a.Attack.Weapon = nil
	f.src.face = 6
	if err := f.s.EnqueueAction(f.players[0], a); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, f.s)
	r := action.NewAction(f.chars[1], nil, a.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{RollCheck: action.RollCheck{SkillName: enum.Reflex.String()}}, nil, nil)
	r.ReactionKind = action.ReactDefault
	if _, err := f.s.AttachReaction(f.players[1], r); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
		t.Fatal(err)
	}
	m := uuid.New()
	if _, err := f.s.ApplyMasterAction(&action.MasterAction{ActionID: r.GetID(), Conditions: []action.ConditionEdit{{Field: action.FieldDefense, Condition: action.RollCondition{Modifier: 39}}}}, m); err != nil {
		t.Fatal(err)
	}
	out, err := f.s.ApplyMasterAction(&action.MasterAction{ActionID: a.GetID(), TargetID: []uuid.UUID{f.chars[2]}}, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.CharacterResults) != 1 || out.CharacterResults[0].TargetID != f.chars[2] || out.Return != nil {
		t.Fatalf("removed target still counted, targets %d, return %+v", len(out.CharacterResults), out.Return)
	}
}
