package service

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// GrabOutcome separa a vitória na disputa da aplicação de um novo Preso.
type GrabOutcome struct {
	Contact, Held                             bool
	ApplyRestraint, AlreadyRestrained, Vetoed bool
	Grab, Resistance, Defense                 RollOutcome
	ResistanceSkill                           string
}

// ResolveGrab favorece quem agarra no empate. Só a diferença positiva esmaga.
func ResolveGrab(grab, resistance, defense int) (held bool, damage int) {
	return grab >= resistance, max(0, grab-resistance-max(0, defense))
}

func defenseBlocked(sum statuseffect.Summary) bool {
	return sum.CannotReact || len(sum.LockedDomains[statuseffect.DomainDefense]) > 0 || len(sum.ForbiddenReactions[statuseffect.ReactionDefense]) > 0
}

func resolveGrabStep(in ResolveInput, a action.Action, r *action.Action, cr *CharacterResult, short []DiceShortage) []DiceShortage {
	id := cr.TargetID
	g := &GrabOutcome{Contact: !cr.Avoided}
	cr.Grab = g
	if !g.Contact || len(short) > 0 {
		return short
	}
	roll := func(check turn.GrabCheck, who uuid.UUID, skill enum.SkillName, status StatusRoll, passive bool, condition *action.RollCondition) RollOutcome {
		out := (RollCalculator{}).Derive(in.Rules, in.Turn.GrabAttempts(id, check), RollInput{
			SkillName: skill.String(), SkillValue: skillValueOf(in.Sheets[who], skill.String()), Status: status, Passive: passive, Condition: condition,
		})
		short = noteShortage(short, DiceRef{GrabTarget: id, GrabRoll: check}, out.Short)
		return out
	}
	actor := a.GetActorID()
	g.Grab = roll(turn.GrabRoll, actor, enum.Grab, StatusRollOf(in.Effects[actor], statuseffect.Test{Skill: enum.Grab, Domains: []statuseffect.Domain{statuseffect.DomainAttack}}), false, nil)
	effects := in.Effects[id]
	sum := statuseffect.Summarize(effects)
	dead := false
	// A paralisia parcial deixa as reações das partes livres. Sem esquiva
	// nem Defesa, a sessão já senta a reação "Não fazer nada".
	blocked := sum.CannotReact || cr.ReactionKind == string(action.ReactNothing)
	for _, e := range effects {
		if e.Kind == statuseffect.KindDead {
			dead = true
		}
		if e.Kind == statuseffect.KindRestrained {
			g.AlreadyRestrained = true
		}

	}
	if !blocked {
		skill := enum.Force
		passive := r == nil || r.ReactionKind.IsPassive()
		if !passive {
			skill = skillNameOf(r.GrabResistance)
		}
		g.ResistanceSkill = skill.String()
		status := StatusRollOf(effects, statuseffect.Test{Skill: skill})
		if passive {
			// L7 fixa o valor base sem dado mesmo se houver viés.
			status.Bias = 0
			status.RolledOnly = false
		}
		g.Resistance = roll(turn.ResistanceRoll, id, skill, status, passive, nil)
	}
	if len(short) > 0 {
		return short
	}
	cr.RawDamage = max(0, g.Grab.Total-g.Resistance.Total)
	if cr.RawDamage > 0 && !defenseBlocked(sum) {
		var condition *action.RollCondition
		if r != nil && r.DefaultDefense != nil {
			condition = r.DefaultDefense.Context.Condition
		}
		status := StatusRollOf(effects, statuseffect.Test{Skill: enum.Defense, Domains: []statuseffect.Domain{statuseffect.DomainDefense}, Reaction: statuseffect.ReactionDefense})
		// A prévia já considera a Guarda que a quebra vai abrir.
		if r != nil && r.Chain.Skipped {
			status.RolledOnly = true
		}
		g.Defense = roll(turn.CrushDefenseRoll, id, enum.Defense, status, true, condition)
		if len(short) > 0 {
			return short
		}
	}
	cr.Defense = g.Defense
	cr.DefenseApplied = max(0, g.Defense.Total)
	held, damage := ResolveGrab(g.Grab.Total, g.Resistance.Total, cr.DefenseApplied)
	g.Held = held
	g.Vetoed = a.Attack.VetoRestraint
	cr.EffectiveDamage = in.Rules.CriticalDamage(damage, cr.Hit.IsCritical)
	cr.CriticalDamage = cr.Hit.IsCritical && damage > 0
	g.ApplyRestraint = held && !dead && !g.AlreadyRestrained && !g.Vetoed && !dies(in.Sheets[id], cr.EffectiveDamage, effects)
	return short
}
