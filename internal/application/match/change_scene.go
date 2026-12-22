package match

import (
	"context"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// IChangeScene é a troca de cena com a cobrança dos status do trecho (E7): Simulate simula, sem
// mutar, UMA cobrança clock do segundo do round contado mais o salto até o fim da cena; Execute
// troca a cena aplicando aquela simulação (os mesmos dados). A sala decide entre os dois se pede
// a prévia ao mestre.
type IChangeScene interface {
	Simulate(session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, sceneClose matchsession.SceneClose) (*matchsession.ChargePlan, error)
	Execute(ctx context.Context, session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, category enum.SceneCategory, briefDesc string, sceneClose matchsession.SceneClose, plan *matchsession.ChargePlan) (*sceneentity.Scene, *roundentity.Round, *clock.Pause, *matchsession.ChargeResult, error)
}

type ChangeSceneUC struct{}

func NewChangeSceneUC() *ChangeSceneUC {
	return &ChangeSceneUC{}
}

func (uc *ChangeSceneUC) Simulate(
	session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, sceneClose matchsession.SceneClose,
) (*matchsession.ChargePlan, error) {
	if callerUUID != masterUUID {
		return nil, ErrNotMatchMaster
	}
	return session.SimulateSceneChange(sceneClose)
}

// Execute troca a cena e aplica plan (de Simulate). ErrChargePlanStale, sem mutar nada, quando o
// plano ficou velho ou é de outro destino.
func (uc *ChangeSceneUC) Execute(
	_ context.Context,
	session *matchsession.MatchSession,
	masterUUID, callerUUID uuid.UUID,
	category enum.SceneCategory,
	briefDesc string,
	sceneClose matchsession.SceneClose,
	plan *matchsession.ChargePlan,
) (*sceneentity.Scene, *roundentity.Round, *clock.Pause, *matchsession.ChargeResult, error) {
	if callerUUID != masterUUID {
		return nil, nil, nil, nil, ErrNotMatchMaster
	}
	return session.ChangeSceneWithCharge(category, briefDesc, sceneClose, plan)
}

var _ IChangeScene = (*ChangeSceneUC)(nil)
