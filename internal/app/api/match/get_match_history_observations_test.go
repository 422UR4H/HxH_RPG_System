package match_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	cs "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	domainMatch "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
)

type observationFeed []skilltest.Observation

func (f observationFeed) ListObservationsForMatch(context.Context, uuid.UUID) ([]skilltest.Observation, error) {
	return f, nil
}

func TestObservationHistoryDoesNotRevealChecksOrCards(t *testing.T) {
	master, owner, viewer := uuid.New(), uuid.New(), uuid.New()
	matchID, actor, target := uuid.New(), uuid.New(), uuid.New()
	at := time.Now().UTC()
	first := skilltest.Observation{
		ID: uuid.New(), MatchID: matchID, ActorID: actor, TurnID: uuid.New(), ActionID: uuid.New(), EffectID: uuid.New(),
		Kind: "stealth", At: at, Everyone: true, Grants: map[uuid.UUID]time.Time{viewer: at},
		Stealth: &skilltest.Check{
			ID: uuid.New(), CharacterID: actor, State: skilltest.StateRolled, NoDifficulty: true,
			Producer: skilltest.ProducerSystem, Subject: skilltest.Subject{Skill: enum.Stealth},
			Against: &target, Outcome: &service.RollOutcome{Total: 15, AutoFailed: true},
			AutoFailKinds: []statuseffect.Kind{statuseffect.KindFreezing},
		},
		Readings: []skilltest.Reading{{
			TargetID: target, Grade: "success", Check: skilltest.Check{
				ID: uuid.New(), CharacterID: target, State: skilltest.StateRolled,
				Subject: skilltest.Subject{Skill: enum.Tact}, Outcome: &service.RollOutcome{Total: 41},
			},
		}},
	}
	feed := observationFeed{first, {ID: uuid.New(), Kind: "search", MatchID: matchID, ActorID: actor, At: at.Add(time.Second)}}
	uc := match.NewGetMatchHistoryUC(&testutil.MockMatchRepo{
		GetMatchFn: func(context.Context, uuid.UUID) (*domainMatch.Match, error) {
			return &domainMatch.Match{UUID: matchID, MasterUUID: master, IsPublic: true}, nil
		},
		ListParticipantsByMatchUUIDFn: func(context.Context, uuid.UUID) ([]*domainMatch.Participant, error) {
			return []*domainMatch.Participant{
				{Sheet: cs.Summary{UUID: actor, PlayerUUID: &owner, NickName: "Caçador"}},
				{Sheet: cs.Summary{UUID: target, PlayerUUID: &viewer, NickName: "Vigia"}},
			}, nil
		},
	}, &fakeRoundTree{}, nil, nil, nil, nil).WithObservations(feed)
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	for name, user := range map[string]uuid.UUID{"master": master, "owner": owner, "viewer": viewer, "outsider": uuid.New()} {
		t.Run(name, func(t *testing.T) {
			resp := api.GetCtx(context.WithValue(context.Background(), auth.UserIDKey, user), "/matches/"+matchID.String()+"/history")
			if resp.Code != http.StatusOK {
				t.Fatal(resp.Code, resp.Body.String())
			}
			raw := resp.Body.String()
			var body struct {
				Characters   map[uuid.UUID]any `json:"characters"`
				Observations []map[string]any  `json:"observations"`
			}
			if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			disallow := func(parts ...string) {
				t.Helper()
				for _, part := range parts {
					if strings.Contains(raw, part) {
						t.Fatalf("dado indevido %q em %s", part, raw)
					}
				}
			}
			disallow(viewer.String(), "grants", "everyone")
			switch user {
			case master:
				if len(body.Observations) != 2 || len(body.Characters) != 2 || !strings.Contains(raw, first.ActionID.String()) ||
					!strings.Contains(raw, `"readings":[]`) || !strings.Contains(raw, `"grade":"success"`) || !strings.Contains(raw, `"total":41`) || !strings.Contains(raw, string(statuseffect.KindFreezing)) {
					t.Fatal(raw)
				}
				stealth := body.Observations[0]["stealth"].(map[string]any)
				if _, ok := stealth["difficulty"]; ok {
					t.Fatalf("CD artificial: %s", raw)
				}
			case owner:
				if len(body.Observations) != 1 || len(body.Characters) != 1 || !strings.Contains(raw, "Caçador") ||
					!strings.Contains(raw, `"autoFailedBy":[]`) || !strings.Contains(raw, `"total":15`) {
					t.Fatal(raw)
				}
				disallow("Vigia", target.String(), first.ID.String(), first.EffectID.String(), first.ActionID.String(), first.TurnID.String(),
					"grade", "readings", "search", "difficulty", "against", string(statuseffect.KindFreezing))
			default:
				if len(body.Characters) != 0 {
					t.Fatal(raw)
				}
				disallow("observations", "Vigia", "Caçador", target.String(), actor.String())
			}
		})
	}
}
