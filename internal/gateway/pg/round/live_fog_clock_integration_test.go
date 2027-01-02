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

func TestFogRetryPausesOnMasterDeparture(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name          string
		real, blocked bool
	}{
		{name: "no wait"},
		{name: "controlled clock", blocked: true},
		{name: "real clock", blocked: true, real: true},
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
			leaveFogTable(t, master)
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
			db.checkPause(t, "masterLeft", want)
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
	player := f.connect(t, f.player)
	expectReplaced := func(c *websocket.Conn) {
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
	expectReplaced(first)
	next := f.connect(t, f.master)
	expectReplaced(master)
	last := f.connect(t, f.master)
	expectReplaced(next)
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
