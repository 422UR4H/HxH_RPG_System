package skilltest

import (
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Observation registra uma tentativa de Furtividade, uma busca ou a leitura de uma emboscada.
// As permissões pertencem à tentativa. Uma busca pode ter zero comparações.
type Observation struct {
	ID, MatchID, TurnID, ActionID, EffectID, ActorID uuid.UUID
	Kind                                             string
	At                                               time.Time
	Stealth                                          *Check
	Readings                                         []Reading
	Everyone                                         bool
	Grants                                           map[uuid.UUID]time.Time
	// Na Furtividade, conserva o viés dos status antes do limite do teste e a escala
	// dos observadores. Cortes zerados identificam tentativas antigas sem esse registro.
	StatusBias int
	GradeCuts  [3]int
	// Sem TurnID, distingue o fechamento que falhou do empurrão entre turnos.
	TurnNotPersisted bool
}

type Reading struct {
	TargetID uuid.UUID
	Check    Check
	Grade    string
}

// Clone separa o retrato de gravação das permissões e dos testes em uso na sala.
func (o Observation) Clone() Observation {
	o.Grants = maps.Clone(o.Grants)
	o.Stealth = o.Stealth.clone()
	o.Readings = slices.Clone(o.Readings)
	for i := range o.Readings {
		o.Readings[i].Check = *o.Readings[i].Check.clone()
	}
	return o
}
