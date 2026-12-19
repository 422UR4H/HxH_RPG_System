package statuseffect_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func ip(n int) *int   { return &n }
func bp(b bool) *bool { return &b }

func TestNormalize(t *testing.T) {
	all := statuseffect.AllDomains()
	ctrl := uuid.New()
	long255 := strings.Repeat("ã", 255)
	long256 := strings.Repeat("ã", 256)

	tests := []struct {
		name     string
		kind     statuseffect.Kind
		sense    statuseffect.Sense
		aptitude statuseffect.Aptitude
		in       statuseffect.ParamsInput
		want     statuseffect.Params
		wantErr  bool
		wantMsg  string // não vazio = erro ErrInvalidParams com esta frase
	}{
		{name: "paralyzed defaults to the four domains", kind: statuseffect.KindParalyzed,
			in: statuseffect.ParamsInput{Points: ip(3)}, want: statuseffect.Params{Domains: all, Points: 3}},
		{name: "paralyzed keeps chosen domains in declaration order", kind: statuseffect.KindParalyzed,
			in:   statuseffect.ParamsInput{Points: ip(1), Domains: []statuseffect.Domain{statuseffect.DomainDodge, statuseffect.DomainAttack}},
			want: statuseffect.Params{Points: 1, Domains: []statuseffect.Domain{statuseffect.DomainAttack, statuseffect.DomainDodge}}},
		{name: "stupefied with points", kind: statuseffect.KindStupefied,
			in: statuseffect.ParamsInput{Points: ip(2)}, want: statuseffect.Params{Points: 2}},
		{name: "stunned with points", kind: statuseffect.KindStunned,
			in: statuseffect.ParamsInput{Points: ip(2)}, want: statuseffect.Params{Points: 2}},
		{name: "unconscious has no params", kind: statuseffect.KindUnconscious, want: statuseffect.Params{}},
		{name: "asphyxiating has no params", kind: statuseffect.KindAsphyxiating, want: statuseffect.Params{}},
		{name: "prone has no params", kind: statuseffect.KindProne, want: statuseffect.Params{}},
		{name: "airborne has no params", kind: statuseffect.KindAirborne, want: statuseffect.Params{}},
		{name: "open guard has no params", kind: statuseffect.KindOpenGuard, want: statuseffect.Params{}},
		{name: "dead has no params", kind: statuseffect.KindDead, want: statuseffect.Params{}},
		{name: "hidden has no params", kind: statuseffect.KindHidden, want: statuseffect.Params{}},
		{name: "bleeding intensity defaults to ten", kind: statuseffect.KindBleeding, want: statuseffect.Params{Intensity: 10}},
		{name: "burning intensity defaults to ten", kind: statuseffect.KindBurning, want: statuseffect.Params{Intensity: 10}},
		{name: "freezing intensity defaults to ten", kind: statuseffect.KindFreezing, want: statuseffect.Params{Intensity: 10}},
		{name: "poisoned intensity defaults to ten", kind: statuseffect.KindPoisoned, want: statuseffect.Params{Intensity: 10}},
		{name: "intensity keeps the given value", kind: statuseffect.KindPoisoned,
			in: statuseffect.ParamsInput{Intensity: ip(4)}, want: statuseffect.Params{Intensity: 4}},
		{name: "intensity one is accepted", kind: statuseffect.KindBurning,
			in: statuseffect.ParamsInput{Intensity: ip(1)}, want: statuseffect.Params{Intensity: 1}},
		{name: "intensity zero refused", kind: statuseffect.KindBleeding,
			in: statuseffect.ParamsInput{Intensity: ip(0)}, wantMsg: "A intensidade precisa ser 1 ou mais."},
		{name: "intensity foreign to slowed", kind: statuseffect.KindSlowed,
			in: statuseffect.ParamsInput{Intensity: ip(3)}, wantMsg: "Esse efeito não tem intensidade."},
		{name: "sense requires a level", kind: statuseffect.KindSense, sense: statuseffect.SenseVision, wantErr: true},
		{name: "impaired sense defaults to disadvantage", kind: statuseffect.KindSense, sense: statuseffect.SenseVision,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseImpaired}, want: statuseffect.Params{Exit: statuseffect.ExitCause, Level: statuseffect.SenseImpaired, Disadvantage: 1}},
		{name: "impaired sense with only a penalty", kind: statuseffect.KindSense, sense: statuseffect.SenseHearing,
			in:   statuseffect.ParamsInput{Level: statuseffect.SenseImpaired, Disadvantage: ip(0), Penalty: ip(2)},
			want: statuseffect.Params{Exit: statuseffect.ExitCause, Level: statuseffect.SenseImpaired, Penalty: 2}},
		{name: "impaired sense needs disadvantage or penalty", kind: statuseffect.KindSense, sense: statuseffect.SenseSmell,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseImpaired, Disadvantage: ip(0)}, wantErr: true},
		{name: "nullified sense refuses disadvantage and penalty", kind: statuseffect.KindSense, sense: statuseffect.SenseTaste,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified, Disadvantage: ip(1)}, wantErr: true},
		{name: "nullified sense refuses penalty", kind: statuseffect.KindSense, sense: statuseffect.SenseTaste,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified, Penalty: ip(1)}, wantErr: true},
		{name: "nullified sense has no extras", kind: statuseffect.KindSense, sense: statuseffect.SenseTaste,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified}, want: statuseffect.Params{Exit: statuseffect.ExitCause, Level: statuseffect.SenseNullified}},
		{name: "tact requires at least one face", kind: statuseffect.KindSense, sense: statuseffect.SenseTact,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified}, wantErr: true},
		{name: "tact keeps faces in declaration order", kind: statuseffect.KindSense, sense: statuseffect.SenseTact,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified,
				Faces: []statuseffect.TouchFace{statuseffect.FacePreemption, statuseffect.FaceTouch}},
			want: statuseffect.Params{Exit: statuseffect.ExitCause, Level: statuseffect.SenseNullified,
				Faces: []statuseffect.TouchFace{statuseffect.FaceTouch, statuseffect.FacePreemption}}},
		{name: "faces only on tact", kind: statuseffect.KindSense, sense: statuseffect.SenseVision,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified, Faces: []statuseffect.TouchFace{statuseffect.FaceTouch}}, wantErr: true},
		{name: "duplicate faces refused", kind: statuseffect.KindSense, sense: statuseffect.SenseTact,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified,
				Faces: []statuseffect.TouchFace{statuseffect.FaceTouch, statuseffect.FaceTouch}}, wantErr: true},
		{name: "weakened defaults to disadvantage", kind: statuseffect.KindWeakened, aptitude: statuseffect.AptitudePhysical,
			want: statuseffect.Params{Exit: statuseffect.ExitCause, Disadvantage: 1}},
		{name: "weakened with only a penalty", kind: statuseffect.KindWeakened, aptitude: statuseffect.AptitudeMental,
			in: statuseffect.ParamsInput{Disadvantage: ip(0), Penalty: ip(3)}, want: statuseffect.Params{Exit: statuseffect.ExitCause, Penalty: 3}},
		{name: "weakened needs disadvantage or penalty", kind: statuseffect.KindWeakened, aptitude: statuseffect.AptitudeSpiritual,
			in: statuseffect.ParamsInput{Disadvantage: ip(0)}, wantErr: true},
		{name: "weakened requires an aptitude", kind: statuseffect.KindWeakened, wantErr: true},
		{name: "aptitude only on weakened", kind: statuseffect.KindSlowed, aptitude: statuseffect.AptitudePhysical,
			in: statuseffect.ParamsInput{Disadvantage: ip(1)}, wantErr: true},
		{name: "sense only on sense kind", kind: statuseffect.KindProne, sense: statuseffect.SenseVision, wantErr: true},
		{name: "injured requires at least one domain", kind: statuseffect.KindInjured, wantErr: true},
		{name: "injured keeps per-domain levels", kind: statuseffect.KindInjured,
			in: statuseffect.ParamsInput{Injuries: map[statuseffect.Domain]statuseffect.InjuryLevel{
				statuseffect.DomainAttack: statuseffect.InjuryHurt, statuseffect.DomainMovement: statuseffect.InjuryDisabled}},
			want: statuseffect.Params{Injuries: map[statuseffect.Domain]statuseffect.InjuryLevel{
				statuseffect.DomainAttack: statuseffect.InjuryHurt, statuseffect.DomainMovement: statuseffect.InjuryDisabled},
				InjuryLevels: map[statuseffect.Domain]int{statuseffect.DomainAttack: 1, statuseffect.DomainMovement: 1}}},
		{name: "injured refuses an unknown level", kind: statuseffect.KindInjured,
			in: statuseffect.ParamsInput{Injuries: map[statuseffect.Domain]statuseffect.InjuryLevel{statuseffect.DomainAttack: "bad"}}, wantErr: true},
		{name: "slowed defaults to one level", kind: statuseffect.KindSlowed, want: statuseffect.Params{Disadvantage: 1}},
		{name: "slowed keeps the levels", kind: statuseffect.KindSlowed,
			in: statuseffect.ParamsInput{Disadvantage: ip(4)}, want: statuseffect.Params{Disadvantage: 4}},
		{name: "slowed accepts ten levels", kind: statuseffect.KindSlowed,
			in: statuseffect.ParamsInput{Disadvantage: ip(10)}, want: statuseffect.Params{Disadvantage: 10}},
		{name: "slowed refuses zero levels", kind: statuseffect.KindSlowed,
			in: statuseffect.ParamsInput{Disadvantage: ip(0)}, wantMsg: "O Lento vai de 1 a 10 níveis."},
		{name: "slowed refuses eleven levels", kind: statuseffect.KindSlowed,
			in: statuseffect.ParamsInput{Disadvantage: ip(11)}, wantMsg: "O Lento vai de 1 a 10 níveis."},
		{name: "slowed refuses a penalty", kind: statuseffect.KindSlowed,
			in: statuseffect.ParamsInput{Penalty: ip(2)}, wantMsg: "Esse efeito não tem penalidade."},
		{name: "impaired sense keeps the levels and the penalty", kind: statuseffect.KindSense, sense: statuseffect.SenseVision,
			in:   statuseffect.ParamsInput{Level: statuseffect.SenseImpaired, Disadvantage: ip(3), Penalty: ip(1)},
			want: statuseffect.Params{Exit: statuseffect.ExitCause, Level: statuseffect.SenseImpaired, Disadvantage: 3, Penalty: 1}},
		{name: "impaired tact accepts levels and faces", kind: statuseffect.KindSense, sense: statuseffect.SenseTact,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseImpaired, Disadvantage: ip(2),
				Faces: []statuseffect.TouchFace{statuseffect.FaceTouch}},
			want: statuseffect.Params{Exit: statuseffect.ExitCause, Level: statuseffect.SenseImpaired, Disadvantage: 2,
				Faces: []statuseffect.TouchFace{statuseffect.FaceTouch}}},
		{name: "impaired sense refuses eleven levels", kind: statuseffect.KindSense, sense: statuseffect.SenseVision,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseImpaired, Disadvantage: ip(11)}, wantMsg: "A desvantagem vai de 0 a 10 níveis."},
		{name: "impaired sense refuses negative levels", kind: statuseffect.KindSense, sense: statuseffect.SenseVision,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseImpaired, Disadvantage: ip(-1), Penalty: ip(1)}, wantMsg: "A desvantagem vai de 0 a 10 níveis."},
		{name: "impaired sense with zero levels and no penalty", kind: statuseffect.KindSense, sense: statuseffect.SenseVision,
			in:      statuseffect.ParamsInput{Level: statuseffect.SenseImpaired, Disadvantage: ip(0), Penalty: ip(0)},
			wantMsg: "Deixe ao menos um nível de desvantagem ou informe uma penalidade."},
		{name: "nullified sense refuses zero levels", kind: statuseffect.KindSense, sense: statuseffect.SenseTaste,
			in: statuseffect.ParamsInput{Level: statuseffect.SenseNullified, Disadvantage: ip(0)}, wantErr: true},
		{name: "weakened keeps ten levels", kind: statuseffect.KindWeakened, aptitude: statuseffect.AptitudePhysical,
			in: statuseffect.ParamsInput{Disadvantage: ip(10)}, want: statuseffect.Params{Exit: statuseffect.ExitCause, Disadvantage: 10}},
		{name: "weakened refuses eleven levels", kind: statuseffect.KindWeakened, aptitude: statuseffect.AptitudePhysical,
			in: statuseffect.ParamsInput{Disadvantage: ip(11)}, wantMsg: "A desvantagem vai de 0 a 10 níveis."},
		{name: "disadvantage foreign to bleeding", kind: statuseffect.KindBleeding,
			in: statuseffect.ParamsInput{Disadvantage: ip(1)}, wantErr: true},
		{name: "restrained defaults to a thing shown after the roll", kind: statuseffect.KindRestrained,
			want: statuseffect.Params{RestrainedBy: statuseffect.RestraintThing, DisplayMode: statuseffect.DisplayAfterRoll}},
		{name: "restrained by a thing keeps the rolled difficulty and the display mode", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintThing, Difficulty: &statuseffect.DifficultyInput{Dice: []int{6, 6}},
				RolledDifficulty: &statuseffect.Difficulty{Value: 7, Dice: []int{6, 6}, Rolled: []int{3, 4}}, DisplayMode: statuseffect.DisplayHidden},
			want: statuseffect.Params{RestrainedBy: statuseffect.RestraintThing, DisplayMode: statuseffect.DisplayHidden,
				Difficulty: &statuseffect.Difficulty{Value: 7, Dice: []int{6, 6}, Rolled: []int{3, 4}}}},
		{name: "restrained by a thing with a fixed difficulty", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{Difficulty: &statuseffect.DifficultyInput{Value: ip(12)},
				RolledDifficulty: &statuseffect.Difficulty{Value: 12}},
			want: statuseffect.Params{RestrainedBy: statuseffect.RestraintThing, DisplayMode: statuseffect.DisplayAfterRoll,
				Difficulty: &statuseffect.Difficulty{Value: 12}}},
		{name: "restrained difficulty that was not rolled is refused", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{Difficulty: &statuseffect.DifficultyInput{Value: ip(12)}}, wantMsg: "A CD não foi rolada."},
		{name: "restrained by a character needs the holder", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintCharacter}, wantErr: true},
		{name: "restrained by a character keeps the holder", kind: statuseffect.KindRestrained,
			in:   statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &ctrl},
			want: statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &ctrl}},
		{name: "restrained by a character refuses a difficulty", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &ctrl,
				Difficulty: &statuseffect.DifficultyInput{Value: ip(5)}, RolledDifficulty: &statuseffect.Difficulty{Value: 5}}, wantErr: true},
		{name: "restrained by a character refuses a display mode", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &ctrl,
				DisplayMode: statuseffect.DisplayExplicit}, wantErr: true},
		{name: "restrained by a thing refuses a holder", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{HolderID: &ctrl}, wantErr: true},
		{name: "restrained refuses an unknown restraint", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{RestrainedBy: "rope"}, wantErr: true},
		{name: "restrained refuses an unknown display mode", kind: statuseffect.KindRestrained,
			in: statuseffect.ParamsInput{DisplayMode: "sometimes"}, wantErr: true},
		{name: "holder foreign to controlled", kind: statuseffect.KindControlled,
			in: statuseffect.ParamsInput{HolderID: &ctrl}, wantMsg: "Esse efeito não tem quem segura."},
		{name: "restraint foreign to prone", kind: statuseffect.KindProne,
			in: statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintThing}, wantMsg: "Esse efeito não tem tipo de Preso."},
		{name: "difficulty foreign to prone", kind: statuseffect.KindProne,
			in:      statuseffect.ParamsInput{Difficulty: &statuseffect.DifficultyInput{Value: ip(1)}, RolledDifficulty: &statuseffect.Difficulty{Value: 1}},
			wantMsg: "Esse efeito não tem CD."},
		{name: "display mode foreign to prone", kind: statuseffect.KindProne,
			in: statuseffect.ParamsInput{DisplayMode: statuseffect.DisplayHidden}, wantMsg: "Esse efeito não tem modo de mostrar a CD."},
		{name: "compelled requires a conduct", kind: statuseffect.KindCompelled,
			in: statuseffect.ParamsInput{Conduct: "   "}, wantErr: true},
		{name: "compelled keeps the conduct and irresistible", kind: statuseffect.KindCompelled,
			in:   statuseffect.ParamsInput{Conduct: "obey", Irresistible: bp(true)},
			want: statuseffect.Params{Conduct: "obey", Irresistible: true}},
		{name: "conduct is trimmed and capped at 255 runes (255 fits)", kind: statuseffect.KindCompelled,
			in: statuseffect.ParamsInput{Conduct: "  " + long255 + "  "}, want: statuseffect.Params{Conduct: long255}},
		{name: "conduct is trimmed and capped at 255 runes (256 refused)", kind: statuseffect.KindCompelled,
			in: statuseffect.ParamsInput{Conduct: long256}, wantErr: true},
		{name: "controlled without controller", kind: statuseffect.KindControlled, want: statuseffect.Params{}},
		{name: "controlled with controller", kind: statuseffect.KindControlled,
			in: statuseffect.ParamsInput{ControllerID: &ctrl}, want: statuseffect.Params{ControllerID: &ctrl}},
		{name: "param foreign to the kind is refused (points on prone)", kind: statuseffect.KindProne,
			in: statuseffect.ParamsInput{Points: ip(1)}, wantErr: true},
		{name: "param foreign to the kind is refused (conduct on stunned)", kind: statuseffect.KindStunned,
			in: statuseffect.ParamsInput{Points: ip(1), Conduct: "x"}, wantErr: true},
		{name: "param foreign to the kind is refused (domains on stunned)", kind: statuseffect.KindStunned,
			in: statuseffect.ParamsInput{Points: ip(1), Domains: []statuseffect.Domain{statuseffect.DomainAttack}}, wantErr: true},
		{name: "param foreign to the kind is refused (controller on hidden)", kind: statuseffect.KindHidden,
			in: statuseffect.ParamsInput{ControllerID: &ctrl}, wantErr: true},
		{name: "zero or negative numbers refused (points zero)", kind: statuseffect.KindStunned,
			in: statuseffect.ParamsInput{Points: ip(0)}, wantErr: true},
		{name: "zero or negative numbers refused (negative weakened penalty)", kind: statuseffect.KindWeakened, aptitude: statuseffect.AptitudePhysical,
			in: statuseffect.ParamsInput{Penalty: ip(-1)}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := statuseffect.Normalize(tt.kind, tt.sense, tt.aptitude, tt.in)
			if tt.wantMsg != "" {
				if !errors.Is(err, statuseffect.ErrInvalidParams) || err.Error() != tt.wantMsg {
					t.Fatalf("want ErrInvalidParams %q, got %v", tt.wantMsg, err)
				}
				return
			}
			if tt.wantErr {
				if !errors.Is(err, statuseffect.ErrInvalidParams) {
					t.Fatalf("want ErrInvalidParams, got %v", err)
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

	t.Run("unknown kind", func(t *testing.T) {
		_, err := statuseffect.Normalize("nope", "", "", statuseffect.ParamsInput{})
		if !errors.Is(err, statuseffect.ErrUnknownKind) {
			t.Fatalf("want ErrUnknownKind, got %v", err)
		}
	})
}

func TestParse(t *testing.T) {
	if k, err := statuseffect.ParseKind("openGuard"); err != nil || k != statuseffect.KindOpenGuard {
		t.Errorf("ParseKind: %v %v", k, err)
	}
	if _, err := statuseffect.ParseKind("x"); !errors.Is(err, statuseffect.ErrUnknownKind) {
		t.Errorf("ParseKind unknown: %v", err)
	}
	if _, err := statuseffect.ParseSense("x"); !errors.Is(err, statuseffect.ErrInvalidParams) {
		t.Errorf("ParseSense unknown: %v", err)
	}
	if _, err := statuseffect.ParseAptitude("x"); !errors.Is(err, statuseffect.ErrInvalidParams) {
		t.Errorf("ParseAptitude unknown: %v", err)
	}
	if _, err := statuseffect.ParseDomain("x"); !errors.Is(err, statuseffect.ErrInvalidParams) {
		t.Errorf("ParseDomain unknown: %v", err)
	}
	if s, err := statuseffect.ParseSenseLevel("impaired"); err != nil || s != statuseffect.SenseImpaired {
		t.Errorf("ParseSenseLevel: %v %v", s, err)
	}
	if _, err := statuseffect.ParseInjuryLevel("x"); !errors.Is(err, statuseffect.ErrInvalidParams) {
		t.Errorf("ParseInjuryLevel unknown: %v", err)
	}
	if _, err := statuseffect.ParseTouchFace("x"); !errors.Is(err, statuseffect.ErrInvalidParams) {
		t.Errorf("ParseTouchFace unknown: %v", err)
	}
}

func TestNormalizePointsOptional(t *testing.T) {
	const wantMsg = "Os pontos do efeito precisam ser 1 ou mais."
	for _, k := range []statuseffect.Kind{statuseffect.KindParalyzed, statuseffect.KindStupefied, statuseffect.KindStunned} {
		t.Run(string(k), func(t *testing.T) {
			p, err := statuseffect.Normalize(k, "", "", statuseffect.ParamsInput{})
			if err != nil || p.Points != 0 {
				t.Fatalf("nil points: p.Points=%d err=%v, want 0 and no error", p.Points, err)
			}
			if k == statuseffect.KindParalyzed && len(p.Domains) != len(statuseffect.AllDomains()) {
				t.Fatalf("paralyzed without points must default the four domains, got %v", p.Domains)
			}
			p, err = statuseffect.Normalize(k, "", "", statuseffect.ParamsInput{Points: ip(3)})
			if err != nil || p.Points != 3 {
				t.Fatalf("points 3: p.Points=%d err=%v", p.Points, err)
			}
			for _, bad := range []int{0, -1} {
				_, err = statuseffect.Normalize(k, "", "", statuseffect.ParamsInput{Points: ip(bad)})
				if !errors.Is(err, statuseffect.ErrInvalidParams) || err.Error() != wantMsg {
					t.Fatalf("points %d: err=%v, want ErrInvalidParams %q", bad, err, wantMsg)
				}
			}
		})
	}
}
