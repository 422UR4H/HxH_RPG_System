package game

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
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
	damaged   []matchsession.DamagedCharacter
	cancelled []cancelledNotice
	chars     []uuid.UUID
	tests     []*skilltest.Check
}

// recordChargeLocked registra uma cobrança na sala: carimba os eventos (TickID = a linha do livro,
// round = closedIn), guarda efeitos, fichas, livro e testes para a gravação, fixa os leitores dos
// testes e registra as ações da fila que a morte tirou — no turno que fechou no mesmo comando
// (closed), ou fora de turno. nil = nada.
//
// O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) recordChargeLocked(
	res *matchsession.ChargeResult, closedIn *roundentity.Round, closed *turnentity.Turn,
) chargeNews {
	var out chargeNews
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
		r.unwrittenStatusEffects = append(r.unwrittenStatusEffects, writes...)
		r.markChargeSheetsUnwrittenLocked(res.Damaged)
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
	return out
}

func charactersOf(writes []statuseffect.Write) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(writes))
	for _, w := range writes {
		out = append(out, w.Effect.CharacterID)
	}
	return out
}

// announceCharge anuncia a cobrança, na ordem do contrato. O chamador NÃO segura nenhuma trava, e
// a cobrança já foi gravada (ou ficou pendente).
func (r *Room) announceCharge(n chargeNews) {
	r.broadcastHpChanges(n.damaged)
	if len(n.cancelled) > 0 {
		r.announceStatusCancelled(n.cancelled)
	}
	if len(n.chars) > 0 {
		r.syncStatusViews(n.chars)
	}
	r.sendAutomaticTests(n.tests, uuid.Nil)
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
	readers := map[uuid.UUID][]uuid.UUID{}
	for _, ck := range tests {
		r.fixAutomaticViewersLocked(ck, effects, now)
		w.automaticTests = append(w.automaticTests, *ck)
		for _, v := range ck.Viewers {
			readers[ck.CharacterID] = append(readers[ck.CharacterID], v.PlayerID)
		}
	}
	// Quem lê o teste de cada alvo recebe o stun cortado na resolução liquidada (publishResolution).
	// Um turno fechado só: o mapa guarda o último.
	r.hitStunViewers = map[uuid.UUID]map[uuid.UUID][]uuid.UUID{closed.GetID(): readers}
}

// gateSettledStun corta o stun da resolução liquidada por leitor (contrato, "targets[].stun"): o
// mestre fica com a forma dele, o jogador que lê o teste do alvo recebe a forma cortada, os
// outros nada; ausente para todos num alvo que morreu no golpe. A resolução aberta sai só ao
// mestre, com a forma dele (ProjectResolution já tirou o stun dos jogadores). dead são os alvos
// que o fechamento matou de fato (a sessão, não a previsão cr.Dies).
//
// readers guarda só o último turno fechado: basta porque o único liquidado sai no mesmo comando
// que fechou o turno, depois de recordHitTestsLocked. Vira defeito se um dia houver reenvio do
// liquidado de um turno anterior.
func gateSettledStun(
	p *ResolutionUpdatedPayload, res *domainservice.TurnResolution, pid uuid.UUID, isMaster bool,
	readers map[uuid.UUID][]uuid.UUID, dead map[uuid.UUID]bool,
) {
	if !res.IsSettled {
		return
	}
	stuns := map[uuid.UUID]*domainservice.CharacterResult{}
	for i := range res.CharacterResults {
		stuns[res.CharacterResults[i].TargetID] = &res.CharacterResults[i]
	}
	for i := range p.Targets {
		t := &p.Targets[i]
		cr := stuns[t.TargetID]
		switch {
		case cr == nil || cr.Stun == nil || dead[t.TargetID]:
			t.Stun = nil
		case isMaster:
		case slices.Contains(readers[t.TargetID], pid):
			t.Stun = playerStunPayloadOf(cr.Stun)
		default:
			t.Stun = nil
		}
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
func (r *Room) pendingRoundCloseWritesLocked() (appmatch.RoundCloseWrites, map[uuid.UUID]*csSheet.CharacterSheet) {
	return r.pendingWritesLocked(false)
}

// pendingClockChargeWritesLocked é o que a gravação de um comando de relógio leva com a cobrança.
// Fora de turno, o mesmo que pendingRoundCloseWritesLocked. Com um turno aberto (I-2), só as
// fichas da cobrança (chargeSheets): o HP que a remoção do Morto pôs dentro do turno, e tudo o
// mais do turno (turnWrites), fica para o fechamento dele. Os efeitos pendentes vão inteiros: dentro
// de um turno, os do turno estão nos turnWrites, e os de unwrittenStatusEffects são de fora dele (a
// ordem do prefixo manda levar todos). O chamador segura r.mu e persistMu.
func (r *Room) pendingClockChargeWritesLocked() (appmatch.RoundCloseWrites, map[uuid.UUID]*csSheet.CharacterSheet) {
	return r.pendingWritesLocked(r.openTurnIDLocked() != uuid.Nil)
}

func (r *Room) pendingWritesLocked(onlyCharge bool) (appmatch.RoundCloseWrites, map[uuid.UUID]*csSheet.CharacterSheet) {
	sheets := make(map[uuid.UUID]*csSheet.CharacterSheet, len(r.unwrittenSheets))
	for id, sh := range r.unwrittenSheets {
		if onlyCharge && !r.chargeSheets[id] {
			continue
		}
		sheets[id] = sh
	}
	return appmatch.RoundCloseWrites{
		StatusEffects: append([]statuseffect.Write(nil), r.unwrittenStatusEffects...),
		StatusBars:    statusBarsLocked(sheets),
		Automatic:     r.automaticToWriteLocked(),
	}, sheets
}

// forgetRoundCloseWritesLocked descarta o que um PersistRoundClose bem-sucedido levou. O chamador
// segura persistMu e r.mu (escrita).
func (r *Room) forgetRoundCloseWritesLocked(w appmatch.RoundCloseWrites, sheets map[uuid.UUID]*csSheet.CharacterSheet) {
	r.dropWrittenStatusEffectsLocked(len(w.StatusEffects))
	r.forgetSheetsWrittenLocked(sheets)
	r.forgetAutomaticWrittenLocked(w.Automatic)
}
