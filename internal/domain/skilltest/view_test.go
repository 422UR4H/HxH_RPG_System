package skilltest_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func rolledCheck() *skilltest.Check {
	return &skilltest.Check{
		ID: uuid.New(), CharacterID: uuid.New(),
		Subject:    skilltest.Subject{Skill: enum.Stealth},
		Difficulty: skilltest.Difficulty{Value: 15},
		Producer:   skilltest.ProducerSystem,
		State:      skilltest.StateRolled,
		Outcome:    &service.RollOutcome{Total: 18, Dice: []int{7, 3}, IsCritical: true},
	}
}

func awaitingCheck() *skilltest.Check {
	c := rolledCheck()
	c.State = skilltest.StateAwaiting
	c.Outcome = nil
	return c
}

func ip(i int) *int   { return &i }
func bp(b bool) *bool { return &b }

func eqInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestViewFor(t *testing.T) {
	swap := &skilltest.Subject{Skill: enum.Feint}
	swapRequested := func() *skilltest.Check {
		c := awaitingCheck()
		c.State = skilltest.StateSwapRequested
		c.SwapTo = swap
		c.Outcome = &service.RollOutcome{Total: 99, Dice: []int{9}} // não pode vazar
		return c
	}
	notRolled := func() *skilltest.Check {
		c := awaitingCheck()
		c.State = skilltest.StateNotRolled
		return c
	}
	tests := []struct {
		name                      string
		check                     *skilltest.Check
		mode                      skilltest.DisplayMode
		owner                     bool
		wantOK                    bool
		difficulty, total, margin *int
		passed                    *bool
		dice                      []int
		swapTo                    bool
	}{
		{"secret hides the check from the owner", rolledCheck(), skilltest.DisplaySecret, true, false, nil, nil, nil, nil, nil, false},
		{"secret hides the check from others", rolledCheck(), skilltest.DisplaySecret, false, false, nil, nil, nil, nil, nil, false},
		{"swap pending in explicit mode keeps the difficulty and gives the swap to the owner", swapRequested(), skilltest.DisplayExplicit, true, true, ip(15), nil, nil, nil, nil, true},
		{"swap pending in explicit mode keeps the difficulty for others and never gives them the swap", swapRequested(), skilltest.DisplayExplicit, false, true, ip(15), nil, nil, nil, nil, false},
		{"swap pending in after roll mode shows no result", swapRequested(), skilltest.DisplayAfterRoll, true, true, nil, nil, nil, nil, nil, true},
		{"explicit awaiting shows the difficulty", awaitingCheck(), skilltest.DisplayExplicit, false, true, ip(15), nil, nil, nil, nil, false},
		{"after roll awaiting hides the difficulty", awaitingCheck(), skilltest.DisplayAfterRoll, false, true, nil, nil, nil, nil, nil, false},
		{"hidden awaiting hides the difficulty", awaitingCheck(), skilltest.DisplayHidden, false, true, nil, nil, nil, nil, nil, false},
		{"explicit resolved shows everything", rolledCheck(), skilltest.DisplayExplicit, false, true, ip(15), ip(18), ip(3), bp(true), []int{7, 3}, false},
		{"after roll resolved shows everything", rolledCheck(), skilltest.DisplayAfterRoll, false, true, ip(15), ip(18), ip(3), bp(true), []int{7, 3}, false},
		{"hidden resolved shows total and passed only", rolledCheck(), skilltest.DisplayHidden, false, true, nil, ip(18), nil, bp(true), []int{7, 3}, false},
		{"not rolled shows a fail without numbers", notRolled(), skilltest.DisplayAfterRoll, false, true, ip(15), nil, nil, bp(false), nil, false},
		{"not rolled in hidden mode keeps the difficulty out", notRolled(), skilltest.DisplayHidden, false, true, nil, nil, nil, bp(false), nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := skilltest.ViewFor(tt.check, tt.mode, tt.owner)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if got.ID != tt.check.ID || got.CharacterID != tt.check.CharacterID || got.State != tt.check.State {
				t.Errorf("identity fields wrong: %+v", got)
			}
			if !eqInt(got.Difficulty, tt.difficulty) {
				t.Errorf("Difficulty = %v, want %v", got.Difficulty, tt.difficulty)
			}
			if !eqInt(got.Total, tt.total) {
				t.Errorf("Total = %v, want %v", got.Total, tt.total)
			}
			if !eqInt(got.Margin, tt.margin) {
				t.Errorf("Margin = %v, want %v", got.Margin, tt.margin)
			}
			if (got.Passed == nil) != (tt.passed == nil) || (got.Passed != nil && *got.Passed != *tt.passed) {
				t.Errorf("Passed = %v, want %v", got.Passed, tt.passed)
			}
			if len(got.Dice) != len(tt.dice) {
				t.Errorf("Dice = %v, want %v", got.Dice, tt.dice)
			}
			if (got.SwapTo != nil) != tt.swapTo {
				t.Errorf("SwapTo = %v, want present=%v", got.SwapTo, tt.swapTo)
			}
		})
	}
}

func TestViewForCriticalAndAutoFail(t *testing.T) {
	c := rolledCheck()
	got, _ := skilltest.ViewFor(c, skilltest.DisplayAfterRoll, false)
	if !got.Critical || got.CriticalFailure || got.AutoFailed {
		t.Errorf("flags = %+v", got)
	}

	af := rolledCheck()
	af.Outcome = &service.RollOutcome{Total: 0, AutoFailed: true}
	af.AutoFailKinds = []se.Kind{se.KindStunned}
	got, _ = skilltest.ViewFor(af, skilltest.DisplayAfterRoll, false)
	if !got.AutoFailed || len(got.AutoFailKinds) != 1 || got.AutoFailKinds[0] != se.KindStunned {
		t.Errorf("auto fail = %+v", got)
	}
	if got.Passed == nil || *got.Passed {
		t.Errorf("an auto failed test must not pass, got %v", got.Passed)
	}
}

func TestCheckPassed(t *testing.T) {
	tests := []struct {
		name      string
		state     skilltest.State
		total     int
		passed    bool
		margin    int
		hasMargin bool
	}{
		{"hitting the difficulty passes", skilltest.StateRolled, 15, true, 0, true},
		{"one below fails", skilltest.StateRolled, 14, false, -1, true},
		{"above passes", skilltest.StateRolled, 20, true, 5, true},
		{"not rolled fails", skilltest.StateNotRolled, 0, false, 0, false},
		{"awaiting has no margin", skilltest.StateAwaiting, 0, false, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &skilltest.Check{Difficulty: skilltest.Difficulty{Value: 15}, State: tt.state}
			if tt.state == skilltest.StateRolled {
				c.Outcome = &service.RollOutcome{Total: tt.total}
			}
			if c.Passed() != tt.passed {
				t.Errorf("Passed = %v, want %v", c.Passed(), tt.passed)
			}
			m, ok := c.Margin()
			if ok != tt.hasMargin || m != tt.margin {
				t.Errorf("Margin = %d, %v; want %d, %v", m, ok, tt.margin, tt.hasMargin)
			}
		})
	}
}

func TestCheckResolved(t *testing.T) {
	for state, want := range map[skilltest.State]bool{
		skilltest.StateAwaiting: false, skilltest.StateSwapRequested: false,
		skilltest.StateRolled: true, skilltest.StateNotRolled: true,
	} {
		if got := (&skilltest.Check{State: state}).Resolved(); got != want {
			t.Errorf("Resolved(%s) = %v, want %v", state, got, want)
		}
	}
}

func TestViewForNoDifficulty(t *testing.T) {
	c := rolledCheck()
	c.NoDifficulty = true
	for _, mode := range []skilltest.DisplayMode{skilltest.DisplayExplicit, skilltest.DisplayAfterRoll, skilltest.DisplayHidden} {
		v, ok := skilltest.ViewFor(c, mode, true)
		if !ok {
			t.Fatalf("mode %s: expected view", mode)
		}
		if v.Total == nil || *v.Total != 18 {
			t.Errorf("mode %s: expected total 18, got %v", mode, v.Total)
		}
		if v.Difficulty != nil || v.Margin != nil || v.Passed != nil {
			t.Errorf("mode %s: difficulty, margin and passed must be absent", mode)
		}
	}
}

func TestViewForSkipped(t *testing.T) {
	c := rolledCheck()
	c.State = skilltest.StateSkipped
	v, ok := skilltest.ViewFor(c, skilltest.DisplayAfterRoll, true)
	if !ok {
		t.Fatal("expected view")
	}
	want := skilltest.CheckView{ID: c.ID, CharacterID: c.CharacterID, Subject: c.Subject, State: skilltest.StateSkipped}
	if v.ID != want.ID || v.CharacterID != want.CharacterID || v.Subject != want.Subject || v.State != want.State ||
		v.Producer != "" || v.Total != nil || v.Difficulty != nil || v.Passed != nil || v.Margin != nil || v.Dice != nil {
		t.Errorf("skipped view must carry only id, character, subject, state: %+v", v)
	}
}
