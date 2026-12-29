package testutil

import (
	"context"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

type MockPerceptionRepo struct {
	LoadFn func(context.Context, uuid.UUID) (skilltest.PerceptionRules, error)
	SaveFn func(context.Context, uuid.UUID, skilltest.PerceptionRules) error
}

func (m *MockPerceptionRepo) LoadPerceptionRules(ctx context.Context, id uuid.UUID) (skilltest.PerceptionRules, error) {
	return m.LoadFn(ctx, id)
}

func (m *MockPerceptionRepo) SavePerceptionRules(ctx context.Context, id uuid.UUID, r skilltest.PerceptionRules) error {
	return m.SaveFn(ctx, id, r)
}
