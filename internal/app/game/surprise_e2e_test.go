package game_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
)

func TestHiddenAttackPolicyPrivateUpdate(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, third, mc, pc, tc := f.connectNoBoard(t)
	defer func() { _ = master.Close(); _ = player.Close(); _ = third.Close() }()
	f.enqueueAttack(t, player)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("missing attack")
	}
	id := lastActionQueuedID(t, mc)
	payload := map[string]any{"actionId": id, "policy": "keep"}
	sendWS(t, player, "set_hidden_attack_policy", payload)
	awaitSkillTestError(t, "player", pc, "forbidden")
	sendWS(t, master, "set_hidden_attack_policy", map[string]any{"actionId": id})
	awaitSkillTestError(t, "master", mc, "invalid_payload")
	sendWS(t, master, "set_hidden_attack_policy", payload)
	if !mc.await(game.MsgTypeHiddenAttackPolicyUpdated, 2*time.Second) {
		t.Fatal("missing policy update")
	}
	var p struct {
		ActionID uuid.UUID `json:"actionId"`
		Policy   string    `json:"policy"`
	}
	if err := json.Unmarshal(findMessage(t, mc.snapshotMessages(), game.MsgTypeHiddenAttackPolicyUpdated).Payload, &p); err != nil || p.ActionID != id || p.Policy != "keep" {
		t.Fatalf("update %+v: %v", p, err)
	}
	chatBarrier(t, master, mc, pc, tc)
	if pc.count(game.MsgTypeHiddenAttackPolicyUpdated) != 0 || tc.count(game.MsgTypeHiddenAttackPolicyUpdated) != 0 {
		t.Fatal("public policy")
	}
	full := reconnectMatchFullState(t, f, master, f.masterUUID)
	if full.HiddenAttackPolicies[id] != "keep" {
		t.Fatal("master lost choice")
	}
	other := reconnectMatchFullState(t, f, player, f.playerUUID)
	if other.HiddenAttackPolicies != nil {
		t.Fatal("owner saw private choice")
	}
}

func TestSurprisedTargetOnReconnect(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, third, mc, pc, _ := f.connectNoBoard(t)
	defer func() { _ = master.Close(); _ = player.Close(); _ = third.Close() }()
	id := f.openAttackOn(t, player, master, mc)
	f.inRoomLock(t, func() { f.session.SetSurprised(id, f.victimID, true) })
	sendWS(t, master, "set_hidden_attack_policy", map[string]any{"actionId": id, "policy": "remove"})
	awaitSkillTestError(t, "master", mc, "game_error")
	p := game.ActionPayload{ActorID: f.victimID, ReactToID: id, ReactionKind: "dodge", Dodge: &game.DodgePayload{RollCheck: &game.RollCheckPayload{SkillName: enum.Reflex.String()}}}
	sendWS(t, player, "attach_reaction", p)
	awaitSkillTestError(t, "player", pc, "game_error")
	full := reconnectMatchFullState(t, f, player, f.playerUUID)
	if len(full.ReactionOptions) != 1 || full.ReactionOptions[0].ReactToID != id || !slices.Equal(full.ReactionOptions[0].Kinds, []string{"default"}) {
		t.Fatalf("options %+v", full.ReactionOptions)
	}
}
