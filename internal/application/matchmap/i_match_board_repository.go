// internal/application/matchmap/i_match_board_repository.go
package matchmapuc

import (
	"context"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
)

// IMatchBoardRepository reads the source active snapshot for inheritance validation.
type IMatchBoardRepository interface {
	// Get returns the match's board row, or (nil, nil) when it has none yet.
	Get(ctx context.Context, matchUUID uuid.UUID) (*matchboard.Board, error)
}
