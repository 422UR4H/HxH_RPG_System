package game

import (
	"bytes"
	"context"
	"encoding/json"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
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

// A aba anterior já moveu o PJ. Segure a entrega do mapa ou a gravação
// do tabuleiro até a nova aba concluir o pedido ou disputar a trava.
func runWallSightDragFirst(t *testing.T, r *Room, actor uuid.UUID, paused, resume chan struct{}, next []byte) {
	t.Helper()
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	run := func(raw []byte) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			r.handleClientMessage(NewClient(r.masterUUID, nil, "master"), raw)
		}()
		return done
	}
	first := run(pieceViewRaw(t, MsgTypeEnqueueMasterAction, MasterActionPayload{
		TargetIDs: []uuid.UUID{actor}, Move: &MovePayload{Position: [3]int{2, 1}},
	}))
	withinTimeout(t, 2*time.Second, "drag barrier", func() { <-paused })
	contended := make(chan struct{})
	r.deps.beforeMasterLock = func(*sync.RWMutex, bool) {
		if r.masterMoveMu.TryRLock() {
			r.masterMoveMu.RUnlock()
		} else {
			close(contended)
		}
	}
	second := run(next)
	select {
	case <-contended:
	case <-second:
	case <-time.After(2 * time.Second):
		t.Fatal("replacement master did not reach drag")
	}
	release()
	withinTimeout(t, 2*time.Second, "master commands", func() {
		<-first
		<-second
	})
}

type wallSightHistory struct {
	appmatch.IRoundRepository
	record masteraction.Record
}

func (h *wallSightHistory) Insert(_ context.Context, rec masteraction.Record) error {
	h.record = rec
	return nil
}

func (*wallSightHistory) EnsureSceneAndRound(context.Context, uuid.UUID, *scene.Scene, *round.Round) error {
	return nil
}

func (*wallSightHistory) CloseSceneAndRound(context.Context, uuid.UUID, appmatch.RoundEnd, *clock.Snapshot, appmatch.RoundCloseWrites) error {
	return nil
}

func (*wallSightHistory) PersistRoundClose(context.Context, uuid.UUID, []appmatch.RoundEnd, *scene.Scene, *round.Round, *clock.Snapshot, appmatch.RoundCloseWrites) error {
	return nil
}

func TestWallSightMasterDragBeforeSceneChange(t *testing.T) {
	r, _, _, actor := liveMatchRoom(t)
	r.mapUUID = uuid.New()
	save := &heldFogBoardSave{started: make(chan struct{}), release: make(chan struct{})}
	history := &wallSightHistory{}
	r.deps.SaveBoardUC, r.deps.RoundRepo, r.deps.MasterActionRepo = save, history, history
	r.deps.ChangeSceneUC = appmatch.NewChangeSceneUC()
	sceneID, roundID := r.session.GetActiveScene().GetID(), r.session.GetActiveRound().GetID()
	next := pieceViewRaw(t, MsgTypeChangeScene, ChangeScenePayload{Category: "battle"})
	runWallSightDragFirst(t, r, actor, save.started, save.release, next)

	if r.session.GetActiveScene().GetID() == sceneID || r.session.GetActiveRound().GetID() == roundID {
		t.Fatal("replacement master did not change scene and round")
	}
	if save.saved == nil || history.record.Kind != masteraction.KindMovePiece {
		t.Fatal("drag missing from board or history")
	}
	if rec := history.record; rec.SceneUUID != sceneID || rec.RoundUUID != roundID {
		t.Fatalf("drag recorded in scene %s / round %s, want original %s / %s", rec.SceneUUID, rec.RoundUUID, sceneID, roundID)
	}
}

func TestWallSightMasterDragBeforeHidden(t *testing.T) {
	r, _, pid, actor := liveMatchRoom(t)
	r.deps.StatusEffectsUC = appmatch.NewStatusEffectsUC()
	player := NewClient(pid, nil, "player")
	r.clients[pid] = player
	npc := registerFogNPC(t, r)
	r.pieces["guard"] = PieceMovedPayload{PieceID: "guard", CharacterID: npc.String(), Slot: squareSlot(2, 2)}
	captured, resume := make(chan struct{}), make(chan struct{})
	r.afterMapSnapshot = func() {
		r.SetAfterMapSnapshotForTest(nil)
		close(captured)
		<-resume
	}
	next := pieceViewRaw(t, MsgTypeApplyStatusEffect, ApplyStatusEffectPayload{
		CharacterIDs: []uuid.UUID{npc}, Kind: "hidden",
	})
	runWallSightDragFirst(t, r, actor, captured, resume, next)

	var got []MessageType
	for _, msg := range drainAll(t, player) {
		switch msg.Type {
		case MsgTypeMapFullState:
			if !hasPieceForCharacter(decodeMapFull(t, &msg).Pieces, npc.String()) {
				t.Fatal("drag snapshot did not show the NPC")
			}
		case MsgTypePieceRemoved:
			var p PieceRemovedPayload
			if err := json.Unmarshal(msg.Payload, &p); err != nil || p.PieceID != "guard" {
				t.Fatalf("unexpected removal %s", msg.Payload)
			}
		default:
			continue
		}
		got = append(got, msg.Type)
	}
	if !slices.Equal(got, []MessageType{MsgTypeMapFullState, MsgTypePieceRemoved}) {
		t.Fatalf("owner received %v, want drag map before NPC removal", got)
	}
}

// Entre os dois toggles, a porta esconde o guarda. Um jogador que
// entra ao fim do lote deve recebê-lo já no primeiro mapa.
func TestWallSightRegistrationDuringBatch(t *testing.T) {
	grid := mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 20, Rows: 20, CellSize: 64}
	door := mapentity.WallSegment{
		ID: pieceViewDoorID, P1: [2]float64{512, 0}, P2: [2]float64{512, 1280},
		WallType: mapentity.WallTypeDoor, Sense: mapentity.SenseSight, HP: 50, MaxHP: 50, Open: true,
	}
	r, pid := fogRoomOn(t, grid, []mapentity.WallSegment{door}, squareSlot(2, 2))
	npc := registerFogNPC(t, r)
	r.pieces["guard"] = PieceMovedPayload{PieceID: "guard", CharacterID: npc.String(), Slot: squareSlot(12, 2)}
	recompute(t, r, pid)
	r.boardLoaded = true
	paused, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r.afterWallNotice = func() { close(paused); <-resume }
	go r.Run()
	defer r.Stop()
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	id := uuid.MustParse(door.ID)
	raw := pieceViewRaw(t, MsgTypeEnqueueMasterAction, MasterActionPayload{
		TargetIDs: []uuid.UUID{id, id}, Interact: &InteractPayload{Kind: "toggle"},
	})
	go func() {
		defer close(done)
		r.handleClientMessage(NewClient(r.masterUUID, nil, "master"), raw)
	}()
	withinTimeout(t, 2*time.Second, "wall notices", func() { <-paused })
	player := NewClient(pid, nil, "player")
	if err := r.Register(player); err != nil {
		t.Fatal(err)
	}
	// Se o registro pode entrar antes da publicação, deixe-o acabar.
	if r.mapPublishMu.TryRLock() {
		r.mapPublishMu.RUnlock()
		withinTimeout(t, 2*time.Second, "early registration", func() { <-player.roomReady })
	}
	release()
	withinTimeout(t, 2*time.Second, "registration and batch", func() {
		<-player.roomReady
		<-done
	})
	var maps int
	for _, msg := range drainAll(t, player) {
		if msg.Type == MsgTypeMapFullState {
			maps++
			board := decodeMapFull(t, &msg)
			if !hasPieceForCharacter(board.Pieces, npc.String()) || len(board.Walls) != 1 || !board.Walls[0].Open {
				t.Errorf("map %d does not show the guard through the open door", maps)
			}
		}
	}
	if maps != 1 {
		t.Errorf("received %d maps on registration, want 1", maps)
	}
}
