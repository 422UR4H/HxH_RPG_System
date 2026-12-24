package game_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
)

func TestFeintActionOnlyTheEscapeMoves(t *testing.T) {
	f := newCombatFixture(t, withVictimPiece)
	seedGeomBoard(t, f, mapentity.DefaultGrid(), []mapentity.Piece{squarePiece("a", f.attackerID, 5, 5), squarePiece("b", f.victimID, 6, 6)}, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	if !mc.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("tabuleiro ausente")
	}
	enqueueChainAttack(t, player, f.attackerID, f.victimID, map[string]any{
		"feint": map[string]any{},
		"move":  map[string]any{"category": string(enum.Dash), "position": [3]int{5, 8}},
	})
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatalf("fila: %v", errorCodes(t, pc))
	}
	var queued game.ActionQueuedPayload
	if err := json.Unmarshal(findMessage(t, mc.snapshotMessages(), game.MsgTypeActionQueued).Payload, &queued); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(queued.Bars, []string{"action"}) || queued.DamageSkill != "" {
		t.Errorf("barras = %v, dano = %q", queued.Bars, queued.DamageSkill)
	}
	openNext(t, master, mc)
	if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("resolução ausente")
	}
	if mc.count(game.MsgTypePendingMoves) != 0 || mc.count(game.MsgTypePieceMoved) != 0 {
		t.Error("movimento falso alterou a prévia ou o mapa")
	}
	reaction := f.attachDashEscape(t, player, mc, lastTurnOpened(t, mc).ActionID, escapeFrom, escapeTo)
	f.setEscapeReading(t, master, mc, reaction, true, true)
	sendWS(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
	if !awaitSettled(mc, 3*time.Second) || mc.count(game.MsgTypePieceMoved) != 1 {
		t.Fatalf("somente a fuga deve mover: %v", messageTypes(mc.snapshotMessages()))
	}
	slot := lastPieceMoved(t, mc).Slot
	if *slot.Col != 8 || *slot.Row != 6 {
		t.Fatalf("fuga = %+v", slot)
	}
}
