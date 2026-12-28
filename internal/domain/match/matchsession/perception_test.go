package matchsession_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	ms "github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	st "github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestOpenGuardBatchChainFeint(t *testing.T) {
	guard := []se.Effect{{Kind: se.KindOpenGuard}}
	f := newChainFixture(t)
	f.s.ReplaceStatusEffects(f.chars[0], guard)
	req := f.simpleRequest(skillSubject(enum.Smell), 0)
	req.Passive = true
	_, checks := f.request(t, req)
	if checks[0].Outcome.Bias != -1 || f.src.rolls != 3 {
		t.Fatalf("batch: %+v", checks[0].Outcome)
	}
	req.Shared.Bias = intPtr(1)
	_, checks = f.request(t, req)
	if checks[0].Outcome.Bias != 0 || f.src.rolls != 3 {
		t.Fatalf("bias cancellation: %+v", checks[0].Outcome)
	}
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &ms.ChainSpec{Tests: f.subjects(enum.Hearing)}); err != nil {
		t.Fatal(err)
	}
	if c := f.s.Chain(a.GetID()).Tests[0]; c.Outcome.Bias != -1 || len(c.Attempts.Extra) != 1 {
		t.Fatalf("chain %+v", c)
	}
	r := newDuelRig(t, enum.Race)
	r.s.ReplaceStatusEffects(r.y, guard)
	r.s.SetRollSource(fixedSource{face: 4})
	atk := r.enqueue(t, r.px, fakeAttack(r.x, r.y))
	mustOpen(t, r.s)
	if c := r.s.Chain(atk.GetID()).FeintChecks[0]; c.Outcome.Bias != -1 || len(c.Attempts.Extra) != 1 || !c.Outcome.Passive {
		t.Fatalf("feint %+v", c)
	}
}

func TestResolveStealth(t *testing.T) {
	f := newChainFixture(t)
	f.src.face = 10
	check := &st.Check{CharacterID: f.chars[0], Condition: action.RollCondition{Bias: -1, Modifier: 3}}
	if err := f.s.ResolveStealth(check, skillTestNow); err != nil {
		t.Fatal(err)
	}
	if check.Subject.Skill != enum.Stealth || !check.NoDifficulty || check.Outcome.Total != 46 || !check.Outcome.IsCritical || check.Outcome.Passive || f.src.rolls != 3 {
		t.Fatalf("stealth %+v outcome %+v", check, check.Outcome)
	}
	if _, ok := check.Margin(); ok {
		t.Fatal("stealth contributed a margin")
	}
	id := check.ID
	check.Condition = action.RollCondition{Modifier: -1}
	if err := f.s.ResolveStealth(check, skillTestNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if check.Outcome.Total != 38 || f.src.rolls != 3 || check.ID != id || !check.ResolvedAt.Equal(skillTestNow) {
		t.Fatalf("edit %+v rolls=%d", check, f.src.rolls)
	}
}

func TestResolvePerceptionExamples(t *testing.T) {
	f := newChainFixture(t)
	for _, tc := range []struct {
		sense                        enum.SkillName
		total, stealth, distance, dc int
		grade                        st.Grade
	}{
		{enum.Smell, 50, 45, 2, 49, st.GradePresence}, {enum.Smell, 50, 45, 4, 53, st.GradeNone},
		{enum.Tact, 40, 35, 1, 35, st.GradeDirection}, {enum.Tact, 40, 35, 2, 41, st.GradeNone},
		{enum.Vision, 40, 30, 16, 38, st.GradePresence}, {enum.Hearing, 11, 11, 0, 11, st.GradePresence},
	} {
		c := &st.Check{CharacterID: f.npc, Condition: action.RollCondition{Modifier: tc.total - 11}}
		grade, err := f.s.ResolvePerception(c, ms.PerceptionTarget{CanSee: true, Sense: tc.sense, Distance: tc.distance, Difficulty: tc.stealth}, skillTestNow)
		if err != nil || grade != tc.grade || c.Difficulty.Value != tc.dc || c.Display != st.DisplaySecret || c.Public || c.Outcome.Total != tc.total || f.src.rolls != 0 {
			t.Fatalf("%+v: check %+v grade=%q err=%v", tc, c, grade, err)
		}
		if tc.sense == enum.Tact && c.Subject.Face != se.FacePreemption {
			t.Fatalf("face %s", c.Subject.Face)
		}
	}
}

func TestPerceptionSelection(t *testing.T) {
	f := newChainFixture(t)
	r := f.s.PerceptionRules()
	r.Senses[f.npc] = enum.Tact
	r.Senses[f.chars[1]] = st.BestSense
	if err := f.s.SetPerceptionRules(r); err != nil {
		t.Fatal(err)
	}
	r.Senses[f.npc] = enum.Smell
	f.raise(t, f.chars[1], enum.Hearing)
	for _, tc := range []struct {
		name    string
		id      uuid.UUID
		target  ms.PerceptionTarget
		effects []se.Effect
		want    enum.SkillName
	}{
		{"default vision", f.chars[0], ms.PerceptionTarget{CanSee: true}, nil, enum.Vision},
		{"preferred by sheet", f.npc, ms.PerceptionTarget{CanSee: true}, nil, enum.Tact},
		{"player choice", f.npc, ms.PerceptionTarget{CanSee: true, Sense: enum.Smell}, nil, enum.Smell},
		{"best uses skill", f.chars[1], ms.PerceptionTarget{CanSee: true}, nil, enum.Hearing},
		{"best tie", f.chars[0], ms.PerceptionTarget{CanSee: true, Best: true}, nil, enum.Vision},
		{"bias tie breaker", f.chars[0], ms.PerceptionTarget{CanSee: true, Best: true}, []se.Effect{{Kind: se.KindSense, Sense: se.SenseVision, Params: se.Params{Level: se.SenseImpaired, Disadvantage: 2}}}, enum.Hearing},
		{"penalty", f.chars[0], ms.PerceptionTarget{CanSee: true, Best: true}, []se.Effect{{Kind: se.KindSense, Sense: se.SenseVision, Params: se.Params{Level: se.SenseImpaired, Penalty: 3}}}, enum.Hearing},
		{"distance", f.chars[0], ms.PerceptionTarget{CanSee: true, Best: true, Distance: 4}, []se.Effect{{Kind: se.KindSense, Sense: se.SenseVision, Params: se.Params{Level: se.SenseImpaired, Penalty: 1}}}, enum.Vision},
		{"wall", f.chars[0], ms.PerceptionTarget{CanSee: true, Wall: true}, nil, enum.Smell},
		{"no sight", f.chars[0], ms.PerceptionTarget{}, nil, enum.Hearing},
		{"no sight overrides passive preference", f.npc, ms.PerceptionTarget{Wall: true}, nil, enum.Smell},
		{"no sight overrides declared sense", f.chars[0], ms.PerceptionTarget{Active: true, Wall: true, Sense: enum.Hearing}, nil, enum.Smell},
		{"unavailable", f.chars[0], ms.PerceptionTarget{CanSee: true, Best: true}, []se.Effect{{Kind: se.KindSense, Sense: se.SenseVision, Params: se.Params{Level: se.SenseNullified}}}, enum.Hearing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.s.ReplaceStatusEffects(tc.id, tc.effects)
			sub, err := f.s.SelectPerception(tc.id, tc.target, action.RollCondition{})
			if err != nil || sub.Skill != tc.want || f.src.rolls != 0 {
				t.Fatalf("selected %v err=%v rolls=%d", sub, err, f.src.rolls)
			}
		})
	}
}

func TestPerceptionRollMemory(t *testing.T) {
	f := newChainFixture(t)
	c := &st.Check{CharacterID: f.chars[0]}
	target := ms.PerceptionTarget{CanSee: true, Difficulty: 10}
	f.s.ReplaceStatusEffects(c.CharacterID, []se.Effect{{Kind: se.KindOpenGuard}})
	read := func(want st.Grade, rolls int) {
		t.Helper()
		got, err := f.s.ResolvePerception(c, target, skillTestNow)
		if err != nil || got != want || f.src.rolls != rolls {
			t.Fatalf("got %v %v rolls=%d, check %+v", got, err, f.src.rolls, c)
		}
	}
	read(st.GradePresence, 3)
	target.Difficulty = 11
	read(st.GradeNone, 3)
	c.Condition.Bias = 1
	read(st.GradePresence, 3)
	c.Condition.Bias = 0
	read(st.GradeNone, 3)
	target.Active = true
	c = &st.Check{CharacterID: f.npc}
	read(st.GradeNone, 5)
	target.Difficulty = -10
	read(st.GradeExact, 5)
	f.s.ReplaceStatusEffects(f.npc, []se.Effect{{Kind: se.KindStunned}})
	target.Best = true
	read(st.GradeNone, 5)
	if !c.Outcome.AutoFailed || !slices.Equal(c.AutoFailKinds, []se.Kind{se.KindStunned}) {
		t.Fatalf("no available senses: %+v", c)
	}
}

func TestPerceptionCustomRulesAndInvalidRequests(t *testing.T) {
	f := newChainFixture(t)
	r := f.s.PerceptionRules()
	r.Cuts = [3]int{1, 2, 3}
	r.Steps[2] = 1
	r.Walls[1] = 2
	if err := f.s.SetPerceptionRules(r); err != nil {
		t.Fatal(err)
	}
	c := &st.Check{CharacterID: f.npc}
	got, err := f.s.ResolvePerception(c, ms.PerceptionTarget{Distance: 2, Wall: true, Difficulty: 5, Sense: enum.Smell}, skillTestNow)
	if err != nil || got != st.GradeExact || c.Difficulty.Value != 8 {
		t.Fatalf("custom rules %v %v %+v", got, err, c)
	}
	r.Senses[uuid.New()] = enum.Vision
	if err := f.s.SetPerceptionRules(r); !errors.Is(err, ms.ErrCharSheetNotFound) {
		t.Fatalf("unknown sheet %v", err)
	}
	for _, target := range []ms.PerceptionTarget{{Active: true, Sense: enum.Taste}, {Active: true, Distance: -1}} {
		if _, err := f.s.ResolvePerception(c, target, skillTestNow); err == nil || f.src.rolls != 0 {
			t.Fatalf("invalid %+v %v", target, err)
		}
	}
}

func TestActivePerceptionAdvantageUsesDiceEvenBelowPassiveValue(t *testing.T) {
	f := newSkillTestFixture(t, 1, 2, 3)
	c := &st.Check{CharacterID: f.npc, Condition: action.RollCondition{Bias: 1}}
	grade, err := f.s.ResolvePerception(c, ms.PerceptionTarget{CanSee: true, Active: true, Difficulty: 6}, skillTestNow)
	if err != nil || grade != st.GradeNone || c.Outcome.Total != 5 || !slices.Equal(c.Outcome.Dice, []int{2, 3}) {
		t.Fatalf("rolled advantage: %+v, grade %s, err %v", c.Outcome, grade, err)
	}
}
