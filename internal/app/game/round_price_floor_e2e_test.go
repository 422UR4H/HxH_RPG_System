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

// O saldo da pendente já é público depois do fechamento. O de quem não
// declarou protege a passiva da ficha, inclusive ao reconstruir a mesa.
func TestWaitingAndIdleBalancesByReader(t *testing.T) {
	for _, tc := range []struct {
		name string
		face int
	}{{"roll six", 3}, {"roll eight", 4}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t, withBystander, withNPCTarget)
			f.setRollSource(&scriptedFaces{faces: []int{6, 6, 2, 3, 2, 2, tc.face, tc.face, 2, 3, 2, 2}})
			m, p, b, mc, pc, bc := f.connectNoBoard(t)
			defer m.Close() //nolint:errcheck
			defer p.Close() //nolint:errcheck
			defer b.Close() //nolint:errcheck
			switchRoundMode(t, m, mc, enum.Race, 1)
			f.enqueueAttackFrom(t, b, f.bystanderID)
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatal("missing first declaration")
			}
			openNext(t, m, mc)
			f.enqueueAttack(t, p)
			if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
				t.Fatal("missing pending action")
			}
			id := lastActionQueuedID(t, mc)
			sendWS(t, m, "open_next_action", struct{}{})
			if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
				t.Fatal("round did not close")
			}
			chatBarrier(t, m, mc, pc, bc)
			check := func(who string, view game.BarsUpdatedPayload, idle, npc float64) {
				t.Helper()
				bars := barsByChar(view)
				for id, want := range map[uuid.UUID]float64{f.attackerID: float64(2 * tc.face), f.victimID: idle, f.npcID: npc} {
					row, ok := bars[id]
					if !ok || row.ActionCarry != want || row.ActionBalance != want {
						t.Errorf("%s: character %s carry %v balance %v, want %v", who, id, row.ActionCarry, row.ActionBalance, want)
					}
				}
			}
			check("master", lastBarsUpdated(t, mc), 11, 11)
			check("owner", lastBarsUpdated(t, pc), 11, 12)
			check("observer", lastBarsUpdated(t, bc), 12, 12)
			check("observer reconnect", reconnectMatchFullState(t, f, b, f.bystanderUUID).Bars, 12, 12)
			sendWS(t, p, "cancel_action", map[string]any{"actionId": id})
			if !pc.await(game.MsgTypeActionCancelled, 2*time.Second) {
				t.Fatalf("cancel refused: %v", errorCodes(t, pc))
			}
			check("owner reconnect", reconnectMatchFullState(t, f, p, f.playerUUID).Bars, 11, 12)
		})
	}
}

func TestStoredCreditPaysWithNegativeSpeedOverWebSocket(t *testing.T) {
	f := newCombatFixture(t, withStatusEffects)
	status, err := f.session.GetCharacterStatus(f.attackerID)
	if err != nil {
		t.Fatal(err)
	}
	status.BarFor(action.BarAction).Balance = 12
	f.setRollSource(&scriptedFaces{faces: []int{5, 5, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6}})
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	m, p := newCollector(master), newCollector(player)
	const timeout = 2 * time.Second
	switchRoundMode(t, master, m, enum.Race, 1)
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.attackerID.String()}, "kind": "weakened", "aptitude": "physical",
		"params": map[string]any{"penalty": 14},
	})
	awaitStatusCount(t, "master", m, 1)
	for i, id := range []uuid.UUID{f.attackerID, f.victimID} {
		sendWS(t, player, string(game.MsgTypeEnqueueAction), game.ActionPayload{ActorID: id, Attack: &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}}})
		if !awaitCount(m, game.MsgTypeActionQueued, i+1, timeout) {
			t.Fatal("missing enqueue")
		}
	}
	chatBarrier(t, master, m, p)
	preview := lastBarsUpdated(t, m)
	x := barsByChar(preview)[f.attackerID]
	if len(preview.Order) != 2 || preview.Order[1].ActorID != f.attackerID || preview.Order[1].Key != 8 || x.ActionCarry != 12 || x.ActionBalance != 0 {
		t.Fatalf("expected key 8 and a paid preview: %+v %+v", preview.Order, x)
	}
	for i := 1; i <= 2; i++ {
		sendWS(t, master, "open_next_action", struct{}{})
		if !awaitCount(m, game.MsgTypeTurnOpened, i, timeout) {
			t.Fatalf("opening %d: %v", i, errorCodes(t, m))
		}
	}
	chatBarrier(t, master, m, p)
	for _, c := range []*collector{m, p} {
		paid := barsByChar(lastBarsUpdated(t, c))[f.attackerID]
		if len(paid.ActionSpeeds) != 1 || paid.ActionSpeeds[0] != 0 || paid.ActionBalance != 0 {
			t.Fatalf("opened: %+v", paid)
		}
	}
	sendWS(t, master, "open_next_action", struct{}{})
	if !m.await(game.MsgTypeRoundClosed, timeout) {
		t.Fatal("missing close")
	}
	chatBarrier(t, master, m, p)
	for _, c := range []*collector{m, p} {
		closed := barsByChar(lastBarsUpdated(t, c))[f.attackerID]
		if closed.ActionCarry != 0 || closed.ActionBalance != 0 || len(closed.ActionSpeeds) != 0 {
			t.Fatalf("closed: %+v", closed)
		}
	}
}
