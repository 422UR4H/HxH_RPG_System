package game_test

import (
	"encoding/json"
	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
	"testing"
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
