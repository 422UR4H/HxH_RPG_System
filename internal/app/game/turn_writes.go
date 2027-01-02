package game

import (
	"log"
	"slices"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// turnWrites is what happened INSIDE one open turn and becomes durable only together with that
// turn's close, in PersistTurnClose's own transaction — or not at all (owner decision,
// 2026-10-01). The turn itself is only ever written when it closes, so anything written about
// it before that moment could outlive it: a restart mid-turn used to leave master_actions rows
// pointing at a turn that never existed, and a board row already holding the opened move and
// the master's changes. Holding them here instead makes the whole turn roll back together.
//
// Each entry is built the instant it happened — views, timestamps, ids are those of that
// instant — and only its WRITE waits. persistClosedTurn drains it (takeTurnWritesLocked) into
// TurnCloseData; a new kind of in-turn data adds a field here and its drain there.
type turnWrites struct {
	observations []skilltest.Observation
	// Um contra-ataque pode herdar uma abertura, ser reaberto ou voltar de uma suspensão.
	// Só a primeira abertura efetiva do golpe decide a surpresa e a perda de Escondido.
	perceivedStrikes map[uuid.UUID]bool
	// automaticTests são os testes do atordoamento do golpe (cause hit) que o fechamento deste
	// turno rolou, já com os leitores: gravados na transação dele, depois da linha da ação (o
	// contêiner). Perdidos com o turno se o fechamento falha (a ação não vira linha).
	automaticTests []skilltest.Check
	// chargeStatus, chargeDamaged e chargeAuto são a cobrança do round que o mesmo comando fechou
	// (C-1): aconteceu depois de tudo o que o fechamento fez, e é gravada atrás disso, na mesma
	// transação. Num fechamento que falha, volta inteira às pendências da sala.
	chargeStatus  []statuseffect.Write
	chargeDamaged []matchsession.DamagedCharacter
	chargeAuto    appmatch.AutomaticWrites
	// masterActions are the turn's master actions, in the order they were applied.
	masterActions []masteraction.Record
	// cancelledActions are the actions cancelled while the turn was open, in the order they were
	// cancelled (holdCancelledActionLocked; spec 2026-10-10 §8.1 P7).
	cancelledActions []cancelledaction.Record
	// Só para a ação do turno. A corrente pode sair ou ser substituída depois
	// da abertura. O histórico conserva a declaração e dispensa esta marca.
	moveSkippedAtOpen bool
	// moveViews is what each session player saw of the turn's opened move, recorded at the
	// opening (recordOpenedMoveViews) and written with the action (action_move_viewers): the
	// history shows each reader the move as they saw it then. nil when the action has no move.
	moveViews map[uuid.UUID]masteraction.View
	// reactionMoveViews is, per opened reaction that moves (an escape), what each session
	// player saw of its destination when the master opened it (recordOpenedReactionMoveViews) —
	// written with the reaction's own row (action_move_viewers): the history shows each reader
	// a reaction's move as they saw it then (Phase 7, item 1). Absent for a reaction never
	// opened: it was never shown.
	reactionMoveViews map[uuid.UUID]map[uuid.UUID]masteraction.View
	// statusEffects são as mudanças de efeitos de status feitas com o turno aberto, na ordem em
	// que aconteceram (holdStatusEffectWritesLocked): gravadas pelo PersistTurnClose
	// (TurnCloseData.StatusEffects), atrás das que uma gravação anterior não gravou.
	statusEffects []statuseffect.Write
	// deaths reúne Morto, Atordoado e Preso do fechamento (recordDeathsLocked), já
	// carimbados: gravados pelo PersistTurnClose depois de statusEffects. À parte deles porque
	// não são uma mudança do turno aberto — nenhum desfazer no turno nem âncora viva os lê.
	deaths []statuseffect.Write
	// skillTests são os retratos dos lotes de testes que mudaram com o turno aberto
	// (holdSkillTestWriteLocked), por lote; fica o de maior Version (D4). Gravados pelo
	// PersistTurnClose (TurnCloseData.SkillTests) depois dos efeitos de status.
	skillTests map[uuid.UUID]skilltest.Batch
	// Só existe se uma rolagem dependente chegou entre o fechamento em
	// memória e a cópia para o banco.
	skillTestsTaken chan struct{}
	// actionHiddenFrom é, para o ator e cada alvo da action Escondido na abertura do turno
	// (recordOpenedMoveViews), o efeito e quem o percebia (hiddenRecordLocked) — gravado com a
	// action (action_concealments). nil = nenhum.
	actionHiddenFrom appmatch.HiddenFrom
	// Inclui quem estava visível na primeira vez, mesmo após troca de alvo.
	actionSeen map[uuid.UUID]bool
	// reactionHiddenFrom é, por reação aberta, o registro do reator Escondido na abertura
	// dela (recordReactionSightLocked). A entrada existe (mesmo nil) para toda reação aberta:
	// é o que diz ao fechamento que ela já foi registrada; a que nunca abriu é registrada lá.
	reactionHiddenFrom map[uuid.UUID]appmatch.HiddenFrom
	// statusCancels é o registro do desfazer (D3): por efeito aplicado ou editado neste turno, as
	// ações da fila que a mudança dele tirou e as reações não abertas que ela trocou no turno
	// (dropRefusedByStatusLocked), em ordem de remoção. É o que um remove_status_effect com
	// restoreCancelledActions devolve (giveBackLocked). Morre
	// com o turno — fechamento, reinício, end_match —, então nenhum ponteiro velho sobrevive a
	// ele; nunca é gravado.
	statusCancels map[uuid.UUID]statusCancel
}

// statusCancel são as ações da fila que um efeito tirou no turno aberto, do personagem dele,
// com o retrato do instante da saída (matchsession.StatusDrop: lugar na fila, edições do mestre,
// base do movimento). Os ponteiros são os que saíram da fila: depois do DropRefusedByStatus só
// este registro os segura (o registro de cancelamento guarda uma cópia), então voltar com eles
// é seguro.
//
// reactions são as reações não abertas do personagem que o efeito tirou do turno aberto
// (matchsession.ReactionDrop: a reação inteira, o lugar, a sentada, o pouso e as edições).
type statusCancel struct {
	charID    uuid.UUID
	drops     []matchsession.StatusDrop
	reactions []matchsession.ReactionDrop
}

// noteReactionSwap registra que effectID (de charID) tirou reactions do turno w; uma reação que
// o registro já tem não entra de novo.
func (w *turnWrites) noteReactionSwap(effectID, charID uuid.UUID, reactions []matchsession.ReactionDrop) {
	if w.statusCancels == nil {
		w.statusCancels = map[uuid.UUID]statusCancel{}
	}
	rec := w.statusCancels[effectID]
	rec.charID = charID
	for _, d := range reactions {
		if !slices.ContainsFunc(rec.reactions, func(o matchsession.ReactionDrop) bool { return o.Reaction.GetID() == d.Reaction.GetID() }) {
			rec.reactions = append(rec.reactions, d)
		}
	}
	w.statusCancels[effectID] = rec
}

// noteStatusCancel registra que effectID (de charID) tirou drops da fila no turno w; uma ação
// que o registro já tem não entra de novo.
func (w *turnWrites) noteStatusCancel(effectID, charID uuid.UUID, drops []matchsession.StatusDrop) {
	if w.statusCancels == nil {
		w.statusCancels = map[uuid.UUID]statusCancel{}
	}
	rec := w.statusCancels[effectID]
	rec.charID = charID
	for _, d := range drops {
		if !slices.ContainsFunc(rec.drops, func(o matchsession.StatusDrop) bool { return o.Action.GetID() == d.Action.GetID() }) {
			rec.drops = append(rec.drops, d)
		}
	}
	w.statusCancels[effectID] = rec
}

// forgetRestored tira do turno o que o cancelamento de cada ação devolvida deixou: o registro
// em cancelledActions (nada dela é gravado no fechamento) e a entrada dela no registro do
// desfazer de qualquer efeito (ela não pode ser devolvida duas vezes). Vale igual para as
// reações devolvidas (ids de reação nunca estão em cancelledActions).
func (w *turnWrites) forgetRestored(ids map[uuid.UUID]bool) {
	if len(ids) == 0 {
		return
	}
	kept := w.cancelledActions[:0:0]
	for _, rec := range w.cancelledActions {
		if !ids[rec.UUID] {
			kept = append(kept, rec)
		}
	}
	w.cancelledActions = kept
	for effectID, rec := range w.statusCancels {
		drops := rec.drops[:0:0]
		for _, d := range rec.drops {
			if !ids[d.Action.GetID()] {
				drops = append(drops, d)
			}
		}
		reactions := rec.reactions[:0:0]
		for _, d := range rec.reactions {
			if !ids[d.Reaction.GetID()] {
				reactions = append(reactions, d)
			}
		}
		if len(drops) == 0 && len(reactions) == 0 {
			delete(w.statusCancels, effectID)
			continue
		}
		rec.drops, rec.reactions = drops, reactions
		w.statusCancels[effectID] = rec
	}
}

// statusCancelChars são os personagens com registro do desfazer — o cancelledActionIds que o
// mestre vê deles some quando o turno fecha.
func (w *turnWrites) statusCancelChars() []uuid.UUID {
	var out []uuid.UUID
	for _, rec := range w.statusCancels {
		if !slices.Contains(out, rec.charID) {
			out = append(out, rec.charID)
		}
	}
	return out
}

// openTurnIDLocked is the session's open turn, uuid.Nil when there is none (or no session).
// "Open" is HasOpenTurn, not CurrentTurnID alone: the round keeps its last turn as current
// after it closed. The caller must hold r.mu (read or write).
func (r *Room) openTurnIDLocked() uuid.UUID {
	if r.session == nil {
		return uuid.Nil
	}
	rd := r.session.GetActiveRound()
	if rd == nil || !rd.HasOpenTurn() {
		return uuid.Nil
	}
	return r.session.CurrentTurnID()
}

// turnWritesLocked returns the pending writes of turnID, creating them. The caller must hold
// r.mu for writing.
func (r *Room) turnWritesLocked(turnID uuid.UUID) *turnWrites {
	if r.pendingTurns == nil {
		r.pendingTurns = map[uuid.UUID]*turnWrites{}
	}
	w, ok := r.pendingTurns[turnID]
	if !ok {
		w = &turnWrites{}
		r.pendingTurns[turnID] = w
	}
	return w
}

// takeTurnWritesLocked hands over and forgets what is pending for turnID — the turn is closing,
// and it is written with it now or lost with it. Keyed by turn, not a single slot: open_next_action
// closes one turn and opens the next inside the same Execute, so the turn being drained is not
// necessarily the one open by then. The caller must hold r.mu for writing.
func (r *Room) takeTurnWritesLocked(turnID uuid.UUID) turnWrites {
	w, ok := r.pendingTurns[turnID]
	if !ok {
		return turnWrites{}
	}
	delete(r.pendingTurns, turnID)
	if w.skillTestsTaken != nil {
		// persistMu já garante que o próximo gravador verá o resultado
		// do fechamento, inclusive as pendências em caso de erro.
		close(w.skillTestsTaken)
	}
	return *w
}

// droppedTurn is what a room that goes away with a turn still open loses: the turn (its opened
// move and anything else applied live inside it) and the master actions and cancellations held
// for it.
type droppedTurn struct {
	turnID           uuid.UUID
	masterActions    int
	cancelledActions int
	statusEffects    int
	// unwrittenStatusEffects são as mudanças de status de fora de turno (ou de um fechamento que
	// falhou) que ainda esperavam uma gravação: morrem com a sala.
	unwrittenStatusEffects int
}

// describeDroppedTurnLocked reads what is lost when the room itself goes away — its last client
// left, or the hub stopped it — with a turn open. That is a restart as far as persistence goes:
// the next room rehydrates from the database, where the turn was never written, so nothing of it
// is written now either (the board is not saved, the held master actions are not inserted) and
// the turn rolls back whole to the last close, exactly like a restart mid-turn. Writing the board
// here would hand the next room an opened move whose turn does not exist. The result is only for
// logDroppedTurn, after the unlock. The caller must hold r.mu.
func (r *Room) describeDroppedTurnLocked() droppedTurn {
	d := droppedTurn{turnID: r.openTurnIDLocked(), unwrittenStatusEffects: len(r.unwrittenStatusEffects)}
	for _, w := range r.pendingTurns {
		d.masterActions += len(w.masterActions)
		d.cancelledActions += len(w.cancelledActions)
		d.statusEffects += len(w.statusEffects)
	}
	return d
}

// logDroppedTurn says what a room that went away mid-turn did not write — never silently.
func logDroppedTurn(matchUUID uuid.UUID, d droppedTurn) {
	if d.unwrittenStatusEffects > 0 {
		log.Printf("sala da partida %s fechou com %d gravação(ões) de efeitos de status pendentes de uma gravação que falhou — NÃO foram gravadas",
			matchUUID, d.unwrittenStatusEffects)
	}
	if d.turnID == uuid.Nil && d.masterActions == 0 && d.cancelledActions == 0 && d.statusEffects == 0 {
		return
	}
	log.Printf("room of match %s closed with turn %s still open — the turn, its opened move, the %d master action(s) "+
		"applied, the %d action(s) cancelled and the %d gravação(ões) de efeitos de status feitas nele were NOT persisted; "+
		"the match resumes from the last closed turn",
		matchUUID, d.turnID, d.masterActions, d.cancelledActions, d.statusEffects)
}
