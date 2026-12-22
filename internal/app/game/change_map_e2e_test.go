package game_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type liveMapStore struct {
	sync.Mutex
	boards    *fakeBoardStore
	snapshots map[uuid.UUID]*matchboard.Board
	rev       int64
}

func (s *liveMapStore) MapState(context.Context, uuid.UUID) (int64, []uuid.UUID, error) {
	s.Lock()
	defer s.Unlock()
	var ids []uuid.UUID
	for id := range s.snapshots {
		ids = append(ids, id)
	}
	return s.rev, ids, nil
}
func (s *liveMapStore) Destination(_ context.Context, m, id uuid.UUID) (*matchboard.Board, string, error) {
	s.Lock()
	defer s.Unlock()
	if b := s.snapshots[id]; b != nil {
		return b, "Ponte", nil
	}
	return &matchboard.Board{MatchUUID: m, MapUUID: id, Grid: moveBoardGrid}, "Ponte", nil
}
func (s *liveMapStore) PersistMapChange(ctx context.Context, d appmatch.MapChangeData) error {
	s.Lock()
	defer s.Unlock()
	if d.Origin != nil {
		s.snapshots[d.Origin.MapUUID] = d.Origin
	}
	s.snapshots[d.Destination.MapUUID] = d.Destination
	s.rev++
	return s.boards.Save(ctx, d.Destination)
}

func TestChangeMapE2E(t *testing.T) {
	store := &liveMapStore{snapshots: map[uuid.UUID]*matchboard.Board{}}
	f := newCombatFixture(t, withBystander, withRoomDeps(func(d *game.RoomDeps) { d.MapDestination = store; d.MapWriter = store }))
	store.boards = f.boards
	f.seedBoard(t)
	master, player := f.connect(t)
	other := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	read := func(c *websocket.Conn) game.MapFullStatePayload {
		for {
			msg := readMessage(t, c)
			if msg.Type == game.MsgTypeError {
				t.Fatal(string(msg.Payload))
			}
			if msg.Type == game.MsgTypeMapFullState {
				var p game.MapFullStatePayload
				if err := json.Unmarshal(msg.Payload, &p); err != nil {
					t.Fatal(err)
				}
				return p
			}
		}
	}
	clients := []*websocket.Conn{master, player, other}
	a := read(master).MapUUID
	read(player)
	read(other)
	b := uuid.NewString()
	sendWS(t, master, "change_map", map[string]any{"mapUuid": b, "expectedRevision": 0})
	for i, c := range clients {
		board := read(c)
		if board.MapUUID != b || board.MapRevision != 1 || len(board.Pieces) != 0 || len(board.VisiblePolygons) != 0 || len(board.Walls) != 0 || (i == 0) != (len(board.VisitedMapUUIDs) == 2) {
			t.Fatalf("viewer %d: %+v", i, board)
		}
	}
	sendWS(t, master, "change_map", map[string]any{"mapUuid": a, "expectedRevision": 1})
	for i, c := range clients {
		board := read(c)
		if board.MapUUID != a || board.MapRevision != 2 || len(board.Pieces) != []int{2, 1, 1}[i] {
			t.Fatalf("revisit %d: %+v", i, board)
		}
		_ = c.Close()
	}
	f.restart(t)
	master, player = f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	if got := read(master); got.MapUUID != a || got.MapRevision != 2 || len(got.VisitedMapUUIDs) != 2 {
		t.Fatalf("restart: %+v", got)
	}
}

func TestChangeMapOpeningHistory(t *testing.T) {
	for _, withMap := range []bool{false, true} {
		store := &liveMapStore{snapshots: map[uuid.UUID]*matchboard.Board{}}
		f := newCombatFixture(t, inLobby, withRoomDeps(func(d *game.RoomDeps) { d.MapDestination = store; d.MapWriter = store }))
		store.boards = f.boards
		if withMap {
			f.seedBoard(t)
		}
		master, player := f.connect(t)
		mc := collectFrom(master)
		awaitSeated(t, mc, 1)
		sendWS(t, master, "start_match", struct{}{})
		if !mc.await(game.MsgTypeMatchStarted, 3*time.Second) {
			t.Fatal("failed to start")
		}
		events := f.events.snapshot()
		if withMap {
			if len(events) != 1 || events[0].Kind != "mapEntered" {
				t.Fatalf("opening: %v", events)
			}
			var entry struct{ Name, MapUUID string }
			if err := json.Unmarshal(events[0].Payload, &entry); err != nil || entry.Name != "Ponte" || entry.MapUUID == "" {
				t.Fatal("missing public name or id")
			}
		} else {
			if len(events) > 0 {
				t.Fatal("mapless opening recorded")
			}
			sendWS(t, master, "change_map", map[string]any{"mapUuid": uuid.NewString(), "expectedRevision": 0})
			if !awaitCount(mc, game.MsgTypeMapFullState, 2, 3*time.Second) {
				t.Fatal("no first board")
			}
		}
		_ = master.Close()
		_ = player.Close()
	}
}
