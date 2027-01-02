package game_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
)

func TestBattleEndKeepsAttackSpeed(t *testing.T) {
	for _, tc := range []struct {
		name        string
		guard, edit bool
	}{
		{name: "unchanged"},
		{name: "hit edit", edit: true},
		{name: "automatic guard removal", guard: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t, withStatusEffectStore(&fakeStatusEffectStore{}))
			// A ficha da mesa tinha Ligeireza 11. Com 8 e 8, vale 27. A passiva daria 22.
			sheet, err := f.session.GetCharSheet(f.attackerID)
			if err != nil {
				t.Fatal(err)
			}
			if err := sheet.IncreaseExpForSkill(experience.NewUpgradeCascade(725), enum.Legerity); err != nil {
				t.Fatal(err)
			}
			f.setRollSource(&scriptedFaces{faces: []int{8, 8, 3, 4, 1, 2}})
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			mc := newCollector(master)
			switchRoundMode(t, master, mc, enum.Race, 1)
			if tc.guard {
				applyStatus(t, master, mc, f.attackerID, "openGuard", nil)
			}
			f.enqueueAttack(t, player)
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatal("missing action_queued")
			}
			id := lastActionQueued(t, mc).ActionID
			if got := queuedSpeed(t, mc, id); got != 27 {
				t.Fatalf("queued speed = %d, want 27", got)
			}
			switchRoundMode(t, master, mc, enum.Free, 2)
			if tc.guard {
				awaitStatusCount(t, "master", mc, 2)
				assertGuardLeft(t, "master", mc, f.attackerID, 1)
			}
			if tc.edit {
				sendWS(t, master, "edit_action", map[string]any{
					"actionId":   id,
					"conditions": []map[string]any{{"field": "hit", "modifier": 1}},
				})
				if !awaitQueuedFor(t, mc, id, 2, 2*time.Second) {
					t.Fatal("missing edited action_queued")
				}
				if edits := lastActionQueued(t, mc).Conditions; len(edits) != 1 || edits[0].Field != "hit" || edits[0].Modifier != 1 {
					t.Fatalf("unexpected edits: %+v", edits)
				}
			}
			if got := queuedSpeed(t, mc, id); got != 27 {
				t.Errorf("speed after battle = %d, want 27", got)
			}
			sendWS(t, master, "open_next_action", struct{}{})
			if !mc.await(game.MsgTypeTurnOpened, 2*time.Second) {
				t.Fatal("missing turn_opened")
			}
			opened := lastTurnOpened(t, mc)
			speed := opened.Action.Speed.RollCheck
			if opened.ActionID != id || speed.Result == nil || speed.Attempts == nil || speed.SkillValue == nil {
				t.Fatalf("missing attack or speed in turn_opened: %+v", opened)
			}
			if *speed.SkillValue != 11 || *speed.Result != 27 || !slices.Equal(speed.Attempts.Primary, []int{8, 8}) {
				t.Errorf("opened speed = %d, dice %v, want 11 + 8 + 8", *speed.Result, speed.Attempts.Primary)
			}
			closeTurnAndWait(t, master, mc)
			f.awaitPersistedTurn(t, opened.TurnID)
			saved := lastClose(t, f).Turn.GetAction()
			if saved.GetID() != id || saved.Speed.Result != 27 || !slices.Equal(saved.Speed.Attempts.Primary, []int{8, 8}) {
				t.Errorf("speed at close = %+v, want 11 + 8 + 8", saved.Speed)
			}
		})
	}
}
