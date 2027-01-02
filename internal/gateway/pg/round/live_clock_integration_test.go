//go:build integration

package round_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pgstatustick "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statustick"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

type clockTable struct {
	*openingTable
	masterConn, playerConn *websocket.Conn
	room                   *game.Room
	elapsed                atomic.Int64
	story                  time.Time
	hp                     int
	resume                 func()
}

// O comando já ligou o tempo real e ainda não copiou o relógio para o Save.
func playBeforeSnapshot(t *testing.T, pool *pgxpool.Pool, bleeding bool) *clockTable {
	t.Helper()
	f := &clockTable{}
	var ready <-chan struct{}
	start := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	f.openingTable = newOpeningTable(t, pool, false, func(d *game.RoomDeps) {
		d.Now = func() time.Time { return start.Add(time.Duration(f.elapsed.Load())) }
		ready, f.resume = d.PauseFirstClockSnapshot()
	})
	if bleeding {
		f.prepareBars(t)
	}
	f.masterConn, f.playerConn = f.lobby(t, f.master), f.lobby(t, f.player)
	command(t, f.masterConn, "start_match", struct{}{})
	readWS(t, f.masterConn, game.MsgTypeMatchStarted, nil)
	var ok bool
	f.room, ok = f.hub.GetRoom(f.match)
	if !ok {
		t.Fatal("missing room")
	}
	m := liveNPCMatch{hub: f.hub, match: f.match}
	t.Cleanup(func() {
		m.hub.Stop()
		m.waitClosed(t)
	})
	if err := pool.QueryRow(t.Context(), `SELECT story_at, health_curr_pts FROM match_clocks
		JOIN character_sheets ON character_sheets.uuid=$2 WHERE match_uuid=$1`, f.match, f.npc).Scan(&f.story, &f.hp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.resume)
	command(t, f.masterConn, "play_clock", struct{}{})
	waitClock(t, "play_clock", ready)
	return f
}

func waitClock(t *testing.T, step string, ready <-chan struct{}) {
	t.Helper()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", step)
	}
}

// O tick cobra em memória e espera antes da própria gravação.
func (f *clockTable) holdTick(t *testing.T) func() {
	t.Helper()
	charged, release := f.room.PauseTickAfterCharge()
	done := make(chan struct{})
	finish := func() {
		release()
		waitClock(t, "tick write", done)
	}
	t.Cleanup(func() {
		f.resume()
		finish()
	})
	f.elapsed.Store(int64(time.Second))
	go func() {
		defer close(done)
		f.room.ChargeRealTimeForTest()
	}()
	waitClock(t, "in-memory charge", charged)
	return finish
}

// Um segundo de Sangrando 10 custa um ponto de Vida.
func (f *clockTable) checkClockTick(t *testing.T, seconds, hp, entries int, running bool) {
	t.Helper()
	var mark, story time.Time
	var gotHP int
	var playing bool
	err := f.pool.QueryRow(t.Context(), `SELECT charged_through, story_at,
		running_since IS NOT NULL, health_curr_pts FROM match_clocks
		JOIN character_sheets ON character_sheets.uuid=$2 WHERE match_uuid=$1`, f.match, f.npc).
		Scan(&mark, &story, &playing, &gotHP)
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := pgstatustick.NewRepository(f.pool).ListForMatch(t.Context(), f.match)
	if err != nil {
		t.Fatal(err)
	}
	at := f.story.Add(time.Duration(seconds) * time.Second)
	if !mark.Equal(at) || !story.Equal(at) || playing != running || gotHP != hp || len(ticks) != entries {
		t.Fatalf("story=%v mark=%v running=%t HP=%d ticks=%d, want %v/%v/%t/%d/%d",
			story, mark, playing, gotHP, len(ticks), at, at, running, hp, entries)
	}
	if entries == 1 {
		c := ticks[0]
		if c.Cause != statustick.CauseRealTime || !c.From.Equal(f.story) || !c.To.Equal(at) ||
			len(c.Characters) != 1 || c.Characters[0].CharacterID != f.npc ||
			len(c.Characters[0].Losses) != 1 || c.Characters[0].Losses[0].HP != 1 || !c.Characters[0].Losses[0].At.Equal(at) {
			t.Fatalf("unexpected real-time charge: %+v", c)
		}
	}
}

func TestLiveClockFirstSave(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	t.Run("before snapshot", func(t *testing.T) {
		f := playBeforeSnapshot(t, pool, true)
		f.holdTick(t)
		f.resume()
		readWS(t, f.playerConn, game.MsgTypeClockChanged, nil)
		f.checkClockTick(t, 1, 19, 1, true)

		// Outra sala reabre do banco antes da segunda gravação.
		f.serve(t)
		var state game.MatchFullStatePayload
		readWS(t, f.connect(t, f.master), game.MsgTypeMatchFullState, &state)
		h := state.Vitals[f.npc].HP
		if state.Clock == nil || state.Clock.Running || state.Clock.StoryAt == nil ||
			*state.Clock.StoryAt != f.story.Add(time.Second).Format("2006-01-02T15:04:05") || h == nil || h.Current != 19 {
			t.Fatalf("after restart: clock=%+v HP=%+v", state.Clock, h)
		}
		f.checkClockTick(t, 1, 19, 1, false)
	})

	t.Run("after snapshot", func(t *testing.T) {
		f := playBeforeSnapshot(t, pool, true)
		m := liveNPCMatch{pool: pool}
		tx := m.hold(t, `SELECT FROM match_clocks WHERE match_uuid=$1 FOR UPDATE`, f.match)
		f.resume()
		m.waitBlocked(t, tx, "INSERT INTO match_clocks")
		finish := f.holdTick(t)
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
		readWS(t, f.playerConn, game.MsgTypeClockChanged, nil)
		f.checkClockTick(t, 0, 20, 0, true)
		finish()
		f.checkClockTick(t, 1, 19, 1, true)
	})

	t.Run("rollback", func(t *testing.T) {
		f := playBeforeSnapshot(t, pool, true)
		unblock := f.rejectWrite(t, `ALTER TABLE match_clocks ADD CONSTRAINT hold_play CHECK (running_since IS NULL)`,
			`ALTER TABLE match_clocks DROP CONSTRAINT hold_play`)
		finish := f.holdTick(t)
		f.resume()
		readWS(t, f.playerConn, game.MsgTypeClockChanged, nil)
		f.checkClockTick(t, 0, 20, 0, false)
		unblock()
		finish()
		f.checkClockTick(t, 1, 19, 1, true)
	})

	t.Run("master left", func(t *testing.T) {
		f := playBeforeSnapshot(t, pool, true)
		f.resume()
		readWS(t, f.playerConn, game.MsgTypeClockChanged, nil)
		finish := f.holdTick(t)
		closeMaster(t, f.masterConn)
		var changed game.ClockChangedPayload
		readWS(t, f.playerConn, game.MsgTypeClockChanged, &changed)
		if changed.Change.Reason != "masterLeft" {
			t.Fatalf("unexpected pause: %+v", changed)
		}
		m := liveNPCMatch{pool: pool, match: f.match}
		m.checkPause(t, "masterLeft", 1)
		f.checkClockTick(t, 1, 19, 1, false)
		finish()
		f.checkClockTick(t, 1, 19, 1, false)
	})

	t.Run("empty second", func(t *testing.T) {
		f := playBeforeSnapshot(t, pool, false)
		f.holdTick(t)
		f.resume()
		readWS(t, f.playerConn, game.MsgTypeClockChanged, nil)
		f.checkClockTick(t, 1, f.hp, 0, true)
	})
}
