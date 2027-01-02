//go:build integration

package round_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pgstatustick "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statustick"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// O recuo chegou ao banco, mas a sala perdeu a confirmação do commit.
// A próxima gravação recebe as mesmas linhas com os mesmos identificadores.
type lostRefundAck struct{ appmatch.IClockRepository }

func (r lostRefundAck) Save(ctx context.Context, match uuid.UUID, snap clock.Snapshot, ev *appmatch.ClockEvent, w appmatch.RoundCloseWrites) error {
	err := r.IClockRepository.Save(ctx, match, snap, ev, w)
	if err == nil && ev != nil && len(w.Automatic.Refunded) > 0 {
		return errors.New("confirmação perdida")
	}
	return err
}

// O Sangrando 10 tira 1 de Vida por segundo. Devolver a segunda metade
// mantém a cobrança original marcada e uma única cópia dos segundos 1 a 5.
func (f *openingTable) checkRewind(t *testing.T, start time.Time, at, mark, hp, count int) {
	t.Helper()
	var story, charged time.Time
	var current int
	err := f.pool.QueryRow(t.Context(), `SELECT story_at, charged_through, health_curr_pts
		FROM match_clocks JOIN character_sheets ON character_sheets.uuid=$2 WHERE match_uuid=$1`,
		f.match, f.npc).Scan(&story, &charged, &current)
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := pgstatustick.NewRepository(f.pool).ListForMatch(t.Context(), f.match)
	if err != nil {
		t.Fatal(err)
	}
	if story.Sub(start) != time.Duration(at)*time.Second || charged.Sub(start) != time.Duration(mark)*time.Second || current != hp || len(ticks) != count {
		t.Errorf("story=%v mark=%v HP=%d ticks=%d, want %ds/%ds/%d/%d", story.Sub(start), charged.Sub(start), current, len(ticks), at, mark, hp, count)
	}
	active := map[time.Duration]int{}
	refunded := 0
	for _, tick := range ticks {
		if tick.RefundedAt != nil {
			refunded++
			if !tick.From.Equal(start) || !tick.To.Equal(start.Add(10*time.Second)) {
				t.Fatalf("wrong refunded charge: %+v", tick)
			}
			continue
		}
		if len(tick.Characters) != 1 || tick.Characters[0].CharacterID != f.npc {
			t.Fatalf("wrong charged characters: %+v", tick)
		}
		for _, loss := range tick.Characters[0].Losses {
			active[loss.At.Sub(start)] += loss.HP
		}
	}
	if (count > 1 && refunded != 1) || (count == 1 && refunded != 0) {
		t.Fatalf("unexpected refunds: %+v", ticks)
	}
	if len(active) != mark {
		t.Fatalf("active losses per second: %v, want %d entries", active, mark)
	}
	for i := 1; i <= mark; i++ {
		if active[time.Duration(i)*time.Second] != 1 {
			t.Fatalf("active losses per second: %v, want 1 through %d", active, mark)
		}
	}
}

func jumpWithLoss(t *testing.T, master *websocket.Conn, seconds int) {
	t.Helper()
	payload := map[string]any{"deltaSeconds": seconds}
	command(t, master, "adjust_clock", payload)
	var preview game.ClockJumpPreviewPayload
	readWS(t, master, game.MsgTypeClockJumpPreview, &preview)
	if len(preview.Characters) != 1 || preview.Characters[0].HPLost != seconds {
		t.Fatalf("jump by %ds: %+v", seconds, preview)
	}
	payload["confirmPreview"] = preview.PreviewID
	command(t, master, "adjust_clock", payload)
	var changed game.ClockChangedPayload
	for changed.Change.Kind != "adjust" {
		readWS(t, master, game.MsgTypeClockChanged, &changed)
	}
}

func TestLiveRewindRecovery(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, path := range []string{
		"apply_status_effect", "request_skill_test", "second failure", "no batch writer", "lost confirmation",
		"adjust_clock", "change_scene", "change_map", "round", "closing round",
		"close_turn", "open turn", "end_match", "no refund",
	} {
		t.Run(path, func(t *testing.T) {
			var ready <-chan struct{}
			var resume func()
			f := newOpeningTable(t, pool, path == "change_map", func(d *game.RoomDeps) {
				switch path {
				case "closing round":
					ready, resume = d.PauseFirstTurnWrite()
				case "no batch writer":
					d.SkillTestRepo = nil
				case "lost confirmation":
					d.ClockRepo = lostRefundAck{d.ClockRepo}
				}
			})
			if resume != nil {
				defer resume()
			}
			f.prepareBars(t)
			if _, err := pool.Exec(t.Context(), `UPDATE character_sheets SET health_curr_pts=53 WHERE uuid=$1`, f.npc); err != nil {
				t.Fatal(err)
			}
			master, player := f.lobby(t, f.master), f.lobby(t, f.player)
			command(t, master, "start_match", struct{}{})
			readWS(t, master, game.MsgTypeMatchStarted, nil)
			var start time.Time
			if err := pool.QueryRow(t.Context(), `SELECT story_at FROM match_clocks WHERE match_uuid=$1`, f.match).Scan(&start); err != nil {
				t.Fatal(err)
			}
			var id uuid.UUID
			if path == "round" || path == "closing round" {
				command(t, master, "change_round_mode", map[string]string{"mode": "Race"})
				readWS(t, master, game.MsgTypeRoundModeChanged, nil)
			}
			switch path {
			case "round":
				f.openFirstTurn(t, master, false)
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
			case "open turn", "closing round":
				id = f.requestRoll(t, master)
				f.openFirstTurn(t, master, false)
			}
			jumpWithLoss(t, master, 10)
			f.checkRewind(t, start, 10, 10, 43, 1)

			refund := path != "no refund"
			var release func()
			if refund && path != "lost confirmation" {
				release = f.rejectWrite(t, `ALTER TABLE match_clocks ADD CONSTRAINT hold_rewind CHECK (EXTRACT(SECOND FROM story_at) <> 5)`,
					`ALTER TABLE match_clocks DROP CONSTRAINT hold_rewind`)
			}
			command(t, master, "adjust_clock", map[string]any{"deltaSeconds": -5, "refundHp": refund})
			readWS(t, master, game.MsgTypeClockChanged, nil)
			if release != nil {
				f.checkRewind(t, start, 10, 10, 43, 1)
				if path == "second failure" {
					id = f.requestRoll(t, master)
					f.checkRewind(t, start, 10, 10, 43, 1)
				}
				release()
			} else if refund {
				f.checkRewind(t, start, 5, 5, 48, 2)
			}
			at, mark, hp, ticks := 5, 5, 48, 2
			to := start.Add(5 * time.Second).Format("2006-01-02T15:04:05")
			switch path {
			case "apply_status_effect", "second failure":
				command(t, master, "apply_status_effect", game.ApplyStatusEffectPayload{CharacterIDs: []uuid.UUID{f.npc}, Kind: "prone"})
				readWS(t, master, game.MsgTypeStatusEffectsUpdated, nil)
				var count int
				err := pool.QueryRow(t.Context(), `SELECT count(*) FROM character_status_effects WHERE character_sheet_uuid=$1 AND kind='prone'`, f.npc).Scan(&count)
				if err != nil || count != 1 {
					t.Fatalf("prone effects=%d err=%v", count, err)
				}
			case "request_skill_test", "no batch writer", "lost confirmation":
				id = f.requestRoll(t, master)
			case "adjust_clock", "open turn":
				if path == "open turn" {
					f.roll(t, master, player, id)
				}
				jumpWithLoss(t, master, 1)
				at, mark, hp, ticks = 6, 6, 47, 3
			case "change_scene":
				command(t, master, path, map[string]string{"category": "roleplay", "briefInitialDescription": "Chegada"})
				readWS(t, master, game.MsgTypeSceneChanged, nil)
			case "change_map":
				command(t, master, path, map[string]any{"mapUuid": pgtest.InsertTestMap(t, pool, f.campaign.String(), "Destino"), "expectedRevision": 0})
				readWS(t, master, game.MsgTypeMapFullState, nil)
			case "round", "closing round":
				command(t, master, "open_next_action", struct{}{})
				if path == "closing round" {
					// A marca já inclui o segundo 6. A cobrança dele ainda é do turno.
					waitClock(t, "turn close", ready)
					f.roll(t, master, player, id)
					f.checkRewind(t, start, 10, 10, 43, 1)
					f.checkRoll(t, id, false)
					resume()
				}
				readWS(t, master, game.MsgTypeRoundClosed, nil)
				at, mark, hp, ticks = 6, 6, 47, 3
			case "close_turn":
				f.openFirstTurn(t, master, false)
				command(t, master, path, game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
			case "end_match":
				command(t, master, path, map[string]string{"storyAt": to})
				readWS(t, master, game.MsgTypeMatchEnded, nil)
				f.checkRewind(t, start, 5, 5, 48, 2)
				f.checkRestart(t, uuid.Nil, true)
				return
			case "no refund":
				mark, hp, ticks = 10, 43, 1
			}
			f.checkRewind(t, start, at, mark, hp, ticks)
			if id != uuid.Nil {
				f.checkRoll(t, id, path == "closing round")
			}
			f.replayAfterRewind(t, start, at, hp, ticks, refund)
		})
	}
}

func (f *openingTable) replayAfterRewind(t *testing.T, start time.Time, at, hp, ticks int, refund bool) {
	t.Helper()
	f.hub.Stop()
	f.serve(t)
	master := f.connect(t, f.master)
	var state game.MatchFullStatePayload
	readWS(t, master, game.MsgTypeMatchFullState, &state)
	bar := state.Vitals[f.npc].HP
	if state.Clock == nil || state.Clock.StoryAt == nil || bar == nil {
		t.Fatal("missing clock or HP after restart")
	}
	if *state.Clock.StoryAt != start.Add(time.Duration(at)*time.Second).Format("2006-01-02T15:04:05") || bar.Current != hp {
		t.Fatalf("after restart: story=%s HP=%d", *state.Clock.StoryAt, bar.Current)
	}
	if refund {
		jumpWithLoss(t, master, 10-at)
		ticks++
	} else {
		command(t, master, "adjust_clock", map[string]any{"deltaSeconds": 5})
		readWS(t, master, game.MsgTypeClockChanged, nil)
	}
	f.checkRewind(t, start, 10, 10, 43, ticks)
}
