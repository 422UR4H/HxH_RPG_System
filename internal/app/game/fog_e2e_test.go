package game_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// This file drives the real WebSocket handler over a real HTTP server with two real
// clients — the master and a player — reproducing the exact production sequence for a
// match that is already started in the DB (the case the user tests: server restarted,
// master opens the game page, player opens the game page).
//
// It is the end-to-end guarantee for fog of war: the player must receive a lit area
// around their own piece, and must see that piece.
//
// The board itself is seeded via the fixture's fakeBoardStore, not by the master sending
// map_state_sync over the socket — that write path is gone since B14 (spec §4.3, "Quem
// carrega"): the server loads the board itself, on the master's register, which for this
// fixture's already-started match happens the moment the master connects (see
// combinatFixture.seedBoard in combat_e2e_test.go for the sibling of this file's seedBoard).

// ─── configurable mocks ─────────────────────────────────────────────────────

type fogMatchRepo struct {
	masterUUID uuid.UUID
	started    bool
}

func (m *fogMatchRepo) GetMatchMaster(_ context.Context, _ uuid.UUID) (uuid.UUID, error) {
	return m.masterUUID, nil
}
func (m *fogMatchRepo) IsStarted(_ context.Context, _ uuid.UUID) (bool, error) {
	return m.started, nil
}

type fogInitSessionUC struct {
	matchUUID   uuid.UUID
	participant *match.Participant
}

func (m *fogInitSessionUC) Init(_ context.Context, _ uuid.UUID) (*matchsession.MatchSession, error) {
	return matchsession.NewMatchSession(m.matchUUID, nil, []*match.Participant{m.participant}), nil
}

// ─── fixture ────────────────────────────────────────────────────────────────

type fogFixture struct {
	server     *httptest.Server
	hub        *game.Hub
	matchUUID  uuid.UUID
	masterUUID uuid.UUID
	playerUUID uuid.UUID
	sheetUUID  uuid.UUID
	grid       mapentity.GridShape
	wall       mapentity.WallSegment
	piece      mapentity.Piece
	boards     *fakeBoardStore
}

func newFogFixture(t *testing.T) *fogFixture {
	t.Helper()

	f := &fogFixture{
		matchUUID:  uuid.New(),
		masterUUID: uuid.New(),
		playerUUID: uuid.New(),
		sheetUUID:  uuid.New(),
		boards:     newFakeBoardStore(),
	}
	f.grid = mapentity.GridShape{
		Kind: mapentity.GridKindSquare, Cols: 30, Rows: 30, CellSize: 64, SkewRatio: 1,
	}
	// A wall well away from the piece so it clips the polygon without enclosing it.
	f.wall = mapentity.WallSegment{
		ID: "w1", P1: [2]float64{512, 0}, P2: [2]float64{512, 640},
		WallType: mapentity.WallTypeWall, Material: mapentity.WallMaterialStone,
		Sense: mapentity.SenseSight, HP: 100, MaxHP: 100,
	}
	f.piece = mapentity.Piece{
		ID:          "piece-1",
		CharacterID: f.sheetUUID.String(),
		Coord:       mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: 2, Row: 2}},
		Visible:     true,
	}

	hub := game.NewHub()
	go hub.Run()

	participant := &match.Participant{
		UUID:      uuid.New(),
		MatchUUID: f.matchUUID,
		Sheet:     csEntity.Summary{UUID: f.sheetUUID, PlayerUUID: &f.playerUUID},
	}

	handler := game.NewHandler(
		hub,
		&fogMatchRepo{masterUUID: f.masterUUID, started: true},
		&mockEnrollmentChecker{enrolled: true},
		game.RoomDeps{
			StartMatchUC:          &mockStartMatchUC{},
			KickPlayerUC:          &mockKickPlayerUC{},
			InitSessionUC:         &fogInitSessionUC{matchUUID: f.matchUUID, participant: participant},
			OpenNextActionUC:      &mockOpenNextActionUCHandler{},
			PullActionUC:          &mockPullActionUCHandler{},
			EnqueueActionUC:       &mockEnqueueActionUCHandler{},
			AttachReactionUC:      &mockAttachReactionUCHandler{},
			OpenReactionUC:        &mockOpenReactionUCHandler{},
			CloseTurnUC:           &mockCloseTurnUCHandler{},
			ChangeSceneUC:         &mockChangeSceneUCHandler{},
			RoundRepo:             &mockRoundRepoHandler{},
			EnqueueMasterActionUC: &mockEnqueueMasterActionUCHandler{},
			ChangeRoundModeUC:     &mockChangeRoundModeUCHandler{},
			EditActionUC:          &mockEditActionUCHandler{},
			LoadBoardUC:           f.boards,
		},
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", handler.HandleWebSocket)

	f.server = httptest.NewServer(mux)
	f.hub = hub
	t.Cleanup(func() {
		f.server.Close()
		hub.Stop()
	})
	return f
}

// seedBoard puts the fixture's piece and wall directly into the fakeBoardStore — the server
// loads this itself on the master's register (spec §4.3, B14), so seeding must happen BEFORE
// connectMaster, not sent over the socket the way map_state_sync used to.
func (f *fogFixture) seedBoard(t *testing.T) {
	t.Helper()
	f.seedBoardWithWalls(t, []mapentity.WallSegment{f.wall})
}

func (f *fogFixture) seedBoardWithWalls(t *testing.T, walls []mapentity.WallSegment) {
	t.Helper()
	f.boards.seed(f.matchUUID, &matchboard.Board{
		MatchUUID: f.matchUUID,
		MapUUID:   uuid.New(),
		Grid:      f.grid,
		Pieces:    []mapentity.Piece{f.piece},
		Walls:     walls,
	})
}

// connectMaster dials as the master. This is the path that rehydrates the session for an
// already-started match — the path that used to deadlock and freeze the whole room — and,
// since B14, the path whose register also loads the board (loadBoard runs before
// sendRoomState in Run's register branch).
func (f *fogFixture) connectMaster(t *testing.T) *websocket.Conn {
	t.Helper()
	done := make(chan *websocket.Conn, 1)
	go func() { done <- connectWS(t, f.server.URL, f.masterUUID, f.matchUUID) }()
	select {
	case c := <-done:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("DEADLOCK: master could not connect — session rehydration never returned")
		return nil
	}
}

func (f *fogFixture) connectPlayer(t *testing.T) *websocket.Conn {
	t.Helper()
	return connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
}

// awaitMapFullState reads until a map_full_state arrives or the deadline passes.
func awaitMapFullState(t *testing.T, conn *websocket.Conn, d time.Duration) *game.MapFullStatePayload {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, data, err := conn.ReadMessage()
		if err != nil {
			return nil
		}
		var msg game.Message
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.Type != game.MsgTypeMapFullState {
			continue
		}
		var p game.MapFullStatePayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			t.Fatalf("unmarshal map_full_state: %v", err)
		}
		return &p
	}
	return nil
}

func assertPlayerCanSee(t *testing.T, f *fogFixture, view *game.MapFullStatePayload) {
	t.Helper()
	if view == nil {
		t.Fatal("player never received a map_full_state — the client stays fully fogged")
	}
	if len(view.VisiblePolygons) == 0 {
		t.Fatal("player received zero visibility polygons — the fog covers the whole map")
	}
	if len(view.VisiblePolygons[0]) < 3 {
		t.Fatalf("visibility polygon is degenerate: %d vertices", len(view.VisiblePolygons[0]))
	}
	found := false
	for _, p := range view.Pieces {
		if p.CharacterID == f.sheetUUID.String() {
			found = true
		}
	}
	if !found {
		t.Fatal("player cannot see their own character's piece")
	}
}

// ─── tests ──────────────────────────────────────────────────────────────────

// The board is seeded before the master ever connects — production has it in match_boards
// (or the attached map) long before anyone opens the game page. The master's register loads
// it; the player's own register then serves it straight from the room's now-populated board,
// with their line of sight already lit.
func TestE2E_MasterSyncsThenPlayerJoins_PlayerSeesFogLiftedAroundOwnPiece(t *testing.T) {
	f := newFogFixture(t)
	f.seedBoard(t)

	master := f.connectMaster(t)
	defer master.Close()   //nolint:errcheck
	readMessage(t, master) // room_state

	player := f.connectPlayer(t)
	defer player.Close() //nolint:errcheck

	assertPlayerCanSee(t, f, awaitMapFullState(t, player, 3*time.Second))
}

// The master must never be fogged: no polygons, and every piece on the board. Board seeded
// up front, same as above — the server loads it on the master's own register, so there is no
// sync round-trip left to await.
func TestE2E_MasterSeesWholeBoardWithoutFog(t *testing.T) {
	f := newFogFixture(t)
	f.seedBoard(t)

	master := f.connectMaster(t)
	defer master.Close() //nolint:errcheck

	view := awaitMapFullState(t, master, 3*time.Second)
	if view == nil {
		t.Fatal("master never received a map_full_state")
	}
	if len(view.VisiblePolygons) != 0 {
		t.Fatalf("master must not be fogged: got %d visibility polygons", len(view.VisiblePolygons))
	}
	if len(view.Pieces) != 1 {
		t.Fatalf("master must see every piece: got %d, want 1", len(view.Pieces))
	}
}

// Uma parede atrás da divisória só entra na memória quando o mestre leva
// a peça do jogador para o outro lado, durante a reconexão desse jogador.
func TestE2E_ReconnectKeepsFogMemoryAtMapSnapshot(t *testing.T) {
	f := newFogFixture(t)
	behind := f.wall
	behind.ID = "behind"
	behind.P1, behind.P2 = [2]float64{832, 64}, [2]float64{832, 256}
	f.seedBoardWithWalls(t, []mapentity.WallSegment{f.wall, behind})

	checkMap := func(conn *websocket.Conn, col int, wantBehind bool) {
		t.Helper()
		view := awaitMapFullState(t, conn, 2*time.Second)
		assertPlayerCanSee(t, f, view)
		piece := findPayloadPiece(t, view.Pieces, f.piece.ID)
		if piece.Slot.Col == nil || *piece.Slot.Col != col {
			t.Fatalf("posição da peça = %+v, esperava coluna %d", piece.Slot, col)
		}
		if view.FogMode != "explored" || !hasWall(view.Walls, f.wall.ID) {
			t.Fatalf("esperava a divisória em névoa explorada, recebi %+v", view)
		}
		if got := hasWall(view.Walls, behind.ID); got != wantBehind {
			t.Errorf("coluna %d, parede atrás da divisória no retrato = %t, esperava %t", col, got, wantBehind)
		}
	}

	master := f.connectMaster(t)
	defer master.Close() //nolint:errcheck
	if view := awaitMapFullState(t, master, 2*time.Second); view == nil || !hasWall(view.Walls, behind.ID) {
		t.Fatal("o mestre não recebeu a parede atrás da divisória")
	}
	player := f.connectPlayer(t)
	defer player.Close() //nolint:errcheck
	checkMap(player, 2, false)

	// A captura da reconexão já soltou r.mu, mas o filtro ainda não leu Seen.
	room, _ := f.hub.GetRoom(f.matchUUID)
	captured, resume := pauseMapSnapshot(room)
	defer resume()
	reconnected := f.connectPlayer(t)
	defer reconnected.Close() //nolint:errcheck
	awaitMapCapture(t, captured)
	sendMasterMove(t, master, f.sheetUUID, [3]int{10, 2, 0})
	awaitSightAtColumn(t, room, f.playerUUID, 10)
	resume()
	if got := readMessage(t, reconnected).Type; got != game.MsgTypeRoomState {
		t.Fatalf("recebi %s antes de room_state", got)
	}
	checkMap(reconnected, 2, false)
	for _, want := range []game.MessageType{game.MsgTypeMatchFullState, game.MsgTypePieceMoved} {
		if got := readMessage(t, reconnected).Type; got != want {
			t.Fatalf("recebi %s, esperava %s", got, want)
		}
	}
	checkMap(reconnected, 10, true)

	// Fora da linha de visão outra vez, só a memória mantém a parede.
	sendMasterMove(t, master, f.sheetUUID, [3]int{2, 2, 0})
	checkMap(reconnected, 2, true)
}

func pauseMapSnapshot(room *game.Room) (<-chan struct{}, func()) {
	captured, release := make(chan struct{}), make(chan struct{})
	room.SetAfterMapSnapshotForTest(func() {
		room.SetAfterMapSnapshotForTest(nil)
		close(captured)
		<-release
	})
	return captured, sync.OnceFunc(func() { close(release) })
}

func awaitMapCapture(t *testing.T, captured <-chan struct{}) {
	t.Helper()
	select {
	case <-captured:
	case <-time.After(2 * time.Second):
		t.Fatal("a conexão não capturou o tabuleiro")
	}
}

// O recálculo já atualizou a memória de névoa. A entrega de piece_moved
// pode aguardar o mapa da entrada, então ela não serve de barreira.
func awaitSightAtColumn(t *testing.T, room *game.Room, player uuid.UUID, col int) {
	t.Helper()
	session := room.GetSession()
	if !waitUntil(2*time.Second, func() bool {
		var moved bool
		room.WithSessionLockForTest(func() {
			polys := session.GetVisibility(player)
			moved = len(polys) == 1 && polys[0].Origin.X == (float64(col)+0.5)*64
		})
		return moved
	}) {
		t.Fatalf("a visão do jogador não chegou à coluna %d", col)
	}
}

func TestE2E_FirstMapBeforeMove(t *testing.T) {
	for _, tc := range []struct {
		name         string
		replace, own bool
	}{
		{name: "joining observer"},
		{name: "joining owner", own: true},
		{name: "returning observer", replace: true},
		{name: "returning owner", replace: true, own: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t, withBystander)
			seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
				squarePiece(attackerPieceID, f.attackerID, 2, 3),
				squarePiece(bystanderPieceID, f.bystanderID, 2, 4),
			}, nil)
			connect := func(id uuid.UUID) *websocket.Conn {
				c := connectWS(t, f.server.URL, id, f.matchUUID)
				t.Cleanup(func() { _ = c.Close() })
				return c
			}
			master := connect(f.masterUUID)
			mc := collectFrom(master)
			if !mc.await(game.MsgTypeMatchFullState, 2*time.Second) {
				t.Fatal("faltou o estado do mestre")
			}
			other := collectFrom(connect(f.bystanderUUID))
			if !other.await(game.MsgTypeMatchFullState, 2*time.Second) {
				t.Fatal("faltou o estado do outro jogador")
			}
			if tc.replace && !collectFrom(connect(f.playerUUID)).await(game.MsgTypeMatchFullState, 2*time.Second) {
				t.Fatal("faltou o estado da conexão anterior")
			}

			room, _ := f.hub.GetRoom(f.matchUUID)
			captured, resume := pauseMapSnapshot(room)
			defer resume()
			joined := collectFrom(connect(f.playerUUID))
			awaitMapCapture(t, captured)
			owner, char, id, row := f.bystanderUUID, f.bystanderID, bystanderPieceID, 4
			if tc.own {
				owner, char, id, row = f.playerUUID, f.attackerID, attackerPieceID, 3
			}
			sendMasterMove(t, master, char, [3]int{3, row, 0})
			awaitSightAtColumn(t, room, owner, 3)
			resume()
			chatBarrier(t, master, mc, other, joined)

			checkFirstMove(t, "mestre", mc, id, row, false)
			checkFirstMove(t, "outro", other, id, row, !tc.own)
			checkFirstMove(t, "entrada", joined, id, row, tc.own)
			if x, y := storedSquare(t, f, id); x != 3 || y != row {
				t.Fatalf("posição salva = (%d, %d), esperava (3, %d)", x, y, row)
			}
		})
	}
}

func checkFirstMove(t *testing.T, who string, c *collector, id string, row int, owner bool) {
	t.Helper()
	var got []game.MessageType
	var cols []int
	for _, m := range c.snapshotMessages() {
		var p game.PieceMovedPayload
		switch m.Type {
		case game.MsgTypeRoomState, game.MsgTypeMatchFullState:
			got = append(got, m.Type)
			continue
		case game.MsgTypePieceRemoved:
			t.Fatalf("%s perdeu uma peça que continua à vista", who)
		case game.MsgTypePieceMoved:
			if err := json.Unmarshal(m.Payload, &p); err != nil {
				t.Fatal(err)
			}
		case game.MsgTypeMapFullState:
			var view game.MapFullStatePayload
			if err := json.Unmarshal(m.Payload, &view); err != nil {
				t.Fatal(err)
			}
			p = findPayloadPiece(t, view.Pieces, id)
		default:
			continue
		}
		if p.PieceID != id || p.Slot.Col == nil || p.Slot.Row == nil || *p.Slot.Row != row {
			t.Fatalf("%s recebeu peça inesperada: %+v", who, p)
		}
		got = append(got, m.Type)
		cols = append(cols, *p.Slot.Col)
	}
	want := []game.MessageType{game.MsgTypeRoomState, game.MsgTypeMapFullState, game.MsgTypeMatchFullState, game.MsgTypePieceMoved}
	positions := []int{2, 3}
	if owner {
		want = append(want, game.MsgTypeMapFullState)
		positions = append(positions, 3)
	}
	if !slices.Equal(got, want) || !slices.Equal(cols, positions) {
		t.Errorf("%s recebeu %v nas colunas %v, esperava %v em %v", who, got, cols, want, positions)
	}
}

func TestE2E_FirstMapBeforeNPCEnrollment(t *testing.T) {
	npc := uuid.New()
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withAddLiveNPC(uc))
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 2, 3),
		squarePiece("npc", npc, 4, 3),
	}, nil)
	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master.Close() //nolint:errcheck
	mc := collectFrom(master)
	if !mc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("faltou o estado do mestre")
	}
	room, _ := f.hub.GetRoom(f.matchUUID)
	captured, resume := pauseMapSnapshot(room)
	defer resume()
	player := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer player.Close() //nolint:errcheck
	pc := collectFrom(player)
	awaitMapCapture(t, captured)
	sendAddNPC(t, master, npc)
	if !waitUntil(2*time.Second, func() bool { return len(uc.snapshot()) == 1 }) {
		t.Fatal("o mestre não conseguiu pedir a inscrição da ficha")
	}
	resume()
	chatBarrier(t, master, mc, pc)
	if !hasPiece(lastMapFullState(t, mc).Pieces, "npc") || hasPiece(lastMapFullState(t, pc).Pieces, "npc") {
		t.Fatal("antes da inscrição só o mestre deveria ver a peça")
	}
	assertCardRightBefore(t, "jogador", pc, f, npc, 0, game.MsgTypePieceMoved)
	full := firstIndexAfter(pc, game.MsgTypeMatchFullState, 0)
	move := firstNaming(pc, npc, 0)
	if full < 0 || full >= move || firstIndexAfter(pc, game.MsgTypeBarsUpdated, 0) <= move || !barsCarry(lastBarsUpdated(t, pc), npc) {
		t.Fatalf("esperava o estado da partida, o card, a peça e as barras do NPC, recebi %v", messageTypes(pc.snapshotMessages()))
	}
}

func TestE2E_EndDuringFirstMap(t *testing.T) {
	cf := newClockFixture(t, false, 0, withBystander)
	cf.seedBoard(t)
	mc, pc := cf.connectCollectors(t)
	if !pc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("faltou o estado de quem já estava na mesa")
	}
	room, _ := cf.hub.GetRoom(cf.matchUUID)
	captured, resume := pauseMapSnapshot(room)
	defer resume()
	joining := connectWS(t, cf.server.URL, cf.bystanderUUID, cf.matchUUID)
	defer joining.Close() //nolint:errcheck
	jc := collectFrom(joining)
	awaitMapCapture(t, captured)
	sendWS(t, cf.masterConn, "end_match", map[string]any{"storyAt": "2000-01-01T05:00:00"})
	for _, c := range []*collector{mc, pc, jc} {
		if got := awaitMatchEnded(t, c); got.MatchID != cf.matchUUID {
			t.Fatalf("fim da partida errada: %+v", got)
		}
		if code, reason := awaitCloseCode(t, c); code != 4002 || reason != "match ended" {
			t.Fatalf("fechamento = %d %q", code, reason)
		}
	}
	resume()
	if got := messageTypes(jc.snapshotMessages()); !slices.Equal(got, []game.MessageType{game.MsgTypeRoomState, game.MsgTypeMatchEnded}) {
		t.Fatalf("a captura já ultrapassada pelo fim não deve chegar: %v", got)
	}
}
