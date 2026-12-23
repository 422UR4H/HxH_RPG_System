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

func TestHoldContestRequiresVisibilityOfBothCharacters(t *testing.T) {
	seen, unseen, holder := uuid.New(), uuid.New(), uuid.New()
	c, next := rolledCheck(skilltest.DisplayAfterRoll), rolledCheck(skilltest.DisplayExplicit)
	c.Viewers = []skilltest.Viewer{{PlayerID: seen}, {PlayerID: unseen}}
	next.Viewers = c.Viewers
	c.Breaks = false
	c.Hold = &skilltest.HoldContest{
		HolderID: holder, Grab: service.RollOutcome{Total: 10, Dice: []int{5, 5}},
		Viewers: []uuid.UUID{seen},
	}
	next.Bonus = 5
	ch := &skilltest.Chain{
		Tests: []*skilltest.Check{c, next},
		Steps: []skilltest.Step{
			{Kind: skilltest.StepTest, TestID: c.ID},
			{Kind: skilltest.StepMove},
			{Kind: skilltest.StepTest, TestID: next.ID},
		},
	}
	m := skilltestwire.MasterCheckOf(c)
	if m.Hold == nil || m.Hold.HolderID != holder || m.Hold.Grab == nil || len(m.Hold.Grab.Dice) != 2 {
		t.Fatalf("incomplete master contest: %+v", m)
	}
	for _, history := range []bool{false, true} {
		for _, tc := range []struct {
			reader  uuid.UUID
			mode    skilltest.DisplayMode
			visible bool
		}{
			{seen, skilltest.DisplayAfterRoll, true},
			{unseen, skilltest.DisplayExplicit, false},
			{seen, skilltest.DisplayHidden, false},
			{seen, skilltest.DisplaySecret, false},
		} {
			c.Display = tc.mode
			p, ok := skilltest.ProjectChainFor(ch, skilltest.ChainReader{Player: tc.reader, History: history, Perceives: true})
			if !ok || len(p.Tests) == 0 {
				t.Fatal("missing next test")
			}
			last := p.Tests[len(p.Tests)-1]
			n := skilltestwire.PlayerCheckOf(last.Check, last.View, nil)
			if (n.Bonus != nil) != tc.visible {
				t.Fatalf("incorrect bonus visibility: %+v %+v", tc, n)
			}
			if tc.mode == skilltest.DisplaySecret {
				if len(p.Tests) != 1 {
					t.Fatal("secret test leaked")
				}
				continue
			}
			got := skilltestwire.PlayerCheckOf(c, p.Tests[0].View, nil)
			if got.Total == nil || got.Passed == nil ||
				(got.Difficulty != nil) != tc.visible || (got.Margin != nil) != tc.visible ||
				(got.Breaks != nil) != tc.visible || (got.Hold != nil) != tc.visible {
				t.Fatalf("incorrect contest visibility: %+v %+v", tc, got)
			}
			if tc.visible && (got.Hold.HolderID != holder || got.Hold.GrabTotal != 10) {
				t.Fatal("missing opposition")
			}
		}
	}
}

func TestHoldTieAtSettlementSurvivesEditedMargin(t *testing.T) {
	c := rolledCheck(skilltest.DisplayAfterRoll)
	c.Hold = &skilltest.HoldContest{HolderID: uuid.New(), Tied: true, Grab: service.RollOutcome{Total: 10}}
	b, err := json.Marshal(skilltestwire.MasterCheckOf(c).Hold)
	if err != nil {
		t.Fatal(err)
	}
	var h map[string]json.RawMessage
	if err := json.Unmarshal(b, &h); err != nil || string(h["tiedAtSettlement"]) != "true" || h["tied"] != nil || !c.Passed() {
		t.Fatalf("expected original tie and edited success: %s", b)
	}
}

func TestChargedStrikeVisibility(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		display                 skilltest.DisplayMode
		points                  int
		skipped, master, reader bool
	}{
		{"resolved", skilltest.DisplayAfterRoll, 5, false, true, true},
		{"hidden", skilltest.DisplayHidden, 5, false, true, false},
		{"skipped", skilltest.DisplayAfterRoll, 5, true, false, false},
		{"ordinary", skilltest.DisplayAfterRoll, 0, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := rolledCheck(tc.display)
			c.ChargePoints = tc.points
			c.ChargeBonus = tc.points
			if tc.skipped {
				c.State = skilltest.StateSkipped
			}
			raw, err := json.Marshal(skilltestwire.MasterCheckOf(c))
			if err != nil {
				t.Fatal(err)
			}
			var master map[string]json.RawMessage
			if err := json.Unmarshal(raw, &master); err != nil {
				t.Fatal(err)
			}
			check := func(who string, m map[string]json.RawMessage, points, visible bool) {
				t.Helper()
				if (!points && m["chargePoints"] != nil) || (points && string(m["chargePoints"]) != "5") {
					t.Errorf("%s chargePoints = %s", who, m["chargePoints"])
				}
				for k, want := range map[string]string{"chargeBonus": "5", "chargeShortfall": "0", "strikeSpeed": "0"} {
					if !visible {
						want = ""
					}
					if string(m[k]) != want {
						t.Errorf("%s %s = %s, want %q", who, k, m[k], want)
					}
				}
			}
			check("master", master, tc.points > 0, tc.master)
			check("reader", playerKeys(t, c, true), tc.reader, tc.reader)
		})
	}
}

func TestHiddenHoldDoesNotExposeOppositionThroughTheChain(t *testing.T) {
	reader, witness := uuid.New(), uuid.New()
	for _, steps := range []string{"hit", "charge", "secret then charge", "ordinary then hit", "no difficulty", "standalone"} {
		t.Run(steps, func(t *testing.T) {
			first := rolledCheck(skilltest.DisplayAfterRoll)
			first.Viewers = []skilltest.Viewer{{PlayerID: reader}, {PlayerID: witness}}
			first.Breaks = false
			first.Outcome = &service.RollOutcome{Total: 17, Dice: []int{8, 9}}
			first.Hold = &skilltest.HoldContest{HolderID: uuid.New(), Grab: service.RollOutcome{Total: 20}, Viewers: []uuid.UUID{witness}}
			first.Difficulty.Value = 20
			ch := &skilltest.Chain{}
			add := func(c *skilltest.Check) {
				c.Viewers = first.Viewers
				c.CharacterID = first.CharacterID
				c.Breaks = false
				ch.Tests = append(ch.Tests, c)
				ch.Steps = append(ch.Steps, skilltest.Step{Kind: skilltest.StepTest, TestID: c.ID})
			}
			add(first)
			if steps == "secret then charge" {
				add(rolledCheck(skilltest.DisplaySecret))
			}
			if steps == "charge" || steps == "secret then charge" {
				c := rolledCheck(skilltest.DisplayExplicit)
				c.ChargePoints, c.ChargeBonus, c.ChargeShortfall, c.StrikeSpeed = 50, 47, 3, 69
				c.Difficulty.Value = 60
				c.Outcome = &service.RollOutcome{Total: 57, SkillValue: 46, Dice: []int{7, 7}}
				c.Bonus = -3
				add(c)
			}
			if steps == "ordinary then hit" || steps == "no difficulty" {
				c := rolledCheck(skilltest.DisplayExplicit)
				c.Outcome.Dice = []int{5, 5}
				c.NoDifficulty = steps == "no difficulty"
				add(c)
			}
			if steps != "standalone" {
				ch.Steps = append(ch.Steps, skilltest.Step{Kind: skilltest.StepMove}, skilltest.Step{Kind: skilltest.StepAttack})
			}
			for _, history := range []bool{false, true} {
				for _, player := range []uuid.UUID{reader, witness} {
					proj, ok := skilltest.ProjectChainFor(ch, skilltest.ChainReader{Player: player, Perceives: true, History: history})
					if !ok || len(proj.Tests) == 0 {
						t.Fatal("missing contest")
					}
					contest := skilltestwire.PlayerCheckOf(first, proj.Tests[0].View, nil)
					if contest.Passed == nil || *contest.Passed {
						t.Fatal("expected a failed contest")
					}
					protected := player == reader && steps != "standalone" && steps != "no difficulty"
					if (contest.Total == nil) != protected || (len(contest.Dice) == 0) != protected || (contest.Hold == nil) != (player == reader) {
						t.Fatalf("history %v: wrong contest visibility %+v", history, contest)
					}
					if len(proj.Tests) == 2 {
						ct := proj.Tests[1]
						next := skilltestwire.PlayerCheckOf(ct.Check, ct.View, nil)
						if player == reader && (len(next.Dice) > 0 || next.Total != nil || next.Margin != nil || next.Bonus != nil || next.ChargeShortfall != nil || next.ChargeBonus != nil || next.StrikeSpeed != nil) {
							t.Fatalf("history %v: derived margin leaked %+v", history, next)
						}
						if player == witness && (next.Total == nil || ct.Check.ChargePoints > 0 && next.ChargeShortfall == nil) {
							t.Fatal("visible result stripped")
						}
					}
				}
			}
		})
	}
}
