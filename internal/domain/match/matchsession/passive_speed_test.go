package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
)

func TestPassiveSpeedAtBattleStart(t *testing.T) {
	for _, tc := range []struct {
		name         string
		edit, biased bool
	}{
		{name: "unchanged"},
		{name: "hit edit", edit: true},
		{name: "passive with dice left by advantage", edit: true, biased: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Free)
			a := r.enqueue(t, r.px, attackOn(r.x, r.y))
			src := &countingSource{face: 8}
			r.s.SetRollSource(src)
			if tc.biased {
				editCheck(t, r.s, a, action.FieldSpeed, action.RollCondition{Bias: 1})
				if a.Speed.Result != 16 || src.rolls != 3 {
					t.Fatalf("advantage: speed %d, dice %d", a.Speed.Result, src.rolls)
				}
				editCheck(t, r.s, a, action.FieldSpeed, action.RollCondition{})
				if !slices.Equal(a.Speed.Attempts.Primary, []int{8, 8}) {
					t.Fatalf("lost previous dice: %+v", a.Speed)
				}
			}
			before := src.rolls
			setMode(t, r.s, enum.Race)
			if tc.edit {
				editCheck(t, r.s, a, action.FieldHit, action.RollCondition{Modifier: 1})
			}
			if a.Speed.Result != 11 || src.rolls != before {
				t.Fatalf("queued: speed %d, new dice %d", a.Speed.Result, src.rolls-before)
			}
			opened := mustOpen(t, r.s).ActionRef()
			if opened.Speed.Result != 11 || src.rolls != before {
				t.Fatalf("opened: speed %d, new dice %d", opened.Speed.Result, src.rolls-before)
			}
		})
	}
}
