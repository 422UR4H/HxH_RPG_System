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

// ReturnResult reúne as perdas do atacante para uma única Tenacidade no turno.
type ReturnResult struct {
	ActorID uuid.UUID
	Final   int
	Dies    bool
	Stun    *StunOutcome
}

// Cada origem lê seus próprios dados. A ordem de abertura só muda o residual.
func returnedDamage(in ResolveInput, actorID, sourceID uuid.UUID, raw int) *ReturnedDamage {
	effects := in.Effects[actorID]
	sum := statuseffect.Summarize(effects)
	blocked := sum.CannotReact || len(sum.LockedDomains[statuseffect.DomainDefense]) > 0 || len(sum.ForbiddenReactions[statuseffect.ReactionDefense]) > 0
	status := StatusRollOf(effects, statuseffect.Test{Skill: enum.Defense, Domains: []statuseffect.Domain{statuseffect.DomainDefense}, Reaction: statuseffect.ReactionDefense})
	status.AutoFail = status.AutoFail || blocked
	defense := RollCalculator{}.Derive(in.Rules, in.Turn.ReturnDefense(sourceID), RollInput{
		SkillName: enum.Defense.String(), SkillValue: skillValueOf(in.Sheets[actorID], enum.Defense.String()), Status: status,
	})
	return &ReturnedDamage{Raw: raw, Defense: defense, Final: max(0, raw-max(0, defense.Total))}
}

// A Tenacidade espera todas as Defesas. Um retorno inteiramente absorvido
// não pede dados e um golpe em vários alvos só produz um teste de quem bateu.
func (tr TurnResolver) resolveReturns(in ResolveInput, res *TurnResolution, actorID uuid.UUID) {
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
	// Se o atacante também é alvo, a mesma ficha recebe um único teste no turno.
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
	stun := tr.deriveStun(in, actorID, sheet, damage)
	total.Stun = &stun
	res.DiceShort = noteShortage(res.DiceShort, DiceRef{StunTarget: actorID}, stun.Roll.Short)
}
