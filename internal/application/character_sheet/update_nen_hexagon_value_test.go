package charactersheet_test

import (
	"context"
	"errors"
	"testing"

	charactersheet "github.com/422UR4H/HxH_RPG_System/internal/application/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	"github.com/google/uuid"
)

func TestUpdateNenHexagonValue(t *testing.T) {
	ctx := context.Background()

	t.Run("happy path - increase", func(t *testing.T) {
		factory := newTestFactory()
		playerUUID := uuid.New()
		profile := newValidProfile()
		hexValue := 3

		charSheet, err := factory.Build(
			&playerUUID, nil, nil, profile, &hexValue, nil, nil,
		)
		if err != nil {
			t.Fatalf("failed to build character sheet: %v", err)
		}
		charSheet.UUID = uuid.New()

		mockRepo := &testutil.MockCharacterSheetRepo{
			UpdateNenHexagonValueFn: func(ctx context.Context, id string, val int) error {
				return nil
			},
		}

		uc := charactersheet.NewUpdateNenHexagonValueUC(mockRepo, &mockFreeStateChecker{})

		result, err := uc.UpdateNenHexagonValue(ctx, charSheet, "increase")
		if err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
		if result == nil {
			t.Fatal("expected result, got nil")
		}
		if result.CurrentHexVal != 4 {
			t.Errorf("expected hex value 4, got %d", result.CurrentHexVal)
		}
	})

	t.Run("happy path - decrease", func(t *testing.T) {
		factory := newTestFactory()
		playerUUID := uuid.New()
		profile := newValidProfile()
		hexValue := 3

		charSheet, err := factory.Build(
			&playerUUID, nil, nil, profile, &hexValue, nil, nil,
		)
		if err != nil {
			t.Fatalf("failed to build character sheet: %v", err)
		}
		charSheet.UUID = uuid.New()

		mockRepo := &testutil.MockCharacterSheetRepo{
			UpdateNenHexagonValueFn: func(ctx context.Context, id string, val int) error {
				return nil
			},
		}

		uc := charactersheet.NewUpdateNenHexagonValueUC(mockRepo, &mockFreeStateChecker{})

		result, err := uc.UpdateNenHexagonValue(ctx, charSheet, "decrease")
		if err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
		if result == nil {
			t.Fatal("expected result, got nil")
		}
		if result.CurrentHexVal != 2 {
			t.Errorf("expected hex value 2, got %d", result.CurrentHexVal)
		}
	})

	t.Run("error - invalid method", func(t *testing.T) {
		factory := newTestFactory()
		playerUUID := uuid.New()
		profile := newValidProfile()
		hexValue := 3

		charSheet, err := factory.Build(
			&playerUUID, nil, nil, profile, &hexValue, nil, nil,
		)
		if err != nil {
			t.Fatalf("failed to build character sheet: %v", err)
		}
		charSheet.UUID = uuid.New()

		mockRepo := &testutil.MockCharacterSheetRepo{}

		uc := charactersheet.NewUpdateNenHexagonValueUC(mockRepo, &mockFreeStateChecker{})

		_, err = uc.UpdateNenHexagonValue(ctx, charSheet, "invalid")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, charactersheet.ErrInvalidUpdateHexValMethod) {
			t.Errorf("expected ErrInvalidUpdateHexValMethod, got: %v", err)
		}
	})

	t.Run("error - repo update error", func(t *testing.T) {
		factory := newTestFactory()
		playerUUID := uuid.New()
		profile := newValidProfile()
		hexValue := 3

		charSheet, err := factory.Build(
			&playerUUID, nil, nil, profile, &hexValue, nil, nil,
		)
		if err != nil {
			t.Fatalf("failed to build character sheet: %v", err)
		}
		charSheet.UUID = uuid.New()

		repoErr := errors.New("update failed")
		mockRepo := &testutil.MockCharacterSheetRepo{
			UpdateNenHexagonValueFn: func(ctx context.Context, id string, val int) error {
				return repoErr
			},
		}

		uc := charactersheet.NewUpdateNenHexagonValueUC(mockRepo, &mockFreeStateChecker{})

		_, err = uc.UpdateNenHexagonValue(ctx, charSheet, "increase")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestNenHexagonLocked(t *testing.T) {
	player, campaign := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name     string
		campaign *uuid.UUID
		method   string
	}{
		{"accepted", &campaign, "increase"},
		{"submitted", nil, "decrease"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := 3
			s, err := newTestFactory().Build(&player, nil, tc.campaign, newValidProfile(), &value, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			s.UUID = uuid.New()
			repo := &testutil.MockCharacterSheetRepo{
				UpdateNenHexagonValueFn: func(context.Context, string, int) error {
					t.Error("tentou salvar uma ficha bloqueada")
					return nil
				},
			}
			uc := charactersheet.NewUpdateNenHexagonValueUC(repo, &mockFreeStateChecker{exists: tc.campaign == nil})
			_, err = uc.UpdateNenHexagonValue(t.Context(), s, tc.method)
			if !errors.Is(err, charactersheet.ErrCharacterSheetNotFreeToManage) {
				t.Errorf("esperava recusa por vínculo com a campanha, recebi %v", err)
			}
			if *s.GetCurrHexValue() != 3 {
				t.Error("o hexágono mudou em memória")
			}
		})
	}
}
