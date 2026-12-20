package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// stunShort é a falta de dados do teste de atordoamento do alvo; nil se não há.
func stunShort(res *service.TurnResolution, target uuid.UUID) *service.DiceShortage {
	for i := range res.DiceShort {
		if res.DiceShort[i].Ref.StunTarget == target {
			return &res.DiceShort[i]
		}
	}
	return nil
}

func TestResolve_StunAfterDamage(t *testing.T) {
	sword := enum.Sword
	actorID, targetID := uuid.New(), uuid.New()

	t.Run("no final damage, no stun test", func(t *testing.T) {
		// Acerto 2 não passa a esquiva passiva (11): dano final 0.
		tn := attackTurn(actorID, targetID, []int{1, 1}, []int{9, 3}, &sword)
		res := service.TurnResolver{}.Resolve(resolveInput(t, actorID, targetID, tn))
		cr := onlyResult(t, res)
		if cr.EffectiveDamage != 0 || cr.Stun != nil {
			t.Fatalf("damage %d, stun %+v, want no damage and no stun", cr.EffectiveDamage, cr.Stun)
		}
		if ds := stunShort(res, targetID); ds != nil {
			t.Fatalf("stun shortage %+v, want none without final damage", ds)
		}
	})

	t.Run("final damage asks for the stun dice and never rolls", func(t *testing.T) {
		tn := attackTurn(actorID, targetID, []int{9, 9}, []int{9, 3}, &sword)
		res := service.TurnResolver{}.Resolve(resolveInput(t, actorID, targetID, tn))
		cr := onlyResult(t, res)
		if cr.EffectiveDamage <= 0 || cr.Stun == nil {
			t.Fatalf("damage %d, stun %+v, want a landed blow with a stun test", cr.EffectiveDamage, cr.Stun)
		}
		ds := stunShort(res, targetID)
		if ds == nil || ds.Need != 2 {
			t.Fatalf("stun shortage %+v, want the whole 2-dice set", ds)
		}
		if !tn.StunAttempts(targetID).IsEmpty() {
			t.Fatal("the resolver rolled the stun dice")
		}
		if cr.Stun.Roll.SkillName != enum.Tenacity.String() || cr.Stun.FinalDamage != cr.EffectiveDamage {
			t.Fatalf("stun = %+v, want Tenacity against the final damage %d", cr.Stun, cr.EffectiveDamage)
		}
	})

	t.Run("a tie passes, one less fails by the difference", func(t *testing.T) {
		tn := attackTurn(actorID, targetID, []int{9, 9}, []int{9, 3}, &sword)
		in := resolveInput(t, actorID, targetID, tn)
		damage := onlyResult(t, service.TurnResolver{}.Resolve(in)).EffectiveDamage
		// Tenacidade 0 na ficha nova: o total é a soma dos dados.
		tn.StunAttemptsRef(targetID).Primary = []int{damage - 4, 4}
		cr := onlyResult(t, service.TurnResolver{}.Resolve(in))
		if cr.Stun == nil || cr.Stun.Roll.Total != damage || cr.Stun.Failed || cr.Stun.Points != 0 {
			t.Fatalf("stun = %+v, want a pass on the tie at %d", cr.Stun, damage)
		}
		tn.StunAttemptsRef(targetID).Primary = []int{damage - 7, 4}
		cr = onlyResult(t, service.TurnResolver{}.Resolve(in))
		if cr.Stun == nil || !cr.Stun.Failed || cr.Stun.Points != 3 {
			t.Fatalf("stun = %+v, want a failure by 3", cr.Stun)
		}
	})

	t.Run("the target's statuses weigh on the stun test", func(t *testing.T) {
		tn := attackTurn(actorID, targetID, []int{9, 9}, []int{9, 3}, &sword)
		in := resolveInput(t, actorID, targetID, tn)
		in.Effects = map[uuid.UUID][]statuseffect.Effect{targetID: {weakenedPhysical()}}
		res := service.TurnResolver{}.Resolve(in)
		ds := stunShort(res, targetID)
		if ds == nil || ds.Need != 3 {
			t.Fatalf("stun shortage %+v, want the set plus the disadvantage die", ds)
		}
	})
}

func TestNewStunOutcome(t *testing.T) {
	cases := []struct {
		name   string
		roll   service.RollOutcome
		damage int
		failed bool
		points int
	}{
		{"total above passes", service.RollOutcome{Total: 21}, 20, false, 0},
		{"tie passes", service.RollOutcome{Total: 20}, 20, false, 0},
		{"total 12 against 20 fails by 8", service.RollOutcome{Total: 12}, 20, true, 8},
		{"auto failure takes the whole damage", service.RollOutcome{AutoFailed: true}, 20, true, 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := service.NewStunOutcome(tc.roll, tc.damage)
			if got.Failed != tc.failed || got.Points != tc.points || got.FinalDamage != tc.damage {
				t.Fatalf("got %+v, want failed %v points %d", got, tc.failed, tc.points)
			}
		})
	}
}
