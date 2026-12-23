package matchsession

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
)

var (
	ErrMapChangeRace  = errtext.Sentence("No modo Disputado, troque o mapa sem alterar a cena ou o horário.")
	ErrMapChangeScene = errtext.Sentence("Escolha uma nova cena para informar as descrições.")
)

// MapChange ajusta a sessão na chegada. Sem Category, a cena e o round continuam.
type MapChange struct {
	Category                *enum.SceneCategory
	BriefInitialDescription string
	SceneClose
}

// MapChangePlan contém os dados de cena e relógio da transação. OldScene e
// OldRound só vêm preenchidos se a operação também fecha a cena.
type MapChangePlan struct {
	Clock    clock.Snapshot
	Pause    *clock.Pause
	From     time.Time
	OldScene *scene.Scene
	OldRound *round.Round
	Scene    *scene.Scene
	Round    *round.Round
}

// PlanMapChange não muda a sessão. A sala serializa as mutações desde a
// preparação até ApplyMapChange e descarta o plano se a gravação falhar.
func (s *MatchSession) PlanMapChange(change MapChange, real time.Time) (*MapChangePlan, error) {
	if s.ended {
		return nil, ErrMatchEnded
	}
	if s.activeRound.HasOpenTurn() {
		return nil, ErrRoundHasOpenTurn
	}
	if s.activeRound.GetMode() == enum.Race && (change.Category != nil || change.StoryAt != nil || change.ConfirmLongSkip) {
		return nil, ErrMapChangeRace
	}
	if change.Category != nil {
		if _, err := enum.SceneCategoryFrom(change.Category.String()); err != nil {
			return nil, err
		}
		return s.planSceneChange(*change.Category, change.BriefInitialDescription, change.SceneClose, clock.PauseMap, real, real)
	}
	if change.BriefInitialDescription != "" || change.BriefFinalDescription != nil {
		return nil, ErrMapChangeScene
	}
	c := *s.clock
	from := c.Now(real)
	pause := c.Pause(clock.PauseMap, real)
	if change.StoryAt != nil {
		if err := c.CheckMove(*change.StoryAt, c.Minimum(0, real), change.ConfirmLongSkip, real); err != nil {
			return nil, err
		}
		if !clockNorm(*change.StoryAt).Equal(from) {
			if _, err := c.Set(*change.StoryAt, change.ConfirmLongSkip, real); err != nil {
				return nil, err
			}
		}
	}
	return &MapChangePlan{Clock: c.Snapshot(real), Pause: pause, From: from, Scene: s.activeScene, Round: s.activeRound}, nil
}

// SimulateMapChange simula, sem mutar, a cobrança dos status da troca (fase 3 dos testes, PR 2):
// UMA cobrança clock da marca "cobrado até" até a hora em que a troca deixa o relógio (com cena
// nova, o segundo do round contado e o salto; sem, o salto do StoryAt). nil = nada a cobrar
// (inclusive sem hora definida). As recusas são as do PlanMapChange.
func (s *MatchSession) SimulateMapChange(change MapChange, real time.Time) (*ChargePlan, error) {
	p, err := s.PlanMapChange(change, real)
	if err != nil {
		return nil, err
	}
	return s.simulatePlanCharge(p), nil
}

// PlanMapChangeWithCharge é o PlanMapChange que aplica, antes de devolver o plano, a cobrança
// simulada por SimulateMapChange (os mesmos dados). O plano é feito antes da cobrança: valida
// tudo antes de mutar e o round antigo lê "drained" antes de uma morte da cobrança esvaziar a
// fila. A marca que a cobrança sobe vai para o retrato do plano. ErrChargePlanStale, sem mutar
// nada, quando a cobrança ficou velha, é de outro destino, ou é nil mas havia o que cobrar.
//
// Diferente do PlanMapChange, este muta a sessão (a cobrança): a sala o chama já decidida a
// gravar, e a cobrança vai na transação da troca (MapChangeData.Charge). Se a gravação falhar, a
// cobrança fica aplicada e pendente, como a de um comando de relógio cujo Save falha.
func (s *MatchSession) PlanMapChangeWithCharge(change MapChange, charge *ChargePlan, real time.Time) (*MapChangePlan, *ChargeResult, error) {
	p, err := s.PlanMapChange(change, real)
	if err != nil {
		return nil, nil, err
	}
	res, err := s.applyPlanCharge(p, charge, real)
	if err != nil {
		return nil, nil, err
	}
	return p, res, nil
}

// planSceneChange é o fechamento comum a change_scene e change_map. Só os
// campos de fechamento das cópias mudam. Turnos, preços e fila ficam intactos.
func (s *MatchSession) planSceneChange(category enum.SceneCategory, brief string, sc SceneClose, reason clock.PauseReason, real, closedAt time.Time) (*MapChangePlan, error) {
	if err := s.checkClose(sc.StoryAt, sc.ConfirmLongSkip, real); err != nil {
		return nil, err
	}
	final, err := normalizeBriefFinal(sc.BriefFinalDescription)
	if err != nil {
		return nil, err
	}

	c := *s.clock
	pause := s.moveClockToClose(&c, reason, sc.StoryAt, real)
	c.RaiseLimit(clock.LimitScene, real)
	storyNow := c.Now(real)
	oldScene, oldRound := *s.activeScene, *s.activeRound
	oldRound.SetDrained(s.activeQueue.IsEmpty())
	oldRound.Close(closedAt)
	oldScene.Close(closedAt)
	oldScene.BriefFinalDescription = final
	oldScene.SetStoryFinishedAt(storyNow)
	next := scene.NewScene(category, brief)
	next.SetStoryStartedAt(storyNow)
	return &MapChangePlan{
		Clock: c.Snapshot(real), Pause: pause, From: s.clock.Now(real),
		OldScene: &oldScene, OldRound: &oldRound, Scene: next, Round: round.NewRound(enum.Free),
	}, nil
}

// ApplyMapChange instala o que foi gravado, sem reler o relógio real.
func (s *MatchSession) ApplyMapChange(p *MapChangePlan) {
	if p.OldScene != nil {
		// A troca explícita de cena interrompe o fluxo disputado. Recalcula a
		// fila no regime em que os dados das ações caíram, antes do novo round.
		s.dropDuelModifiers(true)
		*s.activeScene, *s.activeRound = *p.OldScene, *p.OldRound
		s.activeScene, s.activeRound = p.Scene, p.Round
		clear(s.tiedHolds)
		// O round interrompido não liquida o saldo, mas as velocidades dele não passam ao novo.
		for _, status := range s.statuses {
			status.BarFor(action.BarAction).ResetRound()
			status.BarFor(action.BarMove).ResetRound()
		}
		s.scenePersisted, s.roundPersisted = false, false
	}
	*s.clock = *clock.Reconstruct(p.Clock)
	// Uma prévia de cobrança feita antes da troca fica velha (ErrChargePlanStale): a cena, o
	// relógio e o tabuleiro em que ela foi simulada não são mais os de agora.
	s.statusVersion++
}
