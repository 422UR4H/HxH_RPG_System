package skilltestwire_test

import (
	"encoding/json"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// rolledCheck é um teste rolado com margem 5, que chegou com bônus 3 e derrubou a corrente.
func rolledCheck(display skilltest.DisplayMode) *skilltest.Check {
	return &skilltest.Check{
		ID: uuid.New(), CharacterID: uuid.New(), State: skilltest.StateRolled,
		Difficulty: skilltest.Difficulty{Value: 10},
		Outcome:    &service.RollOutcome{Total: 15},
		Display:    display, Bonus: 3, Breaks: true,
	}
}

func playerKeys(t *testing.T, c *skilltest.Check, isOwner bool) map[string]json.RawMessage {
	t.Helper()
	v, ok := skilltest.ViewFor(c, c.Display, isOwner)
	if !ok {
		t.Fatal("ViewFor: the reader does not get this test")
	}
	raw, err := json.Marshal(skilltestwire.PlayerCheckOf(c, v, nil))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPlayerCheckOfCarriesBonusAndBreaksOnlyWithTheMargin(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(c *skilltest.Check)
		display skilltest.DisplayMode
		want    bool
	}{
		{"afterRoll resolved", func(*skilltest.Check) {}, skilltest.DisplayAfterRoll, true},
		{"explicit resolved", func(*skilltest.Check) {}, skilltest.DisplayExplicit, true},
		{"hidden hides the margin", func(*skilltest.Check) {}, skilltest.DisplayHidden, false},
		{"swapRequested", func(c *skilltest.Check) { c.State = skilltest.StateSwapRequested }, skilltest.DisplayAfterRoll, false},
		{"skipped", func(c *skilltest.Check) { c.State = skilltest.StateSkipped }, skilltest.DisplayAfterRoll, false},
		{"not rolled", func(c *skilltest.Check) { c.State = skilltest.StateNotRolled }, skilltest.DisplayAfterRoll, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := rolledCheck(tc.display)
			tc.mutate(c)
			m := playerKeys(t, c, true)
			_, hasBonus := m["bonus"]
			_, hasBreaks := m["breaks"]
			if hasBonus != tc.want || hasBreaks != tc.want {
				t.Fatalf("bonus present=%v breaks present=%v, want both %v (keys %v)", hasBonus, hasBreaks, tc.want, m)
			}
			if tc.want && (string(m["bonus"]) != "3" || string(m["breaks"]) != "true") {
				t.Fatalf("bonus=%s breaks=%s, want 3 and true", m["bonus"], m["breaks"])
			}
		})
	}
}

func TestPlayerCheckOfKeepsAZeroBonusWhenTheReaderSeesTheMargin(t *testing.T) {
	c := rolledCheck(skilltest.DisplayAfterRoll)
	c.Bonus, c.Breaks = 0, false
	m := playerKeys(t, c, true)
	if string(m["bonus"]) != "0" || string(m["breaks"]) != "false" {
		t.Fatalf("bonus=%s breaks=%s, want an explicit 0 and false", m["bonus"], m["breaks"])
	}
}
