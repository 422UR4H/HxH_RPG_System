// Package statustick modela o livro de cobranças dos status (E5): uma linha por cobrança — um
// fechamento de round disputado, um salto do relógio ou um segundo de tempo real em que algo
// aconteceu. Puro: não importa gateway nem app.
package statustick

import (
	"time"

	"github.com/google/uuid"
)

// Cause é o caminho que cobrou.
type Cause string

const (
	CauseRound    Cause = "round"    // o round disputado que fechou
	CauseClock    Cause = "clock"    // um salto do relógio
	CauseRealTime Cause = "realTime" // um segundo de tempo real
)

// Loss é a Vida perdida num segundo da história. Só os segundos com perda (HP > 0) entram.
type Loss struct {
	At time.Time // o segundo da história (ingênuo, como o relógio)
	HP int
}

// CharacterCharge é o que a cobrança fez a um personagem: a Vida perdida segundo a segundo e se
// o Morto entrou por ela.
type CharacterCharge struct {
	CharacterID uuid.UUID
	Losses      []Loss
	Died        bool
}

// HPLost é a soma da Vida perdida na cobrança.
func (c CharacterCharge) HPLost() int {
	total := 0
	for _, l := range c.Losses {
		total += l.HP
	}
	return total
}

// Charge é uma linha do livro de cobranças. From e To são o trecho da história cobrado
// (ingênuo); RefundedAt é o instante real em que o mestre devolveu a Vida dela (nil = não
// devolvida).
type Charge struct {
	ID, MatchID, SceneID, RoundID uuid.UUID
	Cause                         Cause
	From, To                      time.Time
	Characters                    []CharacterCharge
	RefundedAt                    *time.Time
	CreatedAt                     time.Time
}
