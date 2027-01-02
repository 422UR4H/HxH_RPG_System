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
		{"closed turn", "game_error"},
		{"empty queue after close", "game_error"},
		{"open main action as reaction", "game_error"},
		{"wrong treatment target", "skill_test_invalid"},
		{"too many reaction tests", "skill_test_invalid"},
		{"counterattack against self", "game_error"},
		{"counterattack against self with recovery", "game_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newElapsedTable(t)
			bleeding := f.bleed(t)
			sender, recipient := f.masterConn, f.master
			verb, payload := "request_skill_test", skillRequest(5, f.victimID)
			audience := map[string]any{"mode": "players", "playerIds": []uuid.UUID{uuid.New()}}
			status := map[string]any{"kind": "restrained", "visibility": audience, "params": map[string]any{"difficulty": map[string]any{"dice": []int{10}}}}
			switch tc.name {
			case "closed turn", "empty queue after close", "open main action as reaction":
				f.openAttackTurn(t, f.masterConn, f.playerConn, f.master)
				awaitClockChanged(t, f.owner, 1)
				if tc.name != "open main action as reaction" {
					verb, payload = "close_turn", map[string]any{"confirm": true}
					sendWS(t, sender, verb, payload)
					if !f.master.await(game.MsgTypeTurnClosed, 2*time.Second) {
						t.Fatal("turn did not close")
					}
					if tc.name == "empty queue after close" {
						verb, payload = "open_next_action", nil
					}
				} else {
					id := lastTurnOpened(t, f.master).ActionID
					sendWS(t, sender, "add_chain_test", map[string]any{"actionId": id, "subject": map[string]any{"skill": "Force"}, "position": 0})
					awaitChainCount(t, "master", f.master, 1)
					verb, payload = "open_reaction", map[string]any{"reactionId": id}
				}
			case "counterattack against self", "counterattack against self with recovery":
				_, action := f.openDefaultForBleeding(t)
				attack := map[string]any{}
				if tc.name == "counterattack against self with recovery" {
					attack["weapon"] = "Sword"
					f.stunnedOn(t, f.bystanderID, 1)
				}
				sender, recipient = f.playerConn, f.owner
				verb, payload = "attach_reaction", map[string]any{
					"actorId": f.attackerID, "reactToId": action, "reactionKind": "counterattack",
					"attack": attack, "targetId": []uuid.UUID{f.attackerID},
					"tests": []map[string]any{{"skill": "Force", "against": bleeding}},
				}
			case "wrong treatment target", "too many reaction tests":
				prone, action := f.openDefaultForBleeding(t)
				target, count := prone, 1
				if tc.name == "too many reaction tests" {
					target, count = bleeding, 11
				}
				sender, recipient = f.playerConn, f.owner
				verb, payload = "attach_reaction", f.dodgeWithTests(action, target, count)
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
				if c.count(game.MsgTypeAutomaticTests) != 0 {
					t.Error("refused command announced a recovery")
				}
				if len(hpChangesFor(t, c, f.attackerID)) != 0 {
					t.Error("refused command announced HP")
				}
			}

			f.inRoomLock(t, func() { f.setRollSource(faceSource(3)) })
			f.now.advance(500 * time.Millisecond)
			f.room.ChargeRealTimeForTest()
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			f.checkElapsed(t, 1, 1)
			if len(f.repo.chargeWrites()) != 1 || len(hpChangesFor(t, f.bystander, f.attackerID)) != 0 {
				t.Fatal("expected one write and no private HP for the bystander")
			}
			if tc.name == "counterattack against self with recovery" && f.master.count(game.MsgTypeAutomaticTests) != 1 {
				t.Error("next tick lost the recovery")
			}
			for _, c := range []*collector{f.master, f.owner} {
				if got := hpChangesFor(t, c, f.attackerID); len(got) != 1 || got[0].HPChange != -1 {
					t.Errorf("HP after next tick = %v", got)
				}
			}
		})
	}
}

func (f *elapsedTable) openDefaultForBleeding(t *testing.T) (prone, action uuid.UUID) {
	t.Helper()
	sendApplyStatus(t, f.masterConn, map[string]any{"characterIds": []uuid.UUID{f.attackerID}, "kind": "prone"})
	awaitStatusCount(t, "master", f.master, 2)
	prone = lastEffectID(t, f.master, f.attackerID, "prone")
	f.enqueueAttackAt(t, f.playerConn, f.victimID, f.attackerID)
	if !f.master.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("no attack against the bleeding character")
	}
	openNext(t, f.masterConn, f.master)
	awaitClockChanged(t, f.owner, 1)
	if !f.master.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("no opening resolution")
	}
	id := lastResolutionUpdated(t, f.master).Targets[0].Reaction.ReactionID
	sendWS(t, f.masterConn, "open_reaction", map[string]any{"reactionId": id})
	if !f.master.await(game.MsgTypeReactionOpened, 2*time.Second) {
		t.Fatal("default reaction did not open")
	}
	return prone, lastTurnOpened(t, f.master).ActionID
}

func (f *elapsedTable) dodgeWithTests(action, target uuid.UUID, count int) map[string]any {
	tests := make([]map[string]any, count)
	for i := range tests {
		tests[i] = map[string]any{"skill": "Force", "against": target}
	}
	return map[string]any{"actorId": f.attackerID, "reactToId": action, "reactionKind": "dodge", "dodge": map[string]any{}, "tests": tests}
}

func TestE2E_ElapsedValidReplacement(t *testing.T) {
	f := newElapsedTable(t)
	bleeding := f.bleed(t)
	_, action := f.openDefaultForBleeding(t)
	f.betweenTicks(t)
	sendWS(t, f.playerConn, "attach_reaction", f.dodgeWithTests(action, bleeding, 1))
	chatBarrier(t, f.playerConn, f.master, f.owner)
	f.checkElapsed(t, 1, 1)
	for _, c := range []*collector{f.master, f.owner} {
		if c.count(game.MsgTypeReactionAttached) != 1 || c.count(game.MsgTypeActionChainUpdated) == 0 || c.count(game.MsgTypeStatusEffectsUpdated) != 3 {
			t.Errorf("missing replacement or treatment: %v, errors %v", messageTypes(c.snapshotMessages()), errorCodes(t, c))
		}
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

// O aquecimento depende da barra depois do segundo vencido. O apelido, não.
func TestE2E_ElapsedWarming(t *testing.T) {
	for _, tc := range []struct {
		name                string
		interval            int
		tickFirst, badAlias bool
	}{
		{"first point", 1, false, false},
		{"first point after tick", 1, true, false},
		{"invalid alias", 1, false, true},
		{"still empty", 2, false, false},
		{"still empty after tick", 2, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newElapsedTable(t)
			sendApplyStatus(t, f.masterConn, map[string]any{
				"characterIds": []uuid.UUID{f.attackerID}, "kind": "freezing",
				"params": map[string]any{"cold": map[string]any{"mode": "cold", "intervalSeconds": tc.interval}},
			})
			awaitStatusCount(t, "master", f.master, 1)
			id := lastEffectID(t, f.master, f.attackerID, "freezing")
			f.betweenTicks(t)
			if tc.tickFirst {
				f.room.ChargeRealTimeForTest()
			}
			payload := map[string]any{"statusEffectId": id, "params": map[string]any{"cold": map[string]any{"mode": "warmed"}}}
			if tc.badAlias {
				payload["alias"] = strings.Repeat("x", 200)
			}
			sendWS(t, f.masterConn, "edit_status_effect", payload)
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			codes := errorCodes(t, f.master)
			if tc.badAlias || tc.interval == 2 {
				if len(codes) != 1 || codes[0] != "status_effect_invalid" {
					t.Fatalf("expected a refused edit, got %v", codes)
				}
			} else if len(codes) != 0 {
				t.Errorf("warming failed: %+v", lastError(t, f.master))
			}
			if tc.badAlias {
				f.checkElapsed(t, 0, 0)
				if len(f.repo.chargeWrites()) != 0 {
					t.Error("invalid alias triggered a charge")
				}
			} else {
				f.checkElapsed(t, 1, 0)
			}
			f.now.advance(500 * time.Millisecond)
			f.room.ChargeRealTimeForTest()
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			f.checkElapsed(t, 1, 0)
			if got := len(f.repo.chargeWrites()); got != 1 {
				t.Errorf("writes = %d, want one charge", got)
			}

			mode, bar, elapsed := "warmed", 1, 0
			if tc.badAlias {
				mode = "cold"
			} else if tc.interval == 2 {
				mode, bar, elapsed = "cold", 0, 1
			}
			f.inRoomLock(t, func() {
				e, ok := f.session.FindStatusEffect(id)
				c := e.Params.Cold
				if !ok || c.Mode != mode || c.Bar != bar || c.Elapsed != elapsed {
					t.Errorf("cold = %+v, want %s bar %d elapsed %d", c, mode, bar, elapsed)
				}
			})
			for _, c := range []*collector{f.master, f.owner} {
				es := lastStatusUpdateFor(t, c, f.attackerID).StatusEffects
				if len(es) != 1 || es[0].Params.Cold == nil || es[0].Params.Cold.Mode != mode || es[0].Params.Cold.Bar != bar {
					t.Errorf("cold on wire = %+v, want %s bar %d", es, mode, bar)
				}
			}
			for _, m := range f.bystander.snapshotMessages() {
				if m.Type == game.MsgTypeStatusEffectsUpdated && len(decodeStatusUpdate(t, m).StatusEffects) != 0 {
					t.Error("observer saw private cold")
				}
			}
		})
	}
}
