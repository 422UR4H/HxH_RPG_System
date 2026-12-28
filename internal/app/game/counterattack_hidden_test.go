package game_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
)

// A defesa que sai do turno por não ter respondido a nada não leva consigo quem percebia o autor
// do contra-ataque: cada reação tem o próprio registro de Escondido.
func TestIdleDefenseKeepsTheHiddenRecordOfTheCounterattack(t *testing.T) {
	for _, openDefense := range []bool{false, true} {
		f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
		seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.npcID, 4, 4)}, nil)
		master, player, blind, mc, pc, bc := f.connectTable(t)
		h := hiddenTable{f: f, master: master, player: player, blind: blind, mc: mc, pc: pc, bc: bc}
		h.hide(t, f.npcID, map[string]any{"mode": "players", "playerIds": []string{f.playerUUID.String()}})
		enqueueChainAttack(t, player, f.attackerID, f.npcID, map[string]any{"tests": chainTests("Acrobatics")})
		awaitChainCount(t, "master", mc, 1)
		m := lastChainUpdate(t, "master", mc)
		chatBarrier(t, master, mc, pc, bc)
		f.setMargin(t, m, -10)
		openNext(t, master, mc)
		opts := optionsIn(t, rawLast(t, "master", mc, "turn_opened"))
		sendWS(t, master, "attach_reaction", game.ActionPayload{ActorID: f.npcID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: opts[0].Attack})
		if !mc.await(game.MsgTypeReactionAttached, 2*time.Second) {
			t.Fatal(errorCodes(t, mc))
		}
		rid := lastReactionAttached(t, mc).ReactionID
		sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: rid})
		chatBarrier(t, master, mc, pc, bc)
		var seat, turnID uuid.UUID
		f.inRoomLock(t, func() {
			tn := f.session.GetActiveRound().CurrentTurn()
			turnID = tn.GetID()
			seat = tn.ReactionForParent(f.attackerID, rid).GetID()
		})
		if openDefense {
			sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: seat})
			chatBarrier(t, master, mc, pc, bc)
		}
		sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "breaks": "no"})
		chatBarrier(t, master, mc, pc, bc)
		closeTurnAndWait(t, master, mc)
		f.awaitPersistedTurn(t, turnID)
		if hist := f.historyTurnJSON(t, f.bystanderUUID); strings.Contains(string(hist["reactions"]), rid.String()) {
			t.Errorf("defesa aberta = %t: o terceiro vê a reação do Escondido: %s", openDefense, hist["reactions"])
		}
		master.Close() //nolint:errcheck
		player.Close() //nolint:errcheck
		blind.Close()  //nolint:errcheck
	}
}

func TestInvisibleCounterattackNeverProbesReach(t *testing.T) {
	for _, tc := range []struct {
		name          string
		row           int
		wall, missing bool
	}{
		{"adjacent", 5, false, false}, {"far", 9, false, false}, {"behind wall", 5, true, false}, {"absent", 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
			pieces := []mapentity.Piece{squarePiece(victimPieceID, f.victimID, 3, 4)}
			if !tc.missing {
				pieces = append(pieces, squarePiece(attackerPieceID, f.npcID, 3, tc.row))
			}
			var walls []mapentity.WallSegment
			if tc.wall {
				walls = []mapentity.WallSegment{reachDoor(true)}
			}
			seedGeomBoard(t, f, squareGeomGrid, pieces, walls)
			master, player, blind, mc, pc, bc := f.connectTable(t)
			defer func() { _ = master.Close(); _ = player.Close(); _ = blind.Close() }()
			h := hiddenTable{f: f, master: master, player: player, blind: blind, mc: mc, pc: pc, bc: bc}
			h.hide(t, f.npcID, nil)
			enqueueChainAttack(t, master, f.npcID, f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
			awaitChainCount(t, "master", mc, 1)
			m := lastChainUpdate(t, "master", mc)
			chatBarrier(t, master, mc, pc, bc)
			f.setMargin(t, m, -10)
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			opts := optionsIn(t, rawLast(t, "owner", pc, "reaction_options_updated"))
			if len(opts) != 1 {
				t.Fatalf("options: %+v", opts)
			}
			opt := opts[0]
			if slices.Contains(opt.Kinds, "counterattack") || opt.MeleeReachable != nil || opt.RangedReachable != nil || opt.Attack != nil || opt.ReactToID == m.ActionID {
				t.Errorf("leaked offer: %+v", opt)
			}
			for _, w := range []string{"Sword", "Bow"} {
				sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: opt.ReactToID, ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &w}})
				chatBarrier(t, player, mc, pc, bc)
			}
			if pc.count(game.MsgTypeReactionAttached) != 0 || !slices.Equal(errorCodes(t, pc), []string{"game_error", "game_error"}) {
				t.Errorf("probe result %v", errorCodes(t, pc))
			}
		})
	}
}

func TestGrantDoesNotRewriteOpenTurn(t *testing.T) {
	h := newHiddenTable(t)
	hid := h.hide(t, h.f.npcID, nil)
	h.openNPCAttack(t)
	n := h.mc.count(game.MsgTypeStatusEffectsUpdated)
	sendWS(t, h.master, "edit_status_effect", map[string]any{"statusEffectId": hid, "visibility": map[string]any{"mode": "public"}})
	awaitStatusCount(t, "master", h.mc, n+1)
	assertReduced(t, "bystander", h.f.reconnectOpenTurn(t, h.blind, h.f.bystanderUUID), "actorId", "actionId", "action")
}

func TestCounterattackRequiresVisiblePieceEvenWhenBothCharactersShareAnOwner(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	hidden := squarePiece(attackerPieceID, f.attackerID, 3, 4)
	hidden.Visible = false
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{hidden, squarePiece(victimPieceID, f.victimID, 4, 4)}, nil)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer func() { _ = master.Close(); _ = player.Close(); _ = blind.Close() }()
	if hasPiece(lastMapFullState(t, pc).Pieces, attackerPieceID) {
		t.Fatal("manually hidden piece on the map")
	}
	attack := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, attack, -10)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	opts := optionsIn(t, rawLast(t, "owner", pc, game.MsgTypeTurnOpened))
	if len(opts) != 1 || slices.Contains(opts[0].Kinds, "counterattack") || opts[0].MeleeReachable != nil || opts[0].RangedReachable != nil {
		t.Errorf("offered a strike at a hidden piece: %+v", opts)
	}
	sword := "Sword"
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: attack.ActionID,
		ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &sword}})
	chatBarrier(t, player, mc, pc, bc)
	if pc.count(game.MsgTypeReactionAttached) != 0 || !slices.Equal(errorCodes(t, pc), []string{"game_error"}) {
		t.Errorf("counterattack accepted against a hidden piece: %v", errorCodes(t, pc))
	}
}
