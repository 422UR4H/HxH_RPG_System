package game_test

import (
	"encoding/json"
	"slices"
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

// refundRevival é a mesa de uma devolução que tira um Morto com ações na fila: o mestre, o jogador
// dono do alvo (e do atacante) e um terceiro jogador com personagem próprio, sem tabuleiro (todos
// veem todos). O alvo tem uma ação na fila, atrás dela está a do terceiro; a cobrança do relógio o
// mata (a ação dele sai, action_cancelled) e o recuo com refundHp:true para antes da morte tira o
// Morto.
type refundRevival struct {
	cf         *clockFixture
	mc, pc, bc *collector
	victimAct  uuid.UUID
	otherAct   uuid.UUID
	dodgeID    uuid.UUID
	// death e refund são, por destinatário, os tipos recebidos na morte (depois da prévia) e na
	// devolução, sem a barreira do chat.
	death, refund map[string][]game.MessageType
	// deathMsgs são as mensagens da morte, por destinatário.
	deathMsgs map[string][]game.Message
}

func typesSince(msgs []game.Message) []game.MessageType {
	var out []game.MessageType
	for _, m := range msgs {
		if m.Type != game.MsgTypeChatMessage {
			out = append(out, m.Type)
		}
	}
	return out
}

func newRefundRevival(t *testing.T, openTurn bool) *refundRevival {
	t.Helper()
	cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}), withBystander)
	master, player, other, mc, pc, bc := cf.connectNoBoard(t)
	t.Cleanup(func() { master.Close(); player.Close(); other.Close() }) //nolint:errcheck
	cf.masterConn, cf.playerConn = master, player
	rr := &refundRevival{cf: cf, mc: mc, pc: pc, bc: bc}
	cs := map[string]*collector{"master": mc, "owner": pc, "other": bc}

	if openTurn {
		cf.openAttackTurn(t, master, player, mc)
		actionID := lastTurnOpened(t, mc).ActionID
		sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
			ActorID: cf.victimID, ReactToID: actionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
		})
		if !awaitCount(pc, game.MsgTypeReactionAttached, 1, 2*time.Second) {
			t.Fatalf("the dodge was never attached: %v", errorCodes(t, pc))
		}
		rr.dodgeID = lastReactionAttached(t, pc).ReactionID
	}
	queued := mc.count(game.MsgTypeActionQueued)
	cf.enqueueAttackAt(t, player, cf.victimID, cf.attackerID)
	if !awaitCount(mc, game.MsgTypeActionQueued, queued+1, 2*time.Second) {
		t.Fatalf("the victim's action was never queued: %v", errorCodes(t, pc))
	}
	cf.enqueueAttackAt(t, other, cf.bystanderID, cf.attackerID)
	if !awaitCount(mc, game.MsgTypeActionQueued, queued+2, 2*time.Second) {
		t.Fatalf("the other player's action was never queued: %v", errorCodes(t, bc))
	}
	chatBarrier(t, master, mc, pc, bc)
	cf.inRoomLock(t, func() {
		q := cf.session.PendingActions()
		if len(q) != 2 || q[0].GetActorID() != cf.victimID || q[1].GetActorID() != cf.bystanderID {
			t.Fatalf("the queue before the charge = %d action(s), want the victim's then the other's", len(q))
		}
		rr.victimAct, rr.otherAct = q[0].GetID(), q[1].GetID()
		cf.bleedOn(t, cf.victimID, 10)
		cf.atTheMinimum(t, cf.victimID)
	})

	sendWS(t, master, "adjust_clock", map[string]any{"deltaSeconds": 1})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	marks := map[string]int{}
	for name, c := range cs {
		marks[name] = len(c.snapshotMessages())
	}
	sendWS(t, master, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
	if !awaitStatusKind(mc, cf.victimID, statuseffect.KindDead) {
		t.Fatal("the charge never killed the victim")
	}
	awaitClockWrites(t, cf, 1)
	chatBarrier(t, master, mc, pc, bc)
	rr.death, rr.refund, rr.deathMsgs = map[string][]game.MessageType{}, map[string][]game.MessageType{}, map[string][]game.Message{}
	for name, c := range cs {
		rr.deathMsgs[name] = c.snapshotMessages()[marks[name]:]
		rr.death[name] = typesSince(rr.deathMsgs[name])
		marks[name] = len(c.snapshotMessages())
	}

	clocks := mc.count(game.MsgTypeClockChanged)
	sendWS(t, master, "set_clock", map[string]any{"storyAt": "2000-01-01T00:00:00", "refundHp": true})
	if !awaitCount(mc, game.MsgTypeClockChanged, clocks+1, 2*time.Second) {
		t.Fatalf("the rewind never moved the clock: %v", errorCodes(t, mc))
	}
	awaitClockWrites(t, cf, 2)
	chatBarrier(t, master, mc, pc, bc)
	for name, c := range cs {
		rr.refund[name] = typesSince(c.snapshotMessages()[marks[name]:])
	}
	return rr
}

// assertKeptCancelled fixa o que a devolução faz com a fila do morto: nada. A ação que a morte
// tirou não volta (nenhum action_restored, nenhuma reaction_restored a ninguém), a fila fica só com
// a do outro jogador, o alvo está vivo, e o gravado é coerente com isso — a linha cancelada da
// morte, uma vez, na gravação da cobrança, e a devolução sem nenhuma.
func (rr *refundRevival) assertKeptCancelled(t *testing.T) {
	t.Helper()
	cf := rr.cf
	for name, c := range map[string]*collector{"master": rr.mc, "owner": rr.pc, "other": rr.bc} {
		for _, typ := range []game.MessageType{game.MsgTypeActionRestored, game.MsgTypeReactionRestored} {
			if n := c.count(typ); n != 0 {
				t.Errorf("the %s got %d %s, want none: the refund gives nothing back", name, n, typ)
			}
		}
	}
	if n := rr.bc.count(game.MsgTypeActionCancelled); n != 0 {
		t.Errorf("the other player got %d action_cancelled for an action that is not theirs", n)
	}
	for _, who := range []string{"master", "owner"} {
		var got []game.ActionCancelledPayload
		for _, m := range rr.deathMsgs[who] {
			if m.Type != game.MsgTypeActionCancelled {
				continue
			}
			var p game.ActionCancelledPayload
			if err := json.Unmarshal(m.Payload, &p); err != nil {
				t.Fatalf("unmarshal action_cancelled: %v", err)
			}
			got = append(got, p)
		}
		if len(got) != 1 || got[0].ActionID != rr.victimAct || !got[0].ByStatus {
			t.Errorf("the %s's action_cancelled at the death = %+v, want the victim's action, by status", who, got)
		}
	}

	var dead bool
	var queue []uuid.UUID
	cf.inRoomLock(t, func() {
		dead = cf.session.IsDead(cf.victimID)
		for _, a := range cf.session.PendingActions() {
			queue = append(queue, a.GetID())
		}
	})
	if dead {
		t.Fatal("the refund left the Dead")
	}
	if !slices.Equal(queue, []uuid.UUID{rr.otherAct}) {
		t.Errorf("the queue after the refund = %v, want only the other player's %s (the victim's %s stays cancelled)",
			queue, rr.otherAct, rr.victimAct)
	}

	writes := cf.repo.chargeWrites()
	if len(writes) != 2 {
		t.Fatalf("clock saves with writes = %d, want the charge and the refund", len(writes))
	}
	if c := writes[0].Automatic.CancelledActions; len(c) != 1 || c[0].UUID != rr.victimAct || c[0].ActorUUID != cf.victimID {
		t.Errorf("the charge's cancelled rows = %+v, want the victim's action once", c)
	}
	if c := writes[1].Automatic.CancelledActions; len(c) != 0 {
		t.Errorf("the refund wrote cancelled rows %+v, want none", c)
	}
	if len(writes[1].Automatic.Refunded) != 1 || len(writes[1].StatusEffects) != 1 || !writes[1].StatusEffects[0].Delete ||
		writes[1].StatusEffects[0].Effect.Kind != statuseffect.KindDead {
		t.Errorf("the refund's writes = %+v, want the charge refunded and the Dead deleted", writes[1])
	}
	if recs := cf.cancelled.snapshot(); len(recs) != 0 {
		t.Errorf("cancelled rows written out of the clock save = %+v, want none", recs)
	}
}

// Com o turno aberto: a cobrança do relógio mata o alvo, que tinha uma ação na fila e a esquiva
// fechada no turno. A morte tira a ação (action_cancelled ao mestre e ao dono) e troca a esquiva
// pela sentada "nada" (resolution_updated ao mestre). A devolução tira o Morto, re-resolve o turno
// ao mestre com a sentada padrão de quem voltou a viver, e NÃO devolve nada: nem a ação (fica
// cancelada, a linha gravada fica) nem a esquiva.
func TestE2E_ClockRefundRevivalKeepsTheQueueCancelled_OpenTurn(t *testing.T) {
	rr := newRefundRevival(t, true)
	cf := rr.cf

	want := map[string][]game.MessageType{
		"master": {game.MsgTypeCharacterHpChanged, game.MsgTypeActionCancelled, game.MsgTypeStatusEffectsUpdated,
			game.MsgTypeResolutionUpdate, game.MsgTypeReactionOptionsUpdated, game.MsgTypeClockChanged},
		"owner": {game.MsgTypeCharacterHpChanged, game.MsgTypeActionCancelled, game.MsgTypeStatusEffectsUpdated,
			game.MsgTypeReactionOptionsUpdated, game.MsgTypeClockChanged},
		"other": {game.MsgTypeStatusEffectsUpdated, game.MsgTypeClockChanged},
	}
	wantRefund := map[string][]game.MessageType{
		"master": {game.MsgTypeCharacterHpChanged, game.MsgTypeStatusEffectsUpdated, game.MsgTypeResolutionUpdate,
			game.MsgTypeReactionOptionsUpdated, game.MsgTypeClockChanged},
		"owner": {game.MsgTypeCharacterHpChanged, game.MsgTypeStatusEffectsUpdated, game.MsgTypeReactionOptionsUpdated, game.MsgTypeClockChanged},
		"other": {game.MsgTypeStatusEffectsUpdated, game.MsgTypeClockChanged},
	}
	for who := range want {
		if !slices.Equal(rr.death[who], want[who]) {
			t.Errorf("the %s at the death got %v, want %v", who, rr.death[who], want[who])
		}
		if !slices.Equal(rr.refund[who], wantRefund[who]) {
			t.Errorf("the %s at the refund got %v, want %v", who, rr.refund[who], wantRefund[who])
		}
	}
	rr.assertKeptCancelled(t)

	var victim []game.PendingReactionPayload
	for _, pr := range lastResolutionUpdated(t, rr.mc).PendingReactions {
		if pr.ActorID == cf.victimID {
			victim = append(victim, pr)
		}
	}
	if len(victim) != 1 || !victim[0].Seated || victim[0].Kind == "nothing" || victim[0].ReactionID == rr.dodgeID {
		t.Fatalf("the revived victim's pending reaction = %+v, want the seated default, not the dodge", victim)
	}
}

// Entre turnos o caminho é o mesmo, sem o turno a re-resolver: a devolução tira o Morto e não
// devolve a ação da fila que a morte tirou.
func TestE2E_ClockRefundRevivalKeepsTheQueueCancelled_BetweenTurns(t *testing.T) {
	rr := newRefundRevival(t, false)

	want := map[string][]game.MessageType{
		"master": {game.MsgTypeCharacterHpChanged, game.MsgTypeActionCancelled, game.MsgTypeStatusEffectsUpdated,
			game.MsgTypeClockChanged},
		"owner": {game.MsgTypeCharacterHpChanged, game.MsgTypeActionCancelled, game.MsgTypeStatusEffectsUpdated,
			game.MsgTypeClockChanged},
		"other": {game.MsgTypeStatusEffectsUpdated, game.MsgTypeClockChanged},
	}
	wantRefund := map[string][]game.MessageType{
		"master": {game.MsgTypeCharacterHpChanged, game.MsgTypeStatusEffectsUpdated, game.MsgTypeClockChanged},
		"owner":  {game.MsgTypeCharacterHpChanged, game.MsgTypeStatusEffectsUpdated, game.MsgTypeClockChanged},
		"other":  {game.MsgTypeStatusEffectsUpdated, game.MsgTypeClockChanged},
	}
	for who := range want {
		if !slices.Equal(rr.death[who], want[who]) {
			t.Errorf("the %s at the death got %v, want %v", who, rr.death[who], want[who])
		}
		if !slices.Equal(rr.refund[who], wantRefund[who]) {
			t.Errorf("the %s at the refund got %v, want %v", who, rr.refund[who], wantRefund[who])
		}
	}
	rr.assertKeptCancelled(t)
}
