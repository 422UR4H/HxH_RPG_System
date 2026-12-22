// internal/app/api/matchmap/response.go
package matchmapapi

import (
	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/matchmap/entity"
)

type MatchMapResponse struct {
	MatchUUID     string `json:"matchUuid"`
	ActiveMapUUID string `json:"activeMapUuid,omitempty"`
	MapUUID       string `json:"mapUuid,omitempty"`
	AttachedAt    string `json:"attachedAt,omitempty"`
}

func toMatchMapResponse(mm *entity.MatchMap) MatchMapResponse {
	out := MatchMapResponse{ActiveMapUUID: mm.ActiveMapUUID,
		MatchUUID: mm.MatchUUID,
		MapUUID:   mm.MapUUID,
	}
	if !mm.AttachedAt.IsZero() {
		out.AttachedAt = mm.AttachedAt.Format("2006-01-02T15:04:05Z07:00")
	}
	return out
}
