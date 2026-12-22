package matchmapuc

import (
	"context"
	"errors"
	"fmt"

	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/matchmap/entity"

	"github.com/google/uuid"
)

type IAttachMatchMap interface {
	Attach(ctx context.Context, input *AttachMatchMapInput) (*entity.MatchMap, error)
}

type AttachMatchMapInput struct {
	RequesterUUID uuid.UUID
	MatchUUID     uuid.UUID
	MapUUID       uuid.UUID
	// InheritBoardFromMatchUUID is B16 (spec §4.3): optional. When set, the match starts
	// with the board (pieces, wall state, fog) that the named match ended with, instead of
	// a fresh snapshot of MapUUID. The source match must be in the same campaign, its own
	// board must already be on MapUUID, and it must actually have a board to copy.
	InheritBoardFromMatchUUID *uuid.UUID
}

type AttachMatchMapUC struct {
	repo      IRepository
	matchRepo IMatchRepository
	boardRepo IMatchBoardRepository
}

func NewAttachMatchMapUC(repo IRepository, matchRepo IMatchRepository, boardRepo IMatchBoardRepository) *AttachMatchMapUC {
	return &AttachMatchMapUC{repo: repo, matchRepo: matchRepo, boardRepo: boardRepo}
}

func (uc *AttachMatchMapUC) Attach(ctx context.Context, input *AttachMatchMapInput) (*entity.MatchMap, error) {
	info, err := uc.matchRepo.GetMatchInfo(ctx, input.MatchUUID)
	if err != nil {
		if errors.Is(err, ErrMatchNotFound) {
			return nil, ErrMatchNotFound
		}
		return nil, err
	}
	if info.MasterUUID != input.RequesterUUID {
		return nil, ErrNotMatchMaster
	}
	if info.GameStartAt != nil {
		return nil, ErrMatchAlreadyStarted
	}

	if input.InheritBoardFromMatchUUID != nil {
		// Checked before any repo call: inheriting from itself would have Copy(dst, dst)
		// delete the very row its own INSERT…SELECT reads from, failing with a plain error
		// (500) instead of a clean, user-facing one.
		if *input.InheritBoardFromMatchUUID == input.MatchUUID {
			return nil, ErrSourceMatchIsTheSameMatch
		}

		srcInfo, err := uc.matchRepo.GetMatchInfo(ctx, *input.InheritBoardFromMatchUUID)
		if err != nil {
			if errors.Is(err, ErrMatchNotFound) {
				return nil, ErrMatchNotFound
			}
			return nil, err
		}
		if srcInfo.CampaignUUID != info.CampaignUUID {
			return nil, ErrSourceMatchNotInCampaign
		}

		srcBoard, err := uc.boardRepo.Get(ctx, *input.InheritBoardFromMatchUUID)
		if err != nil {
			return nil, fmt.Errorf("attach match map: get source board: %w", err)
		}
		if srcBoard == nil {
			return nil, ErrSourceMatchHasNoBoard
		}
		if srcBoard.MapUUID != input.MapUUID {
			return nil, ErrSourceMatchOnAnotherMap
		}
	}

	// One write under the lobby lock: attachment, snapshots and memories.
	return uc.repo.AttachMap(ctx, input.MatchUUID, input.MapUUID, input.InheritBoardFromMatchUUID)
}
