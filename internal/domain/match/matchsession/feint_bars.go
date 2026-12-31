package matchsession

import (
	"maps"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// A fila é privada. Cancelar, trocar por uma reação ou retirar por status
// não revela a finta que já entrou num preço ou numa espera. Só a leitura
// ou a liquidação daquela ação retira a imitação dos fatos anteriores.
func (s *MatchSession) rememberFeintMoves(pending []*action.Action) {
	for _, a := range pending {
		if a.Feint == nil || a.Move == nil {
			continue
		}
		if s.feintHistory.owners == nil {
			s.feintHistory.owners = make(map[uuid.UUID]uuid.UUID)
		}
		s.feintHistory.owners[a.GetID()] = s.charToPlayer[a.GetActorID().String()]
	}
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
	s.rememberFeintMoves(pending)
	if s.feintPrices.initial == nil {
		prices := s.RoundPrices()
		if len(prices) == len(viewBars) || !slices.ContainsFunc(pending, func(a *action.Action) bool {
			return a.Feint != nil && a.Move != nil
		}) {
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

// Ao revelar uma finta, outra pode continuar na fila. Guarde os fatos da
// espera durante esse intervalo para retirar só a imitação que acabou.
// Nenhuma leitura consulta a passiva atual nem altera a fila ou o ledger.
type feintWait struct {
	prices               feintPrices
	states               map[barKey]waitingBar
	queue                action.PriorityQueue
	links                map[uuid.UUID]service.FeintLink
	realSpeed            map[int]int
	realDebt, publicDebt map[uuid.UUID]int
}

func (s *MatchSession) rememberFeintWait(actual, public barClosing) {
	defer func() { s.feintPrices = feintPrices{} }()
	s.rememberFeintMoves(actual.in.Queue.All())
	f := &s.feintHistory
	if len(f.owners) == 0 && len(f.visible) == 0 {
		*f = feintHistory{}
		return
	}
	w := feintWait{
		prices: s.feintPrices, states: make(map[barKey]waitingBar),
		queue: barQueueSnapshot(public.in.Queue.All()), links: public.in.Feints,
		realDebt: actual.debt, publicDebt: public.debt,
	}
	// O bônus de uma espera pública pode ter saído em outro round.
	// O dono usa a velocidade real mesmo vendo a imitação de um terceiro.
	for i, a := range actual.in.Queue.All() {
		if a.Speed.Result != w.queue[i].Speed.Result {
			if w.realSpeed == nil {
				w.realSpeed = make(map[int]int)
			}
			w.realSpeed[i] = a.Speed.Result
		}
	}
	if w.prices.initial == nil {
		w.prices.initial = s.RoundPrices()
	}
	for id, status := range s.statuses {
		for _, bar := range viewBars {
			b := status.BarFor(bar)
			row := waitingBar{real: b.Balance, public: b.PublicBalance(), acted: slices.Clone(b.Speeds), order: b.OrderAdjustment}
			if len(b.Speeds) == 0 && public.waiting[bar][id] == nil {
				row.idle = max(0, s.passiveBarSpeed(id, bar))
			}
			w.states[barKey{id, bar}] = row
		}
	}
	f.waits = append(f.waits, w)
	s.compactFeintWaits()
}

type feintAccount struct {
	carry map[barKey]float64
}

// Se ainda há várias fintas na fila, cada uma pode se revelar primeiro.
// Com uma só bastam duas contas por leitor, com e sem a imitação. Quando
// nenhuma pode mais abrir, basta o saldo deixado pelas retiradas privadas.
type feintHistory struct {
	owners          map[uuid.UUID]uuid.UUID
	waits           []feintWait
	single          uuid.UUID
	visible, masked map[uuid.UUID]feintAccount
}

func (s *MatchSession) compactFeintWaits() {
	f := &s.feintHistory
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
	save := func(pid uuid.UUID) {
		hidden := s.hiddenFeintMoves(pid)
		if hidden[single] {
			next.masked[pid] = s.feintAccountFor(pid, hidden)
			delete(hidden, single)
		}
		if next.visible != nil {
			next.visible[pid] = s.feintAccountFor(pid, hidden)
		}
	}
	save(uuid.Nil)
	for pid := range s.participants {
		save(pid)
	}
	*f = next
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
	if len(f.waits) == 0 || (len(hidden) == 0 && result.carry == nil) {
		return result
	}
	owns := func(id uuid.UUID) bool { return pid != uuid.Nil && s.charToPlayer[id.String()] == pid }
	carry := maps.Clone(result.carry)
	if carry == nil {
		carry = make(map[barKey]float64)
	}
	for _, w := range f.waits {
		for k, b := range w.states {
			if _, ok := carry[k]; !ok {
				carry[k] = b.public
				if owns(k.actor) {
					carry[k] = b.real
				}
			}
		}
		r := w.prices.projected(hidden)
		q := shownQueue(w.queue, hidden)
		for i, speed := range w.realSpeed {
			if owns(q[i].GetActorID()) {
				a := *q[i]
				a.Speed.Result = speed
				q[i] = &a
			}
		}
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: priorBars{w.states, carry}, Feints: w.links}
		closing := barClosing{waiting: s.scheduler.WaitingActions(in)}
		for k, b := range w.states {
			price, frozen := r.Price(k.bar)
			if !frozen {
				continue
			}
			idle := price
			closing.debt = w.publicDebt
			if owns(k.actor) {
				idle = b.idle
				closing.debt = w.realDebt
			}
			carry[k] = closing.balance(k.actor, k.bar, carry[k], b.acted, price, idle)
		}
	}
	return feintAccount{carry: carry}
}
