//go:build integration

package round_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
)

func TestSecretDoorOfflineReaderAndHistory(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newOpeningTable(t, pool, true)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "UPDATE matches SET is_public=true WHERE uuid=$1", f.match); err != nil {
		t.Fatal(err)
	}
	boards := pgmatchboard.NewRepository(pool)
	b, err := boards.Get(ctx, f.match)
	if err != nil || b == nil {
		t.Fatalf("board: %v, %v", b, err)
	}
	door := uuid.New()
	b.Walls = append(b.Walls, mapentity.WallSegment{
		ID: door.String(), P1: [2]float64{128, 192}, P2: [2]float64{192, 192},
		WallType: mapentity.WallTypeSecretDoor, Material: mapentity.WallMaterialWood,
		Move: true, Sense: mapentity.SenseNone, HP: 40, MaxHP: 40,
	})
	if err := boards.Save(ctx, b); err != nil {
		t.Fatal(err)
	}

	// O vigia ainda não abriu o socket. A visão da peça é suficiente.
	master := f.lobby(t, f.master)
	command(t, master, "start_match", struct{}{})
	readWS(t, master, game.MsgTypeBarsUpdated, nil)
	for _, kind := range []string{"open", "close"} {
		command(t, master, "enqueue_master_action", map[string]any{"targetIds": []uuid.UUID{door}, "interact": map[string]any{"kind": kind}})
		readWS(t, master, game.MsgTypeMasterActionRecorded, nil)
	}

	// Uma leitura parcial não pode apagar a descoberta já gravada.
	f.hub.Stop()
	f.serve(t)
	master, _ = f.failFogRead(t, f.master)
	command(t, master, "enqueue_master_action", f.drag())
	readWS(t, master, game.MsgTypeMasterActionEnqueued, nil)
	master = f.restart(t)
	player := f.connect(t, f.player)
	var board game.MapFullStatePayload
	readWS(t, player, game.MsgTypeMapFullState, &board)
	checkDoor := func(view game.MapFullStatePayload) {
		t.Helper()
		for _, w := range view.Walls {
			if w.ID == door.String() && w.WallType == "secret_door" && w.Revealed && !w.Open {
				return
			}
		}
		t.Fatalf("discovery lost on reload: %+v", view.Walls)
	}
	checkDoor(board)
	other := uuid.MustParse(pgtest.InsertTestMap(t, pool, f.campaign.String(), "Elsewhere"))
	changeFogMap(t, master, player, other, 0)
	checkDoor(changeFogMap(t, master, player, f.board, 1))
	rev := int64(2)
	msg := game.NewClientMessage(game.MsgTypeEnqueueAction, f.player, game.ActionPayload{
		ActorID: f.pc, TargetID: []uuid.UUID{door}, Move: &game.MovePayload{Category: "Shift", Position: [3]int{2, 2, 0}},
		Interact: &game.InteractPayload{Kind: "open"},
	})
	msg.MapRevision = &rev
	if err := player.WriteJSON(msg); err != nil {
		t.Fatal(err)
	}
	readWS(t, player, game.MsgTypeActionEnqueued, nil)
	command(t, master, "open_next_action", struct{}{})
	readWS(t, master, game.MsgTypeTurnOpened, nil)
	command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
	readWS(t, master, game.MsgTypeTurnClosed, nil)
	// Um leitor que chega depois não herda a visão do vigia.
	uc := appmatch.NewGetMatchHistoryUC(pgmatch.NewRepository(pool), roundrepo.NewRepository(pool), pgsheet.NewRepository(pool), nil, nil, nil)
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	for reader, want := range map[uuid.UUID]string{f.master: "", f.player: "", uuid.New(): "notApplicable"} {
		resp := api.GetCtx(context.WithValue(ctx, auth.UserIDKey, reader), "/matches/"+f.match.String()+"/history")
		var body apiMatch.GetMatchHistoryResponseBody
		if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &body) != nil || len(body.Scenes) != 1 || len(body.Scenes[0].Rounds) != 1 || len(body.Scenes[0].Rounds[0].Turns) != 1 {
			t.Fatalf("history as %s: %d %s", reader, resp.Code, resp.Body.String())
		}
		res := body.Scenes[0].Rounds[0].Turns[0].Resolution
		if res == nil || len(res.Walls) != 1 || res.Walls[0] != (apiMatch.WallResultResponse{WallID: door.String(), Kind: "interact", Failure: want}) || bytes.Contains(resp.Body.Bytes(), []byte("doorReaders")) {
			t.Errorf("history as %s: %s", reader, resp.Body.String())
		}
	}
}
