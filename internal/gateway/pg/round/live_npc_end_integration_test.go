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

	apiAuth "github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	matchboarduc "github.com/422UR4H/HxH_RPG_System/internal/application/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	pgfog "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
	pgmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/map"
	pgmasteraction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/masteraction"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	pgmatchmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type liveNPCMatch struct {
	hub        *game.Hub
	pool       *pgxpool.Pool
	match, npc uuid.UUID
	deadAt     time.Time
	wsURL      string
	wait       <-chan bool
	advance    func(time.Duration)
}

func (m liveNPCMatch) connect(t *testing.T) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.DialContext(t.Context(), m.wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (m liveNPCMatch) send(t *testing.T, c *websocket.Conn, kind string, payload any) bool {
	t.Helper()
	if err := c.WriteJSON(map[string]any{"type": kind, "payload": payload}); err != nil {
		t.Fatal(err)
	}
	select {
	case blocked := <-m.wait:
		t.Logf("command %s waiting=%t", kind, blocked)
		return blocked
	case <-time.After(5 * time.Second):
		t.Fatalf("server did not receive %s", kind)
		return false
	}
}

func readWS(t *testing.T, c *websocket.Conn, kind game.MessageType, payload any) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var msg game.Message
		if err := c.ReadJSON(&msg); err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		t.Logf("WS %s", msg.Type)
		if msg.Type == kind {
			if payload != nil {
				if err := json.Unmarshal(msg.Payload, payload); err != nil {
					t.Fatalf("%s: %v", kind, err)
				}
			}
			return
		}
		switch msg.Type {
		case game.MsgTypeClockChanged:
			if kind == game.MsgTypeMatchEnded {
				t.Fatal("extra clock change before match end")
			}
		case game.MsgTypeBarsUpdated, game.MsgTypeCharacterVitalsUpdated:
			if kind == game.MsgTypeMatchStarted {
				t.Fatalf("unexpected %s in lobby", msg.Type)
			}
		case game.MsgTypeError, game.MsgTypeNPCAdded, game.MsgTypeMatchEnded:
			t.Fatalf("waiting for %s, got %s: %s", kind, msg.Type, msg.Payload)
		}
	}
}

// A termina com o NPC morto. O mestre o revive no início de B, esvazia a
// sala e tira a ficha sem peça pelo DELETE. A sala seguinte nasce sem ela.
func reviveAndRemoveNPC(t *testing.T, pool *pgxpool.Pool) liveNPCMatch {
	t.Helper()
	ctx := t.Context()
	rounds, matches := roundrepo.NewRepository(pool), pgmatch.NewRepository(pool)
	sheets, effects := pgsheet.NewRepository(pool), pgstatuseffect.NewRepository(pool)
	clocks := pgclock.NewRepository(pool)
	a := newMatchEndFixture(t, pool, rounds, false)
	npc := createDeadNPC(t, sheets, a, "Guard")
	addParticipant(t, pool, a.matchUUID, npc)
	death, at := uuid.New(), a.data.GameEndAt.Add(-time.Minute)
	a.data.DeadMarks = []appmatch.DeadMark{{SheetID: npc, Dead: true}}
	a.data.StatusEffects = []statuseffect.Write{{
		Effect: statuseffect.Effect{ID: death, CharacterID: npc, Kind: statuseffect.KindDead, AppliedAt: at, UpdatedAt: at},
		Event:  &statuseffect.Event{ID: uuid.New(), MatchID: a.matchUUID, SceneID: a.scene.GetID(), RoundID: a.round.GetID(), Change: statuseffect.ChangeApplied, HappenedAt: at},
	}}
	if err := rounds.PersistMatchEnd(ctx, a.data); err != nil {
		t.Fatal(err)
	}
	b := uuid.MustParse(pgtest.InsertTestMatch(t, pool, a.masterUUID.String(), a.campaignUUID.String(), "B"))
	boardID := uuid.MustParse(pgtest.InsertTestMap(t, pool, a.campaignUUID.String(), "Map"))
	boards, links := pgmatchboard.NewRepository(pool), pgmatchmap.NewRepository(pool)
	if _, err := links.AttachMap(ctx, b, boardID, nil); err != nil {
		t.Fatal(err)
	}
	memories := pgfog.NewPlayerMemoryRepository(pool)
	load := matchboarduc.NewLoadMatchBoardUC(boards, links, pgmap.NewRepository(pool))
	if err := clocks.Save(ctx, b, a.data.Clock, nil, appmatch.RoundCloseWrites{}); err != nil {
		t.Fatal(err)
	}
	token, err := auth.GenerateToken(a.masterUUID)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewMux()
	api := humachi.New(router, huma.DefaultConfig("test", "1"))
	var sessions sync.Map
	sessions.Store(a.masterUUID, token)
	api.UseMiddleware(apiAuth.AuthMiddlewareProvider(&sessions, nil))
	huma.Register(api, huma.Operation{Method: http.MethodDelete, Path: "/matches/{uuid}/npcs/{sheet_uuid}", DefaultStatus: http.StatusNoContent},
		apiMatch.RemoveMatchNPCHandler(appmatch.NewRemoveMatchNPCUC(matches, matches)))
	hub := game.NewHub()
	t.Cleanup(hub.Stop)
	roster := appmatch.NewAddMatchNPCUC(matches, sheets, matches)
	var elapsed atomic.Int64
	deps := game.RoomDeps{
		Now:                 func() time.Time { return a.data.GameEndAt.Add(time.Hour + time.Duration(elapsed.Load())) },
		RealTimeChargeEvery: time.Hour, ClockCheckpointEvery: time.Hour,
		LoadBoardUC: load, SaveBoardUC: matchboarduc.NewSaveMatchBoardUC(boards, memories), MemoryLoader: memories,
		MasterActionRepo: pgmasteraction.NewRepository(pool),
		InitSessionUC:    appmatch.NewInitMatchSessionUC(matches, sheets, rounds, load, roster, clocks).WithStatusEffects(effects),
		StartMatchUC:     appmatch.NewStartMatchUC(matches), AddLiveNPCUC: appmatch.NewAddLiveNPCUC(roster, sheets),
		SheetOwnership: sheets, StatusEffectRepo: effects, StatusEffectsUC: appmatch.NewStatusEffectsUC(),
		RoundRepo: rounds, MatchEndRepo: rounds, ClockRepo: clocks,
		ClockUC: appmatch.NewClockCommandsUC(matches), EnqueueMasterActionUC: appmatch.NewEnqueueMasterActionUC(),
	}
	wait := deps.ObserveMasterWait()
	router.Get("/ws", game.NewHandler(hub, matches, nil, deps).HandleWebSocket)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	m := liveNPCMatch{
		hub: hub, wait: wait, pool: pool, match: b, npc: npc, deadAt: a.data.GameEndAt,
		advance: func(d time.Duration) { elapsed.Add(int64(d)) },
		wsURL:   "ws" + strings.TrimPrefix(server.URL, "http") + "/ws?token=" + token + "&match_uuid=" + b.String(),
	}

	c := m.connect(t)
	readWS(t, c, game.MsgTypeRoomState, nil)
	m.send(t, c, "add_npc", game.AddNPCPayload{CharacterSheetUUID: npc})
	var ack game.NPCAddedPayload
	readWS(t, c, game.MsgTypeNPCAdded, &ack)
	if ack.CharacterID != npc {
		t.Fatalf("unexpected NPC in lobby: %+v", ack)
	}
	m.send(t, c, "start_match", struct{}{})
	readWS(t, c, game.MsgTypeMatchStarted, nil)
	m.send(t, c, "remove_status_effect", map[string]any{"statusEffectId": death, "hp": 3})
	var hp game.CharacterHpChangedPayload
	readWS(t, c, game.MsgTypeCharacterHpChanged, &hp)
	if hp.CharacterID != npc || hp.HP != 3 {
		t.Fatalf("revival: %+v", hp)
	}
	closeMaster(t, c)
	m.waitClosed(t)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, server.URL+"/matches/"+b.String()+"/npcs/"+npc.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE: %s", resp.Status)
	}
	t.Logf("DELETE: %s", resp.Status)
	m.check(t, false, false)
	return m
}

func closeMaster(t *testing.T, c *websocket.Conn) {
	t.Helper()
	if err := c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

func (m liveNPCMatch) waitClosed(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, ok := m.hub.GetRoom(m.match); !ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("empty room never closed")
		}
		time.Sleep(time.Millisecond)
	}
}

// O mestre troca de conexão com um comando da antiga preso no banco.
// A nova conexão também sai antes da conclusão desse comando.
func (m liveNPCMatch) dropReplacement(t *testing.T) *game.Room {
	t.Helper()
	c := m.reconnect(t)
	room, ok := m.hub.GetRoom(m.match)
	if !ok {
		t.Fatal("missing room before disconnect")
	}
	closeMaster(t, c)
	for deadline := time.Now().Add(5 * time.Second); room.ClientCount() != 0; {
		if time.Now().After(deadline) {
			t.Fatal("replacement did not leave the room")
		}
		time.Sleep(time.Millisecond)
	}
	return room
}

func (m liveNPCMatch) returnToEmptyRoom(t *testing.T) *websocket.Conn {
	t.Helper()
	room := m.dropReplacement(t)
	c := m.connect(t)
	state := m.readWithoutNPC(t, c)
	if state.Clock == nil || state.Clock.Running {
		t.Fatal("master's departure did not pause the clock on reconnect")
	}
	if active, ok := m.hub.GetRoom(m.match); !ok || active != room {
		t.Error("new room published while previous command was still running")
	}
	return c
}

func (m liveNPCMatch) reconnect(t *testing.T) *websocket.Conn {
	t.Helper()
	c := m.connect(t)
	m.readWithoutNPC(t, c)
	return c
}

func (m liveNPCMatch) readWithoutNPC(t *testing.T, c *websocket.Conn) game.MatchFullStatePayload {
	t.Helper()
	var state game.MatchFullStatePayload
	readWS(t, c, game.MsgTypeMatchFullState, &state)
	if _, ok := state.Vitals[m.npc]; ok {
		t.Fatal("NPC already in session")
	}
	return state
}

func (m liveNPCMatch) check(t *testing.T, ended, enrolled bool) {
	t.Helper()
	var dead *time.Time
	var hp, links, removals int
	var finished bool
	err := m.pool.QueryRow(t.Context(), `
		SELECT dead_at, health_curr_pts,
			(SELECT game_end_at IS NOT NULL FROM matches WHERE uuid=$1),
			(SELECT count(*) FROM match_participants WHERE match_uuid=$1 AND character_sheet_uuid=$2),
			(SELECT count(*) FROM status_effect_events WHERE match_uuid=$1 AND character_sheet_uuid=$2
			    AND change='removed' AND snapshot->>'kind'='dead')
		FROM character_sheets WHERE uuid=$2`, m.match, m.npc).Scan(&dead, &hp, &finished, &links, &removals)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ended=%t links=%d hp=%d removed=%d dead_at=%v", finished, links, hp, removals, dead)
	wantLinks := 0
	if enrolled {
		wantLinks = 1
	}
	if finished != ended || links != wantLinks || hp != 3 || removals != 1 {
		t.Errorf("want ended=%t, enrolled=%t, 3 HP, 1 removal", ended, enrolled)
	}
	if ended && enrolled {
		if dead != nil {
			t.Errorf("revived NPC dead_at=%v, want NULL", dead)
		}
	} else if dead == nil || !dead.Equal(m.deadAt) {
		t.Errorf("dead_at=%v, want end of A: %v", dead, m.deadAt)
	}
}

func (m liveNPCMatch) hold(t *testing.T, statement string, args ...any) pgx.Tx {
	t.Helper()
	tx, err := m.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(t.Context(), statement, args...); err != nil {
		t.Fatal(err)
	}
	return tx
}

func (m liveNPCMatch) waitBlocked(t *testing.T, tx pgx.Tx, query string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		var blocked bool
		err := m.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity
			WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)) AND query LIKE $2)`, int(tx.Conn().PgConn().PID()), "%"+query+"%").Scan(&blocked)
		if err != nil {
			t.Fatalf("waiting for %q: %v", query, err)
		}
		if blocked {
			t.Logf("blocked: %s", query)
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (m liveNPCMatch) checkPiece(t *testing.T, present bool) {
	t.Helper()
	board, err := pgmatchboard.NewRepository(m.pool).Get(t.Context(), m.match)
	if err != nil || board == nil {
		t.Fatalf("board %v, error %v", board, err)
	}
	actions, err := pgmasteraction.NewRepository(m.pool).ListByMatch(t.Context(), m.match)
	if err != nil {
		t.Fatal(err)
	}
	if present {
		if len(board.Pieces) != 1 || board.Pieces[0].CharacterID != m.npc.String() ||
			len(actions) != 1 || actions[0].Kind != masteraction.KindPlacePiece {
			t.Errorf("expected a saved piece and its action before match end, got %v and %v", board.Pieces, actions)
		}
	} else if len(board.Pieces) != 0 || len(actions) != 0 {
		t.Errorf("unexpected piece or master action: %v %v", board.Pieces, actions)
	}
}

// Cancela só a consulta da sala que a transação deste teste reteve.
func (m liveNPCMatch) cancelBlocked(t *testing.T, tx pgx.Tx, query string) {
	t.Helper()
	var canceled bool
	err := m.pool.QueryRow(t.Context(), `SELECT pg_cancel_backend(pid) FROM pg_stat_activity
        WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)) AND query LIKE $2`,
		int(tx.Conn().PgConn().PID()), "%"+query+"%").Scan(&canceled)
	if err != nil || !canceled {
		t.Fatalf("cancel %q: canceled=%t err=%v", query, canceled, err)
	}
}

func (m liveNPCMatch) add(t *testing.T, c *websocket.Conn, piece bool) bool {
	t.Helper()
	if piece {
		return m.send(t, c, "enqueue_master_action", game.MasterActionPayload{
			TargetIDs: []uuid.UUID{m.npc},
			Move:      &game.MovePayload{Position: [3]int{2, 2, 0}},
		})
	}
	return m.send(t, c, "add_npc", game.AddNPCPayload{CharacterSheetUUID: m.npc})
}

func (m liveNPCMatch) end(t *testing.T, c *websocket.Conn) bool {
	t.Helper()
	return m.send(t, c, "end_match", map[string]any{"storyAt": "2000-01-03T22:00:00"})
}

func (m liveNPCMatch) expectAdded(t *testing.T, c *websocket.Conn) {
	t.Helper()
	var ack game.NPCAddedPayload
	readWS(t, c, game.MsgTypeNPCAdded, &ack)
	var v game.CharacterVitalsUpdatedPayload
	readWS(t, c, game.MsgTypeCharacterVitalsUpdated, &v)
	if ack.CharacterID != m.npc || v.CharacterID != m.npc || v.Vitals.HP == nil || v.Vitals.HP.Current != 3 {
		t.Fatalf("unexpected NPC: %+v %+v", ack, v)
	}
	readWS(t, c, game.MsgTypeBarsUpdated, nil)
}

func (m liveNPCMatch) expectEnded(t *testing.T, c *websocket.Conn, enrolled bool) {
	t.Helper()
	var end game.MatchEndedPayload
	readWS(t, c, game.MsgTypeMatchEnded, &end)
	if end.MatchID != m.match {
		t.Fatalf("ended %s instead of %s", end.MatchID, m.match)
	}
	if _, _, err := c.ReadMessage(); !websocket.IsCloseError(err, 4002) {
		t.Fatalf("close: %v", err)
	}
	m.check(t, true, enrolled)
}

func (m liveNPCMatch) playClock(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	m.send(t, c, "play_clock", struct{}{})
	var changed game.ClockChangedPayload
	readWS(t, c, game.MsgTypeClockChanged, &changed)
	if !changed.Clock.Running || changed.Clock.StoryAt == nil {
		t.Fatal("clock did not start")
	}
	return *changed.Clock.StoryAt
}

func (m liveNPCMatch) checkPause(t *testing.T, reason string, seconds int) {
	t.Helper()
	var stopped bool
	var count, elapsed int
	var got string
	err := m.pool.QueryRow(t.Context(), `
		SELECT running_since IS NULL, count(*), min(payload->>'reason'), min((payload->>'elapsedSeconds')::int)
		FROM match_clocks JOIN match_events USING(match_uuid)
		WHERE match_uuid=$1 AND kind='clockRealTime'
		GROUP BY running_since`, m.match).Scan(&stopped, &count, &got, &elapsed)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("clock stopped=%t, count=%d reason=%s elapsed=%d", stopped, count, got, elapsed)
	if !stopped || count != 1 || got != reason || elapsed != seconds {
		t.Errorf("want only %s pause, %d seconds", reason, seconds)
	}
}

func TestLiveNPCAndMatchEnd(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	const (
		rowLock    = "SELECT uuid FROM matches WHERE uuid = $1 FOR NO KEY UPDATE"
		update     = "UPDATE matches SET game_end_at"
		rosterLock = "LOCK TABLE match_participants IN SHARE MODE"
		insert     = "INSERT INTO match_participants"
		eventLock  = "LOCK TABLE status_effect_events IN ACCESS EXCLUSIVE MODE"
		read       = "FROM status_effect_events"
	)
	for _, tc := range []struct {
		name                                        string
		endFirst, sequential, piece, empty, running bool
	}{
		{name: "end first", endFirst: true},
		{name: "add first"},
		{name: "sequential", sequential: true},
		{name: "end before placement", endFirst: true, piece: true},
		{name: "placement before end", piece: true},
		{name: "end first across empty room", endFirst: true, empty: true},
		{name: "insert first across empty room", empty: true},
		{name: "end across empty room with clock running", endFirst: true, empty: true, running: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			m := reviveAndRemoveNPC(t, pool)
			c := m.reconnect(t)
			room, ok := m.hub.GetRoom(m.match)
			if !ok {
				t.Fatal("room missing after reopen")
			}
			reconnect := m.reconnect
			if tc.empty {
				reconnect = m.returnToEmptyRoom
			}
			if tc.endFirst {
				// O fim já copiou as marcas de morte. A trava da linha
				// ainda permite a chave estrangeira de match_participants.
				row := m.hold(t, rowLock, m.match)
				if tc.running {
					// O round livre não contou. O mínimo é o instante
					// atual, e a gravação do fim leva mais cinco segundos.
					minimum := m.playClock(t, c)
					m.send(t, c, "end_match", map[string]any{"storyAt": minimum})
				} else {
					m.end(t, c)
				}
				m.waitBlocked(t, row, update)
				if tc.running {
					m.advance(5 * time.Second)
				}
				c = reconnect(t)
				if !m.add(t, c, tc.piece) {
					readWS(t, c, game.MsgTypeNPCAdded, nil)
					t.Error("NPC accepted after the end had taken its snapshot")
				}
				m.check(t, false, false)
				if err := row.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
			} else {
				// Ao esvaziar, segure o INSERT para que outra sala, se
				// criada, nasça sem o NPC. Com a mesa ocupada, retenha a
				// leitura da remoção depois que o vínculo já existe.
				lock, query := eventLock, read
				if tc.empty {
					lock, query = rosterLock, insert
				}
				pending := m.hold(t, lock)
				m.add(t, c, tc.piece)
				m.waitBlocked(t, pending, query)
				c = reconnect(t)
				row := m.hold(t, rowLock, m.match)
				if !tc.sequential && !m.end(t, c) {
					m.waitBlocked(t, row, update)
					t.Error("match end took its snapshot during enrollment")
				}
				if err := pending.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
				m.expectAdded(t, c)
				if tc.sequential {
					m.end(t, c)
				}
				m.waitBlocked(t, row, update)
				m.check(t, false, true)
				if tc.piece {
					m.checkPiece(t, true)
				}
				if err := row.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			m.expectEnded(t, c, !tc.endFirst)
			if !room.GetSession().IsEnded() {
				t.Error("end persisted but the live session refused it")
			}
			if tc.running {
				m.checkPause(t, "end", 0)
			}
			if tc.piece {
				m.checkPiece(t, !tc.endFirst)
			}
		})
	}

	t.Run("failed end releases waiting enrollment", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		m := reviveAndRemoveNPC(t, pool)
		c := m.reconnect(t)
		m.playClock(t, c)
		row := m.hold(t, rowLock, m.match)
		m.end(t, c)
		m.waitBlocked(t, row, update)
		m.advance(5 * time.Second)
		c = m.returnToEmptyRoom(t)
		if !m.add(t, c, false) {
			t.Error("enrollment did not wait for end result")
		}
		m.cancelBlocked(t, row, update)
		var paused game.ClockChangedPayload
		readWS(t, c, game.MsgTypeClockChanged, &paused)
		if paused.Clock.Running || paused.Change.Reason != "masterLeft" || paused.Change.ElapsedSeconds != 5 {
			t.Fatalf("pause after failed end: %+v", paused)
		}
		m.expectAdded(t, c)
		m.checkPause(t, "masterLeft", 5)
		if err := row.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		m.check(t, false, true)
		m.end(t, c)
		m.expectEnded(t, c, true)
		m.checkPause(t, "masterLeft", 5)
	})

	t.Run("failed end releases empty room", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		m := reviveAndRemoveNPC(t, pool)
		c := m.reconnect(t)
		m.playClock(t, c)
		row := m.hold(t, rowLock, m.match)
		m.end(t, c)
		m.waitBlocked(t, row, update)
		m.advance(5 * time.Second)
		m.dropReplacement(t)
		m.cancelBlocked(t, row, update)
		m.waitClosed(t)
		if err := row.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		m.check(t, false, false)
		m.checkPause(t, "masterLeft", 5)
		c = m.reconnect(t)
		m.add(t, c, false)
		m.expectAdded(t, c)
		m.end(t, c)
		m.expectEnded(t, c, true)
		m.checkPause(t, "masterLeft", 5)
	})

	t.Run("hub can stop with end pending in empty room", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		m := reviveAndRemoveNPC(t, pool)
		c := m.reconnect(t)
		row := m.hold(t, rowLock, m.match)
		m.end(t, c)
		m.waitBlocked(t, row, update)
		m.dropReplacement(t)
		m.hub.Stop()
		m.waitClosed(t)
		if err := row.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		// O Hub parou sem esperar o UPDATE. Termine a escrita da sala antes
		// de entregar o banco ao cenário seguinte.
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		for {
			var ended bool
			if err := pool.QueryRow(ctx, "SELECT game_end_at IS NOT NULL FROM matches WHERE uuid=$1", m.match).Scan(&ended); err != nil {
				t.Fatal(err)
			}
			if ended {
				break
			}
			time.Sleep(time.Millisecond)
		}
		m.check(t, true, false)
	})

	t.Run("accepted enrollment releases empty room", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		m := reviveAndRemoveNPC(t, pool)
		c := m.reconnect(t)
		roster := m.hold(t, rosterLock)
		m.add(t, c, false)
		m.waitBlocked(t, roster, insert)
		m.dropReplacement(t)
		if err := roster.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		m.waitClosed(t)
		m.check(t, false, true)
		c = m.connect(t)
		var state game.MatchFullStatePayload
		readWS(t, c, game.MsgTypeMatchFullState, &state)
		if v := state.Vitals[m.npc]; v.HP == nil || v.HP.Current != 3 {
			t.Fatalf("reopened without revived NPC: %+v", v)
		}
		m.end(t, c)
		m.expectEnded(t, c, true)
	})

	t.Run("failed removal read allows retry", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		m := reviveAndRemoveNPC(t, pool)
		c := m.reconnect(t)
		events := m.hold(t, eventLock)
		m.add(t, c, false)
		m.waitBlocked(t, events, read)
		m.cancelBlocked(t, events, read)
		var failure game.ErrorPayload
		readWS(t, c, game.MsgTypeError, &failure)
		if failure.Code != "game_error" {
			t.Fatalf("error reading status: %+v", failure)
		}
		if err := events.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		// O vínculo já foi gravado, mas o NPC ainda não entrou na sessão.
		m.check(t, false, true)
		m.add(t, c, false)
		m.expectAdded(t, c)
		m.end(t, c)
		m.expectEnded(t, c, true)
	})
}
