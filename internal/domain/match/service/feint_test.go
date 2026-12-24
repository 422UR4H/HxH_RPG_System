package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

func TestFeintAction(t *testing.T) {
	t.Run("repel compares with the fake hit then pays the speed gap", func(t *testing.T) {
		r := reactionWith(action.ReactRepel, nil, nil, []int{5, 6})
		r.Repel.Context.Condition = &action.RollCondition{Modifier: 23}
		r.Speed.Result = 27
		actor, target := uuid.New(), r.GetActorID()
		tn := attackTurn(actor, target, []int{5, 6}, []int{4, 4}, nil)
		a := tn.ActionRef()
		a.Speed.Result = 30
		a.Feint = &a.Speed.RollCheck
		a.Attack.Hit.Context.Condition = &action.RollCondition{Modifier: 15}
		r.ReactToID = a.GetID()
		tn.AddReaction(r)
		cr := service.TurnResolver{}.Resolve(resolveInput(t, actor, target, tn)).CharacterResults[0]
		if cr.Ladder.Margin != 8 || len(cr.Payouts) != 1 || cr.Payouts[0].Amount != 5 {
			t.Fatalf("colisão = %+v", cr)
		}
	})
	for _, tc := range []struct {
		name string
		kind action.ReactionKind
	}{{"critical hit", action.ReactNothing}, {"no returned punch", action.ReactDefault}} {
		t.Run(tc.name, func(t *testing.T) {
			actor, target := uuid.New(), uuid.New()
			tn := attackTurn(actor, target, []int{10, 10}, []int{1, 1}, nil)
			a := tn.ActionRef()
			a.Feint = &action.RollCheck{}
			r := reactionOf(target, tc.kind)
			if tc.kind == action.ReactDefault {
				r.DefaultDefense = &action.RollCheck{}
				r.DefaultDefense.Context.Condition = &action.RollCondition{Modifier: 39}
			}
			r.ReactToID = a.GetID()
			tn.AddReaction(r)
			res := service.TurnResolver{}.Resolve(resolveInput(t, actor, target, tn))
			cr := res.CharacterResults[0]
			if !cr.Hit.IsCritical || cr.RawDamage != 0 || cr.EffectiveDamage != 0 || cr.CriticalDamage || cr.Grab != nil || cr.Returned != nil || cr.Stun != nil || len(cr.DamageDice) != 0 || res.DamageSkill != "" || len(res.Blows) != 0 || res.Return != nil {
				t.Fatalf("efeito real = %+v", cr)
			}
		})
	}
	t.Run("no wall damage", func(t *testing.T) {
		actor, id := uuid.New(), uuid.New()
		sword := enum.Sword
		tn := attackTurn(actor, id, []int{10, 10}, []int{7, 3}, &sword)
		tn.ActionRef().Feint = &action.RollCheck{}
		wall := mapentity.WallSegment{ID: id.String(), HP: 40, MaxHP: 40}
		in := resolveInput(t, actor, id, tn)
		in.Targets = mockWallReader{wallID: id.String(), wall: wall}
		if got := (service.TurnResolver{}).Resolve(in).WallResults; len(got) != 0 {
			t.Fatalf("parede = %+v", got)
		}
	})
}
