package game_test

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

func TestGameLogOmitsCredentials(t *testing.T) {
	var output bytes.Buffer
	handler := game.RequestLogger(log.New(&output, "", 0))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "private-value" {
			t.Error("handler lost credential")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/ws?token=private-value&nickname=private-name", nil))
	line := output.String()
	if !strings.Contains(line, "/ws") || !strings.Contains(line, "401") || strings.Contains(line, "private-") {
		t.Fatalf("unexpected access log: %s", line)
	}
}

func TestConcurrentRoomAndHubStop(t *testing.T) {
	hub := game.NewHub()
	roomID := uuid.New()
	room := hub.GetOrCreateRoom(roomID, uuid.New(), game.RoomDeps{})
	start := make(chan struct{})
	var stops sync.WaitGroup
	for _, stop := range []func(){room.Stop, hub.Stop, func() { hub.RemoveRoom(roomID) }} {
		stops.Go(func() {
			<-start
			stop()
		})
	}
	close(start)
	stops.Wait()
	room.Stop()
	hub.Stop()
	select {
	case <-room.DoneForTest():
	case <-time.After(2 * time.Second):
		t.Fatal("room did not stop serving")
	}
	if room.GetState() != game.RoomStateClosed {
		t.Fatal("room did not close")
	}
}
