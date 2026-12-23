package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func releaseAction(actor, effect uuid.UUID) *action.Action {
	a := bareAction(actor)
	a.Speed.SkillName = enum.Legerity.String()
	a.ReleaseEffectID = &effect
	return a
}

func TestReleaseHold(t *testing.T) {
	for _, mode := range []enum.RoundMode{enum.Free, enum.Race} {
		t.Run(mode.String(), func(t *testing.T) {
			holder, other, third := uuid.New(), uuid.New(), uuid.New()
			s, chars := raceSessionWithSheets(t, mode, holder, other, third)
			rolls := &countingSource{face: 8}
			s.SetRollSource(rolls)
			held := func(id uuid.UUID) statuseffect.Effect {
				e := effectOf(id, statuseffect.KindRestrained, statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &chars[0]})
				setEffects(s, id, e)
				return e
			}
			first, second := held(chars[1]), held(chars[2])
			if err := s.EnqueueAction(third, releaseAction(chars[2], first.ID)); err == nil {
				t.Fatal("accepted third party")
			}
			a := releaseAction(chars[0], first.ID)
			if err := s.EnqueueActionWithChain(holder, a, &matchsession.ChainSpec{CanSee: func(uuid.UUID) bool { return false }}); err == nil || err.Error() != "Esse efeito não existe." {
				t.Fatalf("hidden: %v", err)
			}
			if err := s.EnqueueActionWithChain(holder, a, &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Force}}}); err == nil {
				t.Fatal("accepted chain")
			}
			bad := releaseAction(chars[0], first.ID)
			bad.Attack = &action.Attack{}
			if err := s.EnqueueAction(holder, bad); err == nil || rolls.rolls != 0 {
				t.Fatal("accepted mixed action or rolled")
			}
			if service.ProjectAction(*a, service.Viewer{}, true).ReleaseEffectID != nil {
				t.Fatal("effect id leaked")
			}
			if err := s.EnqueueAction(holder, a); err != nil {
				t.Fatal(err)
			}
			if !a.ChargesActionBar() || a.TypeName() != "release" || len(s.StatusEffectsOf(chars[1])) != 1 {
				t.Fatal("wrong release declaration")
			}
			tr, err := s.OpenNextAction()
			if err != nil {
				t.Fatal(err)
			}
			writes := tr.OpenedChain.AgainstWrites
			if len(writes) != 1 || !writes[0].Delete || writes[0].Effect.ID != first.ID {
				t.Fatalf("writes %+v", writes)
			}
			ev := writes[0].Event
			if ev == nil || ev.Change != statuseffect.ChangeRemoved || ev.ActionID == nil || *ev.ActionID != a.GetID() {
				t.Fatalf("event %+v", ev)
			}
			if left := s.StatusEffectsOf(chars[2]); len(s.StatusEffectsOf(chars[1])) != 0 || len(left) != 1 || left[0].ID != second.ID {
				t.Fatalf("writes %+v", writes)
			}
			want := 0
			if mode == enum.Race {
				want = 2
			}
			if rolls.rolls != want {
				t.Fatalf("rolled %d, want %d for speed only", rolls.rolls, want)
			}
			if _, err := s.ApplyMasterAction(&action.MasterAction{ActionID: a.GetID(), TargetID: []uuid.UUID{chars[1]}}, uuid.New()); err == nil {
				t.Fatal("accepted target edit on release")
			}
			setEffects(s, chars[1], first)
			if _, err := s.ApplyMasterAction(&action.MasterAction{ActionID: a.GetID(), Conditions: []action.ConditionEdit{{Field: action.FieldSpeed}}}, uuid.New()); err != nil {
				t.Fatal(err)
			}
			s.ResolveTurn(tr.Opened)
			if _, err = s.CloseOpenTurn(); err != nil || len(s.StatusEffectsOf(chars[1])) != 1 {
				t.Fatal("release repeated")
			}
			b := releaseAction(chars[0], second.ID)
			if err := s.EnqueueAction(holder, b); err != nil {
				t.Fatal(err)
			}
			second.Params.HolderID = &chars[1]
			setEffects(s, chars[2], second)
			next, err := s.PullAction(b.GetID())
			if err != nil || len(next.OpenedChain.AgainstWrites) != 0 || len(s.StatusEffectsOf(chars[2])) != 1 {
				t.Fatal("released after holder changed")
			}
		})
	}
}
