package round

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/google/uuid"
)

type Round struct {
	id            uuid.UUID
	mode          enum.RoundMode
	turns         []*turn.Turn
	priorTurns    int
	masterActions []action.MasterAction //nolint:unused // WIP: match system under development // think more about this field and its usage
	events        []GameEvent
	// prices are the frozen round prices, one per bar. An absent entry means that bar has
	// not priced yet — which is also what a Free round looks like all the way through, since
	// Free has no price at all.
	prices     map[action.Bar]int
	createdAt  time.Time
	finishedAt *time.Time
	// counted marca que algum turno abriu neste round com ele em Race: só round disputado
	// avança o relógio da história (1 round = 1 s). Uma troca de regime depois não desfaz.
	counted bool
	// drained marca que a fila ativa estava vazia quando o round fechou (spec §3.6).
	drained bool
}

func NewRound(mode enum.RoundMode) *Round {
	return &Round{
		id:        uuid.New(),
		mode:      mode,
		turns:     []*turn.Turn{},
		events:    []GameEvent{},
		prices:    make(map[action.Bar]int),
		createdAt: time.Now(),
	}
}

func ReconstructRound(id uuid.UUID, mode enum.RoundMode, createdAt time.Time, counted, drained bool) *Round {
	return &Round{
		counted:   counted,
		drained:   drained,
		id:        id,
		mode:      mode,
		turns:     []*turn.Turn{},
		events:    []GameEvent{},
		prices:    make(map[action.Bar]int),
		createdAt: createdAt,
	}
}

// RestoreTurnCount registra na retomada quantos turnos deste round já fecharam
// em sessões anteriores. As ações e reações deles ficam no histórico.
func (r *Round) RestoreTurnCount(n int) { r.priorTurns = n }

// MarkCounted registra que o round foi disputado (um turno abriu nele em Race).
func (r *Round) MarkCounted() { r.counted = true }

func (r *Round) IsCounted() bool { return r.counted }

// SetDrained grava se a fila estava vazia no fechamento do round.
func (r *Round) SetDrained(v bool) { r.drained = v }

func (r *Round) IsDrained() bool { return r.drained }

func (r *Round) GetID() uuid.UUID {
	return r.id
}

func (r *Round) GetCreatedAt() time.Time {
	return r.createdAt
}

func (r *Round) AppendTurn(t *turn.Turn) {
	r.turns = append(r.turns, t)
}

func (r *Round) CurrentTurn() *turn.Turn {
	if len(r.turns) == 0 {
		return nil
	}
	return r.turns[len(r.turns)-1]
}

// Turns copia os turnos deste round abertos na sessão atual, em ordem de abertura.
func (r *Round) Turns() []*turn.Turn {
	return append([]*turn.Turn(nil), r.turns...)
}

// TurnCount soma os turnos gravados antes da retomada aos abertos na sessão atual.
func (r *Round) TurnCount() int {
	return r.priorTurns + len(r.turns)
}

func (r *Round) HasOpenTurn() bool {
	t := r.CurrentTurn()
	return t != nil && t.GetFinishedAt() == nil
}

func (r *Round) Close(at time.Time) {
	r.finishedAt = &at
}

func (r *Round) GetFinishedAt() *time.Time {
	return r.finishedAt
}

func (r *Round) ToggleMode() {
	if r.mode == enum.Race {
		r.mode = enum.Free
	} else {
		r.mode = enum.Race
	}
}

func (r *Round) GetMode() enum.RoundMode {
	return r.mode
}

// Price returns the frozen price of a bar, and whether it froze at all.
func (r *Round) Price(bar action.Bar) (int, bool) {
	p, ok := r.prices[bar]
	return p, ok
}

// FreezePrice fixes a bar's price for the rest of the round. The first call wins; every
// later one is ignored.
//
// The price is fixed when the first action on that bar is chosen to open — the smallest speed
// among the actions pending at that moment — and it does not move again. A slower action
// arriving later does NOT re-price the round: that would make the same round charge different
// people different amounts, or reorder what has already been played. Such an action simply
// does not reach the price, sits the round out, and carries its full roll into the next one.
func (r *Round) FreezePrice(bar action.Bar, price int) {
	if r.prices == nil {
		r.prices = make(map[action.Bar]int)
	}
	if _, frozen := r.prices[bar]; frozen {
		return
	}
	r.prices[bar] = price
}

// HasOpenedAction consulta os turnos deste round abertos na sessão atual.
//
// It has no production caller, and the design it was built for was DISCARDED. It was meant to
// carry the dependency edge of a split combined action — the attack half waiting for the move
// half to open — and a combined action is now ONE action: the master opens it once, it is one
// turn, and it happens at the time of its slower half. See combat-engine.md
// § "❌ Descartado: duas resoluções com aresta de dependência".
//
// The method is a plain, correct question about the round and is kept. The edge is not coming
// back — do not rebuild it on top of this.
func (r *Round) HasOpenedAction(id uuid.UUID) bool {
	for _, t := range r.turns {
		act := t.GetAction()
		if (&act).GetID() == id {
			return true
		}
	}
	return false
}

// SetMode sets the round regime outright, and is idempotent. It is what an explicit master
// request needs: change_round_mode names the regime it wants rather than flipping whatever is
// there. ToggleMode has no caller and is reserved for initiative — see
// RoundOrchestrator.ChangeMode.
func (r *Round) SetMode(mode enum.RoundMode) {
	r.mode = mode
}
