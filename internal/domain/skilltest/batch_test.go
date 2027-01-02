package skilltest_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestDamageRaw(t *testing.T) {
	tests := []struct {
		name string
		d    skilltest.Damage
		want int
	}{
		{"fixed only", skilltest.Damage{Fixed: 5}, 5},
		{"fixed plus rolled", skilltest.Damage{Fixed: 2, Dice: []enum.DieSides{enum.D6, enum.D6}, Rolled: []int{4, 3}}, 9},
		{"dice not rolled yet", skilltest.Damage{Fixed: 2, Dice: []enum.DieSides{enum.D6}}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.d.Raw(); got != tt.want {
				t.Errorf("Raw = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestBatchCheckAndConcluded(t *testing.T) {
	a, b := &skilltest.Check{ID: uuid.New()}, &skilltest.Check{ID: uuid.New()}
	batch := &skilltest.Batch{Checks: []*skilltest.Check{a, b}}
	if batch.Check(b.ID) != b {
		t.Error("Check must return the check with that id")
	}
	if batch.Check(uuid.New()) != nil {
		t.Error("Check of an unknown id must be nil")
	}
	if batch.Concluded() {
		t.Error("a batch without ConcludedAt is open")
	}
	now := time.Now()
	batch.ConcludedAt = &now
	if !batch.Concluded() {
		t.Error("a batch with ConcludedAt is concluded")
	}
}

func fullBatch() *skilltest.Batch {
	turn := uuid.New()
	missing := true
	resolved := time.Now()
	concluded := time.Now()
	against := uuid.New()
	recoveryLevel := 3
	check := &skilltest.Check{
		Against: &against,
		ID:      uuid.New(), CharacterID: uuid.New(),
		Origin:     skilltest.Origin{Kind: skilltest.OriginRequest, BatchID: uuid.New()},
		Subject:    skilltest.Subject{Skill: enum.Acrobatics},
		Difficulty: skilltest.Difficulty{Value: 10, Dice: []enum.DieSides{enum.D6}, Rolled: []int{4}},
		Condition:  action.RollCondition{Bias: 1},
		Failure: skilltest.Failure{
			Statuses: []se.Draft{{Kind: se.KindProne}, {
				Kind: se.KindInjured,
				Params: se.ParamsInput{
					RecoveryTest: &se.TestRef{Skill: enum.Tenacity},
					InjuryLevels: map[se.Domain]int{se.DomainAttack: recoveryLevel},
				},
			}, {Kind: se.KindFreezing, Params: se.ParamsInput{Cold: &se.ColdState{Mode: "cold", IntervalSeconds: 17}}}},
			Damage: &skilltest.Damage{Fixed: 1, Dice: []enum.DieSides{enum.D8}, Rolled: []int{5}},
		},
		Attempts:      action.RollAttempts{Primary: []int{3, 4}, Extra: []int{6}},
		State:         skilltest.StateRolled,
		SwapTo:        &skilltest.Subject{Skill: enum.Feint},
		Outcome:       &service.RollOutcome{Total: 12, Dice: []int{4}, Rolled: []int{4, 6}},
		AutoFailKinds: []se.Kind{se.KindStunned}, AutoFailEffectIDs: []uuid.UUID{uuid.New()},
		Consequence: &skilltest.Consequence{
			Applied: []uuid.UUID{uuid.New()}, Skipped: []se.Kind{se.KindProne},
			Damage: &skilltest.DamageResult{Raw: 6, DefenseRoll: &service.RollOutcome{Total: 2, Dice: []int{2}}},
		},
		Viewers:    []skilltest.Viewer{{PlayerID: uuid.New(), GrantedAt: resolved}},
		ResolvedAt: &resolved,
	}
	return &skilltest.Batch{
		ID: uuid.New(), TurnID: &turn, Checks: []*skilltest.Check{check},
		ConcludedAt: &concluded, RollMissing: &missing, Version: 3,
	}
}

func TestBatchCloneIsDeep(t *testing.T) {
	orig := fullBatch()
	origTurn := *orig.TurnID
	clone := orig.Clone()

	if clone.Version != 3 || clone.ID != orig.ID {
		t.Fatalf("clone lost scalar fields: %+v", clone)
	}
	oc, cc := orig.Checks[0], clone.Checks[0]
	if oc == cc {
		t.Fatal("the clone must not share Check pointers")
	}

	// Escreve em tudo no clone; o original não pode mudar.
	*clone.TurnID = uuid.New()
	*clone.RollMissing = false
	*clone.ConcludedAt = time.Time{}
	clone.Checks = append(clone.Checks, &skilltest.Check{})
	cc.Difficulty.Dice[0] = enum.D20
	cc.Difficulty.Rolled[0] = 99
	cc.Failure.Statuses[0].Kind = se.KindPoisoned
	cc.Failure.Damage.Dice[0] = enum.D12
	cc.Failure.Damage.Rolled[0] = 99
	cc.Failure.Damage.Fixed = 99
	cc.Attempts.Primary[0] = 99
	cc.Attempts.Extra[0] = 99
	cc.SwapTo.Skill = enum.Stealth
	cc.Outcome.Total = 99
	cc.Outcome.Dice[0] = 99
	cc.Outcome.Rolled[0] = 99
	cc.AutoFailKinds[0] = se.KindDead
	cc.AutoFailEffectIDs[0] = uuid.Nil
	cc.Consequence.Applied[0] = uuid.Nil
	cc.Consequence.Skipped[0] = se.KindDead
	cc.Consequence.Damage.Raw = 99
	cc.Consequence.Damage.DefenseRoll.Total = 99
	cc.Consequence.Damage.DefenseRoll.Dice[0] = 99
	cc.Viewers[0].PlayerID = uuid.Nil
	*cc.ResolvedAt = time.Time{}
	*cc.Against = uuid.Nil
	cc.Failure.Statuses[1].Params.RecoveryTest.Skill = enum.Heal
	cc.Failure.Statuses[1].Params.InjuryLevels[se.DomainAttack] = 9
	cc.Failure.Statuses[2].Params.Cold.IntervalSeconds = 9

	if len(orig.Checks) != 1 || *orig.TurnID != origTurn || orig.RollMissing == nil || !*orig.RollMissing {
		t.Error("batch level fields aliased")
	}
	if orig.ConcludedAt.IsZero() {
		t.Error("ConcludedAt aliased")
	}
	switch {
	case oc.Difficulty.Dice[0] != enum.D6 || oc.Difficulty.Rolled[0] != 4:
		t.Error("Difficulty slices aliased")
	case oc.Failure.Statuses[0].Kind != se.KindProne:
		t.Error("Failure.Statuses aliased")
	case oc.Failure.Damage.Dice[0] != enum.D8 || oc.Failure.Damage.Rolled[0] != 5 || oc.Failure.Damage.Fixed != 1:
		t.Error("Failure.Damage aliased")
	case oc.Attempts.Primary[0] != 3 || oc.Attempts.Extra[0] != 6:
		t.Error("Attempts aliased")
	case oc.SwapTo.Skill != enum.Feint:
		t.Error("SwapTo aliased")
	case oc.Outcome.Total != 12 || oc.Outcome.Dice[0] != 4 || oc.Outcome.Rolled[0] != 4:
		t.Error("Outcome aliased")
	case oc.AutoFailKinds[0] != se.KindStunned:
		t.Error("AutoFailKinds aliased")
	case oc.AutoFailEffectIDs[0] == uuid.Nil:
		t.Error("AutoFailEffectIDs aliased")
	case oc.Consequence.Applied[0] == uuid.Nil || oc.Consequence.Skipped[0] != se.KindProne:
		t.Error("Consequence slices aliased")
	case oc.Consequence.Damage.Raw != 6 || oc.Consequence.Damage.DefenseRoll.Total != 2 ||
		oc.Consequence.Damage.DefenseRoll.Dice[0] != 2:
		t.Error("Consequence.Damage aliased")
	case oc.Viewers[0].PlayerID == uuid.Nil:
		t.Error("Viewers aliased")
	case oc.ResolvedAt.IsZero():
		t.Error("ResolvedAt aliased")
	case *oc.Against == uuid.Nil:
		t.Error("Against aliased")
	case oc.Failure.Statuses[1].Params.RecoveryTest.Skill != enum.Tenacity:
		t.Error("Failure.Statuses RecoveryTest aliased")
	case oc.Failure.Statuses[2].Params.Cold.IntervalSeconds != 17:
		t.Error("Failure.Statuses Cold aliased")
	case oc.Failure.Statuses[1].Params.InjuryLevels[se.DomainAttack] != 3:
		t.Error("Failure.Statuses InjuryLevels aliased")
	}
}

func TestBatchCloneKeepsNilsNil(t *testing.T) {
	clone := (&skilltest.Batch{Checks: []*skilltest.Check{{}}}).Clone()
	c := clone.Checks[0]
	if clone.TurnID != nil || clone.ConcludedAt != nil || clone.RollMissing != nil ||
		c.SwapTo != nil || c.Outcome != nil || c.Consequence != nil || c.ResolvedAt != nil || c.Failure.Damage != nil {
		t.Errorf("nil pointers must stay nil: %+v", c)
	}
}
