package game_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

type pendingObservationSave struct {
	ctx   context.Context
	rows  []skilltest.Observation
	reply chan error
}

type blockedObservationStore struct {
	fakeSkillTestStore
	saves chan pendingObservationSave
	stop  chan struct{}
}

func (s *blockedObservationStore) SaveObservations(ctx context.Context, rows []skilltest.Observation) error {
	call := pendingObservationSave{ctx, rows, make(chan error, 1)}
	select {
	case s.saves <- call:
	case <-s.stop:
		return context.Canceled
	}
	select {
	case err := <-call.reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stop:
		return context.Canceled
	}
}

func (s *blockedObservationStore) next(t *testing.T) pendingObservationSave {
	t.Helper()
	select {
	case call := <-s.saves:
		return call
	case <-time.After(2 * time.Second):
		t.Fatal("missing observation save")
		return pendingObservationSave{}
	}
}

// A sala já tem uma tentativa entre turnos, como depois de um empurrão.
func observationTable(t *testing.T, visible bool, opts ...combatOpt) (*hiddenTable, *blockedObservationStore, skilltest.Observation) {
	t.Helper()
	store := &blockedObservationStore{saves: make(chan pendingObservationSave), stop: make(chan struct{})}
	f := newStatusFixture(t, append(opts, withStatusEffectStore(&fakeStatusEffectStore{}), withRoomDeps(func(d *game.RoomDeps) { d.SkillTestRepo = store }))...)
	t.Cleanup(func() { close(store.stop) })
	f.seedStatusBoard(t, statusNPCInSight)
	f.setRollSource(faceSource(3))
	o, _, err := f.session.Hide(f.attackerID, uuid.Nil, uuid.Nil, true, func(_, _ uuid.UUID) (matchsession.PerceptionTarget, bool) {
		return matchsession.PerceptionTarget{CanSee: true}, true
	})
	if err != nil {
		t.Fatal(err)
	}
	if visible {
		o.Grants = map[uuid.UUID]time.Time{f.bystanderUUID: o.At}
		f.session.RememberObservation(o)
	}
	m, p, b, mc, pc, bc := f.connectTable(t)
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = b.Close() })
	return &hiddenTable{f, m, p, b, mc, pc, bc}, store, o
}

func checkObservationSight(t *testing.T, h *hiddenTable, visible bool) {
	t.Helper()
	conn, c, board, full := h.f.reconnectSight(t, h.blind, h.f.bystanderUUID)
	h.blind, h.bc = conn, c
	if hasPiece(board.Pieces, attackerPieceID) != visible || (len(full.StatusEffects[h.f.attackerID]) != 0) != visible || len(full.Observations) != 0 {
		t.Fatalf("bystander on reconnect: pieces %v, effects %v, reports %v, want visible=%t without private reports", board.Pieces, full.StatusEffects, full.Observations, visible)
	}
}

func checkOwnerAttempt(t *testing.T, full game.MatchFullStatePayload, id uuid.UUID, total int) {
	t.Helper()
	if len(full.Observations) != 1 || full.Observations[0].ID != id {
		t.Fatalf("missing owner attempt %s: %+v", id, full.Observations)
	}
	roll, ok := full.Observations[0].Stealth.(map[string]any)
	if !ok || roll["total"] != float64(total) || full.Observations[0].Visibility != nil || full.Observations[0].Readings != nil {
		t.Fatalf("owner projection: %+v, want private roll of %d", full.Observations, total)
	}
}

func checkLiveGrantChange(t *testing.T, h *hiddenTable, visible, failed bool) {
	t.Helper()
	moved := len(piecesMovedOf(t, h.bc, attackerPieceID))
	removed := countOf(pieceRemovedIDs(t, h.bc), attackerPieceID)
	switch {
	case failed:
		if moved+removed != 0 {
			t.Fatal("failed grant changed the board")
		}
	case visible:
		if moved != 1 || removed != 0 {
			t.Fatal("wrong live grant after reconnect")
		}
		assertKinds(t, "new reader", lastStatusUpdateFor(t, h.bc, h.f.attackerID).StatusEffects, "hidden")
	default:
		if removed != 1 || moved != 0 {
			t.Fatal("wrong live removal after reconnect")
		}
	}
}

func TestObservationSaveKeepsRoomAvailable(t *testing.T) {
	for _, tc := range []struct {
		name          string
		command       game.MessageType
		visible, fail bool
	}{
		{"grant", game.MsgTypeSetPerceptionViewers, false, false},
		{"rejected grant", game.MsgTypeSetPerceptionViewers, false, true},
		{"revoke", game.MsgTypeSetPerceptionViewers, true, false},
		{"rejected revocation", game.MsgTypeSetPerceptionViewers, true, true},
		{"edit", game.MsgTypeEditStealth, true, false},
		{"rejected edit", game.MsgTypeEditStealth, false, true},
		{"search", game.MsgTypeRequestSearch, false, false},
		{"rejected search", game.MsgTypeRequestSearch, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, store, old := observationTable(t, tc.visible)
			payload := map[string]any{"attemptId": old.ID}
			switch tc.command {
			case game.MsgTypeSetPerceptionViewers:
				mode := "public"
				if tc.visible {
					mode = "owner"
				}
				payload["visibility"] = map[string]any{"mode": mode}
			case game.MsgTypeEditStealth:
				payload["modifier"] = 3
				payload["bias"] = -1
			case game.MsgTypeRequestSearch:
				payload = map[string]any{"characterId": h.f.bystanderID, "sense": "Hearing"}
			}
			// Quem chega durante a gravação vê a versão anterior. A revogação
			// deve tirar a peça inclusive da tela de quem nem estava na captura.
			if tc.visible {
				_ = h.blind.Close()
				if !h.mc.await(game.MsgTypePlayerLeft, 2*time.Second) {
					t.Fatal("bystander did not leave")
				}
			}
			sendWS(t, h.master, string(tc.command), payload)
			call := store.next(t)
			if tc.visible {
				checkObservationSight(t, h, true)
			}
			chatBarrier(t, h.player, h.mc, h.pc, h.bc)
			if !tc.visible {
				checkObservationSight(t, h, false)
			}
			if h.mc.count(game.MsgTypePerceptionUpdated) != 0 || h.pc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatal("published a report before persistence")
			}
			if _, ok := call.ctx.Deadline(); !ok {
				t.Fatal("unbounded observation save")
			}
			if len(call.rows) != 1 || call.rows[0].MatchID != h.f.matchUUID {
				t.Fatalf("wrong pending write: %+v", call.rows)
			}
			row := call.rows[0]
			if tc.command == game.MsgTypeRequestSearch {
				if row.Kind != "search" || row.ActorID != h.f.bystanderID || len(row.Readings) != 1 || row.Readings[0].TargetID != old.ActorID {
					t.Fatalf("search: %+v", row)
				}
			} else if row.ID != old.ID || row.EffectID != old.EffectID || row.ActorID != old.ActorID {
				t.Fatalf("wrong attempt: %+v", row)
			}
			if tc.command == game.MsgTypeSetPerceptionViewers && (row.Everyone == tc.visible || len(row.Grants) != 0) {
				t.Fatalf("wrong audience written: %+v", row)
			}
			if tc.command == game.MsgTypeEditStealth && (row.Stealth.Outcome.Total != 9 || len(row.Grants) != len(old.Grants)) {
				t.Fatalf("wrong edit written: %+v", row)
			}
			wantTotal := 6
			if tc.command == game.MsgTypeEditStealth {
				conn, c, _, full := h.f.reconnectSight(t, h.player, h.f.playerUUID)
				h.player, h.pc = conn, c
				checkOwnerAttempt(t, full, old.ID, wantTotal)
			}
			visible := tc.visible
			if tc.fail {
				call.reply <- errors.New("falha de gravação")
				awaitSkillTestError(t, "master", h.mc, "game_error")
			} else {
				call.reply <- nil
				if tc.command == game.MsgTypeSetPerceptionViewers {
					visible = !visible
				}
				if tc.command == game.MsgTypeEditStealth {
					wantTotal += 3
				}
			}
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if tc.fail {
				if h.mc.count(game.MsgTypePerceptionUpdated) != 0 {
					t.Fatal("reported a failed write")
				}
			} else {
				got := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
				if got.ID != row.ID || got.Kind != row.Kind || h.mc.count(game.MsgTypePerceptionUpdated) != 1 || h.mc.count(game.MsgTypeError) != 0 {
					t.Fatalf("confirmation: %+v", got)
				}
			}
			if tc.command == game.MsgTypeSetPerceptionViewers {
				checkLiveGrantChange(t, h, visible, tc.fail)
			}
			ownerReports := 0
			if tc.command == game.MsgTypeEditStealth && !tc.fail {
				ownerReports = 1
			}
			if h.bc.count(game.MsgTypePerceptionUpdated) != 0 || h.pc.count(game.MsgTypePerceptionUpdated) != ownerReports {
				t.Fatal("wrong recipients of the private report")
			}
			checkObservationSight(t, h, visible)
			owner := reconnectMatchFullState(t, h.f, h.player, h.f.playerUUID)
			checkOwnerAttempt(t, owner, old.ID, wantTotal)
		})
	}
}

func startGrantAndReplaceMaster(t *testing.T, h *hiddenTable, store *blockedObservationStore, id uuid.UUID) pendingObservationSave {
	t.Helper()
	sendWS(t, h.master, "set_perception_viewers", map[string]any{"attemptId": id, "visibility": map[string]any{"mode": "public"}})
	call := store.next(t)
	next := connectWS(t, h.f.server.URL, h.f.masterUUID, h.f.matchUUID)
	t.Cleanup(func() { _ = next.Close() })
	h.master, h.mc = next, collectFrom(next)
	full, _ := fullStateFrom(t, "new master tab", h.mc)
	if len(full.Observations) != 1 || full.Observations[0].ID != id || full.Observations[0].Visibility == nil || full.Observations[0].Visibility.Mode != "players" || len(full.Observations[0].Visibility.PlayerIDs) != 0 {
		t.Fatalf("new tab received an uncommitted grant: %+v", full.Observations)
	}
	return call
}

func TestObservationSaveBeforeMapChangeOnAnotherTab(t *testing.T) {
	maps := &liveMapStore{snapshots: map[uuid.UUID]*matchboard.Board{}}
	h, store, old := observationTable(t, false, withRoomDeps(func(d *game.RoomDeps) { d.MapDestination, d.MapWriter = maps, maps }))
	maps.boards = h.f.boards
	origin := lastMapFullState(t, h.bc).MapUUID
	call := startGrantAndReplaceMaster(t, h, store, old.ID)
	dest := uuid.NewString()
	from := len(h.bc.snapshotMessages())
	sendWS(t, h.master, "change_map", map[string]any{"mapUuid": dest, "expectedRevision": 0})
	room, _ := h.f.hub.GetRoom(h.f.matchUUID)
	room.WaitForMapChangeForTest(t)
	chatBarrier(t, h.player, h.pc, h.mc, h.bc)
	call.reply <- nil
	chatBarrier(t, h.master, h.mc, h.bc)
	grant := firstIndexAfter(h.bc, game.MsgTypePieceMoved, from)
	changed := firstIndexAfter(h.bc, game.MsgTypeMapFullState, from)
	board := lastMapFullState(t, h.bc)
	if grant < 0 || changed <= grant || board.MapUUID != dest || board.MapRevision != 1 || hasPiece(board.Pieces, attackerPieceID) || firstIndexAfter(h.bc, game.MsgTypePieceMoved, changed+1) >= 0 {
		t.Fatalf("grant and map change out of order: %v, map %+v", messageTypes(h.bc.snapshotMessages()), board)
	}
	if got := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated); got.ID != old.ID || got.Visibility == nil || got.Visibility.Mode != "public" {
		t.Fatalf("wrong confirmation: %+v", got)
	}
	sendWS(t, h.master, "change_map", map[string]any{"mapUuid": origin, "expectedRevision": 1})
	chatBarrier(t, h.master, h.mc, h.bc)
	if got := lastMapFullState(t, h.bc); got.MapUUID != origin || got.MapRevision != 2 || !hasPiece(got.Pieces, attackerPieceID) {
		t.Fatal("return lost the grant")
	}
}

type pushStarted chan struct{}

func (p pushStarted) RollDie(enum.DieSides) int {
	select {
	case p <- struct{}{}:
	default:
	}
	return 3
}

func TestObservationSaveCannotOverwritePushOnAnotherTab(t *testing.T) {
	h, store, old := observationTable(t, false)
	call := startGrantAndReplaceMaster(t, h, store, old.ID)
	rolled := make(pushStarted, 1)
	h.f.inRoomLock(t, func() { h.f.setRollSource(rolled) })
	sendWS(t, h.master, "enqueue_master_action", map[string]any{
		"targetIds": []uuid.UUID{old.ActorID}, "move": map[string]any{"forced": true, "position": [3]int{15, 4}},
	})
	select {
	case <-rolled:
	case <-time.After(2 * time.Second):
		t.Fatal("the push could not renew the attempt")
	}
	// A rolagem já tomou r.mu. A próxima leitura vê o empurrão inteiro.
	checkObservationSight(t, h, false)
	call.reply <- nil
	pushed := store.next(t)
	if len(pushed.rows) != 1 || pushed.rows[0].ID == old.ID || pushed.rows[0].EffectID != old.EffectID || pushed.rows[0].Everyone || len(pushed.rows[0].Grants) != 0 {
		t.Fatalf("lost or rewrote the push: %+v", pushed.rows)
	}
	pushed.reply <- nil
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	if len(piecesMovedOf(t, h.bc, attackerPieceID)) != 0 || h.mc.count(game.MsgTypePerceptionUpdated) != 1 || lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated).ID != pushed.rows[0].ID {
		t.Fatal("stale grant after push")
	}
	checkObservationSight(t, h, false)
	full := reconnectMatchFullState(t, h.f, h.player, h.f.playerUUID)
	checkOwnerAttempt(t, full, pushed.rows[0].ID, 6)
}

func TestObservationCommandsWaitForTurnClose(t *testing.T) {
	h, _, _ := observationTable(t, false)
	intent := attemptPayload(h.f.npcID)
	intent["stealth"] = true
	sendWS(t, h.master, "enqueue_action", intent)
	turn := h.openNext(t)
	initial := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
	sendWS(t, h.master, "edit_stealth", map[string]any{"attemptId": initial.ID, "modifier": 5})
	sendWS(t, h.master, "set_perception_viewers", map[string]any{"attemptId": initial.ID, "visibility": map[string]any{"mode": "public"}})
	sendWS(t, h.master, "request_search", map[string]any{"characterId": h.f.bystanderID, "sense": "Hearing"})
	chatBarrier(t, h.master, h.mc, h.bc)
	checkObservationSight(t, h, false)
	if !hasPiece(lastMapFullState(t, h.bc).Pieces, statusNPCPieceID) {
		t.Fatal("in-turn grant missing at reconnect")
	}
	closeTurnAndWait(t, h.master, h.mc)
	h.f.awaitPersistedTurn(t, turn)
	rows := lastClose(t, h.f).Observations
	if len(rows) != 2 || rows[0].ID != initial.ID || rows[0].ActionID != initial.ActionID || rows[0].TurnID != turn || !rows[0].Everyone ||
		rows[0].Stealth.Outcome.Total != initial.Stealth.Outcome.Total+5 || rows[1].Kind != "search" || rows[1].TurnID != turn || rows[1].ActorID != h.f.bystanderID {
		t.Fatalf("wrong observations in turn close: %+v", rows)
	}
}
