package match

import (
	"context"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type PullActionResult struct {
	ClosedTurn *turn.Turn
	OpenedTurn *turn.Turn
	// Resolution is the newly opened turn's projection — a dry run, nothing applied.
	Resolution *service.TurnResolution
	// ClosedResolution is the resolution that was actually applied when the previous turn
	// closed. Nil when nothing was open.
	ClosedResolution *service.TurnResolution
	Damaged          []matchsession.DamagedCharacter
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
	// OpenedChain e ClosedChains são o que as correntes fizeram ao acontecer na abertura e no
	// fechamento (matchsession.TurnTransition): a sala grava a Guarda aberta, dá os leitores e
	// anuncia.
	OpenedChain  matchsession.ChainHappening
	ClosedChains matchsession.ChainHappening
	// LedgerChanged são os personagens cujas mecânicas do fluxo disputado nasceram, foram gastas
	// ou caíram neste comando (matchsession.TurnTransition.LedgerChanged): a sala re-descreve ao
	// mestre as ações deles na fila.
	LedgerChanged []uuid.UUID
}

// ChangedLedgers é o LedgerChanged de um resultado que pode ser nil (o comando que falhou sem
// fechar nada): a sala o lê sem checar o ponteiro.
func (r *PullActionResult) ChangedLedgers() []uuid.UUID {
	if r == nil {
		return nil
	}
	return r.LedgerChanged
}

type IPullAction interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, actionID uuid.UUID) (*PullActionResult, error)
}

// PullActionUC writes nothing: the HP its close applies (Damaged) is written by the room in the
// closed turn's own transaction (PersistTurnClose) — see OpenNextActionUC.
type PullActionUC struct {
	// closeRound is held, not used. PullAction never reports that no action can pay: the
	// master named an action explicitly, so there is always something to open. It is kept for the explicit
	// round-close path a later phase adds — removing the parameter would churn four call sites
	// for nothing, and re-adding it later would churn them again.
	closeRound ICloseRound //nolint:unused // reserved for the explicit round-close path
}

func NewPullActionUC(closeRound ICloseRound) *PullActionUC {
	return &PullActionUC{closeRound: closeRound}
}

func (uc *PullActionUC) Execute(
	ctx context.Context,
	session *matchsession.MatchSession,
	masterUUID, callerUUID uuid.UUID,
	actionID uuid.UUID,
) (*PullActionResult, error) {
	if callerUUID != masterUUID {
		return nil, ErrNotMatchMaster
	}
	tr, err := session.PullAction(actionID)

	res := &PullActionResult{
		ClosedTurn:       tr.Closed,
		OpenedTurn:       tr.Opened,
		Resolution:       tr.OpenedResolution,
		ClosedResolution: tr.ClosedResolution,
		Damaged:          tr.Damaged,
		Deaths:           tr.Deaths,
		DeathDrops:       tr.DeathDrops,
		Restraints:       tr.Restraints,
		RestraintDrops:   tr.RestraintDrops,
		Stuns:            tr.Stuns,
		StunTests:        tr.StunTests,
		StunDrops:        tr.StunDrops,
		OpenedChain:      tr.OpenedChain,
		ClosedChains:     tr.ClosedChains,
		LedgerChanged:    tr.LedgerChanged,
	}

	if err != nil {
		// A non-nil result alongside a non-nil error is unusual, but tr.Closed != nil means
		// session.PullAction already closed the previous turn and applied its damage before it
		// failed to find the requested action — see OpenNextActionUC.Execute for why discarding
		// res here is worse than returning both.
		if tr.Closed != nil {
			return res, err
		}
		return nil, err
	}
	return res, nil
}
