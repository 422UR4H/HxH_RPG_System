package skilltestwire_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
)

func TestStealthWithoutArtificialDifficulty(t *testing.T) {
	if skilltestwire.StealthOf(nil) != nil {
		t.Fatal("Escondido manual recebeu rolagem")
	}
	c := &skilltest.Check{State: skilltest.StateRolled, NoDifficulty: true, Outcome: &service.RollOutcome{Total: 32}}
	raw, err := json.Marshal(skilltestwire.StealthOf(c))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"total":32`) {
		t.Fatal(string(raw))
	}
	for _, k := range []string{"difficulty", "margin", "passed"} {
		if strings.Contains(string(raw), k) {
			t.Fatalf("campo inesperado %s em %s", k, raw)
		}
	}
}
