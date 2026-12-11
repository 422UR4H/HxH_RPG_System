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
	// Steps: os passos vão ao leitor (percebe o ator ou lê algum teste).
	Steps bool
}

// ProjectChainFor é a regra única da projeção da corrente para um jogador, da sala (WS) e do
// histórico: ele recebe os testes de que é leitor, cortados por ViewFor e pelo Display do
// teste (secreto = nenhum jogador; pulado = só o esqueleto), e os passos se percebe o ator.
// false = nada a mandar. O chamador já checou que a corrente aconteceu.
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
		v, ok := ViewFor(t, t.Display, r.Owns != nil && r.Owns(t.CharacterID))
		if !ok {
			continue
		}
		out.Tests = append(out.Tests, ChainTest{Check: t, View: v})
	}
	out.Steps = true
	if len(out.Tests) == 0 && !(r.Perceives && len(ch.Tests) > 0) {
		if !r.WasReader {
			return ChainProjection{}, false
		}
		if r.Gone || !r.Perceives {
			out.Steps = false
		}
	}
	return out, true
}
