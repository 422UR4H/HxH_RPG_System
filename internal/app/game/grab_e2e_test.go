package game_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
)

func TestGrabTurnClose(t *testing.T) {
	for _, verb := range []string{"close_turn", "open_next_action", "pull_action"} {
		t.Run(verb, func(t *testing.T) {
			f := newStatusFixture(t)
			f.seedStatusBoard(t, statusNPCInSight)
			f.setRollSource(faceSource(8))
			master, player, observer, mc, pc, _ := f.connectTable(t)
			defer master.Close()   //nolint:errcheck
			defer player.Close()   //nolint:errcheck
			defer observer.Close() //nolint:errcheck
			sendWS(t, player, "enqueue_action", map[string]any{
				"actorId": f.attackerID, "targetId": []string{f.npcID.String()}, "speed": map[string]any{"rollCheck": map[string]any{"skillName": "Legerity"}},
				"attack": map[string]any{"grab": "simple", "hit": map[string]any{}},
			})
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatal("grab missing from queue")
			}
			id := lastActionQueuedID(t, mc)
			sendWS(t, master, "open_next_action", struct{}{})
			await := func(n int) game.ResolutionUpdatedPayload {
				t.Helper()
				if !awaitCount(mc, game.MsgTypeResolutionUpdate, n, 2*time.Second) {
					t.Fatalf("missing preview %d: %v", n, messageTypes(mc.snapshotMessages()))
				}
				return lastResolutionUpdated(t, mc)
			}
			first := await(1)
			if first.Action.SkillName != "Quickness" || first.Targets[0].Grab == nil {
				t.Fatalf("first preview: %+v", first)
			}
			sendWS(t, master, "edit_action", map[string]any{"actionId": id, "hitSkill": "Accuracy", "conditions": []map[string]any{{"field": "hit", "modifier": 20}}})
			await(2)
			sendWS(t, master, "attach_reaction", map[string]any{"actorId": f.npcID, "reactToId": id, "reactionKind": "dodge", "dodge": map[string]any{"rollCheck": map[string]any{"skillName": "Reflex"}}, "grabResistance": "Sneak"})
			preview := await(3)
			g := preview.Targets[0].Grab
			if preview.Action.SkillName != "Accuracy" || !g.Held || !g.ApplyRestraint || g.ResistanceSkill != "Sneak" || g.Resistance.Total != g.Grab.Total || preview.Targets[0].ProjectedDamage != 0 {
				t.Fatalf("expected tied grab: %+v", g)
			}
			sendWS(t, master, "edit_action", map[string]any{"actionId": id, "vetoRestraint": true})
			if veto := await(4).Targets[0].Grab; !veto.Vetoed || veto.ApplyRestraint {
				t.Fatal("ignored veto")
			}
			sendWS(t, master, "edit_action", map[string]any{"actionId": id, "vetoRestraint": false})
			if !reflect.DeepEqual(await(5).Targets[0].Grab, g) || pc.count(game.MsgTypeResolutionUpdate) > 0 || len(statusUpdates(t, mc)) > 0 {
				t.Fatal("changed or disclosed preview")
			}
			var payload any = struct{}{}
			switch verb {
			case "close_turn":
				payload = game.CloseTurnPayload{Confirm: true}
			case "pull_action":
				f.enqueueAttackAt(t, player, f.victimID, f.npcID)
				if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
					t.Fatal("second action not queued")
				}
				payload = game.PullActionPayload{ActionID: lastActionQueuedID(t, mc)}
			}
			sendWS(t, master, verb, payload)
			if !pc.await(game.MsgTypeTurnClosed, 2*time.Second) || !awaitSettled(pc, 2*time.Second) {
				t.Fatal("missing close")
			}
			visible := findSettledResolution(t, pc).Targets[0].Grab
			if visible == nil || !visible.Held || visible.Grab != nil || visible.GrabTotal == nil || *visible.GrabTotal != g.Grab.Total || visible.ApplyRestraint || visible.Resistance != nil {
				t.Fatalf("player view %+v", visible)
			}
			awaitStatusCount(t, "master", mc, 1)
			update := lastStatusUpdate(t, mc)
			assertKinds(t, "master", update.StatusEffects, "restrained")
			if h := update.StatusEffects[0].Params.HolderID; h == nil || *h != f.attackerID {
				t.Fatal("wrong holder")
			}
			f.awaitPersisted(t)
			data := f.roundRepo.closeData()[0]
			if len(data.StatusEffects) != 1 || len(data.StatusBars) != 0 || len(data.Automatic.Tests) != 0 {
				t.Fatal("tie must persist exactly one restraint and no damage")
			}
		})
	}
}

func TestGrabHolderVisibility(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(&fakeStatusEffectStore{}))
	f.setRollSource(faceSource(8))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	h := hiddenTable{f: f, master: master, player: player, blind: blind, mc: mc, pc: pc, bc: bc}
	h.hide(t, f.npcID, nil)
	sendWS(t, master, "enqueue_action", map[string]any{"actorId": f.npcID, "targetId": []string{f.victimID.String()}, "attack": map[string]any{"grab": "simple", "hit": map[string]any{}}})
	h.openNext(t)
	closeTurnAndWait(t, master, mc)
	f.awaitPersisted(t)
	writes := lastClose(t, f).StatusEffects
	if len(writes) != 1 || writes[0].Event == nil || writes[0].Event.HolderViewers == nil || len(writes[0].Event.HolderViewers) != 0 {
		t.Fatalf("expected an explicit empty holder audience in turn writes: %+v", writes)
	}
	for who, c := range map[string]*collector{"master": mc, "owner": pc, "observer": bc} {
		if !awaitSettled(c, 2*time.Second) {
			t.Fatalf("%s: no settlement", who)
		}
		chatBarrier(t, master, c)
		got := findSettledResolution(t, c).Targets[0]
		if (got.Grab != nil) != (who == "master") {
			t.Fatalf("%s: unexpected contest %+v", who, got.Grab)
		}
		u := lastStatusUpdate(t, c)
		if u.CharacterID != f.victimID || (u.StatusEffects[0].Params.HolderID != nil) != (who == "master") {
			t.Fatalf("%s: wrong holder visibility %+v", who, u)
		}
	}
}

func TestGrabEditedTargetVisibility(t *testing.T) {
	h := newHiddenTable(t)
	hidden := h.hide(t, h.f.npcID, nil)
	sendWS(t, h.player, "enqueue_action", map[string]any{"actorId": h.f.attackerID, "targetId": []string{h.f.victimID.String()}, "attack": map[string]any{"grab": "targeted", "hit": map[string]any{}}})
	h.openNext(t)
	sendWS(t, h.master, "edit_action", map[string]any{"actionId": lastActionQueuedID(t, h.mc), "targetIds": []string{h.f.npcID.String()}})
	if !h.mc.await(game.MsgTypeActionEdited, 2*time.Second) {
		t.Fatal("target edit failed")
	}
	closeTurnAndWait(t, h.master, h.mc)
	if got := lastClose(t, h.f).ActionHiddenFrom[h.f.npcID]; got.Effect != hidden || got.TargetedAt.IsZero() {
		t.Fatalf("missing concealment after retargeting: %+v", got)
	}
}

func TestGrabCrushAndReconnect(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	f.setRollSource(faceSource(8))
	master, player, observer, mc, pc, _ := f.connectTable(t)
	defer master.Close()   //nolint:errcheck
	defer player.Close()   //nolint:errcheck
	defer observer.Close() //nolint:errcheck
	sendWS(t, player, "enqueue_action", map[string]any{"actorId": f.attackerID, "targetId": []string{f.npcID.String()}, "attack": map[string]any{"grab": "targeted", "hit": map[string]any{}}})
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("grab not queued")
	}
	id := lastActionQueuedID(t, mc)
	sendWS(t, master, "open_next_action", struct{}{})
	if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("missing preview")
	}
	sendWS(t, master, "attach_reaction", map[string]any{"actorId": f.npcID, "reactToId": id, "reactionKind": "nothing"})
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, 2, 2*time.Second) {
		t.Fatal("missing updated preview")
	}
	preview := lastResolutionUpdated(t, mc).Targets[0]
	if preview.ProjectedDamage != 4 || preview.Stun == nil || preview.Stun.FinalDamage != 4 {
		t.Fatalf("preview %+v", preview)
	}
	f.enqueueMoveAttackFrom(t, master, f.npcID, f.attackerID, "Sword", [3]int{0, 0, 0}, [3]int{1, 0, 0})
	if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal("move not queued")
	}
	closeTurnAndWait(t, master, mc)
	if !awaitSettled(pc, 2*time.Second) || !awaitSettled(mc, 2*time.Second) {
		t.Fatal("not settled")
	}
	types := messageTypes(mc.snapshotMessages())
	end := slices.Index(types, game.MsgTypeTurnClosed)
	for _, typ := range []game.MessageType{game.MsgTypeActionCancelled, game.MsgTypeStatusEffectsUpdated, game.MsgTypeCharacterHpChanged, game.MsgTypeAutomaticTests} {
		if i := slices.Index(types, typ); i < 0 || i > end {
			t.Fatalf("expected %s before close: %v", typ, types)
		}
	}
	data := lastClose(t, f)
	if len(data.CancelledActions) != 1 || len(data.StatusEffects) != 1 || len(data.Automatic.Tests) != 1 || len(data.StatusBars) != 1 {
		t.Fatal("wrong number of writes")
	}
	state := f.reconnectFullState(t, master, f.masterUUID)
	assertKinds(t, "master", state[f.npcID], "restrained")
}
