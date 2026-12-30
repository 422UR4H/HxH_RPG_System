package game_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
)

// Os códigos de docs/dev/api/match-combat-ws.md, "Agarrar": o que o formato já recusa é
// invalid_action; o que depende da partida é game_error.
func TestGrabRefusalCodes(t *testing.T) {
	grab := map[string]any{"grab": "simple", "hit": map[string]any{}}
	for _, tc := range []struct {
		name  string
		extra map[string]any
		want  string
	}{
		{"unknown mode", map[string]any{"attack": map[string]any{"grab": "both", "hit": map[string]any{}}}, "invalid_action"},
		{"with a weapon", map[string]any{"attack": map[string]any{"grab": "simple", "weapon": "Sword", "hit": map[string]any{}}}, "invalid_action"},
		{"with an explicit fist", map[string]any{"attack": map[string]any{"grab": "simple", "weapon": "Fist", "hit": map[string]any{}}}, "invalid_action"},
		{"no target", map[string]any{"attack": grab, "targetId": []string{}}, "game_error"},
		{"resistance on an action", map[string]any{"grabResistance": "Force"}, "game_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			master, player, blind, _, pc, _ := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
			enqueueChainAttack(t, player, f.attackerID, f.victimID, tc.extra)
			awaitCount(pc, game.MsgTypeError, 1, 2*time.Second)
			if codes := errorCodes(t, pc); !slices.Equal(codes, []string{tc.want}) {
				t.Errorf("codes = %v, want %s", codes, tc.want)
			}
		})
	}
}
