package match

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// IChainTests é o que a sala chama nos comandos do mestre sobre a corrente de testes de uma ação
// ou reação (spec fase 2, §5.5). Sem I/O: muda a sessão (sob o r.mu de quem chama) e devolve a
// corrente e o que a mudança causou, para a sala gravar e difundir.
type IChainTests interface {
	Edit(s *matchsession.MatchSession, masterUUID, callerUUID, testID uuid.UUID, e matchsession.ChainTestEdit) (ChainChange, error)
	Remove(s *matchsession.MatchSession, masterUUID, callerUUID, testID uuid.UUID) (ChainChange, error)
	Add(s *matchsession.MatchSession, masterUUID, callerUUID, actionID uuid.UUID, subject skilltest.Subject, position int, e matchsession.ChainTestEdit) (ChainChange, error)
	Reorder(s *matchsession.MatchSession, masterUUID, callerUUID, actionID uuid.UUID, order []skilltest.Step) (ChainChange, error)
}

// ChainChange é o resultado de um comando já aplicado na sessão.
type ChainChange struct {
	// Chain é a corrente depois do comando (viva na sessão: a sala a lê sob a mesma trava). Num
	// remove que esvaziou a corrente é a de antes de sair da sessão, para a sala a anunciar.
	Chain *skilltest.Chain
	// Happening é o que a mudança fez (Guarda aberta, leitores, testes contra a finta); a sala o
	// aplica por applyChainHappeningLocked.
	Happening matchsession.ChainHappening
	// Denied é a ação só de teste, na fila, que perdeu o único teste: saiu da fila e a sala a
	// grava como cancelada pelo mestre (a causa "negado" é da Tarefa 10).
	Denied *action.Action
	// TestID é o teste acrescentado (Add), para a sala dar os leitores só a ele.
	TestID uuid.UUID
}

type ChainTestsUC struct{}

func NewChainTestsUC() *ChainTestsUC { return &ChainTestsUC{} }

// guard: só o mestre, e só com a partida aberta.
func (uc *ChainTestsUC) guard(s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID) error {
	if callerUUID != masterUUID {
		return ErrNotMatchMaster
	}
	if s.IsEnded() {
		return matchsession.ErrMatchEnded
	}
	return nil
}

func (uc *ChainTestsUC) Edit(
	s *matchsession.MatchSession, masterUUID, callerUUID, testID uuid.UUID, e matchsession.ChainTestEdit,
) (ChainChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return ChainChange{}, err
	}
	c, h, err := s.EditChainTest(testID, e)
	if err != nil {
		return ChainChange{}, err
	}
	return ChainChange{Chain: c, Happening: h}, nil
}

func (uc *ChainTestsUC) Remove(
	s *matchsession.MatchSession, masterUUID, callerUUID, testID uuid.UUID,
) (ChainChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return ChainChange{}, err
	}
	c, denied, h, err := s.RemoveChainTest(testID)
	if err != nil {
		return ChainChange{}, err
	}
	return ChainChange{Chain: c, Happening: h, Denied: denied}, nil
}

func (uc *ChainTestsUC) Add(
	s *matchsession.MatchSession, masterUUID, callerUUID, actionID uuid.UUID,
	subject skilltest.Subject, position int, e matchsession.ChainTestEdit,
) (ChainChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return ChainChange{}, err
	}
	c, ck, h, err := s.AddChainTest(actionID, subject, position, e)
	if err != nil {
		return ChainChange{}, err
	}
	return ChainChange{Chain: c, Happening: h, TestID: ck.ID}, nil
}

func (uc *ChainTestsUC) Reorder(
	s *matchsession.MatchSession, masterUUID, callerUUID, actionID uuid.UUID, order []skilltest.Step,
) (ChainChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return ChainChange{}, err
	}
	c, h, err := s.ReorderChain(actionID, order)
	if err != nil {
		return ChainChange{}, err
	}
	return ChainChange{Chain: c, Happening: h}, nil
}

var _ IChainTests = (*ChainTestsUC)(nil)
