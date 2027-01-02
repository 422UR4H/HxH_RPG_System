package game_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func lastFeintReading(t *testing.T, mc *collector) skilltestwire.MasterCheck {
	t.Helper()
	checks := lastOf[game.ActionChainUpdatedPayload](t, mc, game.MsgTypeActionChainUpdated).Chain.FeintChecks
	if len(checks) != 1 || checks[0].Outcome == nil || checks[0].Margin == nil {
		t.Fatalf("feint readings %+v", checks)
	}
	return checks[0]
}

// O segundo jogador lê a Finta por 42 contra 30. O primeiro já declarou a continuação.
func newExposedTable(t *testing.T) *hiddenTable {
	t.Helper()
	f := newSkillTestFixture(t, nil, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	f.setRollSource(faceSource(6))
	master, player, reader, mc, pc, bc := f.connectNoBoard(t)
	t.Cleanup(func() {
		frame := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
		for _, conn := range []*websocket.Conn{reader, player, master} {
			_ = conn.WriteControl(websocket.CloseMessage, frame, time.Now().Add(time.Second))
			_ = conn.Close()
		}
	})
	f.enqueueFeintAtBystander(t, player, mc)
	sendWS(t, master, "edit_action", game.EditActionPayload{ActionID: lastActionQueuedID(t, mc), Conditions: []game.ConditionEditPayload{{Field: "feint", Modifier: 18}}})
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": lastFeintReading(t, mc).ID, "modifier": 31})
	chatBarrier(t, master, mc, pc, bc)
	if ck := lastFeintReading(t, mc); ck.CharacterID != f.bystanderID || ck.Difficulty.Value != 30 || ck.Outcome.Total != 42 {
		t.Fatalf("initial reading %+v, outcome %+v", ck, ck.Outcome)
	}
	assertFeintGuard(t, rawLast(t, "reader", bc, "feint_guards_updated")["feintGuards"], f.attackerID, f.bystanderID)
	n := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttackAt(t, player, f.attackerID, f.bystanderID)
	if !awaitCount(mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("missing follow-up %v", errorCodes(t, pc))
	}
	return &hiddenTable{f: f, master: master, player: player, blind: reader, mc: mc, pc: pc, bc: bc}
}

func pullReaderAction(t *testing.T, h *hiddenTable, id uuid.UUID, faces ...int) {
	t.Helper()
	dice := &scriptedFaces{faces: faces}
	h.f.inRoomLock(t, func() { h.f.setRollSource(dice) })
	sendWS(t, h.master, "pull_action", map[string]any{"actionId": id})
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	var overran bool
	h.f.inRoomLock(t, func() {
		overran = dice.overran
		h.f.setRollSource(faceSource(6))
	})
	if overran {
		t.Fatalf("unexpected extra roll after %v", faces)
	}
	if lastTurnOpened(t, h.mc).ActionID != id {
		t.Fatalf("reader action did not open %v", errorCodes(t, h.mc))
	}
}

func TestFeintGuardReadingOnWire(t *testing.T) {
	h := newExposedTable(t)
	n := h.mc.count(game.MsgTypeActionQueued)
	h.f.enqueueFeintingAttackFrom(t, h.blind, h.f.bystanderID, h.f.attackerID)
	if !awaitCount(h.mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("missing feint %v", errorCodes(t, h.bc))
	}
	id := lastActionQueuedID(t, h.mc)
	sendWS(t, h.master, "edit_action", game.EditActionPayload{ActionID: id, Conditions: []game.ConditionEditPayload{{Field: "feint", Modifier: 8}}})
	pullReaderAction(t, h, id, 3, 4, 9, 6, 6, 6, 6)
	check := lastFeintReading(t, h.mc)
	if check.CharacterID != h.f.attackerID || check.Difficulty.Value != 20 {
		t.Fatalf("unexpected reading %+v", check)
	}
	for _, tc := range []struct{ modifier, vision, margin int }{{10, 17, -3}, {9, 16, -4}, {10, 17, -3}} {
		sendWS(t, h.master, "edit_chain_test", map[string]any{"testId": check.ID, "modifier": tc.modifier})
		chatBarrier(t, h.master, h.mc, h.pc, h.bc)
		ck := lastFeintReading(t, h.mc)
		if ck.ID != check.ID || ck.Outcome.Total != tc.vision || *ck.Margin != tc.margin || !slices.Equal(ck.Outcome.Rolled, []int{3, 4, 9}) {
			t.Fatalf("edited vision %+v, margin %d, want %d and %d", ck.Outcome, *ck.Margin, tc.vision, tc.margin)
		}
	}
	if h.pc.count(game.MsgTypeFeintPerceived) != 0 || h.pc.count(game.MsgTypeActionChainUpdated) != 0 || h.bc.count(game.MsgTypeActionChainUpdated) != 0 {
		t.Fatal("failed reading disclosed to players")
	}
	closeTurnAndAwait(t, h.master, h.mc)
	chains := lastClose(t, h.f).Chains
	if len(chains) != 1 || len(chains[0].FeintChecks) != 1 {
		t.Fatal("missing feint reading on close")
	}
	saved := chains[0].FeintChecks[0]
	if saved.ID != check.ID || saved.Outcome.Total != 17 || !slices.Equal(saved.Outcome.Rolled, []int{3, 4, 9}) {
		t.Fatalf("saved vision %+v", saved.Outcome)
	}
}

func TestFeintGuardAmbushOnWire(t *testing.T) {
	h := newExposedTable(t)
	n := h.mc.count(game.MsgTypeActionQueued)
	attempt := attemptPayload(h.f.bystanderID)
	attempt["stealth"] = true
	sendWS(t, h.blind, "enqueue_action", attempt)
	if !awaitCount(h.mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("missing stealth %v", errorCodes(t, h.bc))
	}
	pullReaderAction(t, h, lastActionQueuedID(t, h.mc), 8, 8, 6, 6, 6)
	hidden := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
	if hidden.Stealth == nil || hidden.Stealth.Outcome == nil || hidden.Stealth.Outcome.Total != 16 {
		t.Fatalf("stealth %+v", hidden.Stealth)
	}
	n = h.mc.count(game.MsgTypeActionQueued)
	h.f.enqueueAttackAt(t, h.blind, h.f.bystanderID, h.f.attackerID)
	if !awaitCount(h.mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("missing attack %v", errorCodes(t, h.bc))
	}
	id := lastActionQueuedID(t, h.mc)
	// A abertura usa quatro dados antes de testar a surpresa.
	pullReaderAction(t, h, id, 6, 6, 6, 6, 9, 7, 8)
	o := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
	if o.Kind != "ambush" || o.ActionID != id || len(o.Readings) != 1 {
		t.Fatalf("ambush %+v", o)
	}
	ck := o.Readings[0].Check
	if ck.CharacterID != h.f.attackerID || ck.Difficulty.Value != 16 || ck.Outcome == nil || ck.Outcome.Total != 15 || ck.Passed == nil || *ck.Passed || !slices.Equal(ck.Outcome.Rolled, []int{9, 7, 8}) {
		t.Fatalf("ambush check %+v, outcome %+v", ck, ck.Outcome)
	}
	closeTurnAndAwait(t, h.master, h.mc)
	saved := lastClose(t, h.f).Observations
	if len(saved) != 1 || saved[0].ID != o.ID || len(saved[0].Readings) != 1 || saved[0].Readings[0].Check.Outcome.Total != 15 {
		t.Fatalf("saved ambush %+v", saved)
	}
}
