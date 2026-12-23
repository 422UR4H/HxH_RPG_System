package round

import (
	"slices"
	"strings"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
)

// O monte lido e a falha automática sobrevivem à linha; o Short (pedido de dados de um
// Derive) não é gravado.
func TestResolutionRecord_RollOutcomeRoundTrip(t *testing.T) {
	res := &service.TurnResolution{
		IsSettled: true,
		CharacterResults: []service.CharacterResult{{
			Hit:   service.RollOutcome{Dice: []int{9, 10}, Rolled: []int{3, 4, 9, 10}, DiceTotal: 19, Total: 19, Short: 2},
			Dodge: service.RollOutcome{AutoFailed: true},
		}},
	}
	raw, err := encodeResolution(res, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "short") || strings.Contains(string(raw), "Short") {
		t.Fatalf("Short was written: %s", raw)
	}
	got := DecodeResolution(raw)
	if len(got.CharacterResults) != 1 {
		t.Fatalf("character results = %+v", got.CharacterResults)
	}
	cr := got.CharacterResults[0]
	if !slices.Equal(cr.Hit.Rolled, []int{3, 4, 9, 10}) || cr.Hit.Short != 0 {
		t.Errorf("hit = %+v, want the pool back and no Short", cr.Hit)
	}
	if !cr.Dodge.AutoFailed {
		t.Errorf("dodge = %+v, want AutoFailed back", cr.Dodge)
	}
}

func TestResolutionRecord_KeepsCriticalDamageAndDies(t *testing.T) {
	res := &service.TurnResolution{
		IsSettled:        true,
		ActionResult:     service.RollResult{AutoFailed: true},
		CharacterResults: []service.CharacterResult{{EffectiveDamage: 40, CriticalDamage: true, Dies: true}},
	}
	raw, err := encodeResolution(res, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := DecodeResolution(raw)
	if !got.CharacterResults[0].CriticalDamage || !got.CharacterResults[0].Dies || !got.ActionResult.AutoFailed {
		t.Fatalf("lost on the round trip: %+v", got)
	}
}

func TestPhase4HistoryReturnedDamageRecord(t *testing.T) {
	raw, err := encodeResolution(&service.TurnResolution{
		IsSettled:        true,
		CharacterResults: []service.CharacterResult{{Returned: &service.ReturnedDamage{Raw: 30, Defense: service.RollOutcome{Total: 22, Dice: []int{8, 4}}, Final: 8}}},
		Return:           &service.ReturnResult{Final: 8, Dies: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := DecodeResolution(raw)
	if got.Return == nil || !got.Return.Dies || got.Return.Final != 8 {
		t.Fatalf("lost return: %s", raw)
	}
	if r := got.CharacterResults[0].Returned; r == nil || r.Raw != 30 || r.Defense.Total != 22 || !slices.Equal(r.Defense.Dice, []int{8, 4}) || r.Final != 8 {
		t.Fatalf("lost return defense: %s", raw)
	}
	legacy := DecodeResolution([]byte(`{"isSettled":true,"characters":[{"rawDamage":20}]}`))
	if legacy.Return != nil || legacy.CharacterResults[0].Returned != nil {
		t.Fatalf("unexpected return for legacy turn: %+v", legacy)
	}
}

func TestPhase4GrabResolutionRecord(t *testing.T) {
	for _, tc := range []struct{ name, record, want string }{
		{"legacy", "{}", ""}, {"avoided", `{"grab":{"contact":false}}`, `"contact":false`},
		{"veto", `{"grab":{"contact":true,"held":true,"vetoed":true}}`, `"vetoed":true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := DecodeResolution([]byte(`{"isSettled":true,"characters":[` + tc.record + `]}`))
			raw, err := encodeResolution(res, nil)
			if err != nil {
				t.Fatal(err)
			}
			if (tc.want == "" && strings.Contains(string(raw), `"grab"`)) || !strings.Contains(string(raw), tc.want) {
				t.Fatalf("grab record changed: %s", raw)
			}
		})
	}
}
