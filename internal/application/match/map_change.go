package match

import (
	"context"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
)

// MapChangeData is the atomic checkpoint before publishing a replacement board.
// Origin is nil only when the match has no active map yet.
type MapChangeData struct {
	UnwrittenRoundEnds  []RoundEnd
	Plan                *matchsession.MapChangePlan
	Origin, Destination *matchboard.Board
	Memories            []fog.PlayerMemory
	ExpectedRevision    int64
	Events              []matchevent.Event
}

type IMapChangeRepository interface {
	PersistMapChange(context.Context, MapChangeData) error
}
