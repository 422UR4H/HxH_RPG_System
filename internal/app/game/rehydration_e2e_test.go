package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type rehydrationReads struct {
	master, match uuid.UUID
	startErr      func() error
	observations  func(context.Context) error
}

func (r *rehydrationReads) GetMatchMaster(context.Context, uuid.UUID) (uuid.UUID, error) {
	return r.master, nil
}

func (r *rehydrationReads) IsStarted(_ context.Context, id uuid.UUID) (bool, error) {
	if r.startErr != nil {
		if err := r.startErr(); err != nil {
			return false, err
		}
	}
	return id == r.match, nil
}

func (r *rehydrationReads) CurrentObservations(ctx context.Context, _ uuid.UUID) ([]skilltest.Observation, error) {
	return nil, r.observations(ctx)
}

func (*rehydrationReads) LoadOpen(context.Context, uuid.UUID) ([]skilltest.Batch, error) {
	return nil, nil
}

// O tabuleiro salvo permite ver a peça. Só os efeitos da partida a escondem do observador.
func rehydrationTable(t *testing.T, reads *rehydrationReads) *combatFixture {
	t.Helper()
	f := &combatFixture{
		matchUUID: uuid.New(), masterUUID: uuid.New(), playerUUID: uuid.New(),
		attackerID: uuid.New(), victimID: uuid.New(), boards: newFakeBoardStore(), hub: game.NewHub(),
	}
	withBystander(f)
	f.seedBoardWith(t)
	reads.master, reads.match = f.masterUUID, f.matchUUID
	_, participants := f.newSheetsAndParticipants(t)
	roster := &matchNPCFixtureRepo{masterUUID: f.masterUUID, participants: participants}
	effects := &fakeStatusEffectStore{effects: map[uuid.UUID][]statuseffect.Effect{
		f.attackerID: {{ID: uuid.New(), CharacterID: f.attackerID, Kind: statuseffect.KindHidden}},
	}}
	rounds := &mockRoundRepoHandler{}
	init := appmatch.NewInitMatchSessionUC(roster, &fakeInitSheetLoader{t}, rounds, nil, nil, nil).
		WithStatusEffects(effects).WithSkillTests(reads)
	handler := game.NewHandler(f.hub, reads, &mockEnrollmentChecker{enrolled: true},
		game.RoomDeps{InitSessionUC: init, RoundRepo: rounds, LoadBoardUC: f.boards})
	f.server = httptest.NewServer(http.HandlerFunc(handler.HandleWebSocket))
	t.Cleanup(func() {
		f.server.Close()
		f.hub.Stop()
	})
	return f
}

func assertRehydratedBoard(t *testing.T, master, player *websocket.Conn) {
	t.Helper()
	view := awaitMapFullState(t, master, 2*time.Second)
	if view == nil || !hasPiece(view.Pieces, attackerPieceID) {
		t.Fatalf("master did not receive the saved board: %+v", view)
	}
	view = awaitMapFullState(t, player, 2*time.Second)
	if view == nil || !hasPiece(view.Pieces, bystanderPieceID) || hasPiece(view.Pieces, attackerPieceID) {
		t.Fatalf("expected only the observer's piece on the first map: %+v", view)
	}
}

func TestRehydrationFailureKeepsTheBoardPrivateUntilRetry(t *testing.T) {
	for _, name := range []string{"IsStarted", "CurrentObservations"} {
		t.Run(name, func(t *testing.T) {
			var failed atomic.Bool
			failOnce := func() error {
				if !failed.Swap(true) {
					return errors.New("private database error")
				}
				return nil
			}
			reads := &rehydrationReads{observations: func(context.Context) error { return failOnce() }}
			if name == "IsStarted" {
				reads.startErr = failOnce
			}
			f := rehydrationTable(t, reads)
			master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer master.Close() //nolint:errcheck
			first := readMessage(t, master)
			var p game.ErrorPayload
			if first.Type != game.MsgTypeError || json.Unmarshal(first.Payload, &p) != nil ||
				p.Code != "game_error" || p.Message == "" || strings.Contains(p.Message, "private") {
				t.Errorf("expected a safe error, got %s %s", first.Type, first.Payload)
			}
			player := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer player.Close() //nolint:errcheck
			if got := readMessage(t, player); got.Type != game.MsgTypeLobbyNotOpen {
				t.Fatalf("player got %s after a failed restart, leaked map: %+v", got.Type, awaitMapFullState(t, player, time.Second))
			}
			if _, ok := f.hub.GetRoom(f.matchUUID); ok {
				t.Fatal("failed restart published a room")
			}
			if _, _, err := master.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseTryAgainLater) {
				t.Fatalf("expected a retryable close, got %v", err)
			}

			retry := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer retry.Close() //nolint:errcheck
			readMessage(t, retry)
			observer := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer observer.Close() //nolint:errcheck
			assertRehydratedBoard(t, retry, observer)
		})
	}
}

func pauseRehydration(t *testing.T) (*combatFixture, *websocket.Conn, func()) {
	t.Helper()
	entered, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	f := rehydrationTable(t, &rehydrationReads{observations: func(ctx context.Context) error {
		close(entered)
		select {
		case <-resume:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	t.Cleanup(release)
	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	t.Cleanup(func() { _ = master.Close() })
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("session initialization did not reach the observation reader")
	}
	return f, master, release
}

func TestRehydrationStopsWithTheHub(t *testing.T) {
	f, master, _ := pauseRehydration(t)
	f.hub.Stop()
	if got := readMessage(t, master); got.Type != game.MsgTypeError {
		t.Fatalf("master got %s during shutdown", got.Type)
	}
	if f.hub.RoomCount() != 0 {
		t.Fatal("room survived shutdown while the session was still loading")
	}
}

func TestRehydrationWaitsForPermissionsOnlyInTheAffectedMatch(t *testing.T) {
	f, master, release := pauseRehydration(t)
	player := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer player.Close() //nolint:errcheck
	other := connectWS(t, f.server.URL, f.masterUUID, uuid.New())
	defer other.Close() //nolint:errcheck
	if got := readMessage(t, other); got.Type != game.MsgTypeRoomState {
		t.Fatalf("unrelated lobby got %s", got.Type)
	}
	if _, ok := f.hub.GetRoom(f.matchUUID); ok {
		t.Error("room published before its permissions were loaded")
	}
	release()
	assertRehydratedBoard(t, master, player)
}
