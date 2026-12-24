package game_test

import (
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
