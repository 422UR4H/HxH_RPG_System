package match

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// PerceptionReaders prepara a substituição da lista sem alterar o estado da sessão.
// O chamador instala a cópia depois da validação e da gravação fora de turno.
func PerceptionReaders(s *matchsession.MatchSession, master, attempt uuid.UUID, a *statuseffect.Audience, now time.Time) (skilltest.Observation, error) {
	o, err := s.StealthAttempt(attempt)
	if err != nil {
		return o, err
	}
	if err = checkAudience(s, master, a); err != nil {
		return o, err
	}
	if a == nil {
		a = &statuseffect.Audience{}
	}
	grants := make(map[uuid.UUID]time.Time, len(a.Players))
	for _, id := range a.Players {
		at, ok := o.Grants[id]
		if !ok {
			at = now.Truncate(time.Microsecond)
		}
		grants[id] = at
	}
	o.Grants, o.Everyone = grants, a.Everyone
	return o, nil
}
