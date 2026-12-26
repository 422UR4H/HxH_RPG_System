package match

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	matchUC "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/google/uuid"
)

type HistoryObservationResponse struct {
	Kind     string                    `json:"kind"`
	At       time.Time                 `json:"at"`
	ActorID  uuid.UUID                 `json:"actorId"`
	Stealth  any                       `json:"stealth,omitempty"`
	ID       uuid.UUID                 `json:"id,omitzero"`
	TurnID   uuid.UUID                 `json:"turnId,omitzero"`
	ActionID uuid.UUID                 `json:"actionId,omitzero"`
	EffectID uuid.UUID                 `json:"effectId,omitzero"`
	Readings *[]HistoryReadingResponse `json:"readings,omitempty"`
}

type HistoryReadingResponse struct {
	TargetID uuid.UUID                `json:"targetId"`
	Grade    string                   `json:"grade"`
	Check    skilltestwire.MasterTest `json:"check"`
}

func toHistoryObservations(items []matchUC.HistoryObservation) []HistoryObservationResponse {
	out := make([]HistoryObservationResponse, 0, len(items))
	for _, o := range items {
		row := HistoryObservationResponse{
			Kind: o.Kind, At: o.At, ActorID: o.ActorID,
			ID: o.ID, TurnID: o.TurnID, ActionID: o.ActionID, EffectID: o.EffectID,
		}
		if o.MasterStealth != nil {
			row.Stealth = skilltestwire.StealthOf(o.MasterStealth)
		} else if o.Stealth != nil {
			row.Stealth = skilltestwire.PlayerTestOf(*o.Stealth, nil)
		}
		if o.Readings != nil {
			readings := make([]HistoryReadingResponse, 0, len(o.Readings))
			for i := range o.Readings {
				r := &o.Readings[i]
				readings = append(readings, HistoryReadingResponse{
					TargetID: r.TargetID, Grade: r.Grade, Check: skilltestwire.MasterTestOf(&r.Check),
				})
			}
			row.Readings = &readings
		}
		out = append(out, row)
	}
	return out
}
