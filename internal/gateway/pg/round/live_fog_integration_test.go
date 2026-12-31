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
	pgmasteraction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/masteraction"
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

func (f *openingTable) checkUnavailableBoardCommands(t *testing.T, master *websocket.Conn) {
	t.Helper()
	// A resposta do verbo legado é só para o mestre. Ela não instala o
	// tabuleiro vazio, nem libera um arrasto que viraria peça nova.
	command(t, master, "map_state_sync", map[string]any{"pieces": []game.PieceMovedPayload{{PieceID: "falsa"}}})
	var empty game.MapFullStatePayload
	readWS(t, master, game.MsgTypeMapFullState, &empty)
	if empty.MapUUID != "" || len(empty.Pieces) > 0 || len(empty.Walls) > 0 {
		t.Fatalf("sincronização legada instalou um tabuleiro: %+v", empty)
	}
	both, forced := f.drag(), f.drag()
	both.Remove = &game.RemovePiecePayload{}
	forced.Move.Forced = true
	owner, gm := f.player.String(), f.master.String()
	outsider := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, f.pool, &owner, nil, nil, "Ausente"))
	npc := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, f.pool, nil, &gm, nil, "Visitante"))
	for _, tc := range []struct {
		action game.MasterActionPayload
		code   string
	}{
		{game.MasterActionPayload{Move: f.drag().Move}, "invalid_action"},
		{both, "invalid_action"},
		{forced, "invalid_action"},
		{game.MasterActionPayload{TargetIDs: both.TargetIDs, Remove: both.Remove}, "invalid_action"},
		{game.MasterActionPayload{TargetIDs: []uuid.UUID{outsider}, Move: f.drag().Move}, "not_participant"},
	} {
		command(t, master, "enqueue_master_action", tc.action)
		var p game.ErrorPayload
		readWS(t, master, game.MsgTypeError, &p)
		if p.Code != tc.code {
			t.Errorf("esperava %s para %+v, recebi %+v", tc.code, tc.action, p)
		}
	}
	for _, id := range []uuid.UUID{f.pc, npc} {
		action := f.drag()
		action.TargetIDs[0] = id
		command(t, master, "enqueue_master_action", action)
		fogError(t, master, "game_error")
	}
	f.startedAt(t) // Nenhuma inscrição de NPC no caminho de colocar peça.
	if acts, err := pgmasteraction.NewRepository(f.pool).ListByMatch(t.Context(), f.match); err != nil || len(acts) != 0 {
		t.Fatalf("ações durante a falha = %v, erro = %v", acts, err)
	}
}

func TestMatchRecoveryRetriesPersistedFog(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	master := f.lobby(t, f.master)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeBarsUpdated, nil)
	f.hub.Stop()
	f.serve(t)
	db := liveNPCMatch{pool: pool}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	master = f.connect(t, f.master)
	db.waitBlocked(t, tx, "FROM player_memories")
	db.cancelBlocked(t, tx, "FROM player_memories")
	readWS(t, master, game.MsgTypeRoomState, nil)
	fogError(t, master, "board_unavailable")
	readWS(t, master, game.MsgTypeMatchFullState, nil)
	f.checkUnavailableBoardCommands(t, master)

	// Uma segunda falha não pode entregar um mapa sem UUID ao jogador
	// nem substituir o estado de indisponibilidade do mestre.
	player := f.connect(t, f.player)
	db.waitBlocked(t, tx, "FROM player_memories")
	command(t, master, "enqueue_master_action", f.drag())
	fogError(t, master, "game_error")
	db.cancelBlocked(t, tx, "FROM player_memories")
	readWS(t, player, game.MsgTypeRoomState, nil)
	fogError(t, player, "board_unavailable")
	readWS(t, player, game.MsgTypeMatchFullState, nil)
	var joined game.Message
	if err := master.ReadJSON(&joined); err != nil || joined.Type != game.MsgTypePlayerJoined {
		t.Fatalf("o mestre recebeu %s durante a falha do jogador, erro = %v", joined.Type, err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.checkFog(t, f.board, "antiga")
	view := f.filtered(t, f.connect(t, f.player), game.MsgTypeRoomState, game.MsgTypeMatchFullState)
	checkWalls(t, view, "antiga", "muro")
	var restored game.MapFullStatePayload
	_ = master.SetReadDeadline(time.Now().Add(5 * time.Second))
	var msg game.Message
	for msg.Type != game.MsgTypePlayerJoined {
		if err := master.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		switch msg.Type {
		case game.MsgTypeMapFullState:
			if err := json.Unmarshal(msg.Payload, &restored); err != nil {
				t.Fatal(err)
			}
		case game.MsgTypeMatchFullState:
			t.Fatal("a recarga pelo jogador reiniciou a sessão do mestre")
		}
	}
	if restored.MapUUID != f.board.String() || len(restored.Pieces) != 2 {
		t.Fatalf("o mestre não recuperou o tabuleiro: %+v", restored)
	}
	f.saveAndReloadFog(t, master, "antiga", "muro")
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
			view = f.filtered(t, f.connect(t, f.player), game.MsgTypeRoomState, game.MsgTypeMatchFullState)
			checkWalls(t, view, "muro")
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
		master := f.lobby(t, f.master)
		player := f.lobby(t, f.player)
		command(t, master, "start_match", struct{}{})
		f.filtered(t, player, game.MsgTypeMatchStarted, game.MsgTypeBarsUpdated)
		change := func(id uuid.UUID, rev int64) game.MapFullStatePayload {
			t.Helper()
			command(t, master, "change_map", game.ChangeMapPayload{MapUUID: id, ExpectedRevision: &rev})
			var view game.MapFullStatePayload
			readWS(t, player, game.MsgTypeMapFullState, &view)
			if view.MapUUID != id.String() || view.MapRevision != rev+1 {
				t.Fatalf("troca para %s na revisão %d = %+v", id, rev, view)
			}
			return view
		}
		checkWalls(t, change(other, 0))
		checkWalls(t, change(f.board, 1), "antiga", "muro")
		f.checkFog(t, other)
		f.checkFog(t, f.board, "antiga", "muro")
	})
}
