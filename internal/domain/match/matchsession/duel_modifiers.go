package matchsession

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// As mecânicas do fluxo disputado — o bônus do repelir, a penalidade do aparar e a reserva da
// esquiva fechada (match.LifetimeNextOwnAct) — são do personagem que as ganhou e duram até a
// próxima ação ou reação DELE que usa velocidade de ação (dono e PO, 2026-12-19). Este arquivo é
// a parte da sessão: quem o ato mira, o gasto no instante certo (a ação quando abre, a reação
// quando é enviada), o ledger que o ato gasto continua lendo e quem teve o ledger mudado.

// speedTargets é contra quem o ato é lido: os alvos da ação e, numa reação, o autor da ação a
// que ela responde (o oponente repelido de um repelir é quem o atacou). Uma ação com vários
// alvos, entre eles o oponente repelido, recebe o bônus dele.
func (s *MatchSession) speedTargets(a *action.Action) []uuid.UUID {
	out := slices.Clone(a.TargetID)
	if a.ReactToID == uuid.Nil {
		return out
	}
	if t := s.openTurn(); t != nil {
		if act := t.ActionRef(); act.GetID() == a.ReactToID && !slices.Contains(out, act.GetActorID()) {
			out = append(out, act.GetActorID())
		}
	}
	return out
}

// ledgerFor é o ledger que as velocidades do ato leem: o que ele gastou, se gastou (uma nova
// derivação de uma ação aberta ou de uma reação enviada nunca lê o que foi ganho depois), senão
// o ledger vivo do ator. nil quando o ator não tem status.
//
// Depois de gastar, o ato lê SÓ o ledger gasto, sem o vivo. Está certo porque hoje só os prêmios
// do duelo (match.LifetimeNextOwnAct) escrevem no ledger; uma vida futura que precise alcançar um
// ato que já gastou tem de ser juntada aqui.
func (s *MatchSession) ledgerFor(a *action.Action) *match.ModifierLedger {
	if l, ok := s.spent[a.GetID()]; ok {
		return l
	}
	if status, ok := s.statuses[a.GetActorID()]; ok {
		return &status.Ledger
	}
	return nil
}

// spendOwnAct é o ato do personagem (a ação que abriu, a reação que ele mandou). O que usa
// velocidade de ação gasta tudo que é LifetimeNextOwnAct — guardado em s.spent pelo id do ato,
// que continua lendo — e re-deriva as outras ações dele na fila, que perdem o que foi gasto. O
// movimento puro e a reação grátis não gastam, mas contam como "agiu" (MarkActed). A reação
// padrão sentada pelo sistema nunca passa por aqui.
func (s *MatchSession) spendOwnAct(a *action.Action) {
	if a == nil {
		return
	}
	actorID := a.GetActorID()
	status, ok := s.statuses[actorID]
	if !ok {
		return
	}
	if !a.ChargesActionBar() {
		status.Ledger.MarkActed()
		return
	}
	spent := status.Ledger.SpendOwnAct()
	if len(spent.All()) == 0 {
		return
	}
	if s.spent == nil {
		s.spent = make(map[uuid.UUID]*match.ModifierLedger)
	}
	s.spent[a.GetID()] = &spent
	s.noteLedgerChanged(actorID)
	s.rederiveQueuedSpeeds(actorID)
}

// rederiveQueuedSpeeds refaz só as velocidades das ações do personagem que esperam na fila, com
// o viés do sistema com que cada uma chegou: o agendador lê a velocidade na hora de escolher, então
// um bônus que nasceu ou foi gasto já muda a ordem. Sem corrente, sem skills[], sem dado além do
// que o deriveCheck completa.
func (s *MatchSession) rederiveQueuedSpeeds(charID uuid.UUID) {
	for _, a := range s.activeQueue.All() {
		if a.GetActorID() == charID {
			s.deriveSpeeds(a, a.SystemBias)
		}
	}
}

// noteLedgerChanged anota que as mecânicas do fluxo disputado de charID nasceram, foram gastas
// ou caíram neste comando, para a sala descrever de novo as ações dele na fila.
func (s *MatchSession) noteLedgerChanged(charID uuid.UUID) {
	if !slices.Contains(s.ledgerChanged, charID) {
		s.ledgerChanged = append(s.ledgerChanged, charID)
	}
}

// TakeLedgerChanged devolve, e esquece, os personagens cujo ledger mudou desde a última
// chamada (sem repetição, na ordem em que mudaram). OpenNextAction, PullAction e CloseOpenTurn
// já o entregam em TurnTransition.LedgerChanged; quem anexa uma reação o recolhe por aqui.
func (s *MatchSession) TakeLedgerChanged() []uuid.UUID {
	out := s.ledgerChanged
	s.ledgerChanged = nil
	return out
}
