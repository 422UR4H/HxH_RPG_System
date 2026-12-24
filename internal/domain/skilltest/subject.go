// Package skilltest é o domínio dos testes de perícia e de atributo pedidos pelo mestre: o que
// se testa, a dificuldade, o que a falha causa e o que cada leitor pode ver. Não faz I/O.
package skilltest

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

// Subject é o que o teste mede: uma perícia OU um atributo (exatamente um dos dois).
type Subject struct {
	Skill     enum.SkillName         // "" num teste de atributo
	Attribute enum.AttributeName     // "" num teste de perícia
	Face      statuseffect.TouchFace // só com Skill == enum.Tact; "" = toque
}

// ParseSubject valida o que veio do pedido: exatamente uma perícia ou um atributo, e a face só
// no Tato.
func ParseSubject(skill, attribute, face string) (Subject, error) {
	switch {
	case skill == "" && attribute == "":
		return Subject{}, ErrInvalidSubject
	case skill != "" && attribute != "":
		return Subject{}, errtext.Wrap(ErrInvalidSubject, "Escolha uma perícia ou um atributo, não os dois.")
	}
	var s Subject
	if skill != "" {
		name, err := enum.SkillNameFrom(skill)
		if err != nil {
			return Subject{}, errtext.Wrap(ErrInvalidSubject, "Essa perícia não existe.")
		}
		s.Skill = name
	} else {
		name, err := enum.AttributeNameFrom(attribute)
		if err != nil {
			return Subject{}, errtext.Wrap(ErrInvalidSubject, "Esse atributo não existe.")
		}
		s.Attribute = name
	}
	if face == "" {
		return s, nil
	}
	if s.Skill != enum.Tact {
		return Subject{}, errtext.Wrap(ErrInvalidSubject, "A face só existe no teste de Tato.")
	}
	f, err := statuseffect.ParseTouchFace(face)
	if err != nil {
		return Subject{}, errtext.Wrap(ErrInvalidSubject, "Essa face do Tato não existe.")
	}
	s.Face = f
	return s, nil
}

// Name é o nome do enum da perícia ou do atributo (o RollInput.SkillName).
func (s Subject) Name() string {
	if s.Skill != "" {
		return s.Skill.String()
	}
	return s.Attribute.String()
}

// CommitsBody diz se a queda neste teste abre a Guarda. Os sentidos são
// físicos para Debilitado, mas aqui só o equilíbrio compromete o corpo.
func (s Subject) CommitsBody() bool {
	if s.Attribute != "" {
		return statuseffect.AptitudeOfAttribute(s.Attribute) == statuseffect.AptitudePhysical
	}
	if _, sense := statuseffect.SenseOfSkill(s.Skill); sense {
		return s.Skill == enum.Tact && s.Face == statuseffect.FaceBalance
	}
	return statuseffect.AptitudeOfSkill(s.Skill) == statuseffect.AptitudePhysical
}

// StatusTest é o teste como a leitura dos status o enxerga.
func (s Subject) StatusTest() statuseffect.Test {
	return statuseffect.Test{Skill: s.Skill, Attribute: s.Attribute, Face: s.Face}
}

// DisplayMode é o que o mestre decide mostrar do teste (spec §4.1).
type DisplayMode string

const (
	DisplayExplicit  DisplayMode = "explicit"  // CD à vista desde o pedido
	DisplayAfterRoll DisplayMode = "afterRoll" // CD só depois da rolagem (padrão)
	DisplayHidden    DisplayMode = "hidden"    // total e passou/falhou, sem CD nem margem
	DisplaySecret    DisplayMode = "secret"    // só o mestre vê
)

// ParseDisplayMode lê o modo; vazio é o padrão (DisplayAfterRoll).
func ParseDisplayMode(s string) (DisplayMode, error) {
	switch m := DisplayMode(s); m {
	case "":
		return DisplayAfterRoll, nil
	case DisplayExplicit, DisplayAfterRoll, DisplayHidden, DisplaySecret:
		return m, nil
	}
	return "", ErrInvalidDisplayMode
}
