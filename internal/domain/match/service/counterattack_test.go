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

// O que a mesa não pode ler de um contra-ataque liquidado.
func TestProjectCounterattackSecrets(t *testing.T) {
	attacker, defender, answer := uuid.New(), uuid.New(), uuid.New()
	res := &service.TurnResolution{IsSettled: true, Counterattacks: []service.CounterattackResult{{
		ActionID: uuid.New(), ActorID: defender,
		Return: &service.ReturnResult{ActorID: defender, Final: 3, Dies: true, Stun: &service.StunOutcome{}},
		Result: service.CharacterResult{TargetID: attacker, ReactionID: answer, EffectiveDamage: 9, Dies: true},
	}}}
	for name, v := range map[string]service.Viewer{
		"attacker hidden after opening": {Hidden: map[uuid.UUID]bool{attacker: true}},
		"answer hidden in the history":  {HiddenReactions: map[uuid.UUID]bool{answer: true}},
	} {
		if got := service.ProjectResolution(res, v); len(got.Counterattacks) != 0 {
			t.Errorf("%s: %+v", name, got.Counterattacks)
		}
	}
	got := service.ProjectResolution(res, service.Viewer{})
	if len(got.Counterattacks) != 1 {
		t.Fatalf("contra-ataques = %+v", got.Counterattacks)
	}
	c := got.Counterattacks[0]
	if c.Result.Dies || c.Return.Dies || c.Return.Stun != nil || c.Return.Final != 3 || c.Result.EffectiveDamage != 9 {
		t.Errorf("projeção = %+v, retorno %+v", c.Result, c.Return)
	}
	if master := service.ProjectResolution(res, service.Viewer{IsMaster: true}).Counterattacks[0]; !master.Return.Dies || !master.Result.Dies {
		t.Error("o mestre perdeu a morte prevista")
	}
	a := action.Action{ReactionKind: action.ReactRepel, StrikeSuspended: true}
	if service.ProjectAction(a, service.Viewer{}, true).StrikeSuspended {
		t.Error("um terceiro soube que o golpe ficou suspenso")
	}
}
