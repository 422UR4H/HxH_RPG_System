package game_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type pendingObservationSave struct {
	ctx   context.Context
	rows  []skilltest.Observation
	reply chan error
}

type blockedObservationStore struct {
	fakeSkillTestStore
	saves    chan pendingObservationSave
	stop     chan struct{}
	arrivals <-chan bool
	status   fakeStatusEffectStore
	current  skilltest.Observation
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
		if err == nil {
			s.mu.Lock()
			for _, o := range rows {
				if o.Kind == "stealth" {
					s.current = o.Clone()
				}
			}
			s.mu.Unlock()
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stop:
		return context.Canceled
	}
}

// A mesa tem um efeito só. A recarga recupera a última tentativa que
// chegou ao banco, inclusive se a gravação seguinte ainda estiver pendente.
func (s *blockedObservationStore) CurrentObservations(_ context.Context, matchID uuid.UUID) ([]skilltest.Observation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current.MatchID != matchID {
		return nil, errors.New("partida errada na recarga")
	}
	return []skilltest.Observation{s.current.Clone()}, nil
}

func (*blockedObservationStore) LoadOpen(context.Context, uuid.UUID) ([]skilltest.Batch, error) {
	return nil, nil
}

func (s *blockedObservationStore) masterArrival(t *testing.T) bool {
	t.Helper()
	select {
	case held := <-s.arrivals:
		return held
	case <-time.After(2 * time.Second):
		t.Fatal("master command did not reach the lock")
		return false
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
	f := newStatusFixture(t, append(opts, withStatusEffectStore(&store.status), withRoomDeps(func(d *game.RoomDeps) {
		d.SkillTestRepo = store
		store.arrivals = d.ObservePerceptionLockForTest()
	}))...)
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
	store.current = o.Clone()
	store.status.effects = map[uuid.UUID][]statuseffect.Effect{o.ActorID: f.session.StatusEffectsOf(o.ActorID)}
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

func startSaveAndReplaceMaster(t *testing.T, h *hiddenTable, store *blockedObservationStore, id uuid.UUID, edit bool) pendingObservationSave {
	t.Helper()
	if edit {
		sendWS(t, h.master, "edit_stealth", map[string]any{"attemptId": id, "modifier": 3})
	} else {
		sendWS(t, h.master, "set_perception_viewers", map[string]any{"attemptId": id, "visibility": map[string]any{"mode": "public"}})
	}
	store.masterArrival(t)
	call := store.next(t)
	replaceMasterDuringSave(t, h, id)
	return call
}

func replaceMasterDuringSave(t *testing.T, h *hiddenTable, id uuid.UUID) {
	t.Helper()
	next := connectWS(t, h.f.server.URL, h.f.masterUUID, h.f.matchUUID)
	t.Cleanup(func() { _ = next.Close() })
	h.master, h.mc = next, collectFrom(next)
	full, _ := fullStateFrom(t, "new master tab", h.mc)
	if len(full.Observations) != 1 || full.Observations[0].ID != id || full.Observations[0].Visibility == nil || full.Observations[0].Visibility.Mode != "players" || len(full.Observations[0].Visibility.PlayerIDs) != 0 {
		t.Fatalf("new tab received an uncommitted grant: %+v", full.Observations)
	}
}

func observationMapTable(t *testing.T) (*hiddenTable, *blockedObservationStore, skilltest.Observation) {
	t.Helper()
	maps := &liveMapStore{snapshots: map[uuid.UUID]*matchboard.Board{}}
	h, store, old := observationTable(t, false, withRoomDeps(func(d *game.RoomDeps) { d.MapDestination, d.MapWriter = maps, maps }))
	maps.boards = h.f.boards
	return h, store, old
}

// Espere a outra aba chegar à trava do mestre ou o jogador receber a recusa.
// Se houver regressão, só prossiga com a escrita já na fila de transitionMu.
func waitForObservationMapRequest(t *testing.T, h *hiddenTable, store *blockedObservationStore, master bool) {
	t.Helper()
	if master && store.masterArrival(t) {
		return
	}
	room, _ := h.f.hub.GetRoom(h.f.matchUUID)
	if !waitUntil(2*time.Second, func() bool {
		return room.MapChangeQueuedForTest() || (!master && h.pc.count(game.MsgTypeError) > 0)
	}) {
		t.Fatal("map change was neither queued nor refused")
	}
}

func TestObservationSearchKeepsRoomAvailableDuringMapRequest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		master bool
	}{
		{"another master tab", true},
		{"player", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, store, old := observationMapTable(t)
			origin := lastMapFullState(t, h.bc).MapUUID
			sendWS(t, h.master, "request_search", map[string]any{"characterId": h.f.bystanderID, "sense": "Hearing"})
			store.masterArrival(t)
			call := store.next(t)
			sender := h.player
			if tc.master {
				replaceMasterDuringSave(t, h, old.ID)
				sender = h.master
			}
			dest := uuid.NewString()
			sendWS(t, sender, "change_map", map[string]any{"mapUuid": dest, "expectedRevision": 0})
			waitForObservationMapRequest(t, h, store, tc.master)

			// Run precisa concluir o registro para voltar a distribuir o chat.
			checkObservationSight(t, h, false)
			chatBarrier(t, h.player, h.pc, h.mc, h.bc)
			board := lastMapFullState(t, h.bc)
			if board.MapUUID != origin || board.MapRevision != 0 || h.mc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatal("published the map or search before saving")
			}
			if !tc.master {
				if got := lastError(t, h.pc); got.Code != "forbidden" || got.SentType != game.MsgTypeChangeMap || got.Message != "Só o mestre pode fazer isso." {
					t.Fatalf("wrong player refusal: %+v", got)
				}
			}

			from := len(h.mc.snapshotMessages())
			call.reply <- nil
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			got := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
			if got.Kind != "search" || got.ActorID != h.f.bystanderID || len(got.Readings) != 1 || got.Readings[0].TargetID != old.ActorID ||
				h.bc.count(game.MsgTypePerceptionUpdated) != 0 || h.pc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatalf("wrong private search report: %+v", got)
			}
			board = lastMapFullState(t, h.bc)
			if tc.master {
				report := firstIndexAfter(h.mc, game.MsgTypePerceptionUpdated, from)
				changed := firstIndexAfter(h.mc, game.MsgTypeMapFullState, from)
				if report < 0 || changed <= report || board.MapUUID != dest || board.MapRevision != 1 {
					t.Fatalf("expected search before map change: %v, map %+v", messageTypes(h.mc.snapshotMessages()), board)
				}
			} else if board.MapUUID != origin || board.MapRevision != 0 {
				t.Fatal("player changed the map")
			}
		})
	}
}

func TestObservationSaveBeforeMapChangeOnAnotherTab(t *testing.T) {
	h, store, old := observationMapTable(t)
	origin := lastMapFullState(t, h.bc).MapUUID
	call := startSaveAndReplaceMaster(t, h, store, old.ID, false)
	dest := uuid.NewString()
	from := len(h.bc.snapshotMessages())
	sendWS(t, h.master, "change_map", map[string]any{"mapUuid": dest, "expectedRevision": 0})
	waitForObservationMapRequest(t, h, store, true)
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

func checkObservationRestart(t *testing.T, h *hiddenTable, store *blockedObservationStore, id uuid.UUID, visible bool, total int) {
	t.Helper()
	_ = h.master.Close()
	_ = h.player.Close()
	_ = h.blind.Close()
	f := h.f
	_, participants := f.newSheetsAndParticipants(t)
	roster := &matchNPCFixtureRepo{masterUUID: f.masterUUID, participants: participants}
	f.depsHook = func(d *game.RoomDeps) {
		d.InitSessionUC = appmatch.NewInitMatchSessionUC(roster, &fakeInitSheetLoader{t}, d.RoundRepo, nil, nil, nil).
			WithStatusEffects(&store.status).WithSkillTests(store)
	}
	f.restart(t)
	m, p, b, mc, pc, bc := f.connectTable(t)
	defer m.Close() //nolint:errcheck
	defer p.Close() //nolint:errcheck
	defer b.Close() //nolint:errcheck
	full, _ := fullStateFrom(t, "master after restart", mc)
	owner, _ := fullStateFrom(t, "owner after restart", pc)
	observer, _ := fullStateFrom(t, "observer after restart", bc)
	board := lastMapFullState(t, bc)
	if hasPiece(board.Pieces, attackerPieceID) != visible || (len(observer.StatusEffects[f.attackerID]) != 0) != visible || len(observer.Observations) != 0 {
		t.Fatalf("restart restored visibility inconsistent with confirmed commands: visible=%t, want %t", hasPiece(board.Pieces, attackerPieceID), visible)
	}
	if len(full.Observations) != 1 || full.Observations[0].ID != id || full.Observations[0].Visibility == nil || (full.Observations[0].Visibility.Mode == "public") != visible {
		t.Fatalf("wrong attempt on restart: %+v", full.Observations)
	}
	checkOwnerAttempt(t, owner, id, total)
}

// Só solte a gravação de A depois de a outra aba chegar à trava.
// Se entrou, espere que substitua ou remova A. Assim uma regressão
// reproduz a recarga errada sem depender do escalonamento.
func waitForAttemptConflict(t *testing.T, h *hiddenTable, store *blockedObservationStore, old uuid.UUID) {
	t.Helper()
	if store.masterArrival(t) {
		return
	}
	if !waitUntil(2*time.Second, func() bool {
		var changed bool
		h.f.inRoomLock(t, func() {
			_, err := h.f.session.StealthAttempt(old)
			changed = err != nil
		})
		return changed
	}) {
		t.Fatal("second command neither waited nor replaced the attempt")
	}
}

func TestObservationSaveBeforeRemovalOnAnotherTab(t *testing.T) {
	h, store, old := observationTable(t, false)
	call := startSaveAndReplaceMaster(t, h, store, old.ID, false)
	store.status.setFail(errors.New("falha ao gravar a remoção"))
	sendWS(t, h.master, "remove_status_effect", map[string]any{"statusEffectId": old.EffectID})
	waitForAttemptConflict(t, h, store, old.ID)
	chatBarrier(t, h.player, h.pc, h.mc, h.bc)
	call.reply <- nil
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	writes, attempts := store.status.snapshot()
	if attempts == 0 || len(writes) != 0 {
		t.Fatal("expected a failed removal")
	}
	confirmed := h.mc.count(game.MsgTypePerceptionUpdated) == 1
	checkObservationRestart(t, h, store, old.ID, confirmed, 6)
	if !confirmed || lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated).ID != old.ID {
		t.Fatal("missing grant before removal")
	}
}

func TestObservationSaveBeforePushOnAnotherTab(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		edit, accept, failPush bool
	}{
		{"grant and push", false, true, false},
		{"grant and failed push save", false, true, true},
		{"rejected grant and failed push save", false, false, true},
		{"edit and failed push save", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, store, old := observationTable(t, false)
			call := startSaveAndReplaceMaster(t, h, store, old.ID, tc.edit)
			sendWS(t, h.master, "enqueue_master_action", map[string]any{
				"targetIds": []uuid.UUID{old.ActorID}, "move": map[string]any{"forced": true, "position": [3]int{15, 4}},
			})
			waitForAttemptConflict(t, h, store, old.ID)
			checkObservationSight(t, h, false)
			chatBarrier(t, h.player, h.pc, h.mc, h.bc)
			if h.mc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatal("premature confirmation")
			}
			if tc.accept {
				call.reply <- nil
			} else {
				call.reply <- errors.New("falha da concessão")
			}
			pushed := store.next(t)
			if len(pushed.rows) != 1 || pushed.rows[0].ID == old.ID || pushed.rows[0].EffectID != old.EffectID || pushed.rows[0].Everyone || len(pushed.rows[0].Grants) != 0 {
				t.Fatalf("lost or rewrote the push: %+v", pushed.rows)
			}
			// Antes de devolver a gravação de B, o chat delimita tudo o que
			// a outra aba já recebeu ao concluir o comando de A.
			chatBarrier(t, h.player, h.pc, h.mc, h.bc)
			confirmed := h.mc.count(game.MsgTypePerceptionUpdated) == 1
			if confirmed {
				a := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
				mode := "public"
				if tc.edit {
					mode = "players"
				}
				if a.ID != old.ID || a.Visibility == nil || a.Visibility.Mode != mode {
					t.Fatalf("wrong confirmation before push save: %+v", a)
				}
			}
			if tc.failPush {
				pushed.reply <- errors.New("falha do empurrão")
				retry := store.next(t)
				if len(retry.rows) != 1 || retry.rows[0].ID != pushed.rows[0].ID {
					t.Fatalf("wrong push retry: %+v", retry.rows)
				}
				retry.reply <- errors.New("falha na repetição")
			} else {
				pushed.reply <- nil
			}
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			// Agora B já substituiu A. Repetir a concessão de A não pode
			// gravar nada nem mostrar a posição de B.
			sendWS(t, h.master, "set_perception_viewers", map[string]any{
				"attemptId": old.ID, "visibility": map[string]any{"mode": "public"},
			})
			awaitSkillTestError(t, "master", h.mc, "skill_test_invalid")
			moved := piecesMovedOf(t, h.bc, attackerPieceID)
			removed := countOf(pieceRemovedIDs(t, h.bc), attackerPieceID)
			if confirmed && !tc.edit {
				if len(moved) != 1 || moved[0].Slot.Col == nil || *moved[0].Slot.Col != 14 || removed != 1 {
					t.Fatalf("expected only the original slot, then removal: moved %+v, removed %d", moved, removed)
				}
			} else if len(moved)+removed != 0 {
				t.Fatal("showed an unconfirmed or private attempt")
			}
			reports := 1
			if confirmed {
				reports++
			}
			if h.mc.count(game.MsgTypePerceptionUpdated) != reports || h.bc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatal("wrong number of private reports")
			}
			checkObservationSight(t, h, false)
			full := reconnectMatchFullState(t, h.f, h.player, h.f.playerUUID)
			checkOwnerAttempt(t, full, pushed.rows[0].ID, 6)
			id, visible, total := pushed.rows[0].ID, false, 6
			if tc.failPush {
				id, visible = old.ID, confirmed && !tc.edit
				if confirmed && tc.edit {
					total = 9
				}
			}
			checkObservationRestart(t, h, store, id, visible, total)
			if confirmed != tc.accept || lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated).ID != pushed.rows[0].ID {
				t.Fatal("wrong confirmations across master tabs")
			}
		})
	}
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
