package game_test

import (
	"encoding/json"
	"slices"
	"testing"

	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
)

// O PJ e o NPC tocam lados opostos da porta. Outra parede separa o observador.
func newSecretDoorFixture(t *testing.T, door mapentity.WallSegment) *combatFixture {
	t.Helper()
	f := newCombatFixture(t, withBystander, withNPCTarget)
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 3, 4),
		squarePiece(statusNPCPieceID, f.npcID, 3, 5),
		squarePiece(bystanderPieceID, f.bystanderID, 14, 4),
	}, []mapentity.WallSegment{door, moveBoardWall})
	return f
}

func secretPassage() mapentity.WallSegment {
	door := reachDoor(false)
	sub := mapentity.DoorSubtypeBasic
	door.WallType, door.DoorSubtype = mapentity.WallTypeSecretDoor, &sub
	door.HP, door.MaxHP = 100, 100
	return door
}

func doorRequest(actor uuid.UUID, kind string) map[string]any {
	return map[string]any{"actorId": actor, "targetId": []string{reachDoorID}, "interact": map[string]any{"kind": kind}}
}

func assertDoorHistory(t *testing.T, f *combatFixture, pid uuid.UUID, want ...apiMatch.WallResultResponse) {
	t.Helper()
	var res struct{ Walls []apiMatch.WallResultResponse }
	if err := json.Unmarshal(f.historyTurnJSON(t, pid)["resolution"], &res); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Walls, want) {
		t.Errorf("history as %s: %+v, want %+v", pid, res.Walls, want)
	}
}

func TestSecretDoorUnknownPlayerActsOnPlainWall(t *testing.T) {
	for _, kind := range []string{"open", "close", "toggle"} {
		for _, typ := range []mapentity.WallType{mapentity.WallTypeWall, mapentity.WallTypeSecretDoor} {
			t.Run(kind+"/"+string(typ), func(t *testing.T) {
				door := secretPassage()
				door.WallType = typ
				if typ == mapentity.WallTypeWall {
					door.DoorSubtype = nil
				}
				f := newSecretDoorFixture(t, door)
				master, player, observer, mc, pc, bc := f.connectTable(t)
				defer closeLobbySocket(master)
				defer closeLobbySocket(player)
				defer closeLobbySocket(observer)
				request := doorRequest(f.attackerID, kind)
				request["confirm"] = true
				request["attack"] = map[string]any{}
				sendWS(t, player, "enqueue_action", request)
				chatBarrier(t, player, mc, pc)
				if pc.count(game.MsgTypeActionEnqueued) != 1 {
					t.Fatalf("interaction not queued: %v", errorCodes(t, pc))
				}
				openNext(t, master, mc)
				chatBarrier(t, master, mc, pc, bc)
				if mc.count(game.MsgTypeWallStateChanged) != 0 {
					t.Error("player changed an undiscovered wall")
				}
				if pc.count(game.MsgTypeResolutionUpdate) != 0 || bc.count(game.MsgTypeResolutionUpdate) != 0 {
					t.Error("a player got the preview")
				}
				sendGeomDash(t, player, f.attackerID, [3]int{3, 4, 0}, [3]int{3, 5, 0})
				chatBarrier(t, player, pc)
				if !slices.Contains(errorCodes(t, pc), "move_blocked") {
					t.Errorf("wall should still block movement: %v", errorCodes(t, pc))
				}
				closeTurnAndWait(t, master, mc)
				chatBarrier(t, master, mc, pc, bc)
				for id, c := range map[uuid.UUID]*collector{f.masterUUID: mc, f.playerUUID: pc, f.bystanderUUID: bc} {
					got := lastResolutionUpdated(t, c)
					want := []game.WallResultPayload{
						{WallID: reachDoorID, Kind: "attack", HP: 68, MaxHP: 100, EffectiveDamage: 32},
						{WallID: reachDoorID, Kind: "interact", HP: 100, MaxHP: 100, Failure: "notApplicable"},
					}
					if !got.IsSettled || !slices.Equal(got.Walls, want) {
						t.Errorf("settled as %s: %+v, want %+v", id, got.Walls, want)
					}
					assertDoorHistory(t, f, id,
						apiMatch.WallResultResponse{WallID: reachDoorID, Kind: "attack", EffectiveDamage: 32},
						apiMatch.WallResultResponse{WallID: reachDoorID, Kind: "interact", Failure: "notApplicable"})
				}
			})
		}
	}
}

func TestSecretDoorNPCConfirmation(t *testing.T) {
	for _, kind := range []string{"open", "toggle"} {
		t.Run(kind, func(t *testing.T) {
			f := newSecretDoorFixture(t, secretPassage())
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(observer)
			request := doorRequest(f.npcID, kind)
			sendWS(t, master, "enqueue_action", request)
			chatBarrier(t, master, mc, pc, bc)
			if !slices.Equal(errorCodes(t, mc), []string{"secret_door_unconfirmed"}) || mc.count(game.MsgTypeActionQueued) != 0 {
				t.Fatalf("expected private warning before queue: errors=%v queued=%d", errorCodes(t, mc), mc.count(game.MsgTypeActionQueued))
			}
			if got := lastError(t, mc); got.Message != "Nenhum jogador conhece esta porta." || mc.count(game.MsgTypeActionEnqueued) != 0 {
				t.Fatalf("unexpected warning or acceptance: %+v", got)
			}
			if len(errorCodes(t, pc))+len(errorCodes(t, bc)) != 0 {
				t.Fatal("warning reached players")
			}
			request["confirm"] = true
			sendWS(t, master, "enqueue_action", request)
			chatBarrier(t, master, mc)
			if mc.count(game.MsgTypeActionQueued) != 1 {
				t.Fatalf("confirmed interaction not queued: %v", errorCodes(t, mc))
			}
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			if p := lastResolutionUpdated(t, mc); len(p.Walls) != 1 || !p.Walls[0].Open || pc.count(game.MsgTypeWallStateChanged) != 1 || bc.count(game.MsgTypeWallStateChanged) != 0 {
				t.Errorf("expected the door to open for the nearby player only: %v / %v", messageTypes(pc.snapshotMessages()), messageTypes(bc.snapshotMessages()))
			}
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			for id, c := range map[uuid.UUID]*collector{f.masterUUID: mc, f.playerUUID: pc, f.bystanderUUID: bc} {
				want := game.WallResultPayload{WallID: reachDoorID, Kind: "interact", HP: 100, MaxHP: 100, Open: true}
				if c == bc {
					want.Open, want.Failure = false, "notApplicable"
				}
				if got := lastResolutionUpdated(t, c); !got.IsSettled || !slices.Equal(got.Walls, []game.WallResultPayload{want}) {
					t.Errorf("settled as %s: %+v want %+v", id, got.Walls, want)
				}
				assertDoorHistory(t, f, id, apiMatch.WallResultResponse{WallID: reachDoorID, Kind: "interact", Failure: want.Failure})
			}
		})
	}
}

func TestSecretDoorDiscoveredPlayerCanOpenAndCross(t *testing.T) {
	f := newSecretDoorFixture(t, secretPassage())
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(player)
	defer closeLobbySocket(observer)
	masterDoor(t, master, "open")
	masterDoor(t, master, "close")
	chatBarrier(t, master, mc, pc, bc)
	sendWS(t, player, "enqueue_action", doorRequest(f.attackerID, "open"))
	chatBarrier(t, player, mc, pc)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	if pc.count(game.MsgTypeWallStateChanged) != 3 || bc.count(game.MsgTypeWallStateChanged) != 0 {
		t.Fatal("the known passage did not reopen for its reader alone")
	}
	sendGeomDash(t, player, f.attackerID, [3]int{3, 4, 0}, [3]int{3, 5, 0})
	chatBarrier(t, player, mc, pc)
	if pc.count(game.MsgTypeActionEnqueued) != 2 || len(errorCodes(t, pc)) != 0 {
		t.Fatalf("passage blocked after discovery: %v", errorCodes(t, pc))
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	if pc.count(game.MsgTypePieceMoved) != 1 || bc.count(game.MsgTypePieceMoved) != 0 {
		t.Fatal("expected the player alone to see the crossing")
	}
	closeTurnAndWait(t, master, mc)
}

// O divisor em x=640 bloqueia só a visão. A travessia de 6 para 13 cruza
// também a porta em x=768, aberta mas desconhecida pelas duas peças do PJ.
func TestSecretDoorMovementAndEscape(t *testing.T) {
	for _, verb := range []string{"move", "attach_reaction", "enqueue_action"} {
		t.Run(verb, func(t *testing.T) {
			f := newCombatFixture(t, withVictimPiece)
			door := bandWall(doorID.String(), 12*64, 6.5*64, 64)
			door.WallType, door.Open = mapentity.WallTypeSecretDoor, true
			f.seedBoardWith(t, moveBoardWall, door)
			master, player := f.connect(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			mc, pc := collectFrom(master), collectFrom(player)
			chatBarrier(t, master, mc, pc)
			id := uuid.Nil
			if verb != "move" {
				id = f.openAttackOn(t, player, master, mc)
			}
			try := func() {
				t.Helper()
				to := [3]int{13, 6, 0}
				if verb == "move" {
					sendGeomDash(t, player, f.victimID, escapeFrom, to)
				} else {
					sendWS(t, player, verb, game.ActionPayload{ActorID: f.victimID, ReactToID: id, ReactionKind: "escape", Dodge: &game.DodgePayload{}, Move: &game.MovePayload{Category: "Dash", Position: to}})
				}
				chatBarrier(t, player, mc, pc)
			}
			try()
			if !slices.Equal(errorCodes(t, pc), []string{"move_blocked"}) {
				t.Fatalf("undeclared passage allowed %s, errors=%v", verb, errorCodes(t, pc))
			}
			changeSightDoor(t, master, "reveal")
			chatBarrier(t, master, mc, pc)
			if pc.count(game.MsgTypeWallRevealed) != 1 {
				t.Fatal("missing global reveal")
			}
			before := mc.count(game.MsgTypeResolutionUpdate)
			try()
			if len(errorCodes(t, pc)) != 1 || (verb == "move" && pc.count(game.MsgTypeActionEnqueued) != 1) || (verb != "move" && mc.count(game.MsgTypeResolutionUpdate) != before+1) {
				t.Errorf("revealed door still blocked %s: errors=%v, master=%v", verb, errorCodes(t, pc), messageTypes(mc.snapshotMessages()))
			}
		})
	}
}
