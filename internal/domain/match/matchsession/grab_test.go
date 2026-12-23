package matchsession_test

import (
	"reflect"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func openGrabForSettlement(t *testing.T) (*matchsession.MatchSession, *turn.Turn, uuid.UUID, uuid.UUID) {
	t.Helper()
	playerA, playerB := uuid.New(), uuid.New()
	s, chars := raceSessionWithSheets(t, enum.Free, playerA, playerB)
	s.SetRollSource(&countingSource{face: 8})
	a := attackBy(chars[0], chars[1])
	a.Attack.Weapon = nil
	a.Attack.Hit.SkillName = enum.Quickness.String()
	a.Attack.Grab = "simple"
	mustEnqueue(t, s, playerA, a)
	return s, mustOpen(t, s), chars[1], playerB
}

func TestGrabSettlement(t *testing.T) {
	s, tn, target, playerB := openGrabForSettlement(t)
	actor := tn.ActionRef().GetActorID()
	s.ResolveTurn(tn)
	if len(s.StatusEffectsOf(target)) != 0 {
		t.Fatal("preview applied restraint")
	}
	move := mustEnqueue(t, s, playerB, moveBy(target))
	attack := mustEnqueue(t, s, playerB, attackBy(target, actor))
	tr, err := s.OpenNextAction()
	if err != nil {
		t.Fatal(err)
	}
	es := s.StatusEffectsOf(target)
	if len(es) != 1 || es[0].Kind != statuseffect.KindRestrained || es[0].Params.RestrainedBy != statuseffect.RestraintCharacter ||
		es[0].Params.HolderID == nil || *es[0].Params.HolderID != actor || es[0].Params.Difficulty != nil {
		t.Fatalf("wrong restraint after close: %+v", es)
	}
	if len(tr.Restraints) != 1 || tr.Restraints[0].Effect.ID != es[0].ID || tr.Restraints[0].Event == nil || tr.Restraints[0].Event.Change != statuseffect.ChangeApplied ||
		len(tr.RestraintDrops) != 1 || tr.RestraintDrops[0].Action.GetID() != move.GetID() {
		t.Fatalf("writes %+v, drops %+v", tr.Restraints, tr.RestraintDrops)
	}
	if s.IsQueued(move.GetID()) || tr.Opened == nil || tr.Opened.ActionRef().GetID() != attack.GetID() {
		t.Fatal("restraint must cancel the move and allow the attack before selecting the next action")
	}
}

func TestGrabSettlementCrush(t *testing.T) {
	for _, tc := range []struct {
		name         string
		by           statuseffect.Restraint
		veto, lethal bool
	}{
		{name: "surviving target"},
		{name: "master veto", veto: true},
		{name: "killing blow", lethal: true},
		{name: "already held by a thing", by: statuseffect.RestraintThing},
		{name: "another holder", by: statuseffect.RestraintCharacter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tn, target, playerB := openGrabForSettlement(t)
			a := tn.ActionRef()
			var existing statuseffect.Effect
			if tc.by != "" {
				p := statuseffect.Params{RestrainedBy: tc.by}
				if tc.by == statuseffect.RestraintCharacter {
					h := uuid.New()
					p.HolderID = &h
				}
				existing = effectOf(target, statuseffect.KindRestrained, p)
				setEffects(s, target, existing)
			}
			if tc.veto {
				ma := action.NewMasterAction()
				ma.ActionID = a.GetID()
				ma.VetoRestraint = &tc.veto
				if _, err := s.ApplyMasterAction(ma, uuid.New()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.AttachReaction(playerB, reactionBy(target, a.GetID(), action.ReactNothing)); err != nil {
				t.Fatal(err)
			}
			sheet, _ := s.GetCharSheet(target)
			hp := sheet.GetAllStatusBar()[enum.Health]
			if tc.lethal {
				if err := hp.SetCurrent(hp.GetMin() + 4); err != nil {
					t.Fatal(err)
				}
			}
			before := hp.GetCurrent()
			// Agarrar 16, resistência zero, Defesa 11. O veto só cancela o vínculo.
			tr, err := s.CloseOpenTurn()
			if err != nil {
				t.Fatal(err)
			}
			if hp.GetCurrent() != before-5 || s.IsDead(target) != tc.lethal {
				t.Fatalf("hp %d -> %d, dead %t", before, hp.GetCurrent(), s.IsDead(target))
			}
			if tc.lethal {
				if len(tr.StunTests) != 0 || len(tr.Restraints) != 0 {
					t.Fatal("dead target tested tenacity or became restrained")
				}
				return
			}
			if len(tr.StunTests) != 1 || tr.StunTests[0].Difficulty.Value != 5 {
				t.Fatalf("tenacity: %+v", tr.StunTests)
			}
			es := s.StatusEffectsOf(target)
			switch {
			case tc.by != "":
				if len(tr.Restraints) != 0 || len(es) != 1 || !reflect.DeepEqual(es[0], existing) {
					t.Fatalf("existing restraint changed: %+v", es)
				}
			case tc.veto:
				if len(tr.Restraints) != 0 || len(es) != 0 {
					t.Fatalf("vetoed restraint applied: %+v", es)
				}
			default:
				if len(tr.Restraints) != 1 || len(es) != 1 || es[0].Kind != statuseffect.KindRestrained {
					t.Fatalf("missing restraint: %+v", es)
				}
			}
		})
	}
}

func TestGrabSettlementUsesEditedTarget(t *testing.T) {
	players := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	s, chars := raceSessionWithSheets(t, enum.Free, players...)
	s.SetRollSource(&countingSource{face: 8})
	a := attackBy(chars[0], chars[1])
	a.Attack.Weapon = nil
	a.Attack.Grab = "targeted"
	mustEnqueue(t, s, players[0], a)
	tn := mustOpen(t, s)
	r := reactionBy(chars[1], a.GetID(), action.ReactNothing)
	if _, err := s.AttachReaction(players[1], r); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.OpenReaction(r.GetID()); err != nil {
		t.Fatal(err)
	}
	ma := action.NewMasterAction()
	ma.ActionID = tn.ActionRef().GetID()
	ma.TargetID = []uuid.UUID{chars[2]}
	if _, err := s.ApplyMasterAction(ma, uuid.New()); err != nil {
		t.Fatal(err)
	}
	tr, err := s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Damaged) != 0 || len(s.StatusEffectsOf(chars[1])) != 0 || len(tr.Restraints) != 1 || tr.Restraints[0].Effect.CharacterID != chars[2] {
		t.Fatalf("previous target still hit after retarget, damaged=%+v restrained=%+v", tr.Damaged, tr.Restraints)
	}
}

func TestGrabSettlementLosesContactAfterEdit(t *testing.T) {
	s, tn, target, _ := openGrabForSettlement(t)
	ma := action.NewMasterAction()
	ma.ActionID = tn.GetReactions()[0].GetID()
	ma.Conditions = []action.ConditionEdit{{Field: action.FieldDodge, Condition: action.RollCondition{Modifier: 5}}}
	if _, err := s.ApplyMasterAction(ma, uuid.New()); err != nil {
		t.Fatal(err)
	}
	tr, err := s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Restraints) != 0 || len(tr.Damaged) != 0 || len(s.StatusEffectsOf(target)) != 0 {
		t.Fatal("a tied dodge must clear the predicted restraint")
	}
}
