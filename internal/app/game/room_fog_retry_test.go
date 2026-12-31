package game

import (
	"context"
	"encoding/json"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/google/uuid"
)

type savedFog []fog.PlayerMemory

func (m savedFog) FindByMatchMap(context.Context, uuid.UUID, uuid.UUID) ([]fog.PlayerMemory, error) {
	return m, nil
}

func TestFogRetryOrdersMapUpdates(t *testing.T) {
	for _, first := range []string{"recovery", "move"} {
		t.Run(first, func(t *testing.T) {
			// O relógio de synctest não avança enquanto se disputa uma trava.
			limit := time.After(5 * time.Second)
			synctest.Test(t, func(t *testing.T) {
				testFogRetryOrder(t, first, limit)
			})
		})
	}
}

func testFogRetryOrder(t *testing.T, first string, limit <-chan time.Time) {
	grid := mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 20, Rows: 20, CellSize: 64}
	wall := mapentity.WallSegment{
		ID: "muro", P1: [2]float64{512, 0}, P2: [2]float64{512, 640},
		WallType: mapentity.WallTypeWall, Material: mapentity.WallMaterialStone,
		Sense: mapentity.SenseSight, HP: 100, MaxHP: 100,
	}
	old := wall
	old.ID, old.P1[0], old.P2[0] = "antiga", 704, 704
	r, id := fogRoomOn(t, grid, []mapentity.WallSegment{wall, old}, squareSlot(2, 2))
	r.mapUUID, r.boardLoaded, r.partialMemory = uuid.New(), true, true
	r.session.SetMapUUID(r.mapUUID)
	if _, err := r.session.RecomputeVisibility(id); err != nil {
		t.Fatal(err)
	}
	mem := fog.NewPlayerMemory(id, r.matchUUID, r.mapUUID)
	mem.Seen[fog.FeatureRef{Kind: fog.FeatureWall, ID: old.ID}] = struct{}{}
	r.deps.MemoryLoader = savedFog{*mem}
	master, player := NewClient(r.masterUUID, nil, "mestre"), NewClient(id, nil, "vigia")
	r.clients[r.masterUUID], r.clients[id] = master, player
	joined := NewClient(uuid.New(), nil, "outro")
	raw, err := json.Marshal(NewClientMessage(MsgTypeEnqueueMasterAction, r.masterUUID, MasterActionPayload{
		TargetIDs: []uuid.UUID{uuid.MustParse(r.pieces["own"].CharacterID)},
		Move:      &MovePayload{Position: [3]int{3, 2, 0}},
	}))
	if err != nil {
		t.Fatal(err)
	}

	// Pause o primeiro envio ao vigia depois da captura, antes de enfileirar.
	captured, release := make(chan struct{}), make(chan struct{})
	r.afterMapSnapshot = func() {
		r.mu.Lock()
		r.afterMapSnapshot = nil
		r.mu.Unlock()
		close(captured)
		<-release
	}
	go r.Run()
	defer r.Stop()
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-limit:
			t.Fatal("a captura ou a entrega do mapa não terminou")
		}
	}
	moved := make(chan struct{})
	move := func() {
		r.handleClientMessage(master, raw)
		close(moved)
	}
	register := func() {
		if err := r.Register(joined); err != nil {
			t.Fatal(err)
		}
	}
	second := joined.roomReady
	if first == "move" {
		go move()
		wait(captured)
		register()
	} else {
		register()
		wait(captured)
		go move()
		second = moved
	}
	// O movimento segura masterTurnMu antes de tentar a leitura de
	// transitionMu. Espere a disputa com a escrita da recuperação ou, se
	// faltar a exclusão, o segundo envio ultrapassar o primeiro. Esperas
	// em RWMutex não contam como bloqueio para synctest.Wait.
waitForBoth:
	for {
		if r.masterTurnMu.TryLock() {
			r.masterTurnMu.Unlock()
		} else if r.transitionMu.TryRLock() {
			r.transitionMu.RUnlock()
		} else {
			break
		}
		select {
		case <-second:
			break waitForBoth
		case <-limit:
			t.Fatal("os dois envios não chegaram à disputa pelo mapa")
		default:
			runtime.Gosched()
		}
	}
	resume()
	wait(joined.roomReady)
	wait(moved)
	synctest.Wait()

	var views []MapFullStatePayload
	for len(player.send) > 0 {
		var msg Message
		if err := json.Unmarshal(<-player.send, &msg); err != nil {
			t.Fatal(err)
		}
		switch msg.Type {
		case MsgTypeMapFullState:
			views = append(views, decodeMapFull(t, &msg))
		case MsgTypeMatchFullState:
			t.Fatal("a recuperação reiniciou o combate do vigia")
		}
	}
	if len(views) != 2 {
		t.Fatalf("mapas entregues = %d, esperava 2", len(views))
	}
	check := func(view MapFullStatePayload, col, walls int) {
		t.Helper()
		if len(view.Pieces) != 1 || view.Pieces[0].PieceID != "own" {
			t.Fatalf("peças do vigia = %+v", view.Pieces)
		}
		got := slotPosition(view.Pieces[0].Slot)
		if got != [3]int{col, 2, 0} || len(view.Walls) != walls {
			t.Errorf("esperava coluna %d e %d paredes, posição = %v, paredes = %d", col, walls, got, len(view.Walls))
		}
	}
	if first == "move" {
		check(views[0], 3, 1)
	} else {
		check(views[0], 2, 2)
	}
	check(views[1], 3, 2)
}
