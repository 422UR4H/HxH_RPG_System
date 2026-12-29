package game_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

func attemptPayload(id uuid.UUID) map[string]any {
	return map[string]any{"actorId": id, "speed": map[string]any{"bar": 1, "rollCheck": map[string]any{"skillName": "Legerity"}}}
}

func TestStealthReportsAndPerceptionGrantsStayPrivate(t *testing.T) {
	h := newHiddenTable(t)
	p := attemptPayload(h.f.attackerID)
	p["stealth"] = true
	sendWS(t, h.player, "enqueue_action", p)
	h.openNext(t)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	master := rawLast(t, "master", h.mc, "perception_updated")
	owner := rawLast(t, "owner", h.pc, "perception_updated")
	if len(master["readings"]) < 3 || len(owner["stealth"]) == 0 || owner["readings"] != nil || owner["visibility"] != nil || h.bc.count("perception_updated") != 0 {
		t.Fatalf("projections: master %s owner %s", master, owner)
	}
	assertReduced(t, "other", rawLast(t, "other", h.bc, game.MsgTypeTurnOpened), "actorId", "action")
	var id uuid.UUID
	if err := json.Unmarshal(master["id"], &id); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"attemptId": id, "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{h.f.bystanderUUID}}}
	sendWS(t, h.blind, "set_perception_viewers", payload)
	awaitSkillTestError(t, "third", h.bc, "forbidden")
	sendWS(t, h.master, "set_perception_viewers", payload)
	sendWS(t, h.master, "edit_stealth", map[string]any{"attemptId": id, "modifier": 30})
	chatBarrier(t, h.master, h.mc, h.bc)
	if h.mc.count("perception_updated") != 3 || h.bc.count("perception_updated") != 0 || h.bc.count(game.MsgTypeStatusEffectsUpdated) == 0 {
		t.Fatalf("grants missing or leaked %+v", rawLast(t, "master", h.mc, "perception_updated"))
	}
}

func TestSearchShowsActionButNeverResultEvenWithoutSubjects(t *testing.T) {
	h := newHiddenTable(t)
	p := attemptPayload(h.f.attackerID)
	p["search"] = "Hearing"
	sendWS(t, h.player, "enqueue_action", p)
	h.openNext(t)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	var a struct{ Search string }
	if err := json.Unmarshal(rawLast(t, "third", h.bc, game.MsgTypeTurnOpened)["action"], &a); err != nil || a.Search != "Hearing" {
		t.Fatalf("action: %v %v", a, err)
	}
	if h.pc.count("perception_updated") != 0 || h.bc.count("perception_updated") != 0 || h.mc.count("perception_updated") != 1 {
		t.Fatal("search privacy")
	}
}

func TestForcedMoveRerollsOnceAndResetsManualReaders(t *testing.T) {
	f := newStatusFixture(t, withStatusEffectStore(&fakeStatusEffectStore{}))
	f.seedStatusBoard(t, statusNPCInSight)
	m, p, b, mc, pc, bc := f.connectTable(t)
	defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
	applyAndWait(t, m, mc, map[string]any{"characterIds": []uuid.UUID{f.attackerID}, "kind": "hidden", "visibility": map[string]any{"mode": "public"}})
	sendMasterMove(t, m, f.attackerID, [3]int{15, 4})
	push := func() {
		sendWS(t, m, "enqueue_master_action", map[string]any{"targetIds": []uuid.UUID{f.attackerID}, "move": map[string]any{"forced": true, "position": [3]int{16, 4}}})
	}
	push()
	push()
	chatBarrier(t, m, mc, pc, bc)
	if mc.count(game.MsgTypePerceptionUpdated) != 1 || pc.count(game.MsgTypePerceptionUpdated) != 1 || bc.count(game.MsgTypePerceptionUpdated) != 0 {
		t.Fatal("forced move did not trigger exactly one roll")
	}
	if bc.count(game.MsgTypePieceRemoved) == 0 {
		t.Fatal("old readers retained sight")
	}
	var roll struct {
		Bias       int
		Difficulty *any
	}
	if err := json.Unmarshal(rawLast(t, "master", mc, game.MsgTypePerceptionUpdated)["stealth"], &roll); err != nil || roll.Bias != -1 || roll.Difficulty != nil {
		t.Fatalf("forced roll %+v: %v", roll, err)
	}
	sendWS(t, m, "edit_stealth", map[string]any{"attemptId": json.RawMessage(rawLast(t, "master", mc, "perception_updated")["id"]), "bias": 0})
	chatBarrier(t, m, mc, pc)
	if mc.count(game.MsgTypePerceptionUpdated) != 2 {
		t.Fatal("master cannot edit a push between turns")
	}

}

func TestSearchRespectsReaderPrivacyAndWalls(t *testing.T) {
	f := newStatusFixture(t, withStatusEffectStore(&fakeStatusEffectStore{}))
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	m, p, b, mc, pc, bc := f.connectTable(t)
	defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
	a := attemptPayload(f.npcID)
	a["stealth"] = true
	sendWS(t, m, "enqueue_action", a)
	h := hiddenTable{f, m, p, b, mc, pc, bc}
	h.openNext(t)
	sendWS(t, m, "request_search", map[string]any{"characterId": f.bystanderID, "sense": "Vision"})
	chatBarrier(t, m, mc, pc, bc)
	var rows []struct {
		Check struct {
			Subject    struct{ Skill string }
			Difficulty struct{ Value int }
		}
	}
	if err := json.Unmarshal(rawLast(t, "master", mc, "perception_updated")["readings"], &rows); err != nil || len(rows) != 1 || rows[0].Check.Subject.Skill == "" || rows[0].Check.Subject.Skill == "Vision" || rows[0].Check.Difficulty.Value < 10 {
		t.Fatalf("wall: %+v %v", rows, err)
	}
	if bc.count("perception_updated") != 0 || pc.count("perception_updated") != 0 {
		t.Fatal("search reached the table")
	}
}

func TestHiddenUnopenedReactionChainDoesNotNameTheActor(t *testing.T) {
	h := newHiddenTable(t)
	h.hide(t, h.f.npcID, nil)
	h.openPCAttackOnNPC(t)
	id := lastTurnOpened(t, h.mc).ActionID
	sendWS(t, h.master, "attach_reaction", map[string]any{"actorId": h.f.npcID, "reactToId": id, "reactionKind": "dodge", "dodge": map[string]any{}, "tests": chainTests("Acrobatics")})
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	if h.mc.count(game.MsgTypeReactionAttached) != 1 {
		t.Fatal("missing reaction")
	}
	sendWS(t, h.master, "close_turn", game.CloseTurnPayload{Confirm: true})
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	if h.mc.count(game.MsgTypeTurnClosed) == 0 {
		t.Fatal("missing close")
	}
	for _, msg := range h.bc.snapshotMessages() {
		if msg.Type == game.MsgTypeActionChainUpdated && strings.Contains(string(msg.Payload), h.f.npcID.String()) {
			t.Fatal("unopened reaction exposed the NPC")
		}
	}
}

func TestRemovingNewStealthCannotRewriteTheOpening(t *testing.T) {
	h := newHiddenTable(t)
	a := attemptPayload(h.f.attackerID)
	a["stealth"] = true
	sendWS(t, h.player, "enqueue_action", a)
	turn := h.openNext(t)
	master := rawLast(t, "master", h.mc, game.MsgTypePerceptionUpdated)
	var eid uuid.UUID
	if err := json.Unmarshal(master["effectId"], &eid); err != nil {
		t.Fatal(err)
	}
	sendWS(t, h.master, "remove_status_effect", map[string]any{"statusEffectId": eid})
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	assertReduced(t, "third", h.f.reconnectOpenTurn(t, h.blind, h.f.bystanderUUID), "actorId", "actionId", "action")
	closeTurnAndWait(t, h.master, h.mc)
	h.f.awaitPersistedTurn(t, turn)
	got := lastClose(t, h.f)
	if got.ActionHiddenFrom[h.f.attackerID].Effect != eid || len(got.Observations) != 1 || len(got.StatusEffects) != 2 {
		t.Fatal("removed the attempt or its readers from the past")
	}
}

func TestFailedEscapeOnlyRenewsStealthAfterDisplacement(t *testing.T) {
	for _, tc := range []struct {
		name  string
		moved bool
	}{{"stays", false}, {"lands", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t, withVictimPiece, withStatusEffectStore(&fakeStatusEffectStore{}))
			f.seedBoard(t)
			m, p := f.connect(t)
			defer func() { _ = m.Close(); _ = p.Close() }()
			mc, pc := collectFrom(m), collectFrom(p)
			id := f.escapeStage(t, m, p, mc, pc, false, false, true)
			applyAndWait(t, m, mc, map[string]any{"characterIds": []uuid.UUID{f.victimID}, "kind": "hidden"})
			var pos *[3]int
			if tc.moved {
				v := escapeLanding
				pos = &v
			}
			f.chooseLanding(t, m, mc, id, pos)
			if mc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatal("rolled before landing")
			}
			closeTurnAndWait(t, m, mc)
			chatBarrier(t, m, mc, pc)
			if !tc.moved {
				if mc.count(game.MsgTypePerceptionUpdated) > 0 {
					t.Fatal("rolled while stationary")
				}
				return
			}
			ev := lastOf[ambushReport](t, mc, game.MsgTypePerceptionUpdated)
			if ev.ActionID != id || ev.ActorID != f.victimID || ev.Stealth == nil || ev.Stealth.Bias != 0 || mc.count(game.MsgTypePerceptionUpdated) != 1 {
				t.Fatalf("wrong landing roll %+v", ev)
			}
		})
	}
}

func TestStealthOnTheMoveOnlyRollsOnceAndRejectsGlobalVisibility(t *testing.T) {
	f := newStatusFixture(t, withStatusEffectStore(&fakeStatusEffectStore{}))
	f.seedStatusBoard(t, statusNPCInSight)
	m, p, b, mc, pc, bc := f.connectTable(t)
	defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
	h := hiddenTable{f, m, p, b, mc, pc, bc}
	h.hide(t, f.attackerID, map[string]any{"mode": "public"})
	intent := attemptPayload(f.attackerID)
	intent["move"] = map[string]any{"category": "Shift", "position": [3]int{15, 4}}
	intent["stealth"] = true
	prev := bc.count(game.MsgTypePieceMoved)
	sendWS(t, p, "enqueue_action", intent)
	h.openNext(t)
	chatBarrier(t, m, mc, pc, bc)
	if mc.count(game.MsgTypePerceptionUpdated) != 1 || bc.count(game.MsgTypePieceMoved) != prev {
		t.Fatal("double roll or destination visible")
	}
	report := lastOf[ambushReport](t, mc, game.MsgTypePerceptionUpdated)
	sendWS(t, m, "edit_status_effect", map[string]any{"statusEffectId": report.EffectID, "visibility": map[string]any{"mode": "public"}})
	chatBarrier(t, m, mc, bc)
	if mc.count(game.MsgTypeError) != 1 || bc.count(game.MsgTypePieceMoved) != prev {
		t.Fatal("global visibility took precedence over the current attempt")
	}
	sendWS(t, m, "set_perception_viewers", map[string]any{"attemptId": report.ID, "visibility": map[string]any{"mode": "public"}})
	chatBarrier(t, m, mc, bc)
	if bc.count(game.MsgTypePieceMoved) != prev+1 {
		t.Fatal("did not reveal piece")
	}
}
