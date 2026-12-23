package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
)

func TestReleaseHoldOverTheWire(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hidden bool
		npc    bool
	}{
		{name: "a hidden restraint is refused as missing", hidden: true},
		{name: "the release is announced on opening and saved on closing"},
		{name: "the master releases a restraint through its NPC holder", npc: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			master, player, blind, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck

			actor, sender, collectorOfSender := f.attackerID, player, pc
			if tc.npc {
				actor, sender, collectorOfSender = f.npcID, master, mc
			}
			visibility := map[string]any{"mode": "public"}
			if tc.hidden {
				visibility = map[string]any{"mode": "players", "playerIds": []string{f.bystanderUUID.String()}}
			}
			sendApplyStatus(t, master, map[string]any{
				"characterIds": []string{f.victimID.String()}, "kind": "restrained",
				"params":     map[string]any{"by": "character", "holderId": actor.String()},
				"visibility": visibility,
			})
			awaitStatusCount(t, "master", mc, 1)
			id := lastEffectID(t, mc, f.victimID, "restrained")
			sendWS(t, sender, "enqueue_action", map[string]any{"actorId": actor, "releaseEffectId": id})
			if tc.hidden {
				e := awaitBlockedError(t, pc, "skill_test_invalid")
				if e.Message != "Esse efeito não existe." {
					t.Fatalf("refusal = %q", e.Message)
				}
				return
			}
			if !awaitCount(collectorOfSender, game.MsgTypeActionEnqueued, 1, 2*time.Second) {
				t.Fatalf("enqueue errors: %v", errorCodes(t, collectorOfSender))
			}
			sendWS(t, master, "open_next_action", struct{}{})
			awaitStatusCount(t, "master", mc, 2)
			if len(lastStatusUpdate(t, mc).StatusEffects) != 0 {
				t.Fatal("restraint still active")
			}
			for _, c := range []*collector{mc, pc, bc} {
				if !awaitCount(c, game.MsgTypeTurnOpened, 1, 2*time.Second) {
					t.Fatal("turn did not open")
				}
				got := lastTurnOpened(t, c).Action.ReleaseEffectID
				if c != mc && c != collectorOfSender {
					if got != nil {
						t.Fatal("effect id leaked to observer")
					}
				} else if got == nil || *got != id {
					t.Fatalf("release id = %v, want %v", got, id)
				}
			}
			closeTurnAndWait(t, master, mc)
			writes := lastCloseStatusOps(t, f)
			if len(writes) != 1 || !writes[0].Delete || writes[0].Effect.ID != id ||
				writes[0].Event == nil || writes[0].Event.ActionID == nil || *writes[0].Event.ActionID != lastTurnOpened(t, mc).ActionID {
				t.Fatalf("writes = %+v", writes)
			}
		})
	}
}
