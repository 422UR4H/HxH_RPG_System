// internal/app/api/map/get_map.go
package mapapi

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/apierr"
	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	mapuc "github.com/422UR4H/HxH_RPG_System/internal/application/map"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

type GetMapRequest struct {
	MapID uuid.UUID `path:"map_id"`
}

type GetMapResponseBody struct {
	Map any `json:"map"`
}

type MapNameResponse struct {
	Name string `json:"name"`
}

func (GetMapResponseBody) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["map"] = &huma.Schema{OneOf: []*huma.Schema{
		r.Schema(reflect.TypeFor[MapResponse](), true, ""),
		r.Schema(reflect.TypeFor[MapNameResponse](), true, ""),
	}}
	return s
}

type GetMapResponse struct {
	Body   GetMapResponseBody
	Status int
}

func GetMapHandler(uc mapuc.IGetMap) func(context.Context, *GetMapRequest) (*GetMapResponse, error) {
	return func(ctx context.Context, req *GetMapRequest) (*GetMapResponse, error) {
		userID, ok := ctx.Value(auth.UserIDKey).(uuid.UUID)
		if !ok {
			return nil, apierr.NoUser()
		}

		m, isMaster, err := uc.GetMap(ctx, req.MapID, userID)
		if err != nil {
			if errors.Is(err, mapuc.ErrMapNotFound) {
				return nil, huma.Error404NotFound(apierr.Text(err))
			}
			return nil, apierr.Internal(err)
		}

		// O tabuleiro do jogador chega por map_full_state no WebSocket.
		body := GetMapResponseBody{Map: MapNameResponse{Name: m.Name}}
		if isMaster {
			body.Map = toMapResponse(m)
		}
		return &GetMapResponse{Body: body, Status: http.StatusOK}, nil
	}
}
