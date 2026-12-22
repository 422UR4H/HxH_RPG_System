package matchboarduc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
)

// ILoadMatchBoard is what the game server needs to load a match's board (spec §4.3, "Quem
// carrega", B14): the Room calls this when it is born and, while still a lobby, on every
// master (re)connect.
type ILoadMatchBoard interface {
	// Load returns the match's board, or (nil, nil) when the match has no map attached at all.
	Load(ctx context.Context, matchUUID uuid.UUID) (*matchboard.Board, error)
}

// LoadMatchBoardUC implements ILoadMatchBoard. It imports the gateway package ONLY for its
// sentinel error (repository.ErrMatchMapNotFound), the same shape matchmapuc.GetMatchMapUC
// already uses — not for its Repository type, which IMatchMapRepository stands in for.
type LoadMatchBoardUC struct {
	boardRepo    IBoardRepository
	matchMapRepo IMatchMapRepository
	mapRepo      IMapRepository
}

func NewLoadMatchBoardUC(
	boardRepo IBoardRepository, matchMapRepo IMatchMapRepository, mapRepo IMapRepository,
) *LoadMatchBoardUC {
	return &LoadMatchBoardUC{boardRepo: boardRepo, matchMapRepo: matchMapRepo, mapRepo: mapRepo}
}

// Load prefers the persisted active map. The lobby and the opening snapshot
// still use the attachment, including all template pieces.
func (uc *LoadMatchBoardUC) Load(ctx context.Context, matchUUID uuid.UUID) (*matchboard.Board, error) {
	mm, err := uc.matchMapRepo.GetMatchMap(ctx, matchUUID)
	if err != nil {
		if errors.Is(err, repository.ErrMatchMapNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("load match board: get match map: %w", err)
	}

	var attached time.Time
	target := mm.ActiveMapUUID
	if target == "" {
		target = mm.MapUUID
		attached = mm.AttachedAt
	}
	mapUUID, err := uuid.Parse(target)
	if err != nil {
		return nil, fmt.Errorf("load match board: parse attached map uuid %q: %w", target, err)
	}

	board, err := uc.boardRepo.GetByMap(ctx, matchUUID, mapUUID)
	if err != nil {
		return nil, fmt.Errorf("load match board: get board: %w", err)
	}
	if board != nil && board.MapUUID == mapUUID {
		board.LobbyAttachedAt = attached
		return board, nil
	}

	m, err := uc.mapRepo.GetMap(ctx, mapUUID)
	if err != nil {
		return nil, fmt.Errorf("load match board: get map: %w", err)
	}
	return &matchboard.Board{
		LobbyAttachedAt: attached, MatchUUID: matchUUID,
		MapUUID: mapUUID,
		Grid:    m.Grid,
		// The background is part of the portrait, like the grid: copied by value so editing
		// the map afterwards does not move it.
		Bg:     copyBg(m.Bg),
		Pieces: m.Pieces,
		Walls:  m.Walls,
	}, nil
}

// copyBg returns a value copy of bg (nil stays nil), never sharing the map's pointer.
func copyBg(bg *mapentity.BgImage) *mapentity.BgImage {
	if bg == nil {
		return nil
	}
	c := *bg
	return &c
}

func (uc *LoadMatchBoardUC) MapState(ctx context.Context, id uuid.UUID) (int64, []uuid.UUID, error) {
	return uc.boardRepo.MapState(ctx, id)
}

// Destination validates the campaign even on revisits. Only the public name
// is read from the current template when a private snapshot already exists.
func (uc *LoadMatchBoardUC) Destination(ctx context.Context, id, mapID uuid.UUID) (*matchboard.Board, string, error) {
	campaign, err := uc.boardRepo.Campaign(ctx, id)
	if err != nil {
		return nil, "", err
	}
	m, err := uc.mapRepo.GetMap(ctx, mapID)
	if err != nil {
		return nil, "", err
	}
	if m.CampaignID != campaign {
		return nil, "", repository.ErrMapNotFound
	}
	saved, err := uc.boardRepo.GetByMap(ctx, id, mapID)
	if err != nil {
		return nil, "", err
	}
	if saved != nil {
		return saved, m.Name, nil
	}
	return &matchboard.Board{MatchUUID: id, MapUUID: mapID, Grid: m.Grid, Bg: copyBg(m.Bg), Walls: m.Walls, Pieces: []mapentity.Piece{}}, m.Name, nil
}
