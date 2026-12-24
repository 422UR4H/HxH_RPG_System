package matchsession

import (
	"log"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// deriveCheck deriva um teste e, se faltarem dados para o viés que ele lê (Short), tira só
// os que faltam, uma vez (RollCalculator.TopUp), e deriva de novo. É assim que um teste
// passivo vira rolado no primeiro viés — "se pôs vantagem, é rolado" (decisão do dono,
// 2026-10-12) — e que um viés que cresce ganha seus extras. As velocidades e skills[] pedem
// aqui (deriveSpeeds, deriveSkills); os testes que o resolvedor lê pedem por TurnResolution.DiceShort
// (drawShortDice).
//
// Nunca é uma nova rolagem: o que caiu fica, então tirar o viés e pô-lo de volta lê os mesmos
// dados. É a mesma regra que applySkillEdit já segue para uma perícia que não existia.
func (s *MatchSession) deriveCheck(rc *action.RollCheck, in service.RollInput) service.RollOutcome {
	calc := service.RollCalculator{}
	out := calc.Derive(s.rules, rc.Attempts, in)
	if out.Short > 0 {
		calc.TopUp(s.rules, &rc.Attempts, out.Short, s.rollSource)
		out = calc.Derive(s.rules, rc.Attempts, in)
	}
	return out
}

// drawShortDice tira, uma vez, os dados que a resolução disse faltar, cada um no teste vivo
// que a falta endereça — o mesmo endereço do edit_action (actionOnTurn + resolveRollCheck;
// "defense" numa reação que mantém a padrão cria a DefaultDefense). Um endereço que não se
// encontra é um defeito do resolvedor: fica no log, e a segunda resolução o informa de novo.
func (s *MatchSession) drawShortDice(t *turn.Turn, short []service.DiceShortage) {
	calc := service.RollCalculator{}
	for _, ds := range short {
		if ds.Ref.GrabTarget != uuid.Nil {
			calc.TopUp(s.rules, t.GrabAttemptsRef(ds.Ref.GrabTarget, ds.Ref.GrabRoll), ds.Need, s.rollSource)
			continue
		}
		if ds.Ref.ReturnSource != uuid.Nil {
			calc.TopUp(s.rules, t.DiceForRef(ds.Ref.ActionID).ReturnDefenseRef(ds.Ref.ReturnSource), ds.Need, s.rollSource)
			continue
		}
		if ds.Ref.StunTarget != uuid.Nil {
			// O teste de atordoamento depois do dano guarda os dados no turno, por alvo.
			calc.TopUp(s.rules, t.DiceForRef(ds.Ref.ActionID).StunAttemptsRef(ds.Ref.StunTarget), ds.Need, s.rollSource)
			continue
		}
		a, err := s.actionOnTurn(t, ds.Ref.ActionID)
		if err != nil {
			log.Printf("matchsession: falta de dados numa ação fora do turno %s: %+v: %v", t.GetID(), ds, err)
			continue
		}
		rc, err := resolveRollCheck(a, action.ConditionEdit{Field: ds.Ref.Field, SkillName: ds.Ref.SkillName})
		if err != nil {
			log.Printf("matchsession: falta de dados num teste que a ação não tem: %+v: %v", ds, err)
			continue
		}
		if dice := passiveDiceRef(t, a, rc); dice != nil {
			// A falta foi calculada sobre a reação atual. Outra reação do mesmo
			// alvo pode já ter tirado o conjunto e parte ou todos os extras.
			if dice.IsEmpty() {
				*dice = rc.Attempts
			}
			need := ds.Need + len(rc.Attempts.Primary) + len(rc.Attempts.Extra)
			calc.TopUp(s.rules, dice, need-len(dice.Primary)-len(dice.Extra), s.rollSource)
			rc.Attempts = *dice
			continue
		}
		calc.TopUp(s.rules, &rc.Attempts, ds.Need, s.rollSource)
	}
}

// passiveDiceRef é onde o turno guarda, por alvo, os dados de uma passiva da reação padrão: a
// Defesa padrão (em toda reação que a mantém) e a esquiva por reflexo (só na padrão; as outras
// reações declaram a própria esquiva). A reação que sai — o mestre trocou o alvo, um status a
// impediu — e volta lê os mesmos dados. nil = os dados são da própria reação.
func passiveDiceRef(t *turn.Turn, a *action.Action, rc *action.RollCheck) *action.RollAttempts {
	switch {
	case rc == a.DefaultDefense:
		return t.DiceForRef(a.ReactToID).DefaultDefenseRef(a.GetActorID())
	case a.ReactionKind == action.ReactDefault && a.Dodge != nil && rc == &a.Dodge.RollCheck:
		return t.DiceForRef(a.ReactToID).DefaultDodgeRef(a.GetActorID())
	}
	return nil
}
