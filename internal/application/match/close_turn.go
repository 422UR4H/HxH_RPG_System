package match

import (
	"context"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type CloseTurnResult struct {
	ClosedTurn *turn.Turn
	Resolution *service.TurnResolution
	Damaged    []matchsession.DamagedCharacter
	// Deaths e DeathDrops são o Morto que o fechamento aplicou e as ações da fila que ele tirou
	// (TurnTransition): a sala carimba os eventos e grava tudo na transação do turno fechado.
	Deaths     []statuseffect.Write
	DeathDrops []matchsession.StatusDrop
	// Stuns, StunTests e StunDrops são o atordoamento depois do dano do fechamento
	// (TurnTransition), gravados na transação do turno fechado.
	Stuns     []statuseffect.Write
	StunTests []*skilltest.Check
	StunDrops []matchsession.StatusDrop
	// Restraints e RestraintDrops registram o Preso do agarrão e o que ele tirou da fila.
	Restraints     []statuseffect.Write
	RestraintDrops []matchsession.StatusDrop
	// Refused is the unopened reactions that blocked the close. Non-empty means nothing was
	// closed: the master has to send it again with Confirm.
	Refused []action.Action
	// ClosedChains é o que as correntes das reações que ninguém abriu fizeram ao acontecer no
	// fechamento (matchsession.TurnTransition.ClosedChains).
	ClosedChains matchsession.ChainHappening
	// LedgerChanged são os personagens cujas mecânicas do fluxo disputado nasceram, foram gastas
	// ou caíram neste comando (matchsession.TurnTransition.LedgerChanged): a sala re-descreve ao
	// mestre as ações deles na fila.
	LedgerChanged []uuid.UUID
}

// ChangedLedgers é o LedgerChanged de um resultado que pode ser nil (o comando que falhou sem
// fechar nada): a sala o lê sem checar o ponteiro.
func (r *CloseTurnResult) ChangedLedgers() []uuid.UUID {
	if r == nil {
		return nil
	}
	return r.LedgerChanged
}

type ICloseTurn interface {
	Execute(ctx context.Context, session *matchsession.MatchSession,
		masterUUID, callerUUID uuid.UUID, confirm bool) (*CloseTurnResult, error)
}

// CloseTurnUC writes nothing: the HP the close applies (Damaged) is written by the room in the
// turn's own transaction (PersistTurnClose) — one master command, one transaction (owner
// decision, 2026-10-02). It runs under r.mu, so it does no I/O.
type CloseTurnUC struct{}

func NewCloseTurnUC() *CloseTurnUC {
	return &CloseTurnUC{}
}

// Execute ends the open turn on purpose.
//
// The confirmation is the SERVER's, not the front's: refusing here is what makes the
// criterion verifiable without a browser. What is being confirmed away is not the
// calculation — an unopened reaction is in the chain either way — it is the moment to narrate.
//
// Closing a turn does NOT close the round. That no action in the queue can still pay its price
// is detected in exactly one place, OpenNextActionUC, where the scheduling happens. Two detection points is how two versions of
// one rule are born.
func (uc *CloseTurnUC) Execute(
	ctx context.Context,
	session *matchsession.MatchSession,
	masterUUID, callerUUID uuid.UUID,
	confirm bool,
) (*CloseTurnResult, error) {
	if callerUUID != masterUUID {
		return nil, ErrNotMatchMaster
	}
	if !confirm {
		if pending := session.ReactionsAwaitingTheFloor(); len(pending) > 0 {
			return &CloseTurnResult{Refused: pending}, nil
		}
	}
	tr, err := session.CloseOpenTurn()
	if err != nil {
		return nil, err
	}
	return &CloseTurnResult{
		ClosedTurn:     tr.Closed,
		Resolution:     tr.ClosedResolution,
		Damaged:        tr.Damaged,
		Deaths:         tr.Deaths,
		DeathDrops:     tr.DeathDrops,
		Restraints:     tr.Restraints,
		RestraintDrops: tr.RestraintDrops,
		Stuns:          tr.Stuns,
		StunTests:      tr.StunTests,
		StunDrops:      tr.StunDrops,
		ClosedChains:   tr.ClosedChains,
		LedgerChanged:  tr.LedgerChanged,
	}, nil
}

var _ ICloseTurn = (*CloseTurnUC)(nil)
