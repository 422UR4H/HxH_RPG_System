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
	Tests       []ChainTest
	HideHitDice bool // A margem da disputa oculta chegou ao acerto.
	// Steps são os passos que vão ao leitor (percebe o ator ou lê algum teste), só com os
	// passos de teste dos testes que ele lê: um teste que ele não lê (secreto, de outro, fora da
	// visão) não deixa nem o passo — o jogador nem sabe que houve teste (spec §4.3). Lista vazia =
	// nenhum passo.
	Steps []Step
}

// ProjectChainFor é a regra única da projeção da corrente para um jogador, da sala (WS, também
// no match_full_state) e do histórico: ele recebe os testes de que é leitor, cortados por ViewFor
// e pelo Display do teste (secreto = nenhum jogador; pulado = só o esqueleto), e os passos se
// percebe o ator — só os de teste que ele lê. false = nada a mandar. O chamador já checou que a
// corrente aconteceu.
func ProjectChainFor(ch *Chain, r ChainReader) (ChainProjection, bool) {
	var out ChainProjection
	for _, t := range ch.Tests {
		reads := false
		if r.History {
			reads = SeesInHistory(t, r.Player)
		} else {
			reads = slices.ContainsFunc(t.Viewers, func(v Viewer) bool { return v.PlayerID == r.Player })
		}
		if !reads {
			continue
		}
		seesHolder := t.Hold != nil && slices.Contains(t.Hold.Viewers, r.Player)
		v, ok := viewForReader(t, t.Display, r.Owns != nil && r.Owns(t.CharacterID), seesHolder)
		if !ok {
			continue
		}
		out.Tests = append(out.Tests, ChainTest{Check: t, View: v})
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
	out.Steps = []Step{}
	if withSteps {
		out.projectSteps(ch)
	}
	return out, true
}

// Até o desconto visível de um tratamento pode revelar o total de um teste sem CD.
func (v *CheckView) hideRoll() {
	v.Total, v.Margin, v.Dice = nil, nil, nil
	v.Critical, v.CriticalFailure = false, false
}

// projectSteps acompanha a margem mesmo pelos testes que o leitor não vê.
// A disputa não tem CD pública se quem segura está oculto. Os totais
// seguintes também denunciam a oposição até a corrente zerar a margem.
func (out *ChainProjection) projectSteps(ch *Chain) {
	var hidden bool
	var contest *CheckView
	for _, st := range ch.Steps {
		switch st.Kind {
		case StepAttack:
			// O acerto é público. Se ele recebeu a margem da disputa, o total
			// e os dados de quem tentou sair permitiriam refazer a subtração.
			out.HideHitDice = hidden
			if contest != nil {
				contest.hideRoll()
			}
			hidden, contest = false, nil
		case StepTest:
			t := ch.Test(st.TestID)
			if t == nil {
				continue
			}
			var view *CheckView
			if i := slices.IndexFunc(out.Tests, func(ct ChainTest) bool { return ct.Check.ID == t.ID }); i >= 0 {
				view = &out.Tests[i].View
			}
			if hidden && view != nil {
				view.hideRoll()
			}
			if t.NoDifficulty || t.Breaks || t.State != StateRolled {
				hidden, contest = false, nil
			} else if t.Hold != nil && (view == nil || view.Margin == nil) {
				hidden, contest = true, view
			}
			if view == nil {
				continue
			}
		}
		out.Steps = append(out.Steps, st)
	}
}
