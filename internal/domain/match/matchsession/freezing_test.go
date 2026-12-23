package matchsession_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

func TestFreezingCharge(t *testing.T) {
	f := newChargeFixture(t)
	cold := effectOf(f.a, se.KindFreezing, se.Params{Intensity: 5, Cold: se.ColdState{Mode: "cold"}})
	f.s.ReplaceStatusEffects(f.a, []se.Effect{cold})
	f.s.SetRollSource(&scriptedFaces{faces: []int{5, 5, 1}})
	hp := currentHP(t, f.sheetA)
	p := f.s.SimulateCharge(storyStart.Add(sec(35*30)), matchsession.ChargeClock, false)
	if p.LosesHP() || len(p.Tests()) != 6 {
		t.Fatalf("cold lost HP=%v, checks=%d", p.LosesHP(), len(p.Tests()))
	}
	want := []string{string(enum.Tenacity), string(enum.Tenacity), string(enum.Energy), string(enum.Resilience), string(enum.WillPower), string(enum.Vitality)}
	for i, c := range p.Tests() {
		if c.Subject.Name() != want[i] || c.NoDifficulty || c.Difficulty.Value != i+1 || c.Passed() != (i == 0) || c.Origin.TickID != p.ID || c.Against == nil || *c.Against != cold.ID {
			t.Errorf("check %d = %+v, outcome %+v", i, c, c.Outcome)
		}
	}
	res := mustApply(t, f.s, p)
	if len(res.Writes) != 42 || f.s.IsDead(f.a) {
		t.Fatalf("writes=%d, dead=%v", len(res.Writes), f.s.IsDead(f.a))
	}
	p = f.s.SimulateCharge(storyStart.Add(sec(2000)), matchsession.ChargeRealTime, true)
	if len(p.Dying()) != 1 || p.To != storyStart.Add(sec(1079)) {
		t.Fatalf("stop at %v for %v", p.To, p.Dying())
	}
	mustApply(t, f.s, p)
	p = f.s.SimulateCharge(storyStart.Add(sec(2000)), matchsession.ChargeClock, false)
	if len(p.Tests()) != 0 || len(p.Preview()) != 1 || !p.Preview()[0].Dies {
		t.Fatal("missing cold death preview")
	}
	res = mustApply(t, f.s, p)
	if !f.s.IsDead(f.a) || currentHP(t, f.sheetA) != hp || len(res.Deaths) != 1 || !chargeOf(t, res, f.a).DiedAt.Equal(storyStart.Add(18*time.Minute)) || len(f.s.RefundPreview(storyStart)) != 0 {
		t.Fatal("cold death must leave HP intact and survive rewind")
	}
}

func TestFreezingWarmed(t *testing.T) {
	f := newChargeFixture(t)
	cold := effectOf(f.a, se.KindFreezing, se.Params{Cold: se.ColdState{Mode: "warmed", Bar: 30, Step: 5, UnconsciousRises: 28}})
	es, _ := matchsession.ColdChildren([]se.Effect{cold}, cold, 0, 5, storyStart)
	f.s.ReplaceStatusEffects(f.a, es)
	for _, tc := range []struct{ minutes, bar, step, count int }{{16, 26, 5, 28}, {20, 25, 4, 0}, {100, 5, 0, 0}, {120, 0, 0, 0}} {
		res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(time.Duration(tc.minutes)*time.Minute), matchsession.ChargeClock, false))
		if res == nil || len(res.Tests) != 0 {
			t.Fatalf("warming at %d minutes should not roll", tc.minutes)
		}
		e, ok := effectByID(f.s, f.a, cold.ID)
		state := e.Params.Cold
		if ok != (tc.bar > 0) || state.Bar != tc.bar || state.Step != tc.step || state.UnconsciousRises != tc.count {
			t.Fatalf("%d minutes: %+v", tc.minutes, state)
		}
		es = f.s.StatusEffectsOf(f.a)
		if slices.ContainsFunc(es, func(e se.Effect) bool { return e.Kind == se.KindUnconscious }) != (tc.step == 5) {
			t.Fatal("unexpected unconscious state")
		}
	}
	if len(es) != 1 || es[0].Kind != se.KindProne {
		t.Fatalf("only prone should remain: %+v", es)
	}
}

func TestFreezingPreservesOtherCauses(t *testing.T) {
	f := newChargeFixture(t)
	cold := effectOf(f.a, se.KindFreezing, se.Params{Cold: se.ColdState{Mode: "treated", Bar: 1, Step: 5}})
	tact := effectOf(f.a, se.KindSense, se.Params{Level: se.SenseImpaired, Faces: []se.TouchFace{se.FaceBalance}, Penalty: 3, Disadvantage: 2, Exit: se.ExitTreatment})
	tact.Sense = se.SenseTact
	external := []se.Effect{tact, effectOf(f.a, se.KindSlowed, se.Params{Disadvantage: 4}), kindOnly(f.a, se.KindUnconscious)}
	es, _ := matchsession.ColdChildren(append(external, cold), cold, 0, 5, storyStart)
	f.s.ReplaceStatusEffects(f.a, es)
	if len(es) != 7 || !slices.Contains(es[0].Params.Faces, se.FaceTouch) {
		t.Fatalf("missing contribution or duplicate: %+v", es)
	}
	mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(120)), matchsession.ChargeClock, false))
	es = f.s.StatusEffectsOf(f.a)
	if len(es) != 3 {
		t.Fatalf("external effects = %+v", es)
	}
	for i, e := range es {
		if e.ID != external[i].ID || !reflect.DeepEqual(e.Params, external[i].Params) {
			t.Errorf("external effect changed: %+v", e)
		}
	}
}

func TestFreezingJumpAndRounds(t *testing.T) {
	type result struct {
		name      string
		cd, total int
	}
	run := func(step int) []result {
		f := newChargeFixture(t)
		cold := effectOf(f.a, se.KindFreezing, se.Params{Intensity: 5, Cold: se.ColdState{Mode: "cold", Bar: 50}})
		f.s.ReplaceStatusEffects(f.a, []se.Effect{cold})
		var out []result
		for n := step; n <= 150; n += step {
			p := f.s.SimulateCharge(storyStart.Add(sec(n)), matchsession.ChargeRound, false)
			res := mustApply(t, f.s, p)
			if res == nil || len(res.Writes) == 0 || res.Writes[0].Event == nil {
				t.Fatalf("missing progress at %d", n)
			}
			for _, ck := range res.Tests {
				out = append(out, result{ck.Subject.Name(), ck.Difficulty.Value, ck.Outcome.Total})
			}
			if n == 60 {
				es := f.s.StatusEffectsOf(f.a)
				if se.RollEffectOf(es, se.Test{Attribute: enum.Agility}).Bias != -2 {
					t.Fatal("slow and weakened must stack")
				}
				for _, e := range es {
					if e.Kind == se.KindSense && (!slices.Equal(e.Params.Faces, []se.TouchFace{se.FaceTouch}) || e.Sense != se.SenseTact) {
						t.Fatalf("touch only: %+v", e)
					}
				}
			}
		}
		return out
	}
	if jump, rounds := run(150), run(1); len(jump) != 5 || !slices.Equal(jump, rounds) {
		t.Fatalf("jump=%v rounds=%v", jump, rounds)
	}
}

func TestFreezingMixedRefund(t *testing.T) {
	f := newChargeFixture(t)
	cold := effectOf(f.a, se.KindFreezing, se.Params{Intensity: 5, Cold: se.ColdState{Mode: "cold", Bar: 40, Step: 5, UnconsciousRises: 29, Elapsed: 29}})
	f.s.ReplaceStatusEffects(f.a, []se.Effect{cold, bleedingOf(f.a, 10, 0)})
	hp := currentHP(t, f.sheetA)
	res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(1)), matchsession.ChargeRound, false))
	if !chargeOf(t, res, f.a).ColdDeath || currentHP(t, f.sheetA) != hp-1 {
		t.Fatal("expected mixed death")
	}
	refund, err := f.s.Refund(storyStart, time.Now())
	if err != nil || refund == nil || len(refund.Revived) > 0 || !f.s.IsDead(f.a) || currentHP(t, f.sheetA) != hp {
		t.Fatalf("refund=%+v, err=%v", refund, err)
	}
}

func TestFreezingTouchSurvivesBalanceRecovery(t *testing.T) {
	f := newChargeFixture(t)
	cold := effectOf(f.a, se.KindFreezing, se.Params{Intensity: 5, Cold: se.ColdState{Mode: "cold", Bar: 1, Step: 1}})
	tact := effectOf(f.a, se.KindSense, se.Params{Level: se.SenseImpaired, Faces: []se.TouchFace{se.FaceBalance}, Disadvantage: 2, Exit: se.ExitRecovery, Points: 1, RecoveryTest: se.TestRef{Skill: enum.Tenacity}})
	tact.Sense = se.SenseTact
	es, _ := matchsession.ColdChildren([]se.Effect{cold, tact}, cold, 0, 1, storyStart)
	f.s.ReplaceStatusEffects(f.a, es)
	res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(1)), matchsession.ChargeRound, false))
	if len(res.Tests) != 1 || res.Tests[0].Outcome.Total < 1 {
		t.Fatal("expected successful recovery")
	}
	e, ok := effectByID(f.s, f.a, tact.ID)
	if !ok || !slices.Equal(e.Params.Faces, []se.TouchFace{se.FaceTouch}) || e.Params.Disadvantage != 1 || e.Params.ColdTouch || e.Params.ColdSource != cold.ID || e.Params.Exit != se.ExitCause {
		t.Fatalf("remaining cold effect = %+v", e)
	}
}

func TestFreezingJumpRetainsPartialIntervals(t *testing.T) {
	f := newChargeFixture(t)
	a := effectOf(f.a, se.KindFreezing, se.Params{Cold: se.ColdState{Mode: "cold", IntervalSeconds: 17}})
	b := effectOf(f.b, se.KindFreezing, se.Params{Intensity: 1, Cold: se.ColdState{Mode: "cold", Elapsed: 570}})
	f.s.ReplaceStatusEffects(f.a, []se.Effect{a})
	f.s.ReplaceStatusEffects(f.b, []se.Effect{b})
	res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(38)), matchsession.ChargeClock, false))
	if len(res.Tests) != 3 || res.Tests[0].CharacterID != f.a || res.Tests[1].CharacterID != f.b || res.Tests[2].CharacterID != f.a {
		t.Fatalf("expected tests at 17, 30 and 34 s: %+v", res.Tests)
	}
	var points []int
	for _, w := range res.Writes {
		if w.Effect.ID == a.ID {
			if w.Event == nil {
				t.Fatal("cold progress must have an event")
			}
			points = append(points, w.Effect.Params.Cold.Bar)
		}
	}
	if !slices.Equal(points, []int{1, 2, 2}) {
		t.Fatalf("points and remainder = %v", points)
	}
	x, _ := effectByID(f.s, f.a, a.ID)
	y, _ := effectByID(f.s, f.b, b.ID)
	if x.Params.Cold.Elapsed != 4 || y.Params.Cold.Elapsed != 8 {
		t.Fatalf("remainders: %v %v", x.Params.Cold, y.Params.Cold)
	}
}

func TestFreezingTactTransitionOrder(t *testing.T) {
	for _, tc := range []struct {
		name        string
		points      int
		warming     bool
		first, last se.Change
	}{
		{"balance recovers before touch is applied", 1, false, se.ChangeRemoved, se.ChangeApplied},
		{"balance improves before touch is added", 100, false, se.ChangeEdited, se.ChangeEdited},
		{"balance recovers before touch leaves", 1, true, se.ChangeEdited, se.ChangeRemoved},
		{"balance improves before touch leaves", 100, true, se.ChangeEdited, se.ChangeEdited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChargeFixture(t)
			cold := effectOf(f.a, se.KindFreezing, se.Params{Intensity: 5, Cold: se.ColdState{Mode: "cold", Bar: 50, Elapsed: 29}})
			tact := effectOf(f.a, se.KindSense, se.Params{Level: se.SenseImpaired, Faces: []se.TouchFace{se.FaceBalance}, Disadvantage: 2, Exit: se.ExitRecovery, Points: tc.points, RecoveryTest: se.TestRef{Skill: enum.Tenacity}})
			tact.Sense = se.SenseTact
			es := []se.Effect{cold, tact}
			if tc.warming {
				cold.Params = se.Params{Cold: se.ColdState{Mode: "warmed", Elapsed: 239, Bar: 1, Step: 1}}
				es, _ = matchsession.ColdChildren([]se.Effect{cold, tact}, cold, 0, 1, storyStart)
			}
			f.s.ReplaceStatusEffects(f.a, es)
			res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(1)), matchsession.ChargeClock, false))
			var changes []se.Change
			for _, w := range res.Writes {
				changes = append(changes, w.Event.Change)
			}
			if len(res.Writes) != 4 || res.Writes[0].Effect.ID != tact.ID || changes[0] != tc.first || res.Writes[1].Effect.ID != cold.ID || res.Writes[1].Delete != tc.warming || res.Writes[2].Effect.Kind != se.KindSlowed || changes[3] != tc.last || res.Writes[3].Effect.Sense != se.SenseTact {
				t.Fatalf("expected recovery, cold, slow and touch in order, got %v", changes)
			}
			before, after := res.Writes[0].Effect, res.Writes[3].Effect
			if before.Params.Points >= tc.points || slices.Contains(before.Params.Faces, se.FaceTouch) != tc.warming {
				t.Fatalf("invalid recovery snapshot %+v", before.Params)
			}
			if (before.ID != after.ID) != (tc.first == se.ChangeRemoved) || after.Params.Points != before.Params.Points {
				t.Fatalf("unexpected touch transition %+v", after)
			}
		})
	}
}
