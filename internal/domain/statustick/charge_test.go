package statustick_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
)

func TestCharacterChargeHPLost(t *testing.T) {
	tests := []struct {
		name   string
		losses []statustick.Loss
		want   int
	}{
		{"none", nil, 0},
		{"sum of seconds", []statustick.Loss{{HP: 1}, {HP: 2}, {HP: 3}}, 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (statustick.CharacterCharge{Losses: tt.losses}).HPLost(); got != tt.want {
				t.Errorf("HPLost = %d, want %d", got, tt.want)
			}
		})
	}
}
