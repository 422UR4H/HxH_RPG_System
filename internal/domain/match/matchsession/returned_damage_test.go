package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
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
			if tc.final == 0 && src.rolls != 0 {
				t.Fatal("rolled tenacity on zero damage")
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
			tr, err := s.CloseOpenTurn()
			if err != nil || hp.GetCurrent() != before-tc.final || s.IsDead(actor) != tc.dies || src.rolls != n {
				t.Fatalf("close %v HP %d to %d, dead %t, rolls %d", err, before, hp.GetCurrent(), s.IsDead(actor), src.rolls)
			}
			if tc.final == 8 {
				if len(tr.StunTests) != 1 || tr.StunTests[0].CharacterID != actor || tr.StunTests[0].Cause != matchsession.StunCauseHit || len(tr.Stuns) != 1 || tr.Stuns[0].Effect.Params.Points != 2 {
					t.Fatalf("stuns %+v, tests %+v", tr.Stuns, tr.StunTests)
				}
			} else if len(tr.StunTests) != 0 {
				t.Fatal("unexpected stun test")
			}
		})
	}
}
