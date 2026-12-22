package game_test

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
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
