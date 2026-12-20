package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

// I-1 da revisão final: uma morte na cobrança do relógio com turno aberto passa pelo mesmo acerto
// de toda mudança de status: a reação não aberta do morto é trocada pela sentada e o mestre recebe
// o resolution_updated novo, já com ela.
func TestE2E_ClockChargeDeathSettlesTheOpenTurn(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}))
	mc, pc := cf.connectCollectors(t)
	cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)
	actionID := lastTurnOpened(t, mc).ActionID

	before := pc.count(game.MsgTypeReactionAttached)
	sendWS(t, cf.playerConn, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: cf.victimID, ReactToID: actionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
	})
	if !awaitCount(pc, game.MsgTypeReactionAttached, before+1, 2*time.Second) {
		t.Fatalf("the dodge was never attached: %v", errorCodes(t, pc))
	}
	dodgeID := lastReactionAttached(t, pc).ReactionID
	chatBarrier(t, cf.masterConn, mc)
	cf.inRoomLock(t, func() {
		cf.bleedOn(t, cf.victimID, 10)
		cf.atTheMinimum(t, cf.victimID)
	})

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1})
	if !mc.await(game.MsgTypeClockJumpPreview, 2*time.Second) {
		t.Fatalf("no preview: %v", errorCodes(t, mc))
	}
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	resBefore := mc.count(game.MsgTypeResolutionUpdate)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
	if !awaitStatusKind(mc, cf.victimID, statuseffect.KindDead) {
		t.Fatal("the charge never killed the victim")
	}
	chatBarrier(t, cf.masterConn, mc)

	if mc.count(game.MsgTypeResolutionUpdate) <= resBefore {
		t.Fatal("the master never got the re-resolved open turn")
	}
	for _, pr := range lastResolutionUpdated(t, mc).PendingReactions {
		if pr.ActorID == cf.victimID && (pr.ReactionID == dodgeID || !pr.Seated) {
			t.Fatalf("the dead victim's reaction is still the dodge: %+v", pr)
		}
	}
}
