package service

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// ReturnedDamage registra a parte do soco devolvida por um alvo, já com o crítico do acerto.
type ReturnedDamage struct {
	Raw     int
	Defense RollOutcome
	Final   int
}

// ReturnResult reúne as perdas do atacante para uma única Tenacidade por golpe.
type ReturnResult struct {
	ActorID uuid.UUID
	Final   int
	Dies    bool
	Stun    *StunOutcome
}

// Cada origem lê seus próprios dados. A ordem de abertura só muda o residual.
func returnedDamage(in ResolveInput, actionID, actorID, sourceID uuid.UUID, raw int) *ReturnedDamage {
	effects := in.Effects[actorID]
	sum := statuseffect.Summarize(effects)
	blocked := defenseBlocked(sum)
	status := StatusRollOf(effects, statuseffect.Test{Skill: enum.Defense, Domains: []statuseffect.Domain{statuseffect.DomainDefense}, Reaction: statuseffect.ReactionDefense})
	status.AutoFail = status.AutoFail || blocked
	defense := RollCalculator{}.Derive(in.Rules, in.Turn.DiceFor(actionID).ReturnDefense(sourceID), RollInput{
		SkillName: enum.Defense.String(), SkillValue: skillValueOf(in.Sheets[actorID], enum.Defense.String()), Status: status,
	})
	return &ReturnedDamage{Raw: raw, Defense: defense, Final: max(0, raw-max(0, defense.Total))}
}

// A Tenacidade espera todas as Defesas. Um retorno inteiramente absorvido
// não pede dados e um golpe em vários alvos só produz um teste de quem bateu.
func (tr TurnResolver) resolveReturns(in ResolveInput, res *TurnResolution, actionID, actorID uuid.UUID) {
	total := ReturnResult{ActorID: actorID}
	for _, cr := range res.CharacterResults {
		if cr.Returned == nil {
			continue
		}
		total.Final += cr.Returned.Final
		res.Return = &total
	}
	if res.Return == nil || total.Final == 0 || len(res.DiceShort) > 0 {
		return
	}
	// Se o atacante também é alvo, a mesma ficha recebe um único teste para este golpe.
	damage := total.Final
	for i := range res.CharacterResults {
		cr := &res.CharacterResults[i]
		if cr.TargetID == actorID {
			damage += cr.EffectiveDamage
			cr.Stun = nil
			break
		}
	}
	sheet := in.Sheets[actorID]
	total.Dies = dies(sheet, damage, in.Effects[actorID])
	if total.Dies {
		return
	}
	stun := tr.deriveStun(in, actionID, actorID, sheet, damage)
	total.Stun = &stun
	res.DiceShort = noteShortage(res.DiceShort, DiceRef{ActionID: actionID, StunTarget: actorID}, stun.Roll.Short)
}
