package skilltest

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// SeesInHistory é a regra única de quem lê um teste no histórico (T13): o jogador tem uma linha
// de leitor com granted_at <= o instante em que o teste aconteceu (ResolvedAt; sem ele, agora).
// Serve os lotes da fase 1 e as correntes da fase 2.
func SeesInHistory(c *Check, player uuid.UUID) bool {
	at := time.Now()
	if c.ResolvedAt != nil {
		at = *c.ResolvedAt
	}
	return slices.ContainsFunc(c.Viewers, func(v Viewer) bool {
		return v.PlayerID == player && !v.GrantedAt.After(at)
	})
}

// ChainReader é quem lê a corrente e o que a projeção precisa saber dele.
type ChainReader struct {
	Player    uuid.UUID
	Perceives bool                        // percebe o ator da corrente
	Owns      func(charID uuid.UUID) bool // é dono do personagem (nil = nunca)
	// History: só conta quem passa por SeesInHistory (o passado só com revelação, §11).
	History bool
	// WasReader/Gone: a forma "sumiu" do WS (lia a corrente antes de uma mudança do mestre).
	WasReader, Gone bool
}

// ChainTest é um teste da corrente que o leitor vê: o teste e o corte do ViewFor.
type ChainTest struct {
	Check *Check
	View  CheckView
}

// ChainProjection é o que um jogador recebe de uma corrente já acontecida.
type ChainProjection struct {
	Tests []ChainTest
	// HideFinalTotal: ver HidesFinalTotal.
	HideFinalTotal bool
	// Steps são os passos que vão ao leitor (percebe o ator ou lê algum teste), só com os
	// passos de teste dos testes que ele lê: um teste que ele não lê (secreto, de outro, fora da
	// visão) não deixa nem o passo — o jogador nem sabe que houve teste (spec §4.3). Lista vazia =
	// nenhum passo.
	Steps []Step
}

// ProjectChainFor é a regra única da projeção da corrente para um jogador, da sala (WS, também
// no match_full_state) e do histórico: ele recebe os testes de que é leitor, cortados por ViewFor
// e pelo Display do teste (secreto = nenhum jogador; pulado = só o esqueleto), e os passos se
// percebe o ator — só os de teste que ele lê. A falta de um teste cuja CD ele não vê não aparece
// (projectSteps). false = nada a mandar. O chamador já checou que a
// corrente aconteceu.
func ProjectChainFor(ch *Chain, r ChainReader) (ChainProjection, bool) {
	var out ChainProjection
	for _, t := range ch.Tests {
		if v, ok := r.view(t); ok {
			out.Tests = append(out.Tests, ChainTest{Check: t, View: v})
		}
	}
	withSteps := true
	if len(out.Tests) == 0 && (!r.Perceives || len(ch.Tests) == 0) {
		if !r.WasReader {
			return ChainProjection{}, false
		}
		if r.Gone || !r.Perceives {
			withSteps = false
		}
	}
	steps := out.projectSteps(ch)
	out.Steps = []Step{}
	if withSteps {
		out.Steps = steps
	}
	return out, true
}

// view é o teste como este leitor o recebe. false = ele não o lê.
func (r ChainReader) view(t *Check) (CheckView, bool) {
	reads := slices.ContainsFunc(t.Viewers, func(v Viewer) bool { return v.PlayerID == r.Player })
	if r.History {
		reads = SeesInHistory(t, r.Player)
	}
	if !reads {
		return CheckView{}, false
	}
	seesHolder := t.Hold != nil && slices.Contains(t.Hold.Viewers, r.Player)
	return viewInChain(t, r.Owns != nil && r.Owns(t.CharacterID), seesHolder)
}

// HidesFinalTotal diz se o total do golpe ou da reação no fim da corrente levou uma penalidade
// cuja CD este leitor não vê: com o total, os dados e a perícia ele refaria a conta. Vale também
// para quem não lê teste nenhum da corrente.
func HidesFinalTotal(ch *Chain, r ChainReader) bool {
	r.Perceives, r.WasReader = true, true
	proj, _ := ProjectChainFor(ch, r)
	return proj.HideFinalTotal
}

// projectSteps devolve os passos deste leitor e tira dos testes a penalidade que ele não pode
// refazer (dono, 2026-12-23: dado só se esconde quando é preciso). Um teste que falhou sem
// derrubar a corrente passa a falta adiante; quem não vê a CD dele não recebe o valor dela, então
// saem o bônus, a margem e o total dos testes seguintes e o total do golpe ou da reação, até a
// margem zerar. Os dados e os críticos ficam: sem o total não dá para refazer a conta. Acompanha
// também os testes que o leitor não lê.
func (out *ChainProjection) projectSteps(ch *Chain) []Step {
	steps := []Step{}
	hidden := false
	for _, st := range ch.Steps {
		switch st.Kind {
		case StepAttack, StepReaction:
			out.HideFinalTotal = out.HideFinalTotal || hidden
			hidden = false
		case StepTest:
			t := ch.Test(st.TestID)
			if t == nil {
				continue
			}
			var view *CheckView
			if i := slices.IndexFunc(out.Tests, func(ct ChainTest) bool { return ct.Check.ID == t.ID }); i >= 0 {
				view = &out.Tests[i].View
			}
			if view != nil {
				view.chainNumbers(t, hidden)
			}
			hidden = t.passesHiddenShortfall(hidden, view != nil && view.Difficulty != nil)
			if view == nil {
				continue
			}
		}
		steps = append(steps, st)
	}
	return steps
}

// FeintView é o teste de um alvo contra a finta como o dono dele o recebe: aberto, com a CD, e
// fora dos passos da corrente (nenhuma margem chega a ele).
func FeintView(c *Check) (CheckView, bool) {
	v, ok := ViewFor(c, DisplayAfterRoll, true)
	if ok {
		v.chainNumbers(c, false)
	}
	return v, ok
}

// chainNumbers completa a visão com os números que só existem na corrente. hidden: a margem que
// chegou é uma penalidade que o leitor não pode refazer.
func (v *CheckView) chainNumbers(t *Check, hidden bool) {
	if hidden {
		v.Total, v.Margin = nil, nil
	}
	if v.Total != nil {
		bonus := t.Bonus
		v.Bonus = &bonus
	}
	// A queda se vê pelos passos que não aconteceram; a falta dela, só com a margem.
	if v.Margin != nil || (t.Breaks && v.State == StateRolled) {
		breaks := t.Breaks
		v.Breaks = &breaks
	}
}

// passesHiddenShortfall diz se o que este teste passa adiante leva uma falta que o leitor não pode
// refazer. hidden é o que chegou a ele; seesCD, se o leitor vê a CD deste teste.
func (c *Check) passesHiddenShortfall(hidden, seesCD bool) bool {
	switch {
	case c.State != StateRolled:
		// A tentativa indisponível deixa a margem passar por cima. Os outros testes que não
		// aconteceram vêm depois de uma queda, que já zerou tudo.
		return hidden && c.Hold != nil && c.Hold.Unavailable
	case c.NoDifficulty, c.Breaks:
		return false
	case c.ChargePoints > 0 && c.Passed():
		// O golpe carregado que passou não leva margem ao acerto.
		return false
	}
	return hidden || (!c.Passed() && !seesCD)
}
