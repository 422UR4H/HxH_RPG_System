package statuseffect_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

var fixedNow = time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)

func counterID() func() uuid.UUID {
	n := byte(0)
	return func() uuid.UUID {
		n++
		return uuid.UUID{15: n}
	}
}

func kinds(es []statuseffect.Effect) []statuseffect.Kind {
	out := make([]statuseffect.Kind, 0, len(es))
	for _, e := range es {
		out = append(out, e.Kind)
	}
	return out
}

func mustApply(t *testing.T, cur []statuseffect.Effect, char uuid.UUID, d statuseffect.Draft, newID func() uuid.UUID) []statuseffect.Effect {
	t.Helper()
	next, _, _, err := statuseffect.Apply(cur, char, d, newID, fixedNow)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return next
}

func TestApply(t *testing.T) {
	char := uuid.New()
	stunned := statuseffect.Draft{Kind: statuseffect.KindStunned, Params: statuseffect.ParamsInput{Points: ip(2)}}
	sense := func(s statuseffect.Sense) statuseffect.Draft {
		return statuseffect.Draft{Kind: statuseffect.KindSense, Sense: s,
			Params: statuseffect.ParamsInput{Level: statuseffect.SenseNullified}}
	}
	weak := func(a statuseffect.Aptitude) statuseffect.Draft {
		return statuseffect.Draft{Kind: statuseffect.KindWeakened, Aptitude: a}
	}

	t.Run("adds a normalized effect", func(t *testing.T) {
		aud := &statuseffect.Audience{Everyone: true}
		d := statuseffect.Draft{Kind: statuseffect.KindBleeding, Audience: aud}
		next, added, _, err := statuseffect.Apply(nil, char, d, counterID(), fixedNow)
		if err != nil {
			t.Fatal(err)
		}
		if len(next) != 1 || len(added) != 1 {
			t.Fatalf("next=%d added=%d", len(next), len(added))
		}
		e := added[0]
		if e.CharacterID != char || e.Kind != statuseffect.KindBleeding || e.Params.Intensity != 10 {
			t.Errorf("unexpected effect %+v", e)
		}
		if e.ID == uuid.Nil || !e.AppliedAt.Equal(fixedNow) || !e.UpdatedAt.Equal(fixedNow) {
			t.Errorf("id/timestamps wrong: %+v", e)
		}
		if e.Audience == nil || !e.Audience.Everyone {
			t.Errorf("audience not stored")
		}
	})
	t.Run("refuses the same identity", func(t *testing.T) {
		// O Atordoado soma ao reaplicar (reapply_test.go); o Paralisado continua recusado.
		paralyzed := statuseffect.Draft{Kind: statuseffect.KindParalyzed, Params: statuseffect.ParamsInput{Points: ip(2)}}
		cur := mustApply(t, nil, char, paralyzed, counterID())
		next, _, _, err := statuseffect.Apply(cur, char, paralyzed, counterID(), fixedNow)
		if !errors.Is(err, statuseffect.ErrAlreadyApplied) || next != nil {
			t.Fatalf("err=%v next=%v", err, next)
		}
	})
	t.Run("different senses coexist", func(t *testing.T) {
		cur := mustApply(t, nil, char, sense(statuseffect.SenseVision), counterID())
		next, _, _, err := statuseffect.Apply(cur, char, sense(statuseffect.SenseHearing), counterID(), fixedNow)
		if err != nil || len(next) != 2 {
			t.Fatalf("err=%v len=%d", err, len(next))
		}
	})
	t.Run("same sense refused", func(t *testing.T) {
		cur := mustApply(t, nil, char, sense(statuseffect.SenseVision), counterID())
		_, _, _, err := statuseffect.Apply(cur, char, sense(statuseffect.SenseVision), counterID(), fixedNow)
		if !errors.Is(err, statuseffect.ErrAlreadyApplied) {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("one weakened per aptitude", func(t *testing.T) {
		cur := mustApply(t, nil, char, weak(statuseffect.AptitudePhysical), counterID())
		if _, _, _, err := statuseffect.Apply(cur, char, weak(statuseffect.AptitudePhysical), counterID(), fixedNow); !errors.Is(err, statuseffect.ErrAlreadyApplied) {
			t.Fatalf("same aptitude: %v", err)
		}
		if _, _, _, err := statuseffect.Apply(cur, char, weak(statuseffect.AptitudeMental), counterID(), fixedNow); err != nil {
			t.Fatalf("other aptitude: %v", err)
		}
	})
	t.Run("unconscious brings prone", func(t *testing.T) {
		next, added, _, err := statuseffect.Apply(nil, char, statuseffect.Draft{Kind: statuseffect.KindUnconscious}, counterID(), fixedNow)
		if err != nil {
			t.Fatal(err)
		}
		want := []statuseffect.Kind{statuseffect.KindUnconscious, statuseffect.KindProne}
		if !reflect.DeepEqual(kinds(added), want) || len(next) != 2 {
			t.Fatalf("added=%v next=%d", kinds(added), len(next))
		}
		p := added[1]
		if p.CharacterID != char || p.Alias != "" || p.Audience != nil || p.ID == added[0].ID {
			t.Errorf("prone not default: %+v", p)
		}
	})
	t.Run("unconscious keeps an existing prone", func(t *testing.T) {
		cur := mustApply(t, nil, char, statuseffect.Draft{Kind: statuseffect.KindProne}, counterID())
		next, added, _, err := statuseffect.Apply(cur, char, statuseffect.Draft{Kind: statuseffect.KindUnconscious}, counterID(), fixedNow)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(kinds(added), []statuseffect.Kind{statuseffect.KindUnconscious}) || len(next) != 2 {
			t.Fatalf("added=%v next=%d", kinds(added), len(next))
		}
	})
	t.Run("alias over 60 runes refused", func(t *testing.T) {
		d := statuseffect.Draft{Kind: statuseffect.KindProne, Alias: strings.Repeat("é", 61)}
		if _, _, _, err := statuseffect.Apply(nil, char, d, counterID(), fixedNow); !errors.Is(err, statuseffect.ErrInvalidParams) {
			t.Fatalf("err=%v", err)
		}
		d.Alias = strings.Repeat("é", 60)
		if _, _, _, err := statuseffect.Apply(nil, char, d, counterID(), fixedNow); err != nil {
			t.Fatalf("60 runes: %v", err)
		}
	})
	t.Run("alias is trimmed", func(t *testing.T) {
		_, added, _, err := statuseffect.Apply(nil, char, statuseffect.Draft{Kind: statuseffect.KindProne, Alias: "  Tropeçou  "}, counterID(), fixedNow)
		if err != nil || added[0].Alias != "Tropeçou" {
			t.Fatalf("err=%v alias=%q", err, added[0].Alias)
		}
	})
	t.Run("does not mutate the input slice", func(t *testing.T) {
		cur := mustApply(t, nil, char, stunned, counterID())
		cur = append(make([]statuseffect.Effect, 0, 10), cur...)
		snapshot := []statuseffect.Effect{cur[0].Clone()}
		next, _, _, err := statuseffect.Apply(cur, char, statuseffect.Draft{Kind: statuseffect.KindProne}, counterID(), fixedNow)
		if err != nil || len(next) != 2 {
			t.Fatal(err)
		}
		if len(cur) != 1 || !reflect.DeepEqual(cur[0], snapshot[0]) {
			t.Errorf("input mutated")
		}
		if cur[:2][1].Kind != "" {
			t.Errorf("shared backing array was written")
		}
	})
}

func TestApply_BringAlong(t *testing.T) {
	char := uuid.New()
	unconscious := func(bring map[statuseffect.Kind]bool) statuseffect.Draft {
		return statuseffect.Draft{Kind: statuseffect.KindUnconscious, BringAlong: bring}
	}
	tests := []struct {
		name    string
		draft   statuseffect.Draft
		want    []statuseffect.Kind
		wantMsg string
	}{
		{name: "prone false brings only the unconscious",
			draft: unconscious(map[statuseffect.Kind]bool{statuseffect.KindProne: false}),
			want:  []statuseffect.Kind{statuseffect.KindUnconscious}},
		{name: "absent brings both", draft: unconscious(nil),
			want: []statuseffect.Kind{statuseffect.KindUnconscious, statuseffect.KindProne}},
		{name: "prone true brings both",
			draft: unconscious(map[statuseffect.Kind]bool{statuseffect.KindProne: true}),
			want:  []statuseffect.Kind{statuseffect.KindUnconscious, statuseffect.KindProne}},
		{name: "a kind the unconscious does not bring",
			draft:   unconscious(map[statuseffect.Kind]bool{statuseffect.KindStunned: false}),
			wantMsg: "Esse efeito não traz Atordoado."},
		{name: "bringAlong on a kind that brings nothing",
			draft:   statuseffect.Draft{Kind: statuseffect.KindProne, BringAlong: map[statuseffect.Kind]bool{statuseffect.KindProne: true}},
			wantMsg: "Esse efeito não traz Caído."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next, added, _, err := statuseffect.Apply(nil, char, tt.draft, counterID(), fixedNow)
			if tt.wantMsg != "" {
				if !errors.Is(err, statuseffect.ErrInvalidParams) || err.Error() != tt.wantMsg || next != nil {
					t.Fatalf("want ErrInvalidParams %q, got %v (next=%v)", tt.wantMsg, err, next)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(kinds(added), tt.want) || len(next) != len(tt.want) {
				t.Fatalf("added=%v next=%d, want %v", kinds(added), len(next), tt.want)
			}
		})
	}
}

func TestBringsAlong(t *testing.T) {
	if got := statuseffect.BringsAlong(statuseffect.KindUnconscious); !reflect.DeepEqual(got, []statuseffect.Kind{statuseffect.KindProne}) {
		t.Errorf("unconscious brings %v, want [prone]", got)
	}
	if got := statuseffect.BringsAlong(statuseffect.KindProne); len(got) != 0 {
		t.Errorf("prone brings %v, want nothing", got)
	}
}

func TestApply_RestrainedHolderSelf(t *testing.T) {
	char := uuid.New()
	other := uuid.New()
	held := func(holder uuid.UUID) statuseffect.Draft {
		return statuseffect.Draft{Kind: statuseffect.KindRestrained, Params: statuseffect.ParamsInput{
			RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder}}
	}
	const wantMsg = "Um personagem não segura a si mesmo."

	t.Run("apply refuses the character holding itself", func(t *testing.T) {
		next, _, _, err := statuseffect.Apply(nil, char, held(char), counterID(), fixedNow)
		if !errors.Is(err, statuseffect.ErrInvalidParams) || err.Error() != wantMsg || next != nil {
			t.Fatalf("err=%v next=%v", err, next)
		}
	})
	t.Run("apply accepts another holder", func(t *testing.T) {
		_, added, _, err := statuseffect.Apply(nil, char, held(other), counterID(), fixedNow)
		if err != nil || added[0].Params.HolderID == nil || *added[0].Params.HolderID != other {
			t.Fatalf("err=%v added=%+v", err, added)
		}
	})
	t.Run("edit refuses the character holding itself", func(t *testing.T) {
		cur := mustApply(t, nil, char, statuseffect.Draft{Kind: statuseffect.KindRestrained}, counterID())
		in := held(char).Params
		next, _, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{Params: &in}, fixedNow)
		if !errors.Is(err, statuseffect.ErrInvalidParams) || err.Error() != wantMsg || next != nil {
			t.Fatalf("err=%v next=%v", err, next)
		}
	})
}

func TestEdit(t *testing.T) {
	char := uuid.New()
	later := fixedNow.Add(time.Hour)
	base := func(t *testing.T) []statuseffect.Effect {
		return mustApply(t, nil, char, statuseffect.Draft{
			Kind: statuseffect.KindStunned, Alias: "Zonzo", Audience: &statuseffect.Audience{Everyone: true},
			Params: statuseffect.ParamsInput{Points: ip(2)},
		}, counterID())
	}

	t.Run("replaces params whole", func(t *testing.T) {
		cur := base(t)
		next, edited, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{Params: &statuseffect.ParamsInput{Points: ip(5)}}, later)
		if err != nil {
			t.Fatal(err)
		}
		if edited.Params.Points != 5 || !edited.UpdatedAt.Equal(later) || !edited.AppliedAt.Equal(fixedNow) {
			t.Errorf("edited=%+v", edited)
		}
		if next[0].Params.Points != 5 || cur[0].Params.Points != 2 {
			t.Errorf("next/cur wrong")
		}
	})
	t.Run("nil params keep params", func(t *testing.T) {
		cur := base(t)
		alias := "Novo"
		_, edited, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{Alias: &alias}, later)
		if err != nil || edited.Params.Points != 2 || edited.Alias != "Novo" {
			t.Fatalf("err=%v edited=%+v", err, edited)
		}
	})
	t.Run("empty alias clears", func(t *testing.T) {
		cur := base(t)
		empty := "  "
		_, edited, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{Alias: &empty}, later)
		if err != nil || edited.Alias != "" {
			t.Fatalf("err=%v alias=%q", err, edited.Alias)
		}
	})
	t.Run("set audience nil returns to default", func(t *testing.T) {
		cur := base(t)
		_, edited, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{SetAudience: true}, later)
		if err != nil || edited.Audience != nil {
			t.Fatalf("err=%v audience=%v", err, edited.Audience)
		}
	})
	t.Run("invalid params leave the set untouched", func(t *testing.T) {
		cur := base(t)
		before := cur[0].Clone()
		next, _, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{Params: &statuseffect.ParamsInput{Points: ip(0)}}, later)
		if !errors.Is(err, statuseffect.ErrInvalidParams) || next != nil {
			t.Fatalf("err=%v next=%v", err, next)
		}
		if !reflect.DeepEqual(cur[0], before) {
			t.Errorf("set mutated")
		}
	})
	t.Run("unknown id", func(t *testing.T) {
		if _, _, _, _, err := statuseffect.Edit(base(t), uuid.New(), statuseffect.Patch{}, later); !errors.Is(err, statuseffect.ErrNotFound) {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestRemove(t *testing.T) {
	char := uuid.New()
	unconscious := func(t *testing.T) []statuseffect.Effect {
		return mustApply(t, nil, char, statuseffect.Draft{Kind: statuseffect.KindUnconscious}, counterID())
	}
	find := func(es []statuseffect.Effect, k statuseffect.Kind) statuseffect.Effect {
		for _, e := range es {
			if e.Kind == k {
				return e
			}
		}
		t.Fatalf("kind %s not found", k)
		return statuseffect.Effect{}
	}

	t.Run("removes by id", func(t *testing.T) {
		cur := mustApply(t, nil, char, statuseffect.Draft{Kind: statuseffect.KindProne}, counterID())
		next, removed, err := statuseffect.Remove(cur, cur[0].ID)
		if err != nil || len(next) != 0 || removed.ID != cur[0].ID || len(cur) != 1 {
			t.Fatalf("err=%v next=%d", err, len(next))
		}
	})
	t.Run("removing prone keeps unconscious", func(t *testing.T) {
		cur := unconscious(t)
		next, _, err := statuseffect.Remove(cur, find(cur, statuseffect.KindProne).ID)
		if err != nil || !reflect.DeepEqual(kinds(next), []statuseffect.Kind{statuseffect.KindUnconscious}) {
			t.Fatalf("err=%v next=%v", err, kinds(next))
		}
	})
	t.Run("removing unconscious keeps prone", func(t *testing.T) {
		cur := unconscious(t)
		next, _, err := statuseffect.Remove(cur, find(cur, statuseffect.KindUnconscious).ID)
		if err != nil || !reflect.DeepEqual(kinds(next), []statuseffect.Kind{statuseffect.KindProne}) {
			t.Fatalf("err=%v next=%v", err, kinds(next))
		}
	})
	t.Run("unknown id", func(t *testing.T) {
		if _, _, err := statuseffect.Remove(unconscious(t), uuid.New()); !errors.Is(err, statuseffect.ErrNotFound) {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestInvalidAudienceRefused(t *testing.T) {
	char := uuid.New()
	bad := &statuseffect.Audience{Everyone: true, Players: []uuid.UUID{uuid.New()}}

	t.Run("invalid audience refused on apply", func(t *testing.T) {
		next, added, _, err := statuseffect.Apply(nil, char, statuseffect.Draft{Kind: statuseffect.KindProne, Audience: bad}, counterID(), fixedNow)
		if !errors.Is(err, statuseffect.ErrInvalidAudience) || next != nil || added != nil {
			t.Fatalf("err=%v next=%v added=%v", err, next, added)
		}
	})
	t.Run("invalid audience refused on edit", func(t *testing.T) {
		cur := mustApply(t, nil, char, statuseffect.Draft{Kind: statuseffect.KindProne}, counterID())
		next, _, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{SetAudience: true, Audience: bad}, fixedNow)
		if !errors.Is(err, statuseffect.ErrInvalidAudience) || next != nil {
			t.Fatalf("err=%v next=%v", err, next)
		}
	})
	t.Run("nil audience on edit resets to default", func(t *testing.T) {
		cur := mustApply(t, nil, char, statuseffect.Draft{Kind: statuseffect.KindProne, Audience: &statuseffect.Audience{Everyone: true}}, counterID())
		next, _, _, _, err := statuseffect.Edit(cur, cur[0].ID, statuseffect.Patch{SetAudience: true}, fixedNow)
		if err != nil || next[0].Audience != nil {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestValidateEditDefersColdProgress(t *testing.T) {
	e := statuseffect.Effect{ID: uuid.New(), Kind: statuseffect.KindFreezing, Params: statuseffect.Params{
		Cold: statuseffect.ColdState{Mode: "cold", IntervalSeconds: 1},
	}}
	p := statuseffect.Patch{Params: &statuseffect.ParamsInput{Cold: &statuseffect.ColdState{Mode: "warmed"}}}
	if err := statuseffect.ValidateEdit(e, p); err != nil {
		t.Fatalf("progress was checked before charging: %v", err)
	}
	if _, _, _, _, err := statuseffect.Edit([]statuseffect.Effect{e}, e.ID, p, fixedNow); !errors.Is(err, statuseffect.ErrInvalidParams) {
		t.Fatalf("cannot warm an empty bar: %v", err)
	}
	alias := strings.Repeat("x", 200)
	p.Alias = &alias
	if err := statuseffect.ValidateEdit(e, p); !errors.Is(err, statuseffect.ErrInvalidParams) {
		t.Fatalf("long alias passed static checks: %v", err)
	}
}
