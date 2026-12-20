package sheet

import (
	"context"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
)

func (r *Repository) UpdateNenHexagonValue(ctx context.Context, uuid string, val int) error {
	// O vínculo pode ter mudado desde a consulta do caso de uso.
	const query = `
		UPDATE character_sheets
		SET curr_hex_value = $1
		WHERE uuid = $2
		  AND (player_uuid IS NULL OR (
		      campaign_uuid IS NULL AND NOT EXISTS (
		          SELECT 1 FROM submissions WHERE character_sheet_uuid = $2
		      )
		  ))
	`
	tag, err := r.q.Exec(ctx, query, val, uuid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return repository.ErrCharacterSheetNotFree
	}
	return nil
}
