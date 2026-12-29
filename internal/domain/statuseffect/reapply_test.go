package statuseffect_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestApply_SumsOnReapply(t *testing.T) {
	char := uuid.New()
	later := fixedNow.Add(time.Minute)
	aud := &se.Audience{Everyone: true}

	t.Run("bleeding 10 + 10 = 20 keeping alias, audience and reserve", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindBleeding, Alias: "Corte", Audience: aud}, counterID())
		cur[0].Params.Reserve = 7
		next, added, merged, err := se.Apply(cur, char, se.Draft{Kind: se.KindBleeding, Alias: "Outro"}, counterID(), later)
		if err != nil || len(added) != 0 || merged == nil {
			t.Fatalf("err=%v added=%v merged=%v", err, added, merged)
		}
		if merged.ID != cur[0].ID || merged.Params.Intensity != 20 || merged.Params.Reserve != 7 ||
			merged.Alias != "Corte" || !reflect.DeepEqual(merged.Audience, aud) || !merged.UpdatedAt.Equal(later) {
			t.Fatalf("merged=%+v", merged)
		}
		if len(next) != 1 || next[0].Params.Intensity != 20 || cur[0].Params.Intensity != 10 {
			t.Fatalf("next=%+v cur=%+v", next, cur)
		}
	})
	t.Run("stunned 5 + 3 = 8", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindStunned, Params: se.ParamsInput{Points: ip(5)}}, counterID())
		_, _, merged, err := se.Apply(cur, char, se.Draft{Kind: se.KindStunned, Params: se.ParamsInput{Points: ip(3)}}, counterID(), later)
		if err != nil || merged == nil || merged.Params.Points != 8 {
			t.Fatalf("err=%v merged=%+v", err, merged)
		}
	})
	t.Run("stunned undefined + 3 = 3", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindStunned}, counterID())
		_, _, merged, err := se.Apply(cur, char, se.Draft{Kind: se.KindStunned, Params: se.ParamsInput{Points: ip(3)}}, counterID(), later)
		if err != nil || merged == nil || merged.Params.Points != 3 {
			t.Fatalf("err=%v merged=%+v", err, merged)
		}
	})
	t.Run("stunned 5 + undefined changes nothing", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindStunned, Params: se.ParamsInput{Points: ip(5)}}, counterID())
		next, added, merged, err := se.Apply(cur, char, se.Draft{Kind: se.KindStunned}, counterID(), later)
		if err != nil || merged != nil || len(added) != 0 || !reflect.DeepEqual(next, cur) {
			t.Fatalf("err=%v merged=%v added=%v next=%v", err, merged, added, next)
		}
	})
	t.Run("stunned without points edits only a changed audience", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindStunned, Alias: "Choque", Audience: aud}, counterID())
		d := se.Draft{Kind: se.KindStunned, Audience: &se.Audience{Players: []uuid.UUID{uuid.New()}}}
		fields := se.SumFields{Audience: true}
		next, _, merged, err := se.ApplyWithSumFields(cur, char, d, fields, counterID(), later)
		if err != nil || merged == nil || merged.Alias != "Choque" || !reflect.DeepEqual(merged.Audience, d.Audience) || !cur[0].Audience.Everyone {
			t.Fatalf("troca de visibilidade = %+v, erro = %v", merged, err)
		}
		_, _, again, err := se.ApplyWithSumFields(next, char, d, fields, counterID(), later)
		if err != nil || again != nil {
			t.Fatalf("repetir a mesma lista gerou edição = %+v, erro = %v", again, err)
		}
	})
	t.Run("burning and poisoned sum too", func(t *testing.T) {
		for _, k := range []se.Kind{se.KindBurning, se.KindPoisoned} {
			cur := mustApply(t, nil, char, se.Draft{Kind: k, Params: se.ParamsInput{Intensity: ip(4)}}, counterID())
			_, _, merged, err := se.Apply(cur, char, se.Draft{Kind: k, Params: se.ParamsInput{Intensity: ip(6)}}, counterID(), later)
			if err != nil || merged == nil || merged.Params.Intensity != 10 {
				t.Fatalf("%s: err=%v merged=%+v", k, err, merged)
			}
		}
	})
	t.Run("prone and freezing are still refused", func(t *testing.T) {
		for _, k := range []se.Kind{se.KindProne, se.KindFreezing} {
			d := se.Draft{Kind: k}
			if k == se.KindFreezing {
				d.Params.Intensity = ip(1)
			}
			cur := mustApply(t, nil, char, d, counterID())
			next, _, merged, err := se.Apply(cur, char, d, counterID(), later)
			if !errors.Is(err, se.ErrAlreadyApplied) || merged != nil || next != nil {
				t.Fatalf("%s: err=%v merged=%v", k, err, merged)
			}
		}
	})
	t.Run("an invalid draft is refused before summing", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindBleeding}, counterID())
		if _, _, _, err := se.Apply(cur, char, se.Draft{Kind: se.KindBleeding, Params: se.ParamsInput{Intensity: ip(0)}}, counterID(), later); !errors.Is(err, se.ErrInvalidParams) {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestIntensityZero(t *testing.T) {
	char := uuid.New()
	later := fixedNow.Add(time.Minute)

	t.Run("create refuses intensity 0", func(t *testing.T) {
		_, err := se.Normalize(se.KindBleeding, "", "", se.ParamsInput{Intensity: ip(0)})
		if !errors.Is(err, se.ErrInvalidParams) || err.Error() != "A intensidade precisa ser 1 ou mais." {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("edit accepts intensity 0 and removes with the last discount", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindPoisoned}, counterID())
		cur = mustApply(t, cur, char, se.Draft{Kind: se.KindProne}, counterID())
		cur[0].Params.Reserve = 6
		next, edited, removed, last, err := se.Edit(cur, cur[0].ID, se.Patch{Params: &se.ParamsInput{Intensity: ip(0)}}, later)
		if err != nil || !removed || last != 1 {
			t.Fatalf("err=%v removed=%v last=%d", err, removed, last)
		}
		if edited.ID != cur[0].ID || edited.Params.Intensity != 0 || edited.Params.Reserve != 6 {
			t.Fatalf("edited=%+v", edited)
		}
		if len(next) != 1 || next[0].Kind != se.KindProne || len(cur) != 2 {
			t.Fatalf("next=%v", kinds(next))
		}
	})
	t.Run("edit to 0 with a small reserve has no discount", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindBurning}, counterID())
		cur[0].Params.Reserve = 4
		_, _, removed, last, err := se.Edit(cur, cur[0].ID, se.Patch{Params: &se.ParamsInput{Intensity: ip(0)}}, later)
		if err != nil || !removed || last != 0 {
			t.Fatalf("err=%v removed=%v last=%d", err, removed, last)
		}
	})
	t.Run("edit keeps the reserve on a normal edit", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindBleeding}, counterID())
		cur[0].Params.Reserve = 3
		_, edited, removed, last, err := se.Edit(cur, cur[0].ID, se.Patch{Params: &se.ParamsInput{Intensity: ip(15)}}, later)
		if err != nil || removed || last != 0 || edited.Params.Intensity != 15 || edited.Params.Reserve != 3 {
			t.Fatalf("err=%v removed=%v edited=%+v", err, removed, edited)
		}
	})
	t.Run("edit refuses a negative intensity", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindBleeding}, counterID())
		_, _, _, _, err := se.Edit(cur, cur[0].ID, se.Patch{Params: &se.ParamsInput{Intensity: ip(-1)}}, later)
		if !errors.Is(err, se.ErrInvalidParams) || err.Error() != "A intensidade precisa ser 0 ou mais." {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("freezing refuses 0 on edit", func(t *testing.T) {
		cur := mustApply(t, nil, char, se.Draft{Kind: se.KindFreezing, Params: se.ParamsInput{Intensity: ip(1)}}, counterID())
		_, _, _, _, err := se.Edit(cur, cur[0].ID, se.Patch{Params: &se.ParamsInput{Intensity: ip(0)}}, later)
		if !errors.Is(err, se.ErrInvalidParams) || err.Error() != "A intensidade precisa ser 1 ou mais." {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestNormalize_ExitAndInjuryLevels(t *testing.T) {
	tenacity := se.TestRef{Skill: enum.Tenacity}
	marked := map[se.Domain]se.InjuryLevel{se.DomainAttack: se.InjuryHurt, se.DomainMovement: se.InjuryDisabled}

	tests := []struct {
		name    string
		kind    se.Kind
		sense   se.Sense
		apt     se.Aptitude
		in      se.ParamsInput
		want    se.Params
		wantMsg string
	}{
		{name: "sense defaults to exit cause", kind: se.KindSense, sense: se.SenseVision,
			in:   se.ParamsInput{Level: se.SenseImpaired},
			want: se.Params{Level: se.SenseImpaired, Disadvantage: 1, Exit: se.ExitCause}},
		{name: "sense on recovery defaults to tenacity", kind: se.KindSense, sense: se.SenseVision,
			in:   se.ParamsInput{Level: se.SenseImpaired, Exit: se.ExitRecovery, Points: ip(12)},
			want: se.Params{Level: se.SenseImpaired, Disadvantage: 1, Exit: se.ExitRecovery, Points: 12, RecoveryTest: tenacity}},
		{name: "recovery without points is undefined", kind: se.KindWeakened, apt: se.AptitudeMental,
			in:   se.ParamsInput{Exit: se.ExitRecovery, RecoveryTest: &se.TestRef{Attribute: enum.Resilience}},
			want: se.Params{Disadvantage: 1, Exit: se.ExitRecovery, RecoveryTest: se.TestRef{Attribute: enum.Resilience}}},
		{name: "recovery test may be tact with a face", kind: se.KindWeakened, apt: se.AptitudeMental,
			in:   se.ParamsInput{Exit: se.ExitRecovery, RecoveryTest: &se.TestRef{Skill: enum.Tact, Face: se.FaceBalance}},
			want: se.Params{Disadvantage: 1, Exit: se.ExitRecovery, RecoveryTest: se.TestRef{Skill: enum.Tact, Face: se.FaceBalance}}},
		{name: "treatment exit", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in:   se.ParamsInput{Exit: se.ExitTreatment},
			want: se.Params{Disadvantage: 1, Exit: se.ExitTreatment}},
		{name: "unknown exit", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in: se.ParamsInput{Exit: "later"}, wantMsg: "Essa saída não existe."},
		{name: "exit cause with points is refused", kind: se.KindSense, sense: se.SenseVision,
			in: se.ParamsInput{Level: se.SenseImpaired, Exit: se.ExitCause, Points: ip(3)}, wantMsg: "Só a saída por recuperação tem pontos."},
		{name: "absent exit with points is refused", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in: se.ParamsInput{Points: ip(3)}, wantMsg: "Só a saída por recuperação tem pontos."},
		{name: "treatment with a recovery test is refused", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in: se.ParamsInput{Exit: se.ExitTreatment, RecoveryTest: &tenacity}, wantMsg: "Só a saída por recuperação tem teste."},
		{name: "recovery with zero points is refused", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in: se.ParamsInput{Exit: se.ExitRecovery, Points: ip(0)}, wantMsg: "Os pontos do efeito precisam ser 1 ou mais."},
		{name: "recovery test with both is refused", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in:      se.ParamsInput{Exit: se.ExitRecovery, RecoveryTest: &se.TestRef{Skill: enum.Tenacity, Attribute: enum.Resilience}},
			wantMsg: "Esse teste de recuperação não existe."},
		{name: "empty recovery test is refused", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in: se.ParamsInput{Exit: se.ExitRecovery, RecoveryTest: &se.TestRef{}}, wantMsg: "Esse teste de recuperação não existe."},
		{name: "unknown skill is refused", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in: se.ParamsInput{Exit: se.ExitRecovery, RecoveryTest: &se.TestRef{Skill: "Nope"}}, wantMsg: "Esse teste de recuperação não existe."},
		{name: "face outside tact is refused", kind: se.KindWeakened, apt: se.AptitudePhysical,
			in:      se.ParamsInput{Exit: se.ExitRecovery, RecoveryTest: &se.TestRef{Skill: enum.Tenacity, Face: se.FaceTouch}},
			wantMsg: "Esse teste de recuperação não existe."},
		{name: "exit on another kind is refused", kind: se.KindStunned,
			in: se.ParamsInput{Exit: se.ExitCause}, wantMsg: "Esse efeito não tem saída."},
		{name: "recovery test on another kind is refused", kind: se.KindStunned,
			in: se.ParamsInput{RecoveryTest: &tenacity}, wantMsg: "Esse efeito não tem teste de recuperação."},
		{name: "injured fills every marked part with level 1", kind: se.KindInjured,
			in:   se.ParamsInput{Injuries: marked, InjuryLevels: map[se.Domain]int{se.DomainMovement: 3}},
			want: se.Params{Injuries: marked, InjuryLevels: map[se.Domain]int{se.DomainAttack: 1, se.DomainMovement: 3}}},
		{name: "injury level on an unmarked part is refused", kind: se.KindInjured,
			in: se.ParamsInput{Injuries: marked, InjuryLevels: map[se.Domain]int{se.DomainDodge: 2}}, wantMsg: "Só as partes marcadas têm níveis."},
		{name: "injury level out of range is refused", kind: se.KindInjured,
			in: se.ParamsInput{Injuries: marked, InjuryLevels: map[se.Domain]int{se.DomainAttack: 11}}, wantMsg: "Os níveis da lesão vão de 1 a 10."},
		{name: "injury level zero is refused", kind: se.KindInjured,
			in: se.ParamsInput{Injuries: marked, InjuryLevels: map[se.Domain]int{se.DomainAttack: 0}}, wantMsg: "Os níveis da lesão vão de 1 a 10."},
		{name: "injury levels on another kind are refused", kind: se.KindStunned,
			in: se.ParamsInput{InjuryLevels: map[se.Domain]int{se.DomainAttack: 1}}, wantMsg: "Esse efeito não tem níveis de lesão."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := se.Normalize(tt.kind, tt.sense, tt.apt, tt.in)
			if tt.wantMsg != "" {
				if !errors.Is(err, se.ErrInvalidParams) || err.Error() != tt.wantMsg {
					t.Fatalf("want ErrInvalidParams %q, got %v", tt.wantMsg, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestClone_CopiesInjuryLevels(t *testing.T) {
	e := se.Effect{Kind: se.KindInjured, Params: se.Params{InjuryLevels: map[se.Domain]int{se.DomainAttack: 2}}}
	c := e.Clone()
	c.Params.InjuryLevels[se.DomainAttack] = 5
	if e.Params.InjuryLevels[se.DomainAttack] != 2 {
		t.Fatal("clone shares the injury levels map")
	}
}

func TestPieces_InjuryLevelsAndRecoveryExit(t *testing.T) {
	inj := se.Effect{Kind: se.KindInjured, Params: se.Params{
		Injuries:     map[se.Domain]se.InjuryLevel{se.DomainAttack: se.InjuryHurt, se.DomainMovement: se.InjuryDisabled},
		InjuryLevels: map[se.Domain]int{se.DomainMovement: 5},
	}}
	want := []se.Piece{
		{Kind: se.PieceTestPenalty, Scope: se.Scope{Domain: se.DomainAttack}, Disadvantage: 1},
		{Kind: se.PieceTestPenalty, Scope: se.Scope{Domain: se.DomainMovement}, Disadvantage: 5},
		{Kind: se.PieceDomainWarning, Domain: se.DomainMovement},
	}
	if got := inj.Pieces(); !reflect.DeepEqual(got, want) {
		t.Errorf("injured: got %+v", got)
	}

	weak := se.Effect{Kind: se.KindWeakened, Aptitude: se.AptitudePhysical, Params: se.Params{
		Disadvantage: 2, Exit: se.ExitRecovery, Points: 6, RecoveryTest: se.TestRef{Attribute: enum.Resistance}}}
	want = []se.Piece{
		{Kind: se.PieceTestPenalty, Scope: se.Scope{Aptitude: se.AptitudePhysical}, Disadvantage: 2},
		{Kind: se.PieceRecovery, Test: se.TestRef{Attribute: enum.Resistance}, Points: 6},
	}
	if got := weak.Pieces(); !reflect.DeepEqual(got, want) {
		t.Errorf("weakened on recovery: got %+v", got)
	}

	sense := se.Effect{Kind: se.KindSense, Sense: se.SenseHearing, Params: se.Params{
		Level: se.SenseNullified, Exit: se.ExitRecovery, RecoveryTest: se.TestRef{Skill: enum.Tenacity}}}
	want = []se.Piece{
		{Kind: se.PieceAutoFail, Scope: se.Scope{Sense: se.SenseHearing}},
		{Kind: se.PieceRecovery, Test: se.TestRef{Skill: enum.Tenacity}},
	}
	if got := sense.Pieces(); !reflect.DeepEqual(got, want) {
		t.Errorf("sense on recovery: got %+v", got)
	}
}

// ApplyWrites é a forma única do que gravar de um Apply: o merged como edição, cada added como
// aplicação, cópias (mexer no que voltou não mexe no efeito).
func TestApplyWrites(t *testing.T) {
	char := uuid.New()
	if ws := se.ApplyWrites(nil, nil); len(ws) != 0 {
		t.Fatalf("nothing changed: %+v", ws)
	}
	m := se.Effect{ID: uuid.New(), CharacterID: char, Kind: se.KindBleeding,
		Audience: &se.Audience{Players: []uuid.UUID{uuid.New()}}}
	a := se.Effect{ID: uuid.New(), CharacterID: char, Kind: se.KindProne}
	ws := se.ApplyWrites([]se.Effect{a}, &m)
	if len(ws) != 2 || ws[0].Effect.ID != m.ID || ws[0].Event.Change != se.ChangeEdited ||
		ws[1].Effect.ID != a.ID || ws[1].Event.Change != se.ChangeApplied || ws[0].Delete || ws[1].Delete {
		t.Fatalf("writes = %+v", ws)
	}
	ws[0].Effect.Audience.Players[0] = uuid.Nil
	if m.Audience.Players[0] == uuid.Nil {
		t.Fatal("the write shares the merged effect's audience")
	}
}
