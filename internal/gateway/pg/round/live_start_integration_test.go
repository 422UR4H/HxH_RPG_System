//go:build integration

package round_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/application/enrollment"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	matchboarduc "github.com/422UR4H/HxH_RPG_System/internal/application/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	cssheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	pgenrollment "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/enrollment"
	pgfog "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
	pgmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/map"
	pgmasteraction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/masteraction"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	pgmatchevent "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchevent"
	pgmatchmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A falha é local a uma leitura. A consulta vai ao gateway real com o
// contexto cancelado, sem interromper as outras etapas do comando.
type openingReads struct {
	appmatch.IRoundRepository
	appmatch.IStatusEffectReader
	*matchboarduc.LoadMatchBoardUC
	failBoard, failEffects, failScan atomic.Bool
	failMapState                     atomic.Bool
	firstRead, secondRead, release   chan struct{}
	emptyReads                       atomic.Int32
}

func failQuery(ctx context.Context) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

func (r *openingReads) Load(ctx context.Context, id uuid.UUID) (*matchboard.Board, error) {
	if r.failBoard.Load() {
		ctx = failQuery(ctx)
	}
	return r.LoadMatchBoardUC.Load(ctx, id)
}

func (r *openingReads) MapState(ctx context.Context, id uuid.UUID) (int64, []uuid.UUID, error) {
	if r.failMapState.Load() {
		ctx = failQuery(ctx)
	}
	return r.LoadMatchBoardUC.MapState(ctx, id)
}

func (r *openingReads) ListBySheets(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]statuseffect.Effect, error) {
	if r.failEffects.Load() {
		ctx = failQuery(ctx)
	}
	return r.IStatusEffectReader.ListBySheets(ctx, ids)
}

func (r *openingReads) FindActiveSession(ctx context.Context, id uuid.UUID) (*matchsession.ActiveSessionData, error) {
	pair, err := r.IRoundRepository.FindActiveSession(ctx, id)
	if pair == nil && err == nil {
		switch r.emptyReads.Add(1) {
		case 1:
			if r.firstRead != nil {
				close(r.firstRead)
				<-r.release
			}
		case 2:
			if r.secondRead != nil {
				close(r.secondRead)
			}
		}
	}
	return pair, err
}

type openingScan struct{ *openingReads }

func (r openingScan) Load(ctx context.Context, id uuid.UUID) (*matchboard.Board, error) {
	if r.failScan.Load() {
		ctx = failQuery(ctx)
	}
	return r.LoadMatchBoardUC.Load(ctx, id)
}

type openingTable struct {
	pool   *pgxpool.Pool
	wait   <-chan bool
	hub    *game.Hub
	joined chan struct{}
	reads  *openingReads
	url    string

	master, player  uuid.UUID
	match, campaign uuid.UUID
	pc, npc, board  uuid.UUID
}

func newOpeningTable(t *testing.T, pool *pgxpool.Pool, board bool) *openingTable {
	t.Helper()
	pgtest.TruncateAll(t, pool)
	master := pgtest.InsertTestUser(t, pool, "gm", "gm@test.com", "pass")
	player := pgtest.InsertTestUser(t, pool, "player", "player@test.com", "pass")
	campaign := pgtest.InsertTestCampaign(t, pool, master, "Campanha")
	id := pgtest.InsertTestMatch(t, pool, master, campaign, "Partida")
	if _, err := pool.Exec(t.Context(), `UPDATE matches SET story_start_time='12:00:00' WHERE uuid=$1`, id); err != nil {
		t.Fatal(err)
	}
	f := &openingTable{
		pool: pool, master: uuid.MustParse(master), player: uuid.MustParse(player),
		campaign: uuid.MustParse(campaign), match: uuid.MustParse(id),
	}
	sheets := pgsheet.NewRepository(pool)
	character := func(owner, gm *uuid.UUID, name string) uuid.UUID {
		profile := cssheet.CharacterProfile{
			NickName: name, FullName: name, Alignment: "Neutral",
			Birthday: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		sheet, err := cssheet.NewCharacterSheetFactory().Build(owner, gm, &f.campaign, profile, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		sheet.UUID = uuid.New()
		if err = sheet.IncreaseExpForSkill(experience.NewUpgradeCascade(10_000), enum.Energy); err != nil {
			t.Fatal(err)
		}
		if err = sheets.CreateCharacterSheet(t.Context(), sheet); err != nil {
			t.Fatal(err)
		}
		return sheet.UUID
	}
	f.pc = character(&f.player, nil, "Vigia")
	f.npc = character(nil, &f.master, "Sigiloso")
	pgtest.InsertTestEnrollment(t, pool, id, f.pc.String(), "accepted")
	addParticipant(t, pool, f.match, f.npc)
	effects := pgstatuseffect.NewRepository(pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := effects.Write(t.Context(), []statuseffect.Write{{Effect: statuseffect.Effect{
		ID: uuid.New(), CharacterID: f.npc, Kind: statuseffect.KindHidden, AppliedAt: now, UpdatedAt: now,
	}}}, nil); err != nil {
		t.Fatal(err)
	}
	f.serve(t)
	if board {
		f.attach(t)
	}
	return f
}

// Um novo processo abre a mesma partida sem reaproveitar a sala anterior.
func (f *openingTable) serve(t *testing.T) {
	t.Helper()
	f.hub = game.NewHub()
	pool := f.pool
	sheets, effects := pgsheet.NewRepository(pool), pgstatuseffect.NewRepository(pool)
	rounds, matches := roundrepo.NewRepository(pool), pgmatch.NewRepository(pool)
	enrollments := pgenrollment.NewRepository(pool)
	boards := pgmatchboard.NewRepository(pool)
	clocks, memories := pgclock.NewRepository(pool), pgfog.NewPlayerMemoryRepository(pool)
	load := matchboarduc.NewLoadMatchBoardUC(boards, pgmatchmap.NewRepository(pool), pgmap.NewRepository(pool))
	f.reads = &openingReads{IRoundRepository: rounds, IStatusEffectReader: effects, LoadMatchBoardUC: load}
	roster := appmatch.NewAddMatchNPCUC(matches, sheets, matches)
	init := appmatch.NewInitMatchSessionUC(matches, sheets, f.reads, openingScan{f.reads}, roster, clocks).
		WithStatusEffects(f.reads).WithVitalViewers(matches).WithPerceptionRules(matches)
	deps := game.RoomDeps{
		KickPlayerUC: enrollment.NewKickPlayerUC(matches, enrollments),
		StartMatchUC: appmatch.NewStartMatchUC(matches), InitSessionUC: init,
		LoadBoardUC: f.reads, SaveBoardUC: matchboarduc.NewSaveMatchBoardUC(boards, memories),
		MemoryLoader: memories, MapDestination: f.reads, MapWriter: rounds,
		MasterActionRepo: pgmasteraction.NewRepository(pool),
		AttachReactionUC: appmatch.NewAttachReactionUC(), OpenReactionUC: appmatch.NewOpenReactionUC(),
		EditActionUC:     appmatch.NewEditActionUC(),
		OpenNextActionUC: appmatch.NewOpenNextActionUC(appmatch.NewCloseRoundUC()),
		EnqueueActionUC:  appmatch.NewEnqueueActionUC(), CloseTurnUC: appmatch.NewCloseTurnUC(),
		AddLiveNPCUC: appmatch.NewAddLiveNPCUC(roster, sheets), SheetOwnership: sheets, StatusEffectRepo: effects,
		RoundRepo: rounds, MatchEndRepo: rounds, ClockRepo: clocks, EventRepo: pgmatchevent.NewRepository(pool),
		RealTimeChargeEvery: time.Hour, ClockCheckpointEvery: time.Hour,
	}
	f.wait = deps.ObserveMasterWait()
	handler := game.NewHandler(f.hub, matches, enrollments, deps)
	joined := make(chan struct{}, 1)
	f.joined = joined
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.HandleWebSocket(w, r)
		if r.URL.Query().Get("nickname") == "vigia" {
			select {
			case joined <- struct{}{}:
			default:
			}
		}
	}))
	t.Cleanup(f.hub.Stop)
	t.Cleanup(server.Close)
	f.url = "ws" + strings.TrimPrefix(server.URL, "http") + "/ws?match_uuid=" + f.match.String() + "&token="
}

func (f *openingTable) attach(t *testing.T) {
	t.Helper()
	f.board = uuid.MustParse(pgtest.InsertTestMap(t, f.pool, f.campaign.String(), uuid.NewString()))
	if _, err := pgmatchmap.NewRepository(f.pool).AttachMap(t.Context(), f.match, f.board, nil); err != nil {
		t.Fatal(err)
	}
	b, err := f.reads.Load(t.Context(), f.match)
	if err != nil || b == nil || b.LobbyAttachedAt.IsZero() {
		t.Fatalf("anexo de lobby = %+v, erro %v", b, err)
	}
	piece := func(id string, sheet uuid.UUID, col, row int) mapentity.Piece {
		return mapentity.Piece{
			ID: id, CharacterID: sheet.String(), Visible: true,
			Coord: mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: col, Row: row}},
		}
	}
	b.Pieces = []mapentity.Piece{piece("vigia", f.pc, 2, 2), piece("segredo", f.npc, 4, 3)}
	b.Walls = []mapentity.WallSegment{{
		ID: "muro", P1: [2]float64{512, 0}, P2: [2]float64{512, 640},
		WallType: mapentity.WallTypeWall, Material: mapentity.WallMaterialStone,
		Sense: mapentity.SenseSight, HP: 100, MaxHP: 100,
	}}
	if err := pgmatchboard.NewRepository(f.pool).Save(t.Context(), b); err != nil {
		t.Fatal(err)
	}
}

func (f *openingTable) connect(t *testing.T, id uuid.UUID) *websocket.Conn {
	t.Helper()
	token, err := auth.GenerateToken(id)
	if err != nil {
		t.Fatal(err)
	}
	url := f.url + token
	if id == f.player {
		url += "&nickname=vigia"
	}
	c, _, err := websocket.DefaultDialer.DialContext(t.Context(), url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		body := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
		_ = c.WriteControl(websocket.CloseMessage, body, time.Now().Add(time.Second))
		_ = c.Close()
	})
	return c
}

func command(t *testing.T, c *websocket.Conn, kind string, payload any) {
	t.Helper()
	if err := c.WriteJSON(map[string]any{"type": kind, "payload": payload}); err != nil {
		t.Fatal(err)
	}
}

func (f *openingTable) lobby(t *testing.T, id uuid.UUID) *websocket.Conn {
	t.Helper()
	c := f.connect(t, id)
	var state game.RoomStatePayload
	readWS(t, c, game.MsgTypeRoomState, &state)
	if state.State != "lobby" {
		t.Fatalf("estado inicial = %s", state.State)
	}
	if f.board != uuid.Nil {
		var view game.MapFullStatePayload
		readWS(t, c, game.MsgTypeMapFullState, &view)
		if view.MapUUID != f.board.String() || len(view.Pieces) != 2 {
			t.Fatalf("mapa inicial = %+v", view)
		}
	}
	return c
}

func (f *openingTable) startedAt(t *testing.T) time.Time {
	t.Helper()
	var start time.Time
	var count, expected int
	err := f.pool.QueryRow(t.Context(), `
		SELECT m.game_start_at, count(*),
		       count(DISTINCT p.character_sheet_uuid) FILTER (WHERE p.character_sheet_uuid IN ($2, $3))
		FROM matches m JOIN match_participants p ON p.match_uuid=m.uuid
		WHERE m.uuid=$1 GROUP BY m.game_start_at`, f.match, f.pc, f.npc).Scan(&start, &count, &expected)
	if err != nil || count != 2 || expected != 2 {
		t.Fatalf("início = %v, participantes = %d, fichas esperadas = %d, erro = %v", start, count, expected, err)
	}
	return start
}

func (f *openingTable) failStart(t *testing.T, master *websocket.Conn) time.Time {
	t.Helper()
	f.reads.failEffects.Store(true)
	command(t, master, "start_match", struct{}{})
	var p game.ErrorPayload
	readWS(t, master, game.MsgTypeError, &p)
	if p.Code != "forbidden" || strings.Contains(p.Message, "context") {
		t.Fatalf("erro de início = %+v", p)
	}
	return f.startedAt(t)
}

func (f *openingTable) turns(t *testing.T, master, player *websocket.Conn) {
	t.Helper()
	for i := 0; i < 2; i++ {
		if f.board == uuid.Nil {
			command(t, player, "enqueue_action", map[string]any{"actorId": f.pc, "tests": []map[string]any{{"skill": "Force"}}})
		} else {
			command(t, player, "enqueue_action", game.ActionPayload{
				ActorID: f.pc, Move: &game.MovePayload{Category: "Shift", Position: [3]int{3 - i, 2, 0}},
			})
		}
		readWS(t, player, game.MsgTypeActionEnqueued, nil)
		command(t, master, "open_next_action", struct{}{})
		readWS(t, master, game.MsgTypeTurnOpened, nil)
		command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
		readWS(t, master, game.MsgTypeTurnClosed, nil)
	}
	var count int
	err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM turns t
		JOIN rounds r ON r.uuid=t.round_uuid JOIN scenes s ON s.uuid=r.scene_uuid
		WHERE s.match_uuid=$1`, f.match).Scan(&count)
	if err != nil || count != 2 {
		t.Errorf("turnos gravados = %d, esperava 2, erro = %v", count, err)
	}
	if f.board == uuid.Nil {
		return
	}
	var mapID uuid.UUID
	var seen bool
	err = f.pool.QueryRow(t.Context(), `SELECT map_id, seen_features @> '[{"kind":"wall","id":"muro"}]'
		FROM player_memories WHERE match_id=$1 AND player_id=$2`, f.match, f.player).Scan(&mapID, &seen)
	if err != nil || mapID != f.board || !seen {
		t.Errorf("memória = %v, muro = %t, esperava mapa %v com muro, erro = %v", mapID, seen, f.board, err)
	}
}

func TestMatchStartWithBoard(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name                         string
		failScan, failBoard, replace bool
	}{
		{name: "normal"}, {name: "optional NPC scan fails", failScan: true},
		{name: "board reload fails", failBoard: true}, {name: "new attachment", failBoard: true, replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOpeningTable(t, pool, true)
			master := f.lobby(t, f.master)
			player := f.lobby(t, f.player)
			old, err := f.reads.Load(t.Context(), f.match)
			if err != nil || old == nil || old.LobbyAttachedAt.IsZero() {
				t.Fatalf("anexo = %+v, erro %v", old, err)
			}
			if tc.replace {
				f.attach(t)
			}
			f.reads.failScan.Store(tc.failScan)
			f.reads.failBoard.Store(tc.failBoard)
			command(t, master, "start_match", struct{}{})
			if tc.failBoard {
				var msg game.Message
				for msg.Type != game.MsgTypeError && msg.Type != game.MsgTypeMatchStarted {
					if err := master.ReadJSON(&msg); err != nil {
						t.Fatal(err)
					}
				}
				if msg.Type == game.MsgTypeMatchStarted {
					t.Error("início publicado apesar da falha ao recarregar o mapa")
				} else {
					var p game.ErrorPayload
					if err := json.Unmarshal(msg.Payload, &p); err != nil || p.Code != "forbidden" || strings.Contains(p.Message, "context") {
						t.Fatalf("erro de recarga = %s, erro %v", msg.Payload, err)
					}
					f.startedAt(t)
					f.reads.failBoard.Store(false)
					command(t, master, "start_match", struct{}{})
					readWS(t, master, game.MsgTypeMatchStarted, nil)
				}
			} else {
				readWS(t, master, game.MsgTypeMatchStarted, nil)
			}
			var view game.MapFullStatePayload
			readWS(t, master, game.MsgTypeMapFullState, &view)
			if view.MapUUID != f.board.String() {
				t.Errorf("mapa de início = %s, esperava %s", view.MapUUID, f.board)
			}
			if err := pgmatchboard.NewRepository(pool).Save(t.Context(), old); err == nil {
				t.Error("gravou o anexo obsoleto")
			}
			f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
			f.turns(t, master, player)
		})
	}
}

func TestMatchStartResumesWithFog(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, name := range []string{"player keeps room alive", "fresh room", "last player leaves during retry"} {
		t.Run(name, func(t *testing.T) {
			f := newOpeningTable(t, pool, true)
			master := f.lobby(t, f.master)
			fresh := name == "fresh room"
			db := liveNPCMatch{pool: pool, hub: f.hub, match: f.match}
			var player *websocket.Conn
			if !fresh {
				player = f.lobby(t, f.player)
			}
			f.failStart(t, master)
			closeMaster(t, master)
			if fresh {
				db.waitClosed(t)
			} else {
				readWS(t, player, game.MsgTypeMasterLeft, nil)
			}
			f.reads.failEffects.Store(false)
			if name == "last player leaves during retry" {
				row := db.hold(t, "LOCK TABLE character_status_effects IN ACCESS EXCLUSIVE MODE")
				master = f.connect(t, f.master)
				db.waitBlocked(t, row, "FROM character_status_effects e")
				closeMaster(t, player)
				db.waitClosed(t)
				if err := row.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
				player = nil
			} else {
				master = f.connect(t, f.master)
			}
			readWS(t, master, game.MsgTypeMatchFullState, nil)
			if player == nil {
				player = f.connect(t, f.player)
				f.filtered(t, player, game.MsgTypeRoomState, game.MsgTypeMatchFullState)
			} else {
				f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
			}
			f.turns(t, master, player)
		})
	}
}

// Lê o quadro inteiro, inclusive o que não faz parte do mapa (por exemplo, npc_cards).
func (f *openingTable) playerMessage(t *testing.T, c *websocket.Conn) game.Message {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, raw, err := c.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{f.npc.String(), "segredo", "Sigiloso", `"col":4,"row":3`, `"col":5,"row":3`} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("o jogador recebeu dado oculto %q em %s", secret, raw)
			break
		}
	}
	var m game.Message
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *openingTable) filtered(t *testing.T, c *websocket.Conn, first, last game.MessageType) game.MapFullStatePayload {
	t.Helper()
	var view game.MapFullStatePayload
	for _, want := range []game.MessageType{first, game.MsgTypeMapFullState, last} {
		msg := f.playerMessage(t, c)
		if msg.Type != want {
			t.Fatalf("recebi %s em vez de %s: %s", msg.Type, want, msg.Payload)
		}
		switch want {
		case game.MsgTypeRoomState:
			var state game.RoomStatePayload
			if err := json.Unmarshal(msg.Payload, &state); err != nil || state.State != "playing" {
				t.Fatalf("sala = %s, erro %v", msg.Payload, err)
			}
		case game.MsgTypeMapFullState:
			if err := json.Unmarshal(msg.Payload, &view); err != nil {
				t.Fatal(err)
			}
		}
	}
	if view.MapUUID != f.board.String() || len(view.Pieces) != 1 || view.Pieces[0].PieceID != "vigia" || len(view.VisiblePolygons) == 0 {
		t.Fatalf("esperava só o vigia e sua visão no mapa %v, recebi %+v", f.board, view)
	}
	return view
}

func (f *openingTable) readBothPieces(t *testing.T, c *websocket.Conn) {
	t.Helper()
	var view game.MapFullStatePayload
	readWS(t, c, game.MsgTypeMapFullState, &view)
	var pc, npc bool
	for _, p := range view.Pieces {
		switch p.PieceID {
		case "vigia":
			pc = p.CharacterID == f.pc.String()
		case "segredo":
			npc = p.CharacterID == f.npc.String() && p.Slot.Col != nil && *p.Slot.Col == 4 &&
				p.Slot.Row != nil && *p.Slot.Row == 3
		}
	}
	if view.MapUUID != f.board.String() || len(view.Pieces) != 2 || !pc || !npc {
		t.Fatalf("esperava o vigia e o NPC em (4, 3), recebi %+v", view)
	}
}

func (f *openingTable) joinWithNPC(t *testing.T, visible bool) {
	t.Helper()
	c := f.connect(t, f.player)
	if !visible {
		f.filtered(t, c, game.MsgTypeRoomState, game.MsgTypeMatchFullState)
		return
	}
	readWS(t, c, game.MsgTypeRoomState, nil)
	var cards game.NPCCardsPayload
	readWS(t, c, game.MsgTypeNPCCards, &cards)
	if len(cards.Cards) != 1 || cards.Cards[0].CharacterID != f.npc {
		t.Fatalf("cards do jogador = %+v", cards)
	}
	f.readBothPieces(t, c)
	readWS(t, c, game.MsgTypeMatchFullState, nil)
}

func (f *openingTable) prepareBoardNPC(t *testing.T, rostered, hidden bool) {
	t.Helper()
	if !rostered {
		if err := pgmatch.NewRepository(f.pool).RemoveNPCParticipant(t.Context(), f.match, f.npc); err != nil {
			t.Fatal(err)
		}
	}
	if !hidden {
		if _, err := f.pool.Exec(t.Context(), "DELETE FROM character_status_effects WHERE character_sheet_uuid=$1", f.npc); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBoardNPCVisibilityAtStart(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name                         string
		rostered, failScan, verified bool
	}{
		{name: "rostered", rostered: true, verified: true},
		{name: "rostered with failed scan", rostered: true, failScan: true, verified: true},
		{name: "enrolled by scan", verified: true},
		{name: "unverified after failed scan", failScan: true},
	} {
		for _, status := range []string{"hidden", "no effects"} {
			t.Run(tc.name+"/"+status, func(t *testing.T) {
				f := newOpeningTable(t, pool, true)
				f.prepareBoardNPC(t, tc.rostered, status == "hidden")
				master := f.lobby(t, f.master)
				f.reads.failScan.Store(tc.failScan)
				command(t, master, "start_match", struct{}{})
				readWS(t, master, game.MsgTypeMatchStarted, nil)
				f.readBothPieces(t, master)
				f.joinWithNPC(t, tc.verified && status == "no effects")
				if !tc.verified {
					// Reentrar na mesma sala não repete a leitura auxiliar.
					f.reads.failScan.Store(false)
					f.joinWithNPC(t, false)

					// Se a sala renasce sem tabuleiro, o jogador pode recuperá-lo.
					// O sucesso dessa recarga ainda não confirma os status do NPC.
					f.hub.Stop()
					f.serve(t)
					f.reads.failScan.Store(true)
					f.reads.failBoard.Store(true)
					master = f.connect(t, f.master)
					var failure game.ErrorPayload
					readWS(t, master, game.MsgTypeError, &failure)
					if failure.Code != "board_unavailable" {
						t.Fatalf("recarga do tabuleiro = %+v", failure)
					}
					f.reads.failBoard.Store(false)
					f.joinWithNPC(t, false)
					f.readBothPieces(t, master)

					f.hub.Stop()
					f.serve(t)
					f.readBothPieces(t, f.connect(t, f.master))
					f.joinWithNPC(t, status == "no effects")
				}
				f.startedAt(t)
				f.checkOpenPairs(t, 1)
			})
		}
	}
}

func TestBoardNPCVisibilityOnLiveEnrollment(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name            string
		hidden, replace bool
	}{
		{name: "existing visible piece"},
		{name: "existing hidden piece", hidden: true},
		{name: "remove and place again", replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOpeningTable(t, pool, true)
			f.prepareBoardNPC(t, false, tc.hidden)
			master := f.lobby(t, f.master)
			player := f.lobby(t, f.player)
			f.reads.failScan.Store(true)
			command(t, master, "start_match", struct{}{})
			readWS(t, master, game.MsgTypeMatchStarted, nil)
			f.readBothPieces(t, master)
			f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)

			move := game.MasterActionPayload{TargetIDs: []uuid.UUID{f.npc}, Move: &game.MovePayload{Position: [3]int{5, 3, 0}}}
			command(t, master, "enqueue_master_action", move)
			readWS(t, master, game.MsgTypePieceMoved, nil)
			readWS(t, master, game.MsgTypeMasterActionEnqueued, nil)
			if tc.replace {
				command(t, master, "enqueue_master_action", game.MasterActionPayload{
					TargetIDs: []uuid.UUID{f.npc}, Remove: &game.RemovePiecePayload{},
				})
				readWS(t, master, game.MsgTypePieceRemoved, nil)
				readWS(t, master, game.MsgTypeMasterActionEnqueued, nil)
			}
			// O chat segue os comandos do mestre. Até aqui o jogador não
			// recebe o arrasto ou a retirada, nem pelo histórico.
			command(t, master, "chat", game.ChatPayload{Message: "antes"})
			for msg := f.playerMessage(t, player); msg.Type != game.MsgTypeChatMessage; msg = f.playerMessage(t, player) {
				if msg.Type == game.MsgTypeMasterActionRecorded {
					t.Fatal("o jogador recebeu aviso de uma ação de peça desconhecida")
				}
			}
			records, err := pgmasteraction.NewRepository(pool).ListByMatch(t.Context(), f.match)
			want := 1
			if tc.replace {
				want++
			}
			if err != nil || len(records) != want {
				t.Fatalf("ações do mestre = %d, esperava %d, erro %v", len(records), want, err)
			}
			for _, record := range records {
				if _, ok := record.ProjectFor(false, f.player); ok {
					t.Fatalf("ação da peça fora do elenco chegou ao histórico do jogador: %s", record.Kind)
				}
			}

			if tc.replace {
				command(t, master, "enqueue_master_action", move)
			} else {
				command(t, master, "add_npc", game.AddNPCPayload{CharacterSheetUUID: f.npc})
			}
			readWS(t, master, game.MsgTypeNPCAdded, nil)
			command(t, master, "chat", game.ChatPayload{Message: "depois"})
			f.checkEnrolledPiece(t, player, tc.hidden, tc.replace)
			f.startedAt(t)
		})
	}
}

func (f *openingTable) checkEnrolledPiece(t *testing.T, player *websocket.Conn, hidden, replace bool) {
	t.Helper()
	_ = player.SetReadDeadline(time.Now().Add(5 * time.Second))
	var cards, pieces int
	var sawBars bool
	for {
		var msg game.Message
		if hidden {
			msg = f.playerMessage(t, player)
		} else if err := player.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type == game.MsgTypeChatMessage {
			break
		}
		switch msg.Type {
		case game.MsgTypeNPCCards:
			cards++
		case game.MsgTypePieceMoved:
			pieces++
			var p game.PieceMovedPayload
			if err := json.Unmarshal(msg.Payload, &p); err != nil || cards != 1 || p.CharacterID != f.npc.String() ||
				p.Slot.Col == nil || *p.Slot.Col != 5 || p.Slot.Row == nil || *p.Slot.Row != 3 || (!replace && p.PieceID != "segredo") {
				t.Fatalf("esperava card e peça em (5, 3), recebi %d cards e %s, erro %v", cards, msg.Payload, err)
			}
		case game.MsgTypeBarsUpdated:
			var bars game.BarsUpdatedPayload
			if err := json.Unmarshal(msg.Payload, &bars); err != nil {
				t.Fatal(err)
			}
			for _, c := range bars.Characters {
				if c.CharacterID == f.npc {
					if pieces != 1 {
						t.Fatal("as barras do NPC chegaram antes da peça")
					}
					sawBars = true
				}
			}
		case game.MsgTypeNPCAdded, game.MsgTypePieceRemoved:
			t.Fatalf("aviso indevido ao jogador: %s", msg.Type)
		}
	}
	if !hidden && (cards != 1 || pieces != 1 || !sawBars) {
		t.Fatalf("após confirmar a ficha, recebeu %d cards e %d peças, barras = %t", cards, pieces, sawBars)
	}
}

func TestMatchStartKeepsHiddenPiecePrivate(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	t.Run("joined after failed start", func(t *testing.T) {
		f := newOpeningTable(t, pool, true)
		master := f.lobby(t, f.master)
		at := f.failStart(t, master)
		newPlayer := f.connect(t, f.player)
		msg := f.playerMessage(t, newPlayer)
		if msg.Type == game.MsgTypeRoomState {
			t.Errorf("a partida já iniciou, mas recebeu %s", msg.Payload)
			f.playerMessage(t, newPlayer)
		} else if msg.Type != game.MsgTypeLobbyNotOpen {
			t.Errorf("jogador recebeu %s", msg.Type)
		} else if _, _, err := newPlayer.ReadMessage(); !websocket.IsCloseError(err, 4001) {
			t.Fatalf("fechamento do jogador = %v", err)
		}
		retry := f.connect(t, f.master)
		var p game.ErrorPayload
		readWS(t, retry, game.MsgTypeError, &p)
		if _, _, err := retry.ReadMessage(); p.Code != "game_error" || !websocket.IsCloseError(err, 1013) {
			t.Fatalf("retomada = %+v, fechamento = %v", p, err)
		}
		f.reads.failEffects.Store(false)
		command(t, master, "start_match", struct{}{})
		readWS(t, master, game.MsgTypeMatchStarted, nil)
		readWS(t, master, game.MsgTypeMapFullState, nil)
		f.filtered(t, f.connect(t, f.player), game.MsgTypeRoomState, game.MsgTypeMatchFullState)
		if got := f.startedAt(t); !at.Equal(got) {
			t.Errorf("início mudou de %v para %v", at, got)
		}
	})
	t.Run("retry on the original socket", func(t *testing.T) {
		f := newOpeningTable(t, pool, true)
		master := f.lobby(t, f.master)
		player := f.lobby(t, f.player)
		at := f.failStart(t, master)
		f.reads.failEffects.Store(false)
		command(t, master, "start_match", struct{}{})
		readWS(t, master, game.MsgTypeMatchStarted, nil)
		f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
		if got := f.startedAt(t); !at.Equal(got) {
			t.Errorf("início mudou de %v para %v", at, got)
		}
		command(t, master, "start_match", struct{}{})
		var p game.ErrorPayload
		readWS(t, master, game.MsgTypeError, &p)
		if p.Code != "forbidden" {
			t.Errorf("início repetido = %+v", p)
		}
	})
	t.Run("no lobby commands before recovery", func(t *testing.T) {
		f := newOpeningTable(t, pool, true)
		master := f.lobby(t, f.master)
		player := f.lobby(t, f.player)
		f.failStart(t, master)
		command(t, master, "piece_moved", map[string]any{
			"pieceId": "segredo", "characterId": f.npc, "slot": map[string]any{"kind": "square", "col": 5, "row": 3},
		})
		command(t, master, "piece_removed", game.PieceRemovedPayload{PieceID: "segredo"})
		command(t, master, "map_state_sync", struct{}{})
		command(t, master, "cancel_lobby", struct{}{})
		command(t, master, "kick_player", game.KickPlayerPayload{PlayerUUID: f.player})
		command(t, master, "add_npc", game.AddNPCPayload{CharacterSheetUUID: f.npc})
		command(t, master, "adjust_status_bar", map[string]any{
			"characterId": f.pc, "value": 1, "expectedCurrent": 0, "requestId": "teste",
		})
		command(t, master, "chat", game.ChatPayload{Message: "fim"})
		if msg := f.playerMessage(t, player); msg.Type != game.MsgTypeChatMessage {
			t.Fatalf("comando de lobby chegou ao jogador: %s", msg.Type)
		}
		for _, code := range []string{"forbidden", "forbidden", "forbidden", "forbidden", "forbidden", "game_error"} {
			var p game.ErrorPayload
			readWS(t, master, game.MsgTypeError, &p)
			if p.Code != code {
				t.Errorf("esperava %s, recebi %+v", code, p)
			}
		}
		var adjust game.ErrorPayload
		readWS(t, master, game.MsgTypeError, &adjust)
		if adjust.RequestID != "teste" || adjust.SentType != game.MsgTypeAdjustStatusBar || adjust.Code != "match_not_started" {
			t.Errorf("recusa do ajuste = %+v", adjust)
		}
		f.reads.failEffects.Store(false)
		command(t, master, "start_match", struct{}{})
		readWS(t, master, game.MsgTypeMatchStarted, nil)
		f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
	})
	t.Run("non master while pending", func(t *testing.T) {
		f := newOpeningTable(t, pool, true)
		master := f.lobby(t, f.master)
		player := f.lobby(t, f.player)
		f.failStart(t, master)
		for _, kind := range []string{"add_npc", "enqueue_master_action", "map_state_sync"} {
			command(t, player, kind, game.AddNPCPayload{CharacterSheetUUID: f.npc})
			msg := f.playerMessage(t, player)
			var p game.ErrorPayload
			if err := json.Unmarshal(msg.Payload, &p); err != nil || msg.Type != game.MsgTypeError ||
				p.Code != "forbidden" || p.Message != "Só o mestre pode fazer isso." {
				t.Errorf("%s alterou a recusa de permissão: %s %s", kind, msg.Type, msg.Payload)
			}
		}
	})
}

func TestMatchStartAndMasterReconnectCreateOnePair(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newOpeningTable(t, pool, true)
	f.reads.firstRead, f.reads.secondRead, f.reads.release = make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(f.reads.release) })
	defer release()
	master := f.lobby(t, f.master)
	player := f.lobby(t, f.player)
	liveNPCMatch{wait: f.wait}.send(t, master, "start_match", struct{}{})
	select {
	case <-f.reads.firstRead:
	case <-time.After(5 * time.Second):
		t.Fatal("o início não consultou o par ativo")
	}
	replacement := f.connect(t, f.master)
	// Se a retomada também vir um par vazio, deixe que ela grave e
	// publique o seu antes de liberar a leitura original.
	select {
	case blocked := <-f.wait:
		if !blocked {
			t.Error("a retomada não aguardou o início")
		}
		release()
		readWS(t, replacement, game.MsgTypeMatchFullState, nil)
	case <-f.reads.secondRead:
		readWS(t, replacement, game.MsgTypeMatchFullState, nil)
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("a retomada não chegou à inicialização")
	}
	readWS(t, player, game.MsgTypeMatchStarted, nil)
	if got := f.reads.emptyReads.Load(); got != 1 {
		t.Errorf("leituras vazias = %d, esperava uma", got)
	}
	f.checkOpenPairs(t, 1)
	pair, err := roundrepo.NewRepository(pool).FindActiveSession(t.Context(), f.match)
	room, ok := f.hub.GetRoom(f.match)
	if err != nil || pair == nil || !ok || room.GetSession() == nil ||
		room.GetSession().GetActiveScene().GetID() != pair.SceneID || room.GetSession().GetActiveRound().GetID() != pair.RoundID {
		t.Errorf("a sessão diverge do par ativo: %+v, erro = %v", pair, err)
	}
}

func (f *openingTable) checkOpenPairs(t *testing.T, want int) {
	t.Helper()
	var scenes, rounds int
	err := f.pool.QueryRow(t.Context(), `SELECT count(DISTINCT s.uuid), count(r.uuid)
        FROM scenes s LEFT JOIN rounds r ON r.scene_uuid=s.uuid AND r.finished_at IS NULL
        WHERE s.match_uuid=$1 AND s.finished_at IS NULL`, f.match).Scan(&scenes, &rounds)
	if err != nil || scenes != want || rounds != want {
		t.Errorf("esperava %d pares abertos, cenas = %d, rounds = %d, erro = %v", want, scenes, rounds, err)
	}
}

func TestMatchStartBeforeCommitKeepsLobby(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newOpeningTable(t, pool, true)
	master := f.lobby(t, f.master)
	db := liveNPCMatch{pool: pool}
	row := db.hold(t, "SELECT uuid FROM matches WHERE uuid=$1 FOR UPDATE", f.match)
	command(t, master, "start_match", struct{}{})
	db.waitBlocked(t, row, "SET game_start_at")
	db.cancelBlocked(t, row, "SET game_start_at")
	var p game.ErrorPayload
	readWS(t, master, game.MsgTypeError, &p)
	if p.Code != "forbidden" {
		t.Fatalf("falha inicial = %+v", p)
	}
	if err := row.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if started, err := pgmatch.NewRepository(pool).IsStarted(t.Context(), f.match); err != nil || started {
		t.Fatalf("iniciada = %t, erro = %v", started, err)
	}
	player := f.lobby(t, f.player)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeMatchStarted, nil)
	f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
}

func TestMatchStartWithoutBoard(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newOpeningTable(t, pool, false)
	master := f.lobby(t, f.master)
	player := f.lobby(t, f.player)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeMatchStarted, nil)
	var view game.MapFullStatePayload
	readWS(t, player, game.MsgTypeMapFullState, &view)
	if view.MapUUID != "" || len(view.Pieces) > 0 {
		t.Errorf("sem anexo, mapa = %+v", view)
	}
	f.turns(t, master, player)
	if board, err := pgmatchboard.NewRepository(pool).Get(t.Context(), f.match); err != nil || board != nil {
		t.Fatalf("sem anexo, gravou %v, erro = %v", board, err)
	}
}

func TestMatchStartWithPlayerWaitingForEffects(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, name := range []string{"success", "query canceled", "master disconnected"} {
		t.Run(name, func(t *testing.T) {
			f := newOpeningTable(t, pool, true)
			master := f.lobby(t, f.master)
			db := liveNPCMatch{pool: pool}
			row := db.hold(t, "LOCK TABLE character_status_effects IN ACCESS EXCLUSIVE MODE")
			command(t, master, "start_match", struct{}{})
			db.waitBlocked(t, row, "FROM character_status_effects e")
			f.startedAt(t)
			player := f.waitingPlayer(t)
			switch name {
			case "master disconnected":
				closeMaster(t, master)
			case "query canceled":
				db.cancelBlocked(t, row, "FROM character_status_effects e")
				readWS(t, master, game.MsgTypeError, nil)
				if msg := f.playerMessage(t, player); msg.Type != game.MsgTypeLobbyNotOpen {
					t.Fatalf("jogador recebeu %s", msg.Type)
				}
				return
			}
			if err := row.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			f.filtered(t, player, game.MsgTypeRoomState, game.MsgTypeMatchFullState)
			if name == "master disconnected" {
				readWS(t, player, game.MsgTypeMasterLeft, nil)
				master = f.connect(t, f.master)
				readWS(t, master, game.MsgTypeMatchFullState, nil)
				f.turns(t, master, player)
			}
		})
	}
}

func (f *openingTable) waitingPlayer(t *testing.T) *websocket.Conn {
	t.Helper()
	player := f.connect(t, f.player)
	// O handler passou o jogador a Run, que aguarda o início.
	select {
	case <-f.joined:
	case <-time.After(5 * time.Second):
		t.Fatal("o jogador não chegou à sala")
	}
	return player
}

func TestMatchStartStopsWithHub(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct{ name, lock, query string }{
		{"match", "LOCK TABLE matches IN SHARE MODE", "SET game_start_at"},
		{"board", "LOCK TABLE match_boards IN SHARE MODE", "INSERT INTO match_boards"},
		{"effects", "LOCK TABLE character_status_effects IN ACCESS EXCLUSIVE MODE", "FROM character_status_effects e"},
		{"scene", "LOCK TABLE scenes IN SHARE MODE", "INSERT INTO scenes"},
		{"round", "LOCK TABLE rounds IN SHARE MODE", "INSERT INTO rounds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOpeningTable(t, pool, true)
			master := f.lobby(t, f.master)
			db := liveNPCMatch{pool: pool, match: f.match, hub: f.hub}
			row := db.hold(t, tc.lock)
			command(t, master, "start_match", struct{}{})
			db.waitBlocked(t, row, tc.query)
			player := f.waitingPlayer(t)
			if tc.name == "round" {
				f.checkOpenPairs(t, 0)
			}
			f.hub.Stop()
			for _, c := range []*websocket.Conn{master, player} {
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				for {
					var msg game.Message
					err := c.ReadJSON(&msg)
					if err != nil {
						if !websocket.IsCloseError(err, 4001, websocket.CloseNoStatusReceived, websocket.CloseAbnormalClosure) {
							t.Errorf("o desligamento não soltou a conexão: %v", err)
						}
						break
					}
					if msg.Type != game.MsgTypeError && msg.Type != game.MsgTypeLobbyNotOpen {
						t.Errorf("o servidor publicou %s durante a parada", msg.Type)
					}
				}
			}
			if err := row.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			db.waitClosed(t)
			if tc.name == "scene" || tc.name == "round" {
				f.reopenAfterStop(t)
			}
		})
	}
}

func (f *openingTable) reopenAfterStop(t *testing.T) {
	t.Helper()
	f.checkOpenPairs(t, 0)
	at := f.startedAt(t)
	f.serve(t)
	master := f.connect(t, f.master)
	readWS(t, master, game.MsgTypeMatchFullState, nil)
	f.checkOpenPairs(t, 1)
	f.filtered(t, f.connect(t, f.player), game.MsgTypeRoomState, game.MsgTypeMatchFullState)
	if got := f.startedAt(t); !at.Equal(got) {
		t.Errorf("o horário de início mudou de %v para %v", at, got)
	}
}

func TestMatchStartStopsDuringFreshRecovery(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newOpeningTable(t, pool, true)
	master := f.lobby(t, f.master)
	f.failStart(t, master)
	closeMaster(t, master)
	db := liveNPCMatch{pool: pool, hub: f.hub, match: f.match}
	db.waitClosed(t)
	f.reads.failEffects.Store(false)
	row := db.hold(t, "LOCK TABLE scenes IN SHARE MODE")
	retry := f.connect(t, f.master)
	db.waitBlocked(t, row, "INSERT INTO scenes")
	f.hub.Stop()
	_ = retry.SetReadDeadline(time.Now().Add(2 * time.Second))
	var msg game.Message
	if err := retry.ReadJSON(&msg); err != nil || msg.Type != game.MsgTypeError {
		t.Fatalf("retomada interrompida = %s, erro = %v", msg.Type, err)
	}
	if _, _, err := retry.ReadMessage(); !websocket.IsCloseError(err, 1013) {
		t.Fatalf("fechamento da retomada = %v", err)
	}
	if err := row.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.reopenAfterStop(t)
}
