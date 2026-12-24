package match_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	authUC "github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	cs "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	domainMatch "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
)

func TestGetMatchHistoryHandler(t *testing.T) {
	userUUID := uuid.New()
	matchUUID := uuid.New()
	actorID := uuid.New()
	now := time.Now()

	// thirdPartyProjectedScenes is what the use case returns to a viewer who is NEITHER the
	// master NOR the owner — i.e. already run through service.ProjectAction. The reaction
	// arrives demoted (dodge, not closedDodge) and its Evasion skill entry is simply absent.
	// This handler must serialize that as-is: no second filter here.
	thirdPartyProjectedScenes := func() []match.HistoryScene {
		mainAction := action.NewAction(actorID, []uuid.UUID{uuid.New()}, uuid.Nil,
			[]action.Skill{{SkillName: enum.Legerity.String()}},
			action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil,
		)
		reaction := action.NewAction(actorID, nil, uuid.New(),
			[]action.Skill{{SkillName: enum.Legerity.String()}}, // Evasion already stripped upstream
			action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{}, nil, nil,
		)
		reaction.ReactionKind = action.ReactDodge // already demoted upstream

		return []match.HistoryScene{{
			UUID: uuid.New(), Category: "combat", CreatedAt: now,
			Rounds: []match.HistoryRound{{
				UUID: uuid.New(), Mode: "combat", CreatedAt: now,
				Turns: []match.HistoryTurn{{
					UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
					Action:    *mainAction,
					Reactions: []action.Action{*reaction},
				}},
			}},
		}}
	}

	tests := []struct {
		name       string
		ucFn       func(ctx context.Context, matchID, uid uuid.UUID) (*match.GetMatchHistoryResult, error)
		wantStatus int
	}{
		{
			name: "200 with a third party's reaction demoted",
			ucFn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
				return &match.GetMatchHistoryResult{Scenes: thirdPartyProjectedScenes()}, nil
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "200 with empty history",
			ucFn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
				return &match.GetMatchHistoryResult{Scenes: []match.HistoryScene{}}, nil
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "404 on ErrMatchNotFound",
			ucFn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
				return nil, match.ErrMatchNotFound
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "403 on ErrInsufficientPermissions",
			ucFn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
				return nil, authUC.ErrInsufficientPermissions
			},
			wantStatus: http.StatusForbidden,
		},
		{
			name: "500 on generic error",
			ucFn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
				return nil, errors.New("boom")
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, api := humatest.New(t)
			handler := apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{fn: tc.ucFn})

			huma.Register(api, huma.Operation{
				Method: http.MethodGet,
				Path:   "/matches/{uuid}/history",
			}, handler)

			ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
			resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")

			if resp.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d. Body: %s", resp.Code, tc.wantStatus, resp.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				return
			}

			var body map[string]any
			if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			scenes, ok := body["scenes"].([]any)
			if !ok {
				t.Fatal("response missing 'scenes' array")
			}
			if tc.name == "200 with empty history" {
				if len(scenes) != 0 {
					t.Fatalf("len(scenes) = %d, want 0", len(scenes))
				}
				return
			}

			scene := scenes[0].(map[string]any)
			round := scene["rounds"].([]any)[0].(map[string]any)
			turn := round["turns"].([]any)[0].(map[string]any)
			reactions := turn["reactions"].([]any)
			if len(reactions) != 1 {
				t.Fatalf("len(reactions) = %d, want 1", len(reactions))
			}
			reaction := reactions[0].(map[string]any)

			if got := reaction["reactionKind"]; got != "dodge" {
				t.Fatalf("reactionKind = %v, want \"dodge\" — the label is the leak", got)
			}
			skills, _ := reaction["skills"].([]any)
			for _, s := range skills {
				skill := s.(map[string]any)
				if skill["skillName"] == enum.Evasion.String() {
					t.Fatal("the Evasion skill entry leaked to a third party")
				}
			}
		})
	}
}

// TestGetMatchHistoryCarriesSystemBias is the last leg of the SystemBias round trip: the
// column and the decode put it back on the domain Action, and this handler is what lets the
// front read it.
//
// It is exposed for the reason this surface already exposes RollCheckResponse.attempts to
// every viewer: the bias is public by omission. Both dice sets AND the result already travel,
// so which set the engine read is derivable — withholding the field only forces the client
// into the algebra that ReactionTotal exists to spare it.
//
// RollCondition is NOT the same call and stays internal: the master's intervention has its
// own surface in overridden_action_values.
func TestGetMatchHistoryCarriesSystemBias(t *testing.T) {
	userUUID, matchUUID, actorID := uuid.New(), uuid.New(), uuid.New()
	now := time.Now()

	mainAction := action.NewAction(actorID, nil, uuid.Nil, nil,
		action.ActionSpeed{}, nil, nil, nil, nil, nil, nil,
		&action.Interact{Kind: action.InteractOpen},
	)
	reaction := action.NewAction(actorID, nil, mainAction.GetID(), nil,
		action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{}, nil, nil,
	)
	reaction.ReactionKind = action.ReactDodge
	reaction.SystemBias = -1

	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "combat", CreatedAt: now,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "combat", CreatedAt: now,
			Turns: []match.HistoryTurn{{
				UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
				Action:    *mainAction,
				Reactions: []action.Action{*reaction},
			}},
		}},
	}}

	_, api := humatest.New(t)
	handler := apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
		fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return &match.GetMatchHistoryResult{Scenes: scenes}, nil
		},
	})
	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/matches/{uuid}/history",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
	resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}

	var body struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Action struct {
						SystemBias int `json:"systemBias"`
						Interact   *struct {
							Kind string `json:"kind"`
						} `json:"interact"`
					} `json:"action"`
					Reactions []struct {
						SystemBias int `json:"systemBias"`
					} `json:"reactions"`
				} `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v — body: %s", err, resp.Body.String())
	}

	turn := body.Scenes[0].Rounds[0].Turns[0]
	if turn.Action.Interact == nil || turn.Action.Interact.Kind != string(action.InteractOpen) {
		t.Fatalf("the interaction is missing from the response: %s", resp.Body.String())
	}
	if len(turn.Reactions) != 1 {
		t.Fatalf("reactions = %d, want 1", len(turn.Reactions))
	}
	if turn.Reactions[0].SystemBias != -1 {
		t.Errorf("reaction systemBias = %d, want -1 — the Disadvantage it was charged under",
			turn.Reactions[0].SystemBias)
	}
	// The action itself was charged nothing, and must read back as nothing rather than
	// inheriting its reaction's bias.
	if turn.Action.SystemBias != 0 {
		t.Errorf("the action's systemBias = %d, want 0", turn.Action.SystemBias)
	}
}

// TestGetMatchHistoryCarriesPayouts is the REST half of the same pair as the WebSocket's
// TestResolutionUpdatedPayloadCarriesPayouts: the deny-list lives in
// service.ProjectResolution (already applied upstream by the use case) and the field that
// makes it observable lives in this DTO.
//
// The scenes here are what a THIRD PARTY's use case already returned, i.e. post-projection:
// the repel keeps its label and its payout, the closed dodge arrives demoted to "dodge" with
// its reserve already stripped. This handler must serialize that as-is — no second filter.
func TestGetMatchHistoryCarriesPayouts(t *testing.T) {
	userUUID, matchUUID := uuid.New(), uuid.New()
	repelTarget, attacker := uuid.New(), uuid.New()
	now := time.Now()

	act := action.NewAction(attacker, []uuid.UUID{repelTarget}, uuid.Nil, nil,
		action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)

	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "combat", CreatedAt: now,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "combat", CreatedAt: now,
			Turns: []match.HistoryTurn{{
				UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
				Action: *act,
				Resolution: &service.TurnResolution{
					IsSettled: true,
					CharacterResults: []service.CharacterResult{{
						TargetID: repelTarget, ReactionKind: string(action.ReactRepel),
						Ladder: service.LadderOutcome{Rung: service.RungNearMiss, Difference: 3},
						Payouts: []domainMatch.Modifier{{
							Amount: -3, Applies: domainMatch.DimActionSpeed,
							Source: domainMatch.SourceSystem, Against: domainMatch.ScopeAnyone(),
							ExpiresAt: domainMatch.LifetimeNextOwnAct,
							Reason:    "repel: near miss penalty",
						}},
					}},
				},
			}},
		}},
	}}

	_, api := humatest.New(t)
	handler := apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
		fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return &match.GetMatchHistoryResult{Scenes: scenes}, nil
		},
	})
	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/matches/{uuid}/history",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
	resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}

	var body struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Resolution struct {
						Targets []struct {
							Payouts []struct {
								Amount      int    `json:"amount"`
								Applies     string `json:"applies"`
								Source      string `json:"source"`
								AgainstKind string `json:"againstKind"`
								ExpiresAt   string `json:"expiresAt"`
								Reason      string `json:"reason"`
							} `json:"payouts"`
						} `json:"targets"`
					} `json:"resolution"`
				} `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v — body: %s", err, resp.Body.String())
	}

	targets := body.Scenes[0].Rounds[0].Turns[0].Resolution.Targets
	if len(targets) != 1 {
		t.Fatalf("targets = %d, want 1", len(targets))
	}
	if len(targets[0].Payouts) != 1 {
		t.Fatalf("the repel penalty is missing from the history: %s", resp.Body.String())
	}
	got := targets[0].Payouts[0]
	if got.Amount != -3 || got.Applies != string(domainMatch.DimActionSpeed) ||
		got.Source != string(domainMatch.SourceSystem) ||
		got.AgainstKind != domainMatch.ScopeAnyone().Kind() ||
		got.ExpiresAt != string(domainMatch.LifetimeNextOwnAct) ||
		got.Reason != "repel: near miss penalty" {
		t.Errorf("payout = %+v, want the near-miss penalty verbatim", got)
	}
}

// TestGetMatchHistoryCarriesTheEscape: an escape's verdict and the master's landing are
// persisted with the turn (B13), and the history shows them in the SAME shape the WebSocket's
// resolution_updated does — awaitsMaster derived the same way. A settled "awaitsMaster: true"
// reads as "it failed and nobody chose, so the piece stayed".
func TestGetMatchHistoryCarriesTheEscape(t *testing.T) {
	userUUID, matchUUID := uuid.New(), uuid.New()
	escaped, landed, stayed, dodged, attacker := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Now()
	landing := [3]int{7, 6, 0}

	act := action.NewAction(attacker, []uuid.UUID{escaped, landed, stayed, dodged}, uuid.Nil, nil,
		action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)

	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "battle", CreatedAt: now,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "Free", CreatedAt: now,
			Turns: []match.HistoryTurn{{
				UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
				Action: *act,
				// What the use case grants a reader who may see the landing — the mapping's
				// own default hides it.
				ShownLandings: map[uuid.UUID]bool{landed: true},
				Resolution: &service.TurnResolution{
					IsSettled: true,
					CharacterResults: []service.CharacterResult{
						{TargetID: escaped, ReactionKind: string(action.ReactEscape),
							Escape: &service.EscapeResult{MovePassed: true, DodgePassed: true, Escaped: true}},
						{TargetID: landed, ReactionKind: string(action.ReactEscape),
							Escape: &service.EscapeResult{DodgePassed: true, Landing: &landing}},
						{TargetID: stayed, ReactionKind: string(action.ReactEscape),
							Escape: &service.EscapeResult{MovePassed: true}},
						{TargetID: dodged, ReactionKind: string(action.ReactDodge)},
					},
				},
			}},
		}},
	}}

	_, api := humatest.New(t)
	handler := apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
		fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return &match.GetMatchHistoryResult{Scenes: scenes}, nil
		},
	})
	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/matches/{uuid}/history",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
	resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}

	type escapeJSON struct {
		Escaped      bool    `json:"escaped"`
		MovePassed   bool    `json:"movePassed"`
		DodgePassed  bool    `json:"dodgePassed"`
		AwaitsMaster bool    `json:"awaitsMaster"`
		Landing      *[3]int `json:"landing"`
	}
	var body struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Resolution struct {
						Targets []struct {
							TargetID uuid.UUID   `json:"targetId"`
							Escape   *escapeJSON `json:"escape"`
						} `json:"targets"`
					} `json:"resolution"`
				} `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v — body: %s", err, resp.Body.String())
	}
	got := map[uuid.UUID]*escapeJSON{}
	for _, tr := range body.Scenes[0].Rounds[0].Turns[0].Resolution.Targets {
		got[tr.TargetID] = tr.Escape
	}

	if e := got[escaped]; e == nil || !e.Escaped || !e.MovePassed || !e.DodgePassed || e.AwaitsMaster || e.Landing != nil {
		t.Errorf("escaped target = %+v, want escaped with no landing", e)
	}
	if e := got[landed]; e == nil || e.Escaped || e.AwaitsMaster || e.Landing == nil || *e.Landing != landing {
		t.Errorf("landed target = %+v, want a failed escape carrying landing %v", e, landing)
	}
	if e := got[stayed]; e == nil || e.Escaped || !e.MovePassed || e.DodgePassed || !e.AwaitsMaster || e.Landing != nil {
		t.Errorf("stayed target = %+v, want a failed escape with awaitsMaster and no landing", e)
	}
	if e := got[dodged]; e != nil {
		t.Errorf("a dodge carries an escape: %+v", e)
	}
	if strings.Count(resp.Body.String(), `"escape":`) != 3 {
		t.Errorf("want exactly three escape keys (none on the dodge); body: %s", resp.Body.String())
	}
}

// TestGetMatchHistoryCarriesEngineFaults is the DTO half of the pair whose other half is
// TestGetMatchHistoryProjectsEngineFaults in the use case package.
//
// The scenes here are what the MASTER's use case already returned — post-projection, so the
// faults are still on the resolution. Dropping them in the mapping would be the same silent
// swallow that two of this PR's five bugs were, one layer up and with the information already
// paid for and stored: resolution_record.go persists Errors precisely because "a history that
// kept the silence would read back, a year later, as a turn that simply never targeted them",
// and that is just as true of a DTO that decodes the row and then discards the field.
//
// "The master gets it live over the WebSocket" is not an answer: that assumes a master
// connected and looking at that instant. The history exists because the live path is
// ephemeral.
func TestGetMatchHistoryCarriesEngineFaults(t *testing.T) {
	userUUID, matchUUID, ghost := uuid.New(), uuid.New(), uuid.New()
	now := time.Now()

	act := action.NewAction(uuid.New(), []uuid.UUID{ghost}, uuid.Nil, nil,
		action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)

	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "combat", CreatedAt: now,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "combat", CreatedAt: now,
			Turns: []match.HistoryTurn{{
				UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
				Action: *act,
				Resolution: &service.TurnResolution{
					IsSettled: true,
					Errors: []service.ResolutionError{{
						Subject: ghost,
						Kind:    service.ResolutionErrUnknownTarget,
						Detail:  "action target is neither a character nor a wall segment",
					}},
				},
			}},
		}},
	}}

	_, api := humatest.New(t)
	handler := apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
		fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return &match.GetMatchHistoryResult{Scenes: scenes}, nil
		},
	})
	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/matches/{uuid}/history",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
	resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}

	var body struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Resolution struct {
						Errors []struct {
							Subject uuid.UUID `json:"subject"`
							Kind    string    `json:"kind"`
							Detail  string    `json:"detail"`
						} `json:"errors"`
					} `json:"resolution"`
				} `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v — body: %s", err, resp.Body.String())
	}

	errs := body.Scenes[0].Rounds[0].Turns[0].Resolution.Errors
	if len(errs) != 1 {
		t.Fatalf("the engine fault is missing from the history: %s", resp.Body.String())
	}
	if errs[0].Subject != ghost {
		t.Errorf("subject = %s, want the target the engine could not classify (%s)",
			errs[0].Subject, ghost)
	}
	if errs[0].Kind != string(service.ResolutionErrUnknownTarget) {
		t.Errorf("kind = %q, want %q", errs[0].Kind, service.ResolutionErrUnknownTarget)
	}
	if errs[0].Detail == "" {
		t.Error("detail was dropped — it is the only part a human can read")
	}

	t.Run("a clean resolution omits the key", func(t *testing.T) {
		clean := scenes
		clean[0].Rounds[0].Turns[0].Resolution = &service.TurnResolution{IsSettled: true}
		resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
		if strings.Contains(resp.Body.String(), `"errors"`) {
			t.Errorf("a clean resolution advertised an errors key: %s", resp.Body.String())
		}
	})
}

func TestGetMatchHistoryProjectsAStoppedChain(t *testing.T) {
	userUUID, matchUUID := uuid.New(), uuid.New()
	stopped, plain, attacker := uuid.New(), uuid.New(), uuid.New()
	now := time.Now()

	act := action.NewAction(attacker, []uuid.UUID{stopped, plain}, uuid.Nil, nil,
		action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)

	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "combat", CreatedAt: now,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "combat", CreatedAt: now,
			Turns: []match.HistoryTurn{{
				UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
				Action: *act,
				Resolution: &service.TurnResolution{
					IsSettled: true,
					CharacterResults: []service.CharacterResult{
						{TargetID: stopped, AttackStopped: true},
						{TargetID: plain},
					},
				},
			}},
		}},
	}}

	_, api := humatest.New(t)
	handler := apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
		fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return &match.GetMatchHistoryResult{Scenes: scenes}, nil
		},
	})
	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/matches/{uuid}/history",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
	resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}

	var body struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Resolution struct {
						Targets []map[string]any `json:"targets"`
					} `json:"resolution"`
				} `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v — body: %s", err, resp.Body.String())
	}
	targets := body.Scenes[0].Rounds[0].Turns[0].Resolution.Targets
	if len(targets) != 2 {
		t.Fatalf("targets = %d, want 2", len(targets))
	}
	if targets[0]["avoided"] != true || targets[0]["attackStopped"] != true {
		t.Errorf("stopped target = %v, want avoided and attackStopped true", targets[0])
	}
	if targets[1]["avoided"] != false {
		t.Errorf("plain target avoided = %v, want false", targets[1]["avoided"])
	}
	if _, present := targets[1]["attackStopped"]; present {
		t.Errorf("attackStopped must be omitted when false: %v", targets[1])
	}
}

// TestGetMatchHistoryCarriesTheDamageSkill pins the history's damageSkill: the skill that
// measured the damage reaches the table, like rawDamage, once the turn is settled. A turn
// with no attack — and every turn recorded before Phase 8 — omits the key.
func TestGetMatchHistoryCarriesTheDamageSkill(t *testing.T) {
	userUUID, matchUUID := uuid.New(), uuid.New()
	now := time.Now()

	act := action.NewAction(uuid.New(), nil, uuid.Nil, nil,
		action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)

	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "combat", CreatedAt: now,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "combat", CreatedAt: now,
			Turns: []match.HistoryTurn{{
				UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
				Action:     *act,
				Resolution: &service.TurnResolution{IsSettled: true, DamageSkill: "Grab"},
			}},
		}},
	}}

	_, api := humatest.New(t)
	handler := apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
		fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return &match.GetMatchHistoryResult{Scenes: scenes}, nil
		},
	})
	huma.Register(api, huma.Operation{
		Method: http.MethodGet,
		Path:   "/matches/{uuid}/history",
	}, handler)

	ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
	resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}

	var body struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Resolution struct {
						DamageSkill string `json:"damageSkill"`
					} `json:"resolution"`
				} `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v — body: %s", err, resp.Body.String())
	}
	if got := body.Scenes[0].Rounds[0].Turns[0].Resolution.DamageSkill; got != "Grab" {
		t.Errorf("damageSkill = %q, want Grab — body: %s", got, resp.Body.String())
	}

	t.Run("a turn with no damage skill omits the key", func(t *testing.T) {
		scenes[0].Rounds[0].Turns[0].Resolution = &service.TurnResolution{IsSettled: true}
		resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
		if strings.Contains(resp.Body.String(), `"damageSkill"`) {
			t.Errorf("a resolution with no damage skill advertised the key: %s", resp.Body.String())
		}
	})
}

// TestGetMatchHistoryTimesAreNano (revisão final do PR 2, achado 4): cena, round e turno saem em
// RFC3339Nano, como os eventos — a abertura real do turno tem microssegundos, e cortar em
// segundo a punha antes de um evento do mesmo segundo.
func TestGetMatchHistoryTimesAreNano(t *testing.T) {
	at := time.Date(2026, 11, 20, 10, 0, 0, 123456000, time.UTC)
	finished := at.Add(time.Second)
	act := action.NewAction(uuid.New(), nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "combat", CreatedAt: at, FinishedAt: &finished,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "combat", CreatedAt: at, FinishedAt: &finished,
			Turns: []match.HistoryTurn{{UUID: uuid.New(), CreatedAt: at, FinishedAt: finished, Action: *act}},
		}},
	}}
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"},
		apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{fn: func(context.Context, uuid.UUID, uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return &match.GetMatchHistoryResult{Scenes: scenes}, nil
		}}))
	ctx := context.WithValue(context.Background(), auth.UserIDKey, uuid.New())
	resp := api.GetCtx(ctx, "/matches/"+uuid.New().String()+"/history")
	var w struct {
		Scenes []struct {
			CreatedAt, FinishedAt string
			Rounds                []struct {
				CreatedAt, FinishedAt string
				Turns                 []struct{ CreatedAt, FinishedAt string } `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &w); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, resp.Body.String())
	}
	wantAt, wantFin := "2026-11-20T10:00:00.123456Z", "2026-11-20T10:00:01.123456Z"
	sc := w.Scenes[0]
	ro := sc.Rounds[0]
	tu := ro.Turns[0]
	for name, got := range map[string][2]string{
		"scene": {sc.CreatedAt, sc.FinishedAt}, "round": {ro.CreatedAt, ro.FinishedAt}, "turn": {tu.CreatedAt, tu.FinishedAt},
	} {
		if got[0] != wantAt || got[1] != wantFin {
			t.Errorf("%s createdAt/finishedAt = %q/%q, want %q/%q", name, got[0], got[1], wantAt, wantFin)
		}
	}
}

// TestGetMatchHistoryCarriesTheChain: a corrente da ação e a da reação saem em turns[].action.chain
// e turns[].reactions[].chain, na forma do action_chain_updated; sem corrente, a chave some.
func TestGetMatchHistoryCarriesTheChain(t *testing.T) {
	userUUID, matchUUID := uuid.New(), uuid.New()
	actor, reactor := uuid.New(), uuid.New()
	now := time.Now()
	act := action.NewAction(actor, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	re := action.NewAction(reactor, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	chk := &skilltest.Check{
		ID: uuid.New(), CharacterID: actor, Subject: skilltest.Subject{Skill: enum.Stealth},
		State: skilltest.StateRolled, Display: skilltest.DisplayExplicit,
		Outcome: &service.RollOutcome{Total: 12}, Difficulty: skilltest.Difficulty{Value: 10},
	}
	chain := skilltest.Chain{
		ActionID: act.GetID(), ActorID: actor, Origin: skilltest.OriginAction,
		Steps: []skilltest.Step{{Kind: skilltest.StepTest, TestID: chk.ID}}, Tests: []*skilltest.Check{chk},
	}
	scenes := []match.HistoryScene{{
		UUID: uuid.New(), Category: "combat", CreatedAt: now,
		Rounds: []match.HistoryRound{{
			UUID: uuid.New(), Mode: "combat", CreatedAt: now,
			Turns: []match.HistoryTurn{{
				UUID: uuid.New(), CreatedAt: now, FinishedAt: now,
				Action: *act, Reactions: []action.Action{*re},
				ActionChain: &match.HistoryChain{Chain: chain, Master: true},
			}},
		}},
	}}
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"},
		apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
			fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
				return &match.GetMatchHistoryResult{Scenes: scenes}, nil
			},
		}))
	ctx := context.WithValue(context.Background(), auth.UserIDKey, userUUID)
	resp := api.GetCtx(ctx, "/matches/"+matchUUID.String()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}
	var body struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Action struct {
						Chain map[string]any `json:"chain"`
					} `json:"action"`
					Reactions []map[string]any `json:"reactions"`
				} `json:"turns"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	tu := body.Scenes[0].Rounds[0].Turns[0]
	if tu.Action.Chain["origin"] != "action" || len(tu.Action.Chain["tests"].([]any)) != 1 {
		t.Errorf("action chain = %v", tu.Action.Chain)
	}
	if _, has := tu.Reactions[0]["chain"]; has {
		t.Errorf("a reaction without a chain must omit the key: %v", tu.Reactions[0])
	}
}

type strikeHistory struct {
	match.IRoundRepository
	turn  match.HistoryTurn
	tests []skilltest.Check
}

func (r strikeHistory) FindMatchHistory(context.Context, uuid.UUID) ([]match.HistoryScene, error) {
	return []match.HistoryScene{{UUID: uuid.New(), Rounds: []match.HistoryRound{{UUID: uuid.New(), Turns: []match.HistoryTurn{r.turn}}}}}, nil
}

func (r strikeHistory) ListAutomaticForMatch(context.Context, uuid.UUID) ([]skilltest.Check, error) {
	return r.tests, nil
}

func TestCounterattackRoundTrip(t *testing.T) {
	master, owner, third, blind := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	matchID, actor := uuid.New(), uuid.New()
	at := time.Now()
	makeAction := func(actor, parent uuid.UUID, kind action.ReactionKind) *action.Action {
		a := action.NewAction(actor, nil, parent, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		a.ReactionKind = kind
		return a
	}
	root := makeAction(actor, uuid.Nil, "")
	history := strikeHistory{turn: match.HistoryTurn{
		UUID: uuid.New(), Action: *root, CreatedAt: at, FinishedAt: at,
		Resolution:       &service.TurnResolution{IsSettled: true},
		ActionHiddenFrom: match.HiddenFrom{}, ReactionHiddenFrom: map[uuid.UUID]match.HiddenFrom{},
	}}
	participants := []*domainMatch.Participant{{Sheet: cs.Summary{UUID: actor, PlayerUUID: &owner}}}
	for i := range 2 {
		striker := uuid.New()
		participants = append(participants, &domainMatch.Participant{Sheet: cs.Summary{UUID: striker, NickName: "Guard"}})
		strike := makeAction(striker, root.GetID(), action.ReactCounterattack)
		strike.TargetID = []uuid.UUID{actor}
		answer := makeAction(actor, strike.GetID(), action.ReactDefault)
		result := service.CharacterResult{TargetID: actor, ReactionID: answer.GetID(), ReactionKind: "default", Hit: service.RollOutcome{Total: 30 + i}, EffectiveDamage: 19 + i}
		if i == 0 {
			answer.ReactionKind = action.ReactClosedEscape
			result.ReactionKind = "closedEscape"
			result.Escape = &service.EscapeResult{Landing: &[3]int{7, 8}}
		}
		history.turn.Action.TargetID = append(history.turn.Action.TargetID, striker)
		// A projeção precisa ler o vínculo, mesmo quando a filha vem antes.
		history.turn.Reactions = append(history.turn.Reactions, *answer, *strike)
		record := statuseffect.HiddenRecord{Effect: uuid.New(), PerceivedBy: []uuid.UUID{owner, third}}
		history.turn.ActionHiddenFrom[striker] = record
		history.turn.ReactionHiddenFrom[strike.GetID()] = match.HiddenFrom{striker: record}
		history.turn.Resolution.Counterattacks = append(history.turn.Resolution.Counterattacks, service.CounterattackResult{
			ActionID: strike.GetID(), ActorID: striker, Result: result,
		})
		history.tests = append(history.tests, skilltest.Check{
			ID: uuid.New(), CharacterID: actor, Origin: skilltest.Origin{Kind: skilltest.OriginAutomatic, ActionID: strike.GetID()},
			Cause: skilltest.CauseHit, Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
			State: skilltest.StateRolled, Difficulty: skilltest.Difficulty{Value: 19 + i},
			Outcome: &service.RollOutcome{Total: 4 + i}, ResolvedAt: &at,
			Viewers: []skilltest.Viewer{{PlayerID: owner, GrantedAt: at}, {PlayerID: blind, GrantedAt: at}},
		})
	}
	uc := match.NewGetMatchHistoryUC(&testutil.MockMatchRepo{
		GetMatchFn: func(context.Context, uuid.UUID) (*domainMatch.Match, error) {
			return &domainMatch.Match{UUID: matchID, MasterUUID: master, IsPublic: true}, nil
		},
		ListParticipantsByMatchUUIDFn: func(context.Context, uuid.UUID) ([]*domainMatch.Participant, error) {
			return participants, nil
		},
	}, history, nil, nil, nil, nil).WithAutomaticTests(history)
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	for name, id := range map[string]uuid.UUID{"master": master, "owner": owner, "third": third, "hidden": blind} {
		t.Run(name, func(t *testing.T) {
			resp := api.GetCtx(context.WithValue(context.Background(), auth.UserIDKey, id), "/matches/"+matchID.String()+"/history")
			if resp.Code != 200 {
				t.Fatal(resp.Code, resp.Body.String())
			}
			var got apiMatch.GetMatchHistoryResponseBody
			if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			turn := got.Scenes[0].Rounds[0].Turns[0]
			if id == blind {
				if len(got.Characters) != 1 || len(turn.AutomaticTests) != 0 || len(turn.Reactions) != 0 || len(turn.Resolution.Counterattacks) != 0 ||
					strings.Contains(resp.Body.String(), history.turn.Reactions[1].GetID().String()) || strings.Contains(resp.Body.String(), "Guard") {
					t.Fatal("leaked parent", resp.Body.String())
				}
				return
			}
			if len(got.Characters) != 3 || len(turn.Resolution.Counterattacks) != 2 || len(turn.Reactions) != 4 {
				t.Fatal("missing strikes", resp.Body.String())
			}
			for i, strike := range turn.Resolution.Counterattacks {
				result := strike.Result
				if strike.ActionID != history.turn.Reactions[2*i+1].GetID() || result.HitTotal == nil || *result.HitTotal != 30+i || result.Reaction == nil || result.Reaction.ReactionID != history.turn.Reactions[2*i].GetID() {
					t.Fatalf("wrong link %+v", strike)
				}
				if id == third {
					if result.Stun != nil || (i == 0 && (result.Reaction.Kind != "escape" || result.Escape == nil || result.Escape.Landing != nil)) {
						t.Fatalf("private defense %+v", result)
					}
				} else if result.Stun == nil || result.Stun.FinalDamage != 19+i || (result.Stun.Outcome != nil) != (id == master) || (i == 0 && (result.Reaction.Kind != "closedEscape" || result.Escape == nil || result.Escape.Landing == nil)) {
					t.Fatalf("defense %+v stun %+v", result, result.Stun)
				}
			}
		})
	}
}

type feintChains map[uuid.UUID]skilltest.Chain

func (c feintChains) ListChainsForMatch(context.Context, uuid.UUID) (map[uuid.UUID]skilltest.Chain, error) {
	return c, nil
}

func TestFeintAudience(t *testing.T) {
	master, actor, target, third, blind := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	at := time.Now()
	root := action.NewAction(actor, []uuid.UUID{target, uuid.New()}, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)
	history := strikeHistory{turn: match.HistoryTurn{
		UUID: uuid.New(), Action: *root, CreatedAt: at, FinishedAt: at,
		ActionHiddenFrom: match.HiddenFrom{actor: statuseffect.HiddenRecord{Effect: uuid.New(), PerceivedBy: []uuid.UUID{third}}},
		Resolution: &service.TurnResolution{IsSettled: true, ActionResult: service.RollResult{SkillName: "Accuracy", Total: 10},
			CharacterResults: []service.CharacterResult{
				{TargetID: target, Hit: service.RollOutcome{SkillName: "Accuracy", Total: 23}},
				{TargetID: root.TargetID[1], Hit: service.RollOutcome{SkillName: "Accuracy", Total: 10}},
			}},
	}}
	test := &skilltest.Check{ID: uuid.New(), CharacterID: actor, State: skilltest.StateRolled, Display: skilltest.DisplaySecret,
		Subject: skilltest.Subject{Skill: enum.Acrobatics}, Difficulty: skilltest.Difficulty{Value: 10}, Outcome: &service.RollOutcome{Total: 8}}
	chains := feintChains{}
	id := uuid.New()
	uc := match.NewGetMatchHistoryUC(&testutil.MockMatchRepo{
		GetMatchFn: func(context.Context, uuid.UUID) (*domainMatch.Match, error) {
			return &domainMatch.Match{UUID: id, MasterUUID: master, IsPublic: true}, nil
		},
		ListParticipantsByMatchUUIDFn: func(context.Context, uuid.UUID) ([]*domainMatch.Participant, error) { return nil, nil },
	}, history, nil, nil, nil, nil).WithChains(chains)
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	for _, tc := range []struct {
		name   string
		reader uuid.UUID
		secret bool
	}{
		{"third", third, false}, {"hidden actor", blind, false}, {"secret difficulty", third, true}, {"master", master, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.secret {
				chains[root.GetID()] = skilltest.Chain{ActionID: root.GetID(), ActorID: actor, Origin: skilltest.OriginAction,
					Tests: []*skilltest.Check{test}, Steps: []skilltest.Step{{Kind: skilltest.StepTest, TestID: test.ID}, {Kind: skilltest.StepAttack}}}
			}
			resp := api.GetCtx(context.WithValue(context.Background(), auth.UserIDKey, tc.reader), "/matches/"+id.String()+"/history")
			var got apiMatch.GetMatchHistoryResponseBody
			if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &got) != nil {
				t.Fatal(resp.Body.String())
			}
			if tc.reader == blind {
				if strings.Contains(resp.Body.String(), root.GetID().String()) {
					t.Error("Escondido no histórico")
				}
				return
			}
			res := got.Scenes[0].Rounds[0].Turns[0].Resolution
			if tc.secret && tc.reader != master {
				if res.Action.Total != nil || res.Targets[0].HitTotal != nil || res.Targets[1].HitTotal != nil {
					t.Error("CD exposta", resp.Body.String())
				}
			} else if res.Action.Total == nil || *res.Action.Total != 10 || res.Targets[0].HitTotal == nil || *res.Targets[0].HitTotal != 23 || res.Targets[1].HitTotal != nil {
				t.Error("acerto por alvo", resp.Body.String())
			}
		})
	}
}

func TestFeintAudienceHistoryReaders(t *testing.T) {
	master, author, reader, third, blind := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	id, actor, target := uuid.New(), uuid.New(), uuid.New()
	at := time.Now()
	roll := action.RollCheck{SkillName: "Feint", Result: 14}
	root := action.NewAction(actor, []uuid.UUID{target}, uuid.Nil, nil, action.ActionSpeed{RollCheck: roll}, &roll, nil, &action.Attack{}, nil, nil, nil, nil)
	check := &skilltest.Check{
		ID: uuid.New(), CharacterID: target, Origin: skilltest.Origin{Kind: skilltest.OriginFeint, ActionID: root.GetID()},
		Subject: skilltest.Subject{Skill: enum.Hearing}, Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
		Display: skilltest.DisplaySecret, ResolvedAt: &at, Difficulty: skilltest.Difficulty{Value: 14}, Outcome: &service.RollOutcome{Total: 26},
		Viewers: []skilltest.Viewer{{PlayerID: reader, GrantedAt: at}},
	}
	history := strikeHistory{turn: match.HistoryTurn{
		UUID: uuid.New(), Action: *root, CreatedAt: at, FinishedAt: at,
		ActionHiddenFrom: match.HiddenFrom{actor: statuseffect.HiddenRecord{Effect: uuid.New(), PerceivedBy: []uuid.UUID{author, reader, third}}},
		Resolution:       &service.TurnResolution{IsSettled: true, FeintActionID: root.GetID(), FeintActorID: actor},
	}}
	chains := feintChains{root.GetID(): {ActionID: root.GetID(), ActorID: actor, Origin: skilltest.OriginAction, FeintChecks: []*skilltest.Check{check}}}
	uc := match.NewGetMatchHistoryUC(&testutil.MockMatchRepo{
		GetMatchFn: func(context.Context, uuid.UUID) (*domainMatch.Match, error) {
			return &domainMatch.Match{UUID: id, MasterUUID: master, IsPublic: true}, nil
		},
		ListParticipantsByMatchUUIDFn: func(context.Context, uuid.UUID) ([]*domainMatch.Participant, error) {
			return []*domainMatch.Participant{{Sheet: cs.Summary{UUID: actor, PlayerUUID: &author}}, {Sheet: cs.Summary{UUID: target, PlayerUUID: &reader}}}, nil
		},
	}, history, nil, nil, nil, nil).WithChains(chains)
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	for name, pid := range map[string]uuid.UUID{"master": master, "author": author, "target": reader, "third": third, "blind": blind} {
		t.Run(name, func(t *testing.T) {
			resp := api.GetCtx(context.WithValue(context.Background(), auth.UserIDKey, pid), "/matches/"+id.String()+"/history")
			var got apiMatch.GetMatchHistoryResponseBody
			raw := resp.Body.String()
			if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &got) != nil || strings.Contains(raw, "feintGuards") {
				t.Fatal(raw)
			}
			if pid == blind {
				if strings.Contains(raw, root.GetID().String()) || strings.Contains(raw, check.ID.String()) || strings.Contains(raw, actor.String()) {
					t.Error(raw)
				}
				return
			}
			turn := got.Scenes[0].Rounds[0].Turns[0]
			if turn.Action.Feint == nil || turn.Resolution == nil || turn.Resolution.FeintActionID != root.GetID() {
				t.Fatal(raw)
			}
			if pid == master {
				if turn.Action.Chain == nil || len(turn.Action.Chain.FeintChecks) != 1 || turn.Action.Chain.FeintChecks[0].ID != check.ID || turn.Action.Chain.FeintChecks[0].Margin == nil || *turn.Action.Chain.FeintChecks[0].Margin != 12 {
					t.Error(raw)
				}
			} else if strings.Contains(raw, check.ID.String()) || strings.Contains(raw, "feintChecks") || strings.Contains(raw, "Hearing") {
				t.Error(raw)
			}
		})
	}
}
