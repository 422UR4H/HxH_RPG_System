package matchsession_test

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestAdjustStatusBarRejectsLockedAura(t *testing.T) {
	s, ids := raceSessionWithSheets(t, enum.Race, uuid.New())
	sh, err := s.GetCharSheet(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	aura := sh.GetAllStatusBar()[enum.Aura].(*status.AuraPoints)
	aura.Bar = status.ReconstructBar(0, 27, 40)
	for _, expected := range []int{26, 27} {
		_, err := s.AdjustStatusBar(ids[0], "aura", "add", 1, expected)
		if err == nil || errors.Is(err, matchsession.ErrStaleStatusBar) || aura.GetCurrent() != 27 {
			t.Fatalf("locked aura: expected=%d err=%v current=%d", expected, err, aura.GetCurrent())
		}
	}
}

func TestAdjustStatusBar(t *testing.T) {
	s, ids := raceSessionWithSheets(t, enum.Race, uuid.New())
	id := ids[0]
	sh, err := s.GetCharSheet(id)
	if err != nil {
		t.Fatal(err)
	}
	// Com Aura liberada, a recusa de um valor negativo testa o limite da barra.
	conscience := sh.GetSpiritualAttributes()[enum.Conscience]
	if err := sh.IncreaseExpForSkill(experience.NewUpgradeCascade(conscience.GetNextLvlBaseExp()), enum.Coa); err != nil {
		t.Fatal(err)
	}
	if sh.AvailableStatusBar(enum.Aura) == nil {
		t.Fatal("expected aura to be available after awakening")
	}
	bars := sh.GetAllStatusBar()
	hp := bars[enum.Health]
	current, minimum := hp.GetCurrent(), hp.GetMin()
	if minimum >= 0 {
		t.Fatal("expected a negative health minimum")
	}
	for _, tc := range []struct {
		resource, operation string
		value               int
	}{
		{"unknown", "set", 1}, {"hp", "other", 1}, {"hp", "set", current},
		{"hp", "add", 0}, {"hp", "subtract", -1}, {"hp", "add", math.MaxInt},
		{"hp", "subtract", math.MaxInt}, {"hp", "set", minimum - 1},
		{"hp", "set", hp.GetMax() + 1},
	} {
		t.Run(fmt.Sprintf("reject %s %s %d", tc.resource, tc.operation, tc.value), func(t *testing.T) {
			if _, err := s.AdjustStatusBar(id, tc.resource, tc.operation, tc.value, current); err == nil || hp.GetCurrent() != current {
				t.Fatalf("%+v: err=%v HP=%d", tc, err, hp.GetCurrent())
			}
		})
	}
	for resource, name := range map[string]enum.StatusName{"sp": enum.Stamina, "aura": enum.Aura} {
		t.Run(resource+" rejects negative values", func(t *testing.T) {
			before := bars[name].GetCurrent()
			if _, err := s.AdjustStatusBar(id, resource, "set", -1, before); err == nil || errors.Is(err, matchsession.ErrStaleStatusBar) || bars[name].GetCurrent() != before {
				t.Fatalf("negative %s: %v", resource, err)
			}
		})
	}
	if _, err := s.AdjustStatusBar(uuid.New(), "hp", "set", minimum, current); !errors.Is(err, matchsession.ErrCharSheetNotFound) {
		t.Fatalf("unknown participant: %v", err)
	}
	if _, err := s.AdjustStatusBar(id, "hp", "set", minimum, current-1); !errors.Is(err, matchsession.ErrStaleStatusBar) || hp.GetCurrent() != current {
		t.Fatalf("stale: %v HP=%d", err, hp.GetCurrent())
	}
	for _, tc := range []struct {
		operation   string
		value, want int
	}{
		{"subtract", current - minimum, minimum}, {"add", 1, minimum + 1}, {"set", 0, 0},
	} {
		got, err := s.AdjustStatusBar(id, "hp", tc.operation, tc.value, hp.GetCurrent())
		if err != nil || got != tc.want || hp.GetCurrent() != tc.want || s.IsDead(id) {
			t.Fatalf("%+v: %v HP=%d", tc, err, got)
		}
	}
	// Mesmo uma ficha importada com Vida abaixo do mínimo respeita o piso ao somar.
	if err := hp.SetCurrent(minimum - 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdjustStatusBar(id, "hp", "add", 1, minimum-2); err == nil || hp.GetCurrent() != minimum-2 {
		t.Fatal("accepted an adjustment below the minimum")
	}
	s.ReplaceStatusEffects(id, []statuseffect.Effect{{ID: uuid.New(), CharacterID: id, Kind: statuseffect.KindDead}})
	if _, err := s.AdjustStatusBar(id, "hp", "set", 1, minimum-2); err == nil || hp.GetCurrent() != minimum-2 || !s.IsDead(id) {
		t.Fatal("manual changes cannot undo death")
	}
}

// Um ajuste de Vida muda o que a cobrança dos status calcula: a prévia pendente do relógio fica
// velha. Um ajuste recusado não mexe em nada e não a envelhece.
func TestAdjustStatusBarHPStalesChargePreview(t *testing.T) {
	s, ids := raceSessionWithSheets(t, enum.Race, uuid.New())
	sh, err := s.GetCharSheet(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	hp := sh.GetAllStatusBar()[enum.Health]
	before := s.StatusVersion()
	if _, err := s.AdjustStatusBar(ids[0], "hp", "subtract", 1, hp.GetCurrent()+1); !errors.Is(err, matchsession.ErrStaleStatusBar) {
		t.Fatalf("stale adjust: %v", err)
	}
	if s.StatusVersion() != before {
		t.Fatal("a refused adjust bumped the status version")
	}
	if _, err := s.AdjustStatusBar(ids[0], "hp", "subtract", 1, hp.GetCurrent()); err != nil {
		t.Fatal(err)
	}
	if s.StatusVersion() == before {
		t.Fatal("hp adjust left the status version alone: a pending clock preview would apply stale HP")
	}
}
