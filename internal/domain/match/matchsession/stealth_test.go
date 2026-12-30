package matchsession_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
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

func TestReviseStealthKeepsAutomaticPerceptionFailure(t *testing.T) {
	f := newChainFixture(t)
	f.s.ReplaceStatusEffects(f.npc, []statuseffect.Effect{{Kind: statuseffect.KindStunned}})
	near := func(from, to uuid.UUID) (matchsession.PerceptionTarget, bool) {
		return matchsession.PerceptionTarget{CanSee: true}, from == f.npc || from == f.chars[1]
	}
	o, _, err := f.s.Hide(f.chars[0], uuid.New(), uuid.New(), false, near)
	if err != nil {
		t.Fatal(err)
	}
	// Furtividade 10, percepção passiva 11. Mesmo com CD zero, o Atordoado falha.
	edited, err := f.s.ReviseStealth(o.ID, action.RollCondition{Modifier: -10})
	if err != nil {
		t.Fatal(err)
	}
	if len(edited.Readings) != 2 || f.src.rolls != 2 {
		t.Fatalf("readings=%d rolls=%d", len(edited.Readings), f.src.rolls)
	}
	for _, r := range edited.Readings {
		want := skilltest.GradeDistance
		if r.Check.CharacterID == f.npc {
			want = skilltest.GradeNone
		}
		if r.Check.Difficulty.Value != 0 || r.Grade != string(want) {
			t.Errorf("CD=%d autoFailed=%t grade=%q, want %q", r.Check.Difficulty.Value, r.Check.Outcome.AutoFailed, r.Grade, want)
		}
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

func unobstructedSight(_, _ uuid.UUID) (matchsession.PerceptionTarget, bool) {
	return matchsession.PerceptionTarget{CanSee: true}, true
}

func TestAmbushRollsOncePerTargetWithoutChangingOrdinaryPerception(t *testing.T) {
	f := newChainFixture(t)
	f.s.SetPerceptionPath(unobstructedSight)
	hidden, _, err := f.s.Hide(f.npc, uuid.New(), uuid.New(), false, unobstructedSight)
	if err != nil || len(hidden.Readings) != 3 || f.src.rolls != 2 {
		t.Fatalf("hide: %v, %d readings, %d dice", err, len(hidden.Readings), f.src.rolls)
	}
	for _, r := range hidden.Readings {
		if !r.Check.Outcome.Passive || !r.Check.Attempts.IsEmpty() {
			t.Fatalf("ordinary perception: %+v", r.Check.Outcome)
		}
	}
	// Os dois primeiros alvos têm resultados opostos. A Guarda aberta faz
	// o terceiro guardar 7 e 8, sem o teto de 11 da percepção passiva.
	f.s.ReplaceStatusEffects(f.chars[2], []statuseffect.Effect{{Kind: statuseffect.KindOpenGuard}})
	dice := &scriptedFaces{faces: []int{10, 10, 1, 1, 9, 7, 8, 5, 5}}
	f.s.SetRollSource(dice)
	targets := append(slices.Clone(f.chars), f.chars[0])
	report, _, err := f.s.Ambush(f.npc, uuid.New(), uuid.New(), targets)
	if err != nil || len(report.Readings) != 3 || dice.i != 7 {
		t.Fatalf("ambush: %v, %d readings, %d dice", err, len(report.Readings), dice.i)
	}
	for i, total := range []int{40, 1, 15} {
		c := report.Readings[i].Check
		if c.CharacterID != f.chars[i] || c.Display != skilltest.DisplaySecret || c.Public || c.Producer != skilltest.ProducerSystem ||
			c.Outcome.Passive || c.Outcome.Total != total || c.Difficulty.Value != 10 || c.Outcome.IsCritical != (i == 0) ||
			c.Outcome.IsCriticalFailure != (i == 1) || c.Passed() != (i != 1) || len(c.Attempts.Primary) != 2 {
			t.Errorf("target %d: %+v, want rolled total %d", i, c.Outcome, total)
		}
	}
	if got := report.Readings[2].Check.Outcome; got.Bias != -1 || !slices.Equal(got.Rolled, []int{9, 7, 8}) {
		t.Fatalf("open guard: %+v", got)
	}
}

func TestAmbushAutomaticFailuresNeverRoll(t *testing.T) {
	f := newChainFixture(t)
	f.s.SetPerceptionPath(unobstructedSight)
	if _, _, err := f.s.Hide(f.npc, uuid.New(), uuid.New(), false, unobstructedSight); err != nil {
		t.Fatal(err)
	}
	f.s.ReplaceStatusEffects(f.chars[0], []statuseffect.Effect{{Kind: statuseffect.KindStunned}})
	f.s.ReplaceStatusEffects(f.chars[1], []statuseffect.Effect{{Kind: statuseffect.KindSense, Sense: statuseffect.SenseVision,
		Params: statuseffect.Params{Level: statuseffect.SenseNullified}}})
	report, _, err := f.s.Ambush(f.npc, uuid.New(), uuid.New(), f.chars[:2])
	if err != nil || len(report.Readings) != 2 || f.src.rolls != 2 {
		t.Fatalf("ambush: %v, %d readings, %d dice", err, len(report.Readings), f.src.rolls)
	}
	for _, r := range report.Readings {
		if r.Check.Outcome.Passive || !r.Check.Outcome.AutoFailed || !r.Check.Attempts.IsEmpty() || r.Grade != string(skilltest.GradeNone) {
			t.Errorf("automatic failure: %+v", r.Check.Outcome)
		}
	}
}

func TestAmbushKeepAddsOnlySuccessfulPlayerAndPreservesPastGrants(t *testing.T) {
	f := newChainFixture(t)
	f.s.SetPerceptionPath(unobstructedSight)
	actor := f.chars[0]
	targets := []uuid.UUID{f.chars[1], f.chars[2], f.npc}
	a := attackOn(actor, targets...)
	if err := f.s.EnqueueAction(f.players[0], a); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetHiddenAttackPolicy(a.GetID(), "keep"); err != nil {
		t.Fatal(err)
	}
	initial, _, err := f.s.Hide(actor, uuid.New(), uuid.New(), false, unobstructedSight)
	if err != nil {
		t.Fatal(err)
	}
	// O segundo jogador já via o atacante. Falhar neste golpe não tira o acesso anterior.
	initial.Grants = map[uuid.UUID]time.Time{f.players[2]: skillTestNow}
	f.s.RememberObservation(initial)
	f.s.SetRollSource(&scriptedFaces{faces: []int{5, 5, 2, 2, 7, 8}})
	o, changed, err := f.s.Ambush(actor, uuid.New(), a.GetID(), targets)
	if err != nil || changed == nil || changed.ID != initial.ID || len(o.Readings) != 3 {
		t.Fatalf("ambush: %+v, %v", o, err)
	}
	got, ok := f.s.CurrentStealth(actor)
	if !ok || got.ID != initial.ID || got.Everyone || len(got.Grants) != 2 ||
		!got.Grants[f.players[1]].Equal(o.At) || !got.Grants[f.players[2]].Equal(skillTestNow) || len(initial.Grants) != 1 {
		t.Fatalf("grants: before %v, after %v", initial.Grants, got.Grants)
	}
	for i, target := range targets {
		if f.s.Surprised(a.GetID(), target) != (i == 1) {
			t.Fatalf("wrong surprise for target %d", i)
		}
	}
	if next, _, err := f.s.Hide(actor, uuid.New(), uuid.New(), false, unobstructedSight); err != nil || len(next.Grants) != 0 || next.ID == got.ID {
		t.Fatalf("next attempt: %+v, %v", next, err)
	}
}

func TestReviseStealthUsesOriginalSheetStatusesAndReadings(t *testing.T) {
	f := newSkillTestFixture(t)
	dice := &scriptedFaces{faces: []int{8, 7, 10, 2, 1}}
	f.s.SetRollSource(dice)
	actor := f.chars[0]
	path := func(observer, _ uuid.UUID) (matchsession.PerceptionTarget, bool) {
		if observer == f.npc {
			return matchsession.PerceptionTarget{CanSee: true, Sense: enum.Hearing, Distance: 4}, true
		}
		return matchsession.PerceptionTarget{CanSee: true}, observer == f.chars[1]
	}
	o, _, err := f.s.Hide(actor, uuid.New(), uuid.New(), false, path)
	if err != nil || o.Stealth.Outcome.Total != 15 || len(o.Readings) != 2 {
		t.Fatalf("initial attempt: %+v, error %v", o, err)
	}
	weak := effectOf(actor, statuseffect.KindWeakened, statuseffect.Params{Penalty: 4})
	weak.Aptitude = statuseffect.AptitudePhysical
	f.s.ReplaceStatusEffects(actor, append(f.s.StatusEffectsOf(actor), weak))
	f.s.ReplaceStatusEffects(f.npc, []statuseffect.Effect{{Kind: statuseffect.KindStunned}})
	edit := func(cond action.RollCondition, total int, rolls int) skilltest.Observation {
		t.Helper()
		edited, err := f.s.ReviseStealth(o.ID, cond)
		if err != nil {
			t.Fatal(err)
		}
		if edited.Stealth.Outcome.Total != total || dice.i != rolls ||
			!slices.Equal(edited.Stealth.Attempts.Primary, []int{8, 7}) {
			t.Fatalf("condition %+v: got total %d in %d rolls, want %d in %d", cond, edited.Stealth.Outcome.Total, dice.i, total, rolls)
		}
		f.s.RememberObservation(edited)
		return edited
	}
	edit(action.RollCondition{Modifier: 1}, 16, 2)
	f.raise(t, actor, enum.Stealth)
	rules := f.s.PerceptionRules()
	rules.Cuts = [3]int{1, 2, 3}
	if err := f.s.SetPerceptionRules(rules); err != nil {
		t.Fatal(err)
	}
	edit(action.RollCondition{Bias: 1}, 18, 3)
	edited := edit(action.RollCondition{Modifier: -10}, 5, 3)
	if len(edited.Readings) != len(o.Readings) {
		t.Fatalf("edited readings = %d, want %d", len(edited.Readings), len(o.Readings))
	}
	for i, r := range edited.Readings {
		original := o.Readings[i].Check
		dc, grade := 5, skilltest.GradeDirection
		if r.Check.CharacterID == f.npc {
			dc, grade = 11, skilltest.GradePresence
		}
		if r.Check.ID != original.ID || r.Check.Subject != original.Subject || r.Check.Outcome.Total != 11 ||
			r.Check.Difficulty.Value != dc || r.Grade != string(grade) {
			t.Errorf("observer %+v: want original check, DC %d and grade %s", r, dc, grade)
		}
	}
	edit(action.RollCondition{Bias: 1}, 18, 3)
}

func TestReviseForcedStealthKeepsStatusBiasBeforeLimit(t *testing.T) {
	f := newSkillTestFixture(t, 7, 8, 2)
	actor := f.chars[0]
	weak := effectOf(actor, statuseffect.KindWeakened, statuseffect.Params{Penalty: 4, Disadvantage: 10})
	weak.Aptitude = statuseffect.AptitudePhysical
	f.s.ReplaceStatusEffects(actor, []statuseffect.Effect{weak})
	o, _, err := f.s.Hide(actor, uuid.Nil, uuid.Nil, true, unobstructedSight)
	if err != nil || o.Stealth.Outcome.Bias != -10 {
		t.Fatalf("forced attempt: %+v, error %v", o, err)
	}
	f.s.ReplaceStatusEffects(actor, []statuseffect.Effect{{ID: o.EffectID, CharacterID: actor, Kind: statuseffect.KindHidden}})
	edited, err := f.s.ReviseStealth(o.ID, action.RollCondition{Bias: 10})
	if err != nil || edited.Stealth.Outcome.Bias != 0 || edited.Stealth.Outcome.Total != 11 || !slices.Equal(edited.Stealth.Outcome.Dice, []int{7, 8}) {
		t.Fatalf("edited forced attempt: %+v, error %v", edited.Stealth, err)
	}
}

func TestReviseStealthLoadedFromEarlierMatchVersion(t *testing.T) {
	f := newSkillTestFixture(t)
	actor := f.chars[0]
	hidden := effectOf(actor, statuseffect.KindHidden, statuseffect.Params{})
	f.s.ReplaceStatusEffects(actor, []statuseffect.Effect{hidden})
	old := skilltest.Observation{
		ID: uuid.New(), MatchID: f.s.GetMatchUUID(), Kind: "stealth", ActorID: actor, EffectID: hidden.ID,
		Stealth: &skilltest.Check{
			CharacterID: actor, Subject: skilltest.Subject{Skill: enum.Stealth},
			Condition: action.RollCondition{Bias: -1, Modifier: 2},
			Attempts:  action.RollAttempts{Primary: []int{9, 6}, Extra: []int{4, 2}},
			Outcome:   &service.RollOutcome{SkillName: "Stealth", SkillValue: 3, Bias: -2, Modifier: -2, Total: 7},
		},
	}
	f.s.RememberObservation(old)
	edited, err := f.s.ReviseStealth(old.ID, action.RollCondition{Bias: 1, Modifier: 1})
	if err != nil || edited.Stealth.Outcome.Bias != 0 || edited.Stealth.Outcome.Total != 15 {
		t.Fatalf("edited historical attempt: %+v, error %v", edited.Stealth, err)
	}
}
