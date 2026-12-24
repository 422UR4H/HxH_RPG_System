package service

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/google/uuid"
)

// RoundOrchestrator is a stateless domain service that manages the Round/Turn
// lifecycle: extracting actions from the queue, creating and closing Turns,
// attaching reactions, and closing Rounds.
// It holds no state. All state lives in the Round entity passed as a parameter.
type RoundOrchestrator struct{}

// NextAction closes any open Turn, extracts the highest-priority Action from
// the queue, creates a new Turn, appends it to the Round, and returns it.
func (ro RoundOrchestrator) NextAction(r *round.Round, q *action.PriorityQueue) (*turn.Turn, error) {
	if r.HasOpenTurn() {
		r.CurrentTurn().Close(time.Now())
	}
	next := q.ExtractMax()
	if next == nil {
		return nil, ErrQueueEmpty
	}
	t := turn.NewTurn(*next)
	r.AppendTurn(t)
	return t, nil
}

// PullAction closes any open Turn, extracts the Action with the given UUID from
// the queue, creates a new Turn, and appends it to the Round.
func (ro RoundOrchestrator) PullAction(r *round.Round, q *action.PriorityQueue, id uuid.UUID) (*turn.Turn, error) {
	if r.HasOpenTurn() {
		r.CurrentTurn().Close(time.Now())
	}
	next := q.ExtractByID(id)
	if next == nil {
		return nil, ErrActionNotFound
	}
	t := turn.NewTurn(*next)
	r.AppendTurn(t)
	return t, nil
}

// CloseTurn sets finishedAt on the current Turn and returns it.
// Returns nil if the Round has no turns.
func (ro RoundOrchestrator) CloseTurn(r *round.Round, at time.Time) *turn.Turn {
	t := r.CurrentTurn()
	if t == nil {
		return nil
	}
	t.Close(at)
	return t
}

// CloseTurnErr is identical to CloseTurn but returns ErrNoCurrentTurn when the
// Round has no turns yet.
func (ro RoundOrchestrator) CloseTurnErr(r *round.Round, at time.Time) (*turn.Turn, error) {
	t := r.CurrentTurn()
	if t == nil {
		return nil, ErrNoCurrentTurn
	}
	t.Close(at)
	return t, nil
}

// CloseRound sets finishedAt on the Round and returns it.
func (ro RoundOrchestrator) CloseRound(r *round.Round, at time.Time) *round.Round {
	r.Close(at)
	return r
}

// ReactionParent é a mesma validação antes do gasto e na hora de anexar.
// Um contra-ataque só recebe defesa depois de aberto e nunca gera outro golpe.
func ReactionParent(t *turn.Turn, r *action.Action) *action.Action {
	if r.GetID() == uuid.Nil || r.GetID() == t.ActionRef().GetID() || t.ReactionRef(r.GetID()) != nil {
		return nil
	}
	if t.ActionRef().GetID() == r.ReactToID {
		return t.ActionRef()
	}
	if !t.IsOpened(r.ReactToID) || r.GetActorID() != t.ActionRef().GetActorID() ||
		!r.ReactionKind.IsValid() || r.ReactionKind == action.ReactCounterattack || r.ReactionKind == action.ReactRepel ||
		r.Attack != nil || r.Repel != nil || r.Feint != nil {
		return nil
	}
	return t.Counterattack(r.ReactToID)
}

func (ro RoundOrchestrator) AttachReaction(r *round.Round, reaction *action.Action) error {
	t := r.CurrentTurn()
	if t == nil {
		return ErrNoCurrentTurn
	}
	// MatchSession.AttachReaction checks this first and never reaches here once it does, but
	// this orchestrator holds no state of its own and must not rely on the caller to keep it
	// honest — see service.ErrTurnAlreadyClosed.
	if t.GetFinishedAt() != nil {
		return ErrTurnAlreadyClosed
	}
	if ReactionParent(t, reaction) == nil {
		return ErrReactionNotCompatible
	}
	if cur := t.ReactionForParent(reaction.GetActorID(), reaction.ReactToID); cur != nil && !t.IsSeated(cur.GetID()) {
		return ErrReactionNotCompatible
	}
	t.AddReaction(reaction)
	return nil
}

// ChangeMode toggles the Round mode between Free and Race.
//
// It has no caller. The master's explicit request goes through SetMode below, which names the
// regime instead of flipping whatever is there — there is no path left that flips blindly. This
// one is the seat reserved for initiative, the game rule that will normally force Race, and it
// stays for that: the initiative parameter is already in the signature and ignored.
// TODO: create and finish Initiative to continue here
func (ro RoundOrchestrator) ChangeMode(r *round.Round, initiative *action.Initiative) {
	r.ToggleMode()
}

// SetMode puts the round into a specific regime.
//
// ChangeMode above toggles and has no caller; it is the seat reserved for initiative — the game
// rule that will normally force Race. This one is the regime by itself: the master can turn the
// disputed turn on before that rule exists, which is what makes the whole bar economy reachable.
func (ro RoundOrchestrator) SetMode(r *round.Round, mode enum.RoundMode) {
	r.SetMode(mode)
}
