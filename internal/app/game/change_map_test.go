package game

import (
	"context"
	"encoding/json"
	"errors"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
	"sync"
	"testing"
)

type switchStore struct {
	boards map[uuid.UUID]*matchboard.Board
	fail   bool
	writes []appmatch.MapChangeData
}

func (s *switchStore) MapState(context.Context, uuid.UUID) (int64, []uuid.UUID, error) {
	return 0, nil, nil
}
func (s *switchStore) Destination(_ context.Context, m, id uuid.UUID) (*matchboard.Board, string, error) {
	if b := s.boards[id]; b != nil {
		return b, "Ponte", nil
	}
	return nil, "", errors.New("wrong campaign")
}
func (s *switchStore) PersistMapChange(_ context.Context, d appmatch.MapChangeData) error {
	if s.fail {
		return errors.New("rollback")
	}
	s.writes = append(s.writes, d)
	if d.Origin != nil {
		s.boards[d.Origin.MapUUID] = d.Origin
	}
	return nil
}
func TestChangeMapAtomic(t *testing.T) {
	grid := mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 20, Rows: 20, CellSize: 64}
	r, player := fogRoomOn(t, grid, nil, squareSlot(2, 3))
	a, b := uuid.New(), uuid.New()
	r.mapUUID = a
	r.visitedMaps = []uuid.UUID{a}
	store := &switchStore{boards: map[uuid.UUID]*matchboard.Board{b: {MapUUID: b, MatchUUID: r.matchUUID, Grid: grid}}}
	r.deps.MapDestination = store
	r.deps.MapWriter = store
	send := func(user, id uuid.UUID, revision int64) {
		raw, _ := json.Marshal(map[string]any{"type": "change_map", "payload": map[string]any{"mapUuid": id, "expectedRevision": revision}})
		r.handleClientMessage(&Client{userUUID: user, send: make(chan []byte, 10)}, raw)
	}
	send(player, b, 0)
	send(r.masterUUID, a, 0)
	send(r.masterUUID, uuid.New(), 0)
	store.fail = true
	send(r.masterUUID, b, 0)
	if r.mapUUID != a || len(r.pieces) != 1 || len(store.writes) != 0 {
		t.Fatal("failed change applied")
	}
	store.fail = false
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { send(r.masterUUID, b, 0) })
	}
	wg.Wait()
	if r.mapUUID != b || len(r.pieces) != 0 || len(store.writes) != 1 {
		t.Fatal("duplicate or missing change")
	}
	if got := decodeMapFull(t, r.buildMapFullState(player, false)); got.MapUUID != b.String() || got.MapRevision != 1 || len(got.VisitedMapUUIDs) > 0 {
		t.Fatalf("player %+v", got)
	}
	send(r.masterUUID, a, 1)
	send(r.masterUUID, b, 0)
	if r.mapUUID != a || len(r.pieces) != 1 || len(store.writes) != 2 || r.mapRevision != 2 {
		t.Fatal("revisited board lost or stale request applied")
	}
	if len(store.writes[1].Events) != 1 || store.writes[1].Events[0].Kind != "mapEntered" {
		t.Fatal("arrival missing")
	}
}
