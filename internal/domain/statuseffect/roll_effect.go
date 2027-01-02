package statuseffect

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
)

// Test descreve um teste de dados para a leitura dos status: o que ele é, não como rola.
type Test struct {
	Skill enum.SkillName // "" quando não há perícia
	// Attribute é o atributo de um teste de atributo; "" quando o teste é de perícia ou de ação.
	Attribute enum.AttributeName
	// Face é a face do Tato num teste de Tato; "" = toque (os chamadores que não a informam
	// continuam lendo o Tato como toque).
	Face TouchFace
	// Domains são os conjuntos da ação em que o teste está; vazio quando não é teste de conjunto
	// (velocidade de ação, skills[]). O repelir é o único teste em dois: ataque E defesa (R1).
	Domains  []Domain
	Reaction Reaction // "" quando não é reação
}

// RollEffect é o que os status de um personagem fazem a UM teste. Penalty é assinado: a
// penalidade de 3 entra como -3 (quem consome soma ao modificador); Bias é negativo para
// desvantagem.
type RollEffect struct {
	Bias, Penalty int
	AutoFail      bool
	RolledOnly    bool
	Kinds         []Kind // efeitos que contribuíram, ordenados e sem repetição
	// AutoFailKinds são só os efeitos cuja peça de falha automática alcançou o teste (ordenados e
	// sem repetição): quem causou o "falhou automaticamente", sem os que só pesam no teste.
	AutoFailKinds []Kind
	// AutoFailEffectIDs identifica cada efeito causador, mesmo quando vários têm o mesmo tipo.
	AutoFailEffectIDs []uuid.UUID
}

// RollEffectOf soma as peças de todos os efeitos que alcançam o teste. Não lê as restrições
// "forbidden": o bloqueio é do Summarize.
//
// R4 — um status pesa uma vez só no mesmo teste, pelos conjuntos: a lista de conjuntos de um
// efeito (Visão anulada: ataque, defesa e esquiva; Tato no equilíbrio: os quatro; Lesionado: um
// por conjunto lesionado) diz até onde ele alcança, não quanto pesa. Num teste em dois conjuntos
// (o repelir) as peças de conjunto do MESMO efeito contam uma vez, pela maior desvantagem e pela
// maior penalidade entre elas. Efeitos diferentes continuam somando, e as peças dos outros
// escopos (aptidão, sentido, atributos) e as de reação seguem como antes.
func RollEffectOf(effects []Effect, t Test) RollEffect {
	var r RollEffect
	apt := AptitudeOfSkill(t.Skill)
	if t.Skill == "" {
		apt = AptitudeOfAttribute(t.Attribute)
	}
	attr := AttributeOfSkill(t.Skill)
	if t.Skill == "" {
		attr = t.Attribute
	}
	sense, isSense := SenseOfSkill(t.Skill)
	for _, e := range effects {
		var domainHit bool
		var disadvantage int
		var domainDis, domainPen int
		for _, p := range e.Pieces() {
			switch p.Kind {
			case PieceTestPenalty:
				if p.Scope.Domain != "" {
					if slices.Contains(t.Domains, p.Scope.Domain) {
						domainHit = true
						domainDis = max(domainDis, p.Disadvantage)
						domainPen = max(domainPen, p.Penalty)
					}
					continue
				}
				if scopeReaches(p.Scope, apt, attr, sense, isSense, t.Face) {
					disadvantage = max(disadvantage, p.Disadvantage)
					r.Penalty -= p.Penalty
					r.Kinds = addKind(r.Kinds, e.Kind)
				}
			case PieceAutoFail:
				if senseReaches(p.Scope, sense, isSense, t.Face) {
					r.AutoFail = true
					r.Kinds = addKind(r.Kinds, e.Kind)
					r.AutoFailKinds = addKind(r.AutoFailKinds, e.Kind)
					if e.ID != uuid.Nil {
						r.AutoFailEffectIDs = append(r.AutoFailEffectIDs, e.ID)
					}
				}
			case PieceReactionRestricted:
				if t.Reaction == "" || p.Reaction != t.Reaction {
					continue
				}
				switch p.Restriction {
				case RestrictionDisadvantage:
					disadvantage = max(disadvantage, 1)
					r.Kinds = addKind(r.Kinds, e.Kind)
				case RestrictionRolledOnly:
					r.RolledOnly = true
					r.Kinds = addKind(r.Kinds, e.Kind)
				}
			}
		}
		// Um teste de percepção num escape recebe a desvantagem da Guarda uma única vez.
		r.Bias -= disadvantage
		if domainHit {
			r.Bias -= domainDis
			r.Penalty -= domainPen
			r.Kinds = addKind(r.Kinds, e.Kind)
		}
	}
	return r
}

// scopeReaches diz se um escopo que não é de conjunto alcança o teste (os de conjunto são lidos
// à parte, uma vez por efeito — R4 em RollEffectOf).
func scopeReaches(s Scope, apt Aptitude, attr enum.AttributeName, sense Sense, isSense bool, face TouchFace) bool {
	switch {
	case s.Perception:
		return sense == SenseVision || sense == SenseHearing || sense == SenseSmell ||
			sense == SenseTact && (face == FacePreemption || face == FaceBalance)
	case s.Aptitude != "":
		return s.Aptitude == apt
	case s.Sense != "":
		return senseReaches(s, sense, isSense, face)
	case len(s.Attributes) > 0:
		return attr != "" && slices.Contains(s.Attributes, attr)
	}
	return false
}

// senseReaches diz se o escopo de sentido alcança a perícia do teste. No Tato o escopo carrega a
// face que afeta e vale a face do teste (spec §16.4 item 38; "" = toque); um escopo sem face (o
// Atordoado trava o Tato inteiro) vale para qualquer uma.
func senseReaches(s Scope, sense Sense, isSense bool, face TouchFace) bool {
	if s.Sense == "" || !isSense || s.Sense != sense {
		return false
	}
	if s.Sense != SenseTact || s.Face == "" {
		return true
	}
	if face == "" {
		face = FaceTouch
	}
	return s.Face == face
}

// AptitudeOfSkill diz a aptidão que pesa sobre a perícia: as do conjunto espiritual são
// espirituais; qualquer outra é física (não há perícia mental); sem perícia, sem aptidão.
func AptitudeOfSkill(s enum.SkillName) Aptitude {
	switch s {
	case "":
		return ""
	case enum.Focus, enum.WillPower, enum.SelfKnowledge, enum.Coa, enum.Mop, enum.Aop:
		return AptitudeSpiritual
	}
	return AptitudePhysical
}

// AttributeOfSkill diz o atributo da perícia, pelos grupos de enum/skill_name.go; sem perícia,
// sem atributo.
func AttributeOfSkill(s enum.SkillName) enum.AttributeName {
	switch s {
	case enum.Vitality, enum.Energy, enum.Defense:
		return enum.Resistance
	case enum.Force, enum.Grab, enum.Charge:
		return enum.Strength
	case enum.Quickness, enum.Accelerate, enum.Brake:
		return enum.Agility
	case enum.Legerity, enum.Repel, enum.Feint:
		return enum.Celerity
	case enum.Acrobatics, enum.Evasion, enum.Sneak:
		return enum.Flexibility
	case enum.Reflex, enum.Accuracy, enum.Stealth:
		return enum.Dexterity
	case enum.Vision, enum.Hearing, enum.Smell, enum.Tact, enum.Taste:
		return enum.Sense
	case enum.Heal, enum.Breath, enum.Tenacity:
		return enum.Constitution
	case enum.Focus, enum.WillPower, enum.SelfKnowledge:
		return enum.Flame
	case enum.Coa, enum.Mop, enum.Aop:
		return enum.Conscience
	}
	return ""
}

// AptitudeOfAttribute diz a aptidão que pesa sobre o atributo: os oito físicos são físicos, os
// quatro mentais são mentais, Chama e Consciência são espirituais; fora disso, sem aptidão.
func AptitudeOfAttribute(a enum.AttributeName) Aptitude {
	switch a {
	case enum.Resistance, enum.Strength, enum.Agility, enum.Celerity,
		enum.Flexibility, enum.Dexterity, enum.Sense, enum.Constitution:
		return AptitudePhysical
	case enum.Resilience, enum.Adaptability, enum.Judgment, enum.Creativity:
		return AptitudeMental
	case enum.Flame, enum.Conscience:
		return AptitudeSpiritual
	}
	return ""
}

// SenseOfSkill devolve o sentido de uma perícia de sentido.
func SenseOfSkill(s enum.SkillName) (Sense, bool) {
	for _, sn := range []Sense{SenseVision, SenseHearing, SenseSmell, SenseTact, SenseTaste} {
		if sn.Skill() == s {
			return sn, true
		}
	}
	return "", false
}
