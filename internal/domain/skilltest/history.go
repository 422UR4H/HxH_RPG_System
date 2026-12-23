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
		// O bônus recebido é a margem anterior. Percorra até os passos que
		// ficam de fora para não revelar a disputa por meio do próximo teste.
		hideBonus := false
		for _, st := range ch.Steps {
			switch st.Kind {
			case StepAttack:
				hideBonus = false
			case StepTest:
				i := slices.IndexFunc(out.Tests, func(ct ChainTest) bool { return ct.Check.ID == st.TestID })
				if i < 0 {
					if t := ch.Test(st.TestID); t != nil {
						hideBonus = t.Hold != nil
					}
					continue
				}
				ct := &out.Tests[i]
				ct.View.HideBonus = hideBonus
				hideBonus = ct.Check.Hold != nil && ct.View.Margin == nil
			}
			out.Steps = append(out.Steps, st)
		}
	}
	return out, true
}
