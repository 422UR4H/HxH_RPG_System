package match

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	jwtAuth "github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/google/uuid"
)

var ErrInactiveMatch = errors.New("match is not active")

type matchReader interface {
	GetMatch(context.Context, uuid.UUID) (*entity.Match, error)
}
type enrollmentChecker interface {
	IsPlayerEnrolledInMatch(ctx context.Context, playerID, matchID uuid.UUID) (bool, error)
}
type sessionWriter interface {
	CreateSession(ctx context.Context, userID uuid.UUID, token string) error
}

type SessionUC struct {
	matches     matchReader
	enrollments enrollmentChecker
	sessions    sessionWriter
	cache       *sync.Map
}

func NewSessionUC(matches matchReader, enrollments enrollmentChecker, sessions sessionWriter, cache *sync.Map) *SessionUC {
	return &SessionUC{matches, enrollments, sessions, cache}
}

type Session struct {
	Token        string
	WindowEndsAt time.Time
}

func (uc *SessionUC) Prepare(ctx context.Context, id uuid.UUID, claims *jwtAuth.Claims, token string) (Session, error) {
	m, err := uc.matches.GetMatch(ctx, id)
	if errors.Is(err, repository.ErrMatchNotFound) {
		return Session{}, ErrMatchNotFound
	}
	if err != nil {
		return Session{}, err
	}
	user := claims.UserID
	// Match the game server. Public visibility or campaign membership alone is insufficient.
	if m.MasterUUID != user {
		enrolled, err := uc.enrollments.IsPlayerEnrolledInMatch(ctx, user, id)
		if err != nil {
			return Session{}, err
		}
		if !enrolled {
			return Session{}, auth.ErrInsufficientPermissions
		}
	}
	if m.GameStartAt == nil || m.IsFinished() {
		return Session{}, ErrInactiveMatch
	}
	end, replacement, err := jwtAuth.MatchWindow(claims, time.Now())
	if err != nil {
		return Session{}, err
	}
	if replacement != "" {
		if err := uc.sessions.CreateSession(ctx, user, replacement); err != nil {
			return Session{}, err
		}
		uc.cache.Store(user, replacement)
		token = replacement
	}
	return Session{Token: token, WindowEndsAt: end}, nil
}
