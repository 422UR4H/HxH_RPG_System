package game_test

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

// Cada prévia do mestre deve refletir a porta que o PJ acabou de fechar.
// Conferir só a última deixaria passar uma falsa recusa antes dela.
func checkDoorPreviews(t *testing.T, mc *collector, turnID uuid.UUID) {
	t.Helper()
	changed, previews := false, 0
	for _, msg := range mc.snapshotMessages() {
		switch msg.Type {
		case game.MsgTypeWallStateChanged:
			var p game.WallStateChangedPayload
			if err := json.Unmarshal(msg.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.WallID == reachDoorID && !p.Open {
				changed = true
			}
		case game.MsgTypeResolutionUpdate:
			var p game.ResolutionUpdatedPayload
			if err := json.Unmarshal(msg.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.TurnID != turnID {
				continue
			}
			previews++
			want := game.WallResultPayload{WallID: reachDoorID, Kind: "interact", HP: 100, MaxHP: 100}
			if !changed || p.IsSettled || !slices.Equal(p.Walls, []game.WallResultPayload{want}) {
				t.Errorf("preview %d after door change=%v, walls=%+v", previews, changed, p.Walls)
			}
		}
	}
	if previews == 0 {
		t.Error("the master missed the opening preview")
	}
}

// Um segundo com Sangrando 5 deixa uma fração de dano. O teste do PJ
// remove o efeito, desconta 1 PV e recalcula a prévia na abertura.
func TestSecretDoorPreviewAfterBleeding(t *testing.T) {
	for _, command := range []string{"close_then_next", "close_then_pull", "next", "pull", "walk"} {
		t.Run(command, func(t *testing.T) {
			walking := command == "walk"
			f := newClockFixture(t, false, time.Hour, withBystander, withNPCTarget).combatFixture
			seedDoorTransition(t, f, true, false, walking)
			id := f.bleedOn(t, f.attackerID, 5)
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(observer)
			sendWS(t, master, "adjust_clock", map[string]any{"deltaSeconds": 1})
			awaitClockChanged(t, mc, 1)

			request := doorRequest(f.attackerID, "close")
			request["tests"] = []map[string]any{{"skill": "Legerity", "against": id}}
			if walking {
				request["move"] = game.MovePayload{Category: "Shift", Position: [3]int{9, 4, 0}}
			} else {
				sendWS(t, master, "enqueue_action", map[string]any{
					"actorId": f.npcID, "targetId": []string{secondDoorID}, "attack": map[string]any{},
				})
				openNext(t, master, mc)
			}
			sendWS(t, player, "enqueue_action", request)
			chatBarrier(t, player, mc, pc)
			if pc.count(game.MsgTypeActionEnqueued) != 1 {
				t.Fatalf("interaction not queued: %v", errorCodes(t, pc))
			}
			actionID := lastActionQueuedID(t, mc)
			if command == "close_then_next" || command == "close_then_pull" {
				closeTurnAndWait(t, master, mc)
			}
			if command == "pull" || command == "close_then_pull" {
				sendWS(t, master, "pull_action", game.PullActionPayload{ActionID: actionID})
			} else {
				openNext(t, master, mc)
			}
			chatBarrier(t, master, mc, pc, bc)
			opened := lastTurnOpened(t, mc)
			if opened.ActionID != actionID || !slices.Equal(secretNotices(t, pc), []bool{false}) {
				t.Fatalf("missing close on discovery, errors=%v", errorCodes(t, mc))
			}
			if hp := hpChangesFor(t, mc, f.attackerID); len(hp) != 1 || hp[0].HPChange != -1 {
				t.Fatalf("bleeding damage = %+v", hp)
			}
			checkDoorPreviews(t, mc, opened.TurnID)
			for _, c := range []*collector{pc, bc} {
				if c.count(game.MsgTypeResolutionUpdate) != mc.count(game.MsgTypeTurnClosed) {
					t.Error("unexpected player resolution before close")
				}
			}
			before := lastResolutionUpdated(t, mc)
			master, mc, _, state := f.reconnectSight(t, master, f.masterUUID)
			if state.Resolution == nil || state.Resolution.TurnID != opened.TurnID {
				t.Fatal("master reconnected without the current preview")
			}
			if !slices.Equal(state.Resolution.Walls, before.Walls) {
				t.Errorf("preview %+v does not match reconnect %+v", before.Walls, state.Resolution.Walls)
			}
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			if settled := lastResolutionUpdated(t, mc); !settled.IsSettled || !slices.Equal(settled.Walls, before.Walls) {
				t.Errorf("preview %+v does not match close %+v", before.Walls, settled.Walls)
			}
		})
	}
}

// A reação já foi aceita enquanto o banco grava a queda da divisória.
// A prévia da chegada deve incluir a esquiva declarada e a porta fechada.
func TestSecretDoorPreviewKeepsReaction(t *testing.T) {
	f, slow := slowCloseFixture(t)
	seedDoorTransition(t, f, true, false, false)
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(player)
	defer closeLobbySocket(observer)
	sendWS(t, master, "enqueue_action", map[string]any{
		"actorId": f.npcID, "targetId": []string{secondDoorID}, "attack": map[string]any{},
	})
	openNext(t, master, mc)
	request := doorRequest(f.attackerID, "close")
	request["attack"] = map[string]any{}
	request["targetId"] = []string{reachDoorID, f.victimID.String()}
	sendWS(t, player, "enqueue_action", request)
	chatBarrier(t, player, mc, pc)
	if pc.count(game.MsgTypeActionEnqueued) != 1 {
		t.Fatalf("interaction not queued: %v", errorCodes(t, pc))
	}
	actionID := lastActionQueuedID(t, mc)
	entered, unblock := slow.arm()
	release := sync.OnceFunc(unblock)
	defer release()
	sendWS(t, master, "open_next_action", struct{}{})
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("opening never reached persistence")
	}
	sendWS(t, player, "attach_reaction", game.ActionPayload{
		ActorID: f.victimID, ReactToID: actionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
	})
	chatBarrier(t, player, mc, pc)
	if pc.count(game.MsgTypeReactionAttached) != 1 {
		t.Fatalf("reaction not accepted: %v", errorCodes(t, pc))
	}
	reaction := lastReactionAttached(t, pc)
	if got := lastResolutionUpdated(t, mc); got.TurnID == reaction.TurnID {
		t.Errorf("preview before turn_opened: %+v", got.Walls)
	}
	master, mc, _, state := f.reconnectSight(t, master, f.masterUUID)
	if state.Resolution != nil {
		t.Errorf("provisional preview on reconnect: %+v", state.Resolution.Walls)
	}
	release()
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, 2, 2*time.Second) {
		t.Fatalf("missing settlement or preview: %v", messageTypes(mc.snapshotMessages()))
	}
	chatBarrier(t, master, mc, pc, bc)
	got := lastResolutionUpdated(t, mc)
	if got.TurnID != reaction.TurnID || got.IsSettled || len(got.PendingReactions) != 1 ||
		got.PendingReactions[0].ReactionID != reaction.ReactionID || got.PendingReactions[0].Seated {
		t.Errorf("latest reaction missing: %+v", got.PendingReactions)
	}
	if len(got.Walls) != 2 || got.Walls[0].Kind != "attack" || got.Walls[0].Open ||
		got.Walls[1].Kind != "interact" || got.Walls[1].Open || got.Walls[1].Failure != "" {
		t.Errorf("attack and interaction on arrival: %+v", got.Walls)
	}
}
