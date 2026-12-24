package skilltest_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// chainFixture monta uma corrente; base[id] é o total do teste sem bônus.
type chainFixture struct {
	chain skilltest.Chain
	base  map[uuid.UUID]int
}

func newChain(origin skilltest.OriginKind) *chainFixture {
	return &chainFixture{
		chain: skilltest.Chain{ActionID: uuid.New(), ActorID: uuid.New(), Origin: origin},
		base:  map[uuid.UUID]int{},
	}
}

func (f *chainFixture) test(cd, base int) *skilltest.Check {
	c := &skilltest.Check{
		ID: uuid.New(), CharacterID: f.chain.ActorID,
		Difficulty: skilltest.Difficulty{Value: cd},
		State:      skilltest.StateAwaiting,
	}
	f.base[c.ID] = base
	f.chain.Tests = append(f.chain.Tests, c)
	f.chain.Steps = append(f.chain.Steps, skilltest.Step{Kind: skilltest.StepTest, TestID: c.ID})
	return c
}

func (f *chainFixture) step(k skilltest.StepKind) {
	f.chain.Steps = append(f.chain.Steps, skilltest.Step{Kind: k})
}

func (f *chainFixture) walk(now time.Time) skilltest.ChainResult {
	return f.chain.Walk(func(c *skilltest.Check, bonus int) service.RollOutcome {
		return service.RollOutcome{Total: f.base[c.ID] + bonus, Dice: []int{1}}
	}, now)
}

func TestWalkMarginPassesToAttack(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	t1 := f.test(15, 20)
	f.step(skilltest.StepAttack)
	r := f.walk(time.Now())
	if r.FinalBonus != 5 || t1.Bonus != 0 || t1.State != skilltest.StateRolled {
		t.Errorf("got %+v bonus %d", r, t1.Bonus)
	}
}

func TestWalkShortfallIsPenalty(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	f.test(15, 11)
	f.step(skilltest.StepAttack)
	if r := f.walk(time.Now()); r.FinalBonus != -4 || r.FinalSkipped {
		t.Errorf("got %+v", r)
	}
}

func TestWalkMarginSkipsMove(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	f.test(15, 20)
	f.step(skilltest.StepMove)
	f.step(skilltest.StepAttack)
	if r := f.walk(time.Now()); r.FinalBonus != 5 || r.MoveSkipped {
		t.Errorf("got %+v", r)
	}
}

func TestWalkMarginAccumulates(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	f.test(15, 20)
	t2 := f.test(20, 18)
	f.step(skilltest.StepAttack)
	r := f.walk(time.Now())
	if t2.Bonus != 5 || t2.Outcome.Total != 23 || r.FinalBonus != 3 {
		t.Errorf("t2 bonus %d total %d final %d", t2.Bonus, t2.Outcome.Total, r.FinalBonus)
	}
}

func TestWalkTenOrMoreBreaks(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	f.step(skilltest.StepMove)
	t1 := f.test(15, 5)
	f.step(skilltest.StepAttack)
	f.step(skilltest.StepInteract)
	r := f.walk(time.Now())
	if !t1.Breaks || r.BrokenAt != t1.ID || r.MoveSkipped || !r.FinalSkipped || !r.InteractSkipped {
		t.Errorf("got %+v breaks %v", r, t1.Breaks)
	}
}

func TestWalkBreakSkipsLaterTests(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	f.test(15, 5)
	t2 := f.test(10, 20)
	f.walk(time.Now())
	if t2.State != skilltest.StateSkipped || t2.Outcome != nil {
		t.Errorf("t2 state %s outcome %v", t2.State, t2.Outcome)
	}
}

func TestWalkNineShortDoesNotBreak(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	t1 := f.test(15, 6)
	f.step(skilltest.StepAttack)
	if r := f.walk(time.Now()); t1.Breaks || r.FinalBonus != -9 || r.FinalSkipped {
		t.Errorf("got %+v", r)
	}
}

func TestWalkOverrideOff(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	t1 := f.test(15, 3)
	off := false
	t1.BreaksOverride = &off
	f.step(skilltest.StepAttack)
	if r := f.walk(time.Now()); t1.Breaks || r.FinalBonus != -12 || r.FinalSkipped {
		t.Errorf("got %+v", r)
	}
}

func TestWalkOverrideOn(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	t1 := f.test(15, 12)
	on := true
	t1.BreaksOverride = &on
	f.step(skilltest.StepAttack)
	if r := f.walk(time.Now()); !t1.Breaks || !r.FinalSkipped || r.BrokenAt != t1.ID {
		t.Errorf("got %+v", r)
	}
}

func TestWalkNoDifficulty(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	f.test(15, 20)
	t2 := f.test(0, 10)
	t2.NoDifficulty = true
	f.step(skilltest.StepAttack)
	r := f.walk(time.Now())
	if t2.Bonus != 5 || r.FinalBonus != 0 || t2.Breaks {
		t.Errorf("t2 bonus %d final %d breaks %v", t2.Bonus, r.FinalBonus, t2.Breaks)
	}
}

func TestWalkReactionFinal(t *testing.T) {
	f := newChain(skilltest.OriginReaction)
	f.test(15, 18)
	f.step(skilltest.StepReaction)
	if r := f.walk(time.Now()); r.FinalBonus != 3 || r.FinalSkipped {
		t.Errorf("got %+v", r)
	}
	g := newChain(skilltest.OriginReaction)
	g.test(15, 2)
	g.step(skilltest.StepReaction)
	if r := g.walk(time.Now()); !r.FinalSkipped {
		t.Errorf("breaking chain must skip the reaction: %+v", r)
	}
}

func TestWalkAttackConsumesMargin(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	f.test(15, 20)
	f.step(skilltest.StepAttack)
	t2 := f.test(10, 10)
	f.walk(time.Now())
	if t2.Bonus != 0 {
		t.Errorf("t2 bonus %d", t2.Bonus)
	}
}

func TestWalkResolvedAtOnlyAfterHappened(t *testing.T) {
	now := time.Now()
	f := newChain(skilltest.OriginAction)
	t1 := f.test(15, 20)
	f.walk(now)
	if t1.ResolvedAt != nil {
		t.Errorf("prediction must not set ResolvedAt")
	}
	f.chain.HappenedAt = &now
	f.walk(now)
	if t1.ResolvedAt == nil || !t1.ResolvedAt.Equal(now) {
		t.Errorf("ResolvedAt = %v, want %v", t1.ResolvedAt, now)
	}
}

func TestChainCloneIsDeep(t *testing.T) {
	f := newChain(skilltest.OriginAction)
	t1 := f.test(15, 20)
	off := false
	t1.BreaksOverride = &off
	feint := &skilltest.Check{ID: uuid.New(), Outcome: &service.RollOutcome{Total: 3, Dice: []int{3}}}
	f.chain.FeintChecks = []*skilltest.Check{feint}
	f.walk(time.Now())
	cl := f.chain.Clone()
	cl.Steps[0].Kind = skilltest.StepMove
	cl.Tests[0].Outcome.Dice[0] = 99
	cl.Tests[0].Outcome.Total = 99
	*cl.Tests[0].BreaksOverride = true
	cl.FeintChecks[0].Outcome.Dice[0] = 99
	if f.chain.Steps[0].Kind != skilltest.StepTest || t1.Outcome.Total == 99 || t1.Outcome.Dice[0] == 99 ||
		*t1.BreaksOverride || feint.Outcome.Dice[0] == 99 {
		t.Errorf("clone shares state with the original")
	}
}

func TestWalkStampsResolvedAtOnSkippedTests(t *testing.T) {
	now := time.Now()
	f := newChain(skilltest.OriginAction)
	f.test(15, 5)
	t2 := f.test(10, 20)
	f.chain.HappenedAt = &now
	f.walk(now)
	if t2.State != skilltest.StateSkipped || t2.ResolvedAt == nil || !t2.ResolvedAt.Equal(now) {
		t.Errorf("skipped test: state %s resolvedAt %v, want skipped at %v", t2.State, t2.ResolvedAt, now)
	}
}

func TestChargedStrikeFailure(t *testing.T) {
	for _, tc := range []struct{ total, bonus, short int }{{35, 20, 0}, {30, 20, 0}, {26, 16, 4}, {21, 11, 9}, {20, 10, 10}, {17, 7, 13}, {4, 0, 26}} {
		f := newChain(skilltest.OriginAction)
		f.test(10, 12)
		charge := f.test(30, tc.total-2)
		charge.ChargePoints = 20
		f.step(skilltest.StepAttack)
		r := f.walk(time.Now())
		if charge.ChargeBonus != tc.bonus || charge.ChargeShortfall != tc.short || r.FinalBonus != -tc.short || r.FinalSkipped || charge.Breaks || r.BrokenAt != uuid.Nil || charge.Bonus != 2 {
			t.Errorf("total %d: charge=%+v result=%+v", tc.total, charge, r)
		}
		f.base[f.chain.Tests[0].ID] = 0
		r = f.walk(time.Now())
		if !r.FinalSkipped || charge.State != skilltest.StateSkipped || charge.ChargeBonus != 0 || charge.ChargeShortfall != 0 {
			t.Fatal("previous break must skip strike")
		}
	}
}

func TestBodyCommitment(t *testing.T) {
	for _, tc := range []struct {
		sub  skilltest.Subject
		want bool
	}{
		{skilltest.Subject{Skill: enum.Accuracy}, true},
		{skilltest.Subject{Skill: enum.Repel}, true},
		{skilltest.Subject{Skill: enum.Acrobatics}, true},
		{skilltest.Subject{Skill: enum.Heal}, true},
		{skilltest.Subject{Skill: enum.Vision}, false},
		{skilltest.Subject{Skill: enum.Hearing}, false},
		{skilltest.Subject{Skill: enum.Smell}, false},
		{skilltest.Subject{Skill: enum.Taste}, false},
		{skilltest.Subject{Skill: enum.Tact}, false},
		{skilltest.Subject{Skill: enum.Tact, Face: statuseffect.FaceTouch}, false},
		{skilltest.Subject{Skill: enum.Tact, Face: statuseffect.FacePreemption}, false},
		{skilltest.Subject{Skill: enum.Tact, Face: statuseffect.FaceBalance}, true},
		{skilltest.Subject{Skill: enum.Focus}, false},
		{skilltest.Subject{Attribute: enum.Sense}, true},
		{skilltest.Subject{Attribute: enum.Strength}, true},
		{skilltest.Subject{Attribute: enum.Judgment}, false},
		{skilltest.Subject{Attribute: enum.Flame}, false},
	} {
		t.Run(tc.sub.Name()+string(tc.sub.Face), func(t *testing.T) {
			if got := tc.sub.CommitsBody(); got != tc.want {
				t.Errorf("CommitsBody(%+v) = %t, want %t", tc.sub, got, tc.want)
			}
		})
	}
}
