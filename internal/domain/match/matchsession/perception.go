package matchsession

import (
	"maps"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// PerceptionTarget descreve a casa vista por uma ficha. CanSee ignora o próprio
// Escondido. Difficulty é o total da Furtividade, antes da distância e da parede.
// A sessão inclui a ficha observada para considerar a Guarda particular.
type PerceptionTarget struct {
	CharacterID          uuid.UUID
	Difficulty, Distance int
	Wall, CanSee         bool
	Active, Best         bool
	Sense                enum.SkillName
}

func (s *MatchSession) PerceptionRules() skilltest.PerceptionRules {
	r := s.perceptionRules
	r.Senses = maps.Clone(r.Senses)
	return r
}

func (s *MatchSession) ValidatePerceptionRules(r skilltest.PerceptionRules) error {
	if s.ended {
		return ErrMatchEnded
	}
	if err := r.Validate(); err != nil {
		return err
	}
	for id := range r.Senses {
		if s.charSheets[id] == nil {
			return ErrCharSheetNotFound
		}
	}
	return nil
}

func (s *MatchSession) SetPerceptionRules(r skilltest.PerceptionRules) error {
	if err := s.ValidatePerceptionRules(r); err != nil {
		return err
	}
	r.Senses = maps.Clone(r.Senses)
	s.perceptionRules = r
	return nil
}

func locatingSubject(sense enum.SkillName) skilltest.Subject {
	sub := skilltest.Subject{Skill: sense}
	if sense == enum.Tact {
		sub.Face = statuseffect.FacePreemption
	}
	return sub
}

// SelectPerception escolhe antes da rolagem. Compara valores já descontados da
// dificuldade adicional. No empate preserva o primeiro com a menor desvantagem.
func (s *MatchSession) SelectPerception(id uuid.UUID, target PerceptionTarget, condition action.RollCondition) (skilltest.Subject, error) {
	if s.ended {
		return skilltest.Subject{}, ErrMatchEnded
	}
	sheet := s.charSheets[id]
	if sheet == nil {
		return skilltest.Subject{}, ErrCharSheetNotFound
	}
	if target.Distance < 0 || target.Sense != "" && !skilltest.IsLocatingSense(target.Sense) {
		return skilltest.Subject{}, skillTestInvalid("Confira a distância e o sentido da busca.")
	}
	preferred := target.Sense
	if preferred == "" {
		preferred = s.perceptionRules.Senses[id]
	}
	if preferred == "" {
		preferred = enum.Vision
	}
	sight := target.CanSee && !target.Wall
	if sight && !target.Best && preferred != skilltest.BestSense {
		return locatingSubject(preferred), nil
	}
	effects := s.defenseEffects(id, target.CharacterID)
	var best, first skilltest.Subject
	var value, disadvantage int
	for _, sense := range skilltest.LocatingSenses() {
		if sense == enum.Vision && !sight {
			continue
		}
		sub := locatingSubject(sense)
		if first.Skill == "" {
			first = sub
		}
		effect := statuseffect.RollEffectOf(effects, sub.StatusTest())
		if effect.AutoFail {
			continue
		}
		effective := skillValueOn(sheet, sense) + effect.Penalty + condition.Modifier - s.perceptionRules.Increase(sense, target.Distance, target.Wall)
		dis := max(0, -effect.Bias-condition.Bias)
		if best.Skill == "" || effective > value || effective == value && dis < disadvantage {
			best, value, disadvantage = sub, effective, dis
		}
	}
	// Todos anulados. Registrar a falha automática no primeiro sentido cabível,
	// sem pedir dados nem oferecer um grau ao mestre.
	if best.Skill == "" {
		return first, nil
	}
	return best, nil
}

// ResolvePerception conserva Attempts na edição e aceita os mesmos dados em
// várias comparações da mesma busca. O grau nunca concede acesso ao personagem.
func (s *MatchSession) ResolvePerception(c *skilltest.Check, target PerceptionTarget, now time.Time) (skilltest.Grade, error) {
	sub, err := s.SelectPerception(c.CharacterID, target, c.Condition)
	if err != nil {
		return skilltest.GradeNone, err
	}
	c.Subject = sub
	c.NoDifficulty = false
	c.Difficulty = skilltest.Difficulty{Value: target.Difficulty + s.perceptionRules.Increase(sub.Skill, target.Distance, target.Wall)}
	c.Display = skilltest.DisplaySecret
	c.Public = false
	s.readPerceptionCheck(c, target.CharacterID, !target.Active, now)
	return perceptionGrade(c, s.perceptionRules.Cuts), nil
}

func perceptionGrade(c *skilltest.Check, cuts [3]int) skilltest.Grade {
	if !c.Passed() {
		return skilltest.GradeNone
	}
	return skilltest.PerceptionGrade(c.Outcome.Total-c.Difficulty.Value, cuts)
}

// ResolveStealth produz a CD com o crítico já aplicado. Não há oposição nesta
// etapa e, por isso, nada passa para o próximo teste da corrente.
func (s *MatchSession) ResolveStealth(c *skilltest.Check, now time.Time) error {
	if s.ended {
		return ErrMatchEnded
	}
	if s.charSheets[c.CharacterID] == nil {
		return ErrCharSheetNotFound
	}
	c.Subject = skilltest.Subject{Skill: enum.Stealth}
	c.NoDifficulty = true
	c.Difficulty = skilltest.Difficulty{}
	c.Display = skilltest.DisplayAfterRoll
	c.Public = false
	s.readPerceptionCheck(c, uuid.Nil, false, now)
	return nil
}

func (s *MatchSession) readPerceptionCheck(c *skilltest.Check, opponent uuid.UUID, passive bool, now time.Time) {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	if c.ResolvedAt == nil {
		at := now.Truncate(time.Microsecond)
		c.ResolvedAt = &at
	}
	if c.Producer == "" {
		c.Producer = skilltest.ProducerSystem
	}
	s.rollPerception(c, opponent, passive)
}

// A leitura da finta e a de quem se esconde usam os efeitos do mesmo par.
// A própria Furtividade não tem oponente.
func (s *MatchSession) rollPerception(c *skilltest.Check, opponent uuid.UUID, passive bool) {
	effects := s.defenseEffects(c.CharacterID, opponent)
	test := c.Subject.StatusTest()
	out := s.deriveSkillTestReading(c, passive, 0, service.StatusRollOf(effects, test))
	c.Outcome = &out
	c.State = skilltest.StateRolled
	c.AutoFailKinds = nil
	if out.AutoFailed {
		c.AutoFailKinds = statuseffect.RollEffectOf(effects, test).AutoFailKinds
	}
}
