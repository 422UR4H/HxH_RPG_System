package matchsession

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// Tirar um teste da corrente e pôr a mesma perícia (ou atributo) de volta não é uma re-rolagem
// (docs/game/combate/o-mestre.md, "Tirar não é jogar fora"). Os dados do teste retirado esperam
// aqui até o turno da ação fechar ou a ação sair sem fechamento.

// chainDiceKey diz de quem são os dados: a ação do turno e o personagem. A reação usa a ação a
// que responde, então trocar a reação sentada pela declarada, ou o alvo sair e voltar, não os
// perde.
type chainDiceKey struct {
	actionID, actorID uuid.UUID
	reaction          bool
}

func chainDiceKeyOf(a *action.Action) chainDiceKey {
	if a.ReactToID != uuid.Nil {
		return chainDiceKey{a.ReactToID, a.GetActorID(), true}
	}
	return chainDiceKey{actionID: a.GetID(), actorID: a.GetActorID()}
}

// parkChainDice guarda os dados de um teste que sai da corrente de a.
func (s *MatchSession) parkChainDice(a *action.Action, ck *skilltest.Check) {
	if ck.Attempts.IsEmpty() {
		return
	}
	if s.removedChainDice == nil {
		s.removedChainDice = map[chainDiceKey]map[string][]action.RollAttempts{}
	}
	k := chainDiceKeyOf(a)
	if s.removedChainDice[k] == nil {
		s.removedChainDice[k] = map[string][]action.RollAttempts{}
	}
	name := ck.Subject.Name()
	s.removedChainDice[k][name] = append(s.removedChainDice[k][name], ck.Attempts)
}

// takeChainDice devolve, e esquece, os dados do primeiro teste do mesmo assunto que saiu.
func (s *MatchSession) takeChainDice(a *action.Action, sub skilltest.Subject) (action.RollAttempts, bool) {
	parked := s.removedChainDice[chainDiceKeyOf(a)]
	name := sub.Name()
	if len(parked[name]) == 0 {
		return action.RollAttempts{}, false
	}
	dice := parked[name][0]
	parked[name] = parked[name][1:]
	return dice, true
}

// forgetChainDice esquece os dados guardados da ação e das reações a ela.
func (s *MatchSession) forgetChainDice(actionID uuid.UUID) {
	for k := range s.removedChainDice {
		if k.actionID == actionID {
			delete(s.removedChainDice, k)
		}
	}
}
