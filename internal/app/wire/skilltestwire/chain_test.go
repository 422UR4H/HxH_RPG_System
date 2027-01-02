package skilltestwire_test

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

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

func playerKeys(t *testing.T, c *skilltest.Check) map[string]json.RawMessage {
	t.Helper()
	reader := uuid.New()
	c.Viewers = []skilltest.Viewer{{PlayerID: reader}}
	p, ok := skilltest.ProjectChainFor(
		&skilltest.Chain{Tests: []*skilltest.Check{c}, Steps: []skilltest.Step{{Kind: skilltest.StepTest, TestID: c.ID}}},
		skilltest.ChainReader{Player: reader, Owns: func(uuid.UUID) bool { return true }},
	)
	if !ok || len(p.Tests) != 1 {
		t.Fatal("ProjectChainFor: the reader does not get this test")
	}
	raw, err := json.Marshal(skilltestwire.PlayerCheckOf(c, p.Tests[0].View, nil))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPlayerCheckBonusAndBreaks(t *testing.T) {
	const bonus, breaks, margin, difficulty = "bonus", "breaks", "margin", "difficulty"
	total := func(v int) func(c *skilltest.Check) { return func(c *skilltest.Check) { c.Outcome.Total = v } }
	inState := func(s skilltest.State) func(c *skilltest.Check) { return func(c *skilltest.Check) { c.State = s } }
	cases := []struct {
		name    string
		mutate  func(c *skilltest.Check)
		display skilltest.DisplayMode
		want    []string
	}{
		{"afterRoll", total(15), skilltest.DisplayAfterRoll, []string{bonus, breaks, margin, difficulty}},
		{"explicit", total(15), skilltest.DisplayExplicit, []string{bonus, breaks, margin, difficulty}},
		{"hidden and passed", total(15), skilltest.DisplayHidden, []string{bonus, breaks, margin, difficulty}},
		{"hidden and failed", func(c *skilltest.Check) { c.Outcome.Total, c.Breaks = 7, false }, skilltest.DisplayHidden, []string{bonus}},
		{"hidden and broken", total(0), skilltest.DisplayHidden, []string{bonus, breaks}},
		{"no difficulty", func(c *skilltest.Check) { c.NoDifficulty, c.Breaks = true, false }, skilltest.DisplayAfterRoll, []string{bonus}},
		{"swapRequested", inState(skilltest.StateSwapRequested), skilltest.DisplayAfterRoll, nil},
		{"skipped", inState(skilltest.StateSkipped), skilltest.DisplayAfterRoll, nil},
		{"not rolled", inState(skilltest.StateNotRolled), skilltest.DisplayAfterRoll, []string{difficulty}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := rolledCheck(tc.display)
			tc.mutate(c)
			m := playerKeys(t, c)
			for _, key := range []string{bonus, breaks, margin, difficulty} {
				if _, has := m[key]; has != slices.Contains(tc.want, key) {
					t.Errorf("%s present = %v, want keys %v (got %v)", key, has, tc.want, slices.Collect(maps.Keys(m)))
				}
			}
		})
	}
}

func TestPlayerCheckOfKeepsAZeroBonusWhenTheReaderSeesTheMargin(t *testing.T) {
	c := rolledCheck(skilltest.DisplayAfterRoll)
	c.Bonus, c.Breaks = 0, false
	m := playerKeys(t, c)
	if string(m["bonus"]) != "0" || string(m["breaks"]) != "false" {
		t.Fatalf("bonus=%s breaks=%s, want an explicit 0 and false", m["bonus"], m["breaks"])
	}
}

// A CD da disputa segue a regra de toda CD, e quem segura segue a do status: são dois segredos.
func TestHoldContestShowsTheHolderOnlyToWhoMayKnow(t *testing.T) {
	seen, unseen, holder := uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		name               string
		reader             uuid.UUID
		mode               skilltest.DisplayMode
		total              int
		difficulty, holder bool
	}{
		{"seen holder, failed", seen, skilltest.DisplayAfterRoll, 15, true, true},
		{"seen holder, hidden difficulty, failed", seen, skilltest.DisplayHidden, 15, false, false},
		{"seen holder, hidden difficulty, passed", seen, skilltest.DisplayHidden, 21, true, true},
		{"unseen holder, failed", unseen, skilltest.DisplayExplicit, 15, false, false},
		{"unseen holder, tied", unseen, skilltest.DisplayExplicit, 20, false, false},
		{"unseen holder, passed", unseen, skilltest.DisplayExplicit, 21, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := rolledCheck(tc.mode)
			c.Viewers = []skilltest.Viewer{{PlayerID: seen}, {PlayerID: unseen}}
			c.Breaks = false
			c.Difficulty.Value, c.Outcome.Total = 20, tc.total
			c.Hold = &skilltest.HoldContest{HolderID: holder, Grab: service.RollOutcome{Total: 20, Dice: []int{10, 10}}, Viewers: []uuid.UUID{seen}}
			if m := skilltestwire.MasterCheckOf(c); m.Hold == nil || m.Hold.HolderID != holder || m.Hold.Grab == nil || len(m.Hold.Grab.Dice) != 2 {
				t.Fatalf("incomplete master contest: %+v", m)
			}
			ch := &skilltest.Chain{Tests: []*skilltest.Check{c}, Steps: []skilltest.Step{{Kind: skilltest.StepTest, TestID: c.ID}}}
			for _, history := range []bool{false, true} {
				p, ok := skilltest.ProjectChainFor(ch, skilltest.ChainReader{Player: tc.reader, History: history})
				if !ok || len(p.Tests) != 1 {
					t.Fatal("missing contest")
				}
				got := skilltestwire.PlayerCheckOf(c, p.Tests[0].View, nil)
				if got.Total == nil || got.Passed == nil || *got.Passed != (tc.total == 21) {
					t.Fatalf("history %v: the reader always knows how it went: %+v", history, got)
				}
				if (got.Difficulty != nil) != tc.difficulty || (got.Margin != nil) != tc.difficulty || (got.Hold != nil) != tc.holder {
					t.Errorf("history %v: difficulty %v, margin %v, hold %+v, want difficulty %v and holder %v",
						history, got.Difficulty, got.Margin, got.Hold, tc.difficulty, tc.holder)
				}
				if tc.holder && (got.Hold.HolderID != holder || got.Hold.GrabTotal != 20) {
					t.Errorf("wrong opposition: %+v", got.Hold)
				}
			}
		})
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
		{"hidden and passed", skilltest.DisplayHidden, 5, false, true, true},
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
			check("reader", playerKeys(t, c), tc.reader, tc.reader)
		})
	}
}

// chainWorld é uma corrente andada de verdade, com os testes que cada caso pede.
type chainWorld struct {
	ch   *skilltest.Chain
	base map[uuid.UUID]int
	res  skilltest.ChainResult
}

func newChainWorld(final skilltest.StepKind) *chainWorld {
	return &chainWorld{ch: &skilltest.Chain{ActorID: uuid.New(), Steps: []skilltest.Step{{Kind: final}}}, base: map[uuid.UUID]int{}}
}

// add põe um teste antes do fim da corrente. base é o total sem o que chega da corrente.
func (w *chainWorld) add(display skilltest.DisplayMode, cd, base int, readers ...uuid.UUID) *skilltest.Check {
	c := &skilltest.Check{ID: uuid.New(), CharacterID: w.ch.ActorID, State: skilltest.StateAwaiting, Display: display, Difficulty: skilltest.Difficulty{Value: cd}}
	for _, r := range readers {
		c.Viewers = append(c.Viewers, skilltest.Viewer{PlayerID: r})
	}
	w.base[c.ID] = base
	w.ch.Tests = append(w.ch.Tests, c)
	last := len(w.ch.Steps) - 1
	w.ch.Steps = append(w.ch.Steps[:last:last], skilltest.Step{Kind: skilltest.StepTest, TestID: c.ID}, w.ch.Steps[last])
	return c
}

func (w *chainWorld) walk() {
	now := time.Now()
	w.ch.HappenedAt = &now
	w.res = w.ch.Walk(func(c *skilltest.Check, bonus int) service.RollOutcome {
		return service.RollOutcome{Total: w.base[c.ID] + bonus, Dice: []int{4, 5}, IsCritical: true}
	}, now)
	for _, c := range w.ch.Tests {
		if c.ChargePoints > 0 {
			c.StrikeSpeed = 40 + c.ChargeBonus
		}
	}
}

// read é tudo o que o leitor recebe da corrente, como vai ao fio, e se o total final se esconde.
func (w *chainWorld) read(t *testing.T, reader uuid.UUID, history bool) (tests []skilltestwire.PlayerCheck, wire string, hidesFinal bool) {
	t.Helper()
	r := skilltest.ChainReader{Player: reader, Perceives: true, History: history}
	p, ok := skilltest.ProjectChainFor(w.ch, r)
	if !ok {
		t.Fatal("a reader who perceives the actor gets the chain")
	}
	out := skilltestwire.PlayerChainHeader(w.ch, p.Steps)
	for _, ct := range p.Tests {
		pc := skilltestwire.PlayerCheckOf(ct.Check, ct.View, nil)
		tests = append(tests, pc)
		out.Tests = append(out.Tests, pc)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return tests, string(raw), skilltest.HidesFinalTotal(w.ch, r)
}

// O que some e o que fica para quem não vê a CD do primeiro teste (dono, 2026-12-23).
func TestHiddenShortfallHidesOnlyThePenalty(t *testing.T) {
	reader := uuid.New()
	after, hidden := skilltest.DisplayAfterRoll, skilltest.DisplayHidden
	for _, tc := range []struct {
		name       string
		first      func(w *chainWorld) *skilltest.Check
		second     func(w *chainWorld) *skilltest.Check
		secondSeen bool
		finalHides bool
	}{
		{
			"hidden and failed",
			func(w *chainWorld) *skilltest.Check { return w.add(hidden, 20, 16, reader) },
			func(w *chainWorld) *skilltest.Check { return w.add(after, 10, 18, reader) }, false, true,
		},
		{
			"hidden and passed",
			func(w *chainWorld) *skilltest.Check { return w.add(hidden, 20, 23, reader) },
			func(w *chainWorld) *skilltest.Check { return w.add(after, 10, 18, reader) }, true, false,
		},
		{
			"visible and failed",
			func(w *chainWorld) *skilltest.Check { return w.add(after, 20, 16, reader) },
			func(w *chainWorld) *skilltest.Check { return w.add(after, 10, 18, reader) }, true, false,
		},
		{
			"explicit test of someone else",
			func(w *chainWorld) *skilltest.Check { return w.add(skilltest.DisplayExplicit, 20, 16, uuid.New()) },
			func(w *chainWorld) *skilltest.Check { return w.add(after, 10, 18, reader) }, false, true,
		},
		{
			"secret and failed",
			func(w *chainWorld) *skilltest.Check { return w.add(skilltest.DisplaySecret, 20, 16, reader) },
			func(w *chainWorld) *skilltest.Check { return w.add(after, 10, 18, reader) }, false, true,
		},
		{
			"explicit test of someone else that passed",
			func(w *chainWorld) *skilltest.Check { return w.add(skilltest.DisplayExplicit, 20, 23, uuid.New()) },
			func(w *chainWorld) *skilltest.Check { return w.add(after, 10, 18, reader) }, true, false,
		},
		{
			"secret and passed",
			func(w *chainWorld) *skilltest.Check { return w.add(skilltest.DisplaySecret, 20, 23, reader) },
			func(w *chainWorld) *skilltest.Check { return w.add(after, 10, 18, reader) }, true, false,
		},
		{
			"a test without difficulty ends it",
			func(w *chainWorld) *skilltest.Check { return w.add(hidden, 20, 16, reader) },
			func(w *chainWorld) *skilltest.Check {
				c := w.add(after, 0, 18, reader)
				c.NoDifficulty = true
				return c
			}, false, false,
		},
		{
			"a charge that passes absorbs it",
			func(w *chainWorld) *skilltest.Check { return w.add(hidden, 20, 16, reader) },
			func(w *chainWorld) *skilltest.Check {
				c := w.add(after, 10, 18, reader)
				c.ChargePoints = 5
				return c
			}, false, false,
		},
		{
			"a charge that fails carries it",
			func(w *chainWorld) *skilltest.Check { return w.add(hidden, 20, 16, reader) },
			func(w *chainWorld) *skilltest.Check {
				c := w.add(after, 30, 18, reader)
				c.ChargePoints = 20
				return c
			}, false, true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, final := range []skilltest.StepKind{skilltest.StepAttack, skilltest.StepReaction} {
				w := newChainWorld(final)
				first, second := tc.first(w), tc.second(w)
				w.walk()
				for _, history := range []bool{false, true} {
					tests, _, hides := w.read(t, reader, history)
					if hides != tc.finalHides {
						t.Errorf("%s: the final total hides = %v, want %v", final, hides, tc.finalHides)
					}
					for _, got := range tests {
						if len(got.Dice) != 2 || !got.Critical || (got.Passed == nil) != got.NoDifficulty {
							t.Errorf("the dice, the critical and the outcome always show: %+v", got)
						}
						if got.ID == first.ID && got.Total == nil {
							t.Errorf("the total of the hidden test itself shows: %+v", got)
						}
						if got.ID != second.ID {
							continue
						}
						for name, has := range map[string]bool{
							"total": got.Total != nil, "bonus": got.Bonus != nil,
						} {
							if has != tc.secondSeen {
								t.Errorf("%s present = %v, want %v", name, has, tc.secondSeen)
							}
						}
						if !tc.secondSeen && (got.Margin != nil || got.ChargeBonus != nil || got.ChargeShortfall != nil || got.StrikeSpeed != nil) {
							t.Errorf("the calculation leaked: %+v", got)
						}
					}
				}
			}
		})
	}
}

// Duas mesas iguais, menos na CD que o leitor não vê e não superou: se tudo o que aconteceu foi
// igual, o que ele recebe tem de ser idêntico. Qualquer campo que mude entrega a CD.
func TestFailedHiddenDifficultyCannotBeWorkedOut(t *testing.T) {
	reader, other := uuid.New(), uuid.New()
	rng := rand.New(rand.NewPCG(20261223, 7))
	displays := []skilltest.DisplayMode{skilltest.DisplayExplicit, skilltest.DisplayAfterRoll, skilltest.DisplayHidden, skilltest.DisplaySecret}
	compared, hidFinal := 0, 0
	for range 20000 {
		w := newChainWorld([]skilltest.StepKind{skilltest.StepAttack, skilltest.StepReaction}[rng.IntN(2)])
		var unseen []*skilltest.Check
		n := 1 + rng.IntN(4)
		for i := range n {
			readers := [][]uuid.UUID{{reader}, {reader, other}, {other}}[rng.IntN(3)]
			c := w.add(displays[rng.IntN(len(displays))], 10+rng.IntN(20), 10+rng.IntN(20), readers...)
			sees := len(readers) > 0 && readers[0] == reader && (c.Display == skilltest.DisplayExplicit || c.Display == skilltest.DisplayAfterRoll)
			switch rng.IntN(6) {
			case 0:
				c.NoDifficulty = true
			case 1:
				c.Hold = &skilltest.HoldContest{HolderID: uuid.New(), Unavailable: rng.IntN(3) == 0}
				if rng.IntN(2) == 0 {
					c.Hold.Viewers = []uuid.UUID{reader}
				} else {
					sees = false
				}
				c.Hold.Grab.Total = c.Difficulty.Value
			case 2:
				if i == n-1 {
					c.ChargePoints = 5 + rng.IntN(20)
				}
			case 3:
				breaks := rng.IntN(2) == 0
				c.BreaksOverride = &breaks
			}
			if !sees && !c.NoDifficulty {
				unseen = append(unseen, c)
			}
		}
		if len(unseen) == 0 {
			continue
		}
		type fact struct {
			State          skilltest.State
			Passed, Breaks bool
		}
		facts := func() (out []fact) {
			for _, c := range w.ch.Tests {
				out = append(out, fact{c.State, c.Passed(), c.Breaks})
			}
			return out
		}
		w.walk()
		target := unseen[rng.IntN(len(unseen))]
		if target.State != skilltest.StateRolled || target.Passed() {
			continue
		}
		before, bonus := facts(), w.res.FinalBonus
		wires, hides := [2]string{}, [2]bool{}
		for i, history := range []bool{false, true} {
			_, wires[i], hides[i] = w.read(t, reader, history)
		}
		target.Difficulty.Value += 1 + rng.IntN(6)
		if target.Hold != nil {
			target.Hold.Grab.Total = target.Difficulty.Value
		}
		w.walk()
		if !slices.Equal(before, facts()) {
			continue // aconteceu outra coisa na mesa: o leitor pode ver a diferença
		}
		compared++
		for i, history := range []bool{false, true} {
			_, wire, hidesNow := w.read(t, reader, history)
			if wire != wires[i] || hidesNow != hides[i] {
				t.Fatalf("history %v: the reader can tell the difficulties apart\n%s\n%s", history, wires[i], wire)
			}
			if w.res.FinalBonus != bonus && !hidesNow {
				t.Fatalf("history %v: the final total carries %d or %d and shows\n%s", history, bonus, w.res.FinalBonus, wire)
			}
		}
		if hides[0] {
			hidFinal++
		}
	}
	if compared < 1000 || hidFinal < 300 {
		t.Fatalf("too few comparable tables: %d compared, %d hiding the final total", compared, hidFinal)
	}
}

// Trocar a CD do Preso sem mudar os desfechos mantém idêntica a corrente
// inteira do terceiro, inclusive quando o segundo teste passou.
func TestPrivateRestraintCannotBeWorkedOut(t *testing.T) {
	owner, other, effect := uuid.New(), uuid.New(), uuid.New()
	for _, final := range []skilltest.StepKind{skilltest.StepAttack, skilltest.StepReaction} {
		w := newChainWorld(final)
		first := w.add(skilltest.DisplayExplicit, 20, 16, owner, other)
		first.Against = &effect
		first.ThingViewers = []uuid.UUID{owner}
		w.add(skilltest.DisplayAfterRoll, 10, 18, owner, other)
		for _, history := range []bool{false, true} {
			first.Difficulty.Value = 20
			w.walk()
			_, private, hidden := w.read(t, other, history)
			_, authorized, visibleCut := w.read(t, owner, history)
			first.Difficulty.Value = 22
			w.walk()
			_, again, stillHidden := w.read(t, other, history)
			_, ownerAgain, cutAgain := w.read(t, owner, history)
			if !hidden || !stillHidden || private != again {
				t.Errorf("history=%t %s: private difficulty was distinguishable:\n%s\n%s", history, final, private, again)
			}
			if visibleCut || cutAgain || authorized == ownerAgain {
				t.Errorf("history=%t %s: the authorized reader lost the calculation", history, final)
			}
		}
	}
}
