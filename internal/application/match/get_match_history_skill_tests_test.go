package match_test

import (
	"context"
	"slices"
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

type fakeSkillTestLister struct{ batches []skilltest.Batch }

func (f *fakeSkillTestLister) ListForMatch(_ context.Context, _ uuid.UUID) ([]skilltest.Batch, error) {
	return f.batches, nil
}

func TestGetMatchHistorySkillTests(t *testing.T) {
	masterUUID, matchUUID := uuid.New(), uuid.New()
	ownerA, ownerB, outsider := uuid.New(), uuid.New(), uuid.New()
	pcA, pcB := uuid.New(), uuid.New()
	sceneUUID, roundUUID, turnUUID := uuid.New(), uuid.New(), uuid.New()
	turnActionID := uuid.New()
	base := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }

	rolled := func(pc uuid.UUID, cd, total int, viewers ...uuid.UUID) *skilltest.Check {
		c := &skilltest.Check{
			ID: uuid.New(), CharacterID: pc,
			Subject:    skilltest.Subject{Skill: enum.Stealth},
			Difficulty: skilltest.Difficulty{Value: cd},
			Producer:   skilltest.ProducerPlayer, State: skilltest.StateRolled,
			Outcome: &service.RollOutcome{Total: total, Dice: []int{4, 5}},
		}
		for _, v := range viewers {
			c.Viewers = append(c.Viewers, skilltest.Viewer{PlayerID: v, GrantedAt: at(1)})
		}
		return c
	}
	batch := func(mode skilltest.DisplayMode, sec int, turn *uuid.UUID, checks ...*skilltest.Check) skilltest.Batch {
		concluded := at(sec + 5)
		return skilltest.Batch{
			ID: uuid.New(), MatchID: matchUUID, MasterID: masterUUID, SceneID: sceneUUID, RoundID: roundUUID,
			TurnID: turn, Display: mode, Public: true, Checks: checks, CreatedAt: at(sec), ConcludedAt: &concluded,
		}
	}

	tree := func() []match.HistoryScene {
		return []match.HistoryScene{{
			UUID: sceneUUID, Category: "battle",
			Rounds: []match.HistoryRound{{
				UUID: roundUUID, Mode: "Race",
				Turns: []match.HistoryTurn{{
					UUID: turnUUID, FinishedAt: at(100),
					Action: *action.NewAction(uuid.New(), nil, uuid.Nil, nil,
						action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil, action.WithReconstructedID(turnActionID)),
					Reactions: []action.Action{},
				}},
			}},
		}}
	}
	newUC := func(l match.ISkillTestLister) *match.GetMatchHistoryUC {
		uc := match.NewGetMatchHistoryUC(
			&testutil.MockMatchRepo{
				GetMatchFn: func(_ context.Context, _ uuid.UUID) (*matchEntity.Match, error) {
					return &matchEntity.Match{UUID: matchUUID, MasterUUID: masterUUID, IsPublic: true}, nil
				},
				ListParticipantsByMatchUUIDFn: func(_ context.Context, _ uuid.UUID) ([]*matchEntity.Participant, error) {
					return []*matchEntity.Participant{
						{Sheet: csEntity.Summary{UUID: pcA, NickName: "A", PlayerUUID: &ownerA}},
						{Sheet: csEntity.Summary{UUID: pcB, NickName: "B", PlayerUUID: &ownerB}},
					}, nil
				},
			},
			&mockHistoryRoundRepo{fn: func(_ context.Context, _ uuid.UUID) ([]match.HistoryScene, error) {
				return tree(), nil
			}},
			&mockParticipationChecker{}, nil, nil, nil,
		)
		if l != nil {
			uc = uc.WithSkillTests(l)
		}
		return uc
	}
	get := func(t *testing.T, uc *match.GetMatchHistoryUC, reader uuid.UUID) match.HistoryRound {
		t.Helper()
		res, err := uc.Get(context.Background(), matchUUID, reader)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		return res.Scenes[0].Rounds[0]
	}
	roundBatches := func(ro match.HistoryRound) []match.HistorySkillTestBatch {
		var out []match.HistorySkillTestBatch
		for _, ev := range ro.Events {
			if ev.Kind == match.HistoryEventSkillTestBatch {
				if ev.SkillTestBatch == nil {
					t.Fatal("skillTestBatch event without its payload")
				}
				if !ev.At.Equal(ev.SkillTestBatch.Batch.CreatedAt) {
					t.Fatalf("event At = %v, want the batch createdAt", ev.At)
				}
				out = append(out, *ev.SkillTestBatch)
			}
		}
		return out
	}
	ids := func(list []match.HistorySkillTestBatch) []uuid.UUID {
		out := []uuid.UUID{}
		for _, b := range list {
			out = append(out, b.Batch.ID)
		}
		return out
	}
	assertIDs := func(t *testing.T, who string, got []match.HistorySkillTestBatch, want ...uuid.UUID) {
		t.Helper()
		if want == nil {
			want = []uuid.UUID{}
		}
		if g := ids(got); !slices.Equal(g, want) {
			t.Fatalf("%s: batches = %v, want %v", who, g, want)
		}
	}

	t.Run("master sees every test of the batch, secret included", func(t *testing.T) {
		pub := batch(skilltest.DisplayAfterRoll, 10, nil, rolled(pcA, 15, 18, ownerA), rolled(pcB, 12, 9, ownerB))
		secret := batch(skilltest.DisplaySecret, 20, nil, rolled(pcA, 30, 5))
		got := roundBatches(get(t, newUC(&fakeSkillTestLister{[]skilltest.Batch{pub, secret}}), masterUUID))
		assertIDs(t, "master", got, pub.ID, secret.ID)
		if !got[0].Master || len(got[0].Batch.Checks) != 2 || got[0].Views != nil {
			t.Fatalf("master view = %+v", got[0])
		}
	})

	t.Run("a private test shows its owner only that test", func(t *testing.T) {
		b := batch(skilltest.DisplayAfterRoll, 10, nil, rolled(pcA, 15, 18, ownerA), rolled(pcB, 12, 9, ownerB))
		uc := newUC(&fakeSkillTestLister{[]skilltest.Batch{b}})
		got := roundBatches(get(t, uc, ownerA))
		assertIDs(t, "owner A", got, b.ID)
		if got[0].Master || len(got[0].Views) != 1 || got[0].Views[0].CharacterID != pcA {
			t.Fatalf("owner A views = %+v", got[0].Views)
		}
		if v := got[0].Views[0]; v.Difficulty == nil || *v.Difficulty != 15 || v.Total == nil || *v.Total != 18 {
			t.Fatalf("owner A should see CD and total after roll: %+v", v)
		}
		if len(got[0].Batch.Checks) != 0 {
			t.Fatalf("a player's batch must not carry the full checks: %+v", got[0].Batch.Checks)
		}
	})

	t.Run("another player and an outsider do not see a test that is not theirs", func(t *testing.T) {
		b := batch(skilltest.DisplayAfterRoll, 10, nil, rolled(pcA, 15, 18, ownerA))
		uc := newUC(&fakeSkillTestLister{[]skilltest.Batch{b}})
		assertIDs(t, "owner B", roundBatches(get(t, uc, ownerB)))
		assertIDs(t, "outsider", roundBatches(get(t, uc, outsider)))
	})

	t.Run("a secret test is only the master's", func(t *testing.T) {
		b := batch(skilltest.DisplaySecret, 10, nil, rolled(pcA, 15, 18, ownerA))
		uc := newUC(&fakeSkillTestLister{[]skilltest.Batch{b}})
		assertIDs(t, "owner", roundBatches(get(t, uc, ownerA)))
	})

	t.Run("a public viewer sees the test of someone else", func(t *testing.T) {
		b := batch(skilltest.DisplayAfterRoll, 10, nil, rolled(pcA, 15, 18, ownerA, ownerB))
		got := roundBatches(get(t, newUC(&fakeSkillTestLister{[]skilltest.Batch{b}}), ownerB))
		assertIDs(t, "owner B", got, b.ID)
		if got[0].Views[0].SwapTo != nil {
			t.Fatalf("only the owner sees the swap: %+v", got[0].Views[0])
		}
	})

	t.Run("hidden mode never carries the difficulty or the margin", func(t *testing.T) {
		b := batch(skilltest.DisplayHidden, 10, nil, rolled(pcA, 15, 18, ownerA))
		got := roundBatches(get(t, newUC(&fakeSkillTestLister{[]skilltest.Batch{b}}), ownerA))
		v := got[0].Views[0]
		if v.Difficulty != nil || v.Margin != nil || v.Total == nil || v.Passed == nil || !*v.Passed {
			t.Fatalf("hidden view = %+v", v)
		}
	})

	t.Run("an open batch shows its current state", func(t *testing.T) {
		c := rolled(pcA, 15, 0, ownerA)
		c.State, c.Outcome = skilltest.StateAwaiting, nil
		b := batch(skilltest.DisplayExplicit, 10, nil, c)
		b.ConcludedAt = nil
		got := roundBatches(get(t, newUC(&fakeSkillTestLister{[]skilltest.Batch{b}}), ownerA))
		assertIDs(t, "owner", got, b.ID)
		if got[0].Batch.ConcludedAt != nil || got[0].Views[0].State != skilltest.StateAwaiting {
			t.Fatalf("open batch = %+v", got[0])
		}
	})

	t.Run("a batch opened with a recorded turn goes inside that turn", func(t *testing.T) {
		b := batch(skilltest.DisplayAfterRoll, 10, &turnUUID, rolled(pcA, 15, 18, ownerA))
		uc := newUC(&fakeSkillTestLister{[]skilltest.Batch{b}})
		ro := get(t, uc, masterUUID)
		assertIDs(t, "round events", roundBatches(ro))
		assertIDs(t, "turn", ro.Turns[0].SkillTestBatches, b.ID)
	})

	t.Run("a batch whose turn is not in the history falls to the round", func(t *testing.T) {
		lost := uuid.New()
		b := batch(skilltest.DisplayAfterRoll, 10, &lost, rolled(pcA, 15, 18, ownerA))
		ro := get(t, newUC(&fakeSkillTestLister{[]skilltest.Batch{b}}), masterUUID)
		assertIDs(t, "round events", roundBatches(ro), b.ID)
		assertIDs(t, "turn", ro.Turns[0].SkillTestBatches)
	})

	t.Run("a batch from a round that is not in the history is dropped", func(t *testing.T) {
		b := batch(skilltest.DisplayAfterRoll, 10, nil, rolled(pcA, 15, 18, ownerA))
		b.RoundID = uuid.New()
		ro := get(t, newUC(&fakeSkillTestLister{[]skilltest.Batch{b}}), masterUUID)
		assertIDs(t, "round events", roundBatches(ro))
	})

	t.Run("batches come ordered by createdAt among the other events", func(t *testing.T) {
		late := batch(skilltest.DisplayAfterRoll, 30, nil, rolled(pcA, 15, 18, ownerA))
		early := batch(skilltest.DisplayAfterRoll, 10, nil, rolled(pcA, 15, 18, ownerA))
		ro := get(t, newUC(&fakeSkillTestLister{[]skilltest.Batch{late, early}}), masterUUID)
		assertIDs(t, "master", roundBatches(ro), early.ID, late.ID)
	})

	t.Run("without a lister nothing is stitched and the lists are never nil", func(t *testing.T) {
		ro := get(t, newUC(nil), masterUUID)
		if ro.Turns[0].SkillTestBatches == nil {
			t.Fatal("turn skillTestBatches must be an empty list, not nil")
		}
		assertIDs(t, "round events", roundBatches(ro))
	})
}
