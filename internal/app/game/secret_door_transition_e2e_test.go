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

// O PJ olha para A (a passagem secreta em x=640) através de B (a porta
// comum que barra a visão). O segundo jogador não vê nenhuma das duas.
func newDoorTransition(t *testing.T, secretOpen, dividerOpen, walking bool) *combatFixture {
	t.Helper()
	f := newCombatFixture(t, withBystander, withNPCTarget)
	seedDoorTransition(t, f, secretOpen, dividerOpen, walking)
	return f
}

func seedDoorTransition(t *testing.T, f *combatFixture, secretOpen, dividerOpen, walking bool) {
	t.Helper()
	a := secretPassage()
	a.P1, a.P2, a.Sense, a.Open = moveBoardWall.P1, moveBoardWall.P2, mapentity.SenseSight, secretOpen
	b, far := moveBoardWall, moveBoardWall
	b.ID, b.WallType, b.Open, b.HP, b.MaxHP = secondDoorID, mapentity.WallTypeDoor, dividerOpen, 1, 1
	b.P1[0], b.P2[0] = 624, 624
	far.P1[0], far.P2[0] = 832, 832
	col := 9
	if walking {
		// O passo até a porta atravessa a divisória apenas visual.
		col, b.P1[0], b.P2[0] = 8, 576, 576
	}
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, col, 4),
		squarePiece(statusNPCPieceID, f.npcID, 9, 5),
		squarePiece(bystanderPieceID, f.bystanderID, 14, 4),
	}, []mapentity.WallSegment{a, b, far})
}

func secretNotices(t *testing.T, c *collector) []bool {
	t.Helper()
	var states []bool
	for _, msg := range c.snapshotMessages() {
		if msg.Type != game.MsgTypeWallStateChanged {
			continue
		}
		var p game.WallStateChangedPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.WallID == reachDoorID {
			states = append(states, p.Open)
		}
	}
	return states
}

func TestSecretDoorMasterBatchFollowsEachChange(t *testing.T) {
	for _, tc := range []struct {
		name    string
		targets []string
		seen    []bool
	}{
		{"through", []string{reachDoorID, secondDoorID}, []bool{true}},
		{"blocked", []string{secondDoorID, reachDoorID}, nil},
		{"double", []string{reachDoorID, reachDoorID}, []bool{true, false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDoorTransition(t, false, true, false)
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(observer)
			checkSecretMap(t, lastMapFullState(t, pc), false, false)
			sendWS(t, master, "enqueue_master_action", map[string]any{
				"targetIds": tc.targets, "interact": map[string]any{"kind": "toggle"},
			})
			chatBarrier(t, master, mc, pc, bc)
			if got := secretNotices(t, pc); !slices.Equal(got, tc.seen) || len(secretNotices(t, bc)) != 0 {
				t.Errorf("secret notices %v, want %v", got, tc.seen)
			}
			records := f.masterActions.await(t, 2, 2*time.Second)
			for i, id := range tc.targets {
				_, playerSaw := records[i].ProjectFor(false, f.playerUUID)
				_, observerSaw := records[i].ProjectFor(false, f.bystanderUUID)
				if playerSaw != (id == secondDoorID || len(tc.seen) > 0) || observerSaw != (id == secondDoorID) {
					t.Errorf("history for %s: player=%v observer=%v", id, playerSaw, observerSaw)
				}
			}
			f.restart(t)
			m, p, o, _, after, _ := f.connectTable(t)
			defer closeLobbySocket(m)
			defer closeLobbySocket(p)
			defer closeLobbySocket(o)
			checkSecretMap(t, lastMapFullState(t, after), len(tc.seen) > 0, len(tc.seen) == 1)
		})
	}
}

func TestSecretDoorTurnBatchFollowsEachChange(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		targets                 []string
		actorIsPlayer           bool
		secretOpen, dividerOpen bool
		sawInteraction, known   bool
	}{
		{name: "through", targets: []string{reachDoorID, secondDoorID}, dividerOpen: true, sawInteraction: true, known: true},
		{name: "blocked", targets: []string{secondDoorID, reachDoorID}, dividerOpen: true},
		{name: "discovered later", targets: []string{reachDoorID, secondDoorID}, known: true},
		{name: "player discovers then closes", targets: []string{secondDoorID, reachDoorID}, actorIsPlayer: true, secretOpen: true, sawInteraction: true, known: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDoorTransition(t, tc.secretOpen, tc.dividerOpen, false)
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(observer)
			conn, actor := master, f.npcID
			if tc.actorIsPlayer {
				conn, actor = player, f.attackerID
			}
			request := doorRequest(actor, "toggle")
			request["targetId"], request["confirm"] = tc.targets, !tc.actorIsPlayer
			sendWS(t, conn, "enqueue_action", request)
			chatBarrier(t, conn, mc, pc)
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			var want []bool
			if tc.sawInteraction {
				want = []bool{!tc.secretOpen}
			}
			if got := secretNotices(t, pc); !slices.Equal(got, want) || len(secretNotices(t, bc)) != 0 {
				t.Errorf("secret notices %v, want %v", got, want)
			}
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			for pid, c := range map[uuid.UUID]*collector{f.masterUUID: mc, f.playerUUID: pc, f.bystanderUUID: bc} {
				walls := lastResolutionUpdated(t, c).Walls
				if len(walls) != 2 {
					t.Fatalf("walls = %+v", walls)
				}
				var history []apiMatch.WallResultResponse
				for i, id := range tc.targets {
					failure := ""
					if id == reachDoorID && (c == bc || (c == pc && !tc.sawInteraction)) {
						failure = "notApplicable"
					}
					if walls[i].WallID != id || walls[i].Failure != failure {
						t.Errorf("wrong reader for %s as %s: %+v", id, pid, walls[i])
					}
					history = append(history, apiMatch.WallResultResponse{WallID: id, Kind: "interact", Failure: failure})
				}
				assertDoorHistory(t, f, pid, history...)
			}
			_, _, board, _ := f.reconnectSight(t, player, f.playerUUID)
			checkSecretMap(t, board, tc.known, tc.known && !tc.secretOpen)
		})
	}
}

// Corrigir a permissão da porta descoberta não pode inverter um toggle
// já aceito. A porta comum é o controle para a repetição do alvo pelo PJ.
func TestSecretDoorRepeatedToggleLikeOrdinaryDoor(t *testing.T) {
	repeated := func(secret bool) []game.WallResultPayload {
		t.Helper()
		door := secretPassage()
		if !secret {
			door.WallType = mapentity.WallTypeDoor
		}
		f := newSecretDoorFixture(t, door)
		master, player, observer, mc, pc, bc := f.connectTable(t)
		defer closeLobbySocket(master)
		defer closeLobbySocket(player)
		defer closeLobbySocket(observer)
		masterDoor(t, master, "open")
		masterDoor(t, master, "close")
		chatBarrier(t, master, mc, pc, bc)
		request := doorRequest(f.attackerID, "toggle")
		request["targetId"] = []string{reachDoorID, reachDoorID}
		sendWS(t, player, "enqueue_action", request)
		chatBarrier(t, player, mc, pc)
		openNext(t, master, mc)
		closeTurnAndWait(t, master, mc)
		chatBarrier(t, master, mc, pc, bc)
		return lastResolutionUpdated(t, pc).Walls
	}
	ordinary, secret := repeated(false), repeated(true)
	if len(ordinary) != 2 || !ordinary[0].Open || !slices.Equal(ordinary, secret) {
		t.Fatalf("ordinary=%+v secret=%+v", ordinary, secret)
	}
}

func TestSecretDoorCloseOnArrival(t *testing.T) {
	for _, command := range []string{"close_then_next", "close_then_pull", "next", "pull", "walk"} {
		t.Run(command, func(t *testing.T) {
			walking := command == "walk"
			f := newDoorTransition(t, true, false, walking)
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(observer)
			if hasWall(lastMapFullState(t, pc).Walls, reachDoorID) {
				t.Fatal("player sees A before the opening")
			}
			request := doorRequest(f.attackerID, "close")
			if walking {
				request["move"] = game.MovePayload{Category: "Shift", Position: [3]int{9, 4, 0}}
			} else {
				sendWS(t, master, "enqueue_action", map[string]any{
					"actorId": f.npcID, "targetId": []string{secondDoorID}, "attack": map[string]any{},
				})
				openNext(t, master, mc)
			}
			sendWS(t, player, "enqueue_action", request)
			chatBarrier(t, player, mc, pc)
			if pc.count(game.MsgTypeActionEnqueued) != 1 {
				t.Fatalf("close not enqueued: %v", errorCodes(t, pc))
			}
			id := lastActionQueuedID(t, mc)
			if command == "close_then_next" || command == "close_then_pull" {
				closeTurnAndWait(t, master, mc)
			}
			if command == "pull" || command == "close_then_pull" {
				sendWS(t, master, "pull_action", game.PullActionPayload{ActionID: id})
			} else {
				openNext(t, master, mc)
			}
			chatBarrier(t, master, mc, pc, bc)
			opened, preview := lastTurnOpened(t, mc), lastResolutionUpdated(t, mc)
			want := game.WallResultPayload{WallID: reachDoorID, Kind: "interact", HP: 100, MaxHP: 100}
			if opened.ActionID != id || preview.TurnID != opened.TurnID || preview.IsSettled || !slices.Equal(preview.Walls, []game.WallResultPayload{want}) {
				t.Errorf("preview after discovery: %+v", preview.Walls)
			}
			if got := secretNotices(t, pc); !slices.Equal(got, []bool{false}) || len(secretNotices(t, bc)) != 0 {
				t.Errorf("missing private close: %v", got)
			}
			_, pc, board, _ := f.reconnectSight(t, player, f.playerUUID)
			checkSecretMap(t, board, true, false)
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			for pid, c := range map[uuid.UUID]*collector{f.masterUUID: mc, f.playerUUID: pc, f.bystanderUUID: bc} {
				expected := want
				if c == bc {
					expected.Failure = "notApplicable"
				}
				if got := lastResolutionUpdated(t, c); !got.IsSettled || !slices.Equal(got.Walls, []game.WallResultPayload{expected}) {
					t.Errorf("settled as %s: %+v", pid, got.Walls)
				}
				turns := f.historyTurnsJSON(t, pid, nil)
				var res struct{ Walls []apiMatch.WallResultResponse }
				if len(turns) == 0 || json.Unmarshal(turns[len(turns)-1]["resolution"], &res) != nil || len(res.Walls) != 1 || res.Walls[0].WallID != reachDoorID || res.Walls[0].Failure != expected.Failure {
					t.Errorf("history as %s: %+v", pid, res.Walls)
				}
			}
		})
	}
}
