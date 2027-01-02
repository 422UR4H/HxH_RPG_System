package matchsession_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func counterChoice(actor, parent uuid.UUID) *action.Action {
	r := attackOn(actor)
	r.ReactToID = parent
	r.ReactionKind = action.ReactCounterattack
	return r
}

func incomingBlow(t *testing.T, f *chainFixture, falls bool) (*action.Action, *skilltest.Check, *bool) {
	t.Helper()
	reachable := true
	f.s.SetStrikeReach(func(from, to uuid.UUID, weapon *enum.WeaponName) bool { return reachable && to == f.chars[1] })
	a := attackOn(f.chars[1], f.chars[0], f.npc)
	if err := f.s.EnqueueActionWithChain(f.players[1], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(a.GetID()).Tests[0]
	if falls {
		setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
	}
	return mustOpen(t, f.s).ActionRef(), ck, &reachable
}

func TestCounterattackChoice(t *testing.T) {
	t.Run("only actual targets with permission and reach", func(t *testing.T) {
		f := newChainFixture(t)
		parent, _, reach := incomingBlow(t, f, true)
		id, actor := parent.GetID(), f.chars[0]
		for _, tc := range []struct {
			name          string
			actor, parent uuid.UUID
			reach, want   bool
		}{
			{"target", actor, id, true, true}, {"npc", f.npc, id, true, true}, {"third party", f.chars[2], id, true, false},
			{"attacker", f.chars[1], id, true, false}, {"too far", actor, id, false, false}, {"stale", actor, uuid.New(), true, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if got := f.s.CounterattackAvailable(tc.actor, tc.parent, tc.reach); got != tc.want {
					t.Fatalf("offer = %t", got)
				}
			})
		}
		changeStatus(f.s, actor, effectOf(actor, statuseffect.KindUnconscious, statuseffect.Params{}))
		if f.s.CounterattackAvailable(actor, id, true) {
			t.Fatal("unconscious reactor")
		}
		changeStatus(f.s, actor, paralyzedIn(actor, statuseffect.DomainAttack))
		if f.s.CounterattackAvailable(actor, id, true) {
			t.Fatal("attack domain blocked")
		}
		changeStatus(f.s, actor, paralyzedIn(actor, statuseffect.DomainDefense))
		if !f.s.CounterattackAvailable(actor, id, true) {
			t.Fatal("counterattack only requires attack")
		}
		changeStatus(f.s, actor)
		q := attackOn(actor, f.chars[1])
		if err := f.s.EnqueueAction(f.players[0], q); err != nil {
			t.Fatal(err)
		}
		before := f.src.rolls
		*reach = false
		for _, r := range []*action.Action{counterChoice(actor, id), repelTo(actor, id, [2]int{2, 3})} {
			if _, err := f.s.AttachReaction(f.players[0], r); err == nil {
				t.Fatal("accepted unavailable strike")
			}
		}
		if _, speeds := f.s.BarState(actor, action.BarAction); len(speeds) > 0 || !f.s.IsQueued(q.GetID()) || before != f.src.rolls {
			t.Fatalf("late refusal charged or rolled %v", speeds)
		}
		*reach = true
		if _, err := f.s.AttachReaction(f.players[0], counterChoice(f.npc, id)); err == nil {
			t.Fatal("player controlled npc")
		}
		r := counterChoice(f.npc, id)
		if _, err := f.s.AttachReaction(f.master, r); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(r.TargetID, []uuid.UUID{f.chars[1]}) || len(r.ConsumedActionIDs) != 0 || r.SystemBias != 0 || r.Attack.Hit.Attempts.IsEmpty() || r.Attack.Damage.Attempts.IsEmpty() || !slices.Equal(r.Bars(), []action.Bar{action.BarAction}) || r.TypeName() != "reaction" || f.s.CounterattackAvailable(f.npc, id, true) {
			t.Fatalf("empty queue = %+v", r)
		}
		if _, err := f.s.AttachReaction(f.players[0], dodgeTo(actor, id, action.ReactDodge)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("charge failure does not suppress the original attack", func(t *testing.T) {
		f := newChainFixture(t)
		a := attackOn(f.chars[0], f.chars[1])
		points := 10
		if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{&points}}); err != nil {
			t.Fatal(err)
		}
		mustOpen(t, f.s)
		if !hasOpenGuard(f, f.chars[0]) || f.s.CounterattackAvailable(f.chars[1], a.GetID(), true) {
			t.Fatal("charge alone must leave only the guard")
		}
	})
	sword, fist := enum.Sword, enum.Fist
	for _, tc := range []struct {
		name             string
		points           int
		viaRepel         bool
		queued, reaction *enum.WeaponName
	}{
		{"passive charge", 36, false, &sword, &sword},
		{"rolled charge", 50, false, &sword, &sword},
		{"passive via repel", 36, true, &sword, &sword},
		{"rolled via repel", 50, true, &sword, &sword},
		{"implicit fist to explicit fist", 50, false, nil, &fist},
		{"explicit fist to implicit fist", 50, false, &fist, nil},
		{"implicit fist to explicit fist via repel", 50, true, nil, &fist},
		{"explicit fist to implicit fist via repel", 50, true, &fist, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCharge46Fixture(t)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			parent, ck, reach := incomingBlow(t, f, !tc.viaRepel)
			actor, id := f.chars[0], parent.GetID()
			q := attackOn(actor, f.chars[1])
			q.Attack.Weapon = tc.queued
			f.src.face = 7
			if err := f.s.EnqueueActionWithChain(f.players[0], q, &matchsession.ChainSpec{Tests: f.subjects(enum.Stealth, enum.Charge), ChargePoints: []*int{nil, &tc.points}}); err != nil {
				t.Fatal(err)
			}
			orig := f.s.Chain(q.GetID()).Tests[1]
			if orig.Attempts.IsEmpty() != (tc.points == 36) {
				t.Fatal("wrong fixture")
			}
			for _, field := range []action.ConditionField{action.FieldHit, action.FieldDamage} {
				if _, err := f.s.ApplyMasterAction(conditionOn(q.GetID(), field, action.RollCondition{Modifier: 3}), f.master); err != nil {
					t.Fatal(err)
				}
			}
			config := f.s.PreparedStrike(actor, id)
			if config == nil || !reflect.DeepEqual(config.Weapon, tc.queued) || config.ChargePoints != tc.points || config.HitSkill != enum.Accuracy.String() {
				t.Fatalf("missing prepared config %+v", config)
			}
			f.src.face = 4
			r := counterChoice(actor, id)
			if tc.viaRepel {
				r = repelWith(actor, id, [2]int{5, 6}, tc.reaction)
			} else {
				r.Attack.Weapon = tc.reaction
			}
			if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
				t.Fatal(err)
			}
			live, _, err := f.s.OpenReaction(r.GetID())
			if err != nil {
				t.Fatal(err)
			}
			own := f.s.Chain(r.GetID()).Tests[0]
			setChainCD(t, f, own.ID, own.Outcome.Total-2)
			change := func(fall bool) {
				t.Helper()
				cd := ck.Outcome.Total
				if fall {
					cd += 10
				}
				setChainCD(t, f, ck.ID, cd)
				f.s.ResolveOpenTurn()
			}
			if tc.viaRepel {
				change(true)
			}
			assertCounter := func() {
				t.Helper()
				if live.ReactionKind != action.ReactCounterattack || live.StrikeSuspended || live.Repel != nil || live.Attack == nil || live.SystemBias != 0 || !slices.Equal(live.TargetID, []uuid.UUID{f.chars[1]}) || !slices.Equal(live.ConsumedActionIDs, []uuid.UUID{q.GetID()}) {
					t.Fatalf("conversion: %+v", live)
				}
				if !slices.Equal(live.Attack.Hit.Attempts.Primary, []int{7, 7}) || !slices.Equal(live.Attack.Damage.Attempts.Primary, q.Attack.Damage.Attempts.Primary) || live.Attack.Hit.Context.Condition == nil || live.Attack.Hit.Context.Condition.Modifier != 3 || live.Attack.Damage.Context.Condition == nil || live.Attack.Damage.Context.Condition.Modifier != 3 {
					t.Fatalf("lost attack: %+v", live.Attack)
				}
				c := f.s.Chain(live.GetID())
				if len(c.Tests) != 2 || c.Tests[0] != own || own.ResolvedAt == nil || !slices.Equal(stepKinds(c), []skilltest.StepKind{skilltest.StepTest, skilltest.StepTest, skilltest.StepReaction}) {
					t.Fatalf("reaction tests: %+v", c)
				}
				ch := c.Tests[1]
				if ch.ID != orig.ID || ch.Origin.ActionID != live.GetID() || ch.Bonus != 2 || ch.Outcome == nil || ch.Outcome.Passive || ch.Outcome.Bias != -1 || len(ch.Attempts.Extra) != 1 || len(ch.Attempts.Primary) != 2 || live.QueueDelay(action.BarAction) != 0 || live.Chain.ChargePoints != tc.points {
					t.Fatalf("rush: %+v chain %+v", ch, live.Chain)
				}
				if tc.points == 50 && !slices.Equal(ch.Attempts.Primary, []int{7, 7}) {
					t.Fatalf("charge rerolled: %v", ch.Attempts)
				}
				if _, speeds := f.s.BarState(actor, action.BarAction); !slices.Equal(speeds, []int{q.Speed.Result}) {
					t.Fatalf("speed charged: %v", speeds)
				}
			}
			assertCounter()
			change(false)
			if config := f.s.PreparedStrike(actor, id); config == nil || config.ChargePoints != tc.points || !reflect.DeepEqual(config.Weapon, tc.reaction) {
				t.Fatalf("missing stored config after conversion: %+v", config)
			}
			if live.ReactionKind != action.ReactRepel || live.Repel == nil || live.Attack != nil || live.Chain.ChargePoints != 0 || len(f.s.Chain(live.GetID()).Tests) != 1 {
				t.Fatalf("reverse conversion %+v", live)
			}
			if tc.viaRepel && !slices.Equal(live.Repel.Attempts.Primary, []int{5, 6}) {
				t.Fatal("repel rerolled")
			}
			before := f.src.rolls
			change(true)
			assertCounter()
			*reach = false
			f.s.ResolveOpenTurn()
			if !live.StrikeSuspended {
				t.Fatal("missing suspension")
			}
			*reach = true
			f.s.ResolveOpenTurn()
			assertCounter()
			if f.src.rolls != before {
				t.Fatalf("rereading rolled %d dice", f.src.rolls-before)
			}
		})
	}
	for _, tc := range []struct {
		name     string
		viaRepel bool
	}{{"weapon swap", false}, {"weapon swap via repel", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			parent, ck, _ := incomingBlow(t, f, !tc.viaRepel)
			q := attackOn(f.chars[0], f.chars[1])
			if err := f.s.EnqueueAction(f.players[0], q); err != nil {
				t.Fatal(err)
			}
			r := counterChoice(f.chars[0], parent.GetID())
			r.Attack.Weapon = nil
			if tc.viaRepel {
				r = repelWith(f.chars[0], parent.GetID(), [2]int{3, 5}, nil)
			}
			f.src.face = 3
			if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
				t.Fatal(err)
			}
			setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
			f.s.ResolveOpenTurn()
			live := f.s.GetActiveRound().CurrentTurn().ReactionRef(r.GetID())
			if live.SystemBias != -1 || len(live.Speed.Attempts.Extra) != 1 || live.Attack == nil || live.Attack.Weapon != nil || !slices.Equal(live.Attack.Hit.Attempts.Primary, []int{3, 3}) {
				t.Fatalf("swap: %+v", live)
			}
		})
	}
}

func TestCounterattackChoiceRemovedChargeStaysRemoved(t *testing.T) {
	f := newChainFixture(t)
	parent, ck, _ := incomingBlow(t, f, true)
	actor := f.chars[0]
	q := attackOn(actor, f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[0], q, &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{intp(4)}}); err != nil {
		t.Fatal(err)
	}
	r := counterChoice(actor, parent.GetID())
	if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
		t.Fatal(err)
	}
	live, _, err := f.s.OpenReaction(r.GetID())
	if err != nil {
		t.Fatal(err)
	}
	chargeID := f.s.Chain(r.GetID()).Tests[0].ID
	if _, _, _, err := f.s.RemoveChainTest(chargeID); err != nil {
		t.Fatal(err)
	}
	for _, delta := range []int{0, 10} {
		setChainCD(t, f, ck.ID, ck.Outcome.Total+delta)
		f.s.ResolveOpenTurn()
		if live.Chain.ChargePoints != 0 || f.s.LiveChain(r.GetID()) != nil {
			t.Fatalf("removed charge returned: %+v", live.Chain)
		}
	}
}

func TestCounterattackChoiceKeepsOnlyReactionEffects(t *testing.T) {
	f := newChainFixture(t)
	parent, ck, reach := incomingBlow(t, f, false)
	actor, other := f.chars[0], f.chars[2]
	fire := burning(other, 50, 0)
	setEffects(f.s, other, fire)
	q := attackOn(actor, f.chars[1], other)
	q.Move = &action.Move{Category: enum.Shift, Position: [3]int{2, 2}}
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{fire.ID}}
	if err := f.s.EnqueueActionWithChain(f.players[0], q, spec); err != nil {
		t.Fatal(err)
	}
	r := repelTo(actor, parent.GetID(), [2]int{8, 8})
	if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec); err != nil {
		t.Fatal(err)
	}
	own := f.s.Chain(r.GetID()).Tests[0]
	totalTo(t, f, own, 12)
	setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
	*reach = false
	f.s.ResolveOpenTurn()
	live, _, err := f.s.OpenReaction(r.GetID())
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := effectByID(f.s, other, fire.ID); !ok || e.Params.Intensity != 50 || !live.StrikeSuspended || own.AgainstSettled {
		t.Fatalf("settled during suspension %+v", e)
	}
	*reach = true
	f.s.ResolveOpenTurn()
	if !slices.Equal(live.TargetID, []uuid.UUID{f.chars[1]}) || live.Move != nil || !own.AgainstSettled {
		t.Fatalf("restored extra components %+v", live)
	}
	for _, delta := range []int{0, 10} {
		setChainCD(t, f, ck.ID, ck.Outcome.Total+delta)
		f.s.ResolveOpenTurn()
	}
	changeStatus(f.s, f.chars[1])
	f.s.ResolveOpenTurn()
	if !live.StrikeSuspended {
		t.Fatal("manual guard removal ignored")
	}
	changeStatus(f.s, f.chars[1], effectOf(f.chars[1], statuseffect.KindOpenGuard, statuseffect.Params{}))
	f.s.ResolveOpenTurn()
	if live.StrikeSuspended || live.ReactionKind != action.ReactCounterattack {
		t.Fatal("did not resume counterattack")
	}
	if e, ok := effectByID(f.s, other, fire.ID); !ok || e.Params.Intensity != 38 {
		t.Fatalf("settled more than once %+v", e)
	}
}

func TestCounterattackChoiceRestoresAfterTargetAndStatusEdits(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	actor := f.chars[0]
	r := counterChoice(actor, parent.GetID())
	if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
		t.Fatal(err)
	}
	live := f.s.GetActiveRound().CurrentTurn().ReactionRef(r.GetID())
	edit := action.NewMasterAction()
	edit.ActionID = parent.GetID()
	edit.TargetID = []uuid.UUID{f.npc}
	if _, err := f.s.ApplyMasterAction(edit, f.master); err != nil {
		t.Fatal(err)
	}
	if !live.StrikeSuspended {
		t.Fatal("strike survived target removal")
	}
	edit.TargetID = []uuid.UUID{f.npc, actor}
	if _, err := f.s.ApplyMasterAction(edit, f.master); err != nil {
		t.Fatal(err)
	}
	if live.StrikeSuspended {
		t.Fatal("target edit did not reactivate strike")
	}
	changeStatus(f.s, actor, effectOf(actor, statuseffect.KindUnconscious, statuseffect.Params{}))
	f.s.ResolveOpenTurn()
	if !live.StrikeSuspended {
		t.Fatal("actor still attacking")
	}
	changeStatus(f.s, actor)
	f.s.ResolveOpenTurn()
	if live.StrikeSuspended || live.GetID() != r.GetID() {
		t.Fatal("lost original strike")
	}
}

func TestCounterattackChoiceRechecksReachBeforeSettlement(t *testing.T) {
	f := newChainFixture(t)
	parent, _, reach := incomingBlow(t, f, true)
	actor, other := f.chars[0], f.chars[2]
	fire := burning(other, 50, 0)
	setEffects(f.s, other, fire)
	r := counterChoice(actor, parent.GetID())
	if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{fire.ID}}); err != nil {
		t.Fatal(err)
	}
	*reach = false
	tr, err := f.s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := effectByID(f.s, other, fire.ID); !ok || e.Params.Intensity != 50 || len(tr.ClosedChains.AgainstWrites) != 0 {
		t.Fatalf("suspended reaction settled on close: %+v", e)
	}
}

func TestCounterattackChoiceGrabResistanceOnReturn(t *testing.T) {
	for _, skill := range []enum.SkillName{enum.Force, enum.Sneak} {
		t.Run(skill.String(), func(t *testing.T) {
			f := newChainFixture(t)
			f.s.SetStrikeReach(func(uuid.UUID, uuid.UUID, *enum.WeaponName) bool { return true })
			a := attackOn(f.chars[1], f.chars[0])
			a.Attack.Grab, a.Attack.Weapon = "targeted", nil
			f.src.face = 8
			if err := f.s.EnqueueActionWithChain(f.players[1], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
				t.Fatal(err)
			}
			ck := f.s.Chain(a.GetID()).Tests[0]
			failBy(t, f, ck)
			tn := mustOpen(t, f.s)
			r := counterChoice(f.chars[0], a.GetID())
			before := f.src.rolls
			for _, invalid := range []string{"", enum.Accuracy.String()} {
				r.GrabResistance = invalid
				if _, err := f.s.AttachReaction(f.players[0], r); err == nil || f.src.rolls != before {
					t.Fatalf("accepted or rolled invalid resistance %q", invalid)
				}
			}
			r.GrabResistance = skill.String()
			if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
				t.Fatal(err)
			}
			f.src.face = 2
			setChainCD(t, f, ck.ID, ck.Outcome.Total)
			res := f.s.ResolveOpenTurn()
			live := tn.ReactionRef(r.GetID())
			g := res.CharacterResults[0].Grab
			if live.ReactionKind != action.ReactRepel || live.StrikeSuspended || g == nil || !g.Contact || g.ResistanceSkill != skill.String() || g.Resistance.Passive {
				t.Fatalf("restored reaction=%s grab=%+v", live.ReactionKind, g)
			}
		})
	}
}

func queueCounterCharge(t *testing.T, f *chainFixture) *action.Action {
	t.Helper()
	q := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[0], q, &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{intp(10)}}); err != nil {
		t.Fatal(err)
	}
	return q
}

func TestCounterattackChoiceChargeInheritsOpening(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	actor := f.chars[0]
	queueCounterCharge(t, f)
	tn := f.s.GetActiveRound().CurrentTurn()
	if _, _, err := f.s.OpenReaction(tn.SeatedFor(actor).GetID()); err != nil {
		t.Fatal(err)
	}
	f.s.TakeChainHappening()
	r := counterChoice(actor, parent.GetID())
	if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
		t.Fatal(err)
	}
	c := f.s.Chain(r.GetID())
	if !tn.IsOpened(r.GetID()) || c == nil || c.HappenedAt == nil || !hasOpenGuard(f, actor) || len(f.s.TakeChainHappening().Writes) != 1 {
		t.Fatalf("charge on inherited opening: %+v", c)
	}
	f.s.ResolveOpenTurn()
	if len(f.s.TakeChainHappening().Writes) != 0 {
		t.Fatal("applied guard twice")
	}
}

func TestCounterattackChoiceChargeCountsTowardsLimit(t *testing.T) {
	for _, inherited := range []bool{false, true} {
		name := "submitted tests"
		if inherited {
			name = "inherited tests"
		}
		t.Run(name, func(t *testing.T) {
			f := newChainFixture(t)
			parent, _, _ := incomingBlow(t, f, true)
			actor := f.chars[0]
			q := queueCounterCharge(t, f)
			r := counterChoice(actor, parent.GetID())
			spec := &matchsession.ChainSpec{Tests: slices.Repeat(f.subjects(enum.Acrobatics), 10)}
			if inherited {
				seated := f.s.GetActiveRound().CurrentTurn().SeatedFor(actor)
				for _, test := range spec.Tests {
					if _, _, _, err := f.s.AddChainTest(seated.GetID(), test, 0, matchsession.ChainTestEdit{}); err != nil {
						t.Fatal(err)
					}
				}
				spec = nil
			}
			before := f.src.rolls
			_, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec)
			if _, speeds := f.s.BarState(actor, action.BarAction); err == nil || !f.s.IsQueued(q.GetID()) || f.src.rolls != before || len(speeds) != 0 {
				t.Fatalf("overflow: err=%v speeds=%v rolls=%d", err, speeds, f.src.rolls-before)
			}
			r.Attack.Weapon = nil
			if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec); err != nil {
				t.Fatalf("incompatible charge took a slot: %v", err)
			}
		})
	}
	t.Run("charge stored while repelling", func(t *testing.T) {
		f := newChainFixture(t)
		parent, ck, _ := incomingBlow(t, f, false)
		queueCounterCharge(t, f)
		r := repelTo(f.chars[0], parent.GetID(), [2]int{5, 6})
		spec := &matchsession.ChainSpec{Tests: slices.Repeat(f.subjects(enum.Acrobatics), 9)}
		if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec); err != nil {
			t.Fatal(err)
		}
		before := f.src.rolls
		if _, _, _, err := f.s.AddChainTest(r.GetID(), spec.Tests[0], 0, matchsession.ChainTestEdit{}); err == nil || f.src.rolls != before {
			t.Fatal("added or rolled the eleventh test")
		}
		setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
		f.s.ResolveOpenTurn()
		c := f.s.Chain(r.GetID())
		if len(c.Tests) != 10 || c.Tests[9].ChargePoints != 10 {
			t.Fatalf("charge did not use the reserved slot: %+v", c.Tests)
		}
	})
}

func TestCounterattackChoiceSuspendedGuardWaitsForReturn(t *testing.T) {
	f := newChainFixture(t)
	parent, _, reach := incomingBlow(t, f, true)
	actor := f.chars[0]
	r := counterChoice(actor, parent.GetID())
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}
	if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
		t.Fatal(err)
	}
	*reach = false
	f.s.ResolveOpenTurn()
	f.s.TakeChainHappening()
	_, _, h, err := f.s.AddChainTest(r.GetID(), spec.Tests[0], 0, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 999}})
	if err != nil {
		t.Fatal(err)
	}
	f.s.ResolveOpenTurn()
	if hasOpenGuard(f, actor) || len(h.Writes) != 0 || len(f.s.TakeChainHappening().Writes) != 0 {
		t.Fatal("new test opened guard while suspended")
	}
	*reach = true
	f.s.ResolveOpenTurn()
	f.s.ResolveOpenTurn()
	if !hasOpenGuard(f, actor) || len(f.s.TakeChainHappening().Writes) != 1 {
		t.Fatal("expected one guard on return")
	}
}

func openCounterattacks(t *testing.T, f *chainFixture, parent *action.Action) (*action.Action, *action.Action) {
	t.Helper()
	a, b := counterChoice(f.chars[0], parent.GetID()), counterChoice(f.npc, parent.GetID())
	for _, r := range []*action.Action{a, b} {
		if _, err := f.s.AttachReaction(f.s.GetCharToPlayer()[r.GetActorID().String()], r); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
			t.Fatal(err)
		}
	}
	return a, b
}

func TestCounterattackDefense(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	actor := parent.GetActorID()
	a, b := counterChoice(f.chars[0], parent.GetID()), counterChoice(f.npc, parent.GetID())
	if _, err := f.s.AttachReaction(f.players[0], a); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AttachReaction(f.master, b); err != nil {
		t.Fatal(err)
	}
	answer := dodgeTo(actor, b.GetID(), action.ReactDefault)
	if _, err := f.s.AttachReaction(f.players[1], answer); err == nil {
		t.Fatal("answer before opening")
	}
	for _, r := range []*action.Action{b, a} {
		if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.AttachReaction(f.players[1], answer); err != nil {
		t.Fatal(err)
	}
	nothing := reactionBy(actor, a.GetID(), action.ReactNothing)
	res, err := f.s.AttachReaction(f.players[1], nothing)
	if err != nil {
		t.Fatal(err)
	}
	first, second := res.Counterattacks[0].Result, res.Counterattacks[1].Result
	if first.ReactionID != answer.GetID() || first.Defense.SkillName == "" || second.ReactionID != nothing.GetID() || second.Defense.SkillName != "" || second.EffectiveDamage <= 0 {
		t.Fatal("different answers were mixed")
	}
}

func TestCounterattackDefenseSettlement(t *testing.T) {
	for _, exit := range []string{"close", "next", "pull", "death", "early death"} {
		t.Run(exit, func(t *testing.T) {
			f := newChainFixture(t)
			parent, _, _ := incomingBlow(t, f, true)
			actor := parent.GetActorID()
			sheet := f.sheets[actor]
			a, b := counterChoice(f.chars[0], parent.GetID()), counterChoice(f.npc, parent.GetID())
			for i, r := range []*action.Action{a, b} {
				// Dano de espada 3 + 3 + 2 = 8. Cada golpe usa uma Defesa e uma Tenacidade.
				r.Attack.Damage.Attempts.Primary = []int{3, 3}
				f.src.face = 3 - i
				if _, err := f.s.AttachReaction(f.s.GetCharToPlayer()[r.GetActorID().String()], r); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := f.s.OpenReaction(b.GetID()); err != nil {
				t.Fatal(err)
			}
			if waiting := f.s.ReactionsAwaitingTheFloor(); len(waiting) != 1 || waiting[0].GetID() != a.GetID() {
				t.Fatalf("waiting %+v", waiting)
			}
			lethalAt := -1
			switch exit {
			case "death":
				setHP(t, sheet, minHP(sheet)+15)
				lethalAt = 1
			case "early death":
				setHP(t, sheet, minHP(sheet)+7)
				lethalAt = 0
			}
			before := currentHP(t, sheet)
			res := f.s.ResolveOpenTurn()
			if len(res.Counterattacks) != 2 || len(res.CharacterResults) > 0 || len(res.DiceShort) > 0 {
				t.Fatalf("preview %+v", res)
			}
			for i, r := range []*action.Action{b, a} {
				c := res.Counterattacks[i]
				cr := c.Result
				if c.ActionID != r.GetID() || c.ActorID != r.GetActorID() || cr.TargetID != actor || cr.EffectiveDamage != 8 || cr.Dodge.SkillName != "" || cr.Defense.Passive || cr.Defense.Total != 4+2*i || cr.Stun == nil || cr.Stun.Roll.Total != 4+2*i || cr.Dies != (i == lethalAt) {
					t.Fatalf("strike %d: %+v, stun %+v hp %d min %d", i, c, cr.Stun, before, minHP(sheet))
				}
			}
			if currentHP(t, sheet) != before {
				t.Fatal("preview charged HP")
			}
			q := mustEnqueue(t, f.s, f.players[2], moveBy(f.chars[2]))
			rolls := f.src.rolls
			var tr *matchsession.TurnTransition
			var err error
			switch exit {
			case "next":
				tr, err = f.s.OpenNextAction()
			case "pull":
				tr, err = f.s.PullAction(q.GetID())
			default:
				tr, err = f.s.CloseOpenTurn()
			}
			if err != nil || len(tr.Damaged) != 1 || tr.Damaged[0].CharacterID != actor || tr.Damaged[0].Delta != -16 || currentHP(t, sheet) != before-16 || f.src.rolls != rolls {
				t.Fatalf("close %v, damage %+v, rolls %d/%d", err, tr.Damaged, rolls, f.src.rolls)
			}
			if lethalAt >= 0 {
				if len(tr.Deaths) != 1 || !f.s.IsDead(actor) || len(tr.StunTests) != 0 {
					t.Fatal("death must happen once before stun")
				}
				return
			}
			if len(tr.StunTests) != 2 || len(tr.Stuns) != 2 || tr.Stuns[1].Effect.Params.Points != 6 {
				t.Fatalf("stuns %+v, tests %+v", tr.Stuns, tr.StunTests)
			}
			for i, r := range []*action.Action{b, a} {
				ck := tr.StunTests[i]
				if ck.Origin.ActionID != r.GetID() || ck.Cause != matchsession.StunCauseHit || ck.Outcome.AutoFailed || ck.Outcome.Total != 4+2*i || !slices.Equal(ck.Attempts.Primary, []int{2 + i, 2 + i}) {
					t.Fatalf("stun %d: %+v", i, ck)
				}
			}
		})
	}
}

func TestCounterattackDefenseReturn(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	actor := parent.GetActorID()
	a, b := counterChoice(f.chars[0], parent.GetID()), counterChoice(f.npc, parent.GetID())
	for i, r := range []*action.Action{a, b} {
		r.Attack.Weapon = nil
		r.Attack.Damage.Attempts.Primary = []int{6, 6, 4}
		f.src.face = 3 + i
		if _, err := f.s.AttachReaction(f.s.GetCharToPlayer()[r.GetActorID().String()], r); err != nil {
			t.Fatal(err)
		}
		seat := f.s.GetActiveRound().CurrentTurn().SeatedForParent(actor, r.GetID())
		ma := action.NewMasterAction()
		ma.ActionID = seat.GetID()
		ma.Conditions = []action.ConditionEdit{{Field: action.FieldDefense, Condition: action.RollCondition{Modifier: 24}}}
		if _, err := f.s.ApplyMasterAction(ma, f.master); err != nil {
			t.Fatal(err)
		}
	}
	n := f.src.rolls
	tr, err := f.s.CloseOpenTurn()
	if err != nil || len(tr.Damaged) != 2 || len(tr.StunTests) != 2 || f.src.rolls != n {
		t.Fatalf("return: %v damage %+v tests %+v", err, tr.Damaged, tr.StunTests)
	}
	for i, r := range []*action.Action{a, b} {
		c := tr.ClosedResolution.Counterattacks[i]
		if c.Return == nil || c.Return.Final != 8 || c.Result.Returned.Defense.Total != 6+2*i || tr.Damaged[i].CharacterID != r.GetActorID() || tr.StunTests[i].Origin.ActionID != r.GetID() || tr.StunTests[i].CharacterID != r.GetActorID() {
			t.Fatalf("return %d: %+v, returned %+v", i, c.Return, c.Result.Returned)
		}
	}
}

func TestCounterattackDefenseValidation(t *testing.T) {
	f := newChainFixture(t)
	parent, ck, reach := incomingBlow(t, f, true)
	actor := parent.GetActorID()
	a, b := openCounterattacks(t, f, parent)
	tn := f.s.GetActiveRound().CurrentTurn()
	q := mustEnqueue(t, f.s, f.players[1], dashBy(actor))
	reject := func(r *action.Action) {
		t.Helper()
		before := f.src.rolls
		_, err := f.s.AttachReaction(f.players[1], r)
		if err == nil || f.src.rolls != before || !f.s.IsQueued(q.GetID()) {
			t.Fatalf("accepted or charged %s against %v: err=%v, rolls=%d/%d", r.ReactionKind, r.ReactToID, err, f.src.rolls, before)
		}
	}
	reject(escapeTo(actor, uuid.New(), 2, 3))
	reject(dodgeTo(actor, a.GetID(), action.ReactDodge))
	reject(dodgeTo(actor, a.GetID(), action.ReactClosedDodge))
	reject(counterChoice(actor, a.GetID()))
	reject(repelTo(actor, a.GetID(), [2]int{8, 8}))
	*reach = false
	reject(escapeTo(actor, a.GetID(), 2, 3))
	seat := tn.SeatedForParent(actor, a.GetID())
	if _, _, err := f.s.OpenReaction(seat.GetID()); err == nil || tn.IsOpened(seat.GetID()) {
		t.Fatal("opened a stale defense")
	}
	*reach = true
	setChainCD(t, f, ck.ID, ck.Outcome.Total)
	reject(escapeTo(actor, a.GetID(), 2, 3))
	setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
	f.s.ResolveOpenTurn()
	d := dodgeTo(actor, a.GetID(), action.ReactDefault)
	if _, err := f.s.AttachReaction(f.players[1], d); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.OpenReaction(d.GetID()); err != nil {
		t.Fatal(err)
	}
	reject(escapeTo(actor, a.GetID(), 2, 3))
	reject(escapeTo(actor, d.GetID(), 2, 3))
	dup := *d
	dup.ReactToID = b.GetID()
	reject(&dup)
	if tn.SeatedForParent(actor, b.GetID()) == nil {
		t.Fatal("invalid answer displaced the wrong seat")
	}
}

func TestCounterattackDefenseResumes(t *testing.T) {
	f := newChainFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	parent, ck, _ := incomingBlow(t, f, true)
	actor := parent.GetActorID()
	a, b := openCounterattacks(t, f, parent)
	d := escapeTo(actor, a.GetID(), 2, 3)
	d.ReactionKind = action.ReactClosedEscape
	d.Move.Category = enum.Shift
	d.Skills = d.ReactionKind.WithRequiredSkills(nil)
	d.Dodge.SkillName = enum.Reflex.String()
	if _, err := f.s.AttachReaction(f.players[1], d); err != nil {
		t.Fatal(err)
	}
	if len(d.Move.Speed.Attempts.Extra) != 1 || len(d.Dodge.Attempts.Extra) != 1 || d.Skills[0].Attempts.IsEmpty() {
		t.Fatalf("missing escape dice: %+v %+v %+v", d.Move.Speed, d.Dodge, d.Skills)
	}
	before := f.src.rolls
	if _, err := f.s.AttachReaction(f.players[1], escapeTo(actor, b.GetID(), 2, 3)); err == nil || f.src.rolls != before {
		t.Fatal("second displacement")
	}
	tn := f.s.GetActiveRound().CurrentTurn()
	seat := tn.SeatedForParent(actor, b.GetID()).GetID()
	for i := 0; i < 2; i++ {
		setChainCD(t, f, ck.ID, ck.Outcome.Total)
		res := f.s.ResolveOpenTurn()
		if len(res.Counterattacks) != 0 || len(f.s.ReactionsAwaitingTheFloor()) != 0 || !tn.ReactionRef(d.GetID()).StrikeSuspended {
			t.Fatal("inactive defense pending")
		}
		if _, _, err := f.s.OpenReaction(d.GetID()); err == nil {
			t.Fatal("opened suspended defense")
		}
		before = f.src.rolls
		setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
		res = f.s.ResolveOpenTurn()
		if len(res.Counterattacks) != 2 || res.Counterattacks[0].Result.ReactionID != d.GetID() || res.Counterattacks[0].Result.Escape == nil || res.Counterattacks[1].Result.ReactionID != seat || f.src.rolls != before {
			t.Fatalf("rolled or lost defense after edit (%d/%d): %+v", before, f.src.rolls, res.Counterattacks)
		}
		if _, speeds := f.s.BarState(actor, action.BarMove); len(speeds) != 1 {
			t.Fatalf("escape charged %v", speeds)
		}
	}
}

func TestCounterattackDefenseBlocked(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	actor := parent.GetActorID()
	changeStatus(f.s, actor, append(f.s.StatusEffectsOf(actor), paralyzedIn(actor, statuseffect.DomainDefense))...)
	a := counterChoice(f.chars[0], parent.GetID())
	if _, err := f.s.AttachReaction(f.players[0], a); err != nil {
		t.Fatal(err)
	}
	_, res, err := f.s.OpenReaction(a.GetID())
	if err != nil || len(res.Counterattacks) != 1 {
		t.Fatalf("counter: %v %+v", err, res)
	}
	cr := res.Counterattacks[0].Result
	if cr.ReactionKind != "nothing" || cr.Defense.SkillName != "" || cr.Dodge.SkillName != "" || cr.EffectiveDamage <= 0 {
		t.Fatalf("blocked: %+v", cr)
	}
	if _, err := f.s.AttachReaction(f.players[1], dodgeTo(actor, a.GetID(), action.ReactDefault)); err == nil {
		t.Fatal("accepted blocked defense")
	}
}

func TestCounterattackDefenseBrokenStrike(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	r := counterChoice(f.chars[0], parent.GetID())
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}
	if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec); err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(r.GetID()).Tests[0]
	setChainCD(t, f, ck.ID, ck.Outcome.Total-3)
	if got := f.s.ResolveOpenTurn().Counterattacks[0].Result.Hit.Total; got != 13 {
		t.Fatalf("hit with bonus: %d", got)
	}
	setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
	_, res, err := f.s.OpenReaction(r.GetID())
	if err != nil || len(res.Counterattacks) != 0 || !hasOpenGuard(f, f.chars[0]) {
		t.Fatalf("broken strike %v %+v", err, res)
	}
	if _, err := f.s.AttachReaction(f.players[1], counterChoice(parent.GetActorID(), r.GetID())); err == nil {
		t.Fatal("nested counterattack")
	}
	tr, err := f.s.CloseOpenTurn()
	if err != nil || len(tr.Damaged) != 0 || len(tr.StunTests) != 0 {
		t.Fatal("broken strike dealt damage")
	}
}

func TestCounterattackDefenseRestoresPerParent(t *testing.T) {
	t.Run("active counterattack", func(t *testing.T) { restoreCounterDefense(t, false) })
	t.Run("converted to repel", func(t *testing.T) { restoreCounterDefense(t, true) })
}

func restoreCounterDefense(t *testing.T, repelling bool) {
	t.Helper()
	f := newChainFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	parent, ck, _ := incomingBlow(t, f, true)
	actor := parent.GetActorID()
	a, b := openCounterattacks(t, f, parent)
	d := reactionBy(actor, b.GetID(), action.ReactEscapeGuard)
	if _, err := f.s.AttachReaction(f.players[1], d); err != nil {
		t.Fatal(err)
	}
	tn := f.s.GetActiveRound().CurrentTurn()
	first := tn.SeatedForParent(actor, a.GetID()).GetID()
	es := f.s.StatusEffectsOf(actor)
	setEffects(f.s, actor, append(es, paralyzedIn(actor, statuseffect.DomainMovement))...)
	_, dropped := f.s.DropRefusedByStatusWithReactions(actor)
	if len(dropped) != 1 || tn.SeatedForParent(actor, b.GetID()) == nil {
		t.Fatal("escape not replaced")
	}
	if repelling {
		// Com a resposta fora do turno, o mestre devolve o ataque à raiz.
		setChainCD(t, f, ck.ID, ck.Outcome.Total)
		f.s.ResolveOpenTurn()
		if tn.ReactionRef(b.GetID()).ReactionKind != action.ReactRepel {
			t.Fatal("parent did not turn into repel")
		}
		changeStatus(f.s, actor)
	} else {
		changeStatus(f.s, actor, es...)
	}
	before := f.src.rolls
	restored, refused := f.s.RestoreSwappedReactions(dropped)
	if len(restored) != 1 || len(refused) != 0 || tn.SeatedForParent(actor, a.GetID()).GetID() != first || tn.ReactionForParent(actor, b.GetID()).GetID() != d.GetID() {
		t.Fatalf("wrong seat restored: %+v", refused)
	}
	if restored[0].Reaction.StrikeSuspended != repelling || tn.ReactionRef(d.GetID()).StrikeSuspended != repelling || (len(f.s.ReactionsAwaitingTheFloor()) == 0) != repelling {
		t.Fatal("the parent must determine whether the escape is active")
	}
	if repelling {
		setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
	}
	res := f.s.ResolveOpenTurn()
	if len(res.Counterattacks) != 2 || res.Counterattacks[1].Result.ReactionID != d.GetID() || res.Counterattacks[1].Result.Escape == nil || tn.ReactionRef(d.GetID()).StrikeSuspended || f.src.rolls != before {
		t.Fatalf("lost or rerolled escape: rolls %d/%d, results %+v", before, f.src.rolls, res.Counterattacks)
	}
	if _, speeds := f.s.BarState(actor, action.BarMove); len(speeds) != 1 {
		t.Fatalf("escape charged %v", speeds)
	}
	if cr := res.Counterattacks[0].Result; cr.Dodge.SkillName != "" || cr.Defense.SkillName == "" || cr.Defense.Passive {
		t.Fatalf("reflex after reactivation: %+v", cr)
	}
}

func TestCounterattackDefenseWaitsForActiveStrike(t *testing.T) {
	for _, resume := range []bool{false, true} {
		f := newChainFixture(t)
		parent, ck, _ := incomingBlow(t, f, true)
		actor := parent.GetActorID()
		r := counterChoice(f.chars[0], parent.GetID())
		if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
			t.Fatal(err)
		}
		other := f.chars[2]
		fire := burning(other, 50, 0)
		setEffects(f.s, other, fire)
		d := reactionBy(actor, r.GetID(), action.ReactDefault)
		spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{fire.ID}}
		if _, _, err := f.s.AttachReactionWithChain(f.players[1], d, spec); err != nil {
			t.Fatal(err)
		}
		own := f.s.Chain(d.GetID()).Tests[0]
		totalTo(t, f, own, 12)
		setChainCD(t, f, ck.ID, ck.Outcome.Total)
		f.s.ResolveOpenTurn()
		want := 50
		if resume {
			setChainCD(t, f, ck.ID, ck.Outcome.Total+10)
			f.s.ResolveOpenTurn()
			want = 38
		}
		tr, err := f.s.CloseOpenTurn()
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := effectByID(f.s, other, fire.ID); !ok || e.Params.Intensity != want || own.AgainstSettled != resume {
			t.Fatalf("resume %v: %+v", resume, e)
		}
		if !resume && len(tr.ClosedResolution.Counterattacks) > 0 {
			t.Fatal("inactive counterattack settled")
		}
	}
}

func TestCounterattackDefenseReturnBeforeDirectDamage(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	actor := parent.GetActorID()
	punch, sword := counterChoice(f.chars[0], parent.GetID()), counterChoice(f.npc, parent.GetID())
	punch.Attack.Weapon = nil
	punch.Attack.Damage.Attempts.Primary = []int{6, 6, 4}
	sword.Attack.Damage.Attempts.Primary = []int{3, 3}
	// O soco devolve 8 ao autor. Depois a espada tira 8 de quem caiu.
	for _, id := range []uuid.UUID{punch.GetActorID(), actor} {
		setHP(t, f.sheets[id], minHP(f.sheets[id])+7)
	}
	if _, err := f.s.AttachReaction(f.master, sword); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AttachReaction(f.players[0], punch); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.OpenReaction(punch.GetID()); err != nil {
		t.Fatal(err)
	}
	seat := f.s.GetActiveRound().CurrentTurn().SeatedForParent(actor, punch.GetID())
	ma := action.NewMasterAction()
	ma.ActionID = seat.GetID()
	ma.Conditions = []action.ConditionEdit{{Field: action.FieldDefense, Condition: action.RollCondition{Modifier: 24}}}
	if _, err := f.s.ApplyMasterAction(ma, f.master); err != nil {
		t.Fatal(err)
	}
	tr, err := f.s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Damaged) != 2 || len(tr.Deaths) != 2 {
		t.Fatalf("damage %+v, deaths %+v", tr.Damaged, tr.Deaths)
	}
	for i, id := range []uuid.UUID{punch.GetActorID(), actor} {
		if tr.Damaged[i].CharacterID != id || tr.Damaged[i].Delta != -8 || tr.Deaths[i].Effect.CharacterID != id {
			t.Fatalf("wrong order at %d: damage %v, death %v, want %v", i, tr.Damaged[i].CharacterID, tr.Deaths[i].Effect.CharacterID, id)
		}
	}
}

// Um golpe que está de pé não tem brecha: o status que recusa o repelir segue a regra comum
// das reações. A fechada dá lugar à padrão e a aberta fica. Suspender tiraria a Defesa.
func TestRepelAgainstStandingBlowFollowsStatusRules(t *testing.T) {
	for name, effect := range map[string]func(uuid.UUID) statuseffect.Effect{
		"open guard": func(id uuid.UUID) statuseffect.Effect {
			return effectOf(id, statuseffect.KindOpenGuard, statuseffect.Params{})
		},
		"paralyzed attack": func(id uuid.UUID) statuseffect.Effect { return paralyzedIn(id, statuseffect.DomainAttack) },
	} {
		for _, opened := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, opened=%t", name, opened), func(t *testing.T) {
				r := newDuelRig(t, enum.Race)
				r.s.SetRollSource(fixedSource{face: 9})
				a := r.enqueue(t, r.py, presetAttack(r.y, [2]int{9, 8}, r.x))
				mustOpen(t, r.s)
				re := repelTo(r.x, a.GetID(), [2]int{9, 9})
				r.attach(t, r.px, re)
				if opened {
					if _, _, err := r.s.OpenReaction(re.GetID()); err != nil {
						t.Fatal(err)
					}
				}
				r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{effect(r.x)})
				_, swapped := r.s.DropRefusedByStatusWithReactions(r.x)
				cr := r.s.ResolveOpenTurn().CharacterResults[0]
				if opened {
					if len(swapped) != 0 || cr.ReactionID != re.GetID() || !cr.Avoided || len(cr.Payouts) != 1 {
						t.Fatalf("a reação aberta não ficou = %+v", cr)
					}
					return
				}
				if len(swapped) != 1 || cr.ReactionKind != string(action.ReactDefault) || cr.Defense.Total == 0 {
					t.Fatalf("a padrão não entrou no lugar = %+v", cr)
				}
				r.s.ReplaceStatusEffects(r.x, nil)
				if back, refused := r.s.RestoreSwappedReactions(swapped); len(back) != 1 || len(refused) != 0 {
					t.Fatalf("desfazer = %v, %v", back, refused)
				}
				cr = r.s.ResolveOpenTurn().CharacterResults[0]
				if cr.ReactionID != re.GetID() || !cr.Avoided || r.liveReaction(t, re.GetID()).StrikeSuspended {
					t.Fatalf("o repelir não voltou = %+v", cr)
				}
			})
		}
	}
}

// O golpe da fila empresta as edições ao repelir, para o caso de ele voltar a ser um
// contra-ataque. Um repelir não tem acerto nem dano, e o histórico não registra esses campos.
func TestRepelRecordsOnlyEditsOfItsOwnRolls(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 6})
	q := r.enqueue(t, r.py, presetAttack(r.y, [2]int{4, 6}, r.x))
	fast := presetAttack(r.x, [2]int{4, 6}, r.y)
	fast.Speed.Context.Condition = &action.RollCondition{Modifier: 9}
	a := r.enqueue(t, r.px, fast)
	for _, field := range []action.ConditionField{action.FieldHit, action.FieldDamage, action.FieldSpeed} {
		if _, err := r.s.ApplyMasterAction(conditionOn(q.GetID(), field, action.RollCondition{Modifier: 1}), uuid.New()); err != nil {
			t.Fatal(err)
		}
	}
	tn := mustOpen(t, r.s)
	re := repelWith(r.y, a.GetID(), [2]int{5, 5}, q.Attack.Weapon)
	r.attach(t, r.py, re)
	if !slices.Contains(r.liveReaction(t, re.GetID()).ConsumedActionIDs, q.GetID()) {
		t.Fatal("o repelir não consumiu o golpe da fila")
	}
	peeked, taken := r.s.PeekOverridesFor(tn), r.s.TakeOverridesFor(tn)
	for _, got := range [][]match.OverriddenValue{peeked, taken} {
		if len(got) != 1 || got[0].Field != "speed.condition" {
			t.Fatalf("edições gravadas = %+v", got)
		}
	}
}

// O repelir aberto fica como está sob um status posterior. Se o mestre derruba o golpe e desfaz
// a edição, ele volta a valer: o desfecho não depende do caminho.
func TestOpenedRepelReturnsWithTheBlow(t *testing.T) {
	for _, tc := range []struct {
		name            string
		replace, repeat bool
	}{
		{"opened once", false, false},
		{"replaces opened default", true, false},
		{"opened again while paralyzed", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			parent, ck, _ := incomingBlow(t, f, false)
			low, actor := ck.Outcome.Total, f.chars[0]
			setChainCD(t, f, ck.ID, low)
			if _, err := f.s.ApplyMasterAction(conditionOn(parent.GetID(), action.FieldHit, action.RollCondition{Modifier: 7}), f.master); err != nil {
				t.Fatal(err)
			}
			seat := f.s.ResolveOpenTurn().CharacterResults[0]
			if seat.Hit.Total != 17 || seat.Dodge.Total != 11 || seat.EffectiveDamage != 12 {
				t.Fatalf("default: hit %d, reflex %d, damage %d", seat.Hit.Total, seat.Dodge.Total, seat.EffectiveDamage)
			}
			open := func(id uuid.UUID) {
				t.Helper()
				if _, _, err := f.s.OpenReaction(id); err != nil {
					t.Fatal(err)
				}
			}
			if tc.replace {
				open(seat.ReactionID)
			}
			re := repelTo(actor, parent.GetID(), [2]int{9, 9})
			if _, err := f.s.AttachReaction(f.players[0], re); err != nil {
				t.Fatal(err)
			}
			if !tc.replace {
				open(re.GetID())
			}
			rolls := f.src.rolls
			changeStatus(f.s, actor, paralyzedIn(actor, statuseffect.DomainAttack))
			if tc.repeat {
				open(re.GetID())
			}
			assertRepel := func(stage string, res *service.TurnResolution) {
				t.Helper()
				if len(res.CharacterResults) != 2 {
					t.Fatalf("%s: got %d targets, want 2", stage, len(res.CharacterResults))
				}
				cr, next := res.CharacterResults[0], res.CharacterResults[1]
				if cr.ReactionID != re.GetID() || !cr.ReactionOpened || cr.ReactionKind != string(action.ReactRepel) ||
					cr.Hit.Total != 17 || cr.ReactionTotal != 18 || !cr.Avoided || cr.EffectiveDamage != 0 {
					t.Errorf("%s: %s (opened=%t), hit %d vs %d, avoided %t, damage %d",
						stage, cr.ReactionKind, cr.ReactionOpened, cr.Hit.Total, cr.ReactionTotal, cr.Avoided, cr.EffectiveDamage)
				}
				if !next.AttackStopped || next.EffectiveDamage != 0 {
					t.Errorf("%s: second target stopped=%t, damage %d", stage, next.AttackStopped, next.EffectiveDamage)
				}
			}
			assertRepel("before edit", f.s.ResolveOpenTurn())
			setChainCD(t, f, ck.ID, low+10)
			f.s.ResolveOpenTurn()
			if !parent.Chain.Skipped {
				t.Fatal("attack still standing")
			}
			setChainCD(t, f, ck.ID, low)
			assertRepel("after restoring difficulty", f.s.ResolveOpenTurn())
			tr, err := f.s.CloseOpenTurn()
			if err != nil {
				t.Fatal(err)
			}
			assertRepel("settled", tr.ClosedResolution)
			if len(tr.Damaged) != 0 || f.src.rolls != rolls {
				t.Fatalf("damage %+v, new rolls %d", tr.Damaged, f.src.rolls-rolls)
			}
		})
	}
}

// Só o status posterior à abertura é ignorado. Abrir um golpe que o status já impedia não o libera.
func TestOpeningBlockedStrikeDoesNotFreeTheRepel(t *testing.T) {
	for _, openFirst := range []bool{false, true} {
		f := newChainFixture(t)
		parent, ck, _ := incomingBlow(t, f, false)
		low, actor := ck.Outcome.Total, f.chars[0]
		re := repelTo(actor, parent.GetID(), [2]int{9, 9})
		if _, err := f.s.AttachReaction(f.players[0], re); err != nil {
			t.Fatal(err)
		}
		setChainCD(t, f, ck.ID, low+10)
		f.s.ResolveOpenTurn()
		open := func() {
			if _, _, err := f.s.OpenReaction(re.GetID()); err != nil {
				t.Fatal(err)
			}
		}
		if openFirst {
			open()
		}
		changeStatus(f.s, actor, paralyzedIn(actor, statuseffect.DomainAttack))
		if !openFirst {
			open()
		}
		setChainCD(t, f, ck.ID, low)
		if cr := f.s.ResolveOpenTurn().CharacterResults[0]; (cr.ReactionKind == string(action.ReactRepel)) != openFirst {
			t.Errorf("aberto antes do status = %t: reação %s", openFirst, cr.ReactionKind)
		}
		if openFirst {
			continue
		}

		// Reabrir sem o bloqueio também não muda o que valia na primeira abertura.
		setChainCD(t, f, ck.ID, low+10)
		changeStatus(f.s, actor)
		open()
		changeStatus(f.s, actor, paralyzedIn(actor, statuseffect.DomainAttack))
		setChainCD(t, f, ck.ID, low)
		if cr := f.s.ResolveOpenTurn().CharacterResults[0]; cr.ReactionKind != string(action.ReactDefault) {
			t.Errorf("reopened without the block: got %s, want default", cr.ReactionKind)
		}
	}
}

// O contra-ataque perdeu a causa e um status impede o repelir: o golpe do atacante aconteceu, e o
// alvo o recebe na reação padrão, com o que já pagou. A configuração espera por uma volta.
func TestStrikeWithoutAnswerFallsToDefault(t *testing.T) {
	for _, tc := range []struct {
		name            string
		opened, block   bool
		kind            action.ReactionKind
		defends, reflex bool
	}{
		{"closed", false, false, action.ReactDefault, true, true},
		{"opened", true, false, action.ReactDefault, true, true},
		{"cannot react", false, true, action.ReactNothing, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			parent, ck, _ := incomingBlow(t, f, true)
			low, actor := ck.Outcome.Total, f.chars[0]
			// Acima do reflexo passivo, para a Defesa também entrar.
			if _, err := f.s.ApplyMasterAction(conditionOn(parent.GetID(), action.FieldHit, action.RollCondition{Modifier: 5}), f.master); err != nil {
				t.Fatal(err)
			}
			r := counterChoice(actor, parent.GetID())
			if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
				t.Fatal(err)
			}
			effect := paralyzedIn(actor, statuseffect.DomainAttack)
			if tc.block {
				effect = effectOf(actor, statuseffect.KindUnconscious, statuseffect.Params{})
			}
			changeStatus(f.s, actor, effect)
			f.s.ResolveOpenTurn()
			if tc.opened {
				if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
					t.Fatal(err)
				}
			}
			_, paid := f.s.BarState(actor, action.BarAction)
			setChainCD(t, f, ck.ID, low)
			cr := f.s.ResolveOpenTurn().CharacterResults[0]
			live := f.s.GetActiveRound().CurrentTurn().ReactionRef(r.GetID())
			if live.StrikeSuspended || cr.ReactionID != r.GetID() || cr.ReactionKind != string(tc.kind) ||
				(cr.Defense.SkillName != "") != tc.defends || (cr.Dodge.SkillName != "") != tc.reflex {
				t.Fatalf("resposta = %+v", cr)
			}
			if live.Attack != nil || live.Repel != nil || len(live.TargetID) != 0 {
				t.Fatalf("sobrou golpe na padrão = %+v", live)
			}
			// Terceiros nunca recebem a rolagem da velocidade que veio da fila.
			if seen := service.ProjectAction(*live, service.Viewer{}, true); len(seen.Speed.Attempts.Primary) != 0 || seen.Speed.SkillValue != 0 {
				t.Fatalf("velocidade privada = %+v", seen.Speed)
			}
			if _, after := f.s.BarState(actor, action.BarAction); len(paid) != 1 || !slices.Equal(after, paid) {
				t.Fatalf("custo = %v, antes %v", after, paid)
			}
			before := f.src.rolls
			setChainCD(t, f, ck.ID, low+10)
			changeStatus(f.s, actor)
			res := f.s.ResolveOpenTurn()
			if live.ReactionKind != action.ReactCounterattack || live.Dodge != nil || len(res.Counterattacks) != 1 || f.src.rolls != before {
				t.Fatalf("o contra-ataque não voltou = %+v", live)
			}
			setChainCD(t, f, ck.ID, low)
			if f.s.ResolveOpenTurn(); live.ReactionKind != action.ReactRepel || live.Dodge != nil {
				t.Fatalf("o repelir não voltou = %+v", live)
			}
		})
	}
}

// A defesa que o motor pôs diante de um contra-ataque que não aconteceu não vai ao histórico.
func TestCloseDropsIdleDefaultDefense(t *testing.T) {
	for _, sent := range []bool{false, true} {
		f := newChainFixture(t)
		parent, ck, _ := incomingBlow(t, f, true)
		attacker := parent.GetActorID()
		a, _ := openCounterattacks(t, f, parent)
		tn := f.s.GetActiveRound().CurrentTurn()
		if sent {
			if _, err := f.s.AttachReaction(f.players[1], reactionBy(attacker, a.GetID(), action.ReactDefault)); err != nil {
				t.Fatal(err)
			}
		}
		setChainCD(t, f, ck.ID, ck.Outcome.Total)
		if f.s.ResolveOpenTurn(); tn.ReactionForParent(attacker, a.GetID()) == nil {
			t.Fatal("a defesa precisa esperar enquanto o turno está aberto")
		}
		if _, err := f.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		left := 0
		for _, r := range tn.GetReactions() {
			if r.GetActorID() == attacker {
				left++
			}
		}
		if want := map[bool]int{false: 0, true: 1}[sent]; left != want {
			t.Errorf("enviada = %t: %d defesas do atacante, esperadas %d", sent, left, want)
		}
	}
}

// As edições gravadas são só as do que a resposta é agora: a da Defesa padrão não acompanha o
// golpe que voltou, e a da velocidade fica, porque ela já foi paga.
func TestDefaultFallbackKeepsOnlyItsOwnEdits(t *testing.T) {
	f := newChainFixture(t)
	parent, ck, _ := incomingBlow(t, f, true)
	low, actor := ck.Outcome.Total, f.chars[0]
	r := counterChoice(actor, parent.GetID())
	if _, err := f.s.AttachReaction(f.players[0], r); err != nil {
		t.Fatal(err)
	}
	edit := func(field action.ConditionField, by int) {
		t.Helper()
		if _, err := f.s.ApplyMasterAction(conditionOn(r.GetID(), field, action.RollCondition{Modifier: by}), f.master); err != nil {
			t.Fatal(err)
		}
	}
	fields := func() []string {
		var out []string
		for _, o := range f.s.PeekOverridesFor(f.s.GetActiveRound().CurrentTurn()) {
			out = append(out, o.Field)
		}
		slices.Sort(out)
		return out
	}
	edit(action.FieldSpeed, 3)
	changeStatus(f.s, actor, paralyzedIn(actor, statuseffect.DomainAttack))
	setChainCD(t, f, ck.ID, low)
	f.s.ResolveOpenTurn()
	edit(action.FieldDefense, 7)
	want := f.s.ResolveOpenTurn().CharacterResults[0].Defense.Total
	if got := fields(); !slices.Equal(got, []string{"defense.condition", "speed.condition"}) {
		t.Errorf("na padrão = %v", got)
	}
	setChainCD(t, f, ck.ID, low+10)
	changeStatus(f.s, actor)
	f.s.ResolveOpenTurn()
	if got := fields(); !slices.Equal(got, []string{"speed.condition"}) {
		t.Errorf("de volta ao golpe = %v", got)
	}
	changeStatus(f.s, actor, paralyzedIn(actor, statuseffect.DomainAttack))
	setChainCD(t, f, ck.ID, low)
	if got := f.s.ResolveOpenTurn().CharacterResults[0].Defense.Total; got != want {
		t.Errorf("a edição da Defesa se perdeu: %d, esperada %d", got, want)
	}
}
