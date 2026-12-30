package campaign

import (
	"context"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

func (r *Repository) DeleteCampaign(ctx context.Context, campaignUUID uuid.UUID) error {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin campaign deletion: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// A trava da campanha impede novos vínculos. Serialize a exclusão com o
	// início das partidas pendentes. As já iniciadas ficam de fora da trava
	// porque o encerramento pega a partida antes de atualizar a campanha.
	if _, err := tx.Exec(ctx, "SELECT 1 FROM campaigns WHERE uuid = $1 FOR UPDATE", campaignUUID); err != nil {
		return fmt.Errorf("lock campaign for deletion: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		SELECT 1 FROM matches
		WHERE campaign_uuid = $1 AND game_start_at IS NULL
		ORDER BY uuid FOR UPDATE`, campaignUUID); err != nil {
		return fmt.Errorf("lock pending matches: %w", err)
	}

	// A nova instrução já enxerga um início confirmado durante a espera.
	const query = `
		DELETE FROM campaigns WHERE uuid = $1
		AND NOT EXISTS (
			SELECT 1 FROM matches
			WHERE campaign_uuid = $1 AND game_start_at IS NOT NULL
		)`
	result, err := tx.Exec(ctx, query, campaignUUID)
	if err != nil {
		return fmt.Errorf("failed to delete campaign: %w", err)
	}
	if result.RowsAffected() == 0 {
		return repository.ErrCampaignNotFound
	}
	return tx.Commit(ctx)
}
