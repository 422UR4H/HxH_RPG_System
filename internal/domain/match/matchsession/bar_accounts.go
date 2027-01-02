package matchsession

import (
	"maps"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

type barKey struct {
	actor uuid.UUID
	bar   action.Bar
}

type waitingBar struct {
	acted       []int
	order, idle int
}

type priorBars struct {
	states map[barKey]waitingBar
	carry  map[barKey]float64
}

func (b priorBars) BarState(id uuid.UUID, bar action.Bar) (float64, []int) {
	k := barKey{id, bar}
	return b.carry[k], b.states[k].acted
}

func (b priorBars) OrderAdjustment(id uuid.UUID, bar action.Bar) int {
	return b.states[barKey{id, bar}].order
}

type waitReadings map[uuid.UUID][2]service.StatusRoll

// Cada leitor parte dos próprios saldos, preços e ajustes. Uma finta
// liquidada passa a ser conhecida, mas a prioridade em que ela abriu
// continua dependendo da conta que aquele leitor tinha na abertura.
type barAccount struct {
	carry   map[barKey]float64
	ledgers map[uuid.UUID]*match.ModifierLedger
	prices  map[action.Bar]int
	links   map[uuid.UUID]barLink
	payment action.SpeedBonus
}

type barLink struct {
	feintSequence
	margin action.FeintMargin
}

func newBarAccount() *barAccount {
	return &barAccount{
		carry:   make(map[barKey]float64),
		ledgers: make(map[uuid.UUID]*match.ModifierLedger),
		links:   make(map[uuid.UUID]barLink),
	}
}

type pendingLink struct {
	origin uuid.UUID
	strike bool
}

// Fatos comuns da fila na abertura (preço e vez da finta) ou no
// fechamento (espera, validade dos ajustes e saldo do próximo round).
type barStep struct {
	initial       map[action.Bar]int
	states        map[barKey]waitingBar
	queue         action.PriorityQueue
	pending       map[uuid.UUID]pendingLink
	ledgers       map[uuid.UUID]match.ModifierLedger
	changes       []waitChange
	readings      waitReadings
	turns         int
	opening, next uuid.UUID
	closeRound    bool
}

func (s *MatchSession) newBarStep(q action.PriorityQueue, opening uuid.UUID, closeRound bool) barStep {
	step := barStep{queue: q, opening: opening, closeRound: closeRound,
		turns: s.activeRound.TurnCount(), changes: s.barAccounts.changes}
	if s.barAccounts.current[uuid.Nil].prices == nil {
		step.initial = s.RoundPrices()
	}
	// A segunda leitura, sem a parcela de aparar, ainda precisa do
	// teste original da imitação. Durante a sobreposição todos os
	// testes podem ser relidos depois de uma edição ou de um status.
	for _, a := range q {
		if a.Feint == nil && len(s.barAccounts.pending) < 2 {
			continue
		}
		if link := s.feintNext[a.GetID()]; link != nil && link.next != uuid.Nil {
			if step.pending == nil {
				step.pending = make(map[uuid.UUID]pendingLink)
			}
			step.pending[link.next] = pendingLink{origin: a.GetID(), strike: a.Attack != nil}
		}
		if step.readings == nil {
			step.readings = make(waitReadings)
		}
		step.readings[a.GetID()] = s.barReading(a)
	}
	var actor uuid.UUID
	if opening != uuid.Nil {
		opened := q[len(q)-1]
		if opened.Feint != nil {
			actor = opened.GetActorID()
			step.next = s.feintNext[opening].next
		} else if opened.HasRealMove() && !opened.ChargesActionBar() {
			step.next = s.nextAfterMove(opened)
		}
	}
	for id, status := range s.statuses {
		if status.Ledger.HasOwnAct() {
			if step.ledgers == nil {
				step.ledgers = make(map[uuid.UUID]match.ModifierLedger)
			}
			step.ledgers[id] = status.Ledger.Clone()
		}
		if !closeRound && actor != id {
			continue
		}
		if step.states == nil {
			step.states = make(map[barKey]waitingBar)
		}
		for _, bar := range viewBars {
			b := status.BarFor(bar)
			row := waitingBar{acted: b.Speeds, order: b.OrderAdjustment}
			if closeRound && len(b.Speeds) == 0 {
				row.idle = max(0, s.passiveBarSpeed(id, bar))
			}
			step.states[barKey{id, bar}] = row
		}
	}
	return step
}

func (s *MatchSession) applyBarStep(readers readerAccounts, step barStep, pending map[uuid.UUID]bool) {
	for pid, state := range readers {
		state.update(step)
		in := s.readerSchedule(pid, state, step, pending)
		if step.closeRound {
			s.closeReaderBars(pid, state, step, in)
			continue
		}
		if state.prices == nil {
			state.prices = maps.Clone(step.initial)
		}
		maps.Copy(state.prices, s.scheduler.ProvisionalPrices(in))
		if step.opening != uuid.Nil {
			s.openReaderLink(state, step, in)
		}
	}
}

// A entrada da sucessora e a leitura da Visão são fatos da mesa. O
// vencimento do elo depende do portão de cada conta, até quando o elo
// real já venceu. Nenhuma dessas contas lê a prioridade ou a dívida real.
func (state *barAccount) update(step barStep) {
	for _, c := range step.changes {
		if l := state.ledgers[c.actor]; l != nil {
			switch {
			case c.earned != nil:
				l.AddEarned(*c.earned, c.turns)
			case c.act != nil:
				l.Act(*c.act)
			}
		}
		if seq, ok := state.links[c.actor]; ok {
			switch {
			case c.interrupted:
				delete(state.links, c.actor)
				continue
			case c.arrival != uuid.Nil && seq.next == uuid.Nil:
				seq.next = c.arrival
			case c.revealed != nil:
				seq.link.Speed, seq.margin = c.revealed.speed, c.revealed.margin
			case c.reaction:
				if c.act.UsesActionSpeed {
					delete(state.links, c.actor)
					continue
				}
				seq.acted = true
			}
			state.links[c.actor] = seq
		}
	}
	for id, saved := range step.ledgers {
		if state.ledgers[id] == nil {
			l := saved.Clone()
			state.ledgers[id] = &l
		}
	}
	for id, l := range state.ledgers {
		if _, ok := step.ledgers[id]; !ok && !l.HasOwnAct() {
			delete(state.ledgers, id)
		}
	}
	// Só aqui a retirada por status se torna definitiva. O desfazer
	// anterior ao próximo turno recoloca a mesma sucessora na fila.
	for actor, seq := range state.links {
		if seq.next != uuid.Nil && !slices.ContainsFunc(step.queue, func(a *action.Action) bool { return a.GetID() == seq.next }) {
			delete(state.links, actor)
		}
	}
}

func (s *MatchSession) openReaderLink(state *barAccount, step barStep, in service.ScheduleInput) {
	opened := (*in.Queue)[len(step.queue)-1]
	actor, id := opened.GetActorID(), opened.GetID()
	if opened.Feint == nil && step.queue[len(step.queue)-1].Feint != nil {
		// Essa conta só serve ao turno aberto até a revelação. Como no
		// ato real, uma edição só pode reler os ajustes que o ato usou.
		if ledger := state.ledgers[actor]; ledger != nil {
			spent, _ := ledger.Act(match.OwnActOf(opened, opened.TargetID))
			state.ledgers[actor] = &spent
		}
		state.payment = action.SpeedBonus{Action: opened.BarSpeed(action.BarAction), Move: opened.BarSpeed(action.BarMove)}
		return
	}
	for owner, seq := range state.links {
		if seq.endsOnOpening(owner, opened) {
			delete(state.links, owner)
		}
	}
	if opened.Feint == nil {
		if seq, ok := state.links[actor]; ok && opened.HasRealMove() && !opened.ChargesActionBar() {
			seq.link = service.FeintLink{MarginOnly: true}
			seq.acted, seq.next = true, step.next
			state.links[actor] = seq
		} else {
			delete(state.links, actor)
		}
		return
	}
	in.Provisional = state.prices
	key, _ := s.scheduler.Priority(in, opened)
	var owed float64
	if link, ok := in.Feints[id]; ok {
		owed = link.OwedBy(opened)
	}
	state.links[actor] = barLink{feintSequence: feintSequence{
		origin: id, next: step.next, turnsAtEarn: step.turns,
		link: service.FeintLink{Priority: key, Owed: owed, Speed: opened.Speed.Result},
	}}
}

// A forma aparente decide a quais ajustes e barras a ação tem direito.
// Os dados e as condições originais continuam disponíveis aqui, inclusive
// para separar a dívida de aparar de uma penalidade persistente.
func (p queueProjection) barAction(a *action.Action, margin action.FeintMargin, hidden bool) *action.Action {
	ledger := p.ledgers[a.GetActorID()]
	if !hidden {
		if ledger != nil || margin != a.Chain.Feint {
			return p.projectSpeed(a, margin)
		}
		return a
	}
	if a.Attack == nil {
		// A imitação de movimento usa o teste de Finta, mesmo em Shift.
		// Não incidem ajustes de golpe nem a diferença da sucessão.
		if ledger != nil || a.Chain.Feint.Target != uuid.Nil {
			var move match.ModifierLedger
			if ledger != nil {
				for _, m := range ledger.All() {
					if m.Applies == match.DimBarSpeed {
						move.Add(m)
					}
				}
			}
			copy := *a
			copy.Chain.Feint = action.FeintMargin{}
			p.session.readSpeeds(&copy, copy.SystemBias, &move, p.readings)
			a = &copy
		}
		shown := service.ProjectAction(*a, service.Viewer{}, false)
		return &shown
	}
	// Mantenha os dados do teste original. A perda do marcador é o
	// que faz o golpe usar a arma, o alvo e as duas partes da margem.
	shown := *a
	shown.Feint = nil
	if ledger == nil && margin.Target == uuid.Nil && a.Chain.Feint.Target == uuid.Nil {
		return &shown
	}
	return p.projectSpeed(&shown, margin)
}

func (s *MatchSession) barReading(a *action.Action) [2]service.StatusRoll {
	reading := s.speedReading(a, nil)
	if a.FakesMoveSpeed() {
		skill, _ := moveSkill(a.Move.Category)
		reading[1] = s.statusRoll(a.GetActorID(), moveSpeedTest(skill))
	}
	return reading
}

func (state *barAccount) successor(a *action.Action) (barLink, bool) {
	if seq, ok := state.links[a.GetActorID()]; ok && seq.next == a.GetID() {
		return seq, true
	}
	return barLink{}, false
}

// Só o elo reconhecido pelo leitor interfere no portão. IsBlockedIn
// consulta a ordem da própria fila, inclusive nos dois lados de um
// movimento imitado. Na espera, o ataque imitado precede sua sucessora
// na barra de ação, sem emprestar a prioridade real.
func (s *MatchSession) readerSchedule(pid uuid.UUID, state *barAccount, step barStep, pending map[uuid.UUID]bool) service.ScheduleInput {
	projection := queueProjection{session: s, ledgers: state.ledgers, readings: step.readings}
	queue := slices.Clone(step.queue)
	links := make(map[uuid.UUID]service.FeintLink)
	var waitBehindStrike map[uuid.UUID]bool
	for i, a := range queue {
		actor, id := a.GetActorID(), a.GetID()
		seq, ok := state.successor(a)
		if ok {
			links[id] = seq.link
		}
		if link, bound := step.pending[id]; bound {
			if !pending[link.origin] || s.ownsBar(pid, actor) {
				links[id] = service.FeintLink{PendingOrigin: link.origin}
			} else if step.closeRound && link.strike {
				if waitBehindStrike == nil {
					waitBehindStrike = make(map[uuid.UUID]bool)
				}
				waitBehindStrike[id] = true
			}
		}
		queue[i] = projection.barAction(a, seq.margin, pending[id] && !s.ownsBar(pid, actor))
	}
	r := round.ReconstructRound(uuid.Nil, enum.Race, time.Time{}, false, false)
	prices := state.prices
	if prices == nil {
		prices = step.initial
	}
	s.scheduler.FreezeAt(r, prices)
	return service.ScheduleInput{
		Queue: &queue, Round: r, Bars: priorBars{step.states, state.carry},
		Feints: links, WaitBehindStrike: waitBehindStrike,
	}
}

func (s *MatchSession) closeReaderBars(pid uuid.UUID, state *barAccount, step barStep, in service.ScheduleInput) {
	closing := s.closing(in)
	closing.readings = step.readings
	// Como na conta real, escolha a pendente antes de vencer o elo e
	// credite sua velocidade depois, ainda com os ajustes da espera.
	projection := queueProjection{session: s, ledgers: state.ledgers, readings: step.readings}
	for actor, seq := range state.links {
		if !seq.expire(s.couldActAtRoundClose(closing.in, actor), step.turns) {
			state.links[actor] = seq
			continue
		}
		delete(state.links, actor)
		var withoutMargin *action.Action
		for _, bar := range viewBars {
			a := closing.waiting[bar][actor]
			if a == nil || a.GetID() != seq.next || a.Chain.Feint.Target == uuid.Nil {
				continue
			}
			if withoutMargin == nil {
				withoutMargin = projection.projectSpeed(a, action.FeintMargin{})
			}
			closing.waiting[bar][actor] = withoutMargin
		}
	}
	_, priced := in.Round.Price(action.BarAction)
	for id, ledger := range state.ledgers {
		could := s.couldActAtRoundClose(closing.in, id)
		if priced && len(step.states[barKey{id, action.BarAction}].acted) == 0 {
			s.spendWaiting(&closing, id, ledger)
		}
		ledger.CloseRaceRound(could, step.turns)
	}
	for k, b := range step.states {
		price, priced := in.Round.Price(k.bar)
		if !priced {
			continue
		}
		idle := price
		if s.ownsBar(pid, k.actor) {
			idle = b.idle
		}
		state.carry[k] = closing.balance(k.actor, k.bar, state.carry[k], b.acted, price, idle)
	}
	state.prices = nil
}
