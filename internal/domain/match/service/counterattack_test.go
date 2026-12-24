package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

func TestCounterattackDefense(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	tn := attackTurn(actor, target, nil, nil, nil)
	tn.ActionRef().Chain.Skipped = true
	in := resolveInput(t, actor, target, tn)
	in.Targets = charTargets{map[uuid.UUID]bool{actor: true, target: true}}
	strike := attackTurn(target, actor, []int{6, 5}, []int{6, 5, 4}, nil).ActionRef()
	strike.ReactionKind = action.ReactCounterattack
	withReaction(tn, strike)
	answer := reactionOf(actor, action.ReactNothing)
	answer.ReactToID = strike.GetID()
	tn.AddReaction(answer)
	res := service.TurnResolver{}.Resolve(in)
	if len(res.CharacterResults) != 0 || len(res.DiceShort) != 1 || res.DiceShort[0].Ref.StunTarget != actor {
		t.Fatalf("expected only counterattack stun, got %+v", res)
	}
	if res.DiceShort[0].Ref.ActionID != strike.GetID() || !tn.DiceFor(strike.GetID()).StunAttempts(actor).IsEmpty() {
		t.Fatal("stun must address the strike without drawing dice")
	}
	tn.DiceForRef(strike.GetID()).StunAttemptsRef(actor).Primary = []int{3, 4}
	strike.Attack.Hit.Attempts.Primary = []int{10, 10}
	res = service.TurnResolver{}.Resolve(in)
	cr := res.Counterattacks[0].Result
	if cr.ReactionID != answer.GetID() || !cr.CriticalDamage || cr.EffectiveDamage != 30 || cr.Stun.Roll.Total != 7 || len(res.DiceShort) > 0 {
		t.Fatalf("critical counterattack: %+v", cr)
	}
}
