package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func TestPerceptionRulesPrivateUpdate(t *testing.T) {
	store := &testutil.MockPerceptionRepo{SaveFn: func(_ context.Context, _ uuid.UUID, r skilltest.PerceptionRules) error {
		if r.Cuts[0] == 9 {
			return errors.New("gravação interrompida")
		}
		return nil
	}}
	f := newCombatFixture(t, withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) { d.PerceptionRulesRepo = store }))
	master, player, third, mc, pc, tc := f.connectNoBoard(t)
	defer func() { _ = master.Close(); _ = player.Close(); _ = third.Close() }()
	for _, c := range []*collector{pc, tc} {
		if _, ok := rawMatchFullState(t, c)["perceptionRules"]; ok {
			t.Fatal("private rules reached player")
		}
	}
	var rules game.PerceptionRulesPayload
	if err := json.Unmarshal(rawMatchFullState(t, mc)["perceptionRules"], &rules); err != nil || len(rules.Cuts) != 3 || rules.Cuts[0] != 5 || rules.Senses == nil {
		t.Fatalf("default rules %+v: %v", rules, err)
	}
	payload := map[string]any{"cuts": []int{1, 3, 6}, "steps": []int{1, 1, 2, 3}, "walls": []int{4, 5, 6}, "senses": map[string]string{f.npcID.String(): "best", f.victimID.String(): "Hearing"}}
	sendWS(t, player, "set_perception_rules", payload)
	awaitSkillTestError(t, "player", pc, "forbidden")
	sendWS(t, master, "set_perception_rules", payload)
	if !mc.await(game.MsgTypePerceptionRulesUpdated, 2*time.Second) {
		t.Fatal("missing rules update")
	}
	m := findMessage(t, mc.snapshotMessages(), game.MsgTypePerceptionRulesUpdated)
	if err := json.Unmarshal(m.Payload, &rules); err != nil || rules.Senses[f.npcID] != "best" || rules.Cuts[0] != 1 || rules.Steps[2] != 2 || rules.Walls[2] != 6 {
		t.Fatalf("rules %+v: %v", rules, err)
	}
	cases := []struct {
		key  string
		bad  any
		code string
	}{
		{"cuts", []int{0, 1, 2, 3}, "invalid_payload"},
		{"cuts", []int{1, 1, 2}, "skill_test_invalid"},
		{"steps", []int{1, -1, 2, 3}, "skill_test_invalid"},
		{"walls", []int{1, 2}, "invalid_payload"},
		{"walls", []any{1, nil, 2}, "invalid_payload"},
		{"senses", map[string]string{uuid.NewString(): "Vision"}, "unknown_character"},
		{"senses", map[string]string{f.npcID.String(): "Taste"}, "skill_test_invalid"},
		{"cuts", []int{9, 10, 11}, "game_error"},
	}
	for i, tc := range cases {
		original := payload[tc.key]
		payload[tc.key] = tc.bad
		sendWS(t, master, "set_perception_rules", payload)
		payload[tc.key] = original
		if !awaitCount(mc, game.MsgTypeError, i+1, 2*time.Second) || lastError(t, mc).Code != tc.code {
			t.Fatalf("case %d: want %s", i, tc.code)
		}
	}
	chatBarrier(t, master, mc, pc, tc)
	if mc.count(game.MsgTypePerceptionRulesUpdated) != 1 || pc.count(game.MsgTypePerceptionRulesUpdated) != 0 || tc.count(game.MsgTypePerceptionRulesUpdated) != 0 {
		t.Fatal("extra or public update")
	}
	reconnected := reconnectMatchFullState(t, f, master, f.masterUUID)
	if r := reconnected.PerceptionRules; r == nil || r.Cuts[0] != 1 || r.Senses[f.victimID] != "Hearing" {
		t.Fatalf("lost rules on reconnect %+v", r)
	}
}

func TestBestPerceptionShortcutCoversAllSheetsPrivately(t *testing.T) {
	store := &testutil.MockPerceptionRepo{SaveFn: func(_ context.Context, _ uuid.UUID, r skilltest.PerceptionRules) error { return nil }}
	f := newCombatFixture(t, withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) { d.PerceptionRulesRepo = store }))
	m, p, b, mc, pc, bc := f.connectNoBoard(t)
	defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
	sendWS(t, m, "set_perception_rules", map[string]any{"cuts": []int{5, 10, 15}, "steps": []int{2, 3, 4, 6}, "walls": []int{10, 5, 10}, "senses": map[string]string{}, "bestForAll": true})
	chatBarrier(t, m, mc, pc, bc)
	got := lastOf[game.PerceptionRulesPayload](t, mc, game.MsgTypePerceptionRulesUpdated)
	for _, id := range []uuid.UUID{f.attackerID, f.victimID, f.npcID, f.bystanderID} {
		if got.Senses[id] != skilltest.BestSense {
			t.Fatal("missing automatic sense")
		}
	}
	if pc.count(game.MsgTypePerceptionRulesUpdated)+bc.count(game.MsgTypePerceptionRulesUpdated) != 0 {
		t.Fatal("private configuration leaked")
	}
}
