package game_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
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

// A oferta não mede a distância até uma peça que o alvo não vê. O mestre continua com o alcance.
func TestReactionOptionsKeepUnseenAuthorDistance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		col     int
		visible bool
	}{{"hidden and adjacent", 4, false}, {"hidden and far", 12, false}, {"visible", 4, true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			if _, err := f.session.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			f.setRollSource(faceSource(1))
			author := squarePiece(attackerPieceID, f.attackerID, tc.col, 4)
			author.Visible = tc.visible
			seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{author, squarePiece(victimPieceID, f.bystanderID, 3, 4)}, nil)
			master, player, third, mc, pc, bc := f.connectTable(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer third.Close()  //nolint:errcheck
			f.enqueueFeintAtBystander(t, player, mc)
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			mine := optionsIn(t, rawLast(t, "target", bc, game.MsgTypeTurnOpened))
			if len(mine) != 1 || slices.Contains(mine[0].Kinds, "counterattack") != tc.visible || (mine[0].MeleeReachable != nil) != tc.visible || (mine[0].RangedReachable != nil) != tc.visible {
				t.Errorf("oferta ao alvo = %+v", mine)
			}
			all := optionsIn(t, rawLast(t, "master", mc, game.MsgTypeTurnOpened))
			if len(all) != 1 || slices.Contains(all[0].Kinds, "counterattack") != tc.visible || (all[0].MeleeReachable != nil) != tc.visible {
				t.Errorf("oferta ao mestre = %+v", all)
			}
		})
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
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer third.Close()  //nolint:errcheck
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
	defer late.Close() //nolint:errcheck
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

func TestFeintAudience(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		move, attack, real, third bool
	}{
		{"attack", false, true, false, false},
		{"move", true, false, false, false},
		{"combined", true, true, false, false},
		{"third", false, true, false, true},
		{"ordinary attack", false, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			if _, err := f.session.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			f.setRollSource(topFaceSource{})
			master, player, other, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer other.Close()  //nolint:errcheck
			args := map[string]any{}
			if !tc.real {
				args["feint"] = map[string]any{}
			}
			if !tc.attack {
				args["attack"] = nil
			}
			if tc.move {
				args["move"] = map[string]any{"category": string(enum.Dash), "position": [3]int{4, 5}}
			}
			target := f.bystanderID
			if tc.third {
				target = f.victimID
			}
			enqueueChainAttack(t, player, f.attackerID, target, args)
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatal(errorCodes(t, pc))
			}
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			for _, c := range []*collector{mc, pc} {
				if (lastTurnOpened(t, c).Action.Feint == nil) != tc.real {
					t.Error("leitura do mestre ou autor")
				}
			}
			open := lastTurnOpened(t, bc)
			total := *lastTurnOpened(t, mc).Action.Speed.RollCheck.Result
			speed := open.Action.Speed.RollCheck
			if speed.Attempts != nil || speed.SkillValue != nil || speed.Result == nil || (tc.attack && (speed.SkillName != "Legerity" || *speed.Result != total)) ||
				(!tc.attack && (speed.SkillName != "" || *speed.Result != 0 || len(open.Action.TargetID) != 0)) {
				t.Errorf("velocidade pública = %s", rawLast(t, "other", bc, game.MsgTypeTurnOpened)["action"])
			}
			if tc.move {
				m := open.Action.Move
				if m == nil || m.Speed == nil || m.Speed.SkillName != "Accelerate" || m.Speed.Attempts != nil || m.Speed.SkillValue != nil || m.FinalSpeed == nil || *m.FinalSpeed != total || m.Speed.Result == nil || *m.Speed.Result != total {
					t.Errorf("movimento = %+v, esperado %d", m, total)
				}
			}
			if tc.attack && !tc.third && !slices.Contains(optionsIn(t, rawLast(t, "other", bc, game.MsgTypeTurnOpened))[0].Kinds, "repel") {
				t.Error("sem repelir")
			}
			for _, msg := range bc.snapshotMessages() {
				if strings.Contains(strings.ToLower(string(msg.Payload)), "feint") || msg.Type == game.MsgTypeActionChainUpdated {
					t.Errorf("sigilo %s %s", msg.Type, msg.Payload)
				}
			}
			before := lastOf[game.BarsUpdatedPayload](t, bc, game.MsgTypeBarsUpdated)
			for _, c := range before.Characters {
				if c.CharacterID != f.attackerID {
					continue
				}
				if (len(c.ActionSpeeds) > 0) != tc.attack || (len(c.MoveSpeeds) > 0) != tc.move || (tc.move && before.Prices["move"] != total) || (!tc.attack && before.Prices["action"] != 0) {
					t.Errorf("barras antes da liquidação %+v preços %v", c, before.Prices)
				}
			}
			_ = other.Close()
			late := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer late.Close() //nolint:errcheck
			readMessage(t, late)
			lc := collectFrom(late)
			full, raw := fullStateFrom(t, "other", lc)
			if !reflect.DeepEqual(before.Characters, full.Bars.Characters) || !reflect.DeepEqual(before.Prices, full.Bars.Prices) {
				t.Errorf("barras diferentes na reconexão %v e %v", before, full.Bars)
			}
			if full.OpenTurn == nil || strings.Contains(strings.ToLower(string(raw["openTurn"])), "feint") || len(full.Chains) != 0 {
				t.Errorf("reconexão %s", raw["openTurn"])
			} else {
				assertSameActionJSON(t, open.Action, full.OpenTurn.Action, "turn_opened", "openTurn")
			}
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, pc, mc, lc)
			if tc.move {
				after := lastOf[game.BarsUpdatedPayload](t, lc, game.MsgTypeBarsUpdated)
				if len(after.Prices) != 1 || after.Prices["action"] != total {
					t.Errorf("preços reais após liquidação %v", after.Prices)
				}
				for _, c := range after.Characters {
					if c.CharacterID == f.attackerID && (!slices.Equal(c.ActionSpeeds, []int{total}) || len(c.MoveSpeeds) > 0) {
						t.Errorf("cobrança após liquidação %+v", c)
					}
				}
			}
			for _, c := range []*collector{pc, mc, lc} {
				id := rawLast(t, "settled", c, game.MsgTypeResolutionUpdate)["feintActionId"]
				if (!tc.real && string(id) != `"`+open.ActionID.String()+`"`) || (tc.real && id != nil) {
					t.Errorf("revelação = %s", id)
				}
			}
		})
	}
}

func TestFeintAudienceGuards(t *testing.T) {
	f, master, player, other, mc, pc, bc := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	ch := lastOf[game.ActionChainUpdatedPayload](t, mc, game.MsgTypeActionChainUpdated)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": ch.Chain.FeintChecks[0].ID, "subject": map[string]any{"skill": "Hearing"}, "modifier": 80})
	chatBarrier(t, master, mc, pc, bc)
	if len(feintPerceived(t, bc)) != 1 || pc.count("feint_guards_updated") != 0 {
		t.Fatal("leitores após edição")
	}
	for _, c := range []*collector{bc, mc} {
		assertFeintGuard(t, rawLast(t, "guard", c, "feint_guards_updated")["feintGuards"], f.attackerID, f.bystanderID)
	}
	sendWS(t, master, "edit_action", map[string]any{"targetIds": []uuid.UUID{f.victimID}})
	chatBarrier(t, master, mc, pc, bc)
	if got := rawLast(t, "previous", bc, "feint_guards_updated")["feintGuards"]; string(got) != "[]" {
		t.Fatalf("guarda antiga %s", got)
	}
	if pc.count("feint_guards_updated") != 0 {
		t.Fatal("autor recebeu lista vazia")
	}
	late, full, raw := reconnectFullState(t, "previous", other, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer late.Close() //nolint:errcheck
	if full.OpenTurn == nil || full.OpenTurn.Action.Feint == nil || len(full.Chains) != 0 || raw["feintGuards"] != nil {
		t.Fatal("leitura perdida ou Guarda indevida")
	}
}

func assertFeintGuard(t *testing.T, raw json.RawMessage, actor, target uuid.UUID) {
	t.Helper()
	var guards []map[string]uuid.UUID
	if json.Unmarshal(raw, &guards) != nil || len(guards) != 1 || len(guards[0]) != 2 || guards[0]["actorId"] != actor || guards[0]["targetId"] != target {
		t.Fatalf("guarda = %s", raw)
	}
}

func TestFeintAudienceBetweenTurns(t *testing.T) {
	f, master, player, other, mc, pc, bc := feintTable(t, true)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	enqueueChainAttack(t, player, f.attackerID, f.bystanderID, nil)
	if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal("sem sucessora")
	}
	closeTurnAndWait(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	opened := lastTurnOpened(t, mc)
	if got := rawLast(t, "target", bc, game.MsgTypeResolutionUpdate)["feintActionId"]; string(got) != `"`+opened.ActionID.String()+`"` {
		t.Errorf("sem revelação %s", got)
	}
	late, full, raw := reconnectFullState(t, "target", other, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer late.Close() //nolint:errcheck
	if full.OpenTurn != nil || pc.count("feint_guards_updated") != 0 {
		t.Fatal("Guarda exposta")
	}
	assertFeintGuard(t, raw["feintGuards"], f.attackerID, f.bystanderID)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc)
	if got := rawLast(t, "master", mc, "feint_guards_updated")["feintGuards"]; string(got) != "[]" || pc.count("feint_guards_updated") != 0 {
		t.Fatalf("Guarda ao sair da sequência %s", got)
	}
}

// Sem continuação declarada, nenhuma ação volta à fila. O desfazer pedido ainda devolve a sequência,
// e a Guarda particular a mostra ao mestre. Sem o pedido, a interrupção fica.
func TestFeintStatusUndoWithoutSuccessor(t *testing.T) {
	for _, restore := range []bool{true, false} {
		f := newSkillTestFixture(t, nil, nil)
		if _, err := f.session.SetRoundMode(enum.Race); err != nil {
			t.Fatal(err)
		}
		f.setRollSource(faceSource(1))
		seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.bystanderID, 4, 4)}, nil)
		master, player, third, mc, pc, bc := f.connectTable(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		defer third.Close()  //nolint:errcheck
		f.enqueueFeintAtBystander(t, player, mc)
		openNext(t, master, mc)
		chatBarrier(t, master, mc, pc, bc)
		assertFeintGuard(t, rawLast(t, "opening", mc, game.MsgTypeFeintGuardsUpdated)["feintGuards"], f.attackerID, f.bystanderID)
		sendApplyStatus(t, master, map[string]any{"characterIds": []uuid.UUID{f.attackerID}, "kind": "stunned"})
		chatBarrier(t, master, mc, pc, bc)
		if got := rawLast(t, "stunned", mc, game.MsgTypeFeintGuardsUpdated)["feintGuards"]; string(got) != "[]" {
			t.Fatalf("Guarda sob o Atordoado = %s", got)
		}
		ups := statusUpdates(t, mc)
		sendWS(t, master, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": ups[len(ups)-1].StatusEffects[0].ID, "restoreCancelledActions": restore})
		chatBarrier(t, master, mc, pc, bc)
		got := rawLast(t, "undone", mc, game.MsgTypeFeintGuardsUpdated)["feintGuards"]
		if restore {
			assertFeintGuard(t, got, f.attackerID, f.bystanderID)
		} else if string(got) != "[]" {
			t.Fatalf("Guarda sem o pedido = %s", got)
		}
	}
}

func TestFeintAudienceHiddenActor(t *testing.T) {
	h := newHiddenTable(t)
	switchMode(t, h.master, h.mc, enum.Race)
	h.f.inRoomLock(t, func() { h.f.setRollSource(faceSource(1)) })
	h.hide(t, h.f.attackerID, nil)
	h.f.enqueueFeintAtBystander(t, h.player, h.mc)
	h.openNext(t)
	chatBarrier(t, h.master, h.bc, h.mc, h.pc)
	if h.bc.count(game.MsgTypeFeintPerceived) != 0 || h.bc.count("feint_guards_updated") != 0 {
		t.Errorf("Escondido identificado %v", messageTypes(h.bc.snapshotMessages()))
	}
	closeTurnAndWait(t, h.master, h.mc)
	chatBarrier(t, h.master, h.bc, h.mc, h.pc)
	if got := rawLast(t, "hidden", h.bc, game.MsgTypeResolutionUpdate)["feintActionId"]; got != nil {
		t.Errorf("Escondido identificado na liquidação %s", got)
	}
}

func TestFeintAudienceLobby(t *testing.T) {
	f := newCombatFixture(t, inLobby, withVictimPiece)
	f.seedBoardWith(t)
	f.setRollSource(faceSource(1))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	awaitSeated(t, mc, 1)
	sendWS(t, master, "start_match", map[string]any{})
	if !pc.await(game.MsgTypeMatchStarted, 2*time.Second) {
		t.Fatal("partida não iniciada")
	}
	switchMode(t, master, mc, enum.Race)
	f.enqueueFeintingAttackFrom(t, player, f.attackerID, f.victimID)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc)
	// A mesma conta controla o autor e o alvo.
	for _, c := range []*collector{pc, mc} {
		assertFeintGuard(t, rawLast(t, "lobby", c, "feint_guards_updated")["feintGuards"], f.attackerID, f.victimID)
	}
}

func TestFeintAudienceMoveEdit(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	f.setRollSource(topFaceSource{})
	f.seedBoardWith(t)
	master, player, other, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	enqueueChainAttack(t, player, f.attackerID, f.bystanderID, map[string]any{"feint": map[string]any{}, "attack": nil, "move": map[string]any{"category": "Shift", "position": [3]int{5, 4}}})
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	move := lastTurnOpened(t, bc).Action.Move
	if move == nil || move.From == nil || move.From[0] != 4 || move.Position == nil || move.Position[0] != 5 || move.Speed.SkillName != "Brake" || bc.count(game.MsgTypePieceMoved) != 0 {
		t.Errorf("movimento %s", rawLast(t, "move", bc, game.MsgTypeTurnOpened)["action"])
	}
	check := lastOf[game.ActionChainUpdatedPayload](t, mc, game.MsgTypeActionChainUpdated).Chain.FeintChecks[0]
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": check.ID, "modifier": 80})
	chatBarrier(t, master, mc, pc, bc)
	bars := lastOf[game.BarsUpdatedPayload](t, bc, game.MsgTypeBarsUpdated)
	if len(feintPerceived(t, bc)) != 1 || bars.Prices["action"] != 40 || len(bars.Prices) != 1 {
		t.Errorf("preços após leitura %+v", bars.Prices)
	}
	conn, full, _ := reconnectFullState(t, "reader", other, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer conn.Close() //nolint:errcheck
	if full.OpenTurn == nil || full.OpenTurn.Action.Feint == nil || full.Bars.Prices["action"] != 40 {
		t.Fatal("leitura após edição")
	}
}

func TestFeintAudienceGuardSight(t *testing.T) {
	h := newHiddenTable(t)
	switchMode(t, h.master, h.mc, enum.Race)
	h.f.inRoomLock(t, func() { h.f.setRollSource(faceSource(1)) })
	h.f.enqueueFeintAtBystander(t, h.player, h.mc)
	h.openNext(t)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	assertFeintGuard(t, rawLast(t, "target", h.bc, "feint_guards_updated")["feintGuards"], h.f.attackerID, h.f.bystanderID)
	h.hide(t, h.f.attackerID, nil)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	if got := rawLast(t, "target", h.bc, "feint_guards_updated")["feintGuards"]; string(got) != "[]" || h.bc.count("feint_guards_updated") != 2 || h.pc.count("feint_guards_updated") != 0 {
		t.Fatalf("Guarda após Escondido %s", got)
	}
}

func TestFeintAudienceMultiTarget(t *testing.T) {
	f, master, player, other, mc, pc, bc := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	enqueueChainAttack(t, player, f.attackerID, f.bystanderID, map[string]any{"targetId": []uuid.UUID{f.bystanderID, f.victimID}, "tests": chainTests("Acrobatics")})
	if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	assertTotals := func(res game.ResolutionUpdatedPayload) {
		t.Helper()
		if len(res.Targets) != 2 || res.Action.Total == nil {
			t.Fatalf("sem ataque %+v", res)
		}
		for _, target := range res.Targets {
			if target.TargetID == f.bystanderID {
				if target.HitTotal == nil || *target.HitTotal <= *res.Action.Total {
					t.Fatalf("acerto ajustado %+v", target)
				}
			} else if target.HitTotal != nil {
				t.Fatalf("acerto comum %+v", target)
			}
		}
	}
	assertTotals(lastResolutionUpdated(t, mc))
	check := lastChainUpdate(t, "master", mc).Chain.Tests[0]
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": check.ID, "displayMode": "hidden", "difficulty": map[string]any{"value": check.Outcome.Total + 4}})
	chatBarrier(t, master, mc, pc, bc)
	sendWS(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
	chatBarrier(t, master, mc, pc, bc)
	assertTotals(lastResolutionUpdated(t, mc))
	for _, c := range []*collector{pc, bc} {
		res := lastResolutionUpdated(t, c)
		if !res.IsSettled || len(res.Targets) != 2 || res.Action.Total != nil || res.Targets[0].HitTotal != nil || res.Targets[1].HitTotal != nil {
			t.Errorf("CD oculta %+v", res)
		}
	}
}

func TestFeintAudienceOpeningSight(t *testing.T) {
	for _, tc := range []struct {
		name            string
		initiallyHidden bool
	}{{"hide after opening", false}, {"unhide after opening", true}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHiddenTable(t)
			switchMode(t, h.master, h.mc, enum.Race)
			h.f.inRoomLock(t, func() { h.f.setRollSource(topFaceSource{}) })
			var effect uuid.UUID
			if tc.initiallyHidden {
				effect = h.hide(t, h.f.attackerID, nil)
			}
			h.f.enqueueFeintAtBystander(t, h.player, h.mc)
			h.openNext(t)
			open := lastTurnOpened(t, h.bc)
			if open.ActorHidden != tc.initiallyHidden || (open.ActionID == uuid.Nil) != tc.initiallyHidden {
				t.Fatalf("visão inicial %+v", open)
			}
			if tc.initiallyHidden {
				before := h.mc.count(game.MsgTypeStatusEffectsUpdated)
				sendWS(t, h.master, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": effect})
				awaitStatusCount(t, "master", h.mc, before+1)
			} else {
				h.hide(t, h.f.attackerID, nil)
			}
			closeTurnAndWait(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if got := lastResolutionUpdated(t, h.bc).FeintActionID; got != open.ActionID {
				t.Errorf("revelação %v, ação vista %v", got, open.ActionID)
			}
			for _, c := range []*collector{h.pc, h.mc} {
				if lastResolutionUpdated(t, c).FeintActionID != lastTurnOpened(t, c).ActionID {
					t.Error("autor ou mestre perdeu a revelação")
				}
			}
		})
	}
}

func TestFeintAudienceMoveDragHistory(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	f.setRollSource(topFaceSource{})
	f.seedBoardWith(t)
	master, player, other, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	from, to := [3]int{3, 4}, [3]int{5, 4}
	enqueueChainAttack(t, player, f.attackerID, f.bystanderID, map[string]any{"feint": map[string]any{}, "attack": nil, "move": map[string]any{"category": "Dash", "position": to}})
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	sendMasterMove(t, master, f.attackerID, from)
	chatBarrier(t, master, mc, pc, bc)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	whole := moveShape{from: true, position: true}
	assertMoveShape(t, "abertura", rawMoveAt(t, rawLast(t, "alvo", bc, game.MsgTypeTurnOpened)["action"], "move"), whole, from, to)
	if mc.count(game.MsgTypePieceMoved) != 1 {
		t.Fatal("a imitação alterou o tabuleiro")
	}
	sendMasterMove(t, master, f.attackerID, [3]int{4, 4})
	chatBarrier(t, master, mc, pc, bc)
	late, _, raw := reconnectFullState(t, "alvo", other, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer late.Close() //nolint:errcheck
	assertMoveShape(t, "reconexão", rawMoveAt(t, raw["openTurn"], "action", "move"), whole, from, to)
	closeTurnAndWait(t, master, mc)
	f.awaitPersisted(t)
	if mc.count(game.MsgTypePieceMoved) != 2 {
		t.Error("só os dois arrastos devem mover a peça")
	}
	for who, id := range map[string]uuid.UUID{"alvo": f.bystanderUUID, "autor": f.playerUUID, "mestre": f.masterUUID} {
		assertMoveShape(t, who+" no histórico", rawMoveAt(t, f.historyTurnJSON(t, id)["action"], "move"), whole, from, to)
	}
}

func TestFeintAudiencePrivateCounterattack(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	f.setRollSource(faceSource(1))
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.bystanderID, 4, 4)}, nil)
	master, player, other, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	f.enqueueFeintAtBystander(t, player, mc)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	id := lastTurnOpened(t, bc).ActionID
	sendWS(t, other, "attach_reaction", game.ActionPayload{ActorID: f.bystanderID, ReactToID: id, ReactionKind: "counterattack", Attack: &game.AttackPayload{}})
	if !bc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal("contra-ataque recusado", errorCodes(t, bc))
	}
	rid := lastReactionAttached(t, bc).ReactionID
	chatBarrier(t, master, mc, pc, bc)
	if pc.count(game.MsgTypeFeintGuardsUpdated) != 0 || pc.count(game.MsgTypeReactionAttached) != 0 || pc.count(game.MsgTypeReactionOpened) != 0 {
		t.Error("oferta ou resposta privada chegou ao autor")
	}
	sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: rid})
	chatBarrier(t, master, mc, pc, bc)
	for _, c := range []*collector{mc, pc, bc} {
		r := lastOf[game.ReactionOpenedPayload](t, c, game.MsgTypeReactionOpened)
		if r.ReactionID != rid || r.Reaction.ReactToID == nil || *r.Reaction.ReactToID != id || r.Reaction.ReactionKind != "counterattack" {
			t.Fatalf("abertura %+v", r)
		}
	}
	_ = other.Close()
	late := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer late.Close() //nolint:errcheck
	readMessage(t, late)
	lc := collectFrom(late)
	full, raw := fullStateFrom(t, "alvo", lc)
	assertFeintGuard(t, raw["feintGuards"], f.attackerID, f.bystanderID)
	if full.OpenTurn == nil || len(full.OpenTurn.Reactions) != 1 || full.OpenTurn.Action.Feint == nil || len(full.OwnReactions) != 1 || full.OwnReactions[0].ReactionID != rid || !full.OwnReactions[0].Opened {
		t.Fatalf("reconexão %s", raw["openTurn"])
	}
	assertSameActionJSON(t, lastOf[game.ReactionOpenedPayload](t, bc, game.MsgTypeReactionOpened).Reaction, full.OpenTurn.Reactions[0], "abertura", "reconexão")
	closeTurnAndWait(t, master, mc)
	chatBarrier(t, master, mc, pc, lc)
	if pc.count(game.MsgTypeFeintGuardsUpdated) != 0 {
		t.Error("Guarda privada chegou ao autor no fechamento")
	}
	for _, c := range []*collector{mc, pc, lc} {
		res := lastResolutionUpdated(t, c)
		if !res.IsSettled || res.FeintActionID != id || len(res.Counterattacks) != 1 || res.Counterattacks[0].ActionID != rid || res.Counterattacks[0].Result.TargetID != f.attackerID {
			t.Errorf("liquidação %+v", res)
		}
	}
}

func TestFeintMoveRefusesReactionsLikeAnUntargetedMove(t *testing.T) {
	for _, tc := range []struct {
		name  string
		feint bool
	}{{"move", false}, {"feint", true}} {
		for _, kind := range []string{"nothing", "escape"} {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				f := newSkillTestFixture(t, nil, nil)
				if _, err := f.session.SetRoundMode(enum.Race); err != nil {
					t.Fatal(err)
				}
				f.setRollSource(topFaceSource{})
				master, player, other, mc, pc, bc := f.connectNoBoard(t)
				defer master.Close() //nolint:errcheck
				defer player.Close() //nolint:errcheck
				defer other.Close()  //nolint:errcheck
				move := game.ActionPayload{ActorID: f.attackerID, Move: &game.MovePayload{Category: string(enum.Dash), Position: [3]int{4, 5}}}
				if tc.feint {
					move.Feint = &game.RollCheckPayload{}
					move.TargetID = []uuid.UUID{f.bystanderID}
				}
				sendWS(t, player, "enqueue_action", move)
				if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
					t.Fatal(errorCodes(t, pc))
				}
				openNext(t, master, mc)
				chatBarrier(t, master, mc, bc)
				open := lastTurnOpened(t, bc)
				if open.Action.Feint != nil || len(open.Action.TargetID) != 0 {
					t.Fatal("o movimento revelou a intenção")
				}
				enqueueChainAttack(t, other, f.bystanderID, f.attackerID, nil)
				chatBarrier(t, other, mc, bc)
				pending := lastActionQueuedID(t, mc)
				var before matchsession.BarsView
				f.inRoomLock(t, func() { before = f.session.BarsView(true) })
				r := game.ActionPayload{ActorID: f.bystanderID, ReactToID: open.ActionID, ReactionKind: kind}
				if kind == "escape" {
					r.Dodge = &game.DodgePayload{}
					r.Move = &game.MovePayload{Category: string(enum.Dash), Position: [3]int{5, 6}}
				}
				sendWS(t, other, "attach_reaction", r)
				chatBarrier(t, other, mc, bc)
				if bc.count(game.MsgTypeReactionAttached) != 0 || !slices.Equal(errorCodes(t, bc), []string{"game_error"}) || lastError(t, bc).Message != matchsession.ErrReactorNotTargeted.Error() {
					t.Errorf("reação ao movimento: %v", messageTypes(bc.snapshotMessages()))
				}
				f.inRoomLock(t, func() {
					if !f.session.IsQueued(pending) || !reflect.DeepEqual(before, f.session.BarsView(true)) {
						t.Error("reação alterou fila ou barras")
					}
				})
			})
		}
	}
}

func TestFeintAttackRejectsSpreadWithoutGrab(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	master, player, other, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	enqueueChainAttack(t, player, f.attackerID, f.bystanderID, map[string]any{"feint": map[string]any{}, "attack": game.AttackPayload{Spread: "simultaneous"}})
	chatBarrier(t, player, pc, mc)
	if !slices.Equal(errorCodes(t, pc), []string{"game_error"}) || mc.count(game.MsgTypeActionQueued) != 0 {
		t.Fatalf("finta com spread avulso: %v", messageTypes(pc.snapshotMessages()))
	}
}
