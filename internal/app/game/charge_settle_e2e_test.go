package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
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

// A morte pelo último desconto de um tratar (a corrente contra um status, E12) passa pelo caminho
// único da morte: o mestre acrescenta ao golpe já aberto um teste contra o Sangrando do alvo, o
// teste o zera, o último desconto mata, e a esquiva ainda fechada do morto é trocada pela sentada
// como em toda morte — anunciada (resolution_updated novo ao mestre) e registrada no Morto
// (swappedReactionIds).
func TestE2E_ChainTreatDeathSwapsTheUnopenedReaction(t *testing.T) {
	f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	bleed := statuseffect.Effect{
		ID: uuid.New(), CharacterID: f.victimID, Kind: statuseffect.KindBleeding,
		Params: statuseffect.Params{Intensity: 10, Reserve: 6}, AppliedAt: at, UpdatedAt: at,
	}
	f.session.ReplaceStatusEffects(f.victimID, append(f.session.StatusEffectsOf(f.victimID), bleed))
	bleedID := bleed.ID
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	f.openAttackTurn(t, master, player, mc)
	actionID := lastTurnOpened(t, mc).ActionID
	before := pc.count(game.MsgTypeReactionAttached)
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: f.victimID, ReactToID: actionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
	})
	if !awaitCount(pc, game.MsgTypeReactionAttached, before+1, 2*time.Second) {
		t.Fatalf("the dodge was never attached: %v", errorCodes(t, pc))
	}
	dodgeID := lastReactionAttached(t, pc).ReactionID
	chatBarrier(t, master, mc, pc, bc)
	f.inRoomLock(t, func() { f.atTheMinimum(t, f.victimID) })

	resBefore := mc.count(game.MsgTypeResolutionUpdate)
	sendWS(t, master, "add_chain_test", map[string]any{
		"actionId": actionID, "subject": map[string]any{"skill": "Accuracy"}, "position": 0,
		"against": bleedID, "modifier": 50,
	})
	if !awaitStatusKind(mc, f.victimID, statuseffect.KindDead) {
		t.Fatalf("the treat's last discount never killed the victim: %v", errorCodes(t, mc))
	}
	chatBarrier(t, master, mc, pc, bc)

	var bleedingLeft bool
	f.inRoomLock(t, func() {
		_, bleedingLeft = f.session.FindStatusEffect(bleedID)
	})
	if bleedingLeft {
		t.Fatal("the treat did not zero the bleeding")
	}
	if mc.count(game.MsgTypeResolutionUpdate) <= resBefore {
		t.Fatal("the master never got the re-resolved open turn")
	}
	for _, pr := range lastResolutionUpdated(t, mc).PendingReactions {
		if pr.ActorID == f.victimID && (pr.ReactionID == dodgeID || !pr.Seated) {
			t.Fatalf("the dead victim's reaction is still the dodge: %+v", pr)
		}
	}
	deadID := lastEffectID(t, mc, f.victimID, string(statuseffect.KindDead))
	if got := masterSwappedOf(t, mc, f.victimID, deadID); len(got) != 1 || got[0] != dodgeID {
		t.Fatalf("master swappedReactionIds on the Dead = %v, want [%s]", got, dodgeID)
	}
}

// O acerto do turno numa devolução: dentro de um turno aberto, a cobrança do relógio mata o alvo
// (a esquiva dele vira a sentada "nada"); o recuo com refundHp:true para antes da morte tira o
// Morto, e o turno é re-resolvido (resolution_updated novo ao mestre), com a reação sentada de
// quem voltou a viver re-descrita (a padrão, não mais "nada").
func TestE2E_ClockRefundRevivalSettlesTheOpenTurn(t *testing.T) {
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
	chatBarrier(t, cf.masterConn, mc)
	cf.inRoomLock(t, func() {
		cf.bleedOn(t, cf.victimID, 10)
		cf.atTheMinimum(t, cf.victimID)
	})

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
	if !awaitStatusKind(mc, cf.victimID, statuseffect.KindDead) {
		t.Fatal("the charge never killed the victim")
	}
	chatBarrier(t, cf.masterConn, mc)
	victimPending := func() game.PendingReactionPayload {
		t.Helper()
		for _, pr := range lastResolutionUpdated(t, mc).PendingReactions {
			if pr.ActorID == cf.victimID {
				return pr
			}
		}
		t.Fatal("no pending reaction for the victim")
		return game.PendingReactionPayload{}
	}
	dead := victimPending()
	if !dead.Seated || dead.Kind != "nothing" {
		t.Fatalf("the dead victim's pending reaction = %+v, want the seated nothing", dead)
	}

	resBefore := mc.count(game.MsgTypeResolutionUpdate)
	sendWS(t, cf.masterConn, "set_clock", map[string]any{"storyAt": "2000-01-01T00:00:00", "refundHp": true})
	deadline := time.Now().Add(2 * time.Second)
	for mc.count(game.MsgTypeResolutionUpdate) <= resBefore && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	chatBarrier(t, cf.masterConn, mc)
	if mc.count(game.MsgTypeResolutionUpdate) <= resBefore {
		t.Fatalf("the refund never re-resolved the open turn: %v", errorCodes(t, mc))
	}
	var stillDead bool
	cf.inRoomLock(t, func() { stillDead = cf.session.IsDead(cf.victimID) })
	if stillDead {
		t.Fatal("the refund left the Dead")
	}
	for _, e := range lastStatusUpdateFor(t, mc, cf.victimID).StatusEffects {
		if e.Kind == string(statuseffect.KindDead) {
			t.Fatal("the master still sees the Dead after the refund")
		}
	}
	if alive := victimPending(); !alive.Seated || alive.Kind == "nothing" {
		t.Fatalf("the revived victim's pending reaction = %+v, want the seated default", alive)
	}
}
