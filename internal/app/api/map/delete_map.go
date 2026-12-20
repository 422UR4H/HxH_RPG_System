// internal/app/api/map/delete_map.go
package mapapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/apierr"
	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	mapuc "github.com/422UR4H/HxH_RPG_System/internal/application/map"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

type DeleteMapRequest struct {
	MapID uuid.UUID `path:"map_id"`
}

type DeleteMapResponse struct {
	Status int
}

func DeleteMapHandler(uc mapuc.IDeleteMap) func(context.Context, *DeleteMapRequest) (*DeleteMapResponse, error) {
	return func(ctx context.Context, req *DeleteMapRequest) (*DeleteMapResponse, error) {
		userID, ok := ctx.Value(auth.UserIDKey).(uuid.UUID)
		if !ok {
			return nil, apierr.NoUser()
		}

		err := uc.DeleteMap(ctx, userID, req.MapID)
		if err != nil {
			switch {
			case errors.Is(err, mapuc.ErrNotMapMaster):
				return nil, huma.Error403Forbidden(apierr.Text(err))
			case errors.Is(err, mapuc.ErrMapInUse):
				return nil, huma.Error409Conflict(apierr.Text(err))
			case errors.Is(err, mapuc.ErrMapNotFound):
				return nil, huma.Error404NotFound(apierr.Text(err))
			default:
				return nil, apierr.Internal(err)
			}
		}
		return &DeleteMapResponse{Status: http.StatusNoContent}, nil
	}
}
