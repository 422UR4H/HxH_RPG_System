package enrollment

import (
	"context"

	campaignDomain "github.com/422UR4H/HxH_RPG_System/internal/application/campaign"
	matchDomain "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

type IRejectEnrollment interface {
	Reject(ctx context.Context, enrollmentUUID uuid.UUID, masterUUID uuid.UUID) error
}

type RejectEnrollmentUC struct {
	repo         IRepository
	matchRepo    matchDomain.IRepository
	campaignRepo campaignDomain.IRepository
}

func NewRejectEnrollmentUC(
	repo IRepository,
	matchRepo matchDomain.IRepository,
	campaignRepo campaignDomain.IRepository,
) *RejectEnrollmentUC {
	return &RejectEnrollmentUC{
		repo:         repo,
		matchRepo:    matchRepo,
		campaignRepo: campaignRepo,
	}
}

func (uc *RejectEnrollmentUC) Reject(
	ctx context.Context,
	enrollmentUUID uuid.UUID,
	masterUUID uuid.UUID,
) error {
	status, matchUUID, err := uc.repo.GetEnrollmentByUUID(ctx, enrollmentUUID)
	if err == repository.ErrEnrollmentNotFound {
		return ErrEnrollmentNotFound
	}
	if err != nil {
		return err
	}
	if status == "rejected" {
		return nil
	}

	match, err := uc.matchRepo.GetMatch(ctx, matchUUID)
	if err == repository.ErrMatchNotFound {
		return matchDomain.ErrMatchNotFound
	}
	if err != nil {
		return err
	}
	if match.GameStartAt != nil {
		return ErrMatchAlreadyStarted
	}
	if match.IsFinished() {
		return ErrMatchAlreadyFinished
	}

	campaignMasterUUID, err := uc.campaignRepo.GetCampaignMasterUUID(ctx, match.CampaignUUID)
	if err == repository.ErrCampaignNotFound {
		return campaignDomain.ErrCampaignNotFound
	}
	if err != nil {
		return err
	}
	if campaignMasterUUID != masterUUID {
		return ErrNotMatchMaster
	}

	return uc.repo.RejectEnrollment(ctx, enrollmentUUID)
}
