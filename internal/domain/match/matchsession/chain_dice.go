package matchsession

import (
	"slices"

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

// parkedDice são os dados de um teste que saiu e todo assunto que ele teve: o mestre pode ter
// trocado a perícia antes de tirá-lo, e recolocar a de origem também não rola de novo.
type parkedDice struct {
	subjects []string
	attempts action.RollAttempts
}

// parkChainTests guarda os dados de todo teste da corrente de a, que vai sair do turno.
func (s *MatchSession) parkChainTests(a *action.Action) {
	if c := s.chains[a.GetID()]; c != nil {
		for _, ck := range c.Tests {
			s.parkChainDice(a, ck)
		}
	}
}

// parkChainDice guarda os dados de um teste que sai da corrente de a.
func (s *MatchSession) parkChainDice(a *action.Action, ck *skilltest.Check) {
	if ck.Attempts.IsEmpty() {
		return
	}
	if s.removedChainDice == nil {
		s.removedChainDice = map[chainDiceKey][]parkedDice{}
	}
	names := []string{ck.Subject.Name()}
	for _, sub := range ck.PastSubjects {
		names = append(names, sub.Name())
	}
	k := chainDiceKeyOf(a)
	s.removedChainDice[k] = append(s.removedChainDice[k], parkedDice{subjects: names, attempts: ck.Attempts})
}

// takeChainDice devolve, e esquece, os dados do primeiro teste do mesmo assunto que saiu.
func (s *MatchSession) takeChainDice(a *action.Action, sub skilltest.Subject) (action.RollAttempts, bool) {
	k := chainDiceKeyOf(a)
	parked := s.removedChainDice[k]
	i := slices.IndexFunc(parked, func(p parkedDice) bool { return slices.Contains(p.subjects, sub.Name()) })
	if i < 0 {
		return action.RollAttempts{}, false
	}
	dice := parked[i].attempts
	s.removedChainDice[k] = slices.Delete(slices.Clone(parked), i, i+1)
	return dice, true
}

// unparkChainTests esquece os dados guardados dos testes de c, que voltou ao turno com eles: os
// mesmos dados não servem a dois testes.
func (s *MatchSession) unparkChainTests(a *action.Action, c *skilltest.Chain) {
	if c == nil {
		return
	}
	k := chainDiceKeyOf(a)
	parked := slices.Clone(s.removedChainDice[k])
	for _, ck := range c.Tests {
		i := slices.IndexFunc(parked, func(p parkedDice) bool {
			return slices.Contains(p.subjects, ck.Subject.Name()) && slices.Equal(p.attempts.Primary, ck.Attempts.Primary)
		})
		if i >= 0 {
			parked = slices.Delete(parked, i, i+1)
		}
	}
	if len(parked) == 0 {
		delete(s.removedChainDice, k)
		return
	}
	s.removedChainDice[k] = parked
}

// forgetChainDice esquece os dados guardados da ação e das reações a ela.
func (s *MatchSession) forgetChainDice(actionID uuid.UUID) {
	for k := range s.removedChainDice {
		if k.actionID == actionID {
			delete(s.removedChainDice, k)
		}
	}
}
