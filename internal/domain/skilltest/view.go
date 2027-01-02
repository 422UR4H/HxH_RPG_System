package skilltest

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// CheckView é o teste como um leitor que NÃO é o mestre o recebe (o mestre recebe o Check
// inteiro). Ponteiro nil = o campo não vai ao leitor.
type CheckView struct {
	ID, CharacterID uuid.UUID
	Subject         Subject
	State           State
	Producer        Producer
	Difficulty      *int
	Total           *int
	Dice            []int
	Critical        bool
	CriticalFailure bool
	AutoFailed      bool
	Passed          *bool
	Margin          *int
	SwapTo          *Subject            // só o dono
	AutoFailKinds   []statuseffect.Kind // a sala filtra pelo que o leitor vê (L8)
	// Against é o efeito contra o qual o teste é (E9, E12): vai a todo leitor do teste, em
	// qualquer estado e modo (o front mostra o efeito se o tem; senão, "contra um efeito").
	Against *uuid.UUID
	// Bonus e Breaks só existem num teste de corrente (ProjectChainFor). Bonus é a margem que
	// chegou a este teste; Breaks, se ele derrubou a corrente.
	Bonus  *int
	Breaks *bool
	// SeesHolder: o leitor pode saber quem segurava na disputa deste teste.
	SeesHolder bool
}

// ViewFor faz o corte por modo. false = o leitor não recebe este teste (modo secreto).
//
// Com troca pendente só vão o estado e, ao dono, o pedido de troca: nem o próprio jogador vê o
// resultado enquanto o mestre não decide. A CD do modo explicit não é resultado: ele já a viu
// desde o pedido, então ela segue (também na recarga e no histórico). Os modos pesam assim:
//   - explicit: a CD aparece desde o pedido;
//   - afterRoll: a CD aparece quando o teste resolve;
//   - hidden: nunca há CD nem margem; o total e se passou aparecem quando resolve.
func ViewFor(c *Check, mode DisplayMode, isOwner bool) (CheckView, bool) {
	return viewForReader(c, mode, isOwner, false)
}

func viewForReader(c *Check, mode DisplayMode, isOwner, seesHolder bool) (CheckView, bool) {
	// A CD da disputa é o total de Agarrar. Quem não pode saber quem segurava lê o teste como o
	// de CD escondida.
	if c.Hold != nil && mode != DisplaySecret && (!seesHolder || c.Hold.Unavailable) {
		mode = DisplayHidden
	}
	v, ok := viewFor(c, mode, isOwner)
	if ok && c.Against != nil {
		id := *c.Against
		v.Against = &id
	}
	v.SeesHolder = c.Hold != nil && seesHolder
	return v, ok
}

// viewInChain é viewForReader na corrente, onde a margem segue adiante: superada, a CD escondida
// se deduz dos totais seguintes, e isso é legítimo (dono, 2026-12-23). O teste que passou é lido
// como o de CD depois da rolagem. O secreto continua fora: o leitor nem sabe dele.
func viewInChain(c *Check, isOwner, seesOpposition bool) (CheckView, bool) {
	mode := c.Display
	// Na corrente, um against com CD sem Agarrar é a saída do Preso por coisa.
	// Sem prova de leitura do efeito, inclusive no legado, vale a CD oculta.
	if c.Against != nil && c.Hold == nil && !c.NoDifficulty && !seesOpposition && mode != DisplaySecret {
		mode = DisplayHidden
	}
	if mode == DisplaySecret || c.State != StateRolled || !c.Passed() {
		return viewForReader(c, mode, isOwner, seesOpposition)
	}
	if mode == DisplayHidden {
		mode = DisplayAfterRoll
	}
	v, ok := viewForReader(c, mode, isOwner, true)
	v.SeesHolder = c.Hold != nil && seesOpposition
	return v, ok
}

func viewFor(c *Check, mode DisplayMode, isOwner bool) (CheckView, bool) {
	if mode == DisplaySecret {
		return CheckView{}, false
	}
	v := CheckView{
		ID: c.ID, CharacterID: c.CharacterID, Subject: c.Subject,
		State: c.State, Producer: c.Producer,
	}
	if c.State == StateSkipped {
		// Não aconteceu: só o esqueleto, sem produtor nem dados.
		return CheckView{ID: c.ID, CharacterID: c.CharacterID, Subject: c.Subject, State: c.State}, true
	}
	if c.State == StateSwapRequested {
		if mode == DisplayExplicit {
			d := c.Difficulty.Value
			v.Difficulty = &d
		}
		if isOwner && c.SwapTo != nil {
			s := *c.SwapTo
			v.SwapTo = &s
		}
		return v, true
	}
	resolved := c.Resolved()
	if !c.NoDifficulty && (mode == DisplayExplicit || (mode == DisplayAfterRoll && resolved)) {
		d := c.Difficulty.Value
		v.Difficulty = &d
	}
	if !resolved {
		return v, true
	}
	if !c.NoDifficulty {
		passed := c.Passed()
		v.Passed = &passed
	}
	if c.State != StateRolled || c.Outcome == nil {
		return v, true
	}
	total := c.Outcome.Total
	v.Total = &total
	v.Dice = append([]int(nil), c.Outcome.Dice...)
	v.Critical = c.Outcome.IsCritical
	v.CriticalFailure = c.Outcome.IsCriticalFailure
	v.AutoFailed = c.Outcome.AutoFailed
	v.AutoFailKinds = append([]statuseffect.Kind(nil), c.AutoFailKinds...)
	if mode != DisplayHidden {
		if m, ok := c.Margin(); ok {
			v.Margin = &m
		}
	}
	return v, true
}
