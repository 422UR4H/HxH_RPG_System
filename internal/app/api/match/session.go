package match

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/apierr"
	apiAuth "github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	uc "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	jwtAuth "github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

type SessionResponse struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Token        string    `json:"token"`
		WindowEndsAt time.Time `json:"windowEndsAt"`
	}
}

type SessionPreparer interface {
	Prepare(context.Context, uuid.UUID, *jwtAuth.Claims, string) (uc.Session, error)
}

func SessionHandler(service SessionPreparer) Handler[GetMatchRequest, SessionResponse] {
	return func(ctx context.Context, req *GetMatchRequest) (*SessionResponse, error) {
		credential, ok := apiAuth.CurrentCredential(ctx)
		if !ok {
			return nil, apierr.NoUser()
		}
		session, err := service.Prepare(ctx, req.UUID, credential.Claims, credential.Token)
		switch {
		case errors.Is(err, uc.ErrMatchNotFound):
			return nil, huma.Error404NotFound(apierr.Text(err))
		case errors.Is(err, auth.ErrInsufficientPermissions):
			return nil, huma.Error403Forbidden(apierr.Text(err))
		case errors.Is(err, uc.ErrInactiveMatch):
			return nil, huma.Error409Conflict("A partida não está em andamento.")
		case errors.Is(err, jwtAuth.ErrExpiredSession):
			return nil, huma.Error401Unauthorized("Entre de novo na sua conta.")
		case errors.Is(err, jwtAuth.ErrLoginRequired):
			return nil, huma.NewError(http.StatusPreconditionRequired, "Entre de novo na sua conta para jogar por mais 48 horas.")
		case err != nil:
			return nil, apierr.Internal(err)
		}
		response := &SessionResponse{CacheControl: "no-store"}
		response.Body.Token = session.Token
		response.Body.WindowEndsAt = session.WindowEndsAt
		return response, nil
	}
}
