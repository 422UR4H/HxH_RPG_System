package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

func TestHiddenAttackPolicyReturnsWithTheSameAction(t *testing.T) {
	h, stealth := prepareAmbush(t, 1)
	f := h.f
	weapon := "Sword"
	enqueueChainAttack(t, h.master, f.npcID, f.victimID, map[string]any{"attack": game.AttackPayload{Weapon: &weapon}})
	if !awaitCount(h.mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal("missing attack")
	}
	id := lastActionQueuedID(t, h.mc)
	sendWS(t, h.master, "set_hidden_attack_policy", map[string]any{"actionId": id, "policy": "keep"})
	if !h.mc.await(game.MsgTypeHiddenAttackPolicyUpdated, 2*time.Second) {
		t.Fatal(errorCodes(t, h.mc))
	}
	status := applyAndWait(t, h.master, h.mc, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "stunned", "params": map[string]any{"points": 3}})
	var effect uuid.UUID
	for _, e := range status.StatusEffects {
		if e.Kind == "stunned" {
			effect = e.ID
		}
	}
	if effect == uuid.Nil {
		t.Fatal("missing stun")
	}
	awaitCancelled(t, "master", h.mc, id)
	f.inRoomLock(t, func() {
		if f.session.HiddenAttackPolicy(id) != "" {
			t.Error("cancelled policy is still live")
		}
	})
	sendWS(t, h.master, "remove_status_effect", map[string]any{"statusEffectId": effect, "restoreCancelledActions": true})
	awaitRestored(t, "master", h.mc, []uuid.UUID{id})
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	if h.mc.count(game.MsgTypeHiddenAttackPolicyUpdated) != 2 {
		t.Error("master did not receive the restored policy")
	} else if p := lastOf[game.HiddenAttackPolicyPayload](t, h.mc, game.MsgTypeHiddenAttackPolicyUpdated); p.ActionID != id || p.Policy != "keep" {
		t.Errorf("restored policy %+v", p)
	}
	if h.pc.count(game.MsgTypeHiddenAttackPolicyUpdated) != 0 || h.bc.count(game.MsgTypeHiddenAttackPolicyUpdated) != 0 {
		t.Fatal("private policy reached a player")
	}
	_ = h.master.Close()
	h.master = connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer h.master.Close() //nolint:errcheck
	h.mc = collectFrom(h.master)
	full, _ := fullStateFrom(t, "master", h.mc)
	if full.HiddenAttackPolicies[id] != "keep" || len(full.HiddenAttackPolicies) != 1 {
		t.Errorf("policies on reconnect %v", full.HiddenAttackPolicies)
	}
	openNext(t, h.master, h.mc)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	if got := lastTurnOpened(t, h.mc).ActionID; got != id {
		t.Fatalf("opened %v want %v", got, id)
	}
	checkAmbush(t, h, stealth, id, true, 0)
	f.inRoomLock(t, func() {
		if current, ok := f.session.CurrentStealth(f.npcID); !ok || current.ID != stealth.ID {
			t.Error("melee opening removed stealth despite keep")
		}
	})
}
