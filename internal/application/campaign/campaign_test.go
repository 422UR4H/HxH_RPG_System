package campaign_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/application/campaign"
	campaignEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/campaign"
	"github.com/422UR4H/HxH_RPG_System/internal/application/scenario"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	campaignPg "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/campaign"
	"github.com/google/uuid"
)

func validCreateCampaignInput() *campaign.CreateCampaignInput {
	return &campaign.CreateCampaignInput{
		MasterUUID:              uuid.New(),
		Name:                    "Valid Campaign",
		BriefInitialDescription: "Brief desc",
		Description:             "Full description",
		IsPublic:                true,
		CallLink:                "https://meet.example.com",
		StoryStartAt:            time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestCreateCampaign(t *testing.T) {
	tests := []struct {
		name         string
		input        *campaign.CreateCampaignInput
		campaignMock *testutil.MockCampaignRepo
		scenarioMock *testutil.MockScenarioRepo
		wantErr      error
	}{
		{
			name:         "success without scenario",
			input:        validCreateCampaignInput(),
			campaignMock: &testutil.MockCampaignRepo{},
			scenarioMock: &testutil.MockScenarioRepo{},
			wantErr:      nil,
		},
		{
			name: "success with valid scenario",
			input: func() *campaign.CreateCampaignInput {
				i := validCreateCampaignInput()
				scenarioID := uuid.New()
				i.ScenarioUUID = &scenarioID
				return i
			}(),
			campaignMock: &testutil.MockCampaignRepo{},
			scenarioMock: &testutil.MockScenarioRepo{
				ExistsScenarioFn: func(ctx context.Context, id uuid.UUID) (bool, error) {
					return true, nil
				},
			},
			wantErr: nil,
		},
		{
			name: "name too short",
			input: func() *campaign.CreateCampaignInput {
				i := validCreateCampaignInput()
				i.Name = "ab"
				return i
			}(),
			campaignMock: &testutil.MockCampaignRepo{},
			scenarioMock: &testutil.MockScenarioRepo{},
			wantErr:      campaign.ErrMinNameLength,
		},
		{
			name: "name too long",
			input: func() *campaign.CreateCampaignInput {
				i := validCreateCampaignInput()
				i.Name = "this name is way too long for the maximum limit"
				return i
			}(),
			campaignMock: &testutil.MockCampaignRepo{},
			scenarioMock: &testutil.MockScenarioRepo{},
			wantErr:      campaign.ErrMaxNameLength,
		},
		{
			name: "story start date is zero",
			input: func() *campaign.CreateCampaignInput {
				i := validCreateCampaignInput()
				i.StoryStartAt = time.Time{}
				return i
			}(),
			campaignMock: &testutil.MockCampaignRepo{},
			scenarioMock: &testutil.MockScenarioRepo{},
			wantErr:      campaign.ErrInvalidStartDate,
		},
		{
			name: "brief description too long",
			input: func() *campaign.CreateCampaignInput {
				i := validCreateCampaignInput()
				i.BriefInitialDescription = string(make([]byte, 256))
				return i
			}(),
			campaignMock: &testutil.MockCampaignRepo{},
			scenarioMock: &testutil.MockScenarioRepo{},
			wantErr:      campaign.ErrMaxBriefDescLength,
		},
		{
			name:  "max campaigns limit reached",
			input: validCreateCampaignInput(),
			campaignMock: &testutil.MockCampaignRepo{
				CountCampaignsByMasterUUIDFn: func(ctx context.Context, masterUUID uuid.UUID) (int, error) {
					return 10, nil
				},
			},
			scenarioMock: &testutil.MockScenarioRepo{},
			wantErr:      campaign.ErrMaxCampaignsLimit,
		},
		{
			name: "scenario not found",
			input: func() *campaign.CreateCampaignInput {
				i := validCreateCampaignInput()
				scenarioID := uuid.New()
				i.ScenarioUUID = &scenarioID
				return i
			}(),
			campaignMock: &testutil.MockCampaignRepo{},
			scenarioMock: &testutil.MockScenarioRepo{
				ExistsScenarioFn: func(ctx context.Context, id uuid.UUID) (bool, error) {
					return false, nil
				},
			},
			wantErr: scenario.ErrScenarioNotFound,
		},
		{
			name:  "repo count error",
			input: validCreateCampaignInput(),
			campaignMock: &testutil.MockCampaignRepo{
				CountCampaignsByMasterUUIDFn: func(ctx context.Context, masterUUID uuid.UUID) (int, error) {
					return 0, errors.New("db error")
				},
			},
			scenarioMock: &testutil.MockScenarioRepo{},
			wantErr:      errors.New("db error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := campaign.NewCreateCampaignUC(tt.campaignMock, tt.scenarioMock)
			result, err := uc.CreateCampaign(context.Background(), tt.input)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr.Error() {
					t.Fatalf("expected error %q, got %q", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result == nil {
				t.Fatal("expected non-nil campaign")
			}
			if result.Name != tt.input.Name {
				t.Errorf("expected name %q, got %q", tt.input.Name, result.Name)
			}
		})
	}
}

func TestGetCampaign(t *testing.T) {
	masterUUID := uuid.New()
	otherUUID := uuid.New()
	campaignUUID := uuid.New()

	privateCampaign := &campaignEntity.Campaign{
		UUID:       campaignUUID,
		MasterUUID: masterUUID,
		Name:       "Private",
		IsPublic:   false,
	}

	publicCampaign := &campaignEntity.Campaign{
		UUID:       campaignUUID,
		MasterUUID: masterUUID,
		Name:       "Public",
		IsPublic:   true,
	}

	tests := []struct {
		name     string
		uuid     uuid.UUID
		userUUID uuid.UUID
		mock     *testutil.MockCampaignRepo
		wantErr  error
	}{
		{
			name:     "success as owner",
			uuid:     campaignUUID,
			userUUID: masterUUID,
			mock: &testutil.MockCampaignRepo{
				GetCampaignFn: func(ctx context.Context, id uuid.UUID) (*campaignEntity.Campaign, error) {
					return privateCampaign, nil
				},
			},
			wantErr: nil,
		},
		{
			name:     "success public campaign other user",
			uuid:     campaignUUID,
			userUUID: otherUUID,
			mock: &testutil.MockCampaignRepo{
				GetCampaignFn: func(ctx context.Context, id uuid.UUID) (*campaignEntity.Campaign, error) {
					return publicCampaign, nil
				},
			},
			wantErr: nil,
		},
		{
			name:     "private campaign insufficient permissions",
			uuid:     campaignUUID,
			userUUID: otherUUID,
			mock: &testutil.MockCampaignRepo{
				GetCampaignFn: func(ctx context.Context, id uuid.UUID) (*campaignEntity.Campaign, error) {
					return privateCampaign, nil
				},
			},
			wantErr: auth.ErrInsufficientPermissions,
		},
		{
			name:     "campaign not found",
			uuid:     uuid.New(),
			userUUID: masterUUID,
			mock: &testutil.MockCampaignRepo{
				GetCampaignFn: func(ctx context.Context, id uuid.UUID) (*campaignEntity.Campaign, error) {
					return nil, campaignPg.ErrCampaignNotFound
				},
			},
			wantErr: campaign.ErrCampaignNotFound,
		},
		{
			name:     "repo error",
			uuid:     campaignUUID,
			userUUID: masterUUID,
			mock: &testutil.MockCampaignRepo{
				GetCampaignFn: func(ctx context.Context, id uuid.UUID) (*campaignEntity.Campaign, error) {
					return nil, errors.New("connection error")
				},
			},
			wantErr: errors.New("connection error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := campaign.NewGetCampaignUC(tt.mock, &testutil.MockCharacterSheetRepo{})
			result, err := uc.GetCampaign(context.Background(), tt.uuid, tt.userUUID)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr.Error() {
					t.Fatalf("expected error %q, got %q", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result == nil {
				t.Fatal("expected non-nil campaign")
			}
		})
	}
}

func TestListCampaigns(t *testing.T) {
	userUUID := uuid.New()

	tests := []struct {
		name    string
		mock    *testutil.MockCampaignRepo
		wantErr error
		wantLen int
	}{
		{
			name: "success with results",
			mock: &testutil.MockCampaignRepo{
				ListCampaignsByMasterUUIDFn: func(ctx context.Context, id uuid.UUID) ([]*campaignEntity.Summary, error) {
					return []*campaignEntity.Summary{{Name: "C1"}, {Name: "C2"}}, nil
				},
			},
			wantLen: 2,
		},
		{
			name: "success empty",
			mock: &testutil.MockCampaignRepo{
				ListCampaignsByMasterUUIDFn: func(ctx context.Context, id uuid.UUID) ([]*campaignEntity.Summary, error) {
					return []*campaignEntity.Summary{}, nil
				},
			},
			wantLen: 0,
		},
		{
			name: "repo error",
			mock: &testutil.MockCampaignRepo{
				ListCampaignsByMasterUUIDFn: func(ctx context.Context, id uuid.UUID) ([]*campaignEntity.Summary, error) {
					return nil, errors.New("db error")
				},
			},
			wantErr: errors.New("db error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := campaign.NewListCampaignsUC(tt.mock)
			result, err := uc.ListCampaigns(context.Background(), userUUID)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr.Error() {
					t.Fatalf("expected error %q, got %q", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(result) != tt.wantLen {
				t.Errorf("expected %d results, got %d", tt.wantLen, len(result))
			}
		})
	}
}

func TestDeleteCampaignUC(t *testing.T) {
	masterUUID := uuid.New()
	otherUUID := uuid.New()
	campaignUUID := uuid.New()
	genericErr := errors.New("db error")

	tests := []struct {
		name    string
		input   *campaign.DeleteCampaignInput
		mock    *testutil.MockCampaignRepo
		wantErr error
	}{
		{
			name: "success",
			input: &campaign.DeleteCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignMasterUUIDFn: func(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
					return masterUUID, nil
				},
				DeleteCampaignFn: func(ctx context.Context, id uuid.UUID) error {
					return nil
				},
			},
			wantErr: nil,
		},
		{
			name: "campaign_not_found",
			input: &campaign.DeleteCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignMasterUUIDFn: func(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
					return uuid.Nil, campaignPg.ErrCampaignNotFound
				},
			},
			wantErr: campaign.ErrCampaignNotFound,
		},
		{
			name: "not_owner",
			input: &campaign.DeleteCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignMasterUUIDFn: func(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
					return otherUUID, nil
				},
			},
			wantErr: campaign.ErrNotCampaignOwner,
		},
		{
			name: "has_started_match",
			input: &campaign.DeleteCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignMasterUUIDFn: func(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
					return masterUUID, nil
				},
				DeleteCampaignFn: func(ctx context.Context, id uuid.UUID) error {
					return campaignPg.ErrCampaignNotFound
				},
			},
			wantErr: campaign.ErrCampaignHasStartedMatch,
		},
		{
			name: "internal_error_on_get",
			input: &campaign.DeleteCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignMasterUUIDFn: func(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
					return uuid.Nil, genericErr
				},
			},
			wantErr: genericErr,
		},
		{
			name: "internal_error_on_delete",
			input: &campaign.DeleteCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignMasterUUIDFn: func(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
					return masterUUID, nil
				},
				DeleteCampaignFn: func(ctx context.Context, id uuid.UUID) error {
					return genericErr
				},
			},
			wantErr: genericErr,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := campaign.NewDeleteCampaignUC(tt.mock)
			err := uc.Delete(context.Background(), tt.input)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr.Error() {
					t.Fatalf("expected error %q, got %q", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestListPublicUpcomingCampaigns(t *testing.T) {
	userUUID := uuid.New()

	tests := []struct {
		name    string
		mock    *testutil.MockCampaignRepo
		wantErr error
		wantLen int
	}{
		{
			name: "success with results",
			mock: &testutil.MockCampaignRepo{
				ListPublicUpcomingCampaignsFn: func(ctx context.Context, after time.Time, uid uuid.UUID) ([]*campaignEntity.PublicSummary, error) {
					return []*campaignEntity.PublicSummary{
						{Summary: campaignEntity.Summary{Name: "C1"}},
						{Summary: campaignEntity.Summary{Name: "C2"}},
					}, nil
				},
			},
			wantLen: 2,
		},
		{
			name: "success empty",
			mock: &testutil.MockCampaignRepo{
				ListPublicUpcomingCampaignsFn: func(ctx context.Context, after time.Time, uid uuid.UUID) ([]*campaignEntity.PublicSummary, error) {
					return []*campaignEntity.PublicSummary{}, nil
				},
			},
			wantLen: 0,
		},
		{
			name: "repo error",
			mock: &testutil.MockCampaignRepo{
				ListPublicUpcomingCampaignsFn: func(ctx context.Context, after time.Time, uid uuid.UUID) ([]*campaignEntity.PublicSummary, error) {
					return nil, errors.New("db error")
				},
			},
			wantErr: errors.New("db error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := campaign.NewListPublicUpcomingCampaignsUC(tt.mock)
			result, err := uc.ListPublicUpcomingCampaigns(context.Background(), userUUID)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr.Error() {
					t.Fatalf("expected error %q, got %q", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(result) != tt.wantLen {
				t.Errorf("expected %d results, got %d", tt.wantLen, len(result))
			}
		})
	}
}

func TestUpdateCampaign(t *testing.T) {
	masterUUID := uuid.New()
	otherUUID := uuid.New()
	campaignUUID := uuid.New()
	now := time.Now()

	baseCtx := func(opts ...func(*campaignEntity.CampaignUpdateContext)) *campaignEntity.CampaignUpdateContext {
		c := &campaignEntity.CampaignUpdateContext{
			MasterUUID:              masterUUID,
			Name:                    "Valid Name",
			BriefInitialDescription: "Brief",
			Description:             "Desc",
			IsPublic:                false,
			CallLink:                "https://discord.gg/abc",
			StoryStartAt:            now,
			HasStartedMatch:         false,
		}
		for _, o := range opts {
			o(c)
		}
		return c
	}

	tests := []struct {
		name    string
		input   *campaign.UpdateCampaignInput
		mock    *testutil.MockCampaignRepo
		wantErr error
		check   func(t *testing.T, result *campaignEntity.Campaign)
	}{
		{
			name: "success_full_free_mode",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				Name:         strPtr("New Name"),
				StoryStartAt: &now,
				IsPublic:     boolPtr(true),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: nil,
			check: func(t *testing.T, c *campaignEntity.Campaign) {
				if c.Name != "New Name" {
					t.Errorf("Name = %q, want %q", c.Name, "New Name")
				}
				if !c.IsPublic {
					t.Error("IsPublic should be true")
				}
			},
		},
		{
			name: "success_partial_always_editable",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				CallLink:     strPtr("https://meet.new"),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(func(c *campaignEntity.CampaignUpdateContext) { c.HasStartedMatch = true }), nil
				},
			},
			wantErr: nil,
		},
		{
			name: "success_noop_empty_body",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: nil,
		},
		{
			name: "not_found",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				Name:         strPtr("X"),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return nil, campaignPg.ErrCampaignNotFound
				},
			},
			wantErr: campaign.ErrCampaignNotFound,
		},
		{
			name: "not_owner",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   otherUUID,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: campaign.ErrNotCampaignOwner,
		},
		{
			name: "already_ended",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				Name:         strPtr("X"),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					ended := now
					return baseCtx(func(c *campaignEntity.CampaignUpdateContext) { c.StoryEndAt = &ended }), nil
				},
			},
			wantErr: campaign.ErrCampaignAlreadyEnded,
		},
		{
			name: "locked_name_after_match_start",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				Name:         strPtr("Locked"),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(func(c *campaignEntity.CampaignUpdateContext) { c.HasStartedMatch = true }), nil
				},
			},
			wantErr: campaign.ErrLockedAfterMatchStart,
		},
		{
			name: "locked_story_start_at_after_match_start",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				StoryStartAt: &now,
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(func(c *campaignEntity.CampaignUpdateContext) { c.HasStartedMatch = true }), nil
				},
			},
			wantErr: campaign.ErrLockedAfterMatchStart,
		},
		{
			name: "cannot_regress_story_current_at",
			input: func() *campaign.UpdateCampaignInput {
				oneMonthAgo := now.AddDate(0, -1, 0)
				return &campaign.UpdateCampaignInput{
					CampaignUUID:   campaignUUID,
					MasterUUID:     masterUUID,
					StoryCurrentAt: &oneMonthAgo,
				}
			}(),
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(func(c *campaignEntity.CampaignUpdateContext) {
						c.HasStartedMatch = true
						c.StoryCurrentAt = &now
						c.StoryStartAt = now.AddDate(-1, 0, 0) // 1 year ago, before oneMonthAgo
					}), nil
				},
			},
			wantErr: campaign.ErrCannotRegressStoryCurrentAt,
		},
		{
			name: "story_current_at_null_is_free_in_restricted_mode",
			input: func() *campaign.UpdateCampaignInput {
				future := now.AddDate(0, 1, 0)
				return &campaign.UpdateCampaignInput{
					CampaignUUID:   campaignUUID,
					MasterUUID:     masterUUID,
					StoryCurrentAt: &future,
				}
			}(),
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(func(c *campaignEntity.CampaignUpdateContext) {
						c.HasStartedMatch = true
						c.StoryCurrentAt = nil
					}), nil
				},
			},
			wantErr: nil,
		},
		{
			name: "story_current_at_before_story_start_at",
			input: func() *campaign.UpdateCampaignInput {
				before := now.AddDate(0, -1, 0)
				return &campaign.UpdateCampaignInput{
					CampaignUUID:   campaignUUID,
					MasterUUID:     masterUUID,
					StoryCurrentAt: &before,
				}
			}(),
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: campaign.ErrStoryCurrentBeforeStart,
		},
		{
			name: "name_too_short",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				Name:         strPtr("ab"),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: campaign.ErrMinNameLength,
		},
		{
			name: "name_too_long",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				Name:         strPtr("this name is way too long for the limit"),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: campaign.ErrMaxNameLength,
		},
		{
			name: "brief_too_long",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID:            campaignUUID,
				MasterUUID:              masterUUID,
				BriefInitialDescription: strPtr(string(make([]byte, 256))),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: campaign.ErrMaxBriefDescLength,
		},
		{
			name: "call_link_too_long",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				CallLink:     strPtr(string(make([]byte, 256))),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
			},
			wantErr: campaign.ErrMaxCallLinkLength,
		},
		{
			name: "repo_error_on_update",
			input: &campaign.UpdateCampaignInput{
				CampaignUUID: campaignUUID,
				MasterUUID:   masterUUID,
				Name:         strPtr("Valid"),
			},
			mock: &testutil.MockCampaignRepo{
				GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
					return baseCtx(), nil
				},
				UpdateCampaignFn: func(_ context.Context, _ *campaignEntity.Campaign) error {
					return errors.New("db down")
				},
			},
			wantErr: errors.New("db down"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := campaign.NewUpdateCampaignUC(tt.mock)
			result, err := uc.Update(context.Background(), tt.input)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr.Error() {
					t.Fatalf("expected error %q, got %q", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result == nil {
				t.Fatal("expected non-nil campaign")
			}
			if tt.check != nil {
				tt.check(t, result)
			}
		})
	}
}

func TestUpdateCampaign_EmptyStringClearsAndAbsentKeeps(t *testing.T) {
	masterUUID := uuid.New()
	campaignUUID := uuid.New()
	ctxData := func() *campaignEntity.CampaignUpdateContext {
		return &campaignEntity.CampaignUpdateContext{
			MasterUUID:              masterUUID,
			Name:                    "Valid Name",
			BriefInitialDescription: "Brief",
			Description:             "Desc",
			CallLink:                "https://discord.gg/abc",
			StoryStartAt:            time.Now(),
		}
	}
	run := func(t *testing.T, input *campaign.UpdateCampaignInput) *campaignEntity.Campaign {
		t.Helper()
		var persisted *campaignEntity.Campaign
		repo := &testutil.MockCampaignRepo{
			GetCampaignForUpdateFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.CampaignUpdateContext, error) {
				return ctxData(), nil
			},
			UpdateCampaignFn: func(_ context.Context, c *campaignEntity.Campaign) error {
				persisted = c
				return nil
			},
		}
		input.CampaignUUID, input.MasterUUID = campaignUUID, masterUUID
		if _, err := campaign.NewUpdateCampaignUC(repo).Update(context.Background(), input); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if persisted == nil {
			t.Fatal("UpdateCampaign should have been called")
		}
		return persisted
	}

	t.Run("empty strings reach the repository as empty", func(t *testing.T) {
		got := run(t, &campaign.UpdateCampaignInput{
			BriefInitialDescription: strPtr(""),
			Description:             strPtr(""),
			CallLink:                strPtr(""),
		})
		if got.BriefInitialDescription != "" || got.Description != "" || got.CallLink != "" {
			t.Errorf("want all cleared, got brief=%q desc=%q callLink=%q",
				got.BriefInitialDescription, got.Description, got.CallLink)
		}
	})

	t.Run("absent fields keep the current value", func(t *testing.T) {
		got := run(t, &campaign.UpdateCampaignInput{IsPublic: boolPtr(true)})
		if got.BriefInitialDescription != "Brief" || got.Description != "Desc" ||
			got.CallLink != "https://discord.gg/abc" {
			t.Errorf("text fields changed unexpectedly: %+v", got)
		}
	})
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestGetCampaign_MemberAccess(t *testing.T) {
	masterUUID := uuid.New()
	userUUID := uuid.New()
	campaignUUID := uuid.New()
	checkerErr := errors.New("checker down")

	tests := []struct {
		name        string
		userUUID    uuid.UUID
		isPublic    bool
		hasSheet    bool
		checkerErr  error
		wantErr     error
		wantChecked bool
	}{
		{name: "master private skips checker", userUUID: masterUUID, wantChecked: false},
		{name: "public skips checker", userUUID: userUUID, isPublic: true, wantChecked: false},
		{name: "private with sheet in campaign is allowed", userUUID: userUUID, hasSheet: true, wantChecked: true},
		{name: "private without sheet is forbidden", userUUID: userUUID, wantErr: auth.ErrInsufficientPermissions, wantChecked: true},
		{name: "checker error is propagated", userUUID: userUUID, checkerErr: checkerErr, wantErr: checkerErr, wantChecked: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &testutil.MockCampaignRepo{
				GetCampaignFn: func(ctx context.Context, id uuid.UUID) (*campaignEntity.Campaign, error) {
					return &campaignEntity.Campaign{
						UUID: campaignUUID, MasterUUID: masterUUID, IsPublic: tt.isPublic,
					}, nil
				},
			}
			checked := false
			checker := &testutil.MockCharacterSheetRepo{
				ExistsSheetInCampaignFn: func(ctx context.Context, player uuid.UUID, camp uuid.UUID) (bool, error) {
					checked = true
					if player != tt.userUUID || camp != campaignUUID {
						t.Errorf("checker called with unexpected args %v, %v", player, camp)
					}
					return tt.hasSheet, tt.checkerErr
				},
			}

			uc := campaign.NewGetCampaignUC(repo, checker)
			result, err := uc.GetCampaign(context.Background(), campaignUUID, tt.userUUID)

			if checked != tt.wantChecked {
				t.Errorf("checker consulted = %v, want %v", checked, tt.wantChecked)
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("expected error %v, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result == nil {
				t.Fatal("expected non-nil campaign")
			}
		})
	}
}
