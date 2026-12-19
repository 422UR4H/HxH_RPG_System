package match_test

import (
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func intp(n int) *int { return &n }

func TestStatusEffectsUC_SumOnReapply(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	uc := appmatch.NewStatusEffectsUC()
	bleeding := statuseffect.Draft{Kind: statuseffect.KindBleeding}

	t.Run("batch: who has it sums as edited, who lacks it gets it applied", func(t *testing.T) {
		f := newSESession(t)
		mustApply(t, uc, f, f.pc1, bleeding, now)
		existing := f.s.StatusEffectsOf(f.pc1)[0]
		ch, err := uc.Apply(f.s, f.master, f.master,
			appmatch.ApplyStatusEffectInput{CharacterIDs: []uuid.UUID{f.pc1, f.pc2}, Draft: bleeding}, now)
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if len(ch.Characters) != 2 || len(ch.Writes) != 2 {
			t.Fatalf("characters=%v writes=%d", ch.Characters, len(ch.Writes))
		}
		if w := ch.Writes[0]; w.Event.Change != statuseffect.ChangeEdited || w.Effect.ID != existing.ID || w.Effect.Params.Intensity != 20 {
			t.Errorf("sum write = %+v", w)
		}
		if w := ch.Writes[1]; w.Event.Change != statuseffect.ChangeApplied || w.Effect.CharacterID != f.pc2 {
			t.Errorf("apply write = %+v", w)
		}
		if got := f.s.StatusEffectsOf(f.pc1); len(got) != 1 || got[0].Params.Intensity != 20 {
			t.Errorf("session pc1 = %+v", got)
		}
	})

	t.Run("stunned without points on an existing stunned changes nothing", func(t *testing.T) {
		f := newSESession(t)
		mustApply(t, uc, f, f.pc1, statuseffect.Draft{Kind: statuseffect.KindStunned, Params: statuseffect.ParamsInput{Points: intp(5)}}, now)
		ch, err := uc.Apply(f.s, f.master, f.master,
			appmatch.ApplyStatusEffectInput{CharacterIDs: []uuid.UUID{f.pc1}, Draft: statuseffect.Draft{Kind: statuseffect.KindStunned}}, now)
		if err != nil || len(ch.Characters) != 0 || len(ch.Writes) != 0 {
			t.Fatalf("err=%v change=%+v", err, ch)
		}
		if got := f.s.StatusEffectsOf(f.pc1); len(got) != 1 || got[0].Params.Points != 5 {
			t.Errorf("session = %+v", got)
		}
	})
}

func TestStatusEffectsUC_EditToZero(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	uc := appmatch.NewStatusEffectsUC()

	for _, tt := range []struct {
		name    string
		reserve int
	}{
		{name: "reserve 7 reports the last discount", reserve: 7},
		{name: "reserve 3 reports nothing", reserve: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newSESession(t)
			mustApply(t, uc, f, f.pc1, statuseffect.Draft{Kind: statuseffect.KindPoisoned}, now)
			cur := f.s.StatusEffectsOf(f.pc1)
			cur[0].Params.Reserve = tt.reserve
			f.s.ReplaceStatusEffects(f.pc1, cur)

			ch, err := uc.Edit(f.s, f.master, f.master, cur[0].ID,
				statuseffect.Patch{Params: &statuseffect.ParamsInput{Intensity: intp(0)}}, now)
			if err != nil {
				t.Fatalf("Edit: %v", err)
			}
			if len(ch.Writes) != 1 || !ch.Writes[0].Delete || ch.Writes[0].Event.Change != statuseffect.ChangeRemoved ||
				ch.Writes[0].Effect.Params.Intensity != 0 {
				t.Fatalf("writes = %+v", ch.Writes)
			}
			if len(f.s.StatusEffectsOf(f.pc1)) != 0 {
				t.Error("effect still in the session")
			}
			want := 0
			if tt.reserve >= 5 {
				want = 1
			}
			if ch.LastDiscount[f.pc1] != want || (want == 0 && ch.LastDiscount != nil) {
				t.Errorf("LastDiscount = %v, want %d", ch.LastDiscount, want)
			}
		})
	}
}
