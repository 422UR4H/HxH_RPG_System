package service

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/google/uuid"
)

// DiceRef endereça um teste numa ação do turno do mesmo jeito que o edit_action: pelo id da
// ação (a do turno ou uma reação — o resolvedor sempre põe o id real) e por Field ou
// SkillName, nunca pelos dois. O teste de atordoamento depois do dano não mora numa ação: é
// endereçado só por StunTarget (o alvo; os dados ficam no turno, Turn.StunAttemptsRef).
type DiceRef struct {
	GrabTarget   uuid.UUID
	GrabRoll     turn.GrabCheck
	ActionID     uuid.UUID
	Field        action.ConditionField
	SkillName    string
	StunTarget   uuid.UUID
	ReturnSource uuid.UUID // alvo que devolveu dano, chave da Defesa do atacante
}

// DiceShortage é um teste que o resolvedor leu com menos dados do que o viés pede: Need é o
// Short do Derive. O resolvedor nunca rola — quem pode rolar (a sessão) tira esses dados uma
// vez e resolve de novo. Nunca vai ao fio nem é gravado.
type DiceShortage struct {
	Ref  DiceRef
	Need int
}

// noteShortage registra a falta de um teste, uma vez por teste: o acerto é derivado de novo
// para cada alvo da cadeia, com os mesmos dados, e não pode pedir duas vezes os mesmos
// extras. Fica a maior falta lida.
func noteShortage(list []DiceShortage, ref DiceRef, need int) []DiceShortage {
	if need <= 0 {
		return list
	}
	for i := range list {
		if list[i].Ref == ref {
			list[i].Need = max(list[i].Need, need)
			return list
		}
	}
	return append(list, DiceShortage{Ref: ref, Need: need})
}
