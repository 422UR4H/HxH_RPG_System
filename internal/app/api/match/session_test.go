package match_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	apiAuth "github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	uc "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type sessionDB struct {
	match    *entity.Match
	enrolled uuid.UUID
	tokens   map[string]uuid.UUID
	fail     bool
}

func (s *sessionDB) GetMatch(_ context.Context, id uuid.UUID) (*entity.Match, error) {
	if s.match == nil || id != s.match.UUID {
		return nil, repository.ErrMatchNotFound
	}
	return s.match, nil
}

func (s *sessionDB) IsPlayerEnrolledInMatch(_ context.Context, user, id uuid.UUID) (bool, error) {
	return user == s.enrolled && s.match.UUID == id, nil
}

func (s *sessionDB) CreateSession(_ context.Context, id uuid.UUID, tok string) error {
	if s.fail {
		return errors.New("unavailable")
	}
	s.tokens[tok] = id
	return nil
}

func (s *sessionDB) ValidateSession(_ context.Context, id uuid.UUID, tok string) (bool, error) {
	return s.tokens[tok] == id, nil
}

func (s *sessionDB) GetSessionTokenByUserUUID(context.Context, uuid.UUID) (string, error) {
	panic("unexpected")
}

func TestMatchSession(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-session-key")
	now := time.Now().UTC().Truncate(time.Second)
	user, id := uuid.New(), uuid.New()
	path := "/matches/" + id.String() + "/session"
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"master", 200},
		{"player", 200},
		{"fresh", 200},
		{"anonymous", 401},
		{"expired", 401},
		{"outsider", 403},
		{"missing", 404},
		{"lobby", 409},
		{"ended", 409},
		{"past cap", 428},
		{"write failure", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &sessionDB{match: &entity.Match{UUID: id, MasterUUID: user, GameStartAt: &now}, tokens: map[string]uuid.UUID{}}
			claims := auth.Claims{UserID: user, RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))}}
			switch tc.name {
			case "player":
				db.match.MasterUUID = uuid.New()
				db.enrolled = user
			case "fresh":
				claims.ExpiresAt = jwt.NewNumericDate(now.Add(168 * time.Hour))
			case "expired":
				claims.ExpiresAt = jwt.NewNumericDate(now)
			case "outsider":
				db.match.MasterUUID = uuid.New()
				db.match.IsPublic = true
			case "missing":
				db.match = nil
			case "lobby":
				db.match.GameStartAt = nil
			case "ended":
				db.match.GameEndAt = &now
			case "past cap":
				claims.AuthTime = jwt.NewNumericDate(now.Add(-169 * time.Hour))
			case "write failure":
				db.fail = true
			}
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-session-key"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.name != "anonymous" {
				db.tokens[token] = user
			}
			newAPI := func(cache *sync.Map) humatest.TestAPI {
				_, api := humatest.New(t)
				api.UseMiddleware(apiAuth.AuthMiddlewareProvider(cache, db))
				huma.Register(api, huma.Operation{Method: "POST", Path: "/matches/{uuid}/session"}, match.SessionHandler(uc.NewSessionUC(db, db, db, cache)))
				return api
			}
			cache := &sync.Map{}
			resp := newAPI(cache).Post(path, "Authorization: Bearer "+token)
			if resp.Code != tc.status {
				t.Fatalf("got %d %s", resp.Code, resp.Body)
			}
			if tc.status != 200 {
				if len(db.tokens) > 1 {
					t.Fatal("session granted")
				}
				if got, ok := cache.Load(user); ok && got != token {
					t.Fatal("cached failed renewal")
				}
				return
			}
			var body struct {
				Token        string
				WindowEndsAt time.Time
			}
			if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if db.tokens[body.Token] != user || body.WindowEndsAt.Before(now.Add(48*time.Hour)) || body.WindowEndsAt.After(time.Now().Add(48*time.Hour)) {
				t.Fatal("invalid window")
			}
			if (tc.name == "fresh") != (body.Token == token) {
				t.Fatal("unexpected rotation")
			}
			if r := newAPI(&sync.Map{}).Post(path, "Authorization: Bearer "+body.Token); r.Code != 200 {
				t.Fatalf("restart: %d", r.Code)
			}
		})
	}
}
