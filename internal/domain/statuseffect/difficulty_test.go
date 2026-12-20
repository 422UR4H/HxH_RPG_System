package statuseffect_test

import (
	"errors"
	"reflect"
	"testing"

	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

func TestDifficultyInputRoll(t *testing.T) {
	// fakeRoll devolve o maior valor possível menos um, para a soma ser conferível.
	fakeRoll := func(sides int) int { return sides - 1 }
	tests := []struct {
		name    string
		in      se.DifficultyInput
		want    se.Difficulty
		wantMsg string
	}{
		{name: "fixed value", in: se.DifficultyInput{Value: ip(15)}, want: se.Difficulty{Value: 15}},
		{name: "zero is a value", in: se.DifficultyInput{Value: ip(0)}, want: se.Difficulty{Value: 0}},
		{name: "999 is the top", in: se.DifficultyInput{Value: ip(999)}, want: se.Difficulty{Value: 999}},
		{name: "dice are summed", in: se.DifficultyInput{Dice: []int{6, 20, 4}},
			want: se.Difficulty{Value: 5 + 19 + 3, Dice: []int{6, 20, 4}, Rolled: []int{5, 19, 3}}},
		{name: "ten dice are accepted", in: se.DifficultyInput{Dice: []int{4, 4, 4, 4, 4, 4, 4, 4, 4, 4}},
			want: se.Difficulty{Value: 30, Dice: []int{4, 4, 4, 4, 4, 4, 4, 4, 4, 4}, Rolled: []int{3, 3, 3, 3, 3, 3, 3, 3, 3, 3}}},
		{name: "value and dice together", in: se.DifficultyInput{Value: ip(3), Dice: []int{6}},
			wantMsg: "Escolha a CD por número ou por dados, não os dois."},
		{name: "neither", in: se.DifficultyInput{}, wantMsg: "Informe a CD."},
		{name: "negative value", in: se.DifficultyInput{Value: ip(-1)}, wantMsg: "A CD vai de 0 a 999."},
		{name: "value over 999", in: se.DifficultyInput{Value: ip(1000)}, wantMsg: "A CD vai de 0 a 999."},
		{name: "invalid sides", in: se.DifficultyInput{Dice: []int{6, 7}},
			wantMsg: "Os dados da CD têm 4, 6, 8, 10, 12 ou 20 lados."},
		{name: "eleven dice", in: se.DifficultyInput{Dice: []int{4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4}},
			wantMsg: "A CD rola de 1 a 10 dados."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.in.Roll(fakeRoll)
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

func TestParseRestraintAndDisplay(t *testing.T) {
	if r, err := se.ParseRestraint("character"); err != nil || r != se.RestraintCharacter {
		t.Errorf("ParseRestraint: %v %v", r, err)
	}
	if _, err := se.ParseRestraint("rope"); !errors.Is(err, se.ErrInvalidParams) {
		t.Errorf("ParseRestraint unknown: %v", err)
	}
	if d, err := se.ParseDifficultyDisplay("afterRoll"); err != nil || d != se.DisplayAfterRoll {
		t.Errorf("ParseDifficultyDisplay: %v %v", d, err)
	}
	if _, err := se.ParseDifficultyDisplay("x"); !errors.Is(err, se.ErrInvalidParams) {
		t.Errorf("ParseDifficultyDisplay unknown: %v", err)
	}
}
