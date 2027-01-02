package game

import (
	"bytes"
	"encoding/json"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
)

// Quando a projeção chega à escrita do cache, já deve ter reservado a
// publicação. Uma parede que mudar nesse ponto terá de esperar pelo aviso.
func TestWallSightReservesMapBeforeProjectingViews(t *testing.T) {
	for _, name := range []string{"bars", "feint reader bars", "status"} {
		t.Run(name, func(t *testing.T) {
			r, _, pid, actor := liveMatchRoom(t)
			c := NewClient(pid, nil, "player")
			r.clients[pid] = c
			r.mu.RLock()
			done := make(chan struct{})
			go func() {
				defer close(done)
				switch name {
				case "bars":
					r.broadcastBars(r.session)
				case "feint reader bars":
					r.syncFeintReaderBars(c)
				case "status":
					r.syncStatusViews([]uuid.UUID{actor})
				}
			}()
			limit := time.After(2 * time.Second)
			for r.mu.TryRLock() {
				r.mu.RUnlock()
				select {
				case <-limit:
					r.mu.RUnlock()
					t.Fatal("projection did not reach the cache")
				default:
					runtime.Gosched()
				}
			}
			if r.mapPublishMu.TryLock() {
				r.mapPublishMu.Unlock()
				t.Error("wall can change sight while projection updates the cache")
			}
			r.mu.RUnlock()
			select {
			case <-done:
			case <-limit:
				t.Fatal("blocked after projection")
			}
		})
	}
}

func TestWallSightOrdersMasterRemoval(t *testing.T) {
	for _, tc := range []struct {
		name, kind          string
		removeFirst, hidden bool
		want                []MessageType
	}{
		{"close then remove", "close", false, false, []MessageType{MsgTypeWallStateChanged, MsgTypeMapFullState}},
		{"remove then close", "close", true, false, []MessageType{MsgTypePieceRemoved, MsgTypeWallStateChanged}},
		{"open then remove", "open", false, false, []MessageType{MsgTypeWallStateChanged, MsgTypeMapFullState, MsgTypePieceRemoved}},
		{"remove then open", "open", true, false, []MessageType{MsgTypeWallStateChanged}},
		{"hidden on close", "close", false, true, []MessageType{MsgTypeWallStateChanged}},
		{"hidden on open", "open", false, true, []MessageType{MsgTypeWallStateChanged}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			grid := mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 20, Rows: 20, CellSize: 64}
			door := mapentity.WallSegment{
				ID: pieceViewDoorID, P1: [2]float64{512, 0}, P2: [2]float64{512, 1280},
				WallType: mapentity.WallTypeDoor, Material: mapentity.WallMaterialWood,
				Sense: mapentity.SenseSight, HP: 50, MaxHP: 50, Open: tc.kind == "close",
			}
			r, pid := fogRoomOn(t, grid, []mapentity.WallSegment{door}, squareSlot(2, 2))
			npc := registerFogNPC(t, r)
			r.pieces["guard"] = PieceMovedPayload{PieceID: "guard", CharacterID: npc.String(), Slot: squareSlot(12, 2)}
			if tc.hidden {
				conceal(r, npc)
			}
			recompute(t, r, pid)
			player := NewClient(pid, nil, "observer")
			r.clients[pid] = player
			start := decodeMapFull(t, r.buildMapFullState(pid, false))
			seen := hasPieceForCharacter(start.Pieces, npc.String())
			if seen != (door.Open && !tc.hidden) {
				t.Fatalf("initial sight of NPC = %t", seen)
			}

			runWallAndRemoval(t, r, door.ID, tc.kind, npc, tc.removeFirst)

			var got []MessageType
			for _, msg := range drainAll(t, player) {
				if tc.hidden && bytes.Contains(msg.Payload, []byte(npc.String())) {
					t.Errorf("%s exposed the hidden NPC", msg.Type)
				}
				switch msg.Type {
				case MsgTypeMapFullState:
					seen = hasPieceForCharacter(decodeMapFull(t, &msg).Pieces, npc.String())
					if seen != (tc.kind == "open" && !tc.hidden) {
						t.Errorf("wrong map after %s, saw NPC = %t", tc.kind, seen)
					}
				case MsgTypePieceRemoved:
					var p PieceRemovedPayload
					if err := json.Unmarshal(msg.Payload, &p); err != nil || p.PieceID != "guard" || !seen {
						t.Fatalf("unexpected removal %s, saw NPC = %t", msg.Payload, seen)
					}
					seen = false
				case MsgTypeWallStateChanged:
				default:
					continue
				}
				got = append(got, msg.Type)
			}
			if seen || !slices.Equal(got, tc.want) {
				t.Errorf("NPC still visible = %t, got %v, want %v", seen, got, tc.want)
			}
		})
	}
}

// Duas abas do mestre. Pause a primeira após o aviso da porta ou a
// retirada da peça. Se a segunda também entrar, deixe o recálculo acabar
// antes de entregar a remoção. O jogador ainda tem o mapa anterior.
func runWallAndRemoval(t *testing.T, r *Room, door, kind string, npc uuid.UUID, removeFirst bool) {
	t.Helper()
	contended := make(chan struct{})
	r.deps.beforeMasterLock = func(lock *sync.RWMutex, exclusive bool) {
		if exclusive {
			if lock.TryLock() {
				lock.Unlock()
			} else {
				close(contended)
			}
		}
	}
	type command struct {
		run, release func()
		paused, done chan struct{}
	}
	prepare := func(payload MasterActionPayload, hook *func()) command {
		raw := pieceViewRaw(t, MsgTypeEnqueueMasterAction, payload)
		client := NewClient(r.masterUUID, nil, "master")
		resume := make(chan struct{})
		c := command{paused: make(chan struct{}), done: make(chan struct{})}
		c.run = func() { r.handleClientMessage(client, raw); close(c.done) }
		c.release = sync.OnceFunc(func() { close(resume) })
		*hook = func() { close(c.paused); <-resume }
		return c
	}
	wall := prepare(MasterActionPayload{
		TargetIDs: []uuid.UUID{uuid.MustParse(door)}, Interact: &InteractPayload{Kind: kind},
	}, &r.afterWallNotice)
	remove := prepare(MasterActionPayload{
		TargetIDs: []uuid.UUID{npc}, Remove: &RemovePiecePayload{},
	}, &r.afterMasterRemoval)
	defer wall.release()
	defer remove.release()
	first, second := wall, remove
	if removeFirst {
		first, second = remove, wall
	}
	limit := time.After(3 * time.Second)
	wait := func(done <-chan struct{}) {
		t.Helper()
		select {
		case <-done:
		case <-limit:
			t.Fatal("master command did not reach barrier")
		}
	}
	go first.run()
	wait(first.paused)
	go second.run()
	select {
	case <-contended:
		first.release()
		wait(first.done)
		wait(second.paused)
		second.release()
		wait(second.done)
	case <-second.paused:
		wall.release()
		wait(wall.done)
		remove.release()
		wait(remove.done)
	case <-limit:
		t.Fatal("second master command did not reach the first")
	}
}

// A primeira aba já capturou o mapa do dono. Se a segunda puder
// concluir o arrasto agora, esse mapa vai desfazer a posição mais nova.
func TestWallSightOrdersMasterDrags(t *testing.T) {
	r, master, pid, actor := liveMatchRoom(t)
	player := NewClient(pid, nil, "player")
	r.clients[pid] = player
	captured, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	r.afterMapSnapshot = func() {
		r.SetAfterMapSnapshotForTest(nil)
		close(captured)
		<-resume
	}
	drag := func(col int) <-chan struct{} {
		raw := pieceViewRaw(t, MsgTypeEnqueueMasterAction, MasterActionPayload{
			TargetIDs: []uuid.UUID{actor}, Move: &MovePayload{Position: [3]int{col, 1}},
		})
		done := make(chan struct{})
		go func() {
			defer close(done)
			r.handleClientMessage(NewClient(master, nil, "master"), raw)
		}()
		return done
	}
	wait := func(done <-chan struct{}) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("master drag did not reach barrier")
		}
	}
	first := drag(2)
	wait(captured)
	contended := make(chan struct{})
	r.deps.beforeMasterLock = func(*sync.RWMutex, bool) {
		if r.masterMoveMu.TryLock() {
			r.masterMoveMu.Unlock()
		} else {
			close(contended)
		}
	}
	second := drag(3)
	select {
	case <-contended:
	case <-second:
	case <-time.After(2 * time.Second):
		t.Fatal("second drag did not reach the first")
	}
	release()
	wait(first)
	wait(second)
	var cols []int
	for _, msg := range drainAll(t, player) {
		if msg.Type == MsgTypeMapFullState {
			for _, piece := range decodeMapFull(t, &msg).Pieces {
				cols = append(cols, slotPosition(piece.Slot)[0])
			}
		}
	}
	if !slices.Equal(cols, []int{2, 3}) {
		t.Fatalf("owner maps show columns %v, want [2 3]", cols)
	}
}
