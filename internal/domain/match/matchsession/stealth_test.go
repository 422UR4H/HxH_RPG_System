package matchsession_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func TestStealthRefreshResetsReadersAndKeepsDiceOnEdits(t *testing.T) {
	f := newSkillTestFixture(t, 8, 7, 3, 2)
	id := f.chars[0]
	near := func(from, to uuid.UUID) (matchsession.PerceptionTarget, bool) {
		return matchsession.PerceptionTarget{CanSee: true}, true
	}
	o, w, err := f.s.Hide(id, uuid.New(), uuid.New(), false, near)
	if err != nil || len(w) != 1 || len(o.Readings) != 3 || o.Stealth.Outcome == nil {
		t.Fatalf("initial: %+v %v", o, err)
	}
	a := o.Stealth.Outcome.Total
	o.Grants = map[uuid.UUID]time.Time{f.players[1]: skillTestNow}
	f.s.RememberObservation(o)
	edited, err := f.s.ReviseStealth(o.ID, action.RollCondition{Modifier: -5})
	if err != nil || edited.Stealth.Outcome.Total != a-5 || edited.Grants[f.players[1]].IsZero() || !slices.Equal(o.Stealth.Attempts.Primary, edited.Stealth.Attempts.Primary) {
		t.Fatalf("edited: %+v %v", edited, err)
	}
	if edited.Readings[0].Check.Difficulty.Value != a-5 {
		t.Fatal("stale DC")
	}
	next, _, err := f.s.Hide(id, uuid.New(), uuid.New(), true, near)
	if err != nil || next.EffectID != o.EffectID || next.ID == o.ID || next.Stealth.Condition.Bias != -1 || len(next.Grants) != 0 || next.Stealth.Outcome.Total >= a {
		t.Fatalf("forced: %+v %v", next, err)
	}
	if _, err := f.s.ReviseStealth(o.ID, action.RollCondition{}); err == nil {
		t.Error("stale edit allowed")
	}
}

func TestSearchSharesOneRollAcrossHiddenSubjects(t *testing.T) {
	f := newSkillTestFixture(t, 4, 5, 6, 7, 8, 9, 10)
	near := func(from, to uuid.UUID) (matchsession.PerceptionTarget, bool) {
		return matchsession.PerceptionTarget{CanSee: true}, true
	}
	for _, id := range f.chars[1:] {
		if _, _, err := f.s.Hide(id, uuid.New(), uuid.New(), false, near); err != nil {
			t.Fatal(err)
		}
	}
	o, err := f.s.Search(f.chars[0], uuid.Nil, uuid.Nil, enum.Hearing, near)
	if err != nil || len(o.Readings) != 2 {
		t.Fatalf("readings %v %v", o.Readings, err)
	}
	a, b := o.Readings[0].Check, o.Readings[1].Check
	if a.Attempts.IsEmpty() || !slices.Equal(a.Attempts.Primary, b.Attempts.Primary) || a.Display != skilltest.DisplaySecret || a.Subject.Skill != enum.Hearing {
		t.Fatal("expected one secret roll")
	}
}

func TestSearchAndStealthQueueCosts(t *testing.T) {
	f := newSkillTestFixture(t)
	a := bareAction(f.chars[0])
	a.Search = "Vision"
	if err := f.s.EnqueueAction(f.players[0], a); err != nil || !slices.Equal(a.Bars(), []action.Bar{action.BarAction}) {
		t.Fatal(err)
	}
	bad := attackOn(f.chars[1], f.npc)
	bad.Search = "Vision"
	if err := f.s.EnqueueAction(f.players[1], bad); err == nil {
		t.Fatal("search exposed a target")
	}
	move := moveOnly(f.chars[1])
	move.Stealth = true
	if err := f.s.EnqueueAction(f.players[1], move); err != nil || !slices.Equal(move.Bars(), []action.Bar{action.BarMove}) {
		t.Fatal(err)
	}
}

func TestReapplyingHiddenNeverRevivesOldAttempt(t *testing.T) {
	f := newSkillTestFixture(t)
	near := func(from, to uuid.UUID) (matchsession.PerceptionTarget, bool) {
		return matchsession.PerceptionTarget{CanSee: true}, true
	}
	old, _, err := f.s.Hide(f.chars[0], uuid.Nil, uuid.Nil, false, near)
	if err != nil {
		t.Fatal(err)
	}
	f.s.Expose(f.chars[0])
	if _, _, err := f.s.Hide(f.chars[0], uuid.Nil, uuid.Nil, false, near); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.StealthAttempt(old.ID); err == nil {
		t.Fatal("old attempt accepted")
	}
}
