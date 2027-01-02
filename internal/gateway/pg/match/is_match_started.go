package match

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

func (r *Repository) IsStarted(ctx context.Context, matchUUID uuid.UUID) (bool, error) {
	// Espere o UPDATE do início mesmo se a resposta do COMMIT se perdeu.
	// Filtrar por game_start_at no WHERE pularia a versão ainda sem início,
	// dispensando a espera pela linha que a outra transação está alterando.
	const query = `
		SELECT game_start_at IS NOT NULL
		FROM matches WHERE uuid = $1 FOR SHARE
	`
	var started bool
	if err := r.q.QueryRow(ctx, query, matchUUID).Scan(&started); err != nil {
		return false, fmt.Errorf("failed to check if match started: %w", err)
	}
	return started, nil
}
