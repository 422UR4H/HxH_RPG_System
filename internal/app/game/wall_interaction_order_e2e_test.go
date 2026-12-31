package game_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
)

const secondDoorID = "89c27fcc-b5e8-4b2a-b286-e98cbcc3ed84"

// A peça do autor toca as duas portas, nas bordas de baixo e de cima da casa (3, 4).
func newTwoDoorFixture(t *testing.T) *combatFixture {
	t.Helper()
	f := newCombatFixture(t, withBystander)
	a := reachDoor(false)
	a.HP, a.MaxHP = 100, 100
	b := a
	b.ID, b.P1[1], b.P2[1] = secondDoorID, 256, 256
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{
		squarePiece("actor", f.attackerID, 3, 4),
		squarePiece("observer", f.bystanderID, 3, 3),
	}, []mapentity.WallSegment{a, b})
	return f
}

func TestE2E_ConsecutiveTogglesOpenDifferentDoors(t *testing.T) {
	f := newTwoDoorFixture(t)
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer master.Close()   //nolint:errcheck
	defer player.Close()   //nolint:errcheck
	defer observer.Close() //nolint:errcheck

	for i, id := range []string{reachDoorID, secondDoorID} {
		sendWS(t, player, "enqueue_action", map[string]any{
			"actorId": f.attackerID, "targetId": []string{id}, "interact": map[string]any{"kind": "toggle"},
		})
		if !awaitCount(mc, game.MsgTypeActionQueued, i+1, 2*time.Second) {
			t.Fatalf("turn %d not queued: %v", i+1, errorCodes(t, pc))
		}
		openNext(t, master, mc)
		chatBarrier(t, master, mc, pc, bc)
		got := lastResolutionUpdated(t, mc)
		if got.IsSettled || len(got.Walls) != 1 || got.Walls[0].WallID != id || !got.Walls[0].Open {
			t.Errorf("turn %d should open only %s: %+v", i+1, id, got.Walls)
		}
	}
	sendWS(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
	chatBarrier(t, master, mc, pc, bc)
	board := lastClose(t, f).Board
	if len(f.roundRepo.closeData()) != 2 || board == nil || len(board.Walls) != 2 || !board.Walls[0].Open || !board.Walls[1].Open {
		t.Fatalf("both doors should be open after two turns: %+v", board)
	}
}

func TestE2E_WallResultsAfterOpening(t *testing.T) {
	a, b := uuid.MustParse(reachDoorID), uuid.MustParse(secondDoorID)
	openA := game.WallResultPayload{WallID: reachDoorID, Kind: "interact", HP: 100, MaxHP: 100, Open: true}
	openB := game.WallResultPayload{WallID: secondDoorID, Kind: "interact", HP: 100, MaxHP: 100, Open: true}
	hitA := game.WallResultPayload{WallID: reachDoorID, Kind: "attack", HP: 68, MaxHP: 100, Open: true, EffectiveDamage: 32}
	hitB := game.WallResultPayload{WallID: secondDoorID, Kind: "attack", HP: 68, MaxHP: 100, Open: true, EffectiveDamage: 32}
	for _, tc := range []struct {
		name, kind       string
		attack, destroyA bool
		targets          []uuid.UUID
		want             []game.WallResultPayload
	}{
		{"reordered doors", "open", false, false, []uuid.UUID{b, a}, []game.WallResultPayload{openB, openA}},
		{"reordered blows and toggles", "toggle", true, false, []uuid.UUID{b, a}, []game.WallResultPayload{hitB, openB, hitA, openA}},
		{"first door destroyed after toggle", "toggle", true, true, []uuid.UUID{a, b}, []game.WallResultPayload{openA, hitB, openB}},
		{"removed target keeps only its toggle", "toggle", true, false, []uuid.UUID{b}, []game.WallResultPayload{hitB, openB, openA}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTwoDoorFixture(t)
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer master.Close()   //nolint:errcheck
			defer player.Close()   //nolint:errcheck
			defer observer.Close() //nolint:errcheck
			request := map[string]any{
				"actorId": f.attackerID, "targetId": []uuid.UUID{a, b}, "interact": map[string]any{"kind": tc.kind},
			}
			if tc.attack {
				request["attack"] = map[string]any{}
			}
			sendWS(t, player, "enqueue_action", request)
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatalf("interaction not queued: %v", errorCodes(t, pc))
			}
			openNext(t, master, mc)
			if tc.destroyA {
				sendWS(t, master, "enqueue_master_action", map[string]any{
					"targetIds": []uuid.UUID{a}, "interact": map[string]any{"kind": "destroy"},
				})
			}
			sendWS(t, master, "edit_action", map[string]any{"targetIds": tc.targets})
			chatBarrier(t, master, mc, pc, bc)
			preview := lastResolutionUpdated(t, mc)
			if !mc.await(game.MsgTypeActionEdited, 2*time.Second) || preview.IsSettled || !slices.Equal(preview.Walls, tc.want) {
				t.Errorf("edited preview: %+v, want %+v", preview.Walls, tc.want)
			}
			if mc.count(game.MsgTypeWallStateChanged) != 2 || pc.count(game.MsgTypeResolutionUpdate) != 0 || bc.count(game.MsgTypeResolutionUpdate) != 0 {
				t.Error("expected just the two opening interactions and a master-only preview")
			}

			master, mc, _, state := f.reconnectSight(t, master, f.masterUUID)
			if state.OpenTurn == nil || !slices.Equal(state.OpenTurn.Action.TargetID, tc.targets) || state.Resolution == nil || !slices.Equal(state.Resolution.Walls, tc.want) {
				t.Errorf("master reconnect: turn %+v, resolution %+v", state.OpenTurn, state.Resolution)
			}
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			checkSettledDoor(t, game.ResolutionUpdatedPayload{TurnID: preview.TurnID, Walls: tc.want}, mc, pc, bc)
			for _, id := range []uuid.UUID{f.masterUUID, f.playerUUID, f.bystanderUUID} {
				var history struct{ Walls []apiMatch.WallResultResponse }
				if err := json.Unmarshal(f.historyTurnJSON(t, id)["resolution"], &history); err != nil {
					t.Fatal(err)
				}
				if len(history.Walls) != len(tc.want) {
					t.Fatalf("history as %s: %+v", id, history.Walls)
				}
				for i, w := range tc.want {
					if history.Walls[i] != (apiMatch.WallResultResponse{WallID: w.WallID, Kind: w.Kind, EffectiveDamage: w.EffectiveDamage, Failure: w.Failure}) {
						t.Errorf("history as %s: %+v, want order of %+v", id, history.Walls, tc.want)
						break
					}
				}
			}
		})
	}
}
