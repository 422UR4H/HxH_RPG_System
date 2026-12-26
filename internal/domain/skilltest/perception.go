package skilltest

import (
	"math"
	"math/bits"
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/google/uuid"
)

// Grade é uma sugestão privada ao mestre. Nem o último grau revela a peça sozinho.
type Grade string

const (
	GradeNone      Grade = "none"
	GradePresence  Grade = "presence"
	GradeDirection Grade = "direction"
	GradeDistance  Grade = "distance"
	GradeExact     Grade = "exact"
)

func PerceptionGrade(margin int, cuts [3]int) Grade {
	switch {
	case margin < 0:
		return GradeNone
	case margin < cuts[0]:
		return GradePresence
	case margin < cuts[1]:
		return GradeDirection
	case margin < cuts[2]:
		return GradeDistance
	default:
		return GradeExact
	}
}

// LocatingSenses também fixa a ordem do desempate. Tato vale apenas na preempção.
func LocatingSenses() [4]enum.SkillName {
	return [4]enum.SkillName{enum.Vision, enum.Hearing, enum.Smell, enum.Tact}
}

func IsLocatingSense(sense enum.SkillName) bool {
	senses := LocatingSenses()
	return slices.Contains(senses[:], sense)
}

// BestSense só vale como preferência do mestre. Uma busca indica uma perícia concreta.
const BestSense enum.SkillName = "best"

// PerceptionRules segue a ordem de LocatingSenses. A parede sempre impede a Visão,
// por isso Walls começa na Audição. O primeiro corte, zero, é fixo e não vem em Cuts.
type PerceptionRules struct {
	Cuts   [3]int
	Steps  [4]int
	Walls  [3]int
	Senses map[uuid.UUID]enum.SkillName
}

func DefaultPerceptionRules() PerceptionRules {
	return PerceptionRules{Cuts: [3]int{5, 10, 15}, Steps: [4]int{2, 3, 4, 6}, Walls: [3]int{10, 5, 10}, Senses: make(map[uuid.UUID]enum.SkillName)}
}

var ErrInvalidPerceptionRules = errtext.Sentence("Confira as regras de percepção da partida.")

func (r PerceptionRules) Validate() error {
	if r.Cuts[0] <= 0 || r.Cuts[0] >= r.Cuts[1] || r.Cuts[1] >= r.Cuts[2] || r.Cuts[2] > math.MaxInt32 {
		return errtext.Wrap(ErrInvalidPerceptionRules, "Escolha três cortes positivos em ordem crescente.")
	}
	for _, n := range slices.Concat(r.Steps[:], r.Walls[:]) {
		if n < 0 || n > math.MaxInt32 {
			return errtext.Wrap(ErrInvalidPerceptionRules, "Use valores não negativos para distância e parede.")
		}
	}
	for id, sense := range r.Senses {
		if id == uuid.Nil || (!IsLocatingSense(sense) && sense != BestSense) {
			return errtext.Wrap(ErrInvalidPerceptionRules, "Confira a ficha e o sentido escolhido.")
		}
	}
	return nil
}

// Increase soma uma vez por duplicação completa da distância e uma vez pela parede.
// A seleção de sentido já descartou a Visão quando não há linha de visão.
func (r PerceptionRules) Increase(sense enum.SkillName, distance int, wall bool) int {
	senses := LocatingSenses()
	i := slices.Index(senses[:], sense)
	if i < 0 {
		return 0
	}
	increase := (bits.Len(uint(max(distance, 1))) - 1) * r.Steps[i]
	if wall && i > 0 {
		increase += r.Walls[i-1]
	}
	return increase
}
