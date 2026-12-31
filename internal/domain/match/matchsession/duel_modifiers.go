package matchsession

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// Os modificadores do duelo pertencem a quem os ganhou (match.LifetimeNextOwnAct,
// dono e PO, 2026-12-19). A próxima ação ou reação que usa velocidade de ação gasta
// a penalidade do aparar e a reserva da esquiva fechada. Só um ataque ou repelir
// com a mesma arma contra o oponente repelido usa o bônus do repelir. A finta e
// as reações neutras o preservam. Os demais atos o perdem (match.ModifierLedger.Act).
// A sessão registra o gasto na abertura da ação ou no envio da reação, conserva
// os modificadores usados pelo ato e avisa quais personagens tiveram mudanças.
// Na primeira espera, consome só o ajuste que entrou no crédito da pendente.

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
	act := match.OwnActOf(a, s.speedTargets(a))
	spent, changed := status.Ledger.Act(act)
	s.feintHistory.record(waitChange{actor: actorID, act: act})
	if visible := s.publicLedgers[actorID]; visible != nil {
		visible.Act(act)
	}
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

// A prévia usa o mesmo Act da abertura. Uma cópia por personagem
// conserva o gasto entre elos sem afetar a fila ou o ledger da sessão.
type queueProjection struct {
	session  *MatchSession
	ledgers  map[uuid.UUID]*match.ModifierLedger
	readings waitReadings
}

func (s *MatchSession) newQueueProjection() service.QueueProjection {
	return &queueProjection{session: s, ledgers: make(map[uuid.UUID]*match.ModifierLedger)}
}

func (p *queueProjection) SpendOwnAct(opened *action.Action, remaining []*action.Action) {
	actor := opened.GetActorID()
	ledger := p.ledgers[actor]
	if ledger == nil {
		status := p.session.statuses[actor]
		if status == nil || !status.Ledger.HasOwnAct() {
			return
		}
		cloned := status.Ledger.Clone()
		ledger = &cloned
		p.ledgers[actor] = ledger
	}
	if _, changed := ledger.Act(match.OwnActOf(opened, opened.TargetID)); !changed {
		return
	}
	for i, next := range remaining {
		if next.GetActorID() == actor {
			remaining[i] = p.projectSpeed(next, next.Chain.Feint)
		}
	}
}

func (p *queueProjection) projectSpeed(next *action.Action, margin action.FeintMargin) *action.Action {
	a := *next
	if a.Move != nil {
		m := *a.Move
		a.Move = &m
		if m.Speed != nil {
			v := *m.Speed
			m.Speed = &v
		}
	}
	a.Chain.Feint = margin
	var view match.ModifierLedger
	if ledger := p.ledgers[a.GetActorID()]; ledger != nil {
		view = ledger.ViewFor(match.OwnActOf(&a, a.TargetID))
	}
	p.session.readSpeeds(&a, a.SystemBias, &view, p.readings)
	return &a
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
// na fila depois de o round novo existir. Cada conta registra a dívida de aparar uma vez.
func (s *MatchSession) closeRoundForDuels(actual, visible *barClosing) []uuid.UUID {
	if s.activeRound.GetMode() != enum.Race {
		for _, status := range s.statuses {
			status.Ledger.ResetRoundWindow()
		}
		return nil
	}
	turns := s.activeRound.TurnCount()
	var changed []uuid.UUID
	_, priced := s.activeRound.Price(action.BarAction)
	for charID, status := range s.statuses {
		public := s.publicLedgers[charID]
		if public == nil && !status.Ledger.HasOwnAct() && s.feintSequences[charID] == nil {
			continue
		}
		could := s.couldActAtRoundClose(actual.in, charID)
		couldPublic := s.couldActAtRoundClose(visible.in, charID)
		if public == nil {
			clone := status.Ledger.Clone()
			public = &clone
		}
		s.closeFeintRound(charID, could, turns)
		// A velocidade da fila ainda contém o ajuste. Ele vale neste
		// fechamento e sai antes de reordenar a fila do round seguinte.
		spent := false
		if priced && len(status.BarFor(action.BarAction).Speeds) == 0 {
			s.spendWaiting(visible, charID, public)
			spent = s.spendWaiting(actual, charID, &status.Ledger)
		}
		if status.Ledger.CloseRaceRound(could, turns) || spent {
			changed = append(changed, charID)
		}
		public.CloseRaceRound(couldPublic, turns)
		if slices.Equal(public.All(), status.Ledger.All()) {
			delete(s.publicLedgers, charID)
		} else {
			if s.publicLedgers == nil {
				s.publicLedgers = make(map[uuid.UUID]*match.ModifierLedger)
			}
			s.publicLedgers[charID] = public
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
// entrada do agendador da conta real ou da pública, montada antes de gastar os ajustes.
func (s *MatchSession) couldActAtRoundClose(in service.ScheduleInput, charID uuid.UUID) bool {
	pending := false
	for _, a := range in.Queue.All() {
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
	carry, acted := in.Bars.BarState(charID, action.BarAction)
	price, frozen := in.Round.Price(action.BarAction)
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
	if rederive {
		// O fim da batalha retira as fintas pendentes em sigilo.
		// O round ainda tem os preços e saldos que cada leitor viu.
		s.compactFeintWaits(true)
	} else {
		s.feintHistory = feintHistory{}
		s.feintPrices = feintPrices{}
	}
	clear(s.publicLedgers)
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
