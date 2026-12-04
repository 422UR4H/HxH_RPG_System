package campaign

import (
	"context"
	"errors"

	"github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/campaign"
	campaignPg "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/campaign"
	"github.com/google/uuid"
)

type IGetCampaign interface {
	GetCampaign(
		ctx context.Context, uuid uuid.UUID, userUUID uuid.UUID,
	) (*campaign.Campaign, error)
}

// CampaignParticipationChecker é uma interface local (definida no consumidor),
// satisfeita pelo repositório de fichas via structural typing. Mesmo predicado
// que as leituras de partida usam: ter ficha aceita na campanha.
type CampaignParticipationChecker interface {
	ExistsSheetInCampaign(
		ctx context.Context, playerUUID uuid.UUID, campaignUUID uuid.UUID,
	) (bool, error)
}

type GetCampaignUC struct {
	repo                 IRepository
	participationChecker CampaignParticipationChecker
}

func NewGetCampaignUC(
	repo IRepository,
	participationChecker CampaignParticipationChecker,
) *GetCampaignUC {
	return &GetCampaignUC{
		repo:                 repo,
		participationChecker: participationChecker,
	}
}

func (uc *GetCampaignUC) GetCampaign(
	ctx context.Context, uuid uuid.UUID, userUUID uuid.UUID,
) (*campaign.Campaign, error) {
	campaign, err := uc.repo.GetCampaign(ctx, uuid)
	if err != nil {
		if errors.Is(err, campaignPg.ErrCampaignNotFound) {
			return nil, ErrCampaignNotFound
		}
		return nil, err
	}

	// Privada só esconde da listagem pública: quem participa (mestre ou
	// jogador com ficha na campanha) continua enxergando-a.
	if campaign.MasterUUID != userUUID && !campaign.IsPublic {
		ok, err := uc.participationChecker.ExistsSheetInCampaign(
			ctx, userUUID, campaign.UUID,
		)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, auth.ErrInsufficientPermissions
		}
	}
	return campaign, nil
}
