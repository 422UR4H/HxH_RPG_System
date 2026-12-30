package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

func TestE2E_PriceFloorFromQueueToCarry(t *testing.T) {
	f := newCombatFixture(t)
	// A falha crítica de 1+1 vale 1. O segundo personagem rola 13.
	f.setRollSource(&scriptedFaces{faces: []int{1, 1, 5, 5, 2, 2, 2, 6, 7, 5, 5, 2, 2, 2}})
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	m, p := newCollector(master), newCollector(player)
	const timeout = 2 * time.Second
	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{Mode: string(enum.Race)})
	if !m.await(game.MsgTypeRoundModeChanged, timeout) || !awaitCount(m, game.MsgTypeBarsUpdated, 1, timeout) {
		t.Fatal("missing race mode")
	}
	for i, id := range []uuid.UUID{f.attackerID, f.victimID} {
		sendWS(t, player, string(game.MsgTypeEnqueueAction), game.ActionPayload{ActorID: id, Attack: &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}}})
		if !awaitCount(p, game.MsgTypeActionEnqueued, i+1, timeout) || !awaitCount(m, game.MsgTypeBarsUpdated, i+2, timeout) {
			t.Fatal("missing enqueue")
		}
	}
	bar := string(action.BarAction)
	before := lastBarsUpdated(t, m)
	if before.ProvisionalPrices[bar] != 13 || len(before.Order) != 1 || before.Order[0].ActorID != f.victimID {
		t.Fatalf("master before open: %+v", before)
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !m.await(game.MsgTypeTurnOpened, timeout) || !awaitCount(p, game.MsgTypeBarsUpdated, 1, timeout) {
		t.Fatal("missing opening")
	}
	if got := lastBarsUpdated(t, p); got.Prices[bar] != 13 || len(got.ProvisionalPrices) != 0 {
		t.Fatalf("player at open: %+v", got)
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !m.await(game.MsgTypeRoundClosed, timeout) || !awaitCount(p, game.MsgTypeBarsUpdated, 2, timeout) {
		t.Fatal("missing close")
	}
	after := barsByChar(lastBarsUpdated(t, p))
	if after[f.attackerID].ActionBalance != 1 || after[f.victimID].ActionBalance != 0 {
		t.Fatalf("player after close: %+v", after)
	}
}
