package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
)

// O tick só volta a anunciar depois que os três sockets receberam o comando
// que entrou durante a espera. O chat delimita o fim dos envios diretos.
func TestE2E_DyingPauseAfterPersist(t *testing.T) {
	const (
		stay      = "still paused"
		resume    = "resumed"
		manual    = "paused manually after resuming"
		nextDeath = "another character dying"
		sameDeath = "same character and second again"
	)
	for _, tc := range []struct {
		name              string
		changes, warnings int
	}{
		{stay, 2, 1},
		{resume, 2, 0},
		{manual, 3, 0},
		{nextDeath, 3, 1},
		{sameDeath, 4, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newElapsedTable(t)
			f.bleed(t)
			_, minHP := f.hpOf(t, f.attackerID)
			lastAlive := f.hp - minHP // Sangrando 10 tira 1 por segundo.
			who, stop := f.attackerID, lastAlive
			if tc.name == nextDeath {
				f.inRoomLock(t, func() { f.bleedOn(t, f.victimID, 10) })
				hp, min := f.hpOf(t, f.victimID)
				who, stop = f.victimID, hp-min
				if stop <= lastAlive {
					t.Fatal("second sheet must survive longer")
				}
			}

			clients := []*collector{f.master, f.owner, f.bystander}
			command := func(verb string, payload any, n int, kind string) {
				t.Helper()
				sendWS(t, f.masterConn, verb, payload)
				for _, c := range clients {
					if p := awaitClockChanged(t, c, n); p.Change.Kind != kind {
						t.Fatalf("%s: unexpected change %+v", verb, p)
					}
				}
			}
			command("play_clock", struct{}{}, 1, "play")
			f.now.advance(time.Duration(lastAlive+1) * time.Second)
			f.room.SetAfterTickPersistForTest(func() {
				f.checkElapsed(t, lastAlive, lastAlive)
				events := f.repo.eventsOf(matchevent.KindClockRealTime)
				if len(events) != 1 || payloadMap(t, events[0])["reason"] != "dying" {
					t.Fatal("dying pause not persisted before delivery")
				}
				if tc.name == stay {
					return
				}
				command("play_clock", struct{}{}, 2, "play")
				switch tc.name {
				case manual:
					command("pause_clock", struct{}{}, 3, "pause")
				case nextDeath:
					f.now.advance(time.Duration(stop-lastAlive+1) * time.Second)
					command("pause_clock", struct{}{}, 3, "pause")
				case sameDeath:
					// Recuar sem devolver Vida retira a autorização de morte.
					command("adjust_clock", map[string]any{"deltaSeconds": -1, "refundHp": false}, 3, "adjust")
					f.now.advance(2 * time.Second)
					command("pause_clock", struct{}{}, 4, "pause")
				}
			})
			f.room.ChargeRealTimeForTest()
			chatBarrier(t, f.masterConn, clients...)

			wantHP, delta := minHP, -lastAlive
			if tc.name == nextDeath {
				// O segundo autorizado já levou a primeira ficha à morte.
				// A Vida nova substitui a variação anterior durante a espera.
				wantHP, delta = minHP-1, -1
			}
			for _, c := range clients {
				p := lastClockChanged(t, c)
				if n := c.count(game.MsgTypeClockChanged); n != tc.changes {
					t.Errorf("got %d clock changes, want %d, last %+v", n, tc.changes, p)
				}
				if tc.warnings == 1 {
					reason := "awaitingMaster"
					if c == f.master {
						reason = "dying"
					}
					at := clockStart.Add(time.Duration(stop) * time.Second).Format("2006-01-02T15:04:05")
					if p.Change.Reason != reason || p.Clock.Running || strOf(p.Clock.StoryAt) != at || strOf(p.Change.To) != at {
						t.Errorf("expected %s at %s, got %+v", reason, at, p)
					}
				}
				hp := hpChangesFor(t, c, f.attackerID)
				if c == f.bystander {
					if len(hp) != 0 {
						t.Error("bystander saw private HP")
					}
				} else if len(hp) != 1 || hp[0].HP != wantHP || hp[0].HPChange != delta {
					t.Errorf("expected one change of %d to %d HP, got %+v", delta, wantHP, hp)
				}
			}
			if n := f.master.count(game.MsgTypeDyingWarning); n != tc.warnings {
				t.Errorf("master got %d warnings, want %d", n, tc.warnings)
			} else if n == 1 {
				w := lastOf[game.DyingWarningPayload](t, f.master, game.MsgTypeDyingWarning)
				at := clockStart.Add(time.Duration(stop+1) * time.Second).Format("2006-01-02T15:04:05")
				if len(w.CharacterIDs) != 1 || w.CharacterIDs[0] != who || w.At != at {
					t.Errorf("expected warning for %s at %s, got %+v", who, at, w)
				}
			}
			if f.owner.count(game.MsgTypeDyingWarning)+f.bystander.count(game.MsgTypeDyingWarning) != 0 {
				t.Error("player saw the private warning")
			}
		})
	}
}
