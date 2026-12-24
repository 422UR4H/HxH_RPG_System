package matchsession

import "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"

// Depois do fechamento nenhuma ação nova pode reutilizar o id do golpe.
// Só o teste de descarte precisa observar a memória desse id.
func (s *MatchSession) HasParkedChainDiceForTest(a *action.Action) bool {
	_, ok := s.removedChainDice[chainDiceKeyOf(a)]
	return ok
}
