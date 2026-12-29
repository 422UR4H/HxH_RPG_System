package match_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
)

func getHistoryCharacters(t *testing.T, res *match.GetMatchHistoryResult) map[string]map[string]any {
	t.Helper()
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{
		Method: http.MethodGet, Path: "/matches/{uuid}/history",
	}, apiMatch.GetMatchHistoryHandler(&mockGetMatchHistory{
		fn: func(_ context.Context, _, _ uuid.UUID) (*match.GetMatchHistoryResult, error) {
			return res, nil
		},
	}))
	ctx := context.WithValue(context.Background(), auth.UserIDKey, uuid.New())
	resp := api.GetCtx(ctx, "/matches/"+uuid.NewString()+"/history")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d. Body: %s", resp.Code, resp.Body.String())
	}
	var body struct {
		Characters map[string]map[string]any `json:"characters"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Characters == nil {
		t.Fatalf("characters missing or null. Body: %s", resp.Body.String())
	}
	return body.Characters
}

func TestGetMatchHistoryCharacters(t *testing.T) {
	pc1, npc, cutNPC := uuid.New(), uuid.New(), uuid.New()
	avatar := "https://img/pc1.png"
	cards := map[uuid.UUID]match.HistoryCharacter{
		pc1:    {NickName: "Gon", AvatarURL: &avatar},
		npc:    {NickName: "Guarda"},
		cutNPC: {NickName: "Sombra"},
	}
	now := time.Now()
	turn := func(actor uuid.UUID, targets ...uuid.UUID) match.HistoryTurn {
		a := action.NewAction(actor, targets, uuid.Nil, nil,
			action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		return match.HistoryTurn{UUID: uuid.New(), CreatedAt: now, FinishedAt: now, Action: *a}
	}
	scenes := func(turns ...match.HistoryTurn) []match.HistoryScene {
		return []match.HistoryScene{{
			UUID: uuid.New(), Category: "combat", CreatedAt: now,
			Rounds: []match.HistoryRound{{
				UUID: uuid.New(), Mode: "combat", CreatedAt: now, Turns: turns,
			}},
		}}
	}

	t.Run("player gets only ids present in his tree", func(t *testing.T) {
		// o alvo Escondido já foi cortado pelo caso de uso: só pc1 e npc aparecem
		got := getHistoryCharacters(t, &match.GetMatchHistoryResult{
			Scenes: scenes(turn(pc1, npc), turn(pc1)), Characters: cards,
		})
		if len(got) != 2 || got[pc1.String()]["nickName"] != "Gon" ||
			got[pc1.String()]["avatarUrl"] != avatar || got[npc.String()]["nickName"] != "Guarda" {
			t.Fatalf("characters = %v", got)
		}
		if _, ok := got[npc.String()]["avatarUrl"]; ok {
			t.Fatal("avatarUrl should be omitted when nil")
		}
	})
	t.Run("master gets every id present in his tree", func(t *testing.T) {
		got := getHistoryCharacters(t, &match.GetMatchHistoryResult{
			Scenes: scenes(turn(pc1, npc), turn(pc1, cutNPC)), Characters: cards,
		})
		if len(got) != 3 {
			t.Fatalf("characters = %v", got)
		}
	})
	t.Run("a name in free text cannot grant a card", func(t *testing.T) {
		tree := scenes(turn(pc1))
		tree[0].BriefDesc = cutNPC.String()
		got := getHistoryCharacters(t, &match.GetMatchHistoryResult{Scenes: tree, Characters: cards})
		if len(got) != 1 || got[cutNPC.String()] != nil {
			t.Fatalf("cartão do personagem oculto em texto livre: %v", got)
		}
	})
	t.Run("empty history gives an empty object", func(t *testing.T) {
		got := getHistoryCharacters(t, &match.GetMatchHistoryResult{
			Scenes: []match.HistoryScene{}, Characters: cards,
		})
		if len(got) != 0 {
			t.Fatalf("characters = %v", got)
		}
	})
}
