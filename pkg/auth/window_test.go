package auth_test

import (
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestMatchWindow(t *testing.T) {
	id := uuid.New()
	origin := time.Now().UTC().Truncate(time.Second)
	legacy := &auth.Claims{UserID: id, RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(origin.Add(168 * time.Hour))}}
	first := origin.Add(120 * time.Hour)
	_, token, err := auth.MatchWindow(legacy, first)
	if token != "" || err != nil {
		t.Fatal("exactly 48h must not renew", err)
	}
	entry := first.Add(time.Second)
	end, token, err := auth.MatchWindow(legacy, entry)
	if err != nil || !end.Equal(origin.Add(168*time.Hour+time.Second)) {
		t.Fatal(end, err)
	}
	renewed, err := auth.ValidateToken(token)
	if err != nil || renewed.UserID != id || !renewed.ExpiresAt.Equal(end) || len(token) > 255 {
		t.Fatal("bad renewal", err)
	}
	_, again, err := auth.MatchWindow(legacy, entry)
	if err != nil || token != again {
		t.Fatal("retry differs")
	}
	limit := origin.Add(168 * time.Hour)
	end, token, err = auth.MatchWindow(renewed, limit)
	if err != nil || !end.Equal(origin.Add(216*time.Hour)) {
		t.Fatal(end, err)
	}
	final, err := auth.ValidateToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = auth.MatchWindow(final, limit.Add(time.Second)); !errors.Is(err, auth.ErrLoginRequired) {
		t.Fatal("sliding login origin", err)
	}
	if _, _, err = auth.MatchWindow(legacy, limit); !errors.Is(err, auth.ErrExpiredSession) {
		t.Fatal("expired", err)
	}
}
