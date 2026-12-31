package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func heldLink(f *chainFixture) statuseffect.Effect {
	e := effectOf(f.chars[1], statuseffect.KindRestrained, statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &f.chars[2]})
	setEffects(f.s, f.chars[1], e)
	return e
}

func TestEscapeHold(t *testing.T) {
	for _, total := range []int{17, 18, 19} {
		f := newChainFixture(t)
		link := heldLink(f)
		_, ck := f.enqueueAgainst(t, link.ID)
		totalTo(t, f, ck, total)
		before := f.src.rolls
		f.src.face = 9
		h := mustOpenNext(t, f.s).OpenedChain
		if ck.Hold == nil || ck.Hold.Grab.Total != 18 || ck.Hold.Tied != (total == 18) || ck.Passed() != (total > 18) || f.src.rolls != before+2 {
			t.Fatalf("total %d: %+v, rolls %d", total, ck.Hold, f.src.rolls-before)
		}
		if margin, ok := ck.Margin(); !ok || margin != total-18 {
			t.Fatalf("margin %d ok %v", margin, ok)
		}
		if _, ok := effectByID(f.s, f.chars[1], link.ID); ok != (total <= 18) || len(h.AgainstWrites) != max(0, total-18) || len(h.AgainstHP) != 0 {
			t.Fatal("wrong settlement")
		}
		totalTo(t, f, ck, 40)
		if _, ok := effectByID(f.s, f.chars[1], link.ID); ok != (total <= 18) || f.src.rolls != before+2 {
			t.Fatal("edit repeated the contest")
		}
	}
}

func TestEscapeHoldTieLimitsRound(t *testing.T) {
	f := newChainFixture(t)
	raceWithCredit(t, f)
	e := heldLink(f)
	_, first := f.enqueueAgainst(t, e.ID)
	_, second := f.enqueueAgainst(t, e.ID)
	totalTo(t, f, first, 10)
	totalTo(t, f, second, 25)
	mustOpenNext(t, f.s)
	if !first.Hold.Tied {
		t.Fatal("expected a tie")
	}
	a := bareAction(f.chars[0])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Force), Against: []uuid.UUID{e.ID}}
	before := f.src.rolls
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err == nil || f.src.rolls != before {
		t.Fatal("retry accepted or rolled")
	}
	mustOpenNext(t, f.s)
	if !second.Hold.Unavailable || f.src.rolls != before {
		t.Fatal("queued retry rolled again")
	}
	if _, ok := effectByID(f.s, f.chars[1], e.ID); !ok {
		t.Fatal("queued retry removed hold")
	}
	if _, err := f.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	f.enqueueAgainst(t, e.ID)
}

// raceWithCredit começa a disputa com barra para chars[0] agir mais de uma vez no round.
func raceWithCredit(t *testing.T, f *chainFixture) {
	t.Helper()
	setMode(t, f.s, enum.Race)
	st, err := f.s.GetCharacterStatus(f.chars[0])
	if err != nil {
		t.Fatal(err)
	}
	st.ActionBar.Balance = 100
}

func setMode(t *testing.T, s *matchsession.MatchSession, mode enum.RoundMode) {
	t.Helper()
	if _, err := s.SetRoundMode(mode); err != nil {
		t.Fatal(err)
	}
}

// O round livre não termina sozinho: travar ali prenderia o personagem sem prazo.
func TestEscapeHoldTieDoesNotLockInAFreeRound(t *testing.T) {
	f := newChainFixture(t)
	e := heldLink(f)
	_, first := f.enqueueAgainst(t, e.ID)
	totalTo(t, f, first, 10)
	mustOpenNext(t, f.s)
	if !first.Hold.Tied || first.Passed() {
		t.Fatalf("expected a tie that keeps the hold, got %+v", first.Hold)
	}
	if ties := f.s.GetActiveRound().CurrentTurn().TiedHolds(); len(ties) != 0 {
		t.Fatalf("a free tie would be persisted as a lock: %v", ties)
	}
	_, second := f.enqueueAgainst(t, e.ID)
	totalTo(t, f, second, 25)
	mustOpenNext(t, f.s)
	if second.Hold.Unavailable || !second.Passed() {
		t.Fatalf("the second attempt must contest and escape: %+v", second.Hold)
	}
	// Um empate do livre não passa a travar quando a disputa começa no mesmo round.
	mustCloseOpenTurn(t, f.s)
	setMode(t, f.s, enum.Race)
	if f.s.HoldTied(e.ID, *e.Params.HolderID) {
		t.Fatal("the free tie became a lock")
	}
}

func TestDisputedTieStopsLockingWhenTheBattleEnds(t *testing.T) {
	f := newChainFixture(t)
	setMode(t, f.s, enum.Race)
	e := heldLink(f)
	_, ck := f.enqueueAgainst(t, e.ID)
	totalTo(t, f, ck, 10)
	mustOpenNext(t, f.s)
	if !f.s.HoldTied(e.ID, *e.Params.HolderID) {
		t.Fatal("setup: the disputed tie must lock")
	}
	assertModeRefusedWithOpenTurn(t, f.s, enum.Free)
	if ties := f.s.GetActiveRound().CurrentTurn().TiedHolds(); len(ties) != 1 || !f.s.HoldTied(e.ID, *e.Params.HolderID) {
		t.Fatalf("the refusal lost the tie: %v", ties)
	}
	mustCloseOpenTurn(t, f.s)
	setMode(t, f.s, enum.Free)
	f.enqueueAgainst(t, e.ID)
	setMode(t, f.s, enum.Race)
	if f.s.HoldTied(e.ID, *e.Params.HolderID) {
		t.Error("another battle in the same round brought the lock back")
	}
}

// A margem do teste anterior passa por cima da tentativa que não aconteceu, como pelo movimento.
func TestMarginPassesOverAnUnavailableEscape(t *testing.T) {
	f := newChainFixture(t)
	e := heldLink(f)
	a := attackOn(f.chars[0], f.chars[2])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Force, enum.Acrobatics, enum.Stealth), Against: []uuid.UUID{uuid.Nil, e.ID, uuid.Nil}}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	tests := f.s.Chain(a.GetID()).Tests
	for i, margin := range map[int]int{0: -4, 2: 1} {
		cd := skilltest.Difficulty{Value: tests[i].Outcome.Total - margin}
		if _, _, err := f.s.EditChainTest(tests[i].ID, matchsession.ChainTestEdit{Difficulty: &cd}); err != nil {
			t.Fatal(err)
		}
	}
	setEffects(f.s, f.chars[1])
	mustOpenNext(t, f.s)
	if !tests[1].Hold.Unavailable || tests[1].Bonus != 0 {
		t.Fatalf("the escape must not happen: %+v", tests[1])
	}
	if tests[2].Bonus != -4 {
		t.Errorf("bonus after the unavailable escape = %d, want -4", tests[2].Bonus)
	}
}

func TestEscapeHoldRevalidatesAtOpening(t *testing.T) {
	for _, scenario := range []string{"gone", "new holder", "incapacitated holder", "earlier break", "ordinary retry"} {
		t.Run(scenario, func(t *testing.T) {
			f := newChainFixture(t)
			e := heldLink(f)
			a := bareAction(f.chars[0])
			spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Force, enum.Acrobatics), Against: []uuid.UUID{uuid.Nil, e.ID}}
			if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
				t.Fatal(err)
			}
			tests := f.s.Chain(a.GetID()).Tests
			ck := tests[1]
			totalTo(t, f, ck, 9)
			switch scenario {
			case "gone":
				setEffects(f.s, f.chars[1])
			case "new holder":
				e.Params.HolderID = &f.chars[0]
				setEffects(f.s, f.chars[1], e)
			case "incapacitated holder":
				setEffects(f.s, f.chars[2], effectOf(f.chars[2], statuseffect.KindStunned, statuseffect.Params{Points: 3}))
			case "earlier break":
				if _, _, err := f.s.EditChainTest(tests[0].ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: tests[0].Outcome.Total + 10}}); err != nil {
					t.Fatal(err)
				}
			}
			before := f.src.rolls
			h := mustOpenNext(t, f.s).OpenedChain
			switch scenario {
			case "ordinary retry":
				if ck.Passed() || f.src.rolls != before+2 {
					t.Fatal("expected failed contest")
				}
				_, retry := f.enqueueAgainst(t, e.ID)
				totalTo(t, f, retry, 11)
				mustOpenNext(t, f.s)
				if !retry.Passed() {
					t.Fatal("retry must succeed")
				}
			case "incapacitated holder":
				if !ck.Passed() || ck.Difficulty.Value != 0 || len(h.AgainstWrites) != 1 || before != f.src.rolls {
					t.Fatal("holder should not roll")
				}
			default:
				if !ck.Hold.Unavailable || ck.Outcome != nil || len(h.AgainstWrites) != 0 || before != f.src.rolls {
					t.Fatal("unexpected contest")
				}
			}
		})
	}
}

func TestHolderCannotContestTheirOwnGrab(t *testing.T) {
	f := newChainFixture(t)
	e := heldLink(f)
	a := bareAction(f.chars[2])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Force), Against: []uuid.UUID{e.ID}}
	before := f.src.rolls
	if err := f.s.EnqueueActionWithChain(f.players[2], a, spec); err == nil || f.src.rolls != before {
		t.Fatal("holder contested their own grab")
	}
}

func TestEscapeHoldCostsOneActionPerAttempt(t *testing.T) {
	f := newChainFixture(t)
	e := heldLink(f)
	a := bareAction(f.chars[0])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Force, enum.Acrobatics), Against: []uuid.UUID{e.ID, e.ID}}
	before := f.src.rolls
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err == nil || f.src.rolls != before {
		t.Fatal("two attempts in one action")
	}
	a, ck := f.enqueueAgainst(t, e.ID)
	totalTo(t, f, ck, 9)
	mustOpenNext(t, f.s)
	for _, remove := range []bool{false, true} {
		if remove {
			if _, _, _, err := f.s.RemoveChainTest(ck.ID); err != nil {
				t.Fatal(err)
			}
		}
		before = f.src.rolls
		if _, _, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Force}, 0, matchsession.ChainTestEdit{Against: e.ID}); err == nil || f.src.rolls != before {
			t.Fatalf("free retry after removal=%v", remove)
		}
	}
}

func TestEscapeHoldOppositionDoesNotConsumeManualSlot(t *testing.T) {
	f := newChainFixture(t)
	e := heldLink(f)
	a := bareAction(f.chars[0])
	spec := &matchsession.ChainSpec{Against: []uuid.UUID{e.ID}}
	for range 10 {
		spec.Tests = append(spec.Tests, skilltest.Subject{Skill: enum.Acrobatics})
	}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	before := f.src.rolls
	mustOpenNext(t, f.s)
	if len(f.s.Chain(a.GetID()).Tests) != 10 || f.src.rolls != before+2 {
		t.Fatal("missing automatic opposition at ten manual checks")
	}
}

func TestEscapeHoldRequiresPaidActionBar(t *testing.T) {
	f := newChainFixture(t)
	e := heldLink(f)
	a := moveOnly(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, nil); err != nil {
		t.Fatal(err)
	}
	mustOpenNext(t, f.s)
	before := f.src.rolls
	if _, _, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Force}, 0, matchsession.ChainTestEdit{Against: e.ID}); err == nil || f.src.rolls != before {
		t.Fatal("free attempt on move-only turn")
	}
}

func TestEscapeHoldCannotRepurposeSpentAction(t *testing.T) {
	for _, scenario := range []string{"movement edited to add a skill", "holder changed before opening"} {
		t.Run(scenario, func(t *testing.T) {
			f := newChainFixture(t)
			e := heldLink(f)
			a := moveOnly(f.chars[0])
			if scenario == "movement edited to add a skill" {
				if err := f.s.EnqueueActionWithChain(f.players[0], a, nil); err != nil {
					t.Fatal(err)
				}
				mustOpenNext(t, f.s)
				if _, err := f.s.ApplyMasterAction(&action.MasterAction{ActionID: a.GetID(), Skills: []action.Skill{{SkillName: enum.Force.String()}}}, uuid.New()); err != nil {
					t.Fatal(err)
				}
			} else {
				a, _ = f.enqueueAgainst(t, e.ID)
				other := uuid.New()
				e.Params.HolderID = &other
				setEffects(f.s, f.chars[1], e)
				mustOpenNext(t, f.s)
			}
			before := f.src.rolls
			if _, _, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Force}, 0, matchsession.ChainTestEdit{Against: e.ID}); err == nil || f.src.rolls != before {
				t.Fatal("free retry after edit")
			}
		})
	}
}
