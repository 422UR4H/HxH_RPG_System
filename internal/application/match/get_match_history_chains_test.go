package match_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	matchEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

type fakeChainLister struct{ chains map[uuid.UUID]skilltest.Chain }

func (f *fakeChainLister) ListChainsForMatch(_ context.Context, _ uuid.UUID) (map[uuid.UUID]skilltest.Chain, error) {
	return f.chains, nil
}

// chainHistoryFixture monta um turno fechado com uma ação do pcA e uma reação do pcB, cada uma
// com sua corrente gravada.
type chainHistoryFixture struct {
	masterUUID, ownerA, ownerB, outsider uuid.UUID
	pcA, pcB                             uuid.UUID
	actionID, reactionID                 uuid.UUID
	chains                               map[uuid.UUID]skilltest.Chain
	at                                   time.Time
}

func newChainHistoryFixture() *chainHistoryFixture {
	f := &chainHistoryFixture{
		masterUUID: uuid.New(), ownerA: uuid.New(), ownerB: uuid.New(), outsider: uuid.New(),
		pcA: uuid.New(), pcB: uuid.New(), actionID: uuid.New(), reactionID: uuid.New(),
		at: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC),
	}
	return f
}

func (f *chainHistoryFixture) check(pc uuid.UUID, display skilltest.DisplayMode, viewers ...skilltest.Viewer) *skilltest.Check {
	resolved := f.at
	return &skilltest.Check{
		ID: uuid.New(), CharacterID: pc, Display: display,
		Subject:    skilltest.Subject{Skill: enum.Stealth},
		Difficulty: skilltest.Difficulty{Value: 10},
		Producer:   skilltest.ProducerPlayer, State: skilltest.StateRolled,
		Outcome: &service.RollOutcome{Total: 12, Dice: []int{6, 6}},
		Viewers: viewers, ResolvedAt: &resolved, Bonus: 2,
	}
}

func (f *chainHistoryFixture) chainOf(id, actor uuid.UUID, origin skilltest.OriginKind, tests ...*skilltest.Check) skilltest.Chain {
	steps := []skilltest.Step{}
	for _, t := range tests {
		steps = append(steps, skilltest.Step{Kind: skilltest.StepTest, TestID: t.ID})
	}
	return skilltest.Chain{ActionID: id, ActorID: actor, Origin: origin, Steps: steps, Tests: tests}
}

func (f *chainHistoryFixture) get(t *testing.T, reader uuid.UUID) match.HistoryTurn {
	t.Helper()
	matchUUID := uuid.New()
	turn := match.HistoryTurn{
		UUID: uuid.New(), FinishedAt: f.at.Add(time.Minute),
		Action: *action.NewAction(f.pcA, nil, uuid.Nil, nil,
			action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil, action.WithReconstructedID(f.actionID)),
		Reactions: []action.Action{*action.NewAction(f.pcB, nil, uuid.Nil, nil,
			action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil, action.WithReconstructedID(f.reactionID))},
	}
	if c := f.chains[f.actionID]; len(c.Steps) > 0 && c.Steps[len(c.Steps)-1].Kind == skilltest.StepAttack {
		turn.Action.Attack = &action.Attack{Hit: action.RollCheck{Attempts: action.RollAttempts{Primary: []int{10, 10}}}}
		turn.Resolution = &service.TurnResolution{ActionResult: service.RollResult{Total: 54, SkillValue: 10, DiceRolled: []int{10, 10}, IsCritical: true},
			CharacterResults: []service.CharacterResult{{TargetID: f.pcB, ReactionID: f.reactionID, ReactionKind: string(action.ReactDodge), ReactionTotal: 30, Dodge: service.RollOutcome{Total: 30}}}}
	}
	uc := match.NewGetMatchHistoryUC(
		&testutil.MockMatchRepo{
			GetMatchFn: func(_ context.Context, _ uuid.UUID) (*matchEntity.Match, error) {
				return &matchEntity.Match{UUID: matchUUID, MasterUUID: f.masterUUID, IsPublic: true}, nil
			},
			ListParticipantsByMatchUUIDFn: func(_ context.Context, _ uuid.UUID) ([]*matchEntity.Participant, error) {
				return []*matchEntity.Participant{
					{Sheet: csEntity.Summary{UUID: f.pcA, NickName: "A", PlayerUUID: &f.ownerA}},
					{Sheet: csEntity.Summary{UUID: f.pcB, NickName: "B", PlayerUUID: &f.ownerB}},
				}, nil
			},
		},
		&mockHistoryRoundRepo{fn: func(_ context.Context, _ uuid.UUID) ([]match.HistoryScene, error) {
			return historyWithTurns(turn), nil
		}},
		&mockParticipationChecker{}, nil, nil, nil,
	).WithChains(&fakeChainLister{chains: f.chains})
	res, err := uc.Get(context.Background(), matchUUID, reader)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return res.Scenes[0].Rounds[0].Turns[0]
}

func TestHistoryChainProjectedPerViewer(t *testing.T) {
	f := newChainHistoryFixture()
	early := f.at.Add(-time.Minute)
	read := f.check(f.pcA, skilltest.DisplayExplicit, skilltest.Viewer{PlayerID: f.ownerA, GrantedAt: early})
	unread := f.check(f.pcA, skilltest.DisplayExplicit, skilltest.Viewer{PlayerID: f.ownerB, GrantedAt: early})
	f.chains = map[uuid.UUID]skilltest.Chain{
		f.actionID: f.chainOf(f.actionID, f.pcA, skilltest.OriginAction, read, unread),
		f.reactionID: f.chainOf(f.reactionID, f.pcB, skilltest.OriginReaction,
			f.check(f.pcB, skilltest.DisplayExplicit, skilltest.Viewer{PlayerID: f.ownerB, GrantedAt: early})),
	}

	t.Run("the master gets every test", func(t *testing.T) {
		tu := f.get(t, f.masterUUID)
		if tu.ActionChain == nil || !tu.ActionChain.Master || len(tu.ActionChain.Chain.Tests) != 2 {
			t.Fatalf("ActionChain = %+v", tu.ActionChain)
		}
		if _, ok := tu.ReactionChains[f.reactionID]; !ok {
			t.Fatal("reaction chain missing for the master")
		}
	})
	t.Run("a player gets only the tests he reads", func(t *testing.T) {
		tu := f.get(t, f.ownerA)
		if tu.ActionChain == nil || tu.ActionChain.Master || len(tu.ActionChain.Tests) != 1 ||
			tu.ActionChain.Tests[0].Check.ID != read.ID {
			t.Fatalf("ActionChain = %+v", tu.ActionChain)
		}
		// Só o passo do teste que ele lê: o do teste que não lê some (spec §4.3).
		if st := tu.ActionChain.Steps; len(st) != 1 || st[0].TestID != read.ID {
			t.Fatalf("steps = %+v, want only the step of the test he reads", st)
		}
		// perceives the reactor: the chain comes, without the step of the test he does not read
		if rc, ok := tu.ReactionChains[f.reactionID]; !ok || len(rc.Tests) != 0 || len(rc.Steps) != 0 {
			t.Fatalf("reaction chain = %+v, want no test and no test step", rc)
		}
	})
	t.Run("a player who reads nothing and perceives the actor still gets the steps", func(t *testing.T) {
		tu := f.get(t, f.outsider)
		if tu.ActionChain == nil || len(tu.ActionChain.Tests) != 0 || tu.ActionChain.Steps == nil || len(tu.ActionChain.Steps) != 0 {
			t.Fatalf("ActionChain = %+v, want an empty step list (no test he reads)", tu.ActionChain)
		}
	})
}

func TestHistoryLateViewerDoesNotSeePast(t *testing.T) {
	f := newChainHistoryFixture()
	late := f.check(f.pcA, skilltest.DisplayExplicit,
		skilltest.Viewer{PlayerID: f.ownerB, GrantedAt: f.at.Add(time.Second)})
	f.chains = map[uuid.UUID]skilltest.Chain{
		f.actionID: f.chainOf(f.actionID, f.pcA, skilltest.OriginAction, late),
	}
	tu := f.get(t, f.ownerB)
	if tu.ActionChain != nil && len(tu.ActionChain.Tests) != 0 {
		t.Fatalf("a viewer granted after the test happened read it: %+v", tu.ActionChain.Tests)
	}
	if tu := f.get(t, f.masterUUID); tu.ActionChain == nil || len(tu.ActionChain.Chain.Tests) != 1 {
		t.Fatal("the master must still read it")
	}
}

func TestHistorySecretChainTestMasterOnly(t *testing.T) {
	f := newChainHistoryFixture()
	early := f.at.Add(-time.Minute)
	secret := f.check(f.pcA, skilltest.DisplaySecret, skilltest.Viewer{PlayerID: f.ownerA, GrantedAt: early})
	f.chains = map[uuid.UUID]skilltest.Chain{
		f.actionID: f.chainOf(f.actionID, f.pcA, skilltest.OriginAction, secret),
	}
	if tu := f.get(t, f.ownerA); tu.ActionChain != nil && len(tu.ActionChain.Tests) != 0 {
		t.Fatalf("a secret test reached a player: %+v", tu.ActionChain.Tests)
	}
	if tu := f.get(t, f.masterUUID); tu.ActionChain == nil || len(tu.ActionChain.Chain.Tests) != 1 {
		t.Fatal("the master must read the secret test")
	}
}

// Quem não vê a CD de um teste que falhou perde só o total que levou a falta, no golpe e na reação.
func TestHistoryHidesTotalsThatCarryAHiddenShortfall(t *testing.T) {
	for _, origin := range []skilltest.OriginKind{skilltest.OriginAction, skilltest.OriginReaction} {
		for _, passed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s passed %v", origin, passed), func(t *testing.T) {
				f := newChainHistoryFixture()
				ck := f.check(f.pcA, skilltest.DisplayAfterRoll, skilltest.Viewer{PlayerID: f.ownerA, GrantedAt: f.at}, skilltest.Viewer{PlayerID: f.ownerB, GrantedAt: f.at})
				ck.Hold = &skilltest.HoldContest{HolderID: uuid.New(), Viewers: []uuid.UUID{f.ownerB}}
				if !passed {
					ck.Difficulty.Value = ck.Outcome.Total + 3
				}
				attack := f.chainOf(f.actionID, f.pcA, skilltest.OriginAction)
				attack.Steps = []skilltest.Step{{Kind: skilltest.StepAttack}}
				f.chains = map[uuid.UUID]skilltest.Chain{f.actionID: attack}
				id, end := f.actionID, skilltest.StepAttack
				if origin == skilltest.OriginReaction {
					id, end = f.reactionID, skilltest.StepReaction
				}
				c := f.chainOf(id, f.pcA, origin, ck)
				c.Steps = append(c.Steps, skilltest.Step{Kind: end})
				f.chains[id] = c
				for name, reader := range map[string]uuid.UUID{"owner": f.ownerA, "sees the holder": f.ownerB, "master": f.masterUUID, "outsider": f.outsider} {
					res := f.get(t, reader)
					hides := !passed && (reader == f.ownerA || reader == f.outsider)
					hit, cr := res.Resolution.ActionResult, res.Resolution.CharacterResults[0]
					if res.Resolution.HitTotalHidden != (hides && origin == skilltest.OriginAction) || cr.ReactionTotalHidden != (hides && origin == skilltest.OriginReaction) {
						t.Errorf("%s: hit hidden %v, reaction hidden %v, want %v on the %s", name, res.Resolution.HitTotalHidden, cr.ReactionTotalHidden, hides, origin)
					}
					if len(hit.DiceRolled) != 2 || !hit.IsCritical || res.Action.Attack.Hit.Attempts.IsEmpty() {
						t.Errorf("%s: the dice and the critical must stay: %+v", name, hit)
					}
				}
			})
		}
	}
}
