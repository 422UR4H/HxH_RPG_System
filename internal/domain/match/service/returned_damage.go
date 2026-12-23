package service

import "github.com/google/uuid"

// ReturnedDamage registra a parte do soco devolvida por um alvo, já com o crítico do acerto.
type ReturnedDamage struct {
	Raw     int
	Defense RollOutcome
	Final   int
}

// ReturnResult reúne as perdas do atacante para uma única Tenacidade no turno.
type ReturnResult struct {
	ActorID uuid.UUID
	Final   int
	Dies    bool
	Stun    *StunOutcome
}
