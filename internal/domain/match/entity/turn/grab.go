package turn

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// GrabCheck identifica os testes condicionais de um agarrão.
type GrabCheck uint8

const (
	GrabRoll GrabCheck = iota + 1
	ResistanceRoll
	CrushDefenseRoll
)

// Trocar o alvo e voltar ao anterior recupera os dados da disputa original.
type grabKey struct {
	target uuid.UUID
	check  GrabCheck
}

// grabKeyOf guarda por alvo o que é do alvo (a resistência e a Defesa contra o esmagamento). O
// Agarrar é do atacante: os dados dele caem uma vez no turno e seguem para o alvo novo, como os
// do acerto.
func grabKeyOf(target uuid.UUID, check GrabCheck) grabKey {
	if check == GrabRoll {
		target = uuid.Nil
	}
	return grabKey{target, check}
}

func (t *Turn) GrabAttempts(id uuid.UUID, check GrabCheck) action.RollAttempts {
	return copyAttempts(t.grabDice[grabKeyOf(id, check)])
}

func (t *Turn) GrabAttemptsRef(id uuid.UUID, check GrabCheck) *action.RollAttempts {
	if t.grabDice == nil {
		t.grabDice = make(map[grabKey]*action.RollAttempts)
	}
	k := grabKeyOf(id, check)
	if t.grabDice[k] == nil {
		t.grabDice[k] = &action.RollAttempts{}
	}
	return t.grabDice[k]
}
