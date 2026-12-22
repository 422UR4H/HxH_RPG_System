package matchmapuc_test

import (
	"context"

	matchmapuc "github.com/422UR4H/HxH_RPG_System/internal/application/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/matchmap/entity"
	"github.com/google/uuid"
)

type mockRepository struct {
	source        *uuid.UUID
	target        uuid.UUID
	attachMapFn   func(ctx context.Context, matchUUID, mapUUID uuid.UUID) (*entity.MatchMap, error)
	getMatchMapFn func(ctx context.Context, matchUUID uuid.UUID) (*entity.MatchMap, error)
	detachMapFn   func(ctx context.Context, matchUUID uuid.UUID) error
}

func (m *mockRepository) AttachMap(ctx context.Context, matchUUID, mapUUID uuid.UUID, source *uuid.UUID) (*entity.MatchMap, error) {
	m.source = source
	m.target = matchUUID
	return m.attachMapFn(ctx, matchUUID, mapUUID)
}

func (m *mockRepository) GetMatchMap(ctx context.Context, matchUUID uuid.UUID) (*entity.MatchMap, error) {
	return m.getMatchMapFn(ctx, matchUUID)
}

func (m *mockRepository) DetachMap(ctx context.Context, matchUUID uuid.UUID) error {
	return m.detachMapFn(ctx, matchUUID)
}

type mockMatchRepository struct {
	getMatchInfoFn func(ctx context.Context, matchUUID uuid.UUID) (*matchmapuc.MatchInfo, error)
}

func (m *mockMatchRepository) GetMatchInfo(ctx context.Context, matchUUID uuid.UUID) (*matchmapuc.MatchInfo, error) {
	return m.getMatchInfoFn(ctx, matchUUID)
}

type mockMatchBoardRepository struct {
	getFn func(ctx context.Context, matchUUID uuid.UUID) (*matchboard.Board, error)
}

func (m *mockMatchBoardRepository) Get(ctx context.Context, matchUUID uuid.UUID) (*matchboard.Board, error) {
	return m.getFn(ctx, matchUUID)
}
