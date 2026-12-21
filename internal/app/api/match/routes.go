package match

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
)

type Handler[I, O any] func(context.Context, *I) (*O, error)

type Api struct {
	SessionHandler                   Handler[GetMatchRequest, SessionResponse]
	CreateMatchHandler               Handler[CreateMatchRequest, CreateMatchResponse]
	UpdateMatchHandler               Handler[UpdateMatchRequest, UpdateMatchResponse]
	DeleteMatchHandler               Handler[DeleteMatchRequest, DeleteMatchResponse]
	GetMatchHandler                  Handler[GetMatchRequest, GetMatchResponse]
	ListMatchesHandler               Handler[struct{}, ListMatchesResponse]
	ListPublicUpcomingMatchesHandler Handler[struct{}, ListMatchesResponse]
	ListMatchEnrollmentsHandler      Handler[ListMatchEnrollmentsRequest, ListMatchEnrollmentsResponse]
	GetMatchParticipantsHandler      Handler[GetMatchParticipantsRequest, GetMatchParticipantsResponse]
	GetMatchHistoryHandler           Handler[GetMatchHistoryRequest, GetMatchHistoryResponse]
	AddMatchNPCHandler               Handler[AddMatchNPCRequest, AddMatchNPCResponse]
	RemoveMatchNPCHandler            Handler[RemoveMatchNPCRequest, RemoveMatchNPCResponse]
	RevealStatusEffectHandler        Handler[RevealStatusEffectRequest, RevealStatusEffectResponse]
}

func (a *Api) RegisterRoutes(r *chi.Mux, api huma.API, logger *zap.Logger) {
	huma.Register(api, huma.Operation{
		Method: http.MethodPost, Path: "/matches/{uuid}/session",
		Description: "Prepare a 48-hour window for an authorized participant entering an active match",
		Tags:        []string{"matches"}, Errors: []int{401, 403, 404, 409, 422, 428, 500},
	}, a.SessionHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodPost,
		Path:        "/matches",
		Description: "Create a new match for a campaign",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusNotFound,
			http.StatusBadRequest,
			http.StatusForbidden,
			http.StatusUnauthorized,
			http.StatusUnprocessableEntity,
			http.StatusInternalServerError,
		},
		DefaultStatus: http.StatusCreated,
	}, a.CreateMatchHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodPatch,
		Path:        "/matches/{uuid}",
		Description: "Update a match (master only, before game starts)",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusNotFound,
			http.StatusBadRequest,
			http.StatusForbidden,
			http.StatusUnauthorized,
			http.StatusUnprocessableEntity,
			http.StatusInternalServerError,
		},
	}, a.UpdateMatchHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodDelete,
		Path:        "/matches/{uuid}",
		Description: "Delete a match (master only, before game starts; cascades enrollments)",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusNotFound,
			http.StatusBadRequest,
			http.StatusForbidden,
			http.StatusUnauthorized,
			http.StatusUnprocessableEntity,
			http.StatusInternalServerError,
		},
		DefaultStatus: http.StatusNoContent,
	}, a.DeleteMatchHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodGet,
		Path:        "/matches/{uuid}",
		Description: "Get a match by UUID",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusNotFound,
			http.StatusBadRequest,
			http.StatusForbidden,
			http.StatusUnauthorized,
			http.StatusInternalServerError,
		},
	}, a.GetMatchHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodGet,
		Path:        "/matches",
		Description: "List all master's matches summaries sorted by story_start_at",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusBadRequest,
			http.StatusUnauthorized,
			http.StatusInternalServerError,
		},
	}, a.ListMatchesHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodGet,
		Path:        "/public/matches",
		Description: "List all upcoming public matches sorted by game_scheduled_at",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusUnauthorized,
			http.StatusInternalServerError,
		},
	}, a.ListPublicUpcomingMatchesHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodGet,
		Path:        "/matches/{uuid}/enrollments",
		Description: "List enrollments of a match (visibility per row depends on viewer)",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusNotFound,
			http.StatusForbidden,
			http.StatusUnauthorized,
			http.StatusInternalServerError,
		},
	}, a.ListMatchEnrollmentsHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodGet,
		Path:        "/matches/{uuid}/participants",
		Description: "List participants of a match",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusNotFound,
			http.StatusForbidden,
			http.StatusUnauthorized,
			http.StatusInternalServerError,
		},
	}, a.GetMatchParticipantsHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodGet,
		Path:        "/matches/{uuid}/history",
		Description: "Action history of a match, nested by scene, projected per viewer",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusNotFound,
			http.StatusForbidden,
			http.StatusUnauthorized,
			http.StatusInternalServerError,
		},
	}, a.GetMatchHistoryHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodPost,
		Path:        "/matches/{uuid}/npcs",
		Description: "Put an NPC character sheet into a match (master only)",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusBadRequest,
			http.StatusUnauthorized,
			http.StatusForbidden,
			http.StatusNotFound,
			http.StatusUnprocessableEntity,
			http.StatusInternalServerError,
		},
		DefaultStatus: http.StatusCreated,
	}, a.AddMatchNPCHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodDelete,
		Path:        "/matches/{uuid}/npcs/{sheet_uuid}",
		Description: "Take an NPC character sheet out of a match (master only)",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusBadRequest,
			http.StatusUnauthorized,
			http.StatusForbidden,
			http.StatusNotFound,
			http.StatusUnprocessableEntity,
			http.StatusInternalServerError,
		},
		DefaultStatus: http.StatusNoContent,
	}, a.RemoveMatchNPCHandler)

	huma.Register(api, huma.Operation{
		Method:      http.MethodPost,
		Path:        "/matches/{matchUuid}/status-effects/{effectUuid}/reveal",
		Description: "Master reveals to everyone what a status effect hid in the history (during or after the match)",
		Tags:        []string{"matches"},
		Errors: []int{
			http.StatusBadRequest,
			http.StatusUnauthorized,
			http.StatusForbidden,
			http.StatusNotFound,
			http.StatusUnprocessableEntity,
			http.StatusInternalServerError,
		},
		DefaultStatus: http.StatusNoContent,
	}, a.RevealStatusEffectHandler)
}
