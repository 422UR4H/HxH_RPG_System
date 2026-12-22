package matchmapuc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	matchmapuc "github.com/422UR4H/HxH_RPG_System/internal/application/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/matchmap/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

func TestAttachMatchMapUC_Attach(t *testing.T) {
	requesterUUID := uuid.New()
	matchUUID := uuid.New()
	mapUUID := uuid.New()
	campaignUUID := uuid.New()
	srcMatchUUID := uuid.New()

	// baseRepo returns a match that never had a map attached (ErrMatchMapNotFound), and a
	// successful AttachMap — every test case tweaks what it needs from there.
	newBaseRepo := func() *mockRepository {
		return &mockRepository{
			getMatchMapFn: func(_ context.Context, _ uuid.UUID) (*entity.MatchMap, error) {
				return nil, repository.ErrMatchMapNotFound
			},
			attachMapFn: func(_ context.Context, mUUID, mapUUID uuid.UUID) (*entity.MatchMap, error) {
				return &entity.MatchMap{
					MatchUUID:  mUUID.String(),
					MapUUID:    mapUUID.String(),
					AttachedAt: time.Now(),
				}, nil
			},
		}
	}

	dstInfo := &matchmapuc.MatchInfo{MasterUUID: requesterUUID, CampaignUUID: campaignUUID}

	t.Run("valid inheritance: same campaign, same map, source has a board -> one attachment request", func(t *testing.T) {
		repo := newBaseRepo()
		matchRepo := &mockMatchRepository{
			getMatchInfoFn: func(_ context.Context, mUUID uuid.UUID) (*matchmapuc.MatchInfo, error) {
				if mUUID == matchUUID {
					return dstInfo, nil
				}
				return &matchmapuc.MatchInfo{MasterUUID: requesterUUID, CampaignUUID: campaignUUID}, nil
			},
		}
		boardRepo := &mockMatchBoardRepository{
			getFn: func(_ context.Context, mUUID uuid.UUID) (*matchboard.Board, error) {
				return &matchboard.Board{MatchUUID: mUUID, MapUUID: mapUUID}, nil
			},
		}
		uc := matchmapuc.NewAttachMatchMapUC(repo, matchRepo, boardRepo)

		_, err := uc.Attach(context.Background(), &matchmapuc.AttachMatchMapInput{
			RequesterUUID:             requesterUUID,
			MatchUUID:                 matchUUID,
			MapUUID:                   mapUUID,
			InheritBoardFromMatchUUID: &srcMatchUUID,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if repo.source == nil || *repo.source != srcMatchUUID || repo.target != matchUUID {
			t.Fatal("source and destination must be passed in a single write")
		}
	})

	t.Run("source match is the same match being attached to -> ErrSourceMatchIsTheSameMatch", func(t *testing.T) {
		repo := newBaseRepo()
		matchInfoCalls := 0
		matchRepo := &mockMatchRepository{
			getMatchInfoFn: func(_ context.Context, _ uuid.UUID) (*matchmapuc.MatchInfo, error) {
				matchInfoCalls++
				return dstInfo, nil
			},
		}
		boardRepo := &mockMatchBoardRepository{
			getFn: func(_ context.Context, _ uuid.UUID) (*matchboard.Board, error) {
				t.Fatalf("board repo should not be reached when src == dst")
				return nil, nil
			},
		}
		uc := matchmapuc.NewAttachMatchMapUC(repo, matchRepo, boardRepo)

		_, err := uc.Attach(context.Background(), &matchmapuc.AttachMatchMapInput{
			RequesterUUID:             requesterUUID,
			MatchUUID:                 matchUUID,
			MapUUID:                   mapUUID,
			InheritBoardFromMatchUUID: &matchUUID, // src == dst
		})
		if !errors.Is(err, matchmapuc.ErrSourceMatchIsTheSameMatch) {
			t.Fatalf("expected ErrSourceMatchIsTheSameMatch, got %v", err)
		}
		// Exactly 1 call: the destination match's own GetMatchInfo at the top of Attach.
		// The guard must short-circuit BEFORE a second GetMatchInfo(src) call — src==dst
		// here, so a second call would be indistinguishable from the first in this mock,
		// but counting catches a regression that removes the early return.
		if matchInfoCalls != 1 {
			t.Fatalf("expected exactly 1 GetMatchInfo call (guard short-circuits before a second), got %d", matchInfoCalls)
		}
		if repo.target != uuid.Nil {
			t.Fatalf("unexpected write")
		}
	})

	t.Run("source match in a different campaign -> ErrSourceMatchNotInCampaign", func(t *testing.T) {
		repo := newBaseRepo()
		otherCampaignUUID := uuid.New()
		matchRepo := &mockMatchRepository{
			getMatchInfoFn: func(_ context.Context, mUUID uuid.UUID) (*matchmapuc.MatchInfo, error) {
				if mUUID == matchUUID {
					return dstInfo, nil
				}
				return &matchmapuc.MatchInfo{MasterUUID: requesterUUID, CampaignUUID: otherCampaignUUID}, nil
			},
		}
		boardRepo := &mockMatchBoardRepository{
			getFn: func(_ context.Context, mUUID uuid.UUID) (*matchboard.Board, error) {
				t.Fatalf("Get should not be reached when campaigns differ")
				return nil, nil
			},
		}
		uc := matchmapuc.NewAttachMatchMapUC(repo, matchRepo, boardRepo)

		_, err := uc.Attach(context.Background(), &matchmapuc.AttachMatchMapInput{
			RequesterUUID:             requesterUUID,
			MatchUUID:                 matchUUID,
			MapUUID:                   mapUUID,
			InheritBoardFromMatchUUID: &srcMatchUUID,
		})
		if !errors.Is(err, matchmapuc.ErrSourceMatchNotInCampaign) {
			t.Fatalf("expected ErrSourceMatchNotInCampaign, got %v", err)
		}
	})

	t.Run("source match's board is on a different map -> ErrSourceMatchOnAnotherMap", func(t *testing.T) {
		repo := newBaseRepo()
		matchRepo := &mockMatchRepository{
			getMatchInfoFn: func(_ context.Context, mUUID uuid.UUID) (*matchmapuc.MatchInfo, error) {
				if mUUID == matchUUID {
					return dstInfo, nil
				}
				return &matchmapuc.MatchInfo{MasterUUID: requesterUUID, CampaignUUID: campaignUUID}, nil
			},
		}
		boardRepo := &mockMatchBoardRepository{
			getFn: func(_ context.Context, mUUID uuid.UUID) (*matchboard.Board, error) {
				return &matchboard.Board{MatchUUID: mUUID, MapUUID: uuid.New()}, nil // different map
			},
		}
		uc := matchmapuc.NewAttachMatchMapUC(repo, matchRepo, boardRepo)

		_, err := uc.Attach(context.Background(), &matchmapuc.AttachMatchMapInput{
			RequesterUUID:             requesterUUID,
			MatchUUID:                 matchUUID,
			MapUUID:                   mapUUID,
			InheritBoardFromMatchUUID: &srcMatchUUID,
		})
		if !errors.Is(err, matchmapuc.ErrSourceMatchOnAnotherMap) {
			t.Fatalf("expected ErrSourceMatchOnAnotherMap, got %v", err)
		}
	})

	t.Run("source match has no board -> ErrSourceMatchHasNoBoard", func(t *testing.T) {
		repo := newBaseRepo()
		matchRepo := &mockMatchRepository{
			getMatchInfoFn: func(_ context.Context, mUUID uuid.UUID) (*matchmapuc.MatchInfo, error) {
				if mUUID == matchUUID {
					return dstInfo, nil
				}
				return &matchmapuc.MatchInfo{MasterUUID: requesterUUID, CampaignUUID: campaignUUID}, nil
			},
		}
		boardRepo := &mockMatchBoardRepository{
			getFn: func(_ context.Context, _ uuid.UUID) (*matchboard.Board, error) {
				return nil, nil // no board row
			},
		}
		uc := matchmapuc.NewAttachMatchMapUC(repo, matchRepo, boardRepo)

		_, err := uc.Attach(context.Background(), &matchmapuc.AttachMatchMapInput{
			RequesterUUID:             requesterUUID,
			MatchUUID:                 matchUUID,
			MapUUID:                   mapUUID,
			InheritBoardFromMatchUUID: &srcMatchUUID,
		})
		if !errors.Is(err, matchmapuc.ErrSourceMatchHasNoBoard) {
			t.Fatalf("expected ErrSourceMatchHasNoBoard, got %v", err)
		}
	})

	t.Run("match already started -> ErrMatchAlreadyStarted, even with inheritance requested", func(t *testing.T) {
		repo := newBaseRepo()
		startedAt := time.Now()
		matchRepo := &mockMatchRepository{
			getMatchInfoFn: func(_ context.Context, _ uuid.UUID) (*matchmapuc.MatchInfo, error) {
				return &matchmapuc.MatchInfo{MasterUUID: requesterUUID, CampaignUUID: campaignUUID, GameStartAt: &startedAt}, nil
			},
		}
		boardRepo := &mockMatchBoardRepository{
			getFn: func(_ context.Context, _ uuid.UUID) (*matchboard.Board, error) {
				t.Fatalf("board repo should not be reached once the match already started")
				return nil, nil
			},
		}
		uc := matchmapuc.NewAttachMatchMapUC(repo, matchRepo, boardRepo)

		_, err := uc.Attach(context.Background(), &matchmapuc.AttachMatchMapInput{
			RequesterUUID:             requesterUUID,
			MatchUUID:                 matchUUID,
			MapUUID:                   mapUUID,
			InheritBoardFromMatchUUID: &srcMatchUUID,
		})
		if !errors.Is(err, matchmapuc.ErrMatchAlreadyStarted) {
			t.Fatalf("expected ErrMatchAlreadyStarted, got %v", err)
		}
	})

	t.Run("ordinary attachment propagates storage refusal", func(t *testing.T) {
		repo := newBaseRepo()
		repo.attachMapFn = func(context.Context, uuid.UUID, uuid.UUID) (*entity.MatchMap, error) {
			return nil, matchmapuc.ErrMatchAlreadyStarted
		}
		matches := &mockMatchRepository{getMatchInfoFn: func(context.Context, uuid.UUID) (*matchmapuc.MatchInfo, error) { return dstInfo, nil }}
		uc := matchmapuc.NewAttachMatchMapUC(repo, matches, &mockMatchBoardRepository{})
		_, err := uc.Attach(context.Background(), &matchmapuc.AttachMatchMapInput{RequesterUUID: requesterUUID, MatchUUID: matchUUID, MapUUID: mapUUID})
		if !errors.Is(err, matchmapuc.ErrMatchAlreadyStarted) || repo.source != nil {
			t.Fatalf("wrong ordinary attachment %v", err)
		}
	})
}
