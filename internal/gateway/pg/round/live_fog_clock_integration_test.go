//go:build integration

package round_test

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/gorilla/websocket"
)

// A confirmação do fechamento prova que a ReadPump recebeu a saída.
// A consulta de exploração continua retida enquanto verificamos a pausa.
func leaveFogTable(t *testing.T, master *websocket.Conn) {
	t.Helper()
	body := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
	if err := master.WriteControl(websocket.CloseMessage, body, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	_ = master.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		if _, _, err := master.ReadMessage(); err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
				t.Fatal(err)
			}
			return
		}
	}
}

func (f *openingTable) waitFogPause(t *testing.T) bool {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); ; {
		var paused bool
		err := f.pool.QueryRow(t.Context(), `SELECT running_since IS NULL FROM match_clocks WHERE match_uuid=$1`, f.match).Scan(&paused)
		if err != nil {
			t.Fatal(err)
		}
		if paused {
			return true
		}
		if time.Now().After(deadline) {
			t.Error("a saída do mestre não pausou o relógio antes de liberar a exploração")
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

func expectFogReplacement(t *testing.T, c *websocket.Conn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var msg game.Message
	if err := c.ReadJSON(&msg); err != nil {
		t.Fatal(err)
	}
	var payload game.ErrorPayload
	if msg.Type != game.MsgTypeError || json.Unmarshal(msg.Payload, &payload) != nil || payload.Code != "connection_replaced" {
		t.Fatalf("aba substituída recebeu %s %s", msg.Type, msg.Payload)
	}
}

func TestFogRetryPausesOnMasterDeparture(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name                    string
		real, blocked, replaced bool
	}{
		{name: "no wait"},
		{name: "controlled clock", blocked: true},
		{name: "real clock", blocked: true, real: true},
		{name: "replacement controlled clock", blocked: true, replaced: true},
		{name: "replacement real clock", blocked: true, real: true, replaced: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFogTable(t, pool, false, []string{"antiga"})
			var elapsed atomic.Int64
			start := time.Now()
			if !tc.real {
				f.now = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
			}
			master := f.reopenWithPartialFog(t)
			db := liveNPCMatch{pool: pool, match: f.match}
			command(t, master, "play_clock", struct{}{})
			var play game.ClockChangedPayload
			readWS(t, master, game.MsgTypeClockChanged, &play)
			if !play.Clock.Running || play.Clock.StoryAt == nil || !strings.HasSuffix(*play.Clock.StoryAt, "T12:00:00") {
				t.Fatalf("relógio inicial = %+v", play.Clock)
			}
			var player *websocket.Conn
			var release func()
			if tc.blocked {
				tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
				player = f.connect(t, f.player)
				db.waitBlocked(t, tx, "FROM player_memories")
				release = func() {
					db.waitBlocked(t, tx, "FROM player_memories")
					if err := tx.Commit(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				player = f.connect(t, f.player)
				readWS(t, player, game.MsgTypeMatchFullState, nil)
			}
			elapsed.Store(int64(5 * time.Second))
			if tc.replaced {
				last := f.connect(t, f.master)
				expectFogReplacement(t, master)
				// A aba nova ainda espera os retratos. Mesmo depois de um
				// comando precoce, a sala precisa enxergar a última saída.
				command(t, last, "chat", game.ChatPayload{Message: "descartar"})
				body := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
				if err := last.WriteControl(websocket.CloseMessage, body, time.Now().Add(time.Second)); err != nil {
					t.Fatal(err)
				}
			} else {
				leaveFogTable(t, master)
			}
			releaseAt := time.Now().Add(3 * time.Second)
			want := 5
			if tc.real {
				want = 0
			}
			if f.waitFogPause(t) {
				db.checkPause(t, "masterLeft", want)
			}
			if !tc.blocked {
				readWS(t, player, game.MsgTypeMasterLeft, nil)
				var pause game.ClockChangedPayload
				readWS(t, player, game.MsgTypeClockChanged, &pause)
				if pause.Clock.Running || pause.Change.Reason != "masterLeft" || pause.Change.ElapsedSeconds != 5 {
					t.Fatalf("pausa = %+v", pause)
				}
				return
			}
			if tc.real {
				time.Sleep(time.Until(releaseAt))
			}
			elapsed.Store(int64(35 * time.Second))
			release()
			// A saída já consta dos retratos. Nenhum aviso de saída ou
			// de relógio deve passar na frente deles.
			readNext := func(want game.MessageType, payload any) {
				t.Helper()
				msg := f.playerMessage(t, player)
				if msg.Type != want || json.Unmarshal(msg.Payload, payload) != nil {
					t.Fatalf("esperava %s, recebi %s %s", want, msg.Type, msg.Payload)
				}
			}
			var room game.RoomStatePayload
			readNext(game.MsgTypeRoomState, &room)
			if len(room.Players) != 1 || room.Players[0].UUID != f.player {
				t.Errorf("sala após a saída = %+v", room)
			}
			var view game.MapFullStatePayload
			readNext(game.MsgTypeMapFullState, &view)
			checkWalls(t, view, "antiga", "muro")
			var state game.MatchFullStatePayload
			readNext(game.MsgTypeMatchFullState, &state)
			wantAt := "T12:00:05"
			if tc.real {
				wantAt = "T12:00:00"
			}
			if state.Clock == nil || state.Clock.Running || state.Clock.StoryAt == nil || !strings.HasSuffix(*state.Clock.StoryAt, wantAt) {
				t.Errorf("relógio após a saída = %+v", state.Clock)
			}
			if f.waitFogPause(t) {
				db.checkPause(t, "masterLeft", want)
			}
		})
	}
}

func TestFogRetryEndBeforeRead(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	start := time.Now()
	f.now = func() time.Time { return start }
	master := f.reopenWithPartialFog(t)
	command(t, master, "play_clock", struct{}{})
	var play game.ClockChangedPayload
	readWS(t, master, game.MsgTypeClockChanged, &play)
	if !play.Clock.Running || play.Clock.StoryAt == nil {
		t.Fatalf("relógio inicial = %+v", play.Clock)
	}
	db := liveNPCMatch{pool: pool, hub: f.hub, match: f.match}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	player := f.connect(t, f.player)
	db.waitBlocked(t, tx, "FROM player_memories")
	command(t, master, "end_match", game.EndMatchPayload{StoryAt: *play.Clock.StoryAt})
	readWS(t, master, game.MsgTypeMatchEnded, nil)
	if msg := f.playerMessage(t, player); msg.Type != game.MsgTypeMatchEnded {
		t.Fatalf("o registro pendente recebeu %s depois do fim", msg.Type)
	}
	if _, _, err := player.ReadMessage(); !websocket.IsCloseError(err, 4002) {
		t.Fatalf("fechamento após o fim = %v", err)
	}
	db.waitClosed(t)
}

func TestFogRetryKeepsLatestConnection(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	master := f.reopenWithPartialFog(t)
	command(t, master, "play_clock", struct{}{})
	readWS(t, master, game.MsgTypeClockChanged, nil)
	db := liveNPCMatch{pool: pool, match: f.match}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	first := f.connect(t, f.player)
	db.waitBlocked(t, tx, "FROM player_memories")
	command(t, first, "chat", game.ChatPayload{Message: "da aba antiga"})
	player := f.connect(t, f.player)
	expectFogReplacement(t, first)
	next := f.connect(t, f.master)
	expectFogReplacement(t, master)
	command(t, next, "pause_clock", struct{}{})
	last := f.connect(t, f.master)
	expectFogReplacement(t, next)
	var blocked int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
		WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)) AND query LIKE '%FROM player_memories%'`, int(tx.Conn().PgConn().PID())).Scan(&blocked); err != nil || blocked != 1 {
		t.Fatalf("consultas de exploração simultâneas = %d, erro = %v", blocked, err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkWalls(t, f.filtered(t, player, game.MsgTypeRoomState, game.MsgTypeMatchFullState), "antiga", "muro")
	var state game.MatchFullStatePayload
	readWS(t, last, game.MsgTypeMatchFullState, &state)
	if state.Clock == nil || !state.Clock.Running {
		t.Fatal("a substituição pausou o relógio")
	}
	command(t, last, "chat", game.ChatPayload{Message: "depois"})
	if msg := f.playerMessage(t, player); msg.Type != game.MsgTypeMasterJoined {
		t.Fatalf("esperava a chegada do mestre, recebi %s", msg.Type)
	}
	var chat game.ChatPayload
	if msg := f.playerMessage(t, player); msg.Type != game.MsgTypeChatMessage || json.Unmarshal(msg.Payload, &chat) != nil || chat.Message != "depois" || msg.SenderID != f.master {
		t.Fatalf("esperava o chat da aba nova, recebi %s %s", msg.Type, msg.Payload)
	}
	leaveFogTable(t, last)
	readWS(t, player, game.MsgTypeMasterLeft, nil)
	var pause game.ClockChangedPayload
	readWS(t, player, game.MsgTypeClockChanged, &pause)
	if pause.Change.Reason != "masterLeft" || pause.Clock.Running {
		t.Fatalf("última saída do mestre = %+v", pause)
	}
}

func TestFogRetryLastPendingPlayerLeaves(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	master := f.reopenWithPartialFog(t)
	db := liveNPCMatch{pool: pool, hub: f.hub, match: f.match}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	player := f.connect(t, f.player)
	db.waitBlocked(t, tx, "FROM player_memories")
	leaveFogTable(t, master)
	command(t, player, "chat", game.ChatPayload{Message: "cedo"})
	closeMaster(t, player)
	db.waitClosed(t)
	for deadline := time.Now().Add(3 * time.Second); ; {
		var blocked bool
		err := pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database()
			AND $1=ANY(pg_blocking_pids(pid)) AND query LIKE '%FROM player_memories%')`, int(tx.Conn().PgConn().PID())).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if !blocked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a sala vazia deixou a consulta de exploração em espera")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFogRetryHoldsEarlyCommandsForSnapshots(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	master := f.reopenWithPartialFog(t)
	db := liveNPCMatch{pool: pool, match: f.match}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	player := f.connect(t, f.player)
	db.waitBlocked(t, tx, "FROM player_memories")
	for _, text := range []string{"um", "dois"} {
		command(t, player, "chat", game.ChatPayload{Message: text})
	}
	// O pong confirma que os dois quadros anteriores chegaram à ReadPump.
	// O mestre recebe o próprio chat, sem o chat antecipado do jogador.
	if err := player.WriteControl(websocket.PingMessage, []byte("cedo"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	_ = player.SetReadDeadline(time.Now().Add(3 * time.Second))
	pong := make(chan struct{})
	player.SetPongHandler(func(body string) error {
		if body == "cedo" {
			close(pong)
		}
		return nil
	})
	first := make(chan game.Message, 1)
	go func() {
		var msg game.Message
		if err := player.ReadJSON(&msg); err != nil {
			close(first)
			return
		}
		first <- msg
	}()
	select {
	case <-pong:
	case <-first:
		t.Fatal("o jogador recebeu um quadro ou fechou antes dos retratos")
	case <-time.After(5 * time.Second):
		t.Fatal("a leitura do jogador ficou bloqueada nos comandos antecipados")
	}
	command(t, master, "chat", game.ChatPayload{Message: "controle"})
	_ = master.SetReadDeadline(time.Now().Add(3 * time.Second))
	var msg game.Message
	if err := master.ReadJSON(&msg); err != nil || msg.Type != game.MsgTypeChatMessage || msg.SenderID != f.master {
		t.Fatalf("um comando da entrada alcançou a mesa antes dos retratos: %+v, %v", msg, err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if msg := <-first; msg.Type != game.MsgTypeRoomState {
		t.Fatalf("primeiro quadro = %s", msg.Type)
	}
	for _, kind := range []game.MessageType{game.MsgTypeMapFullState, game.MsgTypeMatchFullState} {
		if msg := f.playerMessage(t, player); msg.Type != kind {
			t.Fatalf("esperava %s, recebi %s", kind, msg.Type)
		}
	}
	for _, text := range []string{"um", "dois"} {
		msg := f.playerMessage(t, player)
		var chat game.ChatPayload
		if msg.Type != game.MsgTypeChatMessage || json.Unmarshal(msg.Payload, &chat) != nil || chat.Message != text || msg.SenderID != f.player {
			t.Fatalf("esperava %q do jogador, recebi %s %s", text, msg.Type, msg.Payload)
		}
	}
}

// Os dois quadros são válidos separadamente. Juntos ultrapassam 1 MiB.
// Só o jogador que encheu a fila deve prosseguir com a exploração parcial.
func TestFogRetryFullInboxKeepsCommandsAndMergesLater(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newFogTable(t, pool, false, []string{"antiga"})
	f.reopenWithPartialFog(t)
	db := liveNPCMatch{pool: pool}
	tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
	player := f.connect(t, f.player)
	db.waitBlocked(t, tx, "FROM player_memories")
	for _, text := range []string{"um", "dois"} {
		data := strings.Repeat(" ", 1<<19) + `{"type":"chat","payload":{"message":"` + text + `"}}`
		if err := player.WriteMessage(websocket.TextMessage, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	command(t, player, "chat", game.ChatPayload{Message: "três"})
	checkWalls(t, f.filtered(t, player, game.MsgTypeRoomState, game.MsgTypeMatchFullState), "muro")
	for _, text := range []string{"um", "dois", "três"} {
		msg := f.playerMessage(t, player)
		var chat game.ChatPayload
		if msg.Type != game.MsgTypeChatMessage || json.Unmarshal(msg.Payload, &chat) != nil || chat.Message != text || msg.SenderID != f.player {
			t.Fatalf("esperava %q do jogador, recebi %s %s", text, msg.Type, msg.Payload)
		}
	}
	command(t, player, "enqueue_action", game.ActionPayload{ActorID: f.pc, Move: &game.MovePayload{Category: "Shift", Position: [3]int{3, 2, 0}}})
	if msg := f.playerMessage(t, player); msg.Type != game.MsgTypeActionEnqueued {
		t.Fatalf("movimento com memória parcial recebeu %s %s", msg.Type, msg.Payload)
	}
	if msg := f.playerMessage(t, player); msg.Type != game.MsgTypePendingMoves {
		t.Fatalf("esperava o movimento pendente, recebi %s %s", msg.Type, msg.Payload)
	}
	db.waitBlocked(t, tx, "FROM player_memories")
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	var view game.MapFullStatePayload
	msg := f.playerMessage(t, player)
	if msg.Type != game.MsgTypeMapFullState || json.Unmarshal(msg.Payload, &view) != nil {
		t.Fatalf("esperava mapa recuperado, recebi %s", msg.Type)
	}
	checkWalls(t, view, "antiga", "muro")
}
