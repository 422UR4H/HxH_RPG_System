package matchsession

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

const escapeCost = "Cada tentativa de sair do agarrão custa uma ação."

// HoldTied diz se o empate neste vínculo trava uma nova tentativa. Só no round disputado
// (dono, 2026-12-23): o livre não termina sozinho, e a trava ficaria sem prazo.
func (s *MatchSession) HoldTied(effectID, holderID uuid.UUID) bool {
	return s.activeRound.GetMode() == enum.Race && s.tiedHolds[turn.HoldTie{EffectID: effectID, HolderID: holderID}]
}

// LoadTiedHolds recupera os empates dos turnos já fechados no round ativo.
func (s *MatchSession) LoadTiedHolds(ties []turn.HoldTie) {
	for _, tie := range ties {
		s.rememberHoldTie(tie)
	}
}

func (s *MatchSession) rememberHoldTie(tie turn.HoldTie) {
	if s.tiedHolds == nil {
		s.tiedHolds = make(map[turn.HoldTie]bool)
	}
	s.tiedHolds[tie] = true
}

func held(e statuseffect.Effect) bool {
	return e.Kind == statuseffect.KindRestrained && e.Params.RestrainedBy == statuseffect.RestraintCharacter && e.Params.HolderID != nil
}

// Só o passo alcançado na abertura ou acrescentado pelo mestre disputa.
// A CD fixa a rolagem de quem segura para as próximas leituras da corrente.
func (s *MatchSession) opposeEscape(t *skilltest.Check) {
	h := t.Hold
	// A tentativa foi paga mesmo que o vínculo tenha mudado na fila.
	s.openTurn().MarkEscapeAttempt()
	e, ok := s.FindStatusEffect(*t.Against)
	if !ok || !held(e) || *e.Params.HolderID != h.HolderID || s.HoldTied(e.ID, h.HolderID) {
		h.Unavailable = true
		return
	}
	h.Restraint = &e
	id := h.HolderID
	sum := s.StatusSummaryOf(id)
	if sheet := s.charSheets[id]; sheet != nil && !sum.CannotAct && len(sum.LockedDomains[statuseffect.DomainAttack]) == 0 {
		h.Grab = s.deriveCheck(&action.RollCheck{}, service.RollInput{
			SkillName: enum.Grab.String(), SkillValue: skillValueOn(sheet, enum.Grab),
			Status: service.StatusRollOf(s.statusEffects[id], statuseffect.Test{Skill: enum.Grab, Domains: []statuseffect.Domain{statuseffect.DomainAttack}}),
		})
	}
	t.Difficulty = skilltest.Difficulty{Value: h.Grab.Total}
	t.NoDifficulty = false
}

func (s *MatchSession) recordEscape(t *skilltest.Check, out service.RollOutcome) {
	if out.AutoFailed || t.Hold.Unavailable {
		return
	}
	if out.Total == t.Difficulty.Value {
		t.Hold.Tied = true
		if s.activeRound.GetMode() != enum.Race {
			return
		}
		tie := turn.HoldTie{EffectID: *t.Against, HolderID: t.Hold.HolderID}
		s.rememberHoldTie(tie)
		s.openTurn().AddHoldTie(tie)
	}
}
