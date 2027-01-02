//go:build integration

package round_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func TestRoundTurnsAfterRoomEmpties(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name                              string
		closed                            int
		stay, free, switchToFree, pending bool
		next                              string
	}{
		{name: "one closed turn", closed: 1},
		{name: "two closed turns", closed: 2},
		{name: "same room", closed: 1, stay: true},
		{name: "free then race", closed: 1, free: true},
		{name: "counted round resumed in free", closed: 1, switchToFree: true},
		{name: "lose open turn and queue", closed: 1, pending: true},
		{name: "declare and close another turn", closed: 1, next: "close_turn"},
		{name: "close last turn with round", closed: 1, next: "open_next_action"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOpeningTable(t, pool, false)
			master, player, mode, round, start := f.startRound(t, tc.free)
			first := f.openFirstTurn(t, master, false)
			turns := []uuid.UUID{first.TurnID}
			closeRoundTurn(t, master)
			if tc.closed == 2 || tc.pending {
				queueForceTest(t, player, f.pc)
				command(t, master, "open_next_action", struct{}{})
				var opened game.TurnOpenedPayload
				readWS(t, master, game.MsgTypeTurnOpened, &opened)
				if tc.pending {
					queueForceTest(t, master, f.npc)
				} else {
					turns = append(turns, opened.TurnID)
					closeRoundTurn(t, master)
				}
			}
			closeMaster(t, player)
			if tc.switchToFree {
				mode = "Free"
				changeRoundMode(t, master, mode)
			}
			if !tc.stay {
				master = f.reopenRound(t, master, mode, tc.closed, 30, start)
			}
			if mode == "Free" {
				refuseEmptyQueue(t, master, service.ErrQueueEmpty.Error())
				changeRoundMode(t, master, "Race")
			}
			if tc.next != "" {
				turns = append(turns, f.openAfterReturn(t, master))
				if tc.next == "close_turn" {
					closeRoundTurn(t, master)
					master = f.reopenRound(t, master, "Race", 2, 30, start)
				}
			}

			command(t, master, "open_next_action", struct{}{})
			if tc.next == "open_next_action" {
				var closed game.TurnClosedPayload
				readWS(t, master, game.MsgTypeTurnClosed, &closed)
				if closed.TurnID != turns[1] {
					t.Fatalf("turno fechado = %s, esperava %s", closed.TurnID, turns[1])
				}
			}
			if !tc.free {
				var loss game.CharacterHpChangedPayload
				readWS(t, master, game.MsgTypeCharacterHpChanged, &loss)
				if loss.CharacterID != f.pc || loss.HP != 29 || loss.HPChange != -1 {
					t.Fatalf("Sangrando = %+v, esperava perda de 1", loss)
				}
			}
			readWS(t, master, game.MsgTypeRoundClosed, nil)
			end, hp, ticks := start, 30, 0
			if !tc.free {
				end, hp, ticks = start.Add(time.Second), 29, 1
				var event game.ClockChangedPayload
				readWS(t, master, game.MsgTypeClockChanged, &event)
				if event.Change.Kind != "round" || event.Change.DeltaSeconds != 1 || event.Clock.StoryAt == nil || *event.Clock.StoryAt != end.Format("2006-01-02T15:04:05") {
					t.Fatalf("relógio após o round = %+v", event)
				}
			}
			refuseEmptyQueue(t, master, appmatch.ErrRoundHasNoTurns.Error())
			master = f.reopenRound(t, master, "Race", 0, hp, end)
			refuseEmptyQueue(t, master, appmatch.ErrRoundHasNoTurns.Error())
			f.checkClosedRound(t, round, turns, start, end, hp, ticks)
		})
	}
}

func (f *openingTable) startRound(t *testing.T, free bool) (master, player *websocket.Conn, mode string, round uuid.UUID, start time.Time) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), "UPDATE character_sheets SET health_curr_pts=30 WHERE uuid=$1", f.pc); err != nil {
		t.Fatal(err)
	}
	f.seedTreatments(t, 1)
	master, player = f.lobby(t, f.master), f.lobby(t, f.player)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeMatchStarted, nil)
	mode = "Free"
	if !free {
		mode = "Race"
		changeRoundMode(t, master, mode)
	}
	err := f.pool.QueryRow(t.Context(), `SELECT r.uuid, c.story_at
				FROM rounds r JOIN scenes s ON r.scene_uuid=s.uuid
				JOIN match_clocks c ON c.match_uuid=s.match_uuid
				WHERE s.match_uuid=$1 AND r.finished_at IS NULL AND c.running_since IS NULL`, f.match).Scan(&round, &start)
	if err != nil {
		t.Fatal(err)
	}

	return master, player, mode, round, start
}

func queueForceTest(t *testing.T, sender *websocket.Conn, actor uuid.UUID) uuid.UUID {
	t.Helper()
	command(t, sender, "enqueue_action", game.ActionPayload{ActorID: actor,
		Tests: []game.ChainTestPayload{{Subject: game.SkillTestSubjectPayload{Skill: "Force"}}}})
	var queued game.ActionEnqueuedPayload
	readWS(t, sender, game.MsgTypeActionEnqueued, &queued)
	return queued.ActionID
}

func (f *openingTable) openAfterReturn(t *testing.T, master *websocket.Conn) uuid.UUID {
	t.Helper()
	queued := queueForceTest(t, master, f.npc)
	var before, after game.BarsUpdatedPayload
	readWS(t, master, game.MsgTypeBarsUpdated, &before)
	if before.RoundTurns != 1 || len(before.Order) != 1 || before.Order[0].ActorID != f.npc {
		t.Errorf("antes da abertura: turnos = %d, ordem = %+v", before.RoundTurns, before.Order)
	}
	command(t, master, "open_next_action", struct{}{})
	readWS(t, master, game.MsgTypeBarsUpdated, &after)
	var opened game.TurnOpenedPayload
	readWS(t, master, game.MsgTypeTurnOpened, &opened)
	if opened.ActionID != queued || after.RoundTurns != 2 || len(after.Order) != 0 {
		t.Errorf("após a abertura: ação = %s, turnos = %d, ordem = %+v", opened.ActionID, after.RoundTurns, after.Order)
	}
	return opened.TurnID
}

func changeRoundMode(t *testing.T, master *websocket.Conn, mode string) {
	t.Helper()
	command(t, master, "change_round_mode", game.ChangeRoundModePayload{Mode: mode})
	readWS(t, master, game.MsgTypeRoundModeChanged, nil)
}

func closeRoundTurn(t *testing.T, master *websocket.Conn) {
	t.Helper()
	command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
	readWS(t, master, game.MsgTypeTurnClosed, nil)
}

func refuseEmptyQueue(t *testing.T, master *websocket.Conn, want string) {
	t.Helper()
	command(t, master, "open_next_action", struct{}{})
	var err game.ErrorPayload
	readWS(t, master, game.MsgTypeError, &err)
	if err.Code != "game_error" || err.Message != want {
		t.Fatalf("recusa = %+v, esperava %q", err, want)
	}
}

func (f *openingTable) reopenRound(t *testing.T, master *websocket.Conn, mode string, turns, hp int, at time.Time) *websocket.Conn {
	t.Helper()
	closeMaster(t, master)
	liveNPCMatch{hub: f.hub, match: f.match}.waitClosed(t)
	master = f.connect(t, f.master)
	var full game.MatchFullStatePayload
	readWS(t, master, game.MsgTypeMatchFullState, &full)
	if full.Bars.RoundTurns != turns || full.RoundMode != mode {
		t.Errorf("retomada: %s, roundTurns = %d, esperava %s, %d", full.RoundMode, full.Bars.RoundTurns, mode, turns)
	}
	if full.OpenTurn != nil || len(full.Queue) != 0 || len(full.Bars.Order) != 0 {
		t.Fatal("a sala recuperou turno aberto ou fila pendente")
	}
	if full.Clock == nil || full.Clock.Running || full.Clock.StoryAt == nil || *full.Clock.StoryAt != at.Format("2006-01-02T15:04:05") ||
		full.Vitals[f.pc].HP == nil || full.Vitals[f.pc].HP.Current != hp {
		t.Fatalf("retomada: relógio = %+v, Vida = %+v, esperava %v e %d", full.Clock, full.Vitals[f.pc].HP, at, hp)
	}
	return master
}

func (f *openingTable) checkClosedRound(t *testing.T, round uuid.UUID, turns []uuid.UUID, start, end time.Time, hp, ticks int) {
	t.Helper()
	var rounds, successors, total, expected, charges, valid, current int
	var story, through time.Time
	var counted bool
	err := f.pool.QueryRow(t.Context(), `SELECT
	    (SELECT count(*) FROM rounds),
	    (SELECT count(*) FROM rounds WHERE uuid<>r.uuid AND scene_uuid=r.scene_uuid AND finished_at IS NULL AND NOT counted),
	    (SELECT count(*) FROM turns),
	    (SELECT count(*) FROM turns WHERE round_uuid=r.uuid AND uuid=ANY($3)),
	    (SELECT count(*) FROM status_ticks),
	    (SELECT count(*) FROM status_ticks WHERE round_uuid=r.uuid AND cause='round' AND story_from=$4 AND story_to=$5),
	    s.health_curr_pts, c.story_at, c.charged_through, r.counted
	    FROM rounds r, character_sheets s, match_clocks c
	    WHERE r.uuid=$1 AND r.finished_at IS NOT NULL AND r.drained AND s.uuid=$2 AND c.match_uuid=$6`,
		round, f.pc, turns, start, end, f.match).Scan(&rounds, &successors, &total, &expected, &charges, &valid, &current, &story, &through, &counted)
	if err != nil {
		t.Fatal(err)
	}
	if rounds != 2 || successors != 1 || total != len(turns) || expected != len(turns) {
		t.Errorf("rounds = %d, sucessores = %d, turnos = %d, do round = %d, esperava %d turnos", rounds, successors, total, expected, len(turns))
	}
	if charges != ticks || valid != ticks || current != hp || !story.Equal(end) || !through.Equal(end) || counted != (ticks == 1) {
		t.Errorf("cobranças = %d, do round = %d, Vida = %d, relógio = %v, cobrado até = %v, contado = %v", charges, valid, current, story, through, counted)
	}
}
