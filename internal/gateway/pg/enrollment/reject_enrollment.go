package enrollment

import (
	"context"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

func (r *Repository) RejectEnrollment(
	ctx context.Context,
	enrollmentUUID uuid.UUID,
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

	const query = `
		UPDATE enrollments SET status = 'rejected'
		WHERE uuid = $1
	`
	result, err := tx.Exec(ctx, query, enrollmentUUID)
	if err != nil {
		return fmt.Errorf("failed to reject enrollment: %w", err)
	}

	rowsAffected := result.RowsAffected()
	if rowsAffected == 0 {
		return repository.ErrEnrollmentNotFound
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}
