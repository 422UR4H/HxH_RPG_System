package session

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// CreateSession persists a new session for a user in the database.
func (r *Repository) CreateSession(
	ctx context.Context, userUUID uuid.UUID, token string) error {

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

	// A renewal is deterministic within a second. Serialize identical writes
	// across API instances before taking the INSERT statement's snapshot.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", userUUID.String()); err != nil {
		return fmt.Errorf("failed to lock session: %w", err)
	}
	const query = `
        INSERT INTO sessions (
            uuid, user_uuid, token, created_at
        ) SELECT $1, $2, $3::varchar, $4
        WHERE NOT EXISTS (SELECT 1 FROM sessions WHERE user_uuid = $2 AND token = $3)
    `
	_, err = tx.Exec(ctx, query,
		uuid.New(), userUUID, token, time.Now(),
	)
	if err != nil {
		return fmt.Errorf("failed to create session: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}
