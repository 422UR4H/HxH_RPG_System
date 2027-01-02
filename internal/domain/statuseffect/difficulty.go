package statuseffect

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
)

// Restraint diz por quem o Preso está preso: um personagem (um agarrão) ou uma coisa (rede,
// escombros, fios, correntes).
type Restraint string

const (
	RestraintCharacter Restraint = "character"
	RestraintThing     Restraint = "thing"
)

func ParseRestraint(s string) (Restraint, error) {
	switch v := Restraint(s); v {
	case RestraintCharacter, RestraintThing:
		return v, nil
	}
	return "", errtext.Wrap(ErrInvalidParams, "Esse tipo de Preso não existe.")
}

// DifficultyDisplay diz quem vê a CD da coisa que prende.
type DifficultyDisplay string

const (
	DisplayExplicit  DifficultyDisplay = "explicit"
	DisplayAfterRoll DifficultyDisplay = "afterRoll"
	DisplayHidden    DifficultyDisplay = "hidden"
)

func ParseDifficultyDisplay(s string) (DifficultyDisplay, error) {
	switch v := DifficultyDisplay(s); v {
	case DisplayExplicit, DisplayAfterRoll, DisplayHidden:
		return v, nil
	}
	return "", errtext.Wrap(ErrInvalidParams, "Esse modo de mostrar a CD não existe.")
}

// Difficulty é uma CD já definida: o número e, numa CD rolada, os lados dos dados e as faces
// que caíram (segredo do mestre).
type Difficulty struct {
	Value  int
	Dice   []int // lados de cada dado; vazio = CD por número
	Rolled []int // faces que caíram, na ordem de Dice
}

// Clone faz cópia profunda.
func (d Difficulty) Clone() Difficulty {
	d.Dice = slices.Clone(d.Dice)
	d.Rolled = slices.Clone(d.Rolled)
	return d
}

// DifficultyInput é a CD como o mestre a manda: por número (Value) ou por dados (Dice, os lados).
type DifficultyInput struct {
	Value *int
	Dice  []int
}

const (
	maxDifficultyValue = 999
	maxDifficultyDice  = 10
)

var difficultySides = []int{4, 6, 8, 10, 12, 20}

// Validate confere a forma da CD: número ou dados, nunca os dois nem nenhum.
func (in DifficultyInput) Validate() error {
	switch {
	case in.Value != nil && len(in.Dice) > 0:
		return errtext.Wrap(ErrInvalidParams, "Escolha a CD por número ou por dados, não os dois.")
	case in.Value == nil && len(in.Dice) == 0:
		return errtext.Wrap(ErrInvalidParams, "Informe a CD.")
	case in.Value != nil:
		if *in.Value < 0 || *in.Value > maxDifficultyValue {
			return errtext.Wrap(ErrInvalidParams, "A CD vai de 0 a 999.")
		}
		return nil
	}
	if len(in.Dice) > maxDifficultyDice {
		return errtext.Wrap(ErrInvalidParams, "A CD rola de 1 a 10 dados.")
	}
	for _, s := range in.Dice {
		if !slices.Contains(difficultySides, s) {
			return errtext.Wrap(ErrInvalidParams, "Os dados da CD têm 4, 6, 8, 10, 12 ou 20 lados.")
		}
	}
	return nil
}

// Roll resolve a CD: o número como veio, ou os dados rolados uma vez e somados. Quem tem os
// dados (a sessão) chama; o domínio continua puro (roll devolve a face de um dado de sides lados).
func (in DifficultyInput) Roll(roll func(sides int) int) (Difficulty, error) {
	if err := in.Validate(); err != nil {
		return Difficulty{}, err
	}
	if in.Value != nil {
		return Difficulty{Value: *in.Value}, nil
	}
	d := Difficulty{Dice: slices.Clone(in.Dice), Rolled: make([]int, len(in.Dice))}
	for i, s := range in.Dice {
		d.Rolled[i] = roll(s)
		d.Value += d.Rolled[i]
	}
	return d, nil
}

// ForValidation devolve uma cópia para Apply e Edit conferirem os parâmetros
// antes da rolagem real. A CD provisória não consome dados da sessão.
func (in ParamsInput) ForValidation() (ParamsInput, error) {
	if in.Difficulty != nil && in.RolledDifficulty == nil {
		probe, err := in.Difficulty.Roll(func(int) int { return 1 })
		if err != nil {
			return ParamsInput{}, err
		}
		in.RolledDifficulty = &probe
	}
	return in, nil
}
