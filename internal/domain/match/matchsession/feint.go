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

// FeintEdge é a diferença que passa ao próximo elo e a Guarda particular
// contra o alvo. A Visão anulada não transmite diferença.
type FeintEdge struct {
	Margin  int
	Exposed bool
}

type feintReading struct {
	actor, target uuid.UUID
	edge          FeintEdge
}

// FeintAgainst consulta a prévia do turno, ou a última leitura liquidada
// daquele autor. Nunca expõe a margem de outro alvo.
func (s *MatchSession) FeintAgainst(actorID, targetID uuid.UUID) (FeintEdge, bool) {
	v := s.feintEdges[actorID]
	if p := s.feintPreview; p != nil && p.actor == actorID {
		v = *p
	}
	if targetID == uuid.Nil || v.target != targetID {
		return FeintEdge{}, false
	}
	return v.edge, true
}

// Cada edição parte da última finta fechada. A prévia anterior nunca
// sustenta uma Guarda que só chegou a abrir durante a própria edição.
func (s *MatchSession) previewFeint(a *action.Action, ck *skilltest.Check) {
	if a == nil || a.Feint == nil {
		return
	}
	v := feintReading{actor: a.GetActorID(), target: ck.CharacterID}
	if ck.Passed() {
		if s.perceivedFeint == nil {
			s.perceivedFeint = make(map[uuid.UUID]bool)
		}
		s.perceivedFeint[v.target] = true
	}
	if margin, ok := ck.Margin(); ok {
		v.edge.Margin = -margin
		old := s.feintEdges[v.actor]
		v.edge.Exposed = (a.Attack != nil && margin >= 10) || (margin > 0 && old.target == v.target && old.edge.Exposed)
	}
	s.feintPreview = &v
}

func (s *MatchSession) settleFeint() {
	if p := s.feintPreview; p != nil {
		if s.feintEdges == nil {
			s.feintEdges = make(map[uuid.UUID]feintReading)
		}
		s.feintEdges[p.actor] = *p
	}
	s.feintPreview = nil
	s.perceivedFeint = nil
	s.parkedFeintChecks = nil
}

// FeintReader inclui quem já tinha recebido a leitura antes de o mestre
// mudar o alvo. A troca não dá acesso à Visão do substituto.
func (s *MatchSession) FeintReader(actionID, playerID uuid.UUID) bool {
	c := s.chains[actionID]
	if c == nil || len(c.FeintChecks) == 0 {
		return false
	}
	reads := func(ck *skilltest.Check) bool {
		for _, v := range ck.Viewers {
			if v.PlayerID == playerID {
				return true
			}
		}
		return false
	}
	if reads(c.FeintChecks[0]) {
		return true
	}
	for _, ck := range s.parkedFeintChecks {
		if ck.Origin.ActionID == actionID && reads(ck) {
			return true
		}
	}
	return false
}
