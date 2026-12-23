package game_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/google/uuid"
)

// O `against` chega pelo fio (fase 3 dos testes, PR 2, E12): o jogador manda um teste da
// corrente contra um efeito de status, e a sala só aceita o efeito que o remetente vê agora —
// um efeito que ele não vê é recusado como se não existisse.

// lastEffectID lê, do último status_effects_updated do mestre sobre o personagem, o id do
// efeito do tipo pedido.
func lastEffectID(t *testing.T, c *collector, charID uuid.UUID, kind string) uuid.UUID {
	t.Helper()
	msgs := c.snapshotMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type != game.MsgTypeStatusEffectsUpdated {
			continue
		}
		var p game.StatusEffectsUpdatedPayload
		if err := json.Unmarshal(msgs[i].Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.CharacterID != charID {
			continue
		}
		for _, e := range p.StatusEffects {
			if e.Kind == kind {
				return e.ID
			}
		}
	}
	t.Fatalf("no %s effect on %s in the master's status_effects_updated", kind, charID)
	return uuid.Nil
}

func TestChainAgainstOverTheWire(t *testing.T) {
	t.Run("an effect the sender does not see is refused as missing", func(t *testing.T) {
		f := newSkillTestFixture(t, nil, nil)
		master, player, blind, mc, pc, _ := f.connectNoBoard(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		defer blind.Close()  //nolint:errcheck

		// Listado só para o terceiro jogador: o dono do atacante não o vê.
		sendApplyStatus(t, master, map[string]any{
			"characterIds": []string{f.victimID.String()}, "kind": "bleeding",
			"visibility": map[string]any{"mode": "players", "playerIds": []string{f.bystanderUUID.String()}},
		})
		if !awaitCount(mc, game.MsgTypeStatusEffectsUpdated, 1, 2*time.Second) {
			t.Fatalf("apply never reached the master; errors: %v", errorCodes(t, mc))
		}
		id := lastEffectID(t, mc, f.victimID, "bleeding")

		enqueueChainAttack(t, player, f.attackerID, f.victimID, map[string]any{
			"tests": []map[string]any{{"skill": "Force", "against": id.String()}},
		})
		e := awaitBlockedError(t, pc, "skill_test_invalid")
		if e.Message != "Esse efeito não existe." {
			t.Fatalf("refusal = %q, want the missing-effect sentence", e.Message)
		}
		if n := pc.count(game.MsgTypeActionEnqueued); n != 0 {
			t.Fatalf("got %d action_enqueued, want the refusal only", n)
		}
	})

	t.Run("a reaction against an effect the sender does not see is refused as missing", func(t *testing.T) {
		f := newSkillTestFixture(t, nil, nil)
		master, player, blind, mc, pc, _ := f.connectNoBoard(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		defer blind.Close()  //nolint:errcheck

		sendApplyStatus(t, master, map[string]any{
			"characterIds": []string{f.victimID.String()}, "kind": "bleeding",
			"visibility": map[string]any{"mode": "players", "playerIds": []string{f.bystanderUUID.String()}},
		})
		if !awaitCount(mc, game.MsgTypeStatusEffectsUpdated, 1, 2*time.Second) {
			t.Fatalf("apply never reached the master; errors: %v", errorCodes(t, mc))
		}
		id := lastEffectID(t, mc, f.victimID, "bleeding")
		f.openAttackTurn(t, master, player, mc)
		actionID := lastTurnOpened(t, mc).ActionID

		sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
			ActorID: f.victimID, ReactToID: actionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
			Tests: []game.ChainTestPayload{{Subject: skilltestwire.Subject{Skill: "Force"}, Against: &id}},
		})
		e := awaitBlockedError(t, pc, "skill_test_invalid")
		if e.Message != "Esse efeito não existe." {
			t.Fatalf("refusal = %q, want the missing-effect sentence", e.Message)
		}
		if n := pc.count(game.MsgTypeReactionAttached); n != 0 {
			t.Fatalf("got %d reaction_attached, want the refusal only", n)
		}
	})

	t.Run("a public effect is accepted", func(t *testing.T) {
		f := newSkillTestFixture(t, nil, nil)
		master, player, blind, mc, pc, _ := f.connectNoBoard(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		defer blind.Close()  //nolint:errcheck

		sendApplyStatus(t, master, map[string]any{
			"characterIds": []string{f.victimID.String()}, "kind": "bleeding",
			"visibility": map[string]any{"mode": "public"},
		})
		if !awaitCount(mc, game.MsgTypeStatusEffectsUpdated, 1, 2*time.Second) {
			t.Fatalf("apply never reached the master; errors: %v", errorCodes(t, mc))
		}
		id := lastEffectID(t, mc, f.victimID, "bleeding")

		enqueueChainAttack(t, player, f.attackerID, f.victimID, map[string]any{
			"tests": []map[string]any{{"skill": "Force", "against": id.String()}},
		})
		if !awaitCount(pc, game.MsgTypeActionEnqueued, 1, 2*time.Second) {
			t.Fatalf("no action_enqueued; errors: %v", errorCodes(t, pc))
		}
	})
}

func TestEscapeHoldOverTheWire(t *testing.T) {
	for _, verb := range []string{"close_turn", "open_next_action", "pull_action"} {
		t.Run(verb, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			master, player, blind, mc, pc, _ := f.connectNoBoard(t)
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
			sendWS(t, player, "enqueue_action", map[string]any{"actorId": f.attackerID, "tests": []map[string]any{{"skill": "Force", "against": id}}})
			awaitChainCount(t, "master", mc, 1)
			first := lastChainUpdate(t, "master", mc).Chain.Tests[0]
			if first.Hold == nil || first.Hold.Grab != nil {
				t.Fatalf("unexpected preview: %+v", first.Hold)
			}
			sendWS(t, master, "edit_chain_test", map[string]any{"testId": first.ID, "modifier": 100})
			awaitChainCount(t, "master", mc, 2)
			sendWS(t, master, "open_next_action", struct{}{})
			awaitChainCount(t, "player", pc, 1)
			awaitChainCount(t, "master", mc, 3)
			if got := lastChainUpdate(t, "master", mc).Chain.Tests[0].Hold; got == nil || got.Grab == nil {
				t.Fatal("missing opposition")
			}
			awaitStatusCount(t, "master", mc, 2)
			var payload any = game.CloseTurnPayload{Confirm: true}
			switch verb {
			case "pull_action":
				f.enqueueAttackAt(t, player, f.victimID, f.npcID)
				if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
					t.Fatal("second action not queued")
				}
				payload = game.PullActionPayload{ActionID: lastActionQueuedID(t, mc)}
			case "open_next_action":
				payload = struct{}{}
			}
			sendWS(t, master, verb, payload)
			if !pc.await(game.MsgTypeTurnClosed, 2*time.Second) {
				t.Fatal("missing close")
			}
			f.awaitPersisted(t)
			writes := lastCloseStatusOps(t, f)
			if len(writes) != 1 || !writes[0].Delete || writes[0].Effect.ID != id {
				t.Fatal("expected a single release")
			}
		})
	}
}

func TestHiddenOppositionCutsHitDiceWhenSettling(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.seedHiddenNPC()
	f.setRollSource(faceSource(10))
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "restrained", "params": map[string]any{"by": "character", "holderId": f.npcID.String()}, "visibility": map[string]any{"mode": "public"}})
	awaitStatusCount(t, "master", mc, 1)
	id := lastEffectID(t, mc, f.victimID, "restrained")
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID, "targetId": []string{f.victimID.String()}, "attack": map[string]any{"hit": map[string]any{}, "damage": map[string]any{}},
		"tests": []map[string]any{{"skill": "Force", "against": id}},
	})
	awaitChainCount(t, "master", mc, 1)
	first := lastChainUpdate(t, "master", mc).Chain.Tests[0]
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": first.ID, "modifier": 100})
	awaitChainCount(t, "master", mc, 2)
	sendWS(t, master, "open_next_action", struct{}{})
	awaitChainCount(t, "player", pc, 1)
	closeTurnAndWait(t, master, mc)
	for _, c := range []*collector{mc, pc} {
		if !awaitSettled(c, 2*time.Second) {
			t.Fatal("missing settled resolution")
		}
		res := findSettledResolution(t, c)
		hit := res.Action
		if c == pc && len(res.Targets) > 0 && res.Targets[0].CriticalDamage {
			t.Error("critical damage disclosed the hit dice")
		}
		if hit.Total == 0 || hit.IsCritical != (c == mc) || (len(hit.DiceRolled) > 0) != (c == mc) {
			t.Errorf("master %t hit %+v", c == mc, hit)
		}
	}
}
