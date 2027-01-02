package game_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// O tick passou em +0,6 s. O comando chega em +1,1 s, antes do tick de +1,6 s.
type elapsedTable struct {
	*clockFixture
	room                     *game.Room
	other                    *websocket.Conn
	master, owner, bystander *collector
	hp                       int
}

func newElapsedTable(t *testing.T, opts ...combatOpt) *elapsedTable {
	t.Helper()
	cf := newClockFixture(t, false, time.Hour, append([]combatOpt{withBystander, withStatusEffectStore(&fakeStatusEffectStore{}), withRoomDeps(func(d *game.RoomDeps) {
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.ChainTestsUC = appmatch.NewChainTestsUC()
		d.SkillTestRepo = &fakeSkillTestStore{}
	})}, opts...)...)
	cf.setRollSource(faceSource(3))
	m, p, b, mc, pc, bc := cf.connectNoBoard(t)
	cf.masterConn, cf.playerConn = m, p
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = b.Close() })
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("no room")
	}
	hp, _ := cf.hpOf(t, cf.attackerID)
	return &elapsedTable{cf, room, b, mc, pc, bc, hp}
}

func (f *elapsedTable) bleed(t *testing.T) uuid.UUID {
	t.Helper()
	return f.bleedWithIntensity(t, 10)
}

func (f *elapsedTable) bleedWithIntensity(t *testing.T, intensity int) uuid.UUID {
	t.Helper()
	sendApplyStatus(t, f.masterConn, map[string]any{"characterIds": []uuid.UUID{f.attackerID}, "kind": "bleeding", "params": map[string]any{"intensity": intensity}})
	awaitStatusCount(t, "master", f.master, 1)
	return lastEffectID(t, f.master, f.attackerID, "bleeding")
}

func (f *elapsedTable) betweenTicks(t *testing.T) {
	t.Helper()
	n := f.owner.count(game.MsgTypeClockChanged)
	sendWS(t, f.masterConn, "play_clock", struct{}{})
	if got := awaitClockChanged(t, f.owner, n+1); got.Change.Kind != "play" || !got.Clock.Running {
		t.Fatalf("play not acknowledged: %+v", got)
	}
	f.now.advance(600 * time.Millisecond)
	f.room.ChargeRealTimeForTest()
	f.now.advance(500 * time.Millisecond)
}

func (f *elapsedTable) checkElapsed(t *testing.T, mark, lost int) {
	t.Helper()
	var got time.Time
	f.inRoomLock(t, func() { got = f.session.Clock().ChargedThrough() })
	hp, _ := f.hpOf(t, f.attackerID)
	if !got.Equal(clockStart.Add(time.Duration(mark)*time.Second)) || hp != f.hp-lost {
		t.Errorf("charged through %v, HP %d, want %ds, HP %d", got.Sub(clockStart), hp, mark, f.hp-lost)
	}
}

func TestE2E_ElapsedBeforePause(t *testing.T) {
	for _, tc := range []struct {
		action, reason string
		payload        map[string]any
	}{
		{"pause_clock", "manual", nil},
		{"leave", "masterLeft", nil},
		{"change_round_mode", "roundMode", map[string]any{"mode": "Race"}},
		{"adjust_clock", "awaitingMaster", map[string]any{"deltaSeconds": 1}},
		{"set_clock", "awaitingMaster", map[string]any{"storyAt": "2000-01-01T00:00:00"}},
		{"change_scene", "awaitingMaster", map[string]any{"category": "roleplay", "storyAt": "2000-01-01T00:00:02"}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			f := newElapsedTable(t)
			f.bleed(t)
			offset := 0
			if tc.action == "set_clock" {
				sendWS(t, f.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1})
				pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
				sendWS(t, f.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
				awaitClockChanged(t, f.owner, 1)
				offset = 1
			}
			f.betweenTicks(t)
			if tc.action == "leave" {
				_ = f.masterConn.Close()
			} else {
				sendWS(t, f.masterConn, tc.action, tc.payload)
			}
			for _, c := range []*collector{f.owner, f.bystander} {
				got := awaitClockChanged(t, c, 2+offset)
				if got.Clock.Running || got.Change.Reason != tc.reason || strOf(got.Clock.StoryAt) != clockStart.Add(time.Duration(1+offset)*time.Second).Format("2006-01-02T15:04:05") {
					t.Fatalf("pause = %+v (%+v)", got.Clock, got.Change)
				}
				if c.count(game.MsgTypeClockJumpPreview)+c.count(game.MsgTypeClockRewindQuestion) != 0 {
					t.Fatal("a player saw the master's decision")
				}
			}
			f.checkElapsed(t, 1+offset, 1+offset)
			if tc.action == "adjust_clock" || tc.action == "change_scene" {
				pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
				if pv.From != "2000-01-01T00:00:01" || len(pv.Characters) != 1 || pv.Characters[0].HPLost != 1 {
					t.Errorf("preview includes elapsed time: %+v", pv)
				}
			}
			if tc.action == "set_clock" {
				q := lastOf[game.ClockRewindQuestionPayload](t, f.master, game.MsgTypeClockRewindQuestion)
				if len(q.Characters) != 1 || q.Characters[0].HPRefund != 2 {
					t.Errorf("refund omitted elapsed time: %+v", q)
				}
			}
			writes := f.repo.chargeWrites()
			if len(writes) != 1+offset || len(writes[offset].Automatic.Charges) != 1 || writes[offset].Automatic.Charges[0].Cause != statustick.CauseRealTime || len(writes[offset].StatusBars) != 1 {
				t.Errorf("saved %d charges, want the real second with HP", len(writes))
			}
			f.now.advance(2 * time.Second)
			f.room.ChargeRealTimeForTest()
			f.checkElapsed(t, 1+offset, 1+offset)
			if got := hpChangesFor(t, f.owner, f.attackerID); len(got) != 1+offset || got[offset].HPChange != -1 {
				t.Errorf("owner HP changes %v", got)
			}
			if len(hpChangesFor(t, f.bystander, f.attackerID)) != 0 {
				t.Fatal("observer saw private HP")
			}
		})
	}
}

func TestE2E_ElapsedBeforeNewBleedingAfterPause(t *testing.T) {
	f := newElapsedTable(t)
	f.betweenTicks(t)
	sendWS(t, f.masterConn, "pause_clock", struct{}{})
	awaitClockChanged(t, f.owner, 2)
	f.checkElapsed(t, 1, 0)
	f.bleed(t)
	sendWS(t, f.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1})
	pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
	sendWS(t, f.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
	awaitClockChanged(t, f.owner, 3)
	f.checkElapsed(t, 2, 1)
}

func TestE2E_ElapsedBeforeStatusChange(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, total int
	}{{"apply", 0, 1}, {"remove", 1, 1}, {"edit", 1, 3}, {"roll", 0, 1}, {"conclude", 0, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newElapsedTable(t)
			var id uuid.UUID
			var batch stBatchMsg
			if tc.before > 0 {
				id = f.bleed(t)
			}
			if tc.name == "roll" || tc.name == "conclude" {
				req := skillRequest(999, f.attackerID)
				req["failure"] = map[string]any{"statuses": []map[string]any{{"kind": "bleeding", "params": map[string]any{"intensity": 10}}}}
				sendRequestSkillTest(t, f.masterConn, req)
				awaitSkillTestCount(t, "owner", f.owner, 1)
				batch = lastSkillTestUpdate(t, "owner", f.owner)
			}
			f.betweenTicks(t)
			switch tc.name {
			case "apply":
				f.bleed(t)
			case "remove":
				sendWS(t, f.masterConn, "remove_status_effect", map[string]any{"statusEffectId": id})
			case "edit":
				sendWS(t, f.masterConn, "edit_status_effect", map[string]any{"statusEffectId": id, "params": map[string]any{"intensity": 20}})
			case "roll":
				sendRollSkillTest(t, f.other, batch.Batch.Tests[0].ID)
				awaitSkillTestError(t, "bystander", f.bystander, "forbidden")
				f.checkElapsed(t, 0, 0)
				sendRollSkillTest(t, f.playerConn, batch.Batch.Tests[0].ID)
				awaitSkillTestCount(t, "owner", f.owner, 2)
			case "conclude":
				sendWS(t, f.masterConn, "conclude_skill_test_batch", map[string]any{"batchId": batch.Batch.ID, "rollMissing": false})
			}
			awaitStatusCount(t, "master", f.master, tc.before+1)
			f.now.advance(500 * time.Millisecond)
			f.room.ChargeRealTimeForTest()
			f.checkElapsed(t, 1, tc.before)
			f.now.advance(time.Second)
			f.room.ChargeRealTimeForTest()
			f.checkElapsed(t, 2, tc.total)
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			for _, c := range []*collector{f.master, f.owner} {
				lost := 0
				for _, v := range hpChangesFor(t, c, f.attackerID) {
					lost -= v.HPChange
				}
				if lost != tc.total {
					t.Errorf("HP lost on wire = %d, want %d", lost, tc.total)
				}
			}
			if len(hpChangesFor(t, f.bystander, f.attackerID)) != 0 {
				t.Fatal("observer saw private HP")
			}
		})
	}
}

// A reserva muda no mesmo segundo que a falha do lote ou o tratamento.
// A lista com a consequência só pode sair depois do que a causou.
func (f *elapsedTable) checkStatusOrder(t *testing.T, want ...game.MessageType) func() {
	t.Helper()
	chatBarrier(t, f.masterConn, f.master, f.owner)
	start := map[*collector]int{f.master: len(f.master.snapshotMessages()), f.owner: len(f.owner.snapshotMessages())}
	return func() {
		t.Helper()
		for _, c := range []*collector{f.master, f.owner} {
			var order []game.MessageType
			for _, m := range c.snapshotMessages()[start[c]:] {
				if !slices.Contains(want, m.Type) {
					continue
				}
				if m.Type == game.MsgTypeStatusEffectsUpdated {
					u := decodeStatusUpdate(t, m)
					if u.CharacterID != f.attackerID {
						continue
					}
					// Só a reserva mudou. A consequência ainda não apareceu.
					if len(u.StatusEffects) == 1 && u.StatusEffects[0].Kind == "bleeding" &&
						*u.StatusEffects[0].Params.Intensity == 11 {
						continue
					}
				}
				order = append(order, m.Type)
			}
			if !slices.Equal(order, want) {
				t.Errorf("master=%t: got %v, want %v", c == f.master, order, want)
			}
		}
	}
}

func TestE2E_ElapsedBatchBeforeFailureStatus(t *testing.T) {
	t.Run("reserve", func(t *testing.T) { testElapsedBatchOrder(t, false, false) })
	t.Run("recovery", func(t *testing.T) { testElapsedBatchOrder(t, true, false) })
	t.Run("damage", func(t *testing.T) { testElapsedBatchOrder(t, false, true) })
}

func testElapsedBatchOrder(t *testing.T, recovery, damage bool) {
	f := newElapsedTable(t)
	f.bleedWithIntensity(t, 11)
	req := skillRequest(999, f.attackerID)
	failure := map[string]any{"statuses": []map[string]any{{"kind": "prone"}}}
	req["failure"] = failure
	want := []game.MessageType{game.MsgTypeSkillTestBatchUpdated, game.MsgTypeStatusEffectsUpdated}
	lost := 1
	if damage {
		failure["damage"] = map[string]any{"value": 2, "defendable": false}
		want = []game.MessageType{game.MsgTypeSkillTestBatchUpdated, game.MsgTypeCharacterHpChanged, game.MsgTypeStatusEffectsUpdated}
		lost += 2
	}
	sendRequestSkillTest(t, f.masterConn, req)
	awaitSkillTestCount(t, "owner", f.owner, 1)
	batch := lastSkillTestUpdate(t, "owner", f.owner)
	if recovery {
		sendApplyStatus(t, f.masterConn, map[string]any{"characterIds": []uuid.UUID{f.attackerID}, "kind": "stunned", "params": map[string]any{"points": 1}})
		awaitStatusCount(t, "master", f.master, 2)
		want = append(want, game.MsgTypeAutomaticTests)
	}
	f.betweenTicks(t)
	check := f.checkStatusOrder(t, want...)
	sendRollSkillTest(t, f.playerConn, batch.Batch.Tests[0].ID)
	chatBarrier(t, f.playerConn, f.master, f.owner, f.bystander)
	check()
	f.checkElapsed(t, 1, lost)
	for _, c := range []*collector{f.master, f.owner} {
		lastEffectID(t, c, f.attackerID, "prone")
	}
}

func TestE2E_ElapsedBeforeTreatment(t *testing.T) {
	testElapsedTreatment(t, 10, false)
}

func TestE2E_ElapsedChainBeforeTreatmentStatus(t *testing.T) {
	testElapsedTreatment(t, 11, false)
}

func TestE2E_ElapsedTreatmentWithRecovery(t *testing.T) {
	testElapsedTreatment(t, 11, true)
}

func testElapsedTreatment(t *testing.T, intensity int, recovery bool) {
	verbs := []string{"open_next_action", "pull_action", "add_chain_test", "open_reaction", "close_turn", "attach_reaction"}
	if recovery {
		verbs = []string{"open_reaction", "close_turn"}
	}
	for _, verb := range verbs {
		t.Run(verb, func(t *testing.T) {
			f := newElapsedTable(t)
			effect := f.bleedWithIntensity(t, intensity)
			sender := f.masterConn
			var payload any = struct{}{}
			if verb == "open_next_action" || verb == "pull_action" {
				sendWS(t, f.playerConn, "enqueue_action", map[string]any{"actorId": f.attackerID, "tests": []map[string]any{{"skill": "Force", "against": effect}}})
				if !f.master.await(game.MsgTypeActionQueued, 2*time.Second) {
					t.Fatalf("action not enqueued: %v", errorCodes(t, f.owner))
				}
				if verb == "pull_action" {
					payload = game.PullActionPayload{ActionID: lastActionQueuedID(t, f.master)}
				}
			} else {
				f.openAttackTurn(t, f.masterConn, f.playerConn, f.master)
				awaitClockChanged(t, f.owner, 1)
				if !f.master.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
					t.Fatal("no opening resolution")
				}
				action := lastTurnOpened(t, f.master).ActionID
				reaction := lastResolutionUpdated(t, f.master).Targets[0].Reaction.ReactionID
				if verb == "open_reaction" || verb == "close_turn" {
					action = reaction
				}
				payload = map[string]any{"actionId": action, "subject": map[string]any{"skill": "Force"}, "position": 0, "against": effect}
				if verb == "attach_reaction" {
					sendWS(t, f.masterConn, "open_reaction", map[string]any{"reactionId": reaction})
					if !f.master.await(game.MsgTypeReactionOpened, 2*time.Second) {
						t.Fatal("reaction not open")
					}
					sender = f.playerConn
					payload = map[string]any{"actorId": f.victimID, "reactToId": action, "reactionKind": "dodge", "dodge": map[string]any{}, "tests": []map[string]any{{"skill": "Force", "against": effect}}}
				} else if verb != "add_chain_test" {
					sendWS(t, f.masterConn, "add_chain_test", payload)
					awaitChainCount(t, "master", f.master, 1)
					if verb == "open_reaction" {
						payload = map[string]any{"reactionId": reaction}
					} else {
						payload = game.CloseTurnPayload{Confirm: true}
					}
				}
			}
			want := []game.MessageType{game.MsgTypeActionChainUpdated, game.MsgTypeStatusEffectsUpdated}
			if recovery {
				sendApplyStatus(t, f.masterConn, map[string]any{"characterIds": []uuid.UUID{f.attackerID}, "kind": "stunned", "params": map[string]any{"points": 1}})
				awaitStatusCount(t, "master", f.master, 2)
				want = append(want, game.MsgTypeAutomaticTests)
			}
			chatBarrier(t, f.masterConn, f.master, f.owner)
			f.betweenTicks(t)
			switch verb {
			case "open_next_action", "pull_action":
				want = append([]game.MessageType{game.MsgTypeTurnOpened}, want...)
			case "open_reaction":
				want = append([]game.MessageType{game.MsgTypeReactionOpened}, want...)
			case "close_turn":
				want = append(want, game.MsgTypeTurnClosed)
			case "attach_reaction":
				want = append([]game.MessageType{game.MsgTypeReactionAttached}, want...)
			}
			check := f.checkStatusOrder(t, want...)
			retry := recovery && verb == "open_reaction"
			f.repo.setFail(retry)
			sendWS(t, sender, verb, payload)
			chatBarrier(t, sender, f.master, f.owner, f.bystander)
			if codes := errorCodes(t, f.master); len(codes) != 0 {
				t.Fatalf("treatment failed: %v", codes)
			}
			check()
			f.checkElapsed(t, 1, 1)
			if retry {
				if len(f.repo.chargeWrites()) != 0 {
					t.Fatal("failed save recorded a charge")
				}
				f.repo.setFail(false)
				sendWS(t, f.masterConn, "pause_clock", struct{}{})
				chatBarrier(t, f.masterConn, f.master, f.owner)
				w := f.repo.chargeWrites()
				if len(w) != 1 || len(w[0].Automatic.Charges) != 1 || len(w[0].Automatic.Tests) != 1 {
					t.Fatal("pause did not save the charge and recovery once")
				}
				check()
			}
			if intensity == 10 && f.master.count(game.MsgTypeStatusEffectsUpdated) != 2 {
				t.Fatal("treatment did not change bleeding")
			}
			f.room.ChargeRealTimeForTest()
			f.checkElapsed(t, 1, 1)
		})
	}
}

func TestE2E_ElapsedBeforeNPCEnters(t *testing.T) {
	id := uuid.New()
	store := &fakeStatusEffectStore{effects: map[uuid.UUID][]statuseffect.Effect{id: {{ID: uuid.New(), CharacterID: id, Kind: statuseffect.KindBleeding, Params: statuseffect.Params{Intensity: 10}}}}}
	f := newElapsedTable(t, withAddLiveNPC(&recordingAddLiveNPC{sheet: newCombatSheet(t)}), withStatusEffectStore(store))
	f.betweenTicks(t)
	sendAddNPC(t, f.masterConn, id)
	awaitStatusCount(t, "master", f.master, 1)
	f.room.ChargeRealTimeForTest()
	if hp, _ := f.hpOf(t, id); hp != f.hp {
		t.Errorf("HP at entry = %d, want %d", hp, f.hp)
	}
	f.now.advance(time.Second)
	f.room.ChargeRealTimeForTest()
	if hp, _ := f.hpOf(t, id); hp != f.hp-1 {
		t.Errorf("HP one second after entry = %d, want %d", hp, f.hp-1)
	}
}

func TestE2E_ElapsedBeforeMapPreview(t *testing.T) {
	cf, store := newMapClockFixture(t)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	hp, _ := cf.hpOf(t, cf.attackerID)
	sendWS(t, cf.masterConn, "play_clock", struct{}{})
	awaitClockChanged(t, pc, 1)
	cf.now.advance(1100 * time.Millisecond)
	cmd := map[string]any{"mapUuid": uuid.NewString(), "expectedRevision": 0, "storyAt": "2000-01-01T00:00:02"}
	sendWS(t, cf.masterConn, "change_map", cmd)
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if pv.From != "2000-01-01T00:00:01" || len(pv.Characters) != 1 || pv.Characters[0].HPLost != 1 {
		t.Errorf("map preview: %+v", pv)
	}
	if cur, _ := cf.hpOf(t, cf.attackerID); cur != hp-1 || len(store.written()) != 0 {
		t.Errorf("HP %d, want %d without changing the map", cur, hp-1)
	}
	cmd["confirmPreview"] = pv.PreviewID
	sendWS(t, cf.masterConn, "change_map", cmd)
	chatBarrier(t, cf.masterConn, mc)
	if cur, _ := cf.hpOf(t, cf.attackerID); cur != hp-2 || len(store.written()) != 1 {
		t.Errorf("HP %d, want %d after confirming the preview", cur, hp-2)
	}
}

func TestE2E_ElapsedAtDeathBoundary(t *testing.T) {
	f := newElapsedTable(t)
	f.bleed(t)
	_, minHP := f.hpOf(t, f.attackerID)
	f.betweenTicks(t)
	f.now.advance(time.Duration(f.hp-minHP) * time.Second)
	sendWS(t, f.masterConn, "pause_clock", struct{}{})
	for _, c := range []*collector{f.master, f.owner, f.bystander} {
		got := awaitClockChanged(t, c, 2)
		reason := "awaitingMaster"
		if c == f.master {
			reason = "dying"
		}
		if got.Change.Reason != reason || got.Clock.Running {
			t.Fatalf("expected %s, got %+v", reason, got)
		}
	}
	f.checkElapsed(t, f.hp-minHP, f.hp-minHP)
	w := lastOf[game.DyingWarningPayload](t, f.master, game.MsgTypeDyingWarning)
	if len(w.CharacterIDs) != 1 || w.CharacterIDs[0] != f.attackerID || f.owner.count(game.MsgTypeDyingWarning)+f.bystander.count(game.MsgTypeDyingWarning) != 0 {
		t.Fatal("invalid dying warning recipients")
	}
	f.betweenTicks(t)
	sendWS(t, f.masterConn, "pause_clock", struct{}{})
	if c := awaitClockChanged(t, f.master, 4); c.Change.Reason != "manual" {
		t.Errorf("unexpected second warning: %+v", c)
	}
	f.room.ChargeRealTimeForTest()
	f.checkElapsed(t, f.hp-minHP+1, f.hp-minHP+1)
	if !awaitStatusKind(f.owner, f.attackerID, statuseffect.KindDead) {
		t.Fatal("expected death after resuming")
	}
}

func TestE2E_ElapsedRetriesAfterFailedPause(t *testing.T) {
	f := newElapsedTable(t)
	f.bleed(t)
	f.betweenTicks(t)
	f.repo.setFail(true)
	sendWS(t, f.masterConn, "pause_clock", struct{}{})
	awaitClockChanged(t, f.owner, 2)
	f.checkElapsed(t, 1, 1)
	f.repo.setFail(false)
	sendWS(t, f.masterConn, "play_clock", struct{}{})
	awaitClockChanged(t, f.owner, 3)
	if w := f.repo.chargeWrites(); len(w) != 1 || len(w[0].Automatic.Charges) != 1 || len(w[0].StatusBars) != 1 {
		t.Fatal("resume lost the unpaid second")
	}
	f.room.ChargeRealTimeForTest()
	f.checkElapsed(t, 1, 1)
}

func TestE2E_ElapsedInvalidStatus(t *testing.T) {
	for _, tc := range []string{"apply", "edit", "remove", "unknown"} {
		t.Run(tc, func(t *testing.T) {
			f := newElapsedTable(t)
			id := f.bleed(t)
			f.betweenTicks(t)
			switch tc {
			case "edit":
				sendWS(t, f.masterConn, "edit_status_effect", map[string]any{"statusEffectId": id, "params": map[string]any{"intensity": -1}})
			case "remove":
				sendWS(t, f.masterConn, "remove_status_effect", map[string]any{"statusEffectId": id, "hp": 1})
			default:
				target, intensity := f.attackerID, -1
				if tc == "unknown" {
					target, intensity = uuid.New(), 10
				}
				sendApplyStatus(t, f.masterConn, map[string]any{"characterIds": []uuid.UUID{target}, "kind": "bleeding", "params": map[string]any{"intensity": intensity}})
			}
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			if codes := errorCodes(t, f.master); len(codes) != 1 {
				t.Fatalf("expected refusal, got %v", codes)
			}
			f.checkElapsed(t, 0, 0)
		})
	}
}

func TestE2E_ElapsedInvalidCommandsAndConcurrentTick(t *testing.T) {
	f := newElapsedTable(t)
	f.bleed(t)
	f.betweenTicks(t)
	sendWS(t, f.playerConn, "pause_clock", struct{}{})
	awaitClockError(t, f.owner, "forbidden")
	sendWS(t, f.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 0})
	awaitClockError(t, f.master, "invalid_payload")
	sendWS(t, f.masterConn, "remove_status_effect", map[string]any{"statusEffectId": uuid.New()})
	awaitClockError(t, f.master, "status_effect_not_found")
	f.checkElapsed(t, 0, 0)
	saved, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	f.repo.setOnSave(sync.OnceFunc(func() { close(saved); <-resume }))
	sendWS(t, f.masterConn, "pause_clock", struct{}{})
	select {
	case <-saved:
	case <-time.After(2 * time.Second):
		t.Fatal("pause did not try to save")
	}
	go func() { f.room.ChargeRealTimeForTest(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("tick blocked on pause I/O")
	}
	release()
	awaitClockChanged(t, f.owner, 2)
	f.checkElapsed(t, 1, 1)
	if len(f.repo.chargeWrites()) != 1 {
		t.Error("expected a single charge")
	}
}

func TestE2E_ElapsedMoveAtDeathBoundary(t *testing.T) {
	for _, tc := range []struct {
		name      string
		delta     int
		tickFirst bool
	}{
		{"tick then jump", 1, true}, {"jump", 1, false}, {"tick then rewind", -1, true}, {"rewind", -1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newElapsedTable(t)
			f.bleed(t)
			_, minHP := f.hpOf(t, f.attackerID)
			lastAlive := f.hp - minHP
			f.betweenTicks(t)
			f.now.advance(time.Duration(lastAlive) * time.Second)
			if tc.tickFirst {
				f.room.ChargeRealTimeForTest()
			}
			cmd := map[string]any{"deltaSeconds": tc.delta}
			sendWS(t, f.masterConn, "adjust_clock", cmd)
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			f.checkElapsed(t, lastAlive, lastAlive)
			if f.master.count(game.MsgTypeDyingWarning) != 1 {
				t.Fatal("lost the pause before death")
			}
			if tc.delta > 0 {
				pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
				if len(pv.Characters) != 1 || pv.Characters[0].HPLost != 1 || !pv.Characters[0].Dies {
					t.Fatalf("jump preview = %+v", pv)
				}
				cmd["confirmPreview"] = pv.PreviewID
			} else {
				q := lastOf[game.ClockRewindQuestionPayload](t, f.master, game.MsgTypeClockRewindQuestion)
				if len(q.Characters) != 1 || q.Characters[0].HPRefund != 1 {
					t.Fatalf("rewind = %+v", q)
				}
				cmd["refundHp"] = true
			}
			sendWS(t, f.masterConn, "adjust_clock", cmd)
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			f.checkElapsed(t, lastAlive+tc.delta, lastAlive+tc.delta)
		})
	}
}

// O primeiro aviso autoriza uma morte, e o segundo já venceu quando o tick chega.
func TestE2E_ElapsedConsecutiveDeaths(t *testing.T) {
	f := newElapsedTable(t)
	_, minHP := f.hpOf(t, f.attackerID)
	f.inRoomLock(t, func() {
		sheet, err := f.session.GetCharSheet(f.victimID)
		if err != nil {
			t.Fatal(err)
		}
		bar := sheet.GetAllStatusBar()[enum.Health]
		if err := bar.SetCurrent(bar.GetMin() + f.hp - minHP - 1); err != nil {
			t.Fatal(err)
		}
	})
	sendApplyStatus(t, f.masterConn, map[string]any{"characterIds": []uuid.UUID{f.attackerID, f.victimID}, "kind": "bleeding", "params": map[string]any{"intensity": 10}})
	awaitStatusCount(t, "master", f.master, 2)
	f.betweenTicks(t)
	first := f.hp - minHP
	f.now.advance(time.Duration(first-1) * time.Second)
	f.room.ChargeRealTimeForTest()
	f.checkElapsed(t, first-1, first-1)
	w := lastOf[game.DyingWarningPayload](t, f.master, game.MsgTypeDyingWarning)
	if len(w.CharacterIDs) != 1 || w.CharacterIDs[0] != f.victimID {
		t.Fatalf("first warning = %+v", w)
	}
	awaitClockChanged(t, f.owner, 2)
	f.betweenTicks(t)
	f.now.advance(time.Second)
	f.room.ChargeRealTimeForTest()
	chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
	f.checkElapsed(t, first, first)
	if f.master.count(game.MsgTypeDyingWarning) != 2 || f.owner.count(game.MsgTypeDyingWarning)+f.bystander.count(game.MsgTypeDyingWarning) != 0 {
		t.Fatal("expected a second warning for the master only")
	}
	w = lastOf[game.DyingWarningPayload](t, f.master, game.MsgTypeDyingWarning)
	if len(w.CharacterIDs) != 1 || w.CharacterIDs[0] != f.attackerID || lastClockChanged(t, f.master).Clock.Running {
		t.Fatalf("second warning = %+v", w)
	}
	f.inRoomLock(t, func() {
		if !f.session.IsDead(f.victimID) || f.session.IsDead(f.attackerID) {
			t.Error("only the previously announced death should have occurred")
		}
	})
}
