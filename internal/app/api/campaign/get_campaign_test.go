package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/app/api/campaign"
	authUC "github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	campaignUC "github.com/422UR4H/HxH_RPG_System/internal/application/campaign"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	campaignEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/campaign"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	matchEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
)

func TestGetCampaignHandler(t *testing.T) {
	userUUID := uuid.New()
	campaignUUID := uuid.New()
	now := time.Now()

	tests := []struct {
		name           string
		mockFn         func(ctx context.Context, id uuid.UUID, uid uuid.UUID) (*campaignEntity.Campaign, error)
		enrollmentMock *mockListPlayerEnrollments
		wantStatus     int
	}{
		{
			name: "success",
			mockFn: func(ctx context.Context, id uuid.UUID, uid uuid.UUID) (*campaignEntity.Campaign, error) {
				return &campaignEntity.Campaign{
					UUID:                    id,
					MasterUUID:              uid,
					Name:                    "My Campaign",
					BriefInitialDescription: "Brief",
					Description:             "Full",
					IsPublic:                true,
					CallLink:                "https://meet.example.com",
					StoryStartAt:            now,
					CreatedAt:               now,
					UpdatedAt:               now,
				}, nil
			},
			enrollmentMock: &mockListPlayerEnrollments{},
			wantStatus:     http.StatusOK,
		},
		{
			name: "not_found",
			mockFn: func(ctx context.Context, id uuid.UUID, uid uuid.UUID) (*campaignEntity.Campaign, error) {
				return nil, campaignUC.ErrCampaignNotFound
			},
			enrollmentMock: &mockListPlayerEnrollments{},
			wantStatus:     http.StatusNotFound,
		},
		{
			name: "forbidden_insufficient_permissions",
			mockFn: func(ctx context.Context, id uuid.UUID, uid uuid.UUID) (*campaignEntity.Campaign, error) {
				return nil, authUC.ErrInsufficientPermissions
			},
			enrollmentMock: &mockListPlayerEnrollments{},
			wantStatus:     http.StatusForbidden,
		},
		{
			name: "internal_server_error",
			mockFn: func(ctx context.Context, id uuid.UUID, uid uuid.UUID) (*campaignEntity.Campaign, error) {
				return nil, errors.New("unexpected error")
			},
			enrollmentMock: &mockListPlayerEnrollments{},
			wantStatus:     http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, api := humatest.New(t)

			mock := &mockGetCampaign{fn: tt.mockFn}
			handler := campaign.GetCampaignHandler(mock, tt.enrollmentMock)

			huma.Register(api, huma.Operation{
				Method: http.MethodGet,
				Path:   "/campaigns/{uuid}",
			}, handler)

			ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
			resp := api.GetCtx(ctx, "/campaigns/"+campaignUUID.String())

			if resp.Code != tt.wantStatus {
				t.Errorf("got status %d, want %d. Body: %s", resp.Code, tt.wantStatus, resp.Body.String())
			}

			if tt.wantStatus == http.StatusOK {
				var result map[string]any
				if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
					t.Fatalf("failed to unmarshal response: %v", err)
				}
				campaignData, ok := result["campaign"].(map[string]any)
				if !ok {
					t.Fatal("response missing 'campaign' field")
				}
				if campaignData["name"] != "My Campaign" {
					t.Errorf("got name %v, want 'My Campaign'", campaignData["name"])
				}
			}
		})
	}
}

func TestGetCampaignHandler_PlayerEnrollmentStatus(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	campaignUUID := uuid.New()
	matchUUID := uuid.New()
	now := time.Now()

	_, api := humatest.New(t)

	mockGet := &mockGetCampaign{
		fn: func(ctx context.Context, id uuid.UUID, uid uuid.UUID) (*campaignEntity.Campaign, error) {
			return &campaignEntity.Campaign{
				UUID:                    id,
				MasterUUID:              masterUUID,
				Name:                    "Player Campaign",
				BriefInitialDescription: "Brief",
				Description:             "Full",
				IsPublic:                true,
				CallLink:                "https://meet.example.com",
				StoryStartAt:            now,
				CreatedAt:               now,
				UpdatedAt:               now,
				Matches: []matchEntity.Summary{
					{
						UUID:                    matchUUID,
						CampaignUUID:            id,
						Title:                   "Match 1",
						BriefInitialDescription: "Intro",
						IsPublic:                true,
						GameScheduledAt:         now,
						StoryStartAt:            now,
						CreatedAt:               now,
						UpdatedAt:               now,
					},
				},
			}, nil
		},
	}

	enrollmentMock := &mockListPlayerEnrollments{
		statuses: map[uuid.UUID]string{matchUUID: "pending"},
	}

	handler := campaign.GetCampaignHandler(mockGet, enrollmentMock)

	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/campaigns/{uuid}",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, playerUUID)
	readMatch := func() map[string]any {
		t.Helper()
		resp := api.GetCtx(ctx, "/campaigns/"+campaignUUID.String())

		if resp.Code != http.StatusOK {
			t.Fatalf("got status %d, want %d. Body: %s", resp.Code, http.StatusOK, resp.Body.String())
		}

		var result map[string]any
		if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
			t.Fatalf("failed to unmarshal response: %v", err)
		}
		campaignData, ok := result["campaign"].(map[string]any)
		if !ok {
			t.Fatal("response missing 'campaign' field")
		}
		matches, ok := campaignData["matches"].([]any)
		if !ok {
			t.Fatal("response missing 'matches' field")
		}
		if len(matches) == 0 {
			t.Fatal("expected at least one match in response")
		}
		firstMatch, ok := matches[0].(map[string]any)
		if !ok {
			t.Fatal("expected first match to be an object")
		}
		if firstMatch["uuid"] != matchUUID.String() {
			t.Fatalf("got match %v, want %s", firstMatch["uuid"], matchUUID)
		}
		return firstMatch
	}
	firstMatch := readMatch()
	status, ok := firstMatch["myEnrollmentStatus"]
	if !ok {
		t.Fatal("expected 'myEnrollmentStatus' field in match")
	}
	if status != "pending" {
		t.Errorf("got myEnrollmentStatus %v, want 'pending'", status)
	}

	enrollmentMock.statuses = nil
	enrollmentMock.err = context.DeadlineExceeded
	if status, ok := readMatch()["myEnrollmentStatus"]; ok {
		t.Errorf("got myEnrollmentStatus %v after lookup failed, want field omitted", status)
	}
}

func TestGetCampaignHandler_PlayerSeesOwnPendingSheet(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	otherPlayerUUID := uuid.New()
	campaignUUID := uuid.New()
	sheetUUID := uuid.New()
	otherSheetUUID := uuid.New()
	now := time.Now()

	_, api := humatest.New(t)

	mockGet := &mockGetCampaign{
		fn: func(ctx context.Context, id uuid.UUID, uid uuid.UUID) (*campaignEntity.Campaign, error) {
			return &campaignEntity.Campaign{
				UUID:                    id,
				MasterUUID:              masterUUID,
				Name:                    "Player Campaign",
				BriefInitialDescription: "Brief",
				Description:             "Full",
				IsPublic:                true,
				CallLink:                "https://meet.example.com",
				StoryStartAt:            now,
				CreatedAt:               now,
				UpdatedAt:               now,
				PendingSheets: []csEntity.Summary{
					{
						UUID:       otherSheetUUID,
						PlayerUUID: &otherPlayerUUID,
						NickName:   "Other",
						Birthday:   now,
						CreatedAt:  now,
						UpdatedAt:  now,
					},
					{
						UUID:       sheetUUID,
						PlayerUUID: &playerUUID,
						NickName:   "MyChar",
						Birthday:   now,
						CreatedAt:  now,
						UpdatedAt:  now,
					},
				},
			}, nil
		},
	}

	handler := campaign.GetCampaignHandler(mockGet, &mockListPlayerEnrollments{})

	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/campaigns/{uuid}",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, playerUUID)
	resp := api.GetCtx(ctx, "/campaigns/"+campaignUUID.String())

	if resp.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d. Body: %s", resp.Code, http.StatusOK, resp.Body.String())
	}

	var result map[string]any
	if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	campaignData := result["campaign"].(map[string]any)

	mySheet, ok := campaignData["myPendingSheet"].(map[string]any)
	if !ok {
		t.Fatal("expected 'my_pending_sheet' field in player response")
	}
	if mySheet["nickName"] != "MyChar" {
		t.Errorf("got nickName %v, want 'MyChar'", mySheet["nickName"])
	}
	if mySheet["uuid"] != sheetUUID.String() {
		t.Errorf("got uuid %v, want %s", mySheet["uuid"], sheetUUID.String())
	}
}

func TestGetCampaignHandler_PrivateCampaignMemberGetsPlayerProjection(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	campaignUUID := uuid.New()
	now := time.Now()

	repo := &testutil.MockCampaignRepo{
		GetCampaignFn: func(ctx context.Context, id uuid.UUID) (*campaignEntity.Campaign, error) {
			return &campaignEntity.Campaign{
				UUID:         id,
				MasterUUID:   masterUUID,
				Name:         "Private",
				IsPublic:     false,
				StoryStartAt: now,
				CreatedAt:    now,
				UpdatedAt:    now,
			}, nil
		},
	}
	sheets := &testutil.MockCharacterSheetRepo{
		ExistsSheetInCampaignFn: func(ctx context.Context, p uuid.UUID, c uuid.UUID) (bool, error) {
			return p == playerUUID && c == campaignUUID, nil
		},
	}
	uc := campaignUC.NewGetCampaignUC(repo, sheets)

	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/campaigns/{uuid}",
	}, campaign.GetCampaignHandler(uc, &mockListPlayerEnrollments{}))

	ctx := context.WithValue(context.Background(), auth.UserIDKey, playerUUID)
	resp := api.GetCtx(ctx, "/campaigns/"+campaignUUID.String())
	if resp.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200. Body: %s", resp.Code, resp.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if _, ok := result["pendingSheets"]; ok {
		t.Error("player projection must not include pendingSheets")
	}

	strangerCtx := context.WithValue(context.Background(), auth.UserIDKey, uuid.New())
	resp = api.GetCtx(strangerCtx, "/campaigns/"+campaignUUID.String())
	if resp.Code != http.StatusForbidden {
		t.Fatalf("stranger got status %d, want 403", resp.Code)
	}
}
