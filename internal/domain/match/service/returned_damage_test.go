package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestReturnedDamagePreview(t *testing.T) {
	actor, target, other := uuid.New(), uuid.New(), uuid.New()
	tn := attackTurn(actor, target, []int{9, 9}, []int{6, 6, 4}, nil)
	tn.ActionRef().Attack.Damage.Context.Condition = &action.RollCondition{Modifier: 4}
	in := resolveInput(t, actor, target, tn)
	tn.ActionRef().TargetID = append(tn.ActionRef().TargetID, other)
	in.Sheets[other] = plainSheet(t)
	in.Targets = charTargets{map[uuid.UUID]bool{target: true, other: true}}
	for _, id := range []uuid.UUID{target, other} {
		r := reactionOf(id, action.ReactDefault)
		r.DefaultDefense = &action.RollCheck{}
		r.DefaultDefense.Context.Condition = &action.RollCondition{Modifier: 39}
		withReaction(tn, r)
	}
	tn.ReturnDefenseRef(target).Primary = []int{10, 10}
	tn.ReturnDefenseRef(other).Primary = []int{9, 9}
	tn.StunAttemptsRef(actor).Primary = []int{3, 3}
	for _, reorder := range []bool{false, true} {
		if reorder {
			r := tn.GetReactions()[1]
			tn.OpenReaction(r.GetID())
		}
		res := service.TurnResolver{}.Resolve(in)
		if res.Return == nil || res.Return.ActorID != actor || res.Return.Final != 12 || res.Return.Stun == nil || res.Return.Stun.Points != 6 {
			t.Fatalf("return: %+v", res.Return)
		}
		for _, cr := range res.CharacterResults {
			want := map[uuid.UUID]int{target: 0, other: 12}[cr.TargetID]
			if cr.RawDamage != 20 || cr.EffectiveDamage != 0 || cr.Returned == nil || cr.Returned.Raw != 30 || cr.Returned.Final != want {
				t.Fatalf("target %s: %+v", cr.TargetID, cr.Returned)
			}
		}
	}
	tn.ReturnDefenseRef(target).Primary = []int{7, 7}
	res := service.TurnResolver{}.Resolve(in)
	if res.Return.Final != 28 || res.Return.Stun.FinalDamage != 28 {
		t.Fatalf("combined return = %+v", res.Return)
	}
	in.Effects = map[uuid.UUID][]statuseffect.Effect{actor: {{Kind: statuseffect.KindParalyzed, Params: statuseffect.Params{Domains: []statuseffect.Domain{statuseffect.DomainDefense}}}}}
	res = service.TurnResolver{}.Resolve(in)
	if res.Return == nil || res.Return.Final != 60 || !res.CharacterResults[0].Returned.Defense.AutoFailed {
		t.Fatalf("blocked defense = %+v", res.Return)
	}
	in.Effects = nil
	tn.ActionRef().Attack.Hit.Attempts.Primary = []int{5, 6}
	if dodged := (service.TurnResolver{}).Resolve(in); dodged.Return != nil || !dodged.CharacterResults[0].Avoided {
		t.Fatal("a dodge must not return damage")
	}

}

func TestReturnedDamageProjection(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	res := &service.TurnResolution{Return: &service.ReturnResult{ActorID: actor, Dies: true, Stun: &service.StunOutcome{}}, CharacterResults: []service.CharacterResult{{TargetID: target, Returned: &service.ReturnedDamage{Defense: service.RollOutcome{Total: 22, Dice: []int{5, 6}}}}}}
	visible := service.ProjectResolution(res, service.Viewer{})
	if visible.Return == nil || visible.Return.Dies || visible.Return.Stun != nil || visible.CharacterResults[0].Returned.Defense.Total != 22 || visible.CharacterResults[0].Returned.Defense.Dice != nil {
		t.Fatal("projection leaked private return data")
	}
	hidden := service.ProjectResolution(res, service.Viewer{Hidden: map[uuid.UUID]bool{actor: true}})
	if hidden.Return != nil || hidden.CharacterResults[0].Returned != nil {
		t.Fatal("hidden actor leaked")
	}
	if res.Return.Stun == nil || !res.Return.Dies || res.CharacterResults[0].Returned.Defense.Dice == nil {
		t.Fatal("master data mutated")
	}
}

func TestReturnedDamageWhenActorAlsoTakesDirectDamage(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	tn := attackTurn(actor, target, []int{9, 9}, []int{6, 6, 4}, nil)
	tn.ActionRef().TargetID = append(tn.ActionRef().TargetID, actor)
	in := resolveInput(t, actor, target, tn)
	in.Targets = charTargets{map[uuid.UUID]bool{target: true, actor: true}}
	r := reactionOf(target, action.ReactDefault)
	r.DefaultDefense = &action.RollCheck{}
	r.DefaultDefense.Context.Condition = &action.RollCondition{Modifier: 39}
	withReaction(tn, r)
	tn.ReturnDefenseRef(target).Primary = []int{9, 9}
	tn.StunAttemptsRef(actor).Primary = []int{3, 3}
	res := service.TurnResolver{}.Resolve(in)
	if res.Return == nil || res.Return.Final != 16 || res.Return.Stun == nil || res.Return.Stun.FinalDamage != 21 || len(res.CharacterResults) != 2 || res.CharacterResults[1].Stun != nil {
		t.Fatalf("expected one tenacity against 16 returned + 5 direct, got %+v, targets %d", res.Return, len(res.CharacterResults))
	}
}

func TestChargedStrikeDamage(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		face, defenseBonus, hit, damage, returned int
	}{
		{"shortfall reduces hit once", 9, 0, 14, 21, 0},
		{"critical doubles net damage", 10, 0, 32, 64, 0},
		{"excess after charge", 9, 39, 14, 0, 18},
		{"critical halves excess", 10, 39, 32, 0, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actor, target := uuid.New(), uuid.New()
			tn := attackTurn(actor, target, []int{tc.face, tc.face}, []int{6, 6, 4}, nil)
			tn.ActionRef().Chain = action.ChainEffect{Tests: 1, ChargePoints: 20, ChargeBonus: 16, ChargeShortfall: 4, Bonus: -4, StrikeSpeed: 56}
			r := reactionOf(target, action.ReactDefault)
			r.DefaultDefense = &action.RollCheck{}
			r.DefaultDefense.Context.Condition = &action.RollCondition{Modifier: tc.defenseBonus}
			withReaction(tn, r)
			tn.ReturnDefenseRef(target).Primary = []int{3, 3}
			res := service.TurnResolver{}.Resolve(resolveInput(t, actor, target, tn))
			cr := res.CharacterResults[0]
			if cr.Hit.Total != tc.hit || cr.RawDamage != 32 || cr.EffectiveDamage != tc.damage {
				t.Errorf("hit=%d raw=%d damage=%d", cr.Hit.Total, cr.RawDamage, cr.EffectiveDamage)
			}
			if tc.returned == 0 && cr.Returned != nil || tc.returned > 0 && (cr.Returned == nil || cr.Returned.Raw != tc.returned || cr.Returned.Final != tc.returned-6) {
				t.Errorf("returned = %+v", cr.Returned)
			}
		})
	}
}

func TestBrokenEscapeCannotReturnDamageWithDefenseBlocked(t *testing.T) {
	for _, kind := range []action.ReactionKind{action.ReactEscape, action.ReactClosedEscape} {
		actor, target := uuid.New(), uuid.New()
		tn := attackTurn(actor, target, []int{9, 9}, []int{4, 3, 3}, nil)
		in := resolveInput(t, actor, target, tn)
		r := reactionOf(target, kind)
		r.Chain.Skipped = true
		r.DefaultDefense = &action.RollCheck{Attempts: action.RollAttempts{Primary: []int{9, 9}}}
		withReaction(tn, r)
		in.Effects = map[uuid.UUID][]statuseffect.Effect{target: {{Kind: statuseffect.KindOpenGuard}}}
		if normal := (service.TurnResolver{}).Resolve(in); normal.Return == nil || normal.CharacterResults[0].Returned.Raw != 8 {
			t.Fatalf("%s: expected a rolled defense before paralysis", kind)
		}
		in.Effects = map[uuid.UUID][]statuseffect.Effect{target: {{Kind: statuseffect.KindParalyzed, Params: statuseffect.Params{Domains: []statuseffect.Domain{statuseffect.DomainDefense}}}}}
		res := service.TurnResolver{}.Resolve(in)
		cr := res.CharacterResults[0]
		if cr.Defense.Total != 0 || cr.EffectiveDamage != 10 || cr.Returned != nil || res.Return != nil {
			t.Errorf("%s: defense %d, damage %d, returned %+v", kind, cr.Defense.Total, cr.EffectiveDamage, cr.Returned)
		}
	}
}
