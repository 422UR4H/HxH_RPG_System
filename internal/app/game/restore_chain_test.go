package game_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/google/uuid"
)

func TestRestoreChargedActionAfterReconnect(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	f.openAttackTurn(t, master, player, mc)
	enqueueChainAttack(t, player, f.victimID, f.attackerID, map[string]any{
		"tests": []map[string]any{{"skill": "Charge", "chargePoints": 8}},
	})
	awaitChainCount(t, "master", mc, 1)
	queued := lastChainUpdate(t, "master", mc)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": queued.Chain.Tests[0].ID, "modifier": 3})
	awaitChainCount(t, "master", mc, 2)
	edited := lastChainUpdate(t, "master", mc)
	h := &restoreTable{f: f, master: master, mc: mc, pc: pc, queued: []uuid.UUID{queued.ActionID}}
	effect := h.paralyze(t)

	_ = player.Close()
	owner := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer owner.Close() //nolint:errcheck
	oc := collectFrom(owner)
	if !oc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("no match_full_state while the action was cancelled")
	}
	before := len(mc.snapshotMessages())
	h.remove(t, effect, true)
	chatBarrier(t, master, mc, oc, bc)
	awaitRestored(t, "owner", oc, h.queued)
	full := reconnectMatchFullState(t, f, owner, f.playerUUID)
	if full.OwnQueue == nil || len(*full.OwnQueue) != 1 || (*full.OwnQueue)[0].ActionID != queued.ActionID {
		t.Fatalf("restored queue = %+v, want action %s", full.OwnQueue, queued.ActionID)
	}
	declared := (*full.OwnQueue)[0].Chain
	want := map[string]any{"chargePoints": float64(8), "id": queued.Chain.Tests[0].ID.String(), "subject": map[string]any{"skill": "Charge"}}
	if declared == nil || len(declared.Tests) != 1 || !reflect.DeepEqual(declared.Tests[0], want) {
		t.Fatalf("ownQueue chain = %+v, want Charge 8", declared)
	}
	assertRestoredChain(t, mc, oc, bc, before, game.MsgTypeActionRestored, declared, edited)
}

func TestRestoreReactionAgainstStatus(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	rt := &reactionTable{hiddenTable: &hiddenTable{f: f, master: master, player: player, mc: mc, pc: pc, bc: bc}}
	effect := rt.applyOnVictim(t, "restrained", map[string]any{
		"params":     map[string]any{"difficulty": map[string]any{"value": 2}},
		"visibility": map[string]any{"mode": "public"},
	})
	f.openAttackTurn(t, master, player, mc)
	sendWS(t, player, "attach_reaction", game.ActionPayload{
		ActorID: f.victimID, ReactToID: lastTurnOpened(t, mc).ActionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
		Tests: []game.ChainTestPayload{{Subject: skilltestwire.Subject{Skill: "Acrobatics"}, Against: &effect}},
	})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatalf("no reaction_attached, errors: %v", errorCodes(t, pc))
	}
	declared := lastReactionAttached(t, pc).Chain
	if declared == nil || len(declared.Tests) != 1 || declared.Tests[0].(map[string]any)["against"] != effect.String() {
		t.Fatalf("reaction declaration = %+v, want against %s", declared, effect)
	}
	awaitChainCount(t, "master", mc, 1)
	preview := lastChainUpdate(t, "master", mc)
	stun := rt.applyOnVictim(t, "stunned", nil)
	// A prévia do mestre deve levar em conta a penalidade aplicada durante a troca.
	rt.applyOnVictim(t, "weakened", map[string]any{
		"aptitude": "physical", "params": map[string]any{"penalty": 3, "disadvantage": 0},
	})
	preview.Chain.Tests[0].Outcome.Total -= 3
	before := len(mc.snapshotMessages())
	rt.removeWithRestore(t, stun)
	assertRestoredChain(t, mc, pc, bc, before, game.MsgTypeReactionRestored, declared, preview)
}

func assertRestoredChain(t *testing.T, mc, owner, bystander *collector, before int, typ game.MessageType, declared *skilltestwire.Chain, master chainMsg) {
	t.Helper()
	var restored *skilltestwire.Chain
	if typ == game.MsgTypeActionRestored {
		restored = restoredOf(t, owner)[0].Chain
	} else {
		reactions := reactionRestoredOf(t, owner)
		if len(reactions) != 1 || reactions[0].ReactionID != master.ActionID {
			t.Fatalf("owner reaction_restored = %+v, want reaction %s", reactions, master.ActionID)
		}
		restored = reactions[0].Chain
	}
	if !reflect.DeepEqual(restored, declared) {
		t.Errorf("owner %s chain = %+v, want original declaration %+v", typ, restored, declared)
	}
	if owner.count(game.MsgTypeActionChainUpdated) != 0 || bystander.count(game.MsgTypeActionChainUpdated) != 0 || bystander.count(typ) != 0 {
		t.Error("a private restoration or preview reached an unauthorized player")
	}
	msgs := mc.snapshotMessages()[before:]
	idx := indexOfMessage(msgs, typ)
	if idx < 0 {
		t.Fatalf("master missing %s", typ)
	}
	if typ == game.MsgTypeActionRestored {
		queued := indexOfMessage(msgs, game.MsgTypeActionQueued)
		if queued <= idx {
			t.Fatalf("master messages = %v, want action_queued after restoration", messageTypes(msgs))
		}
		idx = queued
	}
	if indexOfMessage(msgs, game.MsgTypeActionChainUpdated) <= idx {
		t.Fatalf("master messages = %v, want chain update after restoration", messageTypes(msgs))
	}
	got := lastChainUpdate(t, "master", mc)
	if got.ActionID != master.ActionID || !reflect.DeepEqual(got.TurnID, master.TurnID) || len(got.Chain.Tests) != 1 ||
		got.Chain.Tests[0].ID != master.Chain.Tests[0].ID || !reflect.DeepEqual(got.Chain.Tests[0].Outcome, master.Chain.Tests[0].Outcome) {
		t.Errorf("master preview for %s = %+v, want %s with %+v", got.ActionID, got.Chain.Tests, master.ActionID, master.Chain.Tests[0].Outcome)
	}
}

func TestRestoreRemovedChargeKeepsOnlyOwnerDeclaration(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	m, p, b, mc, pc, bc := f.connectNoBoard(t)
	defer m.Close() //nolint:errcheck
	defer p.Close() //nolint:errcheck
	defer b.Close() //nolint:errcheck
	f.openAttackTurn(t, m, p, mc)
	enqueueChainAttack(t, p, f.victimID, f.attackerID, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 8}}})
	awaitChainCount(t, "master", mc, 1)
	msg := lastChainUpdate(t, "master", mc)
	sendWS(t, m, "remove_chain_test", map[string]any{"testId": msg.Chain.Tests[0].ID})
	awaitChainCount(t, "master", mc, 2)
	h := &restoreTable{f: f, master: m, mc: mc, pc: pc, queued: []uuid.UUID{msg.ActionID}}
	effect := h.paralyze(t)
	before := mc.count(game.MsgTypeActionChainUpdated)
	h.remove(t, effect, true)
	chatBarrier(t, m, mc, pc, bc)
	received := mc.count(game.MsgTypeActionChainUpdated) - before
	full := reconnectMatchFullState(t, f, m, f.masterUUID)
	if received != 0 || len(full.Chains) != 0 {
		t.Fatalf("removed test returned, live updates=%d reconnect=%d", received, len(full.Chains))
	}
	restored := restoredOf(t, pc)
	if len(restored) != 1 || restored[0].Chain == nil || len(restored[0].Chain.Tests) != 1 {
		t.Fatalf("owner lost original declaration: %+v", restored)
	}
}
