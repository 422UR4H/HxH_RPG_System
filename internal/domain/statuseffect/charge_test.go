package statuseffect_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

func TestChargeHP_SpecTable(t *testing.T) {
	// Spec §10.1: intensidade 9, 9, 14 e, tratado 14 → 8, 8. Vida 0, 1, 2, 1; reserva 9, 8, 2, 0.
	e := se.Effect{Kind: se.KindBleeding}
	steps := []struct {
		intensity, wantHP, wantReserve int
	}{
		{9, 0, 9},
		{9, 1, 8},
		{14, 2, 2},
		{8, 1, 0},
	}
	for i, st := range steps {
		e.Params.Intensity = st.intensity
		hp, next := se.ChargeHP(e)
		if hp != st.wantHP || next.Params.Reserve != st.wantReserve || next.Params.Intensity != st.intensity {
			t.Fatalf("step %d: hp=%d reserve=%d intensity=%d, want hp=%d reserve=%d",
				i, hp, next.Params.Reserve, next.Params.Intensity, st.wantHP, st.wantReserve)
		}
		e = next
	}
}

func TestChargeHP_DoesNotMutateAndSkipsOtherKinds(t *testing.T) {
	e := se.Effect{Kind: se.KindPoisoned, Params: se.Params{Intensity: 25, Reserve: 7}}
	hp, next := se.ChargeHP(e)
	if hp != 3 || next.Params.Reserve != 2 || e.Params.Reserve != 7 {
		t.Fatalf("hp=%d next.reserve=%d e.reserve=%d", hp, next.Params.Reserve, e.Params.Reserve)
	}
	frz := se.Effect{Kind: se.KindFreezing, Params: se.Params{Intensity: 30}}
	if hp, next := se.ChargeHP(frz); hp != 0 || next.Params.Reserve != 0 {
		t.Fatalf("freezing charged: hp=%d reserve=%d", hp, next.Params.Reserve)
	}
}

func TestLastDiscount(t *testing.T) {
	tests := []struct{ reserve, want int }{{0, 0}, {4, 0}, {5, 1}, {9, 1}}
	for _, tt := range tests {
		if got := se.LastDiscount(tt.reserve); got != tt.want {
			t.Errorf("LastDiscount(%d)=%d, want %d", tt.reserve, got, tt.want)
		}
	}
}

func TestDiscount(t *testing.T) {
	tests := []struct {
		name                  string
		intensity, reserve    int
		total                 int
		wantIntensity, wantHP int
		wantGone              bool
	}{
		{name: "burning 30 treated with 18 stays at 12", intensity: 30, reserve: 6, total: 18, wantIntensity: 12},
		{name: "zeroed with reserve 5 takes the last discount", intensity: 8, reserve: 5, total: 8, wantGone: true, wantHP: 1},
		{name: "below zero with reserve 4 takes nothing", intensity: 8, reserve: 4, total: 20, wantGone: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := se.Effect{Kind: se.KindBurning, Params: se.Params{Intensity: tt.intensity, Reserve: tt.reserve}}
			next, gone, hp := se.Discount(e, tt.total)
			if gone != tt.wantGone || hp != tt.wantHP || next.Params.Intensity != tt.wantIntensity {
				t.Fatalf("gone=%v hp=%d intensity=%d", gone, hp, next.Params.Intensity)
			}
			if e.Params.Intensity != tt.intensity {
				t.Fatalf("input mutated")
			}
		})
	}
}

func TestRecover(t *testing.T) {
	tests := []struct {
		name                     string
		points, total            int
		wantPoints, wantLeftover int
		wantGone                 bool
	}{
		{name: "8 points with 10 leaves, 2 over", points: 8, total: 10, wantGone: true, wantLeftover: 2},
		{name: "exactly zero leaves with no leftover", points: 8, total: 8, wantGone: true},
		{name: "partial recovery", points: 8, total: 3, wantPoints: 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := se.Effect{Kind: se.KindStunned, Params: se.Params{Points: tt.points}}
			next, gone, left := se.Recover(e, tt.total)
			if gone != tt.wantGone || left != tt.wantLeftover || next.Params.Points != tt.wantPoints {
				t.Fatalf("gone=%v leftover=%d points=%d", gone, left, next.Params.Points)
			}
		})
	}
}

func TestRecoveryOf(t *testing.T) {
	tenacity := se.TestRef{Skill: enum.Tenacity}
	tests := []struct {
		name     string
		e        se.Effect
		want     se.TestRef
		wantRuns bool
	}{
		{"stunned with points", se.Effect{Kind: se.KindStunned, Params: se.Params{Points: 5}}, tenacity, true},
		{"stunned without points", se.Effect{Kind: se.KindStunned}, tenacity, false},
		{"paralyzed", se.Effect{Kind: se.KindParalyzed, Params: se.Params{Domains: se.AllDomains(), Points: 2}}, tenacity, true},
		{"stupefied rolls resilience", se.Effect{Kind: se.KindStupefied, Params: se.Params{Points: 2}}, se.TestRef{Attribute: enum.Resilience}, true},
		{"sense on recovery rolls the chosen test", se.Effect{Kind: se.KindSense, Sense: se.SenseVision, Params: se.Params{
			Level: se.SenseImpaired, Disadvantage: 1, Exit: se.ExitRecovery, Points: 4, RecoveryTest: se.TestRef{Attribute: enum.Resistance}}},
			se.TestRef{Attribute: enum.Resistance}, true},
		{"weakened on cause has no recovery", se.Effect{Kind: se.KindWeakened, Aptitude: se.AptitudeMental, Params: se.Params{
			Disadvantage: 1, Exit: se.ExitCause}}, se.TestRef{}, false},
		{"stored weakened without exit reads as cause", se.Effect{Kind: se.KindWeakened, Aptitude: se.AptitudeMental, Params: se.Params{
			Disadvantage: 1}}, se.TestRef{}, false},
		{"unconscious has no recovery", se.Effect{Kind: se.KindUnconscious}, se.TestRef{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, runs := se.RecoveryOf(tt.e)
			if got != tt.want || runs != tt.wantRuns {
				t.Fatalf("got %+v %v, want %+v %v", got, runs, tt.want, tt.wantRuns)
			}
		})
	}
}

func TestLosesHP(t *testing.T) {
	all := []se.Kind{
		se.KindParalyzed, se.KindStupefied, se.KindStunned, se.KindUnconscious, se.KindRestrained,
		se.KindInjured, se.KindSlowed, se.KindSense, se.KindWeakened,
		se.KindBleeding, se.KindBurning, se.KindFreezing, se.KindPoisoned,
		se.KindAsphyxiating, se.KindProne, se.KindAirborne, se.KindOpenGuard,
		se.KindCompelled, se.KindControlled, se.KindHidden, se.KindDead,
	}
	for _, k := range all {
		want := k == se.KindBleeding || k == se.KindBurning || k == se.KindPoisoned
		if got := se.LosesHP(k); got != want {
			t.Errorf("LosesHP(%s)=%v, want %v", k, got, want)
		}
	}
}
