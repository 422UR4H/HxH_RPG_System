package game

import (
	"context"
	"encoding/json"
	"runtime"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
)

type savedFog struct {
	memory fog.PlayerMemory
	read   chan struct{}
}

func (m savedFog) FindByMatchMap(context.Context, uuid.UUID, uuid.UUID) ([]fog.PlayerMemory, error) {
	if m.read != nil {
		close(m.read)
	}
	return []fog.PlayerMemory{m.memory}, nil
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

func newFogRetryRoom(t *testing.T, read chan struct{}) (*Room, *Client, *Client, []byte) {
	t.Helper()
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
	r.deps.MemoryLoader = savedFog{memory: *mem, read: read}
	master, player := NewClient(r.masterUUID, nil, "mestre"), NewClient(id, nil, "vigia")
	r.clients[r.masterUUID], r.clients[id] = master, player
	raw, err := json.Marshal(NewClientMessage(MsgTypeEnqueueMasterAction, r.masterUUID, MasterActionPayload{
		TargetIDs: []uuid.UUID{uuid.MustParse(r.pieces["own"].CharacterID)},
		Move:      &MovePayload{Position: [3]int{3, 2, 0}},
	}))
	if err != nil {
		t.Fatal(err)
	}

	return r, master, player, raw
}

func testFogRetryOrder(t *testing.T, first string, limit <-chan time.Time) {
	r, master, player, raw := newFogRetryRoom(t, nil)
	joined := NewClient(uuid.New(), nil, "outro")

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
	// mapPublishMu. Espere a disputa com a escrita da recuperação ou, se
	// faltar a exclusão, o segundo envio ultrapassar o primeiro. Esperas
	// em RWMutex não contam como bloqueio para synctest.Wait.
waitForBoth:
	for {
		if r.masterTurnMu.TryLock() {
			r.masterTurnMu.Unlock()
		} else if r.mapPublishMu.TryRLock() {
			r.mapPublishMu.RUnlock()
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

func TestFogRetryKeepsSightDuringSecretDoorReveal(t *testing.T) {
	r, _, player, _ := newFogRetryRoom(t, nil)
	door := r.walls["muro"]
	sub := mapentity.DoorSubtypeBasic
	door.WallType, door.DoorSubtype = mapentity.WallTypeSecretDoor, &sub
	r.walls[door.ID] = door
	r.session.UpdateWall(door)
	npc := registerFogNPC(t, r).String()
	r.pieces["npc"] = PieceMovedPayload{PieceID: "npc", CharacterID: npc, Slot: squareSlot(4, 2)}
	before := decodeMapFull(t, r.buildMapFullState(player.userUUID, false))
	if len(before.Walls) != 1 || before.Walls[0].WallType != string(mapentity.WallTypeWall) {
		t.Fatal("a porta secreta deve aparecer como parede antes da revelação")
	}
	if len(before.VisiblePolygons) != 1 || !hasPieceForCharacter(before.Pieces, npc) {
		t.Fatal("o jogador precisa enxergar o NPC antes da revelação")
	}
	mems, err := r.readPlayerMemories(t.Context(), r.mapUUID)
	if err != nil {
		t.Fatal(err)
	}

	// A porta já foi marcada na sessão e na sala. A recuperação envia
	// o mapa antes de wall_revealed e do recálculo de pushVisibilityUpdates.
	r.session.RevealSecretDoor(door.ID)
	r.walls[door.ID], _ = r.session.GetWall(door.ID)
	r.transitionMu.RLock()
	r.mergePlayerMemories(r.session, r.mapUUID, r.mapRevision, uuid.New(), mems)
	r.transitionMu.RUnlock()

	got := drainMapFullState(t, player)
	if got == nil || len(got.Walls) != 2 {
		t.Fatal("o jogador não recebeu o mapa com a parede recuperada")
	}
	if !slices.ContainsFunc(got.Walls, func(w WallSegmentPayload) bool {
		return w.ID == door.ID && w.WallType == string(door.WallType) && w.Revealed && !w.Open
	}) {
		t.Error("a porta secreta deveria estar revelada e fechada")
	}
	if !hasPieceForCharacter(got.Pieces, npc) {
		t.Error("o NPC à vista sumiu do mapa")
	}
	if len(got.VisiblePolygons) != 1 || !slices.Equal(got.VisiblePolygons[0], before.VisiblePolygons[0]) {
		t.Error("revelar a porta alterou o polígono de visão")
	}
}

type heldFogBoardSave struct {
	started, release chan struct{}
	saved            *matchboard.Board
}

func (s *heldFogBoardSave) Save(ctx context.Context, b *matchboard.Board, _ []fog.PlayerMemory) error {
	close(s.started)
	<-s.release
	if err := ctx.Err(); err != nil {
		return err
	}
	s.saved = b
	return nil
}

func TestRoomStopDuringFogRetryWithPendingBoardSave(t *testing.T) {
	for _, who := range []string{"new player", "owner", "master"} {
		t.Run(who, func(t *testing.T) {
			testStopDuringFogRetry(t, who)
		})
	}
}

func testStopDuringFogRetry(t *testing.T, who string) {
	read := make(chan struct{})
	r, master, player, raw := newFogRetryRoom(t, read)
	save := &heldFogBoardSave{started: make(chan struct{}), release: make(chan struct{})}
	r.deps.SaveBoardUC = save
	hub := NewHub()
	hub.publishRoom(r)
	defer hub.Stop()

	// O arrasto já enviou a posição. A gravação continua em voo durante
	// a releitura da memória e a parada da sala.
	moved := make(chan struct{})
	go func() {
		r.handleClientMessage(master, raw)
		close(moved)
	}()
	release := sync.OnceFunc(func() { close(save.release) })
	defer release()
	withinTimeout(t, 2*time.Second, "início da gravação", func() { <-save.started })
	id := uuid.New()
	switch who {
	case "owner":
		id = player.userUUID
	case "master":
		id = master.userUUID
	}
	joined := NewClient(id, nil, who)
	if err := r.Register(joined); err != nil {
		t.Fatal(err)
	}
	withinTimeout(t, 2*time.Second, "leitura da exploração", func() { <-read })
	hub.Stop()
	waitForStoppedRoom(t, r)
	select {
	case <-joined.roomReady:
	default:
		t.Fatal("a parada descartou o registro aceito")
	}
	if r.partialMemory {
		t.Fatal("a sala não incorporou a memória recuperada")
	}
	if who != "new player" {
		view := drainMapFullState(t, joined)
		if view == nil || len(view.Pieces) != 1 || len(view.Walls) != 2 || slotPosition(view.Pieces[0].Slot) != [3]int{3, 2, 0} {
			t.Fatalf("o primeiro mapa deveria incluir o movimento e as duas paredes: %+v", view)
		}
	}

	release()
	withinTimeout(t, 2*time.Second, "fim da gravação", func() { <-moved })
	if save.saved == nil || len(save.saved.Pieces) != 1 {
		t.Fatal("a parada descartou o arrasto aceito")
	}
	p, err := pieceToPayload(save.saved.Pieces[0])
	if err != nil || slotPosition(p.Slot) != [3]int{3, 2, 0} {
		t.Fatalf("peça gravada = %+v, erro = %v", p, err)
	}
}

func TestFirstMasterMapBeforeSecretDoorChange(t *testing.T) {
	r, playerID, id := rememberedSecretRoom(t)
	r.state, r.boardLoaded = RoomStatePlaying, true
	old := NewClient(r.masterUUID, nil, "anterior")
	master := NewClient(r.masterUUID, nil, "mestre")
	player := NewClient(playerID, nil, "jogador")
	r.clients[old.userUUID], r.clients[playerID] = old, player

	// O comando aceito no socket anterior fecha a porta quando o
	// mapa do substituto já mostra a porta aberta.
	captured, resume := make(chan struct{}), make(chan struct{})
	r.afterMapSnapshot = func() {
		close(captured)
		<-resume
	}
	go r.Run()
	defer r.Stop()
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	if err := r.Register(master); err != nil {
		t.Fatal(err)
	}
	withinTimeout(t, 2*time.Second, "captura do mestre", func() { <-captured })
	r.mu.Lock()
	door := r.walls[id]
	door.Open = false
	r.walls[id] = door
	r.session.UpdateWall(door)
	r.mu.Unlock()
	started, sent := make(chan struct{}), make(chan struct{})
	go func() {
		close(started)
		sight := r.beginWallSight()
		sight.broadcastWallStateChangedGated(id, false, door.Locked)
		sight.finish()
		close(sent)
	}()
	<-started
	// Sem a exclusão do registro o aviso pode completar antes do mapa.
	if r.mapPublishMu.TryRLock() {
		r.mapPublishMu.RUnlock()
		withinTimeout(t, 2*time.Second, "aviso da porta", func() { <-sent })
	}
	release()
	withinTimeout(t, 2*time.Second, "entrada e aviso da porta", func() {
		<-master.roomReady
		<-sent
	})
	got := drainAll(t, master)
	var kinds []MessageType
	for _, msg := range got {
		kinds = append(kinds, msg.Type)
	}
	want := []MessageType{MsgTypeRoomState, MsgTypeMapFullState, MsgTypeMatchFullState, MsgTypeWallStateChanged}
	if !slices.Equal(kinds, want) {
		t.Fatalf("o mestre recebeu %v, esperava %v", kinds, want)
	}
	if walls := decodeMapFull(t, &got[1]).Walls; len(walls) != 1 || !walls[0].Open {
		t.Fatalf("o mapa do mestre perdeu a porta aberta: %+v", walls)
	}
	for _, msg := range drainAll(t, player) {
		if msg.Type == MsgTypeWallStateChanged {
			t.Fatal("o jogador soube da porta secreta")
		}
	}
}
