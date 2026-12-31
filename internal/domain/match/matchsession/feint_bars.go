package matchsession

import (
	"maps"
	"reflect"
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// A sessão avança as contas sob a trava de escrita. Ler as barras, inclusive
// ao reconectar, não altera estado nem percorre a história das esperas.
type barAccounts struct {
	current, beforeReveal readerAccounts
	changes               []waitChange
	priced                bool

	// Uma única imitação admite só dois resultados. Mantemos também a
	// conta que valerá se ela se revelar, sem guardar os rounds anteriores.
	pending map[uuid.UUID]bool
	first   uuid.UUID
	known   readerAccounts

	// Enquanto houver sobreposição, a próxima revelação pode ser qualquer
	// uma. Guarde o ponto de partida e os fatos comuns, não uma conta para
	// cada subconjunto. A revelação de uma finta que já passou pela
	// fila pode exigir a releitura desse intervalo.
	masked readerAccounts
	steps  []barStep
}

type readerAccounts map[uuid.UUID]*barAccount

func (readers readerAccounts) clone() readerAccounts {
	out := make(readerAccounts, len(readers))
	for pid, a := range readers {
		b := &barAccount{
			carry: maps.Clone(a.carry), prices: maps.Clone(a.prices), links: maps.Clone(a.links),
			ledgers: make(map[uuid.UUID]*match.ModifierLedger, len(a.ledgers)),
		}
		for id, ledger := range a.ledgers {
			copy := ledger.Clone()
			b.ledgers[id] = &copy
		}
		out[pid] = b
	}
	return out
}

// A leitura genérica (uuid.Nil) vale também para quem chegou depois.
func (s *MatchSession) barAccountFor(pid uuid.UUID) (*barAccount, *feintBars) {
	views := s.barAccounts.current
	var mask *feintBars
	if m := s.feintBars; m != nil && !s.ownsBar(pid, m.actor) && !s.FeintReader(m.id, pid) {
		mask = m
		views = s.barAccounts.beforeReveal
	}
	if a := views[pid]; a != nil {
		return a, mask
	}
	return views[uuid.Nil], mask
}

func (s *MatchSession) ownsBar(pid, id uuid.UUID) bool {
	return pid != uuid.Nil && s.charToPlayer[id.String()] == pid
}

// Os dados e os ajustes do mestre pertencem ao instante da escolha.
// Nem uma edição da fila nem o gasto de um bônus reescrevem esse preço.
func (s *MatchSession) captureFeintBars(opened *action.Action) {
	if s.activeRound.GetMode() != enum.Race || opened == nil && s.barAccounts.priced {
		return
	}
	q := s.activeQueue.All()
	var opening uuid.UUID
	if opened != nil {
		q = append(q, opened)
		opening = opened.GetID()
		if opened.Feint != nil {
			id, actor := opened.GetID(), opened.GetActorID()
			_, acts := s.BarState(actor, action.BarAction)
			_, moves := s.BarState(actor, action.BarMove)
			s.feintBars = &feintBars{id: id, actor: actor, pure: opened.Attack == nil, move: opened.Move != nil,
				actionIndex: len(acts), moveIndex: len(moves)}
		}
	}
	s.advanceBars(q, opening, false)
}

// Os saldos da ficha são o ponto de partida. As esperas seguintes
// passam a depender apenas do saldo que cada leitor recebeu.
func (s *MatchSession) initBarAccounts() {
	b := &s.barAccounts
	if b.current != nil {
		return
	}
	b.current = readerAccounts{uuid.Nil: newBarAccount()}
	for pid := range s.participants {
		b.current[pid] = newBarAccount()
	}
	for id, status := range s.statuses {
		for _, bar := range viewBars {
			source := status.BarFor(bar)
			k := barKey{id, bar}
			for pid, account := range b.current {
				account.carry[k] = source.PublicBalance()
				if s.ownsBar(pid, id) {
					account.carry[k] = source.Balance
				}
			}
		}
	}
}

func (s *MatchSession) advanceBars(q action.PriorityQueue, opening uuid.UUID, closeRound bool) {
	s.initBarAccounts()
	b := &s.barAccounts
	reveal := opening != uuid.Nil && q[len(q)-1].Feint != nil
	fresh := reveal && !b.pending[opening]
	// Se uma declaração comum já fixou cada preço, a última consulta
	// sem abertura não pode mudar nenhuma leitura.
	var act, move bool
	for _, a := range q {
		if a.Feint == nil {
			act = act || a.ChargesActionBar()
			move = move || a.HasRealMove()
			continue
		}
		if b.pending[a.GetID()] {
			continue
		}
		if len(b.pending) == 0 {
			b.first = a.GetID()
			b.known = b.current.clone()
			b.pending = make(map[uuid.UUID]bool)
		} else if len(b.pending) == 1 {
			b.masked = b.current.clone()
		}
		b.pending[a.GetID()] = true
	}
	b.priced = !closeRound && (b.priced || act && move)
	step := s.newBarStep(q, opening, closeRound)
	b.changes = nil
	var beforeStep readerAccounts
	if len(b.pending) > 1 {
		s.snapshotBarStep(&step)
		b.steps = append(b.steps, step)
		// Uma finta que aparece só ao abrir não mudou o passado.
		// As duas leituras partem da mesma conta. O passo fica guardado
		// para quando uma das imitações anteriores se revelar.
		if fresh {
			beforeStep = b.current.clone()
		}
	} else if b.known != nil {
		s.applyBarStep(b.known, step, nil)
	}
	s.applyBarStep(b.current, step, b.pending)
	if reveal {
		// A Visão pode ser concedida na abertura ou numa edição posterior.
		// As duas leituras ficam prontas até o fechamento desse turno.
		b.beforeReveal = b.current
		delete(b.pending, opening)
		if beforeStep != nil {
			b.current = beforeStep
			s.applyBarStep(b.current, step, b.pending)
		} else {
			b.current = s.replayBars(b.pending)
		}
	}
	if closeRound || reveal {
		s.compactBars()
	}
}

// Reutilize o saldo do trecho anterior à sobreposição, conforme o destino
// da primeira imitação. As outras só aparecem nos passos guardados.
func (s *MatchSession) replayBars(pending map[uuid.UUID]bool) readerAccounts {
	b := &s.barAccounts
	start := b.known
	if pending[b.first] {
		start = b.masked
	}
	result := start.clone()
	for _, step := range b.steps {
		s.applyBarStep(result, step, pending)
	}
	return result
}

// Cancelar, reagir ou retirar por status não revela uma declaração. A
// conta atual permanece. No fechamento, depois da janela de desfazer,
// só as que ainda podem abrir precisam da alternativa revelada.
func (s *MatchSession) compactBars() {
	b := &s.barAccounts
	if b.known == nil {
		return
	}
	var one uuid.UUID
	for _, a := range s.activeQueue.All() {
		if !b.pending[a.GetID()] {
			continue
		}
		if one != uuid.Nil {
			return
		}
		one = a.GetID()
	}
	if one == uuid.Nil {
		b.first, b.known, b.pending = uuid.Nil, nil, nil
	} else if len(b.steps) > 0 {
		delete(b.pending, one)
		b.known = s.replayBars(b.pending)
		b.first, b.pending = one, map[uuid.UUID]bool{one: true}
	}
	b.steps, b.masked = nil, nil
}

// Livre mantém os preços e a troca de cena transfere o pagamento de
// cada leitor sem creditar uma espera interrompida.
func (s *MatchSession) endBarDuel() {
	b := &s.barAccounts
	for _, a := range b.current {
		clear(a.links)
		clear(a.ledgers)
	}
	*b = barAccounts{current: b.current}
}

// Durante o trecho que pode ser relido, preserve só os campos que a
// fila usa. A ação viva ainda pode ser editada, cancelada ou restaurada.
func (s *MatchSession) snapshotBarStep(step *barStep) {
	var prev action.PriorityQueue
	if n := len(s.barAccounts.steps); n > 0 {
		prev = s.barAccounts.steps[n-1].queue
	}
	for i, a := range step.queue {
		if i < len(prev) && reflect.DeepEqual(prev[i], a) {
			step.queue[i] = prev[i]
			continue
		}
		copy := *a
		if a.Feint != nil {
			copy.Feint = &copy.Speed.RollCheck
		}
		if a.Move != nil {
			m := *a.Move
			if m.Speed != nil {
				speed := *m.Speed
				m.Speed = &speed
			}
			copy.Move = &m
		}
		step.queue[i] = &copy
	}
	for key, b := range step.states {
		b.acted = slices.Clone(b.acted)
		step.states[key] = b
	}
}

// Os acontecimentos entre duas aberturas também valem para quem
// ainda tem um bônus ou um elo que já venceu na conta do mestre.
type waitChange struct {
	actor                 uuid.UUID
	act                   *match.OwnAct
	reaction, interrupted bool
	arrival               uuid.UUID
	revealed              *barReading
	earned                *match.Modifier
	turns                 int
}

type barReading struct {
	speed  int
	margin action.FeintMargin
}

func (s *MatchSession) recordBarChange(change waitChange) {
	b := &s.barAccounts
	if b.current != nil && s.activeRound.GetMode() == enum.Race {
		b.changes = append(b.changes, change)
	}
}
