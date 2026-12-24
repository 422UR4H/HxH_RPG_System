package match

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// OwnAct é a descrição de um ato do dono que o ledger precisa para decidir o que ele faz com
// cada modificador do duelo (ModifierLedger.Act). Monte-o com OwnActOf.
type OwnAct struct {
	// UsesActionSpeed: o ato cobra a barra de ação (gasta a penalidade e a reserva).
	UsesActionSpeed bool
	// ChargesBar: o ato cobra alguma barra (ação ou movimento); gasta a sobra das recuperações
	// (DimBarSpeed).
	ChargesBar bool
	// Neutral: a finta e as reações que não mexem no bônus do repelir — a padrão, a esquiva, a esquiva
	// fechada e não fazer nada.
	Neutral bool
	// Strike é o golpe do ato (um ataque, ou um repelir), nil quando ele não golpeia.
	Strike *Strike
}

// Strike é um golpe: com o que foi feito e contra quem (os alvos do ataque; num repelir, o autor
// do ataque repelido).
type Strike struct {
	With    MadeWith
	Against []uuid.UUID
}

// uses diz se este ato usa a entrada m: um bônus de fluxo é usado só pelo golpe contra o oponente
// dele com a mesma coisa; a sobra das recuperações (DimBarSpeed), por um ato que cobra alguma
// barra; as outras entradas, por um ato que usa velocidade de ação.
func (a OwnAct) uses(m Modifier) bool {
	if m.Applies == DimBarSpeed {
		return a.ChargesBar
	}
	if m.MadeWith == nil {
		return a.UsesActionSpeed
	}
	return a.Strike != nil && a.Strike.With.Same(*m.MadeWith) && m.Against.AppliesToAny(a.Strike.Against)
}

// OwnActOf descreve uma ação ou reação como ato do dono. against é contra quem ela é lida (os
// alvos da ação e, numa reação, o autor da ação a que responde).
//
// Fora daqui, toda ação e toda reação não listada (as fugas, o movimento puro, interagir, só
// teste…) não é golpe nem neutra: perde o bônus do repelir (dono, 2026-12-19).
func OwnActOf(a *action.Action, against []uuid.UUID) OwnAct {
	act := OwnAct{UsesActionSpeed: a.ChargesActionBar(), ChargesBar: len(a.Bars()) > 0}
	if a.Feint != nil {
		act.Neutral = true
		return act
	}
	switch a.ReactionKind {
	case action.ReactDefault, action.ReactDodge, action.ReactClosedDodge, action.ReactNothing:
		act.Neutral = true
	case action.ReactRepel:
		if a.Repel != nil {
			act.Strike = &Strike{With: MadeWith{Weapon: a.Repel.Weapon}, Against: against}
		}
	case "", action.ReactCounterattack:
		if a.Attack != nil {
			act.Strike = &Strike{With: MadeWith{Weapon: a.Attack.Weapon}, Against: against}
		}
	}
	return act
}
