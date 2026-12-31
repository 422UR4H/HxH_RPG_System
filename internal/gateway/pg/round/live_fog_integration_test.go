//go:build integration

package round_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	pgfog "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	pgmatchmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

// O muro em x=512 cobre a parede antiga tanto na posição inicial do vigia
// como depois do arrasto. nil deixa o jogador sem linha e [] grava uma linha vazia.
func newFogTable(t *testing.T, pool *pgxpool.Pool, inherit bool, seen []string) *openingTable {
	t.Helper()
	f := newOpeningTable(t, pool, true)
	ctx := t.Context()
	boards := pgmatchboard.NewRepository(pool)
	links := pgmatchmap.NewRepository(pool)
	b, err := boards.Get(ctx, f.match)
	if err != nil || b == nil {
		t.Fatalf("tabuleiro = %v, erro = %v", b, err)
	}
	if inherit {
		b.MatchUUID = uuid.MustParse(pgtest.InsertTestMatch(t, pool, f.master.String(), f.campaign.String(), "Origem"))
		if _, err := links.AttachMap(ctx, b.MatchUUID, f.board, nil); err != nil {
			t.Fatal(err)
		}
	}
	old := b.Walls[0]
	old.ID, old.P1, old.P2 = "antiga", [2]float64{704, 64}, [2]float64{704, 256}
	b.Walls = append(b.Walls, old)
	if err := boards.Save(ctx, b); err != nil {
		t.Fatal(err)
	}
	if seen != nil {
		m := fog.NewPlayerMemory(f.player, b.MatchUUID, f.board)
		for _, id := range seen {
			m.Seen[fog.FeatureRef{Kind: fog.FeatureWall, ID: id}] = struct{}{}
		}
		if err := pgfog.NewPlayerMemoryRepository(pool).Upsert(ctx, *m); err != nil {
			t.Fatal(err)
		}
	}
	if inherit {
		if _, err := links.AttachMap(ctx, f.match, f.board, &b.MatchUUID); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *openingTable) checkFog(t *testing.T, board uuid.UUID, walls ...string) {
	t.Helper()
	ms, err := pgfog.NewPlayerMemoryRepository(f.pool).FindByMatchMap(t.Context(), f.match, board)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.PlayerID != f.player {
			continue
		}
		for _, id := range walls {
			if !m.Has(fog.FeatureWall, id) {
				t.Fatalf("faltou %q na memória do vigia em %s: %v", id, board, m.Seen)
			}
		}
		if len(m.Seen) != len(walls) {
			t.Fatalf("memória do vigia em %s = %v, esperava %v", board, m.Seen, walls)
		}
		return
	}
	t.Fatalf("sem memória do vigia em %s", board)
}

func checkWalls(t *testing.T, view game.MapFullStatePayload, want ...string) {
	t.Helper()
	var ids []string
	for _, w := range view.Walls {
		ids = append(ids, w.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, want) {
		t.Fatalf("paredes do vigia = %v, esperava %v", ids, want)
	}
}

// Leia o próximo quadro sem pular uma publicação indevida de partida ou mapa.
func fogError(t *testing.T, c *websocket.Conn, code string) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var msg game.Message
	if err := c.ReadJSON(&msg); err != nil {
		t.Fatal(err)
	}
	var p game.ErrorPayload
	if err := json.Unmarshal(msg.Payload, &p); err != nil || msg.Type != game.MsgTypeError ||
		p.Code != code || p.Message != "Não foi possível carregar o mapa. Entre de novo na partida." {
		t.Fatalf("esperava erro %s do tabuleiro, recebi %s: %s", code, msg.Type, msg.Payload)
	}
}

func readUnavailableFog(t *testing.T, c *websocket.Conn) {
	t.Helper()
	readWS(t, c, game.MsgTypeRoomState, nil)
	fogError(t, c, "board_unavailable")
	var msg game.Message
	if err := c.ReadJSON(&msg); err != nil || msg.Type != game.MsgTypeMatchFullState {
		t.Fatalf("após board_unavailable, recebi %s, erro = %v", msg.Type, err)
	}
}

func (f *openingTable) drag() game.MasterActionPayload {
	return game.MasterActionPayload{TargetIDs: []uuid.UUID{f.pc}, Move: &game.MovePayload{Position: [3]int{3, 2, 0}}}
}

func (f *openingTable) restart(t *testing.T) *websocket.Conn {
	t.Helper()
	f.hub.Stop()
	f.serve(t)
	master := f.connect(t, f.master)
	readWS(t, master, game.MsgTypeMatchFullState, nil)
	return master
}

func (f *openingTable) saveAndReloadFog(t *testing.T, master *websocket.Conn, walls ...string) {
	t.Helper()
	command(t, master, "enqueue_master_action", f.drag())
	readWS(t, master, game.MsgTypeMasterActionRecorded, nil)
	readWS(t, master, game.MsgTypeMasterActionEnqueued, nil)
	f.checkFog(t, f.board, walls...)
	f.restart(t)
	view := f.filtered(t, f.connect(t, f.player), game.MsgTypeRoomState, game.MsgTypeMatchFullState)
	checkWalls(t, view, walls...)
	if col := view.Pieces[0].Slot.Col; col == nil || *col != 3 {
		t.Fatalf("o arrasto não voltou na recarga: %+v", view.Pieces)
	}
}

func TestMatchStartRetriesInheritedFog(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, true, []string{"antiga"})
	master := f.lobby(t, f.master)
	player := f.lobby(t, f.player)
	readWS(t, master, game.MsgTypePlayerJoined, nil)
	db := liveNPCMatch{pool: pool}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	command(t, master, "start_match", struct{}{})
	db.waitBlocked(t, tx, "FROM player_memories")
	at := f.startedAt(t)
	db.cancelBlocked(t, tx, "FROM player_memories")
	fogError(t, master, "forbidden")
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.checkFog(t, f.board, "antiga")
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeMatchStarted, nil)
	view := f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
	checkWalls(t, view, "antiga", "muro")
	if !f.startedAt(t).Equal(at) {
		t.Error("a nova tentativa alterou o início")
	}
	f.saveAndReloadFog(t, master, "antiga", "muro")
}

// Cada falha atinge só o SELECT da exploração no registro desta conexão.
func (f *openingTable) failFogRead(t *testing.T, id uuid.UUID) (*websocket.Conn, game.MapFullStatePayload) {
	t.Helper()
	db := liveNPCMatch{pool: f.pool}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	c := f.connect(t, id)
	db.waitBlocked(t, tx, "FROM player_memories")
	db.cancelBlocked(t, tx, "FROM player_memories")
	readWS(t, c, game.MsgTypeRoomState, nil)
	var view game.MapFullStatePayload
	readWS(t, c, game.MsgTypeMapFullState, &view)
	readWS(t, c, game.MsgTypeMatchFullState, nil)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c, view
}

func (f *openingTable) reopenWithPartialFog(t *testing.T) *websocket.Conn {
	t.Helper()
	master := f.lobby(t, f.master)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeBarsUpdated, nil)
	f.hub.Stop()
	f.serve(t)
	master, view := f.failFogRead(t, f.master)
	if view.MapUUID != f.board.String() || len(view.Pieces) != 2 || len(view.Walls) != 2 {
		t.Fatalf("geometria perdida na retomada: %+v", view)
	}
	f.checkFog(t, f.board, "antiga")
	return master
}

func TestMatchRecoveryRetriesPersistedFog(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	t.Run("save before retry", func(t *testing.T) {
		f := newFogTable(t, pool, false, []string{"antiga"})
		f.saveAndReloadFog(t, f.reopenWithPartialFog(t), "antiga", "muro")
	})
	t.Run("master restores memory for connected player", func(t *testing.T) {
		f := newFogTable(t, pool, false, []string{"antiga"})
		f.reopenWithPartialFog(t)
		// O tabuleiro ativo não pode depender de uma nova leitura.
		f.reads.failBoard.Store(true)
		f.reads.failMapState.Store(true)
		player, view := f.failFogRead(t, f.player)
		if len(view.Pieces) != 1 || view.Pieces[0].PieceID != "vigia" || len(view.VisiblePolygons) == 0 {
			t.Fatalf("visão parcial do vigia = %+v", view)
		}
		checkWalls(t, view, "muro")
		master := f.connect(t, f.master)
		readWS(t, master, game.MsgTypeMatchFullState, nil)
		var restored game.MapFullStatePayload
		msg := f.playerMessage(t, player)
		if msg.Type != game.MsgTypeMapFullState || json.Unmarshal(msg.Payload, &restored) != nil ||
			restored.MapUUID != f.board.String() || len(restored.Pieces) != 1 || len(restored.VisiblePolygons) == 0 {
			t.Fatalf("mapa recuperado do jogador = %s %s", msg.Type, msg.Payload)
		}
		checkWalls(t, restored, "antiga", "muro")
		if next := f.playerMessage(t, player); next.Type != game.MsgTypeMasterJoined {
			t.Fatalf("a recuperação da memória reenviou %s", next.Type)
		}
		f.saveAndReloadFog(t, master, "antiga", "muro")
	})
	t.Run("stop during retry", func(t *testing.T) {
		f := newFogTable(t, pool, false, []string{"antiga"})
		f.reopenWithPartialFog(t)
		db := liveNPCMatch{pool: pool, hub: f.hub, match: f.match}
		tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
		f.connect(t, f.player)
		db.waitBlocked(t, tx, "FROM player_memories")
		f.hub.Stop()
		db.waitClosed(t)
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestMatchFogControls(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name string
		seen []string
	}{{"no row", nil}, {"empty row", []string{}}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFogTable(t, pool, false, tc.seen)
			master := f.lobby(t, f.master)
			player := f.lobby(t, f.player)
			command(t, master, "start_match", struct{}{})
			view := f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
			checkWalls(t, view, "muro")
			master = f.restart(t)
			// Uma leitura vazia válida já concluiu a carga. A entrada do
			// jogador deve terminar mesmo sem acesso à tabela de exploração.
			tx := liveNPCMatch{pool: pool}.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
			view = f.filtered(t, f.connect(t, f.player), game.MsgTypeRoomState, game.MsgTypeMatchFullState)
			checkWalls(t, view, "muro")
			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			f.saveAndReloadFog(t, master, "muro")
		})
	}
	t.Run("no map", func(t *testing.T) {
		f := newOpeningTable(t, pool, false)
		master := f.lobby(t, f.master)
		command(t, master, "start_match", struct{}{})
		readWS(t, master, game.MsgTypeBarsUpdated, nil)
		master = f.restart(t)
		command(t, master, "enqueue_master_action", f.drag())
		readWS(t, master, game.MsgTypeMasterActionEnqueued, nil)
		if b, err := pgmatchboard.NewRepository(pool).Get(t.Context(), f.match); err != nil || b != nil {
			t.Fatalf("tabuleiro sem anexo = %+v, erro = %v", b, err)
		}
	})
	t.Run("different map with the same wall ids", func(t *testing.T) {
		f := newFogTable(t, pool, false, []string{"antiga"})
		other := uuid.MustParse(pgtest.InsertTestMap(t, pool, f.campaign.String(), "Destino"))
		if _, err := pool.Exec(t.Context(), `UPDATE maps SET walls = (
			SELECT walls FROM match_boards WHERE match_uuid = $1 AND map_uuid = $2
		) WHERE uuid = $3`, f.match, f.board, other); err != nil {
			t.Fatal(err)
		}
		master := f.reopenWithPartialFog(t)
		player, view := f.failFogRead(t, f.player)
		checkWalls(t, view, "muro")
		checkWalls(t, changeFogMap(t, master, player, other, 0))
		checkWalls(t, changeFogMap(t, master, player, f.board, 1), "antiga", "muro")
		f.checkFog(t, other)
		f.checkFog(t, f.board, "antiga", "muro")
	})
}

func changeFogMap(t *testing.T, master, viewer *websocket.Conn, id uuid.UUID, rev int64) game.MapFullStatePayload {
	t.Helper()
	command(t, master, "change_map", game.ChangeMapPayload{MapUUID: id, ExpectedRevision: &rev})
	var view game.MapFullStatePayload
	readWS(t, viewer, game.MsgTypeMapFullState, &view)
	if view.MapUUID != id.String() || view.MapRevision != rev+1 {
		t.Fatalf("troca para %s na revisão %d = %+v", id, rev, view)
	}
	return view
}

func TestMatchFogFailureKeepsMapRevision(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	other := uuid.MustParse(pgtest.InsertTestMap(t, pool, f.campaign.String(), "Destino"))
	master := f.lobby(t, f.master)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeBarsUpdated, nil)
	changeFogMap(t, master, master, other, 0)
	changeFogMap(t, master, master, f.board, 1)
	f.hub.Stop()
	f.serve(t)

	checkRevision := func(view game.MapFullStatePayload) {
		t.Helper()
		ids := view.VisitedMapUUIDs
		if view.MapRevision != 2 || len(ids) != 2 || !slices.Contains(ids, f.board) || !slices.Contains(ids, other) {
			t.Errorf("após voltar ao primeiro mapa, revisão = %d, visitados = %v", view.MapRevision, ids)
		}
	}

	master, view := f.failFogRead(t, f.master)
	checkRevision(view)
	command(t, master, "map_state_sync", struct{}{})
	readWS(t, master, game.MsgTypeMapFullState, &view)
	checkRevision(view)
	action := game.NewClientMessage(game.MsgTypeEnqueueAction, f.master, game.ActionPayload{
		ActorID: f.npc, Move: &game.MovePayload{Category: "Shift", Position: [3]int{4, 2, 0}},
	})
	for _, rev := range []*int64{new(int64), nil} {
		action.MapRevision = rev
		if err := master.WriteJSON(action); err != nil {
			t.Fatal(err)
		}
		var msg game.Message
		if err := master.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		var p game.ErrorPayload
		if msg.Type != game.MsgTypeError || json.Unmarshal(msg.Payload, &p) != nil || p.Code != "stale_map" {
			t.Errorf("esperava stale_map com revisão ausente ou zero, recebi %s %s", msg.Type, msg.Payload)
		}
	}

	player := f.filtered(t, f.connect(t, f.player), game.MsgTypeRoomState, game.MsgTypeMatchFullState)
	checkWalls(t, player, "antiga", "muro")
	if player.MapRevision != 2 || len(player.VisitedMapUUIDs) != 0 {
		t.Errorf("mapa do jogador = %+v", player)
	}
	master = f.connect(t, f.master)
	var full game.MatchFullStatePayload
	readWS(t, master, game.MsgTypeMatchFullState, &full)
	if len(full.Queue) != 0 {
		t.Fatalf("ações obsoletas na fila = %+v", full.Queue)
	}
}

func TestMatchFogControlsBoardFailures(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	master := f.lobby(t, f.master)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeBarsUpdated, nil)
	f.hub.Stop()
	f.serve(t)
	f.reads.failBoard.Store(true)
	readUnavailableFog(t, f.connect(t, f.master))
	f.reads.failBoard.Store(false)
	f.reads.failMapState.Store(true)
	player := f.connect(t, f.player)
	readUnavailableFog(t, player)
	readUnavailableFog(t, f.connect(t, f.master))
	f.reads.failMapState.Store(false)
	// Na falha do mapa de fato, só a tentativa do mestre reenvia o combate.
	for _, want := range []game.MessageType{game.MsgTypeMatchFullState, game.MsgTypeMasterJoined} {
		if got := f.playerMessage(t, player); got.Type != want {
			t.Fatalf("na falha do mestre, jogador recebeu %s em vez de %s", got.Type, want)
		}
	}
	f.checkFog(t, f.board, "antiga")
	master = f.connect(t, f.master)
	readWS(t, master, game.MsgTypeMatchFullState, nil)
	var filtered game.MapFullStatePayload
	readWS(t, player, game.MsgTypeMapFullState, &filtered)
	checkWalls(t, filtered, "antiga", "muro")
	if msg := f.playerMessage(t, player); msg.Type != game.MsgTypeMatchFullState {
		t.Fatalf("na recuperação do mapa pelo mestre, jogador recebeu %s depois do mapa", msg.Type)
	}
}
