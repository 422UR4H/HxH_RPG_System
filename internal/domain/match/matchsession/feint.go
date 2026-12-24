package matchsession

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

const feintOnly = "A finta só pode imitar um ataque comum, um movimento ou os dois juntos."

func (s *MatchSession) validateFeintTarget(actor uuid.UUID, targets []uuid.UUID) error {
	if len(targets) != 1 || targets[0] == actor || s.CategorizeTarget(targets[0]) != service.TargetKindCharacter {
		return errtext.Sentence("Escolha um único outro personagem para fintar.")
	}
	return nil
}

func (s *MatchSession) validateFeint(a *action.Action, spec *ChainSpec) error {
	if s.activeRound.GetMode() != enum.Race {
		return errtext.Sentence("Só é possível fintar no round disputado.")
	}
	if err := s.validateFeintTarget(a.GetActorID(), a.TargetID); err != nil {
		return err
	}
	if isReaction(a) || (a.Move == nil && a.Attack == nil) || a.Interact != nil || a.Trigger != nil ||
		a.Defense != nil || a.Dodge != nil || a.Repel != nil || a.ReleaseEffectID != nil ||
		(a.Attack != nil && (a.Attack.Grab != "" || a.Attack.Charge != nil || a.Attack.Spread != "")) ||
		(a.Move != nil && a.Move.Charge != nil) || len(a.Skills) > 0 || (spec != nil && len(spec.Tests) > 0) {
		return errtext.Sentence(feintOnly)
	}
	return nil
}

// Só a Visão do alvo atual entra na corrente. Se o mestre voltar ao alvo
// anterior, ele recupera o mesmo teste, com os dados, ajustes e leitores.
func (s *MatchSession) retargetFeint(a *action.Action) {
	c := s.chains[a.GetID()]
	if c == nil || len(c.FeintChecks) == 0 {
		return
	}
	old := c.FeintChecks[0]
	id := a.TargetID[0]
	if old.CharacterID == id {
		return
	}
	if s.parkedFeintChecks == nil {
		s.parkedFeintChecks = make(map[uuid.UUID]*skilltest.Check)
	}
	s.parkedFeintChecks[old.CharacterID] = old
	if ck := s.parkedFeintChecks[id]; ck != nil {
		c.FeintChecks[0] = ck
		delete(s.parkedFeintChecks, id)
	} else {
		c.FeintChecks = s.newFeintChecks(a, s.now().Truncate(time.Microsecond))
	}
	s.addChainHappening(ChainHappening{Chains: []uuid.UUID{a.GetID()}})
}
