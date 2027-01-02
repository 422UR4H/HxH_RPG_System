package game_test

import (
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

// Uma recusa que independe dos dados e da cobrança deixa o segundo para o tick.
func TestE2E_ElapsedRefused(t *testing.T) {
	for _, tc := range []struct {
		name, code string
	}{
		{"missing batch", "skill_test_not_found"},
		{"swap not requested", "skill_test_state"},
		{"unknown character", "unknown_character"},
		{"duplicate character", "skill_test_invalid"},
		{"stealth audience", "invalid_payload"},
		{"wrong owner", "forbidden"},
		{"bad position", "skill_test_invalid"},
		{"bad alias", "status_effect_invalid"},
		{"bad difficulty", "skill_test_invalid"},
		{"failure audience", "status_effect_invalid"},
		{"apply audience", "status_effect_invalid"},
		{"edit audience", "status_effect_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newElapsedTable(t)
			bleeding := f.bleed(t)
			sender, recipient := f.masterConn, f.master
			verb, payload := "request_skill_test", skillRequest(5, f.victimID)
			audience := map[string]any{"mode": "players", "playerIds": []uuid.UUID{uuid.New()}}
			status := map[string]any{"kind": "restrained", "visibility": audience, "params": map[string]any{"difficulty": map[string]any{"dice": []int{10}}}}
			switch tc.name {
			case "missing batch":
				verb, payload = "conclude_skill_test_batch", map[string]any{"batchId": uuid.New(), "rollMissing": true}
			case "swap not requested", "wrong owner":
				sendRequestSkillTest(t, f.masterConn, payload)
				awaitSkillTestCount(t, "owner", f.owner, 1)
				id := lastSkillTestUpdate(t, "owner", f.owner).Batch.Tests[0].ID
				if tc.name == "wrong owner" {
					sender, recipient = f.other, f.bystander
					verb, payload = "roll_skill_test", map[string]any{"testId": id}
				} else {
					verb, payload = "decide_skill_test_swap", map[string]any{"testId": id, "decision": "accept"}
				}
			case "unknown character":
				payload = skillRequest(5, uuid.New())
			case "duplicate character":
				payload = skillRequest(5, f.victimID, f.victimID)
			case "stealth audience":
				intent := attemptPayload(f.victimID)
				intent["stealth"] = true
				sendWS(t, f.playerConn, "enqueue_action", intent)
				if !f.master.await(game.MsgTypeActionQueued, 2*time.Second) {
					t.Fatalf("stealth not enqueued: %v", errorCodes(t, f.owner))
				}
				openNext(t, f.masterConn, f.master)
				awaitClockChanged(t, f.owner, 1)
				awaitStatusCount(t, "master", f.master, 2)
				hidden := lastEffectID(t, f.master, f.victimID, "hidden")
				verb, payload = "edit_status_effect", map[string]any{"statusEffectId": hidden, "visibility": map[string]any{"mode": "owner"}}
			case "bad position":
				f.openAttackTurn(t, f.masterConn, f.playerConn, f.master)
				awaitClockChanged(t, f.owner, 1)
				verb, payload = "add_chain_test", map[string]any{"actionId": lastTurnOpened(t, f.master).ActionID, "subject": map[string]any{"skill": "Force"}, "position": 99, "against": bleeding}
			case "bad alias":
				verb, payload = "edit_status_effect", map[string]any{"statusEffectId": bleeding, "alias": strings.Repeat("x", 1024)}
			case "bad difficulty":
				payload = skillRequest(1000, f.victimID)
			case "failure audience":
				payload["failure"] = map[string]any{"statuses": []map[string]any{status}}
			case "apply audience":
				verb, payload = "apply_status_effect", status
				payload["characterIds"] = []uuid.UUID{f.victimID}
			case "edit audience":
				verb, payload = "edit_status_effect", map[string]any{"statusEffectId": bleeding, "visibility": audience}
			}

			f.betweenTicks(t)
			dice := &scriptedFaces{}
			f.inRoomLock(t, func() { f.setRollSource(dice) })
			sendWS(t, sender, verb, payload)
			awaitSkillTestError(t, "sender", recipient, tc.code)
			chatBarrier(t, sender, f.master, f.owner, f.bystander)
			f.checkElapsed(t, 0, 0)
			f.inRoomLock(t, func() {
				if dice.overran {
					t.Error("refused command consumed a die")
				}
			})
			if len(f.repo.chargeWrites()) != 0 {
				t.Error("refused command wrote the elapsed second")
			}
			for _, c := range []*collector{f.master, f.owner, f.bystander} {
				if len(hpChangesFor(t, c, f.attackerID)) != 0 {
					t.Error("refused command announced HP")
				}
			}

			f.now.advance(500 * time.Millisecond)
			f.room.ChargeRealTimeForTest()
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			f.checkElapsed(t, 1, 1)
			if len(f.repo.chargeWrites()) != 1 || len(hpChangesFor(t, f.bystander, f.attackerID)) != 0 {
				t.Fatal("expected one write and no private HP for the bystander")
			}
			for _, c := range []*collector{f.master, f.owner} {
				if got := hpChangesFor(t, c, f.attackerID); len(got) != 1 || got[0].HPChange != -1 {
					t.Errorf("HP after next tick = %v", got)
				}
			}
		})
	}
}

func TestE2E_ElapsedPreflightConsumesNoDice(t *testing.T) {
	f := newElapsedTable(t)
	f.bleed(t)
	f.betweenTicks(t)
	dice := &scriptedFaces{faces: []int{3, 4, 5}}
	f.inRoomLock(t, func() { f.setRollSource(dice) })
	check := func(n int) {
		t.Helper()
		chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
		f.checkElapsed(t, n, n)
		f.inRoomLock(t, func() {
			if dice.i != n || dice.overran {
				t.Fatalf("consumed %d dice, overrun %t, want %d", dice.i, dice.overran, n)
			}
		})
	}
	difficulty := map[string]any{"dice": []int{10}}
	params := map[string]any{"difficulty": difficulty}
	sendApplyStatus(t, f.masterConn, map[string]any{"characterIds": []uuid.UUID{f.victimID}, "kind": "restrained", "params": params})
	awaitStatusCount(t, "master", f.master, 2)
	check(1)
	id := lastEffectID(t, f.master, f.victimID, "restrained")

	f.now.advance(time.Second)
	sendWS(t, f.masterConn, "edit_status_effect", map[string]any{"statusEffectId": id, "params": params})
	awaitStatusCount(t, "master", f.master, 3)
	check(2)

	f.now.advance(time.Second)
	req := skillRequest(5, f.victimID)
	req["difficulty"] = difficulty
	sendRequestSkillTest(t, f.masterConn, req)
	awaitSkillTestCount(t, "owner", f.owner, 1)
	check(3)
}
