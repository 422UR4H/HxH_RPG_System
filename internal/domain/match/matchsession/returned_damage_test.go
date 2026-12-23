package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestReturnedDamageClose(t *testing.T) {
	for _, tc := range []struct {
		name    string
		defense int
		final   int
		dies    bool
	}{
		{"blocked by attacker", 26, 0, false}, {"stuns the attacker", 46, 8, false}, {"kills the attacker", 995, 957, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tn, target := openAttackOn(t, 9, func(uuid.UUID) []statuseffect.Effect { return nil })
			actor := tn.ActionRef().GetActorID()
			sheet, _ := s.GetCharSheet(actor)
			hp := sheet.GetAllStatusBar()[enum.Health]
			before := hp.GetCurrent()
			tn.ActionRef().Attack.Weapon = nil
			tn.ActionRef().Attack.Damage.Attempts.Primary = []int{6, 6, 4}
			tn.ActionRef().Attack.Damage.Context.Condition = &action.RollCondition{Modifier: 4}
			r := tn.GetReactions()[0]
			defense := &action.RollCheck{}
			tn.ReactionRef(r.GetID()).DefaultDefense = defense
			defense.Context.Condition = &action.RollCondition{Modifier: tc.defense - 11}
			tn.ReturnDefenseRef(target).Primary = []int{9, 9}
			src := &countingSource{face: 3}
			s.SetRollSource(src)
			res := s.ResolveTurn(tn)
			if res.Return == nil || res.Return.Final != tc.final || res.Return.Dies != tc.dies || hp.GetCurrent() != before {
				t.Fatalf("preview %+v, hp %d", res.Return, hp.GetCurrent())
			}
			if (tc.final == 0 || tc.dies) && (src.rolls != 0 || res.Return.Stun != nil) {
				t.Fatalf("unexpected tenacity in preview, rolls=%d, stun=%+v", src.rolls, res.Return.Stun)
			}
			n := src.rolls
			defense.Context.Condition.Modifier = 0
			if s.ResolveTurn(tn).Return != nil {
				t.Fatal("stale return")
			}
			defense.Context.Condition.Modifier = tc.defense - 11
			if s.ResolveTurn(tn).Return.Final != tc.final || src.rolls != n {
				t.Fatal("edit rerolled the return")
			}
			var queued *action.Action
			if tc.final == 8 {
				queued = mustEnqueue(t, s, s.GetCharToPlayer()[actor.String()], moveBy(actor))
				n = src.rolls
			}
			tr, err := s.CloseOpenTurn()
			if err != nil || hp.GetCurrent() != before-tc.final || s.IsDead(actor) != tc.dies || src.rolls != n {
				t.Fatalf("close %v HP %d to %d, dead %t, rolls %d", err, before, hp.GetCurrent(), s.IsDead(actor), src.rolls)
			}
			if tc.final == 8 {
				if len(tr.StunDrops) != 1 || tr.StunDrops[0].Action.GetID() != queued.GetID() || s.IsQueued(queued.GetID()) {
					t.Fatal("stunned attacker kept a queued move")
				}
				if len(tr.StunTests) != 1 || tr.StunTests[0].CharacterID != actor || tr.StunTests[0].Cause != matchsession.StunCauseHit || len(tr.Stuns) != 1 || tr.Stuns[0].Effect.Params.Points != 2 {
					t.Fatalf("stuns %+v, tests %+v", tr.Stuns, tr.StunTests)
				}
			} else if len(tr.StunTests) != 0 {
				t.Fatal("unexpected stun test")
			}
		})
	}
}

func TestReturnedDamageCompletesDependentRolls(t *testing.T) {
	s, tn, _ := openAttackOn(t, 9, func(uuid.UUID) []statuseffect.Effect { return nil })
	atk := tn.ActionRef().Attack
	atk.Weapon = nil
	atk.Hit.Context.Condition = &action.RollCondition{Modifier: -7}
	atk.Damage.Attempts.Primary = []int{6, 6, 4}
	r := tn.ReactionRef(tn.GetReactions()[0].GetID())
	r.Dodge = &action.Dodge{}
	r.Dodge.Context.Condition = &action.RollCondition{Bias: -1}
	r.DefaultDefense = &action.RollCheck{}
	r.DefaultDefense.Context.Condition = &action.RollCondition{Bias: 1, Modifier: 24}
	src := &countingSource{face: 3}
	s.SetRollSource(src)
	res := s.ResolveTurn(tn)
	if len(res.DiceShort) > 0 || res.Return == nil || res.Return.Stun == nil || res.Return.Stun.Roll.Total != 6 || src.rolls != 10 {
		t.Fatalf("pending %+v, return %+v, rolls %d", res.DiceShort, res.Return, src.rolls)
	}
	if _, err := s.CloseOpenTurn(); err != nil || src.rolls != 10 {
		t.Fatalf("close %v, rolls %d", err, src.rolls)
	}
}

func TestReturnStunPreservesSettledStrike(t *testing.T) {
	s, tn, target := openAttackOn(t, 9, func(uuid.UUID) []statuseffect.Effect { return nil })
	a := tn.ActionRef()
	a.Attack.Weapon = nil
	a.Attack.Damage.Attempts.Primary = []int{6, 6, 4}
	c, _, _, err := s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Vision}, 0, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 10}})
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Charge}, 1, matchsession.ChainTestEdit{ChargePoints: intp(4)})
	if err != nil {
		t.Fatal(err)
	}
	r := tn.ReactionRef(tn.GetReactions()[0].GetID())
	r.DefaultDefense = &action.RollCheck{}
	r.DefaultDefense.Context.Condition = &action.RollCondition{Modifier: 35}
	tn.ReturnDefenseRef(target).Primary = []int{9, 9}
	s.SetRollSource(&countingSource{face: 3})
	before := c.Tests[0].Outcome.Total
	tr, err := s.CloseOpenTurn()
	if err != nil || len(tr.Stuns) != 1 || tr.ClosedResolution.Return == nil || tr.ClosedResolution.Return.Final != 8 {
		t.Fatalf("close %v, stun %+v, return %+v", err, tr.Stuns, tr.ClosedResolution.Return)
	}
	if c.Tests[0].Outcome.Total != before || c.Tests[1].State != skilltest.StateRolled || a.Chain.Skipped {
		t.Fatalf("stun rewrote the strike: Vision %d -> %d, Charge %v, attack skipped %v", before, c.Tests[0].Outcome.Total, c.Tests[1].State, a.Chain.Skipped)
	}
}
