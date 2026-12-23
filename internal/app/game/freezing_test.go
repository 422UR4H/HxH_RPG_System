package game_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type coldDice struct{ rolls atomic.Int32 }

func (d *coldDice) RollDie(_ enum.DieSides) int {
	d.rolls.Add(1)
	return 1
}

func seedFreezing(f *combatFixture, p statuseffect.Params) {
	f.session.ReplaceStatusEffects(f.attackerID, []statuseffect.Effect{{
		ID: uuid.New(), CharacterID: f.attackerID, Kind: statuseffect.KindFreezing,
		Params: p, AppliedAt: clockStart, UpdatedAt: clockStart,
	}})
}

func checkColdTick(t *testing.T, w appmatch.RoundCloseWrites) {
	t.Helper()
	if len(w.Automatic.Charges) != 1 || w.Automatic.Charges[0].ID == uuid.Nil || len(w.StatusEffects) == 0 {
		t.Fatalf("expected a single charge with status changes, got %+v", w)
	}
	id := w.Automatic.Charges[0].ID
	for _, op := range w.StatusEffects {
		if op.Event == nil || op.Event.TickID == nil || *op.Event.TickID != id {
			t.Fatalf("%s without event for tick %s: %+v", op.Effect.Kind, id, op.Event)
		}
	}
	for _, ck := range w.Automatic.Tests {
		if ck.Origin.TickID != id {
			t.Fatalf("test %v without tick %s", ck, id)
		}
	}
}

func TestFreezingJumpRequiresConfirmationWithoutHPLoss(t *testing.T) {
	for verb, cmd := range map[string]map[string]any{
		"adjust_clock": {"deltaSeconds": 3600},
		"set_clock":    {"storyAt": "2000-01-01T01:00:00"},
		"change_scene": {"category": "roleplay", "briefInitialDescription": "Taverna", "storyAt": "2000-01-01T01:00:00"},
		"change_map":   {"mapUuid": uuid.NewString(), "expectedRevision": 0, "storyAt": "2000-01-01T01:00:00"},
	} {
		t.Run(verb, func(t *testing.T) {
			var cf *clockFixture
			var store *recordingMapStore
			if verb == "change_map" {
				cf, store = newMapClockFixture(t)
			} else {
				cf = newClockFixture(t, false, time.Hour)
			}
			dice := new(coldDice)
			cf.setRollSource(dice)
			seedFreezing(cf.combatFixture, statuseffect.Params{Intensity: 5, Cold: statuseffect.ColdState{Mode: "cold", Bar: 100}})
			mc, pc := cf.connectCollectors(t)
			hp, _ := cf.hpOf(t, cf.attackerID)
			sendWS(t, cf.masterConn, verb, cmd)
			pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
			if len(pv.Characters) != 1 || !pv.Characters[0].Dies || pv.Characters[0].HPLost != 0 || pv.Characters[0].HP != hp || pv.Characters[0].CharacterID != cf.attackerID {
				t.Fatalf("cold death preview = %+v, want death at unchanged HP %d", pv, hp)
			}
			rolls := dice.rolls.Load()
			if rolls == 0 || !cf.storyNow(t).Equal(clockStart) || pc.count(game.MsgTypeClockJumpPreview) != 0 || len(cf.repo.chargeWrites()) != 0 {
				t.Fatal("expected private simulation without moving or charging")
			}
			cmd["confirmPreview"] = pv.PreviewID
			sendWS(t, cf.masterConn, verb, cmd)
			awaitClockChanged(t, pc, 1)
			if !awaitStatusKind(pc, cf.attackerID, statuseffect.KindDead) || dice.rolls.Load() != rolls || len(hpChangesFor(t, pc, cf.attackerID)) != 0 {
				t.Fatal("expected death without reroll or HP change")
			}
			var w appmatch.RoundCloseWrites
			switch verb {
			case "change_map":
				if len(store.written()) != 1 {
					t.Fatal("expected map transaction")
				}
				w = store.written()[0].Charge
			case "change_scene":
				calls := cf.roundRepo.sceneCloseCalls()
				if len(calls) != 1 {
					t.Fatal("expected scene transaction")
				}
				w = calls[0].writes
			default:
				awaitClockWrites(t, cf, 1)
				w = cf.repo.chargeWrites()[0]
			}
			checkColdTick(t, w)
			if len(w.Automatic.Tests) != 5 || len(w.StatusBars) != 0 {
				t.Fatalf("got %d tests, %d bars", len(w.Automatic.Tests), len(w.StatusBars))
			}
		})
	}
}

func TestFreezingRoundDropsQueueAndKeepsTestsPrivate(t *testing.T) {
	f := newCombatFixture(t, withBystander)
	seedFreezing(f, statuseffect.Params{Intensity: 5, Cold: statuseffect.ColdState{Mode: "cold", Bar: 100, Step: 4, Elapsed: 29}})
	master, player := f.connect(t)
	defer func() { _ = master.Close() }()
	defer func() { _ = player.Close() }()
	mc, pc := collectFrom(master), collectFrom(player)
	bc := f.connectBystander(t)
	roundWithOneClosedTurn(t, f, master, player, mc, pc)
	before := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttack(t, player)
	if !awaitCount(mc, game.MsgTypeActionQueued, before+1, 2*time.Second) {
		t.Fatal("attack was not queued")
	}
	queued := f.queuedOf(t, f.attackerID)
	if queued == nil {
		t.Fatal("missing queued action")
	}
	f.inRoomLock(t, func() { f.setRollSource(faceSource(1)) })
	testsBefore := bc.count(game.MsgTypeAutomaticTests)
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("expected round close")
	}
	awaitCancelled(t, "master", mc, *queued)
	awaitCancelled(t, "owner", pc, *queued)
	if !awaitStatusKind(bc, f.attackerID, statuseffect.KindUnconscious) {
		t.Fatal("expected public unconscious effect")
	}
	chatBarrier(t, master, mc, pc, bc)
	if bc.count(game.MsgTypeAutomaticTests) != testsBefore {
		t.Fatal("cold test leaked")
	}
	for _, e := range lastOf[game.StatusEffectsUpdatedPayload](t, bc, game.MsgTypeStatusEffectsUpdated).StatusEffects {
		if e.Kind == "freezing" || e.Params.Cold != nil {
			t.Fatalf("cold leaked: %+v", e)
		}
	}
	for _, c := range []*collector{mc, pc} {
		tests := lastOf[game.AutomaticTestsPayload](t, c, game.MsgTypeAutomaticTests)
		if len(tests.Tests) != 1 {
			t.Fatalf("expected one cold test: %+v", tests)
		}
		view := lastOf[game.StatusEffectsUpdatedPayload](t, c, game.MsgTypeStatusEffectsUpdated)
		found := false
		for _, e := range view.StatusEffects {
			cold := e.Params.Cold
			if e.Kind == "freezing" && cold != nil && cold.Bar == 101 && cold.Step == 5 {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing updated cold: %+v", view)
		}
	}
	calls := f.roundRepo.roundCloseCalls()
	if len(calls) == 0 {
		t.Fatal("round not persisted")
	}
	w := calls[len(calls)-1].writes
	checkColdTick(t, w)
	if len(w.Automatic.Tests) != 1 || len(w.Automatic.CancelledActions) != 1 || w.Automatic.CancelledActions[0].UUID != *queued {
		t.Fatalf("expected cold test and cancelled action in round close: %+v", w.Automatic)
	}
}

func TestFreezingRealTimeStopsBeforeDeathAndResumes(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	seedFreezing(cf.combatFixture, statuseffect.Params{Intensity: 5, Cold: statuseffect.ColdState{Mode: "cold", Bar: 50, Step: 5, UnconsciousRises: 29}})
	mc, pc := cf.connectCollectors(t)
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("missing room")
	}
	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 1)
	cf.now.advance(35 * time.Second)
	room.ChargeRealTimeForTest()
	if c := awaitClockChanged(t, mc, 2); c.Change.Reason != "dying" || c.Clock.Running || strOf(c.Clock.StoryAt) != "2000-01-01T00:00:29" {
		t.Fatalf("pause: %+v", c)
	}
	if c := awaitClockChanged(t, pc, 2); c.Change.Reason != "awaitingMaster" {
		t.Fatalf("player pause: %+v", c)
	}
	awaitClockWrites(t, cf, 1)
	w := cf.repo.chargeWrites()[0]
	checkColdTick(t, w)
	if len(w.StatusEffects) != 1 || w.StatusEffects[0].Effect.Params.Cold.Elapsed != 29 {
		t.Fatal("missing 29 seconds of cold")
	}
	again := connectWS(t, cf.server.URL, cf.masterUUID, cf.matchUUID)
	defer func() { _ = again.Close() }()
	readMessage(t, again)
	ac := collectFrom(again)
	full := lastOf[game.MatchFullStatePayload](t, ac, game.MsgTypeMatchFullState)
	effects := full.StatusEffects[cf.attackerID]
	if len(effects) != 1 || effects[0].Params.Cold == nil || effects[0].Params.Cold.Elapsed == nil || *effects[0].Params.Cold.Elapsed != 29 || full.DyingWarning == nil || full.DyingWarning.At != "2000-01-01T00:00:30" {
		t.Fatalf("reconnected at %+v with warning %+v", effects, full.DyingWarning)
	}
	sendWS(t, again, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 3)
	cf.now.advance(time.Second)
	room.ChargeRealTimeForTest()
	if !awaitStatusKind(pc, cf.attackerID, statuseffect.KindDead) || len(hpChangesFor(t, pc, cf.attackerID)) > 0 {
		t.Fatal("expected death without HP change")
	}
	awaitClockWrites(t, cf, 2)
	checkColdTick(t, cf.repo.chargeWrites()[1])
	sendWS(t, again, "adjust_clock", map[string]any{"deltaSeconds": -30})
	awaitClockChanged(t, pc, 4)
	if ac.count(game.MsgTypeClockRewindQuestion) != 0 || !cf.storyNow(t).Equal(clockStart) {
		t.Fatal("cold alone must not prompt an HP refund")
	}
	cf.inRoomLock(t, func() {
		if !cf.session.IsDead(cf.attackerID) {
			t.Fatal("rewind revived a cold death")
		}
	})
}

func TestFreezingMatchEndSkipsFinalJump(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	seedFreezing(cf.combatFixture, statuseffect.Params{Intensity: 5, Cold: statuseffect.ColdState{Mode: "cold", Elapsed: 29}})
	_, pc := cf.connectCollectors(t)
	sendWS(t, cf.masterConn, "end_match", map[string]any{"storyAt": "2000-01-01T05:00:00"})
	awaitMatchEnded(t, pc)
	w := cf.ends.writes()
	if len(w) != 1 || len(w[0].Automatic.Charges) != 0 || len(w[0].Automatic.Tests) != 0 || len(w[0].StatusEffects) != 0 || len(cf.repo.chargeWrites()) != 0 {
		t.Fatal("final jump charged cold")
	}
}

// A mesma cobrança tira Vida e mata pelo frio. O recuo só pode devolver a Vida.
func TestFreezingMixedRewindKeepsDeath(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	seedFreezing(cf.combatFixture, statuseffect.Params{Intensity: 5, Cold: statuseffect.ColdState{Mode: "cold", Bar: 50, Step: 5, Elapsed: 29, UnconsciousRises: 29}})
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	hp, _ := cf.hpOf(t, cf.attackerID)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if len(pv.Characters) != 1 || !pv.Characters[0].Dies || pv.Characters[0].HPLost != 1 {
		t.Fatalf("unexpected preview: %+v", pv)
	}
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
	awaitClockChanged(t, pc, 1)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": -1})
	q := lastOf[game.ClockRewindQuestionPayload](t, mc, game.MsgTypeClockRewindQuestion)
	if len(q.Characters) != 1 || q.Characters[0].Revives || q.Characters[0].HPRefund != 1 || q.Characters[0].HP != hp {
		t.Fatalf("unexpected refund: %+v", q)
	}
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": -1, "refundHp": true})
	awaitClockChanged(t, pc, 2)
	if after, _ := cf.hpOf(t, cf.attackerID); after != hp {
		t.Fatalf("HP = %d, expected %d", after, hp)
	}
	cf.inRoomLock(t, func() {
		if !cf.session.IsDead(cf.attackerID) {
			t.Fatal("mixed refund revived cold death")
		}
		for _, e := range cf.session.StatusEffectsOf(cf.attackerID) {
			if e.Kind == statuseffect.KindFreezing && e.Params.Cold.Bar == 51 {
				return
			}
		}
		t.Fatal("refund rolled back cold")
	})
}

// A cobrança do relógio grava durante o turno. O fechamento ainda deve guardar os eventos
// originais e respeitar os ajustes do mestre posteriores à cobrança.
func TestFreezingChargeDuringOpenTurn(t *testing.T) {
	for _, tc := range []struct {
		name     string
		params   map[string]any
		seconds  int
		after    string
		affected int
	}{
		{"fraction", map[string]any{"intensity": 5}, 29, "", 1},
		{"manual removal after charge", map[string]any{"intensity": 5}, 29, "remove", 1},
		{"later edit wins", map[string]any{"intensity": 5}, 29, "edit", 1},
		{"warming removes children", map[string]any{"cold": map[string]any{"mode": "treated", "step": 1, "bar": 1}}, 120, "", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}))
			mc, _ := cf.connectCollectors(t)
			turnID := cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)
			sendApplyStatus(t, cf.masterConn, map[string]any{"characterIds": []string{cf.attackerID.String()}, "kind": "freezing", "params": tc.params})
			if !awaitStatusKind(mc, cf.attackerID, statuseffect.KindFreezing) {
				t.Fatalf("apply failed: %v", errorCodes(t, mc))
			}
			id := lastEffectID(t, mc, cf.attackerID, "freezing")
			sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": tc.seconds})
			chatBarrierMaster(t, cf, mc)
			awaitClockWrites(t, cf, 1)
			clock := cf.repo.chargeWrites()[0]
			checkColdTick(t, clock)
			if len(clock.StatusEffects) != tc.affected {
				t.Fatalf("clock changes: %v", opsOn(clock.StatusEffects))
			}
			switch tc.after {
			case "remove":
				sendWS(t, cf.masterConn, "remove_status_effect", map[string]any{"statusEffectId": id})
			case "edit":
				sendWS(t, cf.masterConn, "edit_status_effect", map[string]any{"statusEffectId": id, "params": map[string]any{"intensity": 4}})
			}
			closeTurnAndWait(t, cf.masterConn, mc)
			count := 0
			var latest *statuseffect.Write
			for _, op := range lastCloseStatusOps(t, cf.combatFixture) {
				if op.Effect.CharacterID != cf.attackerID {
					continue
				}
				if op.Event == nil || op.Event.TurnID == nil || *op.Event.TurnID != turnID {
					t.Fatalf("missing turn event: %+v", op)
				}
				if op.Event.Change == statuseffect.ChangeApplied {
					count++
					if !op.EventOnly || op.Effect.Params.Cold.Elapsed != 0 {
						t.Fatalf("stale %s re-applied or changed its original event", op.Effect.Kind)
					}
				} else if op.Effect.ID == id && !op.EventOnly {
					latest = &op
				}
			}
			if count != tc.affected {
				t.Fatalf("got %d applied events, expected %d", count, tc.affected)
			}
			if tc.after == "remove" && (latest == nil || !latest.Delete) {
				t.Fatal("manual removal must delete the already persisted effect")
			}
			if tc.after == "edit" && (latest == nil || latest.Effect.Params.Intensity != 4) {
				t.Fatal("later edit lost")
			}
		})
	}
}

// Mesmo se o relógio falha, o fechamento grava a cobrança pendente antes dos eventos do turno.
func TestFreezingFailedClockWriteSupersedesTurnEdit(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}))
	seedFreezing(cf.combatFixture, statuseffect.Params{Intensity: 1, Cold: statuseffect.ColdState{Mode: "cold"}})
	id := cf.session.StatusEffectsOf(cf.attackerID)[0].ID
	mc, _ := cf.connectCollectors(t)
	turnID := cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)
	sendWS(t, cf.masterConn, "edit_status_effect", map[string]any{"statusEffectId": id, "params": map[string]any{"intensity": 5}})
	cf.repo.setFail(true)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 29})
	chatBarrierMaster(t, cf, mc)
	cf.repo.setFail(false)
	closeTurnAndWait(t, cf.masterConn, mc)
	var charged, edited bool
	for _, op := range lastCloseStatusOps(t, cf.combatFixture) {
		if op.Effect.ID != id || op.Event == nil {
			continue
		}
		if op.Event.TickID != nil {
			charged = !op.EventOnly && op.Effect.Params.Intensity == 5 && op.Effect.Params.Cold.Elapsed == 29
		} else if op.Event.TurnID != nil && *op.Event.TurnID == turnID {
			edited = op.EventOnly && op.Effect.Params.Intensity == 5 && op.Effect.Params.Cold.Elapsed == 0
		}
	}
	if !charged || !edited {
		t.Fatalf("charged state = %t, original edit = %t", charged, edited)
	}
}
