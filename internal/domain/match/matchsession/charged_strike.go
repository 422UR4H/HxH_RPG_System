package matchsession

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

const (
	chargeAttack = "A carga exige um ataque corpo a corpo sem agarrão ou carga antiga."
	chargeOnce   = "Só cabe uma carga por ataque."
	chargeOrder  = "A carga deve ser o último teste antes do ataque."
	chargeSkill  = "Declare a carga em um teste de Carga sem efeito de status como alvo."
	chargeRange  = "Escolha uma carga de 1 até o valor de Carga mais 10."
	chargeFixed  = "A carga declarada fixa a perícia, a CD e a regra de queda."
)

func meleeStrike(a *action.Action) bool {
	if a.Attack == nil || a.ReactToID != uuid.Nil || a.Attack.Grab != "" || a.Attack.Charge != nil {
		return false
	}
	if a.Attack.Weapon == nil {
		return true
	}
	switch *a.Attack.Weapon {
	case enum.ThrowingDagger, enum.ThrowingAxe, enum.ThrowingHammer, enum.Bow, enum.Longbow, enum.Crossbow, enum.Ak47, enum.Ar15, enum.MachineGun, enum.Pistol38, enum.Rifle, enum.Uzi, enum.Bomb:
		return false
	}
	return slices.Contains(enum.GetAllWeaponNames(), *a.Attack.Weapon)
}

func (s *MatchSession) validateCharge(a *action.Action, sub skilltest.Subject, against uuid.UUID, points int) error {
	if !meleeStrike(a) {
		return chainInvalid(chargeAttack)
	}
	if sub.Skill != enum.Charge || against != uuid.Nil {
		return chainInvalid(chargeSkill)
	}
	sheet := s.charSheets[a.GetActorID()]
	if sheet == nil || points < 1 || points > skillValueOn(sheet, enum.Charge)+s.statusRoll(a.GetActorID(), sub.StatusTest()).Penalty+10 {
		return chainInvalid(chargeRange)
	}
	return nil
}

// A ordem ignora movimento e interação, que não recebem a margem.
func validateChargeOrder(steps []skilltest.Step, charged func(uuid.UUID) bool) error {
	pending, seen, attacked := false, false, false
	for _, st := range steps {
		switch st.Kind {
		case skilltest.StepTest:
			if charged(st.TestID) {
				if seen {
					return chainInvalid(chargeOnce)
				}
				if attacked {
					return chainInvalid(chargeOrder)
				}
				seen, pending = true, true
			} else if pending {
				return chainInvalid(chargeOrder)
			}
		case skilltest.StepAttack:
			attacked, pending = true, false
		}
	}
	if pending {
		return chainInvalid(chargeOrder)
	}
	return nil
}

func (s *MatchSession) planCharge(a *action.Action, p *chainPlan, points []*int) error {
	if len(points) > len(p.subjects) {
		return chainInvalid(chargeSkill)
	}
	for i, v := range points {
		if v == nil {
			continue
		}
		if p.chargePoints != 0 {
			return chainInvalid(chargeOnce)
		}
		if err := s.validateCharge(a, p.subjects[i], p.against[i], *v); err != nil {
			return err
		}
		p.chargeIndex, p.chargePoints = i, *v
	}
	return nil
}

func (p *chainPlan) validateChargeOrder() error {
	if p.chargePoints == 0 {
		return nil
	}
	last := -1
	for _, st := range p.steps {
		if st.Kind == skilltest.StepTest {
			last = st.Test
		}
		if st.Kind == skilltest.StepAttack && last == p.chargeIndex {
			return nil
		}
	}
	return chainInvalid(chargeOrder)
}

func (s *MatchSession) prepareChainCheck(ck *skilltest.Check, points int) {
	if points == 0 {
		ck.Attempts = service.RollCalculator{}.Roll(s.rules, s.rollSource)
		return
	}
	// Só pede os dados se a perícia sozinha não alcançar a CD.
	ck.ChargePoints = points
	ck.NoDifficulty = false
	ck.Difficulty = skilltest.Difficulty{Value: points + 10}
}

func (s *MatchSession) deriveCharge(ck *skilltest.Check, bonus int) service.RollOutcome {
	status := s.skillTestReading(ck)
	value := skillValueOn(s.charSheets[ck.CharacterID], enum.Charge)
	base := value + status.Penalty
	if !status.AutoFail && base >= ck.Difficulty.Value {
		// A margem anterior pode gastar a sobra, mas só o mestre pode tirar o sucesso garantido.
		total := max(ck.Difficulty.Value, base+bonus) + ck.Condition.Modifier
		return service.RollOutcome{SkillName: enum.Charge.String(), SkillValue: value, Modifier: total - value, Total: total}
	}
	return s.deriveSkillTestReading(ck, false, bonus, status)
}

func syncStrikeSpeed(a *action.Action, c *skilltest.Chain) {
	if c == nil {
		return
	}
	for _, t := range c.Tests {
		if t.ChargePoints == 0 {
			continue
		}
		a.Chain.ChargePoints = t.ChargePoints
		a.Chain.ChargeBonus = t.ChargeBonus
		a.Chain.ChargeShortfall = t.ChargeShortfall
		if t.State == skilltest.StateRolled {
			t.StrikeSpeed = a.Speed.Result + t.ChargeBonus
		}
		a.Chain.StrikeSpeed = t.StrikeSpeed
		return
	}
}

// A releitura por status pode mudar a Carga mesmo sem alterar a Guarda.
// A sala precisa anunciar o resultado novo também nesse caso.
func strikeReading(c *skilltest.Chain) (reading struct {
	total, bias, modifier int
	rolled, failed        bool
}) {
	for _, t := range c.Tests {
		if t.ChargePoints > 0 && t.Outcome != nil {
			o := t.Outcome
			reading.total, reading.bias, reading.modifier = o.Total, o.Bias, o.Modifier
			reading.rolled, reading.failed = true, o.AutoFailed
			break
		}
	}
	return
}
