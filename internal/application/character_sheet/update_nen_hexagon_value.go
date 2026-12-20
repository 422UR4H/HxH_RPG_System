package charactersheet

import (
	"context"
	"errors"

	"github.com/422UR4H/HxH_RPG_System/internal/domain"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/spiritual"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
)

type IUpdateNenHexagonValue interface {
	UpdateNenHexagonValue(
		ctx context.Context, charSheet *sheet.CharacterSheet, method string,
	) (*spiritual.NenHexagonUpdateResult, error)
}

type UpdateNenHexagonValueUC struct {
	checker IFreeStateChecker
	repo    IRepository
}

func NewUpdateNenHexagonValueUC(
	repo IRepository, checker IFreeStateChecker,
) *UpdateNenHexagonValueUC {
	return &UpdateNenHexagonValueUC{
		checker: checker,
		repo:    repo,
	}
}

func (uc *UpdateNenHexagonValueUC) UpdateNenHexagonValue(
	ctx context.Context, charSheet *sheet.CharacterSheet, method string,
) (*spiritual.NenHexagonUpdateResult, error) {

	if charSheet.GetPlayerUUID() != nil {
		if charSheet.GetCampaignUUID() != nil {
			return nil, ErrNenHexLocked
		}
		submitted, err := uc.checker.ExistsSubmittedCharacterSheet(ctx, charSheet.UUID)
		if err != nil {
			return nil, domain.NewDBError(err)
		}
		if submitted {
			return nil, ErrNenHexLocked
		}
	}
	if charSheet.GetCurrHexValue() == nil {
		return nil, ErrNenHexNotInitialized
	}

	var result *spiritual.NenHexagonUpdateResult
	var err error

	switch method {
	case "increase":
		result, err = charSheet.IncreaseNenHexValue()
	case "decrease":
		result, err = charSheet.DecreaseNenHexValue()
	default:
		err = ErrInvalidUpdateHexValMethod
	}
	if err != nil {
		return nil, err
	}

	uuid := charSheet.UUID.String()
	dbErr := uc.repo.UpdateNenHexagonValue(ctx, uuid, result.CurrentHexVal)
	if errors.Is(dbErr, repository.ErrCharacterSheetNotFree) {
		return nil, ErrNenHexLocked
	}
	if dbErr != nil {
		return nil, domain.NewDBError(dbErr)
	}
	return result, nil
}
