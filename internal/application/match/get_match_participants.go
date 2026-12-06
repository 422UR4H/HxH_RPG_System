package match

import (
	"context"
	"errors"

	"github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	matchEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	matchPg "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	"github.com/google/uuid"
)

type GetMatchParticipantsResult struct {
	Participants   []*matchEntity.Participant
	ViewerIsMaster bool
	ViewerUUID     uuid.UUID
}

type IGetMatchParticipants interface {
	Get(ctx context.Context, matchUUID, userUUID uuid.UUID) (*GetMatchParticipantsResult, error)
}

type GetMatchParticipantsUC struct {
	matchRepo            IRepository
	participationChecker CampaignParticipationChecker
}

func NewGetMatchParticipantsUC(
	matchRepo IRepository,
	participationChecker CampaignParticipationChecker,
) *GetMatchParticipantsUC {
	return &GetMatchParticipantsUC{
		matchRepo:            matchRepo,
		participationChecker: participationChecker,
	}
}

func (uc *GetMatchParticipantsUC) Get(
	ctx context.Context, matchUUID, userUUID uuid.UUID,
) (*GetMatchParticipantsResult, error) {
	match, err := uc.matchRepo.GetMatch(ctx, matchUUID)
	if err != nil {
		if errors.Is(err, matchPg.ErrMatchNotFound) {
			return nil, ErrMatchNotFound
		}
		return nil, err
	}

	viewerIsMaster := match.MasterUUID == userUUID
	if !match.IsPublic && !viewerIsMaster {
		ok, err := uc.participationChecker.ExistsSheetInCampaign(
			ctx, userUUID, match.CampaignUUID,
		)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, auth.ErrInsufficientPermissions
		}
	}

	participants, err := uc.matchRepo.ListParticipantsByMatchUUID(ctx, matchUUID)
	if err != nil {
		return nil, err
	}

	// O NPC é segredo do mestre: o jogador não o recebe pelo REST (nem durante
	// nem depois da partida). Ele ganha o card do NPC pelo WS (npc_cards).
	if !viewerIsMaster {
		visible := make([]*matchEntity.Participant, 0, len(participants))
		for _, p := range participants {
			if p.Sheet.PlayerUUID != nil {
				visible = append(visible, p)
			}
		}
		participants = visible
	}

	return &GetMatchParticipantsResult{
		Participants:   participants,
		ViewerIsMaster: viewerIsMaster,
		ViewerUUID:     userUUID,
	}, nil
}
