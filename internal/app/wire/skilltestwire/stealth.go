package skilltestwire

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// MasterStealth traz o resultado que define a CD das comparações. A própria
// Furtividade não tem CD, margem ou resultado de sucesso contra um alvo.
type MasterStealth struct {
	ID           uuid.UUID  `json:"id"`
	CharacterID  uuid.UUID  `json:"characterId"`
	Subject      Subject    `json:"subject"`
	State        string     `json:"state"`
	Producer     string     `json:"producer,omitempty"`
	Bias         int        `json:"bias"`
	Modifier     int        `json:"modifier"`
	Outcome      *Outcome   `json:"outcome,omitempty"`
	AutoFailedBy *[]string  `json:"autoFailedBy,omitempty"`
	ResolvedAt   *time.Time `json:"resolvedAt,omitempty"`
}

func StealthOf(c *skilltest.Check) *MasterStealth {
	if c == nil {
		return nil
	}
	t := MasterTestOf(c)
	return &MasterStealth{
		ID: t.ID, CharacterID: t.CharacterID, Subject: t.Subject, State: t.State, Producer: t.Producer,
		Bias: t.Bias, Modifier: t.Modifier, Outcome: t.Outcome, AutoFailedBy: t.AutoFailedBy, ResolvedAt: t.ResolvedAt,
	}
}
