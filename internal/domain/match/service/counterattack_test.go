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

// O NPC só apareceu ao contra-atacar. A Defesa 50 contra o soco de 20
// devolve 30, dos quais a Defesa 22 do NPC deixa passar 8.
func TestProjectCounterattackAfterHiddenTarget(t *testing.T) {
	actor, npc, strike, defense := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	res := &service.TurnResolution{IsSettled: true, AttackerID: actor, Counterattacks: []service.CounterattackResult{{
		ActionID: strike, ActorID: npc,
		Result: service.CharacterResult{
			TargetID: actor, ReactionID: defense, ReactionKind: "default",
			Hit: service.RollOutcome{Total: 24}, RawDamage: 20, Defended: true, Defense: service.RollOutcome{Total: 50},
			Returned: &service.ReturnedDamage{Raw: 30, Defense: service.RollOutcome{Total: 22, Dice: []int{5, 6}}, Final: 8},
		},
		Return: &service.ReturnResult{ActorID: npc, Final: 8, Stun: &service.StunOutcome{FinalDamage: 8}},
	}}}
	hidden := map[uuid.UUID]bool{npc: true}
	for _, tc := range []struct {
		name            string
		hiddenReactions map[uuid.UUID]bool
		visible         bool
	}{
		{"no separate perception", nil, false},
		{"strike hidden", map[uuid.UUID]bool{strike: true}, false},
		{"defense hidden", map[uuid.UUID]bool{defense: true}, false},
		{"both visible", map[uuid.UUID]bool{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := service.Viewer{Hidden: hidden, HiddenReactions: tc.hiddenReactions, HideReactionTotals: map[uuid.UUID]bool{strike: true}}
			got := service.ProjectResolution(res, view)
			if !hidden[npc] || got.Return != nil {
				t.Fatal("counterattack changed the original attack")
			}
			if !tc.visible {
				if len(got.Counterattacks) != 0 {
					t.Fatal("hidden strike or defense leaked")
				}
				return
			}
			if len(got.Counterattacks) != 1 {
				t.Fatalf("visible counterattack missing: %+v", got.Counterattacks)
			}
			c := got.Counterattacks[0]
			if c.ActionID != strike || c.Result.ReactionID != defense || !c.HitTotalHidden || c.Result.Hit.Total != 0 {
				t.Fatalf("wrong link or hidden hit total exposed: %+v", c)
			}
			if r := c.Return; r == nil || r.ActorID != npc || r.Final != 8 || r.Stun != nil {
				t.Fatalf("projected return: %+v", r)
			}
			if r := c.Result.Returned; r == nil || r.Final != 8 || r.Raw != 30 || r.Defense.Total != 22 || r.Defense.Dice != nil {
				t.Fatalf("projected defense: %+v", r)
			}
		})
	}
	master := service.ProjectResolution(res, service.Viewer{IsMaster: true}).Counterattacks[0]
	if master.HitTotalHidden || master.Result.Hit.Total != 24 || master.Return.Stun == nil || len(master.Result.Returned.Defense.Dice) != 2 {
		t.Fatal("the master lost private rolls")
	}
}
