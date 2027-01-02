package game_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func masterDoor(t *testing.T, master *websocket.Conn, kind string) {
	t.Helper()
	sendWS(t, master, "enqueue_master_action", map[string]any{
		"targetIds": []string{reachDoorID}, "interact": map[string]any{"kind": kind},
	})
}

func checkSecretMap(t *testing.T, board game.MapFullStatePayload, known, open bool) {
	t.Helper()
	for _, w := range board.Walls {
		if w.ID != reachDoorID {
			continue
		}
		if w.Revealed != known || w.Open != open || (known && (w.WallType != "secret_door" || w.DoorSubtype == nil)) || (!known && (w.WallType != "wall" || w.Locked || w.DoorSubtype != nil)) {
			t.Errorf("want known=%t open=%t, got %+v", known, open, w)
		}
		return
	}
	t.Fatalf("missing wall on map: %+v", board.Walls)
}

// A interação vale na abertura. O golpe cai só no fechamento.
// Quem entrou na sala entre esses dois instantes viu a porta, mas não quem a abriu.
func TestSecretDoorOpeningAndBlowHaveSeparateReaders(t *testing.T) {
	f := newSecretDoorFixture(t, secretPassage())
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(player)
	defer closeLobbySocket(observer)
	checkSecretMap(t, lastMapFullState(t, pc), false, false)
	request := doorRequest(f.npcID, "open")
	request["confirm"] = true
	request["attack"] = map[string]any{}
	sendWS(t, master, "enqueue_action", request)
	chatBarrier(t, master, mc)
	sendWS(t, master, "pull_action", game.PullActionPayload{ActionID: lastActionQueuedID(t, mc)})
	chatBarrier(t, master, mc, pc, bc)
	checkSecretMap(t, lastMapFullState(t, pc), true, true)
	checkSecretDeclaration(t, bc)
	if bc.count(game.MsgTypeWallStateChanged) != 0 || hasWall(lastMapFullState(t, bc).Walls, reachDoorID) {
		t.Fatal("observer behind divider learned of opening")
	}
	if len(f.roundRepo.closeData()) != 0 {
		t.Fatal("opening persisted before close")
	}
	// Agora o observador vê a passagem aberta. O mapa muda, o passado não.
	sendMasterMove(t, master, f.bystanderID, [3]int{4, 4, 0})
	chatBarrier(t, master, mc, pc, bc)
	checkSecretMap(t, lastMapFullState(t, bc), true, true)
	_, bc, board, state := f.reconnectSight(t, observer, f.bystanderUUID)
	checkSecretMap(t, board, true, true)
	if state.OpenTurn == nil || state.Resolution != nil {
		t.Fatal("unexpected open-turn snapshot for observer")
	}
	closeTurnAndWait(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	for id, c := range map[uuid.UUID]*collector{f.playerUUID: pc, f.bystanderUUID: bc, f.masterUUID: mc} {
		res := lastResolutionUpdated(t, c)
		if !res.IsSettled || len(res.Walls) != 2 || res.Walls[0].Kind != "attack" || res.Walls[0].EffectiveDamage <= 0 || !res.Walls[0].Open {
			t.Fatalf("lost blow or door state for %s: %+v", id, res.Walls)
		}
		failure := ""
		if c == bc {
			failure = "notApplicable"
		}
		if res.Walls[1].Failure != failure || res.Walls[1].Open != (c != bc) {
			t.Errorf("wrong reader for opening: %+v", res.Walls)
		}
		assertDoorHistory(t, f, id,
			apiMatch.WallResultResponse{WallID: reachDoorID, Kind: "attack", EffectiveDamage: res.Walls[0].EffectiveDamage},
			apiMatch.WallResultResponse{WallID: reachDoorID, Kind: "interact", Failure: failure})
	}
	if saved := lastClose(t, f); len(saved.Memories) != 2 || saved.Board == nil || len(saved.Board.Walls) != 2 || saved.Board.Walls[0].Revealed || saved.Board.Walls[1].Revealed {
		t.Errorf("individual discovery escaped into public board: %+v", saved.Board)
	}
}

func TestSecretDoorClosesBeforeObserverArrives(t *testing.T) {
	f := newSecretDoorFixture(t, secretPassage())
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(player)
	defer closeLobbySocket(observer)
	masterDoor(t, master, "open")
	masterDoor(t, master, "close")
	sendMasterMove(t, master, f.bystanderID, [3]int{4, 4, 0})
	chatBarrier(t, master, mc, pc, bc)
	checkSecretMap(t, lastMapFullState(t, bc), false, false)
	_, pc, board, _ := f.reconnectSight(t, player, f.playerUUID)
	checkSecretMap(t, board, true, false)
	// Alguém já conhece a porta. O NPC pode abrir sem novo aviso.
	sendWS(t, master, "enqueue_action", doorRequest(f.npcID, "toggle"))
	chatBarrier(t, master, mc)
	if len(errorCodes(t, mc)) > 0 || mc.count(game.MsgTypeActionQueued) != 1 {
		t.Fatalf("confirmation repeated for known door: %v", errorCodes(t, mc))
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	checkSecretMap(t, lastMapFullState(t, bc), true, true)
	if pc.count(game.MsgTypeWallStateChanged) != 1 || bc.count(game.MsgTypeWallStateChanged) != 1 {
		t.Fatal("missing the new opening")
	}
	closeTurnAndWait(t, master, mc)
}

func TestSecretDoorLockIsPrivateUntilDiscovery(t *testing.T) {
	for _, actor := range []string{"player", "npc"} {
		t.Run(actor, func(t *testing.T) {
			door := secretPassage()
			door.Locked = true
			f := newSecretDoorFixture(t, door)
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(observer)
			sender, id, expected := player, f.attackerID, "notApplicable"
			if actor == "npc" {
				sender, id, expected = master, f.npcID, "locked"
			}
			request := doorRequest(id, "open")
			request["confirm"] = true
			sendWS(t, sender, "enqueue_action", request)
			chatBarrier(t, sender, mc, pc)
			openNext(t, master, mc)
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			for pid, c := range map[uuid.UUID]*collector{f.masterUUID: mc, f.playerUUID: pc, f.bystanderUUID: bc} {
				failure := "notApplicable"
				if c == mc {
					failure = expected
				}
				if res := lastResolutionUpdated(t, c); len(res.Walls) != 1 || res.Walls[0].Failure != failure || res.Walls[0].Open || c.count(game.MsgTypeWallStateChanged) > 0 {
					t.Errorf("unexpected locked result for %s: %+v", pid, res.Walls)
				}
				assertDoorHistory(t, f, pid, apiMatch.WallResultResponse{WallID: reachDoorID, Kind: "interact", Failure: failure})
			}
		})
	}
}

func TestSecretDoorToggleMayCloseButCannotOpenWithoutConfirmation(t *testing.T) {
	for _, changed := range []bool{false, true} {
		name := "closes"
		if changed {
			name = "closed while queued"
		}
		t.Run(name, func(t *testing.T) {
			f := newSecretDoorFixture(t, secretPassage())
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(observer)
			sendMasterMove(t, master, f.attackerID, [3]int{12, 4, 0})
			masterDoor(t, master, "open")
			sendWS(t, master, "enqueue_action", doorRequest(f.npcID, "toggle"))
			if changed {
				masterDoor(t, master, "close")
			}
			chatBarrier(t, master, mc, pc, bc)
			if len(errorCodes(t, mc)) != 0 || mc.count(game.MsgTypeActionQueued) != 1 {
				t.Fatalf("toggle to close refused: %v", errorCodes(t, mc))
			}
			checkSecretMap(t, lastMapFullState(t, pc), false, false)
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			res := lastResolutionUpdated(t, mc)
			failure := ""
			if changed {
				failure = "notApplicable"
			}
			if len(res.Walls) != 1 || res.Walls[0].Open || res.Walls[0].Failure != failure || mc.count(game.MsgTypeWallStateChanged) != 2 {
				t.Errorf("wrong toggle: %+v", res.Walls)
			}
			if pc.count(game.MsgTypeWallStateChanged)+bc.count(game.MsgTypeWallStateChanged) != 0 {
				t.Fatal("a player learned the state out of sight")
			}
			closeTurnAndWait(t, master, mc)
		})
	}
}

// A declaração do ator visível é pública também quando ele tenta agir
// numa parede. O aviso e a confirmação continuam privados.
func checkSecretDeclaration(t *testing.T, c *collector) {
	t.Helper()
	msg := findMessage(t, c.snapshotMessages(), game.MsgTypeTurnOpened)
	var p game.TurnOpenedPayload
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(msg.Payload, []byte("confirm")) || p.Action.Interact == nil || !slices.Equal(p.Action.TargetID, []uuid.UUID{uuid.MustParse(reachDoorID)}) {
		t.Errorf("unexpected declaration: %s", msg.Payload)
	}
}
