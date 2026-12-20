package submission

import (
	"context"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

func (r *Repository) RejectCharacterSheetSubmission(
	ctx context.Context,
	sheetUUID uuid.UUID,
) error {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		_ = tx.Rollback(ctx)
	}()

	const deleteSubmissionQuery = `
        DELETE FROM submissions
        WHERE character_sheet_uuid = $1
    `
	result, err := tx.Exec(ctx, deleteSubmissionQuery, sheetUUID)
	if err != nil {
		return fmt.Errorf("failed to delete submission: %w", err)
	}

	rowsAffected := result.RowsAffected()
	if rowsAffected == 0 {
		return repository.ErrSubmissionNotFound
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}
