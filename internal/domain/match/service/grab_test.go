package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestResolveGrab(t *testing.T) {
	for _, tc := range []struct {
		grab   int
		held   bool
		damage int
	}{{30, true, 5}, {18, true, 0}, {17, false, 0}} {
		held, damage := service.ResolveGrab(tc.grab, 18, 7)
		if held != tc.held || damage != tc.damage {
			t.Fatalf("grab %d: held %t, damage %d", tc.grab, held, damage)
		}
	}
}

func TestGrabContact(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name       string
		kind       action.ReactionKind
		hit, repel int
		contact    bool
		resistance int
	}{
		{"tied reflex", action.ReactDefault, 11, 0, false, 0},
		{"default force", action.ReactDefault, 18, 0, true, 11},
		{"nothing", action.ReactNothing, 18, 0, true, 0},
		{"repel tie", action.ReactRepel, 18, 18, false, 0},
		{"parry by one", action.ReactRepel, 18, 17, false, 0},
		{"parry by nine", action.ReactRepel, 18, 9, false, 0},
		{"repel misses by ten", action.ReactRepel, 18, 8, true, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tn := attackTurn(actor, target, []int{9, 9}, nil, nil)
			atk := tn.ActionRef().Attack
			atk.Grab = "simple"
			atk.Hit.Context.Condition = &action.RollCondition{Modifier: tc.hit - 18}
			r := reactionOf(target, tc.kind)
			if tc.kind == action.ReactRepel {
				r.Repel = &action.Repel{}
				r.Repel.Attempts.Primary = []int{4, 4}
				r.Repel.Context.Condition = &action.RollCondition{Modifier: tc.repel - 8}
				r.GrabResistance = enum.Sneak.String()
			}
			withReaction(tn, r)
			in := resolveInput(t, actor, target, tn)
			res := service.TurnResolver{}.Resolve(in)
			if !tc.contact {
				if len(res.DiceShort) != 0 || res.CharacterResults[0].Grab.Contact {
					t.Fatalf("avoided grab triggered rolls: %+v", res.DiceShort)
				}
				return
			}
			tn.GrabAttemptsRef(target, turn.GrabRoll).Primary = []int{9, 9}
			tn.GrabAttemptsRef(target, turn.ResistanceRoll).Primary = []int{3, 3}
			res = service.TurnResolver{}.Resolve(in)
			cr := res.CharacterResults[0]
			if !cr.Grab.Contact || !cr.Grab.ApplyRestraint || cr.Grab.Resistance.Total != tc.resistance || cr.EffectiveDamage != max(0, 18-tc.resistance-11) || cr.Returned != nil || len(cr.DamageDice) > 0 {
				t.Fatalf("grab %+v, damage %d", cr.Grab, cr.EffectiveDamage)
			}
		})
	}
}

func TestGrabConditionalDefense(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	tn := attackTurn(actor, target, []int{9, 9}, nil, nil)
	tn.ActionRef().Attack.Grab = "targeted"
	withReaction(tn, reactionOf(target, action.ReactDefault))
	in := resolveInput(t, actor, target, tn)
	in.Effects = map[uuid.UUID][]statuseffect.Effect{target: {{Kind: statuseffect.KindOpenGuard}}}
	tn.GrabAttemptsRef(target, turn.GrabRoll).Primary = []int{5, 6}
	res := service.TurnResolver{}.Resolve(in)
	if len(res.DiceShort) != 0 || !res.CharacterResults[0].Grab.Held {
		t.Fatal("tie must restrain without defense dice")
	}
	tn.GrabAttemptsRef(target, turn.GrabRoll).Primary = []int{9, 9}
	res = service.TurnResolver{}.Resolve(in)
	if len(res.DiceShort) != 1 || res.DiceShort[0].Ref.GrabRoll != turn.CrushDefenseRoll {
		t.Fatalf("expected crushing defense only: %+v", res.DiceShort)
	}
	in.Effects[target] = []statuseffect.Effect{{Kind: statuseffect.KindStunned}}
	res = service.TurnResolver{}.Resolve(in)
	if cr := res.CharacterResults[0]; cr.Grab.Resistance.Total != 0 || cr.EffectiveDamage != 18 {
		t.Fatalf("incapacitated: %+v", cr.Grab)
	}
}

func TestGrabDeadTargetAndBrokenReaction(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	tn := attackTurn(actor, target, []int{10, 10}, nil, nil)
	tn.ActionRef().Attack.Grab = "targeted"
	r := reactionOf(target, action.ReactDodge)
	r.GrabResistance = enum.Force.String()
	r.Chain.Skipped = true
	withReaction(tn, r)
	in := resolveInput(t, actor, target, tn)
	in.Effects = map[uuid.UUID][]statuseffect.Effect{target: {
		{Kind: statuseffect.KindOpenGuard},
		{Kind: statuseffect.KindParalyzed, Params: statuseffect.Params{Domains: []statuseffect.Domain{statuseffect.DomainMovement}}},
	}}
	tn.GrabAttemptsRef(target, turn.GrabRoll).Primary = []int{9, 9}
	tn.GrabAttemptsRef(target, turn.ResistanceRoll).Primary = []int{2, 2}
	tn.GrabAttemptsRef(target, turn.CrushDefenseRoll).Primary = []int{3, 3}
	cr := service.TurnResolver{}.Resolve(in).CharacterResults[0]
	if !cr.Grab.Held || cr.Grab.Defense.Total != 6 || cr.EffectiveDamage != 16 || !cr.CriticalDamage {
		t.Fatalf("expected 2*(18-4-6), got %+v", cr)
	}
	in.Effects = map[uuid.UUID][]statuseffect.Effect{target: {{Kind: statuseffect.KindDead}}}
	if (service.TurnResolver{}).Resolve(in).CharacterResults[0].Grab.ApplyRestraint {
		t.Fatal("dead target marked for restraint")
	}
}

func TestGrabEscapeRequiresBothChecks(t *testing.T) {
	for _, tc := range []struct {
		speed, face int
		contact     bool
	}{{20, 9, false}, {8, 9, true}, {20, 3, true}} {
		actor, target := uuid.New(), uuid.New()
		tn := attackTurn(actor, target, []int{7, 8}, nil, nil)
		tn.ActionRef().Attack.Grab = "simple"
		r := reactionOf(target, action.ReactEscape)
		r.Move = &action.Move{FinalSpeed: tc.speed}
		r.Dodge = &action.Dodge{}
		r.Dodge.Attempts.Primary = []int{tc.face, tc.face}
		r.GrabResistance = "Force"
		withReaction(tn, r)
		res := service.TurnResolver{}.Resolve(resolveInput(t, actor, target, tn))
		if cr := res.CharacterResults[0]; cr.Grab.Contact != tc.contact || (len(res.DiceShort) > 0) != tc.contact {
			t.Fatalf("escape %+v with rolls %+v", cr.Escape, res.DiceShort)
		}
	}
}

func TestGrabAutoFailedHitNeverTriggersContest(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	tn := attackTurn(actor, target, []int{10, 10}, nil, nil)
	tn.ActionRef().Attack.Grab = "targeted"
	tn.ActionRef().Attack.Hit.SkillName = enum.Vision.String()
	withReaction(tn, reactionOf(target, action.ReactNothing))
	in := resolveInput(t, actor, target, tn)
	in.Effects = map[uuid.UUID][]statuseffect.Effect{actor: {{Kind: statuseffect.KindSense, Sense: statuseffect.SenseVision, Params: statuseffect.Params{Level: statuseffect.SenseNullified}}}}
	res := service.TurnResolver{}.Resolve(in)
	cr := res.CharacterResults[0]
	if !cr.Hit.AutoFailed || cr.Grab.Contact || cr.Grab.ApplyRestraint || cr.EffectiveDamage != 0 || len(res.DiceShort) != 0 {
		t.Fatalf("auto-failed hit: contact %t, rolls %+v", cr.Grab.Contact, res.DiceShort)
	}
}

func TestStupefiedTargetCannotDefendCrush(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	tn := attackTurn(a, b, []int{9, 9}, nil, nil)
	tn.ActionRef().Attack.Grab = "simple"
	withReaction(tn, reactionOf(b, action.ReactNothing))
	in := resolveInput(t, a, b, tn)
	in.Effects = map[uuid.UUID][]statuseffect.Effect{b: {{Kind: statuseffect.KindStupefied, Params: statuseffect.Params{Points: 4}}}}
	tn.GrabAttemptsRef(b, turn.GrabRoll).Primary = []int{9, 9}
	cr := onlyResult(t, service.TurnResolver{}.Resolve(in))
	if cr.EffectiveDamage != 18 {
		t.Errorf("grab %d resistance %d defense %d damage %d", cr.Grab.Grab.Total, cr.Grab.Resistance.Total, cr.DefenseApplied, cr.EffectiveDamage)
	}
}
