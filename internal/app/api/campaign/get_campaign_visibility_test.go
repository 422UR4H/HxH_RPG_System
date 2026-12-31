package campaign_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/app/api/campaign"
	campaignUC "github.com/422UR4H/HxH_RPG_System/internal/application/campaign"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	campaignEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/campaign"
	cs "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
)

func TestGetCampaignSummaryVisibility(t *testing.T) {
	master, member, applicant, visitor := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	campaignID := uuid.New()
	type characterCard struct {
		UUID      uuid.UUID
		NickName  string
		AvatarURL string
	}
	npc := characterCard{uuid.New(), "Guia", "guia.png"}
	pc := characterCard{uuid.New(), "Lia", "lia.png"}
	pending := characterCard{uuid.New(), "Nilo", "nilo.png"}

	type matchCard struct {
		UUID               uuid.UUID
		Title              string
		MyEnrollmentStatus string
	}
	private := matchCard{UUID: uuid.New(), Title: "Reservada"}
	public := matchCard{UUID: uuid.New(), Title: "Aberta"}
	publicWithStatus := public
	publicWithStatus.MyEnrollmentStatus = "pending"

	c := campaignEntity.Campaign{
		UUID: campaignID, MasterUUID: master,
		CharacterSheets: []cs.Summary{
			{UUID: npc.UUID, MasterUUID: &master, NickName: npc.NickName, AvatarURL: &npc.AvatarURL},
			{UUID: pc.UUID, PlayerUUID: &member, NickName: pc.NickName, AvatarURL: &pc.AvatarURL},
		},
		PendingSheets: []cs.Summary{
			{UUID: pending.UUID, PlayerUUID: &applicant, NickName: pending.NickName, AvatarURL: &pending.AvatarURL},
		},
		Matches: []match.Summary{
			{UUID: private.UUID, Title: private.Title, IsPublic: false},
			{UUID: public.UUID, Title: public.Title, IsPublic: true},
		},
	}
	checker := &testutil.MockCharacterSheetRepo{
		ExistsSheetInCampaignFn: func(_ context.Context, player, id uuid.UUID) (bool, error) {
			return player == member && id == campaignID, nil
		},
	}
	for _, tc := range []struct {
		name           string
		publicCampaign bool
		viewer         uuid.UUID
		wantCode       int
		sheets         []characterCard
		matches        []matchCard
	}{
		{"public/master", true, master, 200, []characterCard{npc, pc}, []matchCard{private, public}},
		{"public/member", true, member, 200, []characterCard{pc}, []matchCard{private, publicWithStatus}},
		{"public/applicant", true, applicant, 200, []characterCard{pc}, []matchCard{publicWithStatus}},
		{"public/visitor", true, visitor, 200, []characterCard{pc}, []matchCard{public}},
		{"private/master", false, master, 200, []characterCard{npc, pc}, []matchCard{private, public}},
		{"private/member", false, member, 200, []characterCard{pc}, []matchCard{private, publicWithStatus}},
		{"private/applicant", false, applicant, 403, nil, nil},
		{"private/visitor", false, visitor, 403, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &testutil.MockCampaignRepo{
				GetCampaignFn: func(_ context.Context, _ uuid.UUID) (*campaignEntity.Campaign, error) {
					result := c
					result.IsPublic = tc.publicCampaign
					return &result, nil
				},
			}
			enrollments := &mockListPlayerEnrollments{}
			if tc.viewer == member || tc.viewer == applicant {
				enrollments.statuses = map[uuid.UUID]string{public.UUID: "pending"}
			}
			_, api := humatest.New(t)
			huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/campaigns/{uuid}"},
				campaign.GetCampaignHandler(campaignUC.NewGetCampaignUC(repo, checker), enrollments))
			ctx := context.WithValue(context.Background(), auth.UserIDKey, tc.viewer)
			resp := api.GetCtx(ctx, "/campaigns/"+campaignID.String())
			if resp.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", resp.Code, tc.wantCode)
			}
			if resp.Code != http.StatusOK {
				return
			}
			var body struct {
				Campaign struct {
					CharacterSheets []characterCard
					Matches         []matchCard
					MyPendingSheet  *characterCard
					PendingSheets   []characterCard
				}
			}
			if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			got := body.Campaign
			if !slices.Equal(got.CharacterSheets, tc.sheets) {
				t.Errorf("characterSheets = %v, want %v", got.CharacterSheets, tc.sheets)
			}
			if !slices.Equal(got.Matches, tc.matches) {
				t.Errorf("matches = %v, want %v", got.Matches, tc.matches)
			}
			if tc.viewer == applicant {
				if got.MyPendingSheet == nil || *got.MyPendingSheet != pending {
					t.Errorf("myPendingSheet = %v, want %v", got.MyPendingSheet, pending)
				}
			} else if got.MyPendingSheet != nil {
				t.Errorf("unexpected myPendingSheet = %v", got.MyPendingSheet)
			}
			if tc.viewer == master {
				if !slices.Equal(got.PendingSheets, []characterCard{pending}) {
					t.Errorf("pendingSheets = %v, want [%v]", got.PendingSheets, pending)
				}
			} else if got.PendingSheets != nil {
				t.Errorf("unexpected pendingSheets = %v", got.PendingSheets)
			}
		})
	}
}
