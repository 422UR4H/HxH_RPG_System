package game

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// O relógio que cobra os status (fase 3, PR 2; E6, E7, E8, L2, L11). Cada segundo da história
// depois da marca "cobrado até" é cobrado uma vez:
//
//   - avançar (adjust_clock/set_clock para a frente, change_scene, change_map): a sessão simula o
//     trecho. Se alguém perde Vida ou morre de frio, o relógio para e o mestre recebe
//     clock_jump_preview. O mesmo comando com confirmPreview aplica a mesma simulação.
//     Nos demais avanços aplica direto. O change_scene e o change_map nunca recuam.
//   - recuar com Vida a devolver: o relógio NÃO anda e o mestre recebe clock_rewind_question;
//     o mesmo comando com refundHp decide (true devolve a Vida e traz a marca; false só move);
//   - tempo real: um tick de 1 s cobra até o agora (causa realTime) e, antes do segundo que
//     mataria, pausa no anterior com motivo dying (o mestre recebe dying_warning; os jogadores,
//     awaitingMaster). O ▶ seguinte deixa aquele segundo cobrar e a morte entra.
//
// Gravação: a cobrança entra nas pendências da sala como uma unidade (recordChargeLocked) e o
// Save do relógio do próprio comando a leva na transação dele (persistClock). No tempo real, só
// os segundos em que algo aconteceu (Vida, efeito, teste, morte) gravam na hora; a marca sozinha
// vai com o checkpoint de 60 s — o mesmo que o relógio já aceita perder num reinício, e a marca
// atrasada só faz cobrar de novo segundos em que nada aconteceu.

// defaultRealTimeChargeEvery é o intervalo do tick do tempo real (1 round = 1 s).
const defaultRealTimeChargeEvery = time.Second

const (
	previewGoneText = "Essa prévia não existe mais. Peça o salto de novo."
	previewStale    = "clock_preview_stale"
)

// clockPreview é a prévia de agora: o comando (kind e destino) e a simulação guardada.
type clockPreview struct {
	id   uuid.UUID
	kind string
	to   time.Time
	plan *matchsession.ChargePlan
}

// dyingWarning é o tempo real parado antes de uma morte: quem morreria e o segundo.
type dyingWarning struct {
	ids []uuid.UUID
	at  time.Time
}

// clockHold é a resposta de um comando que NÃO moveu o relógio: a prévia ou a pergunta (só ao
// mestre) e, com o tempo real ligado, a pausa awaitingMaster.
type clockHold struct {
	elapsed elapsedCharge
	msg     Message
	pause   *clock.Pause
}

// clockOutcome é o que o lado da cobrança decidiu sob a trava: um erro ao mestre, uma espera
// (hold), ou o que anunciar depois de mover o relógio.
type clockOutcome struct {
	errCode, errText string
	hold             *clockHold
	news             chargeNews
}

// clockPlanFn valida o comando (adjust/set) sem mutar e devolve de onde e para onde o relógio vai.
type clockPlanFn func(sess *matchsession.MatchSession, real time.Time) (from, to time.Time, err error)

// handleClockMove é o adjust_clock e o set_clock: as recusas de antes, depois a prévia (avanço com
// perda de Vida ou morte por frio) ou a pergunta (recuo com Vida a devolver). O movimento e a
// cobrança são gravados juntos (persistClock) antes de anunciar.
func (r *Room) handleClockMove(client *Client, kind string, plan clockPlanFn, confirm *uuid.UUID, refundHp *bool) {
	sess := r.sessionForClock(client)
	if sess == nil {
		return
	}
	r.mu.Lock()
	if r.ending {
		// O fim está sendo gravado: nenhuma cobrança do relógio entra nele.
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("match_already_ended", gameErrorText(matchsession.ErrMatchEnded)))
		return
	}
	if confirm != nil && (r.clockPreview == nil || r.clockPreview.id != *confirm) {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("invalid_payload", previewGoneText))
		return
	}
	real := r.now()
	from, to, err := plan(sess, real)
	if err != nil {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage(clockErrorCode(err), gameErrorText(err)))
		return
	}
	// Uma confirmação só autoriza avanço. Nem refundHp pode convertê-la em recuo.
	if confirm != nil && !to.After(from) {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage(previewStale, gameErrorText(matchsession.ErrChargePlanStale)))
		return
	}
	var paid elapsedCharge
	if confirm == nil {
		paid = r.chargeElapsedLocked(sess, real)
		if paid.pause != nil {
			// O aviso antecede o comando. O destino relativo e as
			// recusas agora partem do último segundo em vida.
			r.mu.Unlock()
			r.finishElapsed(sess, paid)
			r.handleClockMove(client, kind, plan, confirm, refundHp)
			return
		}
	}
	var o clockOutcome
	if to.After(from) {
		o = r.chargeForwardLocked(sess, kind, to, confirm, real)
	} else {
		o = r.rewindLocked(sess, from, to, refundHp, real)
	}
	if o.errCode != "" || o.hold != nil {
		r.mu.Unlock()
		if o.hold != nil {
			o.hold.elapsed = paid
		} else {
			r.finishElapsed(sess, paid)
		}
		r.deliverClockOutcome(client, sess, o)
		return
	}
	// Já validado (PlanMove, mesma trava, mesmo instante): o movimento não falha.
	if _, err := r.deps.ClockUC.Set(sess, r.masterUUID, client.userUUID, to, true, real); err != nil {
		log.Printf("clock %s of match %s: the validated move failed after the charge: %v", kind, r.matchUUID, err)
	} else if r.clockPreview != nil {
		// O id continua conhecido. Voltar à hora inicial não restaura a prévia.
		r.clockPreview.plan.Invalidate()
	}
	mv := r.noteClockMoveLocked(from, to, real)
	r.dyingWarning, r.deathAllowedAt = nil, nil
	r.mu.Unlock()
	r.finishClockMove(sess, kind, from, to, mv, paid, o.news)
}

// deliverClockOutcome manda o erro, ou a espera: grava a pausa (se o tempo real corria), manda a
// prévia ou a pergunta ao mestre e anuncia a pausa à mesa. O chamador NÃO segura r.mu.
func (r *Room) deliverClockOutcome(client *Client, sess *matchsession.MatchSession, o clockOutcome) {
	if o.errCode != "" {
		client.SendMessage(NewErrorMessage(o.errCode, o.errText))
		return
	}
	var pauseData []byte
	if o.hold.pause != nil {
		r.persistClock(sess, pauseEvent(o.hold.pause), "clock awaiting master")
		pauseData = r.clockChangedData(sess, pauseChange(o.hold.pause))
	}
	r.announceElapsed(sess, o.hold.elapsed)
	client.SendMessage(o.hold.msg)
	if pauseData != nil {
		r.broadcastInOrder(pauseData)
	}
}

// holdForMasterLocked pausa o tempo real (se corria) para a prévia ou a pergunta: o tempo real
// cobraria segundos e tornaria a resposta velha. O chamador segura r.mu (escrita).
func (r *Room) holdForMasterLocked(sess *matchsession.MatchSession, msg Message, real time.Time) *clockHold {
	h := &clockHold{msg: msg, pause: sess.Clock().Pause(clock.PauseAwaitingMaster, real)}
	if h.pause != nil {
		r.clearClockMergeLocked()
	}
	return h
}

// chargeForwardLocked cobra o avanço até `to` (causa clock) ou pede a prévia. confirm != nil é a
// confirmação (já conferido que é a prévia de agora). O chamador segura r.mu (escrita).
func (r *Room) chargeForwardLocked(
	sess *matchsession.MatchSession, kind string, to time.Time, confirm *uuid.UUID, real time.Time,
) clockOutcome {
	var plan *matchsession.ChargePlan
	if confirm != nil {
		pv := r.clockPreview
		if pv.kind != kind || !pv.to.Equal(to) {
			return clockOutcome{errCode: previewStale, errText: gameErrorText(matchsession.ErrChargePlanStale)}
		}
		plan = pv.plan
	} else {
		plan = sess.SimulateCharge(to, matchsession.ChargeClock, false)
		if plan.NeedsPreview() {
			return clockOutcome{hold: r.previewLocked(sess, kind, to, plan, real)}
		}
	}
	queuedBefore := r.queuedForChargeLocked(sess, plan)
	res, err := sess.ApplyCharge(plan, real.Truncate(time.Microsecond))
	if err != nil {
		return clockOutcome{errCode: previewStale, errText: gameErrorText(err)}
	}
	if confirm != nil {
		r.clockPreview = nil
	}
	return clockOutcome{news: r.recordChargeLocked(res, sess.GetActiveRound(), nil, queuedBefore)}
}

// previewLocked guarda a prévia (troca a anterior) e monta o clock_jump_preview. O chamador segura
// r.mu (escrita).
func (r *Room) previewLocked(
	sess *matchsession.MatchSession, kind string, to time.Time, plan *matchsession.ChargePlan, real time.Time,
) *clockHold {
	plan.HoldAt(sess.Clock().Now(real))
	pv := &clockPreview{id: uuid.New(), kind: kind, to: to, plan: plan}
	r.clockPreview = pv
	return r.holdForMasterLocked(sess, NewServerMessage(MsgTypeClockJumpPreview, jumpPreviewPayloadOf(pv.id, plan)), real)
}

func jumpPreviewPayloadOf(id uuid.UUID, plan *matchsession.ChargePlan) ClockJumpPreviewPayload {
	out := ClockJumpPreviewPayload{
		PreviewID: id, From: clock.FormatStory(plan.From), To: clock.FormatStory(plan.To),
		Characters: []JumpPreviewCharacterPayload{},
	}
	for _, pv := range plan.Preview() {
		c := JumpPreviewCharacterPayload{
			CharacterID: pv.CharacterID, HPLost: pv.HPLost, HP: pv.HP, MaxHP: pv.MaxHP, Dies: pv.Dies,
			EndingEffects: []EndingEffectPayload{},
		}
		for _, e := range pv.Ending {
			c.EndingEffects = append(c.EndingEffects, EndingEffectPayload{ID: e.ID, Kind: string(e.Kind)})
		}
		out.Characters = append(out.Characters, c)
	}
	return out
}

// rewindLocked é o recuo para `to` (L2): sem Vida a devolver no trecho, só move; com, pergunta ao
// mestre (refundHp nil) ou aplica a resposta — true devolve (a Vida, o Morto por perda de Vida, a marca volta a
// `to`), false só move (a marca fica). O chamador segura r.mu (escrita).
func (r *Room) rewindLocked(
	sess *matchsession.MatchSession, from, to time.Time, refundHp *bool, real time.Time,
) clockOutcome {
	lines := sess.RefundPreview(to)
	if len(lines) == 0 {
		return clockOutcome{}
	}
	if refundHp == nil {
		q := ClockRewindQuestionPayload{
			From: clock.FormatStory(from), To: clock.FormatStory(to),
			Characters: make([]RewindQuestionCharacterPayload, 0, len(lines)),
		}
		for _, l := range lines {
			q.Characters = append(q.Characters, RewindQuestionCharacterPayload{
				CharacterID: l.CharacterID, HPRefund: l.HPRefund, HP: l.HP, MaxHP: l.MaxHP, Revives: l.Revives,
			})
		}
		return clockOutcome{hold: r.holdForMasterLocked(sess, NewServerMessage(MsgTypeClockRewindQuestion, q), real)}
	}
	if !*refundHp {
		return clockOutcome{}
	}
	queuedBefore := r.queuedSnapshotLocked(sess)
	rr, err := sess.Refund(to, real.Truncate(time.Microsecond))
	if err != nil {
		return clockOutcome{errCode: "game_error", errText: gameErrorText(err)}
	}
	return clockOutcome{news: r.recordRefundLocked(sess, rr, queuedBefore)}
}

// recordRefundLocked guarda a devolução para a gravação do recuo, como uma cobrança: a saída do
// Morto (evento removed) nos efeitos pendentes, as fichas, as linhas novas do livro (a parte que
// fica de uma cobrança que atravessava o ponto) e as devolvidas (refunded_at). Devolve o que
// anunciar: character_hp_changed (positivo) e status_effects_updated — e, pelo acerto de toda
// mudança de status (settleChargeLocked), a fila re-descrita e, com turno aberto, a reação sentada
// de quem voltou a viver e a resolução nova. O chamador segura r.mu (escrita).
func (r *Room) recordRefundLocked(
	sess *matchsession.MatchSession, rr *matchsession.RefundResult, queuedBefore map[uuid.UUID][]byte,
) chargeNews {
	if rr == nil {
		return chargeNews{}
	}
	now := r.now().Truncate(time.Microsecond)
	writes := slices.Clone(rr.Revived)
	r.stampStatusEventsLocked(writes, statusInstant{
		at: now, sight: r.sessionSightLocked(), hidden: r.sessionHiddenFromLocked(), round: sess.GetActiveRound(),
		noTurn: true,
	})
	r.preserveTurnEventsLocked(writes)
	r.unwrittenStatusEffects = append(r.unwrittenStatusEffects, writes...)
	r.markSheetsUnwrittenLocked(rr.Healed)
	r.unwrittenAutomatic.Charges = append(r.unwrittenAutomatic.Charges, rr.Charges...)
	r.holdRefundedLocked(rr.Refunded, rr.RefundedAt)
	out := chargeNews{session: sess, damaged: rr.Healed, chars: slices.Clone(rr.Characters)}
	r.settleChargeLocked(&out, writes, nil, queuedBefore)
	return out
}

// ─── troca de cena ──────────────────────────────────────────────────────────

// sceneChargeLocked decide a cobrança da troca de cena (uma cobrança clock do trecho todo): a
// confirmação usa a prévia guardada. Se a simulação prevê perda de Vida ou morte por frio,
// pede a prévia (hold) antes de trocar. plan nil sem hold e sem erro = nada a cobrar.
// O chamador segura r.mu (escrita).
func (r *Room) sceneChargeLocked(
	client *Client, sess *matchsession.MatchSession, sc matchsession.SceneClose, confirm *uuid.UUID, real time.Time,
) (*matchsession.ChargePlan, *clockHold, error) {
	if confirm != nil {
		if r.clockPreview.kind != "scene" {
			return nil, nil, matchsession.ErrChargePlanStale
		}
		return r.clockPreview.plan, nil, nil
	}
	plan, err := r.deps.ChangeSceneUC.Simulate(sess, r.masterUUID, client.userUUID, sc)
	if err != nil {
		return nil, nil, err
	}
	if plan.NeedsPreview() {
		return nil, r.previewLocked(sess, "scene", plan.To, plan, real), nil
	}
	return plan, nil, nil
}

// ─── tempo real ─────────────────────────────────────────────────────────────

// ChargeRealTimeForTest roda um tick do tempo real na hora (os testes não esperam o ticker).
func (r *Room) ChargeRealTimeForTest() { r.chargeRealTime() }

// chargeRealTime é o tick do tempo real (E8): com o relógio rodando, cobra até o agora (causa
// realTime), parando antes do segundo que mataria alguém — aí pausa no segundo anterior com motivo
// dying. Depois do ▶ que segue um dying, o segundo da morte é cobrado sem parar (deathAllowedAt).
// Grava na hora só quando algo aconteceu; a marca sozinha vai com o checkpoint. Um tick por vez.
func (r *Room) chargeRealTime() {
	if !r.realTimeBusy.CompareAndSwap(false, true) {
		return
	}
	defer r.realTimeBusy.Store(false)
	// Uma troca de mapa planeja o relógio (o retrato que o ApplyMapChange instala), grava e só
	// então aplica: um segundo cobrado no meio subiria a marca da sessão por baixo do retrato, que
	// a recuaria, e o mesmo segundo seria cobrado de novo. O tick espera a troca acabar (ela pausa
	// o relógio). A mesma ordem do resto: transitionMu → clockPersistMu → persistMu → r.mu.
	r.transitionMu.RLock()
	defer r.transitionMu.RUnlock()

	r.mu.Lock()
	sess := r.session
	if sess == nil || r.ending || !sess.Clock().Running() || sess.IsEnded() {
		r.mu.Unlock()
		return
	}
	paid := r.chargeElapsedLocked(sess, r.now())
	hook, afterPersist := r.afterTickCharge, r.afterTickPersist
	r.mu.Unlock()
	if hook != nil {
		hook()
	}

	r.persistElapsed(sess, paid)
	if afterPersist != nil {
		afterPersist()
	}
	r.announceElapsedIfActive(sess, paid)
}

func (r *Room) announceElapsedIfActive(sess *matchsession.MatchSession, paid elapsedCharge) {
	r.announceClockIfActive(func() { r.announceElapsed(sess, paid) })
}

// A mesma proteção vale para os testes automáticos que esperaram a corrente.
func (r *Room) announceClockIfActive(send func()) {
	// N-2: o end_match pode ter tomado a vez entre a cobrança e aqui (a cobrança foi com o fim):
	// nada depois do match_ended. A decisão espera o desfecho do fim: o end_match segura
	// clockPersistMu do "encerrando" até o match_ended (ou até a falha), então, com ela, a partida
	// está encerrada ou não está encerrando. Um fim que falha não cala o tick (a mesa receberia a
	// Vida e o relógio dele nunca). Os avisos saem com ela segura, para nenhum fim começar e mandar
	// o match_ended antes deles.
	r.clockPersistMu.Lock()
	defer r.clockPersistMu.Unlock()
	if r.endingOrEnded() {
		return
	}
	send()
}

// announceDyingPause manda a pausa antes da morte: o clock_changed com o motivo projetado (dying
// ao mestre, awaitingMaster aos jogadores — só o announce_dying conta à mesa quem está morrendo),
// um retrato e um seq só; depois o dying_warning, só ao mestre. Na pista direta, nesta ordem para
// o mestre. O chamador NÃO segura r.mu.
func (r *Room) announceDyingPause(sess *matchsession.MatchSession, p *clock.Pause, warning *dyingWarning) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Cada pausa cria seu próprio aviso, mesmo para a mesma ficha no mesmo segundo.
	// Confira a identidade e enfileire sob a mesma trava que o play usa para retirá-lo.
	if warning == nil || r.dyingWarning != warning {
		return
	}
	r.clockSeq++
	state := r.clockPayloadLocked(sess)
	change := pauseChange(p)
	for id, c := range r.clients {
		projected := change
		if id != r.masterUUID {
			projected.Reason = string(clock.PauseAwaitingMaster)
		}
		c.SendMessage(NewServerMessage(MsgTypeClockChanged, ClockChangedPayload{Clock: state, Change: projected}))
	}
	if master := r.clients[r.masterUUID]; master != nil {
		master.SendMessage(NewServerMessage(MsgTypeDyingWarning, *r.dyingWarningPayloadLocked()))
	}
}

// dyingWarningPayloadLocked é o dying_warning de agora; nil sem aviso. O chamador segura r.mu.
func (r *Room) dyingWarningPayloadLocked() *DyingWarningPayload {
	if r.dyingWarning == nil {
		return nil
	}
	return &DyingWarningPayload{CharacterIDs: slices.Clone(r.dyingWarning.ids), At: clock.FormatStory(r.dyingWarning.at)}
}

// allowDeathOnPlayLocked: o ▶ depois de um aviso de morte deixa aquele segundo cobrar (a morte
// entra no tick em que o relógio chegar lá) e o aviso some. O chamador segura r.mu (escrita).
func (r *Room) allowDeathOnPlayLocked() {
	if r.dyingWarning == nil {
		return
	}
	at := r.dyingWarning.at
	r.deathAllowedAt = &at
	r.dyingWarning = nil
}

// ─── announce_dying ─────────────────────────────────────────────────────────

var errAnnounceDyingPayload = errors.New("announce_dying payload")

// handleAnnounceDying é o botão de tornar pública a mensagem (E8): character_dying a cada jogador
// que vê o personagem agora (visão e Escondido), um por personagem; o mestre não a recebe. Não
// grava nada.
func (r *Room) handleAnnounceDying(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
		return
	}
	var payload AnnounceDyingPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para anunciar quem está morrendo."))
		return
	}
	if err := validAnnounceIDs(payload.CharacterIDs); err != nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Escolha ao menos um personagem."))
		return
	}
	r.mu.RLock()
	sess := r.session
	if sess == nil {
		r.mu.RUnlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	}
	for _, id := range payload.CharacterIDs {
		if _, err := sess.GetCharSheet(id); err != nil {
			r.mu.RUnlock()
			client.SendMessage(NewErrorMessage("unknown_character", "Esse personagem não está na partida."))
			return
		}
	}
	type delivery struct {
		c   *Client
		ids []uuid.UUID
	}
	var out []delivery
	for pid, c := range r.clients {
		if pid == r.masterUUID {
			continue
		}
		d := delivery{c: c}
		for _, id := range payload.CharacterIDs {
			if r.seesCharacterLocked(pid, id) {
				d.ids = append(d.ids, id)
			}
		}
		if len(d.ids) > 0 {
			out = append(out, d)
		}
	}
	r.mu.RUnlock()
	for _, d := range out {
		for _, id := range d.ids {
			d.c.SendMessage(NewServerMessage(MsgTypeCharacterDying, CharacterDyingPayload{CharacterID: id}))
		}
	}
}

func validAnnounceIDs(ids []uuid.UUID) error {
	if len(ids) == 0 {
		return errAnnounceDyingPayload
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return errAnnounceDyingPayload
		}
		seen[id] = true
	}
	return nil
}

// closeSceneWithCharge fecha o par antigo da troca de cena (CloseSceneAndRound) levando a cobrança
// pendente — a do trecho da troca e o que uma gravação anterior deixou — na mesma transação, com o
// relógio. Só quando nenhum fim de round anterior está pendente (as canceladas apontariam um round
// que não é linha): senão a cobrança fica para o próximo gravador. persistMu da cópia ao descarte.
// O chamador NÃO segura r.mu.
func (r *Room) closeSceneWithCharge(end appmatch.RoundEnd, clk *clock.Snapshot) error {
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	charged := !r.unwrittenAutomatic.Empty()
	carry := charged && len(r.unwrittenRoundEnds) == 0
	if charged && !carry {
		// M-1: o relógio leva a marca da cobrança; sem o livro na mesma transação, ele não vai —
		// fica na memória e vai com a cobrança no próximo gravador (o retrato nunca à frente do livro).
		clk = nil
	}
	var w appmatch.RoundCloseWrites
	var sheets map[uuid.UUID]*pendingSheet
	if carry {
		w, sheets = r.pendingClockChargeWritesLocked()
	}
	r.mu.RUnlock()
	if err := r.deps.RoundRepo.CloseSceneAndRound(context.Background(), r.matchUUID, end, clk, w); err != nil {
		return err
	}
	if carry {
		r.mu.Lock()
		r.forgetRoundCloseWritesLocked(w, sheets)
		r.mu.Unlock()
	}
	return nil
}
