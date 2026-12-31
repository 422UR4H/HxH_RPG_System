package match

import (
	"context"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

type IChangeRoundMode interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, mode enum.RoundMode) (*clock.Pause, error)
}

// ChangeRoundModeUC switches the round between the free regime and the disputed one.
//
// Every rule in the bar economy — the price, the average, acting again, the carry-over — was
// designed looking at the disputed turn, and Race is the only regime with a written rule. This
// is the regime by itself; initiative, the game rule that will normally force it, is a later
// slice.
//
// O mestre pode trocar o regime no meio do round, entre turnos. As ações do Livre
// não gastam as barras. Ao voltar ao Disputado, os gastos e os preços que já
// estavam congelados nesse round continuam valendo.
type ChangeRoundModeUC struct{}

func NewChangeRoundModeUC() *ChangeRoundModeUC { return &ChangeRoundModeUC{} }

func (uc *ChangeRoundModeUC) Execute(
	ctx context.Context,
	session *matchsession.MatchSession,
	masterUUID, callerUUID uuid.UUID,
	mode enum.RoundMode,
) (*clock.Pause, error) {
	if callerUUID != masterUUID {
		return nil, ErrNotMatchMaster
	}
	if mode != enum.Free && mode != enum.Race {
		return nil, ErrInvalidRoundMode
	}
	return session.SetRoundMode(mode)
}
