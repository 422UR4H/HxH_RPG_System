package skilltest_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	st "github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func TestPerceptionGrade(t *testing.T) {
	for _, tc := range []struct {
		margin int
		want   st.Grade
	}{
		{-1, st.GradeNone}, {0, st.GradePresence}, {4, st.GradePresence}, {5, st.GradeDirection},
		{9, st.GradeDirection}, {10, st.GradeDistance}, {14, st.GradeDistance}, {15, st.GradeExact}, {100, st.GradeExact},
	} {
		if got := st.PerceptionGrade(tc.margin, st.DefaultPerceptionRules().Cuts); got != tc.want {
			t.Errorf("margin %d: got %q want %q", tc.margin, got, tc.want)
		}
	}
	if got := st.PerceptionGrade(3, [3]int{1, 2, 3}); got != st.GradeExact {
		t.Errorf("custom cuts = %q", got)
	}
}

func TestPerceptionRules(t *testing.T) {
	for _, cuts := range [][3]int{{0, 1, 2}, {-5, 4, 5}, {2, 2, 3}, {5, 10, 10}, {5, 4, 7}, {5, 9, 8}} {
		rules := st.DefaultPerceptionRules()
		rules.Cuts = cuts
		if rules.Validate() == nil {
			t.Errorf("accepted %v", cuts)
		}
	}
	for _, modify := range []func(*st.PerceptionRules){
		func(r *st.PerceptionRules) { r.Steps[2] = -1 },
		func(r *st.PerceptionRules) { r.Walls[0] = -1 },
		func(r *st.PerceptionRules) { r.Senses[uuid.New()] = enum.Taste },
		func(r *st.PerceptionRules) { r.Senses[uuid.Nil] = enum.Hearing },
	} {
		rules := st.DefaultPerceptionRules()
		modify(&rules)
		if rules.Validate() == nil {
			t.Errorf("accepted %+v", rules)
		}
	}
}

func TestPerceptionDifficulty(t *testing.T) {
	r := st.DefaultPerceptionRules()
	for _, tc := range []struct {
		distance int
		want     [4]int
	}{
		{0, [4]int{}}, {1, [4]int{}}, {2, [4]int{2, 3, 4, 6}}, {3, [4]int{2, 3, 4, 6}},
		{4, [4]int{4, 6, 8, 12}}, {7, [4]int{4, 6, 8, 12}}, {8, [4]int{6, 9, 12, 18}}, {15, [4]int{6, 9, 12, 18}},
		{16, [4]int{8, 12, 16, 24}}, {1024, [4]int{20, 30, 40, 60}},
	} {
		for i, sense := range []enum.SkillName{enum.Vision, enum.Hearing, enum.Smell, enum.Tact} {
			if got := r.Increase(sense, tc.distance, false); got != tc.want[i] {
				t.Errorf("distance %d %s: %d", tc.distance, sense, got)
			}
		}
	}
	for sense, want := range map[enum.SkillName]int{enum.Hearing: 13, enum.Smell: 9, enum.Tact: 16} {
		if got := r.Increase(sense, 2, true); got != want {
			t.Errorf("wall %s: %d", sense, got)
		}
	}
}
