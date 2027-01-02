package game

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// A cobrança dos status (E5) e os testes automáticos (E9) na sala. A sessão cobra e rola; a sala
// carimba os eventos (com a linha do livro como causa, sem ação), fixa quem lê cada teste no
// instante, guarda tudo para a gravação do comando que a causou e anuncia, nesta ordem, na pista
// direta: character_hp_changed → action_cancelled → status_effects_updated → automatic_tests.
//
// Gravação (regra da casa: um comando do mestre, uma transação). Os efeitos e seus eventos vão para
// unwrittenStatusEffects, as fichas para unwrittenSheets e o livro e os testes para
// unwrittenAutomatic; o persistClosedTurn (um turno fechou no mesmo comando) ou o persistRoundClose
// (não fechou) os leva na transação dele, e uma falha os deixa pendentes para a próxima gravação
// (unwritten.go), como os fins de round.

// chargeNews é o que recordChargeLocked deixou para anunciar e gravar sem a trava.
type chargeNews struct {
	session     *matchsession.MatchSession
	damaged     []matchsession.DamagedCharacter
	cancelled   []cancelledNotice
	chars       []uuid.UUID
	laterStatus []uuid.UUID
	batchStatus *settledStatus
	tests       []*skilltest.Check
	// Fichas da cobrança cujas listas podem esperar uma corrente.
	related []uuid.UUID
	// O acerto da fila e do turno aberto (settleChargeLocked, I-1 da revisão final): as canceladas
	// a gravar já (fora de turno), a fila re-descrita ao mestre, as âncoras que seguiram uma
	// reação refeita e a resolução nova do turno aberto.
	cancelWrites []*cancelledWrite
	requeued     []ActionQueuedPayload
	followed     []uuid.UUID
	turnID       uuid.UUID
	res          *domainservice.TurnResolution
	resAge       uint64
}

// recordChargeLocked registra uma cobrança na sala: carimba os eventos (TickID = a linha do livro,
// round = closedIn), guarda efeitos, fichas, livro e testes para a gravação, fixa os leitores dos
// testes e registra as ações da fila que o Morto ou o Inconsciente tirou, no turno que fechou
// no mesmo comando (closed) ou fora de turno. nil = nada. queuedBefore é a fila que o mestre tinha antes da
// cobrança (queuedForChargeLocked; nil = quem chama re-descreve a fila por conta própria): uma
// cobrança do relógio ou do tempo real passa pelo mesmo acerto de toda mudança de status
// (settleChargeLocked).
//
// O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) recordChargeLocked(
	res *matchsession.ChargeResult, closedIn *roundentity.Round, closed *turnentity.Turn,
	queuedBefore map[uuid.UUID][]byte,
) chargeNews {
	out := chargeNews{session: r.session}
	if res == nil {
		return out
	}
	now := r.now().Truncate(time.Microsecond)
	tickID := res.Charge.ID
	writes := append(append([]statuseffect.Write(nil), res.Writes...), res.Deaths...)
	effects := make(map[uuid.UUID]statuseffect.Effect, len(writes))
	for i := range writes {
		effects[writes[i].Effect.ID] = writes[i].Effect
		if writes[i].Event != nil {
			id := tickID
			writes[i].Event.TickID = &id
		}
	}
	r.stampStatusEventsLocked(writes, statusInstant{
		at: now, sight: r.sessionSightLocked(), hidden: r.sessionHiddenFromLocked(), round: closedIn,
		// A cobrança de um comando de relógio não é do turno aberto (Task 8, I-2).
		noTurn: res.Charge.Cause != matchsession.ChargeRound,
	})
	auto := appmatch.AutomaticWrites{Charges: []statustick.Charge{res.Charge}}
	for _, ck := range res.Tests {
		r.fixAutomaticViewersLocked(ck, effects, now)
		auto.Tests = append(auto.Tests, *ck)
	}
	// C-1: com um turno fechado no mesmo comando, a cobrança aconteceu DEPOIS de tudo o que o
	// fechamento fez (dano, Morto, Atordoado, corrente no fechamento): vai no turno que fechou,
	// atrás dele, na transação dele — fora do alcance de um flush de outra goroutine. Sem turno,
	// entra nas pendências da sala como uma unidade (efeitos na ordem da sessão; fichas, livro,
	// testes e canceladas juntos), e todo gravador a leva inteira (unwritten.go).
	if closed != nil {
		tw := r.turnWritesLocked(closed.GetID())
		tw.chargeStatus = append(tw.chargeStatus, writes...)
		tw.chargeDamaged = append(tw.chargeDamaged, res.Damaged...)
		tw.chargeAuto.Charges = append(tw.chargeAuto.Charges, auto.Charges...)
		tw.chargeAuto.Tests = append(tw.chargeAuto.Tests, auto.Tests...)
	} else {
		r.preserveTurnEventsLocked(writes)
		r.unwrittenStatusEffects = append(r.unwrittenStatusEffects, writes...)
		r.markSheetsUnwrittenLocked(res.Damaged)
		r.unwrittenAutomatic.Charges = append(r.unwrittenAutomatic.Charges, auto.Charges...)
		r.unwrittenAutomatic.Tests = append(r.unwrittenAutomatic.Tests, auto.Tests...)
	}

	out.damaged = res.Damaged
	out.tests = res.Tests
	out.chars = append(slices.Clone(res.Characters), charactersOf(res.Deaths)...)
	out.chars = uniqueIDs(out.chars)
	owners := r.session.GetCharToPlayer()
	acts := matchsession.DroppedActions(res.DeathDrops)
	if len(acts) > 0 {
		r.clearClockMergeLocked()
	}
	for i, a := range acts {
		owner := owners[a.GetActorID().String()]
		cause := r.statusCauseLocked(a.GetActorID(), owner, res.DeathDrops[i].Kinds)
		// O registro vai na unidade da cobrança (M-2, N-1): com o turno que fechou junto, no
		// chargeAuto dele (um fechamento que falha o devolve com o resto da cobrança); sem turno, nas
		// pendências. Nunca aponta o turno: a cobrança aconteceu depois dele, no round (closedIn),
		// e um turno cuja gravação falhou não seria uma linha.
		if w := r.holdCancelledActionInLocked(a, r.masterUUID, cause, false, uuid.Nil, closedIn); w != nil {
			if closed != nil {
				tw := r.turnWritesLocked(closed.GetID())
				tw.chargeAuto.CancelledActions = append(tw.chargeAuto.CancelledActions, w.rec)
			} else {
				r.unwrittenAutomatic.CancelledActions = append(r.unwrittenAutomatic.CancelledActions, w.rec)
			}
		}
		out.cancelled = append(out.cancelled, cancelledNotice{id: a.GetID(), owner: owner, cause: *cause})
	}
	// A cobrança do round roda sem turno aberto (CloseRound o recusa) e a fila dela é re-descrita
	// pelo comando que fechou o round; as outras podem correr com um turno aberto.
	if res.Charge.Cause != matchsession.ChargeRound {
		r.settleChargeLocked(&out, writes, res.DeathSwaps, queuedBefore)
	}
	if res.Charge.Cause == matchsession.ChargeRealTime && len(out.tests) > 0 {
		// Inclua quem rolou sem mudar pontos, as âncoras que seguiram
		// a reação e o Preso cujo aviso de soltar depende de outra ficha.
		ids := append(chargedCharacters(res), out.followed...)
		for _, ck := range out.tests {
			ids = append(ids, ck.CharacterID)
		}
		out.related = r.withHeldLocked(ids)
	}
	return out
}

// preserveTurnEventsLocked impede que o fechamento reponha um estado anterior à cobrança.
// A cobrança vai ao banco antes do turno, mesmo quando fica pendente para a próxima gravação, e o
// mesmo vale para toda mudança de fora de turno feita enquanto o turno que fechou espera o banco.
// O upsert substitui qualquer efeito da mesma identidade na ficha. Uma remoção pelo UUID antigo
// continua necessária se o mestre trocou de efeito. Só as escritas já enfileiradas ficam marcadas.
// O chamador segura r.mu (escrita), inclusive entre o fechamento na sessão e o dreno do turno.
func (r *Room) preserveTurnEventsLocked(writes []statuseffect.Write) {
	if len(r.pendingTurns) == 0 || len(writes) == 0 {
		return
	}
	type key struct {
		character uuid.UUID
		identity  statuseffect.Identity
	}
	charged := make(map[key]bool)
	for _, w := range writes {
		charged[key{w.Effect.CharacterID, w.Effect.Identity()}] = true
	}
	for _, turn := range r.pendingTurns {
		for _, ops := range [][]statuseffect.Write{turn.statusEffects, turn.deaths, turn.chargeStatus} {
			for i, op := range ops {
				if !op.Delete && charged[key{op.Effect.CharacterID, op.Effect.Identity()}] {
					ops[i].EventOnly = true
				}
			}
		}
	}
}

// queuedForChargeLocked é a fila do mestre antes de uma cobrança, para re-descrever o que ela
// mudar; nil quando o plano não cobra nada (o tempo real tira um a cada segundo: o retrato só é
// pago quando há o que comparar). O chamador segura r.mu.
func (r *Room) queuedForChargeLocked(sess *matchsession.MatchSession, plan *matchsession.ChargePlan) map[uuid.UUID][]byte {
	if plan == nil || plan.Empty() {
		return nil
	}
	return r.queuedSnapshotLocked(sess)
}

// settleChargeLocked é, para uma cobrança fora do fechamento do round ou uma devolução, o acerto
// que settleStatusChangeLocked faz depois de toda mudança de status (I-1 da revisão final):
//   - a fila re-derivada (uma recuperação que saiu, a intensidade que mudou) volta ao mestre em
//     action_queued (requeuedLocked contra queuedBefore);
//   - com turno aberto, a reação sentada dos tocados segue o status novo (dropRefusedByStatusLocked:
//     um Atordoado que saiu volta a reagir); as âncoras seguem a reação refeita; e o turno tocado
//     (uma reação trocada pelo Morto ou pelo Inconsciente, um participante com Vida ou status novos)
//     é resolvido de novo, com a idade carimbada, para o mestre ver a troca em resolution_updated.
//     Essas trocas ficam fora do registro do desfazer (noteReactionSwap), pois os efeitos da
//     cobrança do relógio são gravados na hora, fora do turno.
//
// writes são as escritas da cobrança (efeitos e Morto). O chamador segura r.mu (escrita).
func (r *Room) settleChargeLocked(
	n *chargeNews, writes []statuseffect.Write, swaps []matchsession.DeathSwap, queuedBefore map[uuid.UUID][]byte,
) {
	s := r.session
	touched := append(slices.Clone(n.chars), damagedIDs(n.damaged)...)
	touched = uniqueIDs(touched)
	turnID := r.openTurnIDLocked()
	if turnID != uuid.Nil {
		cw, cancelled, turnTouched := r.dropRefusedByStatusLocked(s, n.chars, changedEffects(writes))
		n.cancelWrites = append(n.cancelWrites, cw...)
		n.cancelled = append(n.cancelled, cancelled...)
		turnTouched = turnTouched || len(swaps) > 0
		for _, id := range touched {
			turnTouched = turnTouched || s.TakesPartInOpenTurn(id)
		}
		n.followed = r.followAnchorsLocked()
		if turnTouched {
			n.turnID = turnID
			n.res = s.ResolveOpenTurn()
			n.resAge = r.stampResolutionLocked()
		}
	}
	if queuedBefore != nil {
		n.requeued = r.requeuedLocked(s, touched, queuedBefore)
	}
}

// chargedCharacters são as fichas que uma cobrança tocou (efeitos ou Vida); nil sem cobrança.
func chargedCharacters(res *matchsession.ChargeResult) []uuid.UUID {
	if res == nil {
		return nil
	}
	return uniqueIDs(append(append(slices.Clone(res.Characters), damagedIDs(res.Damaged)...), charactersOf(res.Deaths)...))
}

func damagedIDs(ds []matchsession.DamagedCharacter) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.CharacterID)
	}
	return out
}

func charactersOf(writes []statuseffect.Write) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(writes))
	for _, w := range writes {
		out = append(out, w.Effect.CharacterID)
	}
	return out
}

// announceCharge anuncia a cobrança, na ordem do contrato: character_hp_changed →
// action_cancelled → action_queued (só o mestre) → status_effects_updated → automatic_tests →
// resolution_updated (só o mestre) → reaction_options_updated (se houve mudança). O chamador NÃO segura r.mu,
// e a cobrança já foi gravada (ou ficou pendente).
func (r *Room) announceCharge(n chargeNews) {
	r.broadcastHpChanges(n.damaged)
	for _, w := range n.cancelWrites {
		r.writeCancelledAction(w)
	}
	if len(n.cancelled) > 0 {
		r.announceStatusCancelled(n.cancelled)
	}
	r.announceRequeued(n.requeued)
	if n.session != nil && len(n.requeued) > 0 {
		r.broadcastBars(n.session)
	}
	// A lista já inclui o que a falha do lote causou. Anuncie o dano e
	// as canceladas dele antes da lista, e os testes automáticos depois.
	if n.batchStatus != nil {
		r.announceStatusChange(*n.batchStatus)
	}
	if chars := uniqueIDs(append(slices.Clone(n.chars), n.followed...)); len(chars) > 0 {
		r.syncStatusViewsExcept(chars, n.laterStatus)
	}
	r.sendAutomaticTests(n.tests, uuid.Nil)
	r.publishResolution(n.turnID, n.res, n.resAge)
	r.syncReactionOptions()
}

// recordHitTestsLocked fixa os leitores dos testes do atordoamento do golpe (cause hit) pelo
// Atordoado que cada um criou ou somou (stuns) e os guarda no turno que fechou, para a transação
// dele. O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) recordHitTestsLocked(closed *turnentity.Turn, tests []*skilltest.Check, stuns []statuseffect.Write) {
	if closed == nil || len(tests) == 0 {
		return
	}
	now := r.now().Truncate(time.Microsecond)
	effects := make(map[uuid.UUID]statuseffect.Effect, len(stuns))
	for _, w := range stuns {
		effects[w.Effect.ID] = w.Effect
	}
	w := r.turnWritesLocked(closed.GetID())
	readers := map[reactionPair][]uuid.UUID{}
	for _, ck := range tests {
		r.fixAutomaticViewersLocked(ck, effects, now)
		w.automaticTests = append(w.automaticTests, *ck)
		parent := ck.Origin.ActionID
		if parent == closed.ActionRef().GetID() {
			parent = uuid.Nil
		}
		key := reactionPair{ck.CharacterID, parent}
		for _, v := range ck.Viewers {
			readers[key] = append(readers[key], v.PlayerID)
		}
	}
	// Quem lê o teste de cada alvo recebe o stun cortado na resolução liquidada (publishResolution).
	// Um turno fechado só: o mapa guarda o último.
	r.hitStunViewers = map[uuid.UUID]map[reactionPair][]uuid.UUID{closed.GetID(): readers}
}

// gateSettledStun corta o atordoamento de cada alvo e o de quem recebeu o retorno. O
// mestre fica com a forma dele, o jogador que lê o teste recebe a forma cortada, os
// demais nada. Quem morreu no golpe fica sem teste. A resolução aberta sai só ao
// mestre, com a forma dele (ProjectResolution já tirou o stun dos jogadores). dead são os alvos
// que o fechamento matou de fato (a sessão, não a previsão cr.Dies).
//
// readers guarda só o último turno fechado: basta porque o único liquidado sai no mesmo comando
// que fechou o turno, depois de recordHitTestsLocked. Vira defeito se um dia houver reenvio do
// liquidado de um turno anterior.
func gateSettledStun(
	p *ResolutionUpdatedPayload, res *domainservice.TurnResolution, pid uuid.UUID, isMaster bool,
	readers map[reactionPair][]uuid.UUID, dead map[uuid.UUID]bool,
) {
	if !res.IsSettled {
		return
	}
	visible := func(id, actionID uuid.UUID, st *domainservice.StunOutcome) *StunPayload {
		switch {
		case st == nil || dead[id]:
			return nil
		case isMaster:
			return stunPayloadOf(st)
		case slices.Contains(readers[reactionPair{id, actionID}], pid):
			return playerStunPayloadOf(st)
		default:
			return nil
		}
	}
	strikes := map[uuid.UUID]domainservice.CounterattackResult{}
	for _, strike := range res.Counterattacks {
		strikes[strike.ActionID] = strike
	}
	for i := range p.Counterattacks {
		strike := &p.Counterattacks[i]
		original := strikes[strike.ActionID]
		strike.Result.Stun = visible(strike.Result.TargetID, strike.ActionID, original.Result.Stun)
		if strike.Return != nil && original.Return != nil {
			strike.Return.Stun = visible(strike.Return.ActorID, strike.ActionID, original.Return.Stun)
		}
	}
	if p.Return != nil && res.Return != nil {
		p.Return.Stun = visible(p.Return.ActorID, uuid.Nil, res.Return.Stun)
	}
	stuns := make(map[uuid.UUID]*domainservice.StunOutcome, len(res.CharacterResults))
	for i := range res.CharacterResults {
		cr := &res.CharacterResults[i]
		stuns[cr.TargetID] = cr.Stun
	}
	for i := range p.Targets {
		t := &p.Targets[i]
		t.Stun = visible(t.TargetID, uuid.Nil, stuns[t.TargetID])
	}
}

// fixAutomaticViewersLocked fixa, uma vez, quem lê um teste automático (E9): quem vê o efeito
// contra o qual ele é (a lista dele e a visão — névoa, Escondido), o dono só se está na lista;
// sem efeito (o atordoamento que passou), quem veria um Atordoado público: o dono e quem vê o
// personagem. Um efeito que não se acha não dá leitor a ninguém (falha fechada). O mestre nunca
// é linha. effects são os efeitos da leva (os que saíram nela inclusive), procurados antes da
// sessão. O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) fixAutomaticViewersLocked(ck *skilltest.Check, effects map[uuid.UUID]statuseffect.Effect, at time.Time) {
	if ck == nil || ck.ViewersFixed {
		return
	}
	ck.ViewersFixed = true
	// Os leitores são fixados no instante do teste (E9): granted_at = o resolvedAt que a sessão
	// carimbou. O at da sala é outra leitura do relógio, depois dela; com ele, granted_at >
	// resolvedAt e SeesInHistory recusaria todo jogador (Task 9, C-1).
	if ck.ResolvedAt != nil {
		at = *ck.ResolvedAt
	}
	charID := ck.CharacterID
	var e *statuseffect.Effect
	if ck.Against != nil {
		if found, ok := effects[*ck.Against]; ok {
			e = &found
		} else {
			for _, cur := range r.session.StatusEffectsOf(ck.CharacterID) {
				if cur.ID == *ck.Against {
					c := cur
					e = &c
					break
				}
			}
		}
		if e == nil {
			return
		}
		charID = e.CharacterID
	}
	subject, pcPublic := r.statusSubjectLocked(charID)
	for _, pid := range r.session.PlayerIDs() {
		if pid == r.masterUUID || !r.seesCharacterLocked(pid, charID) {
			continue
		}
		if e != nil && !statuseffect.Listed(*e, statuseffect.Viewer{UserID: pid}, subject, pcPublic) {
			continue
		}
		ck.Viewers = append(ck.Viewers, skilltest.Viewer{PlayerID: pid, GrantedAt: at})
	}
}

// sendAutomaticTests manda o automatic_tests de uma leva, na pista direta: o mestre com todos, cada
// jogador conectado só com os que lê (cortados por ViewFor em afterRoll); quem não lê nenhum não
// recebe nada. turnID é o turno que fechou (só para cause hit). O chamador NÃO segura r.mu.
func (r *Room) sendAutomaticTests(tests []*skilltest.Check, turnID uuid.UUID) {
	if len(tests) == 0 {
		return
	}
	r.mu.RLock()
	owners := map[uuid.UUID]uuid.UUID{}
	if r.session != nil {
		for _, ck := range tests {
			owners[ck.CharacterID] = r.session.GetCharToPlayer()[ck.CharacterID.String()]
		}
	}
	r.mu.RUnlock()
	r.dispatchPerPlayer(func(pid uuid.UUID, isMaster bool) *Message {
		out := make([]any, 0, len(tests))
		for _, ck := range tests {
			if isMaster {
				out = append(out, skilltestwire.AutomaticMasterTestOf(ck, turnID))
				continue
			}
			if !slices.ContainsFunc(ck.Viewers, func(v skilltest.Viewer) bool { return v.PlayerID == pid }) {
				continue
			}
			v, ok := skilltest.ViewFor(ck, skilltest.DisplayAfterRoll, owners[ck.CharacterID] == pid)
			if !ok {
				continue
			}
			out = append(out, skilltestwire.AutomaticPlayerTestOf(ck, v, nil, turnID))
		}
		if len(out) == 0 {
			return nil
		}
		msg := NewServerMessage(MsgTypeAutomaticTests, AutomaticTestsPayload{Tests: out})
		return &msg
	})
}

// ─── pendências (unwritten.go) ──────────────────────────────────────────────

// automaticToWriteLocked copia o livro e os testes pendentes. O chamador segura r.mu.
func (r *Room) automaticToWriteLocked() appmatch.AutomaticWrites {
	return appmatch.AutomaticWrites{
		MatchID:          r.matchUUID,
		Charges:          slices.Clone(r.unwrittenAutomatic.Charges),
		Refunded:         slices.Clone(r.unwrittenAutomatic.Refunded),
		RefundedAt:       r.unwrittenAutomatic.RefundedAt,
		Tests:            slices.Clone(r.unwrittenAutomatic.Tests),
		CancelledActions: slices.Clone(r.unwrittenAutomatic.CancelledActions),
	}
}

// keepAutomaticUnwrittenLocked devolve às pendências a cobrança de um fechamento de turno que
// falhou (atrás das que já estavam). O chamador segura persistMu e r.mu (escrita).
func (r *Room) keepAutomaticUnwrittenLocked(w appmatch.AutomaticWrites) {
	r.unwrittenAutomatic.Charges = append(r.unwrittenAutomatic.Charges, w.Charges...)
	r.unwrittenAutomatic.Tests = append(r.unwrittenAutomatic.Tests, w.Tests...)
	r.unwrittenAutomatic.CancelledActions = append(r.unwrittenAutomatic.CancelledActions, w.CancelledActions...)
	r.holdRefundedLocked(w.Refunded, w.RefundedAt)
}

// holdRefundedLocked guarda nas pendências as cobranças devolvidas num recuo (refunded_at). As
// pendentes têm um instante só: fica o da primeira devolução ainda não gravada (os segundos de
// diferença entre duas devoluções seguidas que falharam não importam ao histórico). O chamador
// segura r.mu (escrita).
func (r *Room) holdRefundedLocked(ids []uuid.UUID, at time.Time) {
	if len(ids) == 0 {
		return
	}
	if len(r.unwrittenAutomatic.Refunded) == 0 {
		r.unwrittenAutomatic.RefundedAt = at
	}
	r.unwrittenAutomatic.Refunded = append(r.unwrittenAutomatic.Refunded, ids...)
}

// forgetAutomaticWrittenLocked descarta o prefixo que uma gravação levou. O chamador segura
// persistMu e r.mu (escrita).
func (r *Room) forgetAutomaticWrittenLocked(w appmatch.AutomaticWrites) {
	r.unwrittenAutomatic.Charges = slices.Clone(r.unwrittenAutomatic.Charges[min(len(w.Charges), len(r.unwrittenAutomatic.Charges)):])
	r.unwrittenAutomatic.Tests = slices.Clone(r.unwrittenAutomatic.Tests[min(len(w.Tests), len(r.unwrittenAutomatic.Tests)):])
	r.unwrittenAutomatic.CancelledActions = slices.Clone(
		r.unwrittenAutomatic.CancelledActions[min(len(w.CancelledActions), len(r.unwrittenAutomatic.CancelledActions)):])
	r.unwrittenAutomatic.Refunded = slices.Clone(r.unwrittenAutomatic.Refunded[min(len(w.Refunded), len(r.unwrittenAutomatic.Refunded)):])
	if len(r.unwrittenAutomatic.Refunded) == 0 {
		r.unwrittenAutomatic.RefundedAt = time.Time{}
	}
}

// pendingRoundCloseWritesLocked é o que um PersistRoundClose leva além dos rounds: os efeitos
// pendentes (a cobrança do round inclusive), as barras das fichas não gravadas e o livro e os
// testes. Devolve também as fichas copiadas, para o descarte. O chamador segura r.mu e persistMu.
func (r *Room) pendingRoundCloseWritesLocked() (appmatch.RoundCloseWrites, map[uuid.UUID]*pendingSheet) {
	return r.pendingWritesLocked(false)
}

// pendingClockChargeWritesLocked é o que a gravação de um comando de relógio leva com a cobrança:
// tudo o que está pendente, como uma unidade (a cobrança e as sobras de uma gravação que falhou:
// efeitos, livro e fichas juntos), MENOS o que é só de um turno e espera o fechamento dele
// (turnSheets; os efeitos e eventos do turno moram nos turnWrites, nunca aqui) — Task 8, N-1.
// O chamador segura r.mu e persistMu.
func (r *Room) pendingClockChargeWritesLocked() (appmatch.RoundCloseWrites, map[uuid.UUID]*pendingSheet) {
	return r.pendingWritesLocked(true)
}

func (r *Room) pendingWritesLocked(skipTurn bool) (appmatch.RoundCloseWrites, map[uuid.UUID]*pendingSheet) {
	sheets := make(map[uuid.UUID]*pendingSheet, len(r.unwrittenSheets))
	for id, sh := range r.unwrittenSheets {
		if skipTurn && r.turnSheets[id] {
			continue
		}
		if skipTurn && sh.prior != nil {
			sh = sh.prior
		}
		sheets[id] = sh
	}
	return appmatch.RoundCloseWrites{
		SkillTests:    orderedSkillTests(r.unwrittenSkillTests),
		StatusEffects: append([]statuseffect.Write(nil), r.unwrittenStatusEffects...),
		StatusBars:    collectStatusBarsLocked(sheets, skipTurn),
		Automatic:     r.automaticToWriteLocked(),
	}, sheets
}

// forgetRoundCloseWritesLocked descarta o que um PersistRoundClose bem-sucedido levou. O chamador
// segura persistMu e r.mu (escrita).
func (r *Room) forgetRoundCloseWritesLocked(w appmatch.RoundCloseWrites, sheets map[uuid.UUID]*pendingSheet) {
	r.forgetSkillTestsWrittenLocked(w.SkillTests)
	r.dropWrittenStatusEffectsLocked(len(w.StatusEffects))
	r.forgetSheetsWrittenLocked(sheets)
	r.forgetAutomaticWrittenLocked(w.Automatic)
}
