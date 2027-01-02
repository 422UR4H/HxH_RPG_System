package game_test

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func readLobbyMessage(t *testing.T, conn *websocket.Conn, want game.MessageType) json.RawMessage {
	t.Helper()
	msg := readMessage(t, conn)
	if msg.Type != want {
		t.Fatalf("esperava %s, recebi %s %s", want, msg.Type, msg.Payload)
	}
	return msg.Payload
}

func checkLobbyClose(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, data, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNoStatusReceived) {
		t.Errorf("esperava o fechamento sem código, recebi %s %v", data, err)
	}
}

func checkReplacedTab(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	var p game.ErrorPayload
	if raw := readLobbyMessage(t, conn, game.MsgTypeError); json.Unmarshal(raw, &p) != nil || p.Code != "connection_replaced" {
		t.Fatalf("esperava connection_replaced, recebi %s", raw)
	}
	checkLobbyClose(t, conn)
}

func checkReplacementLobby(t *testing.T, next *websocket.Conn, matchID uuid.UUID, wantMasters map[uuid.UUID]bool) {
	t.Helper()
	raw := readLobbyMessage(t, next, game.MsgTypeRoomState)
	var state game.RoomStatePayload
	if json.Unmarshal(raw, &state) != nil || state.State != "lobby" || state.MatchUUID != matchID {
		t.Fatalf("esperava o lobby, recebi %s", raw)
	}
	for _, p := range state.Players {
		if master, ok := wantMasters[p.UUID]; !ok || p.IsMaster != master || !p.IsOnline {
			t.Fatalf("participante inesperado %+v", p)
		}
		delete(wantMasters, p.UUID)
	}
	if len(wantMasters) != 0 {
		t.Fatalf("ausentes no primeiro estado %v", wantMasters)
	}
	readLobbyMessage(t, next, game.MsgTypeMapFullState)
}

// A WritePump antiga só começa depois do comando do mestre. Assim a fila
// ainda contém o retrato e o aviso de substituição quando o comando chega.
func TestLobbyReplacementWhileOldTabDrains(t *testing.T) {
	for _, command := range []string{"cancel_lobby", "kick_player", "stop"} {
		t.Run(command, func(t *testing.T) {
			f := newCombatFixture(t, inLobby, withBystander)
			f.seedBoard(t)
			master, third := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer third.Close()  //nolint:errcheck
			readLobbyMessage(t, master, game.MsgTypeMapFullState)
			readLobbyMessage(t, master, game.MsgTypePlayerJoined)
			readLobbyMessage(t, third, game.MsgTypeMapFullState)
			room, _ := f.hub.GetRoom(f.matchUUID)

			server, previous := newBareWSConn(t)
			defer server.Close() //nolint:errcheck
			old := game.NewClient(f.bystanderUUID, server, "anterior")
			if err := room.Register(old); err != nil {
				t.Fatal(err)
			}
			go old.ReadPump()
			readLobbyMessage(t, master, game.MsgTypePlayerJoined)
			readLobbyMessage(t, third, game.MsgTypePlayerJoined)
			closed, unlock := room.PauseReplacementForTest(old)
			resume := sync.OnceFunc(unlock)
			defer resume()
			next := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer next.Close() //nolint:errcheck
			select {
			case <-closed:
			case <-time.After(2 * time.Second):
				t.Fatal("a troca não fechou a aba antiga")
			}

			switch command {
			case "cancel_lobby":
				sendWS(t, master, command, struct{}{})
				readLobbyMessage(t, master, game.MsgTypeLobbyClosed)
				readLobbyMessage(t, third, game.MsgTypeLobbyClosed)
			case "kick_player":
				sendWS(t, master, command, game.KickPlayerPayload{PlayerUUID: f.playerUUID})
				for _, conn := range []*websocket.Conn{master, third} {
					raw := readLobbyMessage(t, conn, game.MsgTypePlayerKicked)
					var p game.PlayerKickedPayload
					if json.Unmarshal(raw, &p) != nil || p.UUID != f.playerUUID {
						t.Fatalf("expulsão incorreta %s", raw)
					}
				}
			case "stop":
				room.Stop()
			}
			// O mestre pode ter sido o primeiro destinatário. Espere o envio
			// aos demais terminar antes de liberar a fila antiga.
			room.WithSessionLockForTest(func() {})
			go old.WritePump()
			readLobbyMessage(t, previous, game.MsgTypeRoomState)
			readLobbyMessage(t, previous, game.MsgTypeMapFullState)
			checkReplacedTab(t, previous)
			resume()

			if command != "cancel_lobby" {
				want := map[uuid.UUID]bool{f.masterUUID: true, f.bystanderUUID: false}
				if command == "stop" {
					want[f.playerUUID] = false
				}
				checkReplacementLobby(t, next, f.matchUUID, want)
				readLobbyMessage(t, master, game.MsgTypePlayerJoined)
			}
			if command == "stop" {
				readLobbyMessage(t, third, game.MsgTypePlayerJoined)
			}
			if command == "kick_player" {
				sendWS(t, master, "cancel_lobby", struct{}{})
				readLobbyMessage(t, master, game.MsgTypeLobbyClosed)
			}
			if command != "stop" {
				readLobbyMessage(t, next, game.MsgTypeLobbyClosed)
			}
			for _, conn := range []*websocket.Conn{next, master, third} {
				checkLobbyClose(t, conn)
			}
			select {
			case <-room.StoppedForTest():
				if room.GetState() != game.RoomStateClosed || room.ClientCount() != 0 {
					t.Fatal("a sala voltou a aceitar jogadores ou manteve conexões")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("a sala não parou")
			}
		})
	}
}

func TestCancelLobbyDuringRegistration(t *testing.T) {
	for _, phase := range []string{"before replacement", "after room state"} {
		t.Run(phase, func(t *testing.T) {
			f := newCombatFixture(t, inLobby)
			f.seedBoard(t)
			master, old := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer old.Close()    //nolint:errcheck
			readLobbyMessage(t, master, game.MsgTypeMapFullState)
			readLobbyMessage(t, master, game.MsgTypePlayerJoined)
			readLobbyMessage(t, old, game.MsgTypeMapFullState)
			room, _ := f.hub.GetRoom(f.matchUUID)
			b := pauseLobby(t)
			if phase == "before replacement" {
				room.SetLobbyHooksForTest(b.pause, nil)
			} else {
				room.SetAfterMapSnapshotForTest(b.pause)
			}
			next := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
			defer next.Close() //nolint:errcheck
			b.await(t)
			if phase == "after room state" {
				checkReplacedTab(t, old)
				readLobbyMessage(t, next, game.MsgTypeRoomState)
			}
			sendWS(t, master, "cancel_lobby", struct{}{})
			readLobbyMessage(t, master, game.MsgTypeLobbyClosed)
			b.resume()
			if phase == "before replacement" {
				readLobbyMessage(t, old, game.MsgTypeLobbyClosed)
				checkLobbyClose(t, old)
			}
			readLobbyMessage(t, next, game.MsgTypeLobbyClosed)
			checkLobbyClose(t, next)
			checkLobbyClose(t, master)
		})
	}
}

// O mapa só volta na troca. Ao reenviá-lo ao mestre, Run já incluiu a
// aba nova em clients e ainda não enfileirou o primeiro room_state dela.
func TestCancelLobbyWhileRepublishingRecoveredBoard(t *testing.T) {
	f := newCombatFixture(t, inLobby, withRoomDeps(func(d *game.RoomDeps) {
		d.LoadBoardUC = &flakyBoardLoader{
			outcomes: []bool{true, true, false},
			board:    &matchboard.Board{MapUUID: uuid.New(), Grid: moveBoardGrid},
		}
	}))
	master, old := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer old.Close()    //nolint:errcheck
	for _, c := range []*websocket.Conn{master, old} {
		raw := readLobbyMessage(t, c, game.MsgTypeError)
		var p game.ErrorPayload
		if json.Unmarshal(raw, &p) != nil || p.Code != "board_unavailable" {
			t.Fatalf("esperava board_unavailable, recebi %s", raw)
		}
	}
	readLobbyMessage(t, master, game.MsgTypePlayerJoined)
	room, _ := f.hub.GetRoom(f.matchUUID)
	b := pauseLobby(t)
	room.SetAfterMapSnapshotForTest(sync.OnceFunc(b.pause))
	next := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer next.Close() //nolint:errcheck
	b.await(t)
	checkReplacedTab(t, old)
	sendWS(t, master, "cancel_lobby", struct{}{})
	readLobbyMessage(t, master, game.MsgTypeLobbyClosed)
	b.resume()
	readLobbyMessage(t, next, game.MsgTypeLobbyClosed)
	checkLobbyClose(t, next)
	checkLobbyClose(t, master)
}
