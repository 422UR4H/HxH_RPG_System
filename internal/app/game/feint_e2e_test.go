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

func TestFeintExposureOptions(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	f.setRollSource(faceSource(1))
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.bystanderID, 4, 4)}, nil)
	master, player, third, mc, pc, bc := f.connectTable(t)
	defer master.Close()
	defer player.Close()
	defer third.Close()
	f.enqueueFeintAtBystander(t, player, mc)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	for _, c := range []*collector{mc, bc} {
		opts := optionsIn(t, rawLast(t, "opening", c, game.MsgTypeTurnOpened))
		if len(opts) != 1 || opts[0].ActorID != f.bystanderID || !slices.Contains(opts[0].Kinds, "counterattack") || slices.Contains(opts[0].Kinds, "repel") || opts[0].MeleeReachable == nil || !*opts[0].MeleeReachable {
			t.Errorf("oferta para o alvo = %+v", opts)
		}
	}
	if opts := optionsIn(t, rawLast(t, "author", pc, game.MsgTypeTurnOpened)); len(opts) != 0 {
		t.Errorf("autor viu a oferta = %+v", opts)
	}
	ch := lastOf[game.ActionChainUpdatedPayload](t, mc, game.MsgTypeActionChainUpdated)
	if len(ch.Chain.FeintChecks) != 1 {
		t.Fatal("mestre sem o teste de Visão")
	}
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": ch.Chain.FeintChecks[0].ID, "modifier": -50})
	chatBarrier(t, master, mc, pc, bc)
	opts := optionsIn(t, rawLast(t, "edit", bc, game.MsgTypeReactionOptionsUpdated))
	if len(opts) != 1 || slices.Contains(opts[0].Kinds, "counterattack") || slices.Contains(opts[0].Kinds, "repel") || opts[0].MeleeReachable != nil {
		t.Fatalf("após a edição = %+v", opts)
	}
	before := mc.count(game.MsgTypeActionChainUpdated)
	sendWS(t, master, "edit_action", game.EditActionPayload{Conditions: []game.ConditionEditPayload{{Field: "feint", Modifier: -80}}})
	chatBarrier(t, master, mc, pc, bc)
	updated := lastOf[game.ActionChainUpdatedPayload](t, mc, game.MsgTypeActionChainUpdated)
	if mc.count(game.MsgTypeActionChainUpdated) != before+1 || len(updated.Chain.FeintChecks) != 1 || updated.Chain.FeintChecks[0].Difficulty.Value != -39 || updated.Chain.FeintChecks[0].Margin == nil || *updated.Chain.FeintChecks[0].Margin != 0 {
		t.Errorf("mestre não recebeu a nova CD da Visão = %+v", updated.Chain.FeintChecks)
	}
	if bc.count(game.MsgTypeActionChainUpdated) != 0 || pc.count(game.MsgTypeActionChainUpdated) != 0 {
		t.Fatal("a corrente de Visão chegou ao jogador")
	}
	sendWS(t, master, "edit_action", map[string]any{"targetIds": []string{f.victimID.String()}})
	chatBarrier(t, master, mc, pc, bc)
	late, full, _ := reconnectFullState(t, "previous target", third, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer late.Close()
	if full.OpenTurn == nil || full.OpenTurn.Action.Feint == nil || len(full.ReactionOptions) != 0 || len(full.Chains) != 0 {
		t.Fatal("alvo anterior perdeu a leitura ou recebeu as opções do substituto")
	}
}

func TestFeintSequenceBattleEnds(t *testing.T) {
	f := newCombatFixture(t, withVictimPiece)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	f.enqueueFeintingAttackFrom(t, player, f.attackerID, f.victimID)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatalf("fila: %v", errorCodes(t, pc))
	}
	switchMode(t, master, mc, enum.Free)
	for _, c := range []*collector{mc, pc} {
		if !c.await(game.MsgTypeActionCancelled, 2*time.Second) {
			t.Fatal("cancelamento ausente")
		}
		var got game.ActionCancelledPayload
		if err := json.Unmarshal(findMessage(t, c.snapshotMessages(), game.MsgTypeActionCancelled).Payload, &got); err != nil || got.ByStatus {
			t.Fatalf("cancelamento = %+v, erro = %v", got, err)
		}
	}
}

func TestFeintSequenceRequeueAfterEdit(t *testing.T) {
	f, master, player, third, mc, pc, bc := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer third.Close()  //nolint:errcheck
	f.enqueueFeintAtBystander(t, player, mc)
	if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal("segunda finta ausente")
	}
	chatBarrier(t, master, mc, pc, bc)
	ch := lastOf[game.ActionChainUpdatedPayload](t, mc, game.MsgTypeActionChainUpdated)
	for _, edit := range []string{"edit_chain_test", "edit_action"} {
		prev := lastOf[game.ActionQueuedPayload](t, mc, game.MsgTypeActionQueued)
		if edit == "edit_chain_test" {
			sendWS(t, master, edit, map[string]any{"testId": ch.Chain.FeintChecks[0].ID, "modifier": -7})
		} else {
			sendWS(t, master, edit, game.EditActionPayload{Conditions: []game.ConditionEditPayload{{Field: "feint", Modifier: 5}}})
		}
		chatBarrier(t, master, mc, pc, bc)
		now := lastOf[game.ActionQueuedPayload](t, mc, game.MsgTypeActionQueued)
		if now.ActionID != prev.ActionID || *now.Action.Speed.RollCheck.Result == *prev.Action.Speed.RollCheck.Result {
			t.Errorf("mestre sem velocidade atualizada após %s", edit)
		}
	}
}
