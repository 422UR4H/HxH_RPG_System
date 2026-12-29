package match

import (
	"context"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

type IObservationLister interface {
	ListObservationsForMatch(context.Context, uuid.UUID) ([]skilltest.Observation, error)
}

// HistoryObservation não transporta concessões. O dono recebe somente a sua
// Furtividade. O mestre recebe os testes completos, inclusive a busca vazia.
type HistoryObservation struct {
	Kind    string
	At      time.Time
	ActorID uuid.UUID
	Stealth *skilltest.CheckView

	// Somente o mestre. Readings vazio indica uma tentativa sem comparações.
	ID, TurnID, ActionID, EffectID uuid.UUID
	MasterStealth                  *skilltest.Check
	Readings                       []skilltest.Reading
}

func (uc *GetMatchHistoryUC) WithObservations(l IObservationLister) *GetMatchHistoryUC {
	uc.observations = l
	return uc
}

func (uc *GetMatchHistoryUC) readObservations(ctx context.Context, matchID uuid.UUID, viewer service.Viewer) ([]HistoryObservation, error) {
	if uc.observations == nil || (!viewer.IsMaster && len(viewer.Owns) == 0) {
		return nil, nil
	}
	items, err := uc.observations.ListObservationsForMatch(ctx, matchID)
	if err != nil {
		return nil, err
	}
	var result []HistoryObservation
	for _, o := range items {
		if o.MatchID != matchID {
			continue
		}
		row := HistoryObservation{ActorID: o.ActorID, Kind: o.Kind, At: o.At}
		if viewer.IsMaster {
			row.ID, row.TurnID, row.ActionID, row.EffectID = o.ID, o.TurnID, o.ActionID, o.EffectID
			row.MasterStealth = o.Stealth
			row.Readings = append([]skilltest.Reading{}, o.Readings...)
		} else {
			c := o.Stealth
			if o.Kind != "stealth" || !viewer.Owns[o.ActorID] || c == nil || c.CharacterID != o.ActorID || c.State != skilltest.StateRolled || c.Outcome == nil {
				continue
			}
			// O histórico não comprova a visibilidade de cada causa na abertura.
			// O dono conhece a falha automática, sem saber os status ocultos.
			v, _ := skilltest.ViewFor(c, skilltest.DisplayHidden, true)
			v.Against, v.AutoFailKinds, v.Passed = nil, nil, nil
			row.Stealth = &v
		}
		result = append(result, row)
	}
	return result, nil
}
