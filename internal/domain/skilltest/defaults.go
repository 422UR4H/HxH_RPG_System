package skilltest

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

// A tabela da §16 (L1) mora só aqui, para ser fácil de mudar: o que, por padrão, NÃO é público.
// Perceber (os quatro sentidos e o Tato em toque e preempção) entrega se há algo a perceber;
// Autoconhecimento e os atributos mentais acontecem por dentro.
var (
	privateSkills     = []enum.SkillName{enum.Vision, enum.Hearing, enum.Smell, enum.Taste, enum.SelfKnowledge}
	privateAttributes = []enum.AttributeName{enum.Resilience, enum.Adaptability, enum.Judgment, enum.Creativity}
	privateTactFaces  = []statuseffect.TouchFace{statuseffect.FaceTouch, statuseffect.FacePreemption}
)

// PrivateSubjects é a tabela de assuntos que vêm com "Público" desligado.
type PrivateSubjects struct {
	Skills     []enum.SkillName
	Attributes []enum.AttributeName
	TactFaces  []statuseffect.TouchFace // só valem para a perícia Tato
}

// PrivateByDefault devolve uma cópia da tabela (o mestre a recebe para mostrar o padrão).
func PrivateByDefault() PrivateSubjects {
	return PrivateSubjects{
		Skills:     append([]enum.SkillName(nil), privateSkills...),
		Attributes: append([]enum.AttributeName(nil), privateAttributes...),
		TactFaces:  append([]statuseffect.TouchFace(nil), privateTactFaces...),
	}
}

// PublicByDefault diz se a marca "Público" vem ligada quando o pedido não a traz: desligada se o
// assunto está na tabela ou se a falha aplica um status escondido por padrão (o teste
// entregaria o status).
func PublicByDefault(s Subject, failureKinds []statuseffect.Kind) bool {
	for _, k := range failureKinds {
		if !k.PublicByDefault() {
			return false
		}
	}
	switch {
	case s.Skill == enum.Tact:
		face := s.Face
		if face == "" {
			face = statuseffect.FaceTouch
		}
		return !slices.Contains(privateTactFaces, face)
	case s.Skill != "":
		return !slices.Contains(privateSkills, s.Skill)
	}
	return !slices.Contains(privateAttributes, s.Attribute)
}
