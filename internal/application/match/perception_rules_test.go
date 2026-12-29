package match_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	cs "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	domain "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func TestInitMatchSessionPerceptionRules(t *testing.T) {
	id, char, player := uuid.New(), uuid.New(), uuid.New()
	repo := &mockMatchRepo{participants: []*domain.Participant{{Sheet: cs.Summary{UUID: char, PlayerUUID: &player}}}}
	loader := &mockSheetLoader{sheet: &sheet.CharacterSheet{}}
	rules := skilltest.DefaultPerceptionRules()
	rules.Cuts = [3]int{1, 2, 4}
	rules.Senses[char] = enum.Smell
	fail := errors.New("leitura interrompida")
	read := &testutil.MockPerceptionRepo{LoadFn: func(_ context.Context, matchID uuid.UUID) (skilltest.PerceptionRules, error) {
		if matchID != id {
			return skilltest.PerceptionRules{}, fail
		}
		return rules, nil
	}}
	for _, tc := range []struct {
		name   string
		active *matchsession.ActiveSessionData
	}{
		{"new", nil}, {"rehydrated", &matchsession.ActiveSessionData{SceneID: uuid.New(), RoundID: uuid.New(), Category: string(enum.Battle), Mode: string(enum.Race)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := &mockRoundRepo{findActiveFn: func(context.Context, uuid.UUID) (*matchsession.ActiveSessionData, error) { return tc.active, nil }}
			uc := match.NewInitMatchSessionUC(repo, loader, rr, nil, nil, nil).WithPerceptionRules(read)
			s, err := uc.Init(context.Background(), id)
			if err != nil || !reflect.DeepEqual(s.PerceptionRules(), rules) {
				t.Fatalf("initialization failed: %v", err)
			}
			if s, err := uc.Init(context.Background(), uuid.New()); s != nil || !errors.Is(err, fail) {
				t.Fatalf("lost read error: %v", err)
			}
		})
	}
}
