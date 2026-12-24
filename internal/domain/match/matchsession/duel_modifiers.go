package matchsession

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// As mecânicas do fluxo disputado — o bônus do repelir, a penalidade do aparar e a reserva da
// esquiva fechada (match.LifetimeNextOwnAct) — são do personagem que as ganhou e duram até o
// próximo ato DELE que as gasta (dono e PO, 2026-12-19): a penalidade e a reserva, a próxima ação
// ou reação que usa velocidade de ação; o bônus do repelir é usado só por um ataque ou repelir
// contra o oponente repelido com a mesma arma, e perdido por qualquer ato que não seja esse nem
// uma reação neutra (match.ModifierLedger.Act). Este arquivo é
// a parte da sessão: quem o ato mira, o gasto no instante certo (a ação quando abre, a reação
// quando é enviada), o ledger que o ato gasto continua lendo e quem teve o ledger mudado.

// speedTargets é contra quem o ato é lido: os alvos da ação e, numa reação, o autor da ação a
// que ela responde (o oponente repelido de um repelir é quem o atacou). Uma ação com vários
// alvos, entre eles o oponente repelido, recebe o bônus dele.
func (s *MatchSession) speedTargets(a *action.Action) []uuid.UUID {
	if a.ReactToID == uuid.Nil {
		return slices.Clone(a.TargetID)
	}
	// Os alvos declarados na reação não podem ativar o bônus contra um terceiro.
	if t := s.openTurn(); t != nil {
		if act, err := s.actionOnTurn(t, a.ReactToID); err == nil {
			return []uuid.UUID{act.GetActorID()}
		}
	}
	return nil
}

// ledgerFor é o ledger que as velocidades do ato leem: o que ele usou, se já agiu (uma nova
// derivação de uma ação aberta ou de uma reação enviada nunca lê o que foi ganho depois), senão
// a vista do ledger vivo do ator para este ato (ModifierLedger.ViewFor: uma ação na fila só
// carrega o bônus do repelir que ela usaria). nil quando o ator não tem status.
//
// Depois de gastar, o ato lê SÓ o ledger gasto, sem o vivo. Está certo porque hoje só os prêmios
// do duelo e a sobra das recuperações (match.LifetimeNextOwnAct) escrevem no ledger; uma vida futura que precise alcançar um
// ato que já gastou tem de ser juntada aqui.
func (s *MatchSession) ledgerFor(a *action.Action) *match.ModifierLedger {
	if l, ok := s.spent[a.GetID()]; ok {
		return l
	}
	if status, ok := s.statuses[a.GetActorID()]; ok {
		v := status.Ledger.ViewFor(match.OwnActOf(a, s.speedTargets(a)))
		return &v
	}
	return nil
}

// spendOwnAct é o ato do personagem (a ação que abriu, a reação que ele mandou), e o ledger
// decide o que ele faz com cada mecânica do fluxo disputado (ModifierLedger.Act): o que ele usa
// fica guardado em s.spent pelo id do ato, que continua lendo; o bônus do repelir que ele perde
// sai sem ser lido; o resto conta como "agiu". Quando algo saiu, as outras ações dele na fila são
// re-derivadas e a sala é avisada. A reação padrão sentada pelo sistema nunca passa por aqui.
func (s *MatchSession) spendOwnAct(a *action.Action) {
	if a == nil {
		return
	}
	actorID := a.GetActorID()
	status, ok := s.statuses[actorID]
	if !ok {
		return
	}
	spent, changed := status.Ledger.Act(match.OwnActOf(a, s.speedTargets(a)))
	if len(spent.All()) > 0 {
		if s.spent == nil {
			s.spent = make(map[uuid.UUID]*match.ModifierLedger)
		}
		s.spent[a.GetID()] = &spent
	}
	if !changed {
		return
	}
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
// ou caíram neste comando, para a sala descrever de novo as ações dele na fila. Avança também o
// ledgerEpoch dele, que o desfazer de um status lê (RestoreCancelledByStatus).
func (s *MatchSession) noteLedgerChanged(charID uuid.UUID) {
	if s.ledgerEpoch == nil {
		s.ledgerEpoch = make(map[uuid.UUID]uint64)
	}
	s.ledgerEpoch[charID]++
	if !slices.Contains(s.ledgerChanged, charID) {
		s.ledgerChanged = append(s.ledgerChanged, charID)
	}
}

// TakeLedgerChanged devolve, e esquece, os personagens cujo ledger mudou desde a última
// chamada: um conjunto, sem repetição e sem ordem garantida (o fechamento de round percorre um
// mapa). OpenNextAction, PullAction e CloseOpenTurn
// já o entregam em TurnTransition.LedgerChanged; quem anexa uma reação o recolhe por aqui.
func (s *MatchSession) TakeLedgerChanged() []uuid.UUID {
	out := s.ledgerChanged
	s.ledgerChanged = nil
	return out
}

// closeRoundForDuels é o fim de round das mecânicas do fluxo disputado, lido ANTES de
// settleBars (que zera as velocidades do round). Num round disputado é o item 2b: cada personagem
// com elas vivas perde as que ele podia usar e não usou (ModifierLedger.CloseRaceRound). Num round
// livre nada cai (R4), mas a janela do round recomeça (ResetRoundWindow), para o round disputado
// seguinte contar do início dele. Devolve quem perdeu alguma; quem chama re-deriva as ações deles
// na fila depois de o round novo existir.
func (s *MatchSession) closeRoundForDuels() []uuid.UUID {
	if s.activeRound.GetMode() != enum.Race {
		for _, status := range s.statuses {
			status.Ledger.ResetRoundWindow()
		}
		return nil
	}
	in := s.scheduleInput()
	in.Provisional = s.scheduler.ProvisionalPrices(in)
	turns := s.activeRound.TurnCount()
	var changed []uuid.UUID
	for charID, status := range s.statuses {
		if !status.Ledger.HasOwnAct() && s.feintSequences[charID] == nil {
			continue
		}
		could := s.couldActAtRoundClose(in, charID)
		s.closeFeintRound(in, charID, could, turns)
		if status.Ledger.CloseRaceRound(could, turns) {
			changed = append(changed, charID)
		}
	}
	return changed
}

// couldActAtRoundClose é o "podia agir" do item 2b, medido só na barra de AÇÃO (R2) — a de
// movimento quase sempre está aberta, e contá-la faria a exceção nunca valer:
//   - com ação pendente que cobra a barra de ação: podia se o portão do agendador admite alguma
//     delas (o mesmo de SelectNext, a combinada nas duas barras);
//   - senão, se já agiu nela neste round e ela tem preço: podia se a sobra paga o preço (o
//     portão da segunda ação);
//   - senão (não agiu nela, ou ela nunca teve preço): podia.
//
// Os status não entram: quem não agiu por um status também perde (dono e PO, item 2b). in é a
// entrada do agendador do round que fecha, montada uma vez por closeRoundForDuels.
func (s *MatchSession) couldActAtRoundClose(in service.ScheduleInput, charID uuid.UUID) bool {
	pending := false
	for _, a := range s.activeQueue.All() {
		if a.GetActorID() != charID || !a.ChargesActionBar() {
			continue
		}
		if s.scheduler.Admits(in, a) {
			return true
		}
		pending = true
	}
	if pending {
		return false
	}
	carry, acted := s.BarState(charID, action.BarAction)
	price, frozen := s.activeRound.Price(action.BarAction)
	if len(acted) == 0 || !frozen {
		return true
	}
	return service.BarEconomy{}.Balance(carry, acted, price) >= float64(price)
}

// dropDuelModifiers é o item 2c: a batalha acabou (disputado → livre), a cena trocou ou a partida
// acabou — o fluxo parou para todos. Tira as mecânicas do fluxo disputado de todo personagem e
// devolve quem as tinha. Com rederive, as ações deles na fila são re-derivadas já, com o round
// que está ativo (os dados que já caíram ficam; só o bônus sai) e o conjunto é anotado para a
// sala.
func (s *MatchSession) dropDuelModifiers(rederive bool) []uuid.UUID {
	s.endFeints()
	var changed []uuid.UUID
	for charID, status := range s.statuses {
		if status.Ledger.DropOwnAct() {
			changed = append(changed, charID)
		}
	}
	if rederive {
		s.rederiveChanged(changed)
	}
	return changed
}

// rederiveChanged re-deriva as ações na fila de quem teve o ledger mudado e os anota para a sala.
func (s *MatchSession) rederiveChanged(chars []uuid.UUID) {
	for _, charID := range chars {
		s.noteLedgerChanged(charID)
		s.rederiveQueuedSpeeds(charID)
	}
}
