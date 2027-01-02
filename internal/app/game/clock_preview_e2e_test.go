package game_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/google/uuid"
)

type previewTable struct {
	*clockFixture
	store          *recordingMapStore
	dice           *coldDice
	master, player *collector
	hp             int
}

func newPreviewTable(t *testing.T) *previewTable {
	t.Helper()
	cf, store := newMapClockFixture(t)
	dice := new(coldDice)
	cf.setRollSource(dice)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	cf.stunnedOn(t, cf.victimID, 1000)
	hp, _ := cf.hpOf(t, cf.attackerID)
	return &previewTable{cf, store, dice, mc, pc, hp}
}

func (f *previewTable) play(t *testing.T) {
	t.Helper()
	sendWS(t, f.masterConn, "play_clock", struct{}{})
	awaitClockChanged(t, f.player, 1)
}

func (f *previewTable) snapshot(t *testing.T) (snap clock.Snapshot, version uint64) {
	t.Helper()
	f.inRoomLock(t, func() {
		snap = f.session.ClockSnapshot(f.now.Now())
		version = f.session.StatusVersion()
	})
	return
}

// O id existe, mas a confirmação não pode cobrar, devolver Vida ou pausar a mesa.
func (f *previewTable) checkStale(t *testing.T, verb string, cmd map[string]any) {
	t.Helper()
	before, version := f.snapshot(t)
	hp, _ := f.hpOf(t, f.attackerID)
	rolls, saves := f.dice.rolls.Load(), f.repo.saveCount()
	chatBarrier(t, f.masterConn, f.master, f.player)
	changes := f.player.count(game.MsgTypeCharacterHpChanged)
	n := len(f.master.snapshotMessages())
	sendWS(t, f.masterConn, verb, cmd)
	chatBarrier(t, f.masterConn, f.master, f.player)
	if errorCodesSince(t, f.master, n, "clock_preview_stale") != 1 || f.master.count(game.MsgTypeClockRewindQuestion) != 0 {
		t.Errorf("errors %v, rewind questions %d, want clock_preview_stale without a question", errorCodes(t, f.master), f.master.count(game.MsgTypeClockRewindQuestion))
	}
	after, gotVersion := f.snapshot(t)
	if got, _ := f.hpOf(t, f.attackerID); got != hp || gotVersion != version || !reflect.DeepEqual(before, after) {
		t.Errorf("stale confirm changed state: HP %d -> %d, status version %d -> %d, clock %+v -> %+v", hp, got, version, gotVersion, before, after)
	}
	if f.dice.rolls.Load() != rolls || f.repo.saveCount() != saves || len(f.roundRepo.sceneCloseCalls()) != 0 {
		t.Error("stale confirm rolled dice, saved the clock or closed the scene")
	}
	if f.player.count(game.MsgTypeCharacterHpChanged) != changes || f.player.count(game.MsgTypeClockRewindQuestion) != 0 {
		t.Error("stale confirm announced HP or a rewind to the player")
	}
	if len(f.store.written()) != 0 || f.player.count(game.MsgTypeSceneChanged) != 0 {
		t.Error("stale confirm changed map or scene")
	}
	if t.Failed() {
		t.FailNow()
	}
}

// O relógio passou do destino da prévia. Mesmo com refundHp no pedido,
// confirmar um avanço nunca pode virar uma pergunta nem uma devolução.
func TestE2E_ClockPreviewCannotBecomeRewind(t *testing.T) {
	for _, tc := range []struct {
		name   string
		refund any
	}{
		{"no answer", nil}, {"refund", true}, {"keep loss", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPreviewTable(t)
			cmd := map[string]any{"storyAt": "2000-01-01T00:00:02"}
			sendWS(t, f.masterConn, "set_clock", cmd)
			pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
			f.play(t)
			f.now.advance(3 * time.Second)
			room, ok := f.hub.GetRoom(f.matchUUID)
			if !ok {
				t.Fatal("no room")
			}
			room.ChargeRealTimeForTest()
			if got, _ := f.hpOf(t, f.attackerID); got != f.hp-3 || f.dice.rolls.Load() == 0 {
				t.Fatalf("real time: HP %d, want %d and recovery rolls", got, f.hp-3)
			}
			cmd["confirmPreview"] = pv.PreviewID
			if tc.refund != nil {
				cmd["refundHp"] = tc.refund
			}
			f.checkStale(t, "set_clock", cmd)
		})
	}
}

// A marca continua em 10 mesmo com o relógio em 05. A prévia de 10 a 20
// envelheceu. Uma nova prévia em 05 cobra só os mesmos dez segundos.
func TestE2E_ClockPreviewOriginAfterRewind(t *testing.T) {
	for _, verb := range []string{"set_clock", "adjust_clock", "change_scene", "change_map"} {
		t.Run(verb, func(t *testing.T) {
			f := newPreviewTable(t)
			f.play(t)
			f.now.advance(10 * time.Second)
			sendWS(t, f.masterConn, "pause_clock", struct{}{})
			awaitClockChanged(t, f.player, 2)
			cmd := map[string]any{"storyAt": "2000-01-01T00:00:20"}
			switch verb {
			case "adjust_clock":
				cmd = map[string]any{"deltaSeconds": 10}
			case "change_scene":
				cmd["category"] = "roleplay"
			case "change_map":
				cmd["mapUuid"], cmd["expectedRevision"] = uuid.New(), 0
			}
			initial := f.dice.rolls.Load()
			sendWS(t, f.masterConn, verb, cmd)
			pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
			if pv.From != "2000-01-01T00:00:10" || f.dice.rolls.Load() <= initial {
				t.Fatalf("expected recovery rolls and a charge from 10, got %+v", pv)
			}
			sendWS(t, f.masterConn, "adjust_clock", map[string]any{"deltaSeconds": -5, "refundHp": false})
			awaitClockChanged(t, f.player, 3)
			if got, _ := f.hpOf(t, f.attackerID); got != f.hp-10 || !f.storyNow(t).Equal(clockStart.Add(5*time.Second)) {
				t.Fatalf("after rewind: HP %d, time %v", got, f.storyNow(t))
			}
			cmd["confirmPreview"] = pv.PreviewID
			if verb == "adjust_clock" {
				cmd["deltaSeconds"] = 15 // o destino absoluto continua em 20
			}
			f.checkStale(t, verb, cmd)
			f.checkStale(t, verb, cmd) // a recusa mantém o id até outra prévia

			delete(cmd, "confirmPreview")
			before := f.dice.rolls.Load()
			sendWS(t, f.masterConn, verb, cmd)
			if !awaitCount(f.master, game.MsgTypeClockJumpPreview, 2, 2*time.Second) {
				t.Fatalf("no fresh preview: %v", errorCodes(t, f.master))
			}
			fresh := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
			rolls := f.dice.rolls.Load()
			if fresh.PreviewID == pv.PreviewID || rolls <= before || fresh.From != "2000-01-01T00:00:10" || fresh.To != "2000-01-01T00:00:20" {
				t.Fatalf("fresh preview = %+v, rolls %d -> %d", fresh, before, rolls)
			}
			cmd["confirmPreview"] = pv.PreviewID
			sendWS(t, f.masterConn, verb, cmd)
			awaitClockError(t, f.master, "invalid_payload")
			f.now.advance(time.Hour) // o tempo real passa, a história continua parada
			cmd["confirmPreview"] = fresh.PreviewID
			sendWS(t, f.masterConn, verb, cmd)
			changed := awaitClockChanged(t, f.player, 4)
			if got, _ := f.hpOf(t, f.attackerID); got != f.hp-20 || f.dice.rolls.Load() != rolls || strOf(changed.Clock.StoryAt) != fresh.To {
				t.Fatalf("confirmed HP %d, rolls %d, clock %+v, want HP %d, unchanged %d rolls and 20s", got, f.dice.rolls.Load(), changed, f.hp-20, rolls)
			}
		})
	}
}

// Sem tick, o trecho vencido fica para o próximo acerto após a recusa.
func TestE2E_ClockPreviewBetweenTicks(t *testing.T) {
	for _, verb := range []string{"set_clock", "change_scene", "change_map"} {
		t.Run(verb, func(t *testing.T) {
			f := newPreviewTable(t)
			cmd := map[string]any{"storyAt": "2000-01-01T00:00:02"}
			switch verb {
			case "change_map":
				cmd["mapUuid"], cmd["expectedRevision"] = uuid.New(), 0
			case "change_scene":
				cmd["category"] = "roleplay"
			}
			sendWS(t, f.masterConn, verb, cmd)
			pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
			cmd["confirmPreview"] = pv.PreviewID
			f.play(t)
			f.now.advance(time.Second)
			for _, tc := range []struct{ at, code string }{
				{"1999-12-31T23:59:59", "clock_below_limit"},
				{"2000-01-04T00:00:00", "clock_long_skip_unconfirmed"},
			} {
				cmd["storyAt"] = tc.at
				sendWS(t, f.masterConn, verb, cmd)
				awaitClockError(t, f.master, tc.code)
			}
			cmd["storyAt"] = pv.To
			f.checkStale(t, verb, cmd)
			sendWS(t, f.masterConn, "pause_clock", struct{}{})
			awaitClockChanged(t, f.player, 2)
			if got, _ := f.hpOf(t, f.attackerID); got != f.hp-1 || len(f.repo.chargeWrites()) != 1 {
				t.Fatalf("pause charged incorrectly: HP %d, want %d", got, f.hp-1)
			}
		})
	}
}

// A morte viria em 01. A pausa volta a 00 sem cobrar nada, mas não
// restaura a prévia, mesmo se ninguém tentou confirmá-la em 01.
func TestE2E_ClockPreviewAfterDyingPause(t *testing.T) {
	const to = "2000-01-01T00:00:02"
	for _, tc := range []struct {
		name, verb string
		cmd        map[string]any
		retry      bool
	}{
		{"absolute", "set_clock", map[string]any{"storyAt": to}, true},
		{"relative", "adjust_clock", map[string]any{"deltaSeconds": 2}, true},
		{"scene", "change_scene", map[string]any{"storyAt": to, "category": "roleplay"}, true},
		{"map", "change_map", map[string]any{"storyAt": to, "mapUuid": uuid.New(), "expectedRevision": 0}, true},
		{"first confirmation after pause", "set_clock", map[string]any{"storyAt": to}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPreviewTable(t)
			_, minHP := f.hpOf(t, f.attackerID)
			sendWS(t, f.masterConn, "adjust_status_bar", map[string]any{
				"characterId": f.attackerID, "resource": "hp", "operation": "set", "value": minHP, "expectedCurrent": f.hp,
			})
			awaitVitals(t, f.master, 1)
			sendWS(t, f.masterConn, tc.verb, tc.cmd)
			pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
			if pv.To != to || len(pv.Characters) != 1 || !pv.Characters[0].Dies || pv.Characters[0].HP != minHP-1 {
				t.Fatalf("expected fatal preview, got %+v", pv)
			}
			tc.cmd["confirmPreview"] = pv.PreviewID
			before, version := f.snapshot(t)
			f.play(t)
			f.now.advance(1001 * time.Millisecond)
			if tc.retry {
				f.checkStale(t, tc.verb, tc.cmd)
			}
			room, ok := f.hub.GetRoom(f.matchUUID)
			if !ok {
				t.Fatal("no room")
			}
			room.ChargeRealTimeForTest()
			pause := awaitClockChanged(t, f.master, 2)
			if pause.Change.Reason != "dying" || pause.Clock.Running || strOf(pause.Clock.StoryAt) != pv.From {
				t.Fatalf("expected dying pause at %s, got %+v", pv.From, pause)
			}
			after, gotVersion := f.snapshot(t)
			if hp, _ := f.hpOf(t, f.attackerID); hp != minHP || version != gotVersion || !reflect.DeepEqual(before, after) {
				t.Fatalf("pause changed HP, version or clock: %d -> %d, %d -> %d, %+v -> %+v", minHP, hp, version, gotVersion, before, after)
			}
			f.checkStale(t, tc.verb, tc.cmd)
		})
	}
}

func TestE2E_ClockPreviewReturningToOrigin(t *testing.T) {
	f := newPreviewTable(t)
	f.play(t)
	f.now.advance(time.Second)
	cmd := map[string]any{"storyAt": "2000-01-01T00:00:02"}
	sendWS(t, f.masterConn, "set_clock", cmd)
	pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
	awaitClockChanged(t, f.player, 2)
	sendWS(t, f.masterConn, "set_clock", map[string]any{"storyAt": "2000-01-01T00:00:00", "refundHp": false})
	awaitClockChanged(t, f.player, 3)
	sendWS(t, f.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1})
	awaitClockChanged(t, f.player, 4)
	if !f.storyNow(t).Equal(clockStart.Add(time.Second)) {
		t.Fatal("did not return to the original position")
	}
	cmd["confirmPreview"] = pv.PreviewID
	f.checkStale(t, "set_clock", cmd)
}

func TestE2E_ClockPreviewPlayWithoutStoryAdvance(t *testing.T) {
	f := newPreviewTable(t)
	cmd := map[string]any{"storyAt": "2000-01-01T00:00:02"}
	sendWS(t, f.masterConn, "set_clock", cmd)
	pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
	rolls := f.dice.rolls.Load()
	f.play(t)
	f.now.advance(900 * time.Millisecond)
	sendWS(t, f.masterConn, "play_clock", struct{}{})
	awaitClockError(t, f.master, "clock_already_running")
	// Errar o comando não consome nem invalida a prévia certa.
	f.checkStale(t, "adjust_clock", map[string]any{"deltaSeconds": 2, "confirmPreview": pv.PreviewID})
	cmd["confirmPreview"] = pv.PreviewID
	sendWS(t, f.masterConn, "set_clock", cmd)
	got := awaitClockChanged(t, f.player, 2)
	if !got.Clock.Running || strOf(got.Clock.StoryAt) != pv.To || rolls == 0 || f.dice.rolls.Load() != rolls {
		t.Fatalf("confirmed clock %+v, rolls %d -> %d", got.Clock, rolls, f.dice.rolls.Load())
	}
}

// A sala leu 00, mas o fechamento da cena já parte de 01.
func TestE2E_ClockPreviewSceneCrossesSecond(t *testing.T) {
	f := newPreviewTable(t)
	cmd := map[string]any{"category": "roleplay", "storyAt": "2000-01-01T00:00:02"}
	sendWS(t, f.masterConn, "change_scene", cmd)
	pv := lastOf[game.ClockJumpPreviewPayload](t, f.master, game.MsgTypeClockJumpPreview)
	f.play(t)
	f.inRoomLock(t, func() {
		f.session.SetNowFunc(func() time.Time { return f.now.Now().Add(time.Second) })
	})
	cmd["confirmPreview"] = pv.PreviewID
	f.checkStale(t, "change_scene", cmd)
}
