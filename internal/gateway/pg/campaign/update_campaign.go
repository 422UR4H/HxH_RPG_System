package campaign

import (
	"context"
	"fmt"

	campaignEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/campaign"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
)

func (r *Repository) UpdateCampaign(ctx context.Context, c *campaignEntity.Campaign) error {
	const query = `
        UPDATE campaigns SET
            name = $1,
            brief_initial_description = $2,
            description = $3,
            is_public = $4,
            call_link = $5,
            story_start_at = $6,
            story_current_at = $7,
            updated_at = $8
        WHERE uuid = $9
    `
	result, err := r.q.Exec(ctx, query,
		c.Name, c.BriefInitialDescription, c.Description,
		c.IsPublic, c.CallLink, c.StoryStartAt, c.StoryCurrentAt,
		c.UpdatedAt, c.UUID,
	)
	if err != nil {
		return fmt.Errorf("failed to update campaign: %w", err)
	}
	if result.RowsAffected() == 0 {
		return repository.ErrCampaignNotFound
	}
	return nil
}
