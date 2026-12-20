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
	// cancelWrites são as canceladas pela morte fora de turno, a gravar depois da cobrança.
	cancelWrites []*cancelledWrite
	chars        []uuid.UUID
	tests        []*skilltest.Check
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
	})
	r.unwrittenStatusEffects = append(r.unwrittenStatusEffects, writes...)
	r.markSheetsUnwrittenLocked(res.Damaged)
	r.unwrittenAutomatic.Charges = append(r.unwrittenAutomatic.Charges, res.Charge)
	for _, ck := range res.Tests {
		r.fixAutomaticViewersLocked(ck, effects, now)
		r.unwrittenAutomatic.Tests = append(r.unwrittenAutomatic.Tests, *ck)
	}

	out.damaged = res.Damaged
	out.tests = res.Tests
	out.chars = append(slices.Clone(res.Characters), charactersOf(res.Deaths)...)
	out.chars = uniqueIDs(out.chars)
	turnID := uuid.Nil
	if closed != nil {
		turnID = closed.GetID()
	}
	owners := r.session.GetCharToPlayer()
	acts := matchsession.DroppedActions(res.DeathDrops)
	if len(acts) > 0 {
		r.clearClockMergeLocked()
	}
	for i, a := range acts {
		owner := owners[a.GetActorID().String()]
		cause := r.statusCauseLocked(a.GetActorID(), owner, res.DeathDrops[i].Kinds)
		if w := r.holdCancelledActionInLocked(a, r.masterUUID, cause, false, turnID, closedIn); w != nil {
			out.cancelWrites = append(out.cancelWrites, w)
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

// announceCharge grava as canceladas fora de turno e anuncia a cobrança, na ordem do contrato. O
// chamador NÃO segura nenhuma trava, e a cobrança já foi gravada (ou ficou pendente).
func (r *Room) announceCharge(n chargeNews) {
	for _, w := range n.cancelWrites {
		r.writeCancelledAction(w)
	}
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
// mestre, com a forma dele (ProjectResolution já tirou o stun dos jogadores).
func gateSettledStun(p *ResolutionUpdatedPayload, res *domainservice.TurnResolution, pid uuid.UUID, isMaster bool, readers map[uuid.UUID][]uuid.UUID) {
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
		case cr == nil || cr.Stun == nil || cr.Dies:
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
		Charges: slices.Clone(r.unwrittenAutomatic.Charges),
		Tests:   slices.Clone(r.unwrittenAutomatic.Tests),
	}
}

// forgetAutomaticWrittenLocked descarta o prefixo que uma gravação levou. O chamador segura
// persistMu e r.mu (escrita).
func (r *Room) forgetAutomaticWrittenLocked(w appmatch.AutomaticWrites) {
	r.unwrittenAutomatic.Charges = slices.Clone(r.unwrittenAutomatic.Charges[min(len(w.Charges), len(r.unwrittenAutomatic.Charges)):])
	r.unwrittenAutomatic.Tests = slices.Clone(r.unwrittenAutomatic.Tests[min(len(w.Tests), len(r.unwrittenAutomatic.Tests)):])
}

// pendingRoundCloseWritesLocked é o que um PersistRoundClose leva além dos rounds: os efeitos
// pendentes (a cobrança do round inclusive), as barras das fichas não gravadas e o livro e os
// testes. Devolve também as fichas copiadas, para o descarte. O chamador segura r.mu e persistMu.
func (r *Room) pendingRoundCloseWritesLocked() (appmatch.RoundCloseWrites, map[uuid.UUID]*csSheet.CharacterSheet) {
	sheets := make(map[uuid.UUID]*csSheet.CharacterSheet, len(r.unwrittenSheets))
	for id, sh := range r.unwrittenSheets {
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
