package service_test

import (
	"testing"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
)

func TestSecretDoorUnknownCharacterHasNoPassage(t *testing.T) {
	for _, kind := range []action.InteractKind{action.InteractOpen, action.InteractClose, action.InteractToggle} {
		t.Run(string(kind), func(t *testing.T) {
			door := mapentity.WallSegment{ID: "door", WallType: mapentity.WallTypeSecretDoor, Open: kind == action.InteractClose}
			hand := &action.Interact{Kind: kind}
			if got, ok := service.ApplyWallInteract(door, hand, false); ok || got != door {
				t.Errorf("unrevealed door changed: %+v ok=%t", got, ok)
			}
			door.Locked = true
			if got, ok := service.ApplyWallInteract(door, hand, true); !ok || got.Open == door.Open {
				t.Errorf("master's hand failed: %+v", got)
			}
			door.Revealed, door.Locked = true, false
			if got, ok := service.ApplyWallInteract(door, hand, false); !ok || got.Open == door.Open {
				t.Errorf("revealed passage failed: %+v", got)
			}
		})
	}
}

func TestSecretDoorProjectionMasksWithoutDroppingResults(t *testing.T) {
	sub := mapentity.DoorSubtypeBasic
	door := mapentity.WallSegment{ID: "door", WallType: mapentity.WallTypeSecretDoor, DoorSubtype: &sub, Open: true, Locked: true}
	res := &service.TurnResolution{IsSettled: true, WallResults: []service.WallResult{
		{Kind: service.WallResultKindAttack, UpdatedWall: door, EffectiveDamage: 8},
		{Kind: service.WallResultKindInteract, UpdatedWall: door, Failure: "locked"},
		{Kind: service.WallResultKindInteract, UpdatedWall: door, Failure: "noRoll"},
	}}
	player := service.ProjectResolution(res, service.Viewer{})
	if len(player.WallResults) != 3 {
		t.Fatalf("expected three masked results, got %+v", player.WallResults)
	}
	for i, want := range []string{"", "notApplicable", "noRoll"} {
		got := player.WallResults[i]
		if got.Failure != want || got.UpdatedWall != (mapentity.WallSegment{ID: "door", WallType: mapentity.WallTypeWall}) {
			t.Errorf("masked result %d: %+v", i, got)
		}
	}
	if player.WallResults[0].EffectiveDamage != 8 {
		t.Error("lost wall damage")
	}
	master := service.ProjectResolution(res, service.Viewer{IsMaster: true})
	if master.WallResults[1].UpdatedWall != door || master.WallResults[1].Failure != "locked" {
		t.Error("player projection changed master's result")
	}
}
