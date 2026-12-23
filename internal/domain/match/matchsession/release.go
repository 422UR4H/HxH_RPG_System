package matchsession

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

const releaseOnly = "Soltar exige uma ação própria, sem teste."

func (s *MatchSession) heldByActor(a *action.Action) (uuid.UUID, statuseffect.Effect, bool) {
	owner, e, ok := s.locateStatusEffect(*a.ReleaseEffectID)
	return owner, e, ok && e.Kind == statuseffect.KindRestrained && e.Params.RestrainedBy == statuseffect.RestraintCharacter &&
		e.Params.HolderID != nil && *e.Params.HolderID == a.GetActorID()
}

func (s *MatchSession) validateRelease(a *action.Action, spec *ChainSpec) error {
	if a.ReactToID != uuid.Nil || a.ReactionKind != "" || a.GrabResistance != "" || len(a.TargetID) > 0 ||
		a.Attack != nil || a.Feint != nil || a.Trigger != nil || a.Move != nil || a.Interact != nil || a.Repel != nil ||
		a.Defense != nil || a.Dodge != nil || len(a.Skills) > 0 ||
		(spec != nil && (len(spec.Tests) > 0 || len(spec.Steps) > 0 || len(spec.Against) > 0)) {
		return chainInvalid(releaseOnly)
	}
	if _, _, ok := s.heldByActor(a); !ok || (spec != nil && spec.CanSee != nil && !spec.CanSee(*a.ReleaseEffectID)) {
		return chainInvalid(againstMissing)
	}
	return nil
}

// A soltura só acontece na abertura. Se o Preso saiu ou mudou de mão na fila,
// a ação já foi cobrada e não tira outro efeito no lugar.
func (s *MatchSession) happenOpenedAction(a *action.Action) ChainHappening {
	if a.ReleaseEffectID == nil {
		return s.happenChain(a)
	}
	owner, e, ok := s.heldByActor(a)
	if !ok {
		return ChainHappening{}
	}
	s.replaceOneEffect(owner, e.ID, nil)
	if !s.IsDead(owner) {
		s.rederiveForStatus(owner)
	}
	e.UpdatedAt = s.now().Truncate(time.Microsecond)
	id := a.GetID()
	return ChainHappening{AgainstWrites: []statuseffect.Write{{
		Delete: true, Effect: e, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved, ActionID: &id},
	}}}
}
