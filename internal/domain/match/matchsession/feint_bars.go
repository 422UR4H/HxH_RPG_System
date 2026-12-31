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

// A fila é privada. Cancelar, trocar por uma reação ou retirar por status
// não revela a finta que já entrou num preço ou numa espera. Só a leitura
// ou a liquidação daquela ação retira a imitação dos fatos anteriores.
func (s *MatchSession) rememberFeintMoves(pending []*action.Action) bool {
	found := false
	for _, a := range pending {
		if a.Feint == nil || a.Move == nil {
			continue
		}
		if s.feintHistory.owners == nil {
			s.feintHistory.owners = make(map[uuid.UUID]uuid.UUID)
		}
		s.feintHistory.owners[a.GetID()] = s.charToPlayer[a.GetActorID().String()]
		found = true
	}
	return found
}

func (s *MatchSession) hiddenFeintMoves(pid uuid.UUID) map[uuid.UUID]bool {
	hidden := make(map[uuid.UUID]bool)
	for id, owner := range s.feintHistory.owners {
		if owner != pid && !s.FeintReader(id, pid) {
			hidden[id] = true
		}
	}
	return hidden
}

// Guarde as velocidades como estavam no instante da escolha. A edição da
// pendente e o consumo de um ajuste não podem refazer um preço congelado.
func barQueueSnapshot(pending []*action.Action) action.PriorityQueue {
	q := make(action.PriorityQueue, 0, len(pending))
	for _, a := range pending {
		c := *a
		if c.Move != nil {
			m := *c.Move
			if m.Speed != nil {
				v := *m.Speed
				m.Speed = &v
			}
			c.Move = &m
		}
		q.Insert(&c)
	}
	return q
}

func shownQueue(q action.PriorityQueue, hidden map[uuid.UUID]bool) action.PriorityQueue {
	out := slices.Clone(q)
	for i, a := range q {
		if hidden[a.GetID()] {
			shown := service.ProjectAction(*a, service.Viewer{}, false)
			out[i] = &shown
		}
	}
	return out
}

// Cada barra congela na primeira abertura com declarações nela. A imitação
// pode mudar inclusive qual das duas já tem preço quando outra ação abre.
type feintPrices struct {
	initial map[action.Bar]int
	queues  []action.PriorityQueue
	fixed   map[action.Bar]bool
}

func (s *MatchSession) captureFeintBars(opened *action.Action) {
	if s.activeRound.GetMode() != enum.Race {
		return
	}
	pending := s.activeQueue.All()
	if opened != nil {
		pending = append(pending, opened)
		if opened.Feint != nil && opened.Move != nil {
			actor := opened.GetActorID()
			_, acts := s.BarState(actor, action.BarAction)
			_, moves := s.BarState(actor, action.BarMove)
			shown := service.ProjectAction(*opened, service.Viewer{}, false)
			s.feintBars = &feintBars{id: opened.GetID(), actor: actor, pure: opened.Attack == nil,
				speed: shown.BarSpeed(action.BarMove), actionIndex: len(acts), moveIndex: len(moves)}
		}
	}
	found := s.rememberFeintMoves(pending)
	if s.feintPrices.initial == nil {
		prices := s.RoundPrices()
		if len(prices) == len(viewBars) || !found {
			return
		}
		s.feintPrices.initial = prices
		s.feintPrices.fixed = make(map[action.Bar]bool)
		for bar := range prices {
			s.feintPrices.fixed[bar] = true
		}
	}
	// Uma declaração comum congela a barra em todas as leituras. Depois
	// das duas, nenhuma abertura precisa guardar outra cópia da fila.
	if len(s.feintPrices.fixed) == len(viewBars) {
		return
	}
	for _, a := range pending {
		if a.Feint == nil || a.Move == nil {
			for _, bar := range a.Bars() {
				s.feintPrices.fixed[bar] = true
			}
		}
	}
	s.feintPrices.queues = append(s.feintPrices.queues, barQueueSnapshot(pending))
}

func (p feintPrices) projected(hidden map[uuid.UUID]bool) *round.Round {
	r := round.ReconstructRound(uuid.Nil, enum.Race, time.Time{}, false, false)
	rs := service.RoundScheduler{}
	rs.FreezeAt(r, p.initial)
	for _, q := range p.queues {
		shown := shownQueue(q, hidden)
		rs.FreezeAt(r, rs.ProvisionalPrices(service.ScheduleInput{Queue: &shown, Round: r}))
	}
	return r
}

type barKey struct {
	actor uuid.UUID
	bar   action.Bar
}

type waitingBar struct {
	real, public float64
	acted        []int
	order, idle  int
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

// Uma conta que usou o bônus em outra espera acompanha também os atos
// e ganhos posteriores. As demais partem do ledger do próprio fechamento.
type waitChange struct {
	actor  uuid.UUID
	act    match.OwnAct
	earned *match.Modifier
	turns  int
}

func (f *feintHistory) record(change waitChange) {
	if len(f.waits) > 0 || len(f.visible) > 0 || len(f.masked) > 0 {
		f.changes = append(f.changes, change)
	}
}

type waitReadings map[uuid.UUID][2]service.StatusRoll

type waitingLedgers struct {
	real, public match.ModifierLedger
}

// Ao revelar uma finta, outra pode continuar na fila. Guarde os fatos da
// espera durante esse intervalo para retirar só a imitação que acabou.
// Nenhuma leitura consulta a passiva atual nem altera a fila ou o ledger.
type feintWait struct {
	prices   feintPrices
	states   map[barKey]waitingBar
	queue    action.PriorityQueue
	links    map[uuid.UUID]service.FeintLink
	readings waitReadings
	turns    int
	ledgers  map[uuid.UUID]waitingLedgers
	changes  []waitChange

	interrupted bool
}

func (s *MatchSession) rememberFeintWait(in service.ScheduleInput) {
	pending := in.Queue.All()
	s.rememberFeintMoves(pending)
	f := &s.feintHistory
	if len(f.owners) == 0 && len(f.visible) == 0 {
		*f = feintHistory{}
		s.feintPrices = feintPrices{}
		return
	}
	w := feintWait{
		queue: barQueueSnapshot(pending), links: in.Feints,
		readings: make(waitReadings), ledgers: make(map[uuid.UUID]waitingLedgers),
		turns: in.Round.TurnCount(), changes: f.changes,
	}
	f.changes = nil
	for _, a := range w.queue {
		reading := s.speedReading(a, nil)
		if a.FakesMoveSpeed() {
			skill, _ := moveSkill(a.Move.Category)
			reading[1] = s.statusRoll(a.GetActorID(), moveSpeedTest(skill))
		}
		w.readings[a.GetID()] = reading
	}
	s.recordFeintBars(w)
}

// Na troca de cena só os atos abertos atravessam o fechamento. A espera
// interrompida não tem fila, modificadores nem crédito por ficar parado.
func (s *MatchSession) recordFeintBars(w feintWait) {
	f := &s.feintHistory
	w.prices, s.feintPrices = s.feintPrices, feintPrices{}
	if len(f.owners) == 0 && len(f.visible) == 0 {
		return
	}
	w.states = make(map[barKey]waitingBar)
	if w.prices.initial == nil {
		w.prices.initial = s.RoundPrices()
	}
	for id, status := range s.statuses {
		if visible := s.publicLedgers[id]; !w.interrupted && (visible != nil || status.Ledger.HasOwnAct()) {
			real := status.Ledger.Clone()
			public := real
			if visible != nil {
				public = visible.Clone()
			}
			w.ledgers[id] = waitingLedgers{real, public}
		}
		for _, bar := range viewBars {
			b := status.BarFor(bar)
			row := waitingBar{real: b.Balance, public: b.PublicBalance(), acted: slices.Clone(b.Speeds), order: b.OrderAdjustment}
			if !w.interrupted && len(b.Speeds) == 0 {
				row.idle = max(0, s.passiveBarSpeed(id, bar))
			}
			w.states[barKey{id, bar}] = row
		}
	}
	f.waits = append(f.waits, w)
}

type feintAccount struct {
	carry   map[barKey]float64
	ledgers map[uuid.UUID]*match.ModifierLedger
}

// Se ainda há várias fintas na fila, cada uma pode se revelar primeiro.
// Com uma só bastam duas contas por leitor, com e sem a imitação. Quando
// nenhuma pode mais abrir, basta o saldo deixado pelas retiradas privadas.
type feintHistory struct {
	owners          map[uuid.UUID]uuid.UUID
	waits           []feintWait
	changes         []waitChange
	single          uuid.UUID
	visible, masked map[uuid.UUID]feintAccount
}

func (s *MatchSession) compactFeintWaits(endFlow bool) {
	f := &s.feintHistory
	if len(f.waits) == 0 && (!endFlow || len(f.owners)+len(f.visible)+len(f.masked) == 0) {
		return
	}
	var single uuid.UUID
	for _, a := range s.activeQueue.All() {
		if _, ok := f.owners[a.GetID()]; !ok {
			continue
		}
		if single != uuid.Nil {
			return
		}
		single = a.GetID()
	}
	next := feintHistory{single: single}
	if single != uuid.Nil {
		next.owners = map[uuid.UUID]uuid.UUID{single: f.owners[single]}
		next.masked = make(map[uuid.UUID]feintAccount)
	}
	if len(f.visible) > 0 || len(f.owners) > len(next.owners) {
		next.visible = make(map[uuid.UUID]feintAccount)
	}
	distinct := false
	save := func(pid uuid.UUID) {
		hidden := s.hiddenFeintMoves(pid)
		if hidden[single] {
			next.masked[pid] = s.compactAccount(pid, hidden)
			delete(hidden, single)
		}
		if next.visible != nil {
			account := s.compactAccount(pid, hidden)
			if endFlow {
				account.ledgers = nil
			}
			next.visible[pid] = account
			if len(account.carry) > 0 || len(account.ledgers) > 0 {
				distinct = true
			}
		}
	}
	save(uuid.Nil)
	for pid := range s.participants {
		save(pid)
	}
	if !distinct {
		next.visible = nil
	}
	if endFlow && s.feintPrices.initial != nil {
		// A fila já perdeu as fintas. A leitura do preço congelado
		// ainda depende de quem conhecia cada uma até o round terminar.
		next.owners = f.owners
	}
	*f = next
}

// Depois de liquidar as barras, conserve só o que divergiu da conta
// habitual daquele leitor. Ao voltar a coincidir, a retirada não deixa
// fila, identificador nem saldo extra na sessão.
func (s *MatchSession) compactAccount(pid uuid.UUID, hidden map[uuid.UUID]bool) feintAccount {
	a := s.feintAccountFor(pid, hidden)
	for k, value := range a.carry {
		b := s.statuses[k.actor].BarFor(k.bar)
		carry := b.PublicBalance()
		if pid != uuid.Nil && s.charToPlayer[k.actor.String()] == pid {
			carry = b.Balance
		}
		if value == carry {
			delete(a.carry, k)
		}
	}
	for id, ledger := range a.ledgers {
		base := s.publicLedgers[id]
		if base == nil || (pid != uuid.Nil && s.charToPlayer[id.String()] == pid) {
			base = &s.statuses[id].Ledger
		}
		if slices.Equal(ledger.All(), base.All()) {
			delete(a.ledgers, id)
		}
	}
	return a
}

func (s *MatchSession) feintAccountFor(pid uuid.UUID, hidden map[uuid.UUID]bool) feintAccount {
	f := &s.feintHistory
	accounts := f.visible
	if hidden[f.single] {
		accounts = f.masked
	}
	result, ok := accounts[pid]
	if !ok {
		result = accounts[uuid.Nil]
	}
	if len(f.waits) == 0 || (len(hidden) == 0 && len(result.carry) == 0 && len(result.ledgers) == 0) {
		return result
	}
	owns := func(id uuid.UUID) bool { return pid != uuid.Nil && s.charToPlayer[id.String()] == pid }
	state := feintAccount{carry: maps.Clone(result.carry), ledgers: make(map[uuid.UUID]*match.ModifierLedger)}
	if state.carry == nil {
		state.carry = make(map[barKey]float64)
	}
	for id, l := range result.ledgers {
		c := l.Clone()
		state.ledgers[id] = &c
	}
	for _, w := range f.waits {
		s.applyFeintWait(&state, w, hidden, owns)
	}
	return state
}

func (s *MatchSession) applyFeintWait(state *feintAccount, w feintWait, hidden map[uuid.UUID]bool, owns func(uuid.UUID) bool) {
	for k, b := range w.states {
		if _, ok := state.carry[k]; !ok {
			state.carry[k] = b.public
			if owns(k.actor) {
				state.carry[k] = b.real
			}
		}
	}
	r := w.prices.projected(hidden)
	if w.interrupted {
		for k, b := range w.states {
			if price, frozen := r.Price(k.bar); frozen && len(b.acted) > 0 {
				state.carry[k] = service.BarEconomy{}.CloseBalance(state.carry[k], b.acted, price)
			}
		}
		return
	}
	for _, change := range w.changes {
		if l := state.ledgers[change.actor]; l != nil {
			if change.earned != nil {
				l.AddEarned(*change.earned, change.turns)
			} else {
				l.Act(change.act)
			}
		}
	}
	for id, saved := range w.ledgers {
		if state.ledgers[id] != nil {
			continue
		}
		ledger := saved.public
		if owns(id) {
			ledger = saved.real
		}
		clone := ledger.Clone()
		state.ledgers[id] = &clone
	}
	p := queueProjection{session: s, ledgers: state.ledgers, readings: w.readings}
	q := slices.Clone(w.queue)
	for i, a := range q {
		if state.ledgers[a.GetActorID()] != nil {
			q[i] = p.projectSpeed(a, a.Chain.Feint)
		}
	}
	q = shownQueue(q, hidden)
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: priorBars{w.states, state.carry}, Feints: w.links}
	closing := s.closing(in)
	closing.readings = w.readings
	_, priced := r.Price(action.BarAction)
	for id, ledger := range state.ledgers {
		could := s.couldActAtRoundClose(closing.in, id)
		if priced && len(w.states[barKey{id, action.BarAction}].acted) == 0 {
			s.spendWaiting(&closing, id, ledger)
		}
		ledger.CloseRaceRound(could, w.turns)
	}
	for k, b := range w.states {
		price, frozen := r.Price(k.bar)
		if !frozen {
			continue
		}
		idle := price
		if owns(k.actor) {
			idle = b.idle
		}
		state.carry[k] = closing.balance(k.actor, k.bar, state.carry[k], b.acted, price, idle)
	}
}
