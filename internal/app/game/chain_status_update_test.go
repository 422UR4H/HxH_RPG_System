package game_test

import (
	"reflect"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
)

func TestStatusChangeRefreshesEscapeChain(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.setRollSource(faceSource(8))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "restrained",
		"params":     map[string]any{"by": "character", "holderId": f.npcID.String()},
		"visibility": map[string]any{"mode": "public"},
	})
	awaitStatusCount(t, "master", mc, 1)
	id := lastEffectID(t, mc, f.victimID, "restrained")
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID, "tests": []map[string]any{{"skill": "Force", "against": id}},
	})
	awaitChainCount(t, "master", mc, 1)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": lastChainUpdate(t, "master", mc).Chain.Tests[0].ID, "modifier": 1})
	awaitChainCount(t, "master", mc, 2)
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)
	before := mc.count(game.MsgTypeActionChainUpdated)
	initial := lastChainUpdate(t, "owner", pc).Chain.Tests[0]
	if initial.Total == nil || *initial.Total != 17 {
		t.Fatalf("unexpected initial contest: %+v", initial)
	}

	// Um status sem efeito em Forçar não deve anunciar a corrente de novo.
	applyAndWait(t, master, mc, map[string]any{"characterIds": []string{f.attackerID.String()}, "kind": "openGuard"})
	chatBarrier(t, master, mc, pc, bc)
	if mc.count(game.MsgTypeActionChainUpdated) != before || pc.count(game.MsgTypeActionChainUpdated) != 1 {
		t.Fatal("unchanged contest announced")
	}

	applyAndWait(t, master, mc, map[string]any{
		"characterIds": []string{f.attackerID.String()}, "kind": "weakened", "aptitude": "physical", "params": map[string]any{"penalty": 3, "disadvantage": 0},
	})
	chatBarrier(t, master, mc, pc, bc)
	if mc.count(game.MsgTypeActionChainUpdated) != before+1 || pc.count(game.MsgTypeActionChainUpdated) != 2 {
		t.Fatalf("expected one update per reader, got master %d, player %d", mc.count(game.MsgTypeActionChainUpdated)-before, pc.count(game.MsgTypeActionChainUpdated)-1)
	}
	updated := lastChainUpdate(t, "master", mc).Chain.Tests[0]
	if updated.Outcome == nil || updated.Outcome.Total != 14 || updated.Hold == nil || updated.Hold.Grab == nil || updated.Hold.Grab.Total != 16 {
		t.Fatalf("unexpected contest: %+v", updated)
	}
	live := lastOf[game.ActionChainUpdatedPayload](t, pc, game.MsgTypeActionChainUpdated)
	full := reconnectMatchFullState(t, f, player, f.playerUUID)
	if len(full.Chains) != 1 || !reflect.DeepEqual(live.Chain, full.Chains[0].Chain) {
		t.Fatalf("live chain differs from reconnect: %+v vs %+v", live.Chain, full.Chains)
	}
	closeTurnAndWait(t, master, mc)
	f.awaitPersisted(t)
	removed := 0
	for _, w := range lastClose(t, f).StatusEffects {
		if w.Effect.ID == id && w.Delete {
			removed++
		}
	}
	if removed != 1 {
		t.Fatalf("expected a single release, got %d", removed)
	}
}
