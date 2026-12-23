package statuseffect_test

import (
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestFreezingInterval(t *testing.T) {
	for _, tc := range []struct {
		name     string
		in       se.ParamsInput
		interval int
	}{
		{"cold", se.ParamsInput{Intensity: ip(1)}, 600},
		{"very cold", se.ParamsInput{Intensity: ip(2)}, 240},
		{"icy", se.ParamsInput{Intensity: ip(3)}, 120},
		{"freezing", se.ParamsInput{Intensity: ip(4)}, 60},
		{"extreme", se.ParamsInput{Intensity: ip(5)}, 30},
		{"sheltered", se.ParamsInput{Cold: &se.ColdState{Mode: "sheltered", Bar: 30}}, 600},
		{"warmed", se.ParamsInput{Cold: &se.ColdState{Mode: "warmed", Bar: 30}}, 240},
		{"treated", se.ParamsInput{Cold: &se.ColdState{Mode: "treated", Bar: 30}}, 120},
		{"nen", se.ParamsInput{Cold: &se.ColdState{Mode: "cold", IntervalSeconds: 17}}, 17},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := se.Normalize(se.KindFreezing, "", "", tc.in)
			if err != nil || se.ColdInterval(p) != tc.interval || p.Cold.Step != 0 || p.Cold.Bar != 0 && tc.in.Intensity != nil {
				t.Fatalf("params=%+v err=%v", p, err)
			}
			if se.AdvanceCold(&p, tc.interval-1) != 0 || p.Cold.Elapsed != tc.interval-1 {
				t.Fatal(p)
			}
			if se.AdvanceCold(&p, 1) != 1 || p.Cold.Elapsed != 0 {
				t.Fatal(p)
			}
			if se.AdvanceCold(&p, 2*tc.interval+5) != 2 || p.Cold.Elapsed != 5 {
				t.Fatal(p)
			}
		})
	}
}

func TestFreezingInvalid(t *testing.T) {
	for _, in := range []se.ParamsInput{
		{}, {Intensity: ip(6)}, {Intensity: ip(1), Cold: &se.ColdState{IntervalSeconds: 17}},
		{Intensity: ip(1), Cold: &se.ColdState{Mode: "treated", Bar: 1}},
		{Cold: &se.ColdState{Mode: "warmed"}}, {Cold: &se.ColdState{Mode: "bad", Bar: 1}},
		{Cold: &se.ColdState{Mode: "cold", IntervalSeconds: -1}},
		{Intensity: ip(1), Cold: &se.ColdState{Bar: -1}},
		{Intensity: ip(1), Cold: &se.ColdState{Step: 6, Bar: 9}},
	} {
		if _, err := se.Normalize(se.KindFreezing, "", "", in); !errors.Is(err, se.ErrInvalidParams) {
			t.Fatalf("accepted %+v", in)
		}
	}
	if _, err := se.Normalize(se.KindBleeding, "", "", se.ParamsInput{Cold: &se.ColdState{}}); !errors.Is(err, se.ErrInvalidParams) {
		t.Fatal(err)
	}
}

func TestFreezingEdit(t *testing.T) {
	old := se.ColdState{Mode: "warmed", Bar: 2, Step: 5, Elapsed: 55, Descents: 4, UnconsciousRises: 11}
	e := se.Effect{ID: uuid.New(), Kind: se.KindFreezing, Params: se.Params{Cold: old}}
	for _, tc := range []struct {
		name              string
		in                se.ParamsInput
		mode              string
		elapsed, descents int
	}{
		{"same", se.ParamsInput{Cold: &se.ColdState{Mode: "warmed"}}, "warmed", 55, 4},
		{"faster", se.ParamsInput{Cold: &se.ColdState{Mode: "treated"}}, "treated", 0, 4},
		{"reverse", se.ParamsInput{Intensity: ip(2)}, "cold", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got, _, _, err := se.Edit([]se.Effect{e}, e.ID, se.Patch{Params: &tc.in}, time.Now())
			want := old
			want.Mode, want.Elapsed, want.Descents = tc.mode, tc.elapsed, tc.descents
			if err != nil || got.Params.Cold != want {
				t.Fatalf("got %+v err=%v", got, err)
			}
		})
	}
}

func TestFreezingTouch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mixed   bool
		level   se.SenseLevel
		penalty *int
	}{
		{"balance nullified", true, se.SenseNullified, nil},
		{"balance impaired", true, se.SenseImpaired, ip(4)},
		{"master adds balance", false, se.SenseNullified, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FaceTouch)
			e.ID = uuid.New()
			e.Params.ColdSource = uuid.New()
			e.Params.ColdTouch = tc.mixed
			if tc.mixed {
				e.Params.Faces = append(e.Params.Faces, se.FaceBalance)
			}
			in := se.ParamsInput{Faces: []se.TouchFace{se.FaceBalance, se.FaceTouch}, Level: tc.level, Penalty: tc.penalty}
			next, got, _, _, err := se.Edit([]se.Effect{e}, e.ID, se.Patch{Params: &in}, time.Now())
			if err != nil || !got.Params.ColdTouch || got.Params.ColdSource != e.Params.ColdSource {
				t.Fatal(got, err)
			}
			touch := se.RollEffectOf(next, se.Test{Skill: enum.Tact, Face: se.FaceTouch})
			if touch.AutoFail || touch.Bias != -1 || touch.Penalty != 0 {
				t.Fatal(touch)
			}
			balance := se.RollEffectOf(next, se.Test{Skill: enum.Tact, Face: se.FaceBalance})
			if balance.AutoFail != (tc.level == se.SenseNullified) || tc.penalty != nil && balance.Penalty != -4 {
				t.Fatal(balance)
			}
			in.Faces = []se.TouchFace{se.FaceBalance}
			_, got, _, _, err = se.Edit(next, e.ID, se.Patch{Params: &in}, time.Now())
			if err != nil || got.Params.ColdTouch || got.Params.ColdSource != uuid.Nil {
				t.Fatal(got, err)
			}
		})
	}
}

func TestFreezingInitialStepIndependentOfBar(t *testing.T) {
	p, err := se.Normalize(se.KindFreezing, "", "", se.ParamsInput{Intensity: ip(2), Cold: &se.ColdState{Step: 1}})
	if err != nil || p.Cold.Step != 1 || p.Cold.Bar != 0 {
		t.Fatal(p, err)
	}
}
