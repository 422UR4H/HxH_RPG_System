package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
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
	for _, tc := range []struct {
		name     string
		points   int
		viaRepel bool
	}{
		{"passive charge", 36, false}, {"rolled charge", 50, false}, {"passive via repel", 36, true}, {"rolled via repel", 50, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCharge46Fixture(t)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			parent, ck, reach := incomingBlow(t, f, !tc.viaRepel)
			actor, id := f.chars[0], parent.GetID()
			q := attackOn(actor, f.chars[1])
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
			if config == nil || config.Weapon == nil || *config.Weapon != enum.Sword || config.ChargePoints != tc.points || config.HitSkill != enum.Accuracy.String() {
				t.Fatalf("missing prepared config %+v", config)
			}
			f.src.face = 4
			r := counterChoice(actor, id)
			if tc.viaRepel {
				r = repelTo(actor, id, [2]int{5, 6})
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
			if config := f.s.PreparedStrike(actor, id); config == nil || config.ChargePoints != tc.points || config.Weapon == nil || *config.Weapon != enum.Sword {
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
