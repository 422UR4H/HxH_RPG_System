package game_test

import (
	"encoding/json"
	"strings"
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
				before := mc.count(game.MsgTypeActionQueued)
				f.enqueueAttackAt(t, player, f.victimID, f.npcID)
				if !awaitCount(mc, game.MsgTypeActionQueued, before+1, 2*time.Second) {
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

// Ao vivo, a falta de uma CD que o jogador não vê esconde o total do golpe ou da reação, e só ele.
// Quem segura está Escondido: na disputa que passou o jogador lê a CD, mas não quem segurava.
func TestHiddenShortfallHidesTheSettledTotal(t *testing.T) {
	for _, tc := range []struct {
		name           string
		hold, reaction bool
		margin         int
		hides          bool
	}{
		{"hold failed", true, false, -4, true},
		{"hold passed", true, false, 3, false},
		{"hidden difficulty failed", false, false, -4, true},
		{"hidden difficulty passed", false, false, 0, false},
		{"reaction failed", false, true, -4, true},
		{"reaction passed", false, true, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			f.seedHiddenNPC()
			f.setRollSource(faceSource(10))
			master, player, blind, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
			attack := map[string]any{"actorId": f.attackerID, "targetId": []string{f.victimID.String()}, "attack": map[string]any{"hit": map[string]any{}, "damage": map[string]any{}}}
			tests := chainTests("Acrobatics")
			if tc.hold {
				sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "restrained", "params": map[string]any{"by": "character", "holderId": f.npcID.String()}, "visibility": map[string]any{"mode": "public"}})
				awaitStatusCount(t, "master", mc, 1)
				tests = []map[string]any{{"skill": "Force", "against": lastEffectID(t, mc, f.victimID, "restrained")}}
			}
			if !tc.reaction {
				attack["tests"] = tests
			}
			sendWS(t, player, "enqueue_action", attack)
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatalf("attack refused: %v", errorCodes(t, pc))
			}
			id := lastActionQueuedID(t, mc)
			openNext(t, master, mc)
			if tc.reaction {
				sendWS(t, player, "attach_reaction", map[string]any{
					"actorId": f.victimID, "reactToId": id, "reactionKind": "dodge", "tests": tests,
					"dodge": map[string]any{"rollCheck": map[string]any{"skillName": "Reflex"}},
				})
				if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
					t.Fatalf("reaction refused: %v", errorCodes(t, pc))
				}
				chatBarrier(t, master, mc, pc, bc)
				sendWS(t, master, "open_reaction", map[string]any{"reactionId": lastChainUpdate(t, "master", mc).ActionID})
			}
			chatBarrier(t, master, mc, pc, bc)
			ck := lastChainUpdate(t, "master", mc).Chain.Tests[0]
			// Com o turno aberto, o mestre leva o teste à margem do caso (na disputa, pelo total: a CD é
			// a oposição que já caiu).
			edit := map[string]any{"testId": ck.ID, "displayMode": "hidden", "difficulty": map[string]any{"value": ck.Outcome.Total - tc.margin}}
			if tc.hold {
				edit = map[string]any{"testId": ck.ID, "modifier": ck.Hold.Grab.Total + tc.margin - ck.Outcome.Total}
			}
			sendWS(t, master, "edit_chain_test", edit)
			chatBarrier(t, master, mc, pc, bc)
			full := reconnectMatchFullState(t, f, blind, f.bystanderUUID)
			live := lastChainUpdate(t, "owner", pc).Chain.Tests[0]
			if live.Total == nil || (live.Breaks != nil) == tc.hides || live.Hold != nil {
				t.Errorf("owner's test = %+v, want the margin side hidden = %v and never the holder", live, tc.hides)
			}
			raw, err := json.Marshal(full.Chains)
			if err != nil || len(full.Chains) != 1 {
				t.Fatalf("chains on reconnect = %s, %v", raw, err)
			}
			if strings.Contains(string(raw), `"difficulty"`) == tc.hides || strings.Contains(string(raw), f.npcID.String()) {
				t.Errorf("on reconnect the difficulty must hide = %v, and the holder always: %s", tc.hides, raw)
			}
			closeTurnAndWait(t, master, mc)
			for who, c := range map[string]*collector{"master": mc, "owner": pc} {
				if !awaitSettled(c, 2*time.Second) {
					t.Fatalf("%s: missing settled resolution", who)
				}
				res := findSettledResolution(t, c)
				cr := res.Targets[0]
				hides := tc.hides && who == "owner"
				if (res.Action.Total == nil) != (hides && !tc.reaction) || (cr.DodgeTotal == nil) != (hides && tc.reaction) ||
					(cr.Reaction.Total == nil) != (hides && tc.reaction) || (hides && res.Action.Margin != nil) {
					t.Errorf("%s: action %+v, target %+v, reaction %+v, want hidden = %v", who, res.Action, cr, cr.Reaction, hides)
				}
				if !res.Action.IsCritical || len(res.Action.DiceRolled) != 2 {
					t.Errorf("%s: the dice and the critical must stay: %+v", who, res.Action)
				}
			}
		})
	}
}

func TestReplacingSeatedReactionEscapesBeforeGrab(t *testing.T) {
	for _, tc := range []struct {
		name             string
		open, masterTest bool
	}{
		{"open with inherited test", true, true},
		{"open without inherited test", true, false},
		{"closed until turn ends", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			f.setRollSource(faceSource(8))
			master, player, blind, mc, pc, _ := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck

			sendApplyStatus(t, master, map[string]any{
				"characterIds": []string{f.victimID.String()}, "kind": "restrained",
				"params":     map[string]any{"difficulty": map[string]any{"value": 2}},
				"visibility": map[string]any{"mode": "public"},
			})
			awaitStatusCount(t, "master", mc, 1)
			effectID := lastEffectID(t, mc, f.victimID, "restrained")
			sendWS(t, player, "enqueue_action", map[string]any{
				"actorId": f.attackerID, "targetId": []string{f.victimID.String()},
				"attack": map[string]any{"grab": "simple", "hit": map[string]any{}},
			})
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatalf("agarrão fora da fila: %v", errorCodes(t, pc))
			}
			id := lastActionQueuedID(t, mc)
			openNext(t, master, mc)
			if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
				t.Fatal("the master did not receive the opening resolution")
			}
			rid := lastResolutionUpdated(t, mc).Targets[0].Reaction.ReactionID
			sendWS(t, master, "edit_action", map[string]any{
				"actionId": id, "conditions": []map[string]any{{"field": "hit", "modifier": 20}},
			})
			if tc.masterTest {
				sendWS(t, master, "add_chain_test", map[string]any{
					"actionId": rid, "subject": map[string]any{"skill": "Vision"}, "position": 0,
				})
				awaitChainCount(t, "master", mc, 1)
			}
			if tc.open {
				sendWS(t, master, "open_reaction", map[string]any{"reactionId": rid})
				if !mc.await(game.MsgTypeReactionOpened, 2*time.Second) {
					t.Fatalf("reação padrão não abriu: %v", errorCodes(t, mc))
				}
			}
			chatBarrier(t, master, mc)
			sendWS(t, player, "attach_reaction", map[string]any{
				"actorId": f.victimID, "reactToId": id, "reactionKind": "dodge",
				"dodge":          map[string]any{"rollCheck": map[string]any{"skillName": "Reflex"}},
				"grabResistance": "Force", "tests": []map[string]any{{"skill": "Acrobatics", "against": effectID}},
			})
			chatBarrier(t, player, mc, pc)
			if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatalf("reação recusada: %v", errorCodes(t, pc))
			}
			preview := lastResolutionUpdated(t, mc).Targets[0].Grab
			if preview == nil || !preview.Held || preview.AlreadyRestrained == tc.open || preview.ApplyRestraint != tc.open {
				t.Errorf("prévia do agarrão com reação aberta=%t: %+v", tc.open, preview)
			}
			closeTurnAndWait(t, master, mc)
			if !awaitSettled(mc, 2*time.Second) {
				t.Fatal("faltou a resolução final")
			}
			got := findSettledResolution(t, mc).Targets[0].Grab
			if got == nil || !got.Held || got.AlreadyRestrained || !got.ApplyRestraint {
				t.Errorf("agarrão depois da saída: %+v", got)
			}
			f.awaitPersisted(t)
			writes := lastCloseStatusOps(t, f)
			if len(writes) != 2 || !writes[0].Delete || writes[0].Effect.ID != effectID ||
				writes[1].Delete || writes[1].Effect.Params.HolderID == nil || *writes[1].Effect.Params.HolderID != f.attackerID {
				t.Fatalf("esperava a saída do Preso por coisa e o novo vínculo com o atacante: %+v", writes)
			}
		})
	}
}

func TestReplacingOpenReactionTreatsEachCheckOnce(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.setRollSource(faceSource(8))
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "bleeding",
		"params": map[string]any{"intensity": 100}, "visibility": map[string]any{"mode": "public"},
	})
	awaitStatusCount(t, "master", mc, 1)
	id := lastEffectID(t, mc, f.victimID, "bleeding")
	f.openAttackTurn(t, master, player, mc)
	if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("the master did not receive the opening resolution")
	}
	rid := lastResolutionUpdated(t, mc).Targets[0].Reaction.ReactionID
	sendWS(t, master, "add_chain_test", map[string]any{
		"actionId": rid, "subject": map[string]any{"skill": "Vision"}, "position": 0, "against": id,
	})
	awaitChainCount(t, "master", mc, 1)
	sendWS(t, master, "open_reaction", map[string]any{"reactionId": rid})
	awaitStatusCount(t, "master", mc, 2)
	checkIntensity := func(want int) {
		t.Helper()
		es := lastStatusUpdate(t, mc).StatusEffects
		if len(es) != 1 || es[0].Params.Intensity == nil || *es[0].Params.Intensity != want {
			t.Errorf("esperava intensidade %d após o tratamento, recebi %+v", want, es)
		}
	}
	checkIntensity(84)
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: f.victimID, ReactToID: lastTurnOpened(t, mc).ActionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
		Tests: []game.ChainTestPayload{{Subject: skilltestwire.Subject{Skill: "Acrobatics"}, Against: &id}},
	})
	chatBarrier(t, player, mc, pc)
	checkIntensity(68)
	sendWS(t, master, "open_reaction", map[string]any{"reactionId": lastReactionAttached(t, pc).ReactionID})
	if !awaitCount(mc, game.MsgTypeReactionOpened, 2, 2*time.Second) {
		t.Fatalf("reação não reabriu: %v", errorCodes(t, mc))
	}
	closeTurnAndWait(t, master, mc)
	f.awaitPersisted(t)
	writes := lastCloseStatusOps(t, f)
	if len(writes) != 2 || writes[0].Effect.Params.Intensity != 84 || writes[1].Effect.Params.Intensity != 68 {
		t.Fatalf("esperava um desconto por teste, recebi %+v", writes)
	}
}

func TestReactionReleaseStaysOnOriginalTurnDuringConcurrentPull(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.setRollSource(faceSource(8))
	m, p, b, mc, pc, bc := f.connectNoBoard(t)
	defer m.Close() //nolint:errcheck
	defer p.Close() //nolint:errcheck
	defer b.Close() //nolint:errcheck
	sendApplyStatus(t, m, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "restrained", "params": map[string]any{"difficulty": map[string]any{"value": 2}}, "visibility": map[string]any{"mode": "public"}})
	awaitStatusCount(t, "master", mc, 1)
	eff := lastEffectID(t, mc, f.victimID, "restrained")
	turn := f.openAttackTurn(t, m, p, mc)
	action := lastTurnOpened(t, mc).ActionID
	awaitCount(mc, "resolution_updated", 1, 2*time.Second)
	rid := lastResolutionUpdated(t, mc).Targets[0].Reaction.ReactionID
	sendWS(t, m, "open_reaction", map[string]any{"reactionId": rid})
	if !mc.await(game.MsgTypeReactionOpened, 2*time.Second) {
		t.Fatal("not opened")
	}
	f.enqueueAttackAt(t, m, f.npcID, f.attackerID)
	if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatalf("queue failed %v", errorCodes(t, mc))
	}
	next := lastActionQueuedID(t, mc)
	chatBarrier(t, m, mc, pc, bc)
	r, _ := f.hub.GetRoom(f.matchUUID)
	unlock := r.PauseResolutionForTest()
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	sendWS(t, p, "attach_reaction", map[string]any{"actorId": f.victimID, "reactToId": action, "reactionKind": "dodge", "dodge": map[string]any{}, "tests": []map[string]any{{"skill": "Acrobatics", "against": eff}}})
	wait := func(fn func() bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
			ok := false
			f.inRoomLock(t, func() { ok = fn() })
			if ok {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timeout %v", errorCodes(t, mc))
	}
	// A confirmação e a corrente precisam entrar na fila de saída antes que
	// o mestre possa anunciar uma edição ou a abertura do turno seguinte.
	if !mc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal("missing reaction acknowledgement")
	}
	awaitChainCount(t, "master", mc, 1)
	messages := mc.snapshotMessages()
	if indexOfMessage(messages, game.MsgTypeActionChainUpdated) < indexOfMessage(messages, game.MsgTypeReactionAttached) {
		t.Fatal("reaction chain published before its acknowledgement")
	}
	sendWS(t, m, "pull_action", game.PullActionPayload{ActionID: next})
	wait(func() bool { return f.session.CurrentTurnID() != turn })
	unlock()
	unlock = nil
	f.awaitPersistedTurn(t, turn)
	chatBarrier(t, p, mc, pc, bc)
	chatBarrier(t, m, mc, pc, bc)
	first := lastCloseStatusOps(t, f)
	if len(first) != 1 || first[0].Effect.ID != eff || !first[0].Delete {
		t.Fatalf("missing release on first turn: %+v", first)
	}
	second := lastTurnOpened(t, mc).TurnID
	closeTurnAndWait(t, m, mc)
	f.awaitPersistedTurn(t, second)
	for _, w := range lastCloseStatusOps(t, f) {
		if w.Effect.ID == eff {
			t.Fatal("release leaked to next turn")
		}
	}
}
