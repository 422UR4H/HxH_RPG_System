package matchsession_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
)

func TestMapChangeKeepsRaceAndPendingActions(t *testing.T) {
	s := raceSingle(t)
	sc, rd, act := s.GetActiveScene(), s.GetActiveRound(), s.PendingActions()[0]
	rd.MarkCounted()
	p, err := s.PlanMapChange(matchsession.MapChange{}, realT0)
	if err != nil {
		t.Fatal(err)
	}
	s.ApplyMapChange(p)
	if s.GetActiveScene() != sc || s.GetActiveRound() != rd || rd.GetMode() != enum.Race || p.OldScene != nil || p.OldRound != nil || s.PendingActions()[0].GetID() != act.GetID() || !s.Clock().Now(realT0).Equal(storyStart) {
		t.Fatal("simple switch reset round, clock, queue or scene")
	}
}

func TestMapChangePreparesThenApplies(t *testing.T) {
	battle := enum.Battle
	final := " encerrada "
	after := storyStart.Add(25 * time.Hour)
	for _, tc := range []struct {
		name     string
		category *enum.SceneCategory
		at       *time.Time
		want     time.Duration
	}{
		{"plain", nil, nil, 12 * time.Second},
		{"advance", nil, &after, 25 * time.Hour},
		{"scene", &battle, nil, 13 * time.Second},
		{"both", &battle, &after, 25 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Free)
			s := r.s
			r.grant(t, r.x, repelBonus(r.y, 7))
			a := r.enqueue(t, r.px, attackOn(r.x, r.y))
			sc, rd := s.GetActiveScene(), s.GetActiveRound()
			rd.MarkCounted()
			if err := s.Clock().Play(realT0); err != nil {
				t.Fatal(err)
			}
			change := matchsession.MapChange{Category: tc.category, SceneClose: matchsession.SceneClose{StoryAt: tc.at}}
			if tc.category != nil {
				change.BriefInitialDescription = "nova"
				change.BriefFinalDescription = &final
			}
			now := realT0.Add(12 * time.Second)
			p, err := s.PlanMapChange(change, now)
			if err != nil {
				t.Fatal(err)
			}
			if !s.Clock().Running() || sc.GetFinishedAt() != nil || rd.GetFinishedAt() != nil || s.GetActiveScene() != sc || s.GetActiveRound() != rd || a.Speed.Result != freeSpeed+7 || !r.holdsOwnAct(t, r.x) {
				t.Fatal("preparing the transaction mutated the session")
			}
			if p.Pause == nil || p.Pause.Elapsed != 12*time.Second || p.Pause.Reason != clock.PauseMap || !p.Pause.To.Equal(storyStart.Add(12*time.Second)) || p.Clock.Running || !p.Clock.StoryAt.Equal(storyStart.Add(tc.want)) {
				t.Fatalf("pause %v clock %+v", p.Pause, p.Clock)
			}
			s.ApplyMapChange(p)
			if s.Clock().Running() || !s.Clock().Now(now.Add(time.Hour)).Equal(storyStart.Add(tc.want)) || len(s.PendingActions()) != 1 || s.PendingActions()[0].GetID() != a.GetID() {
				t.Fatal("wrong time or queue after applying plan")
			}
			if tc.category == nil {
				if s.GetActiveScene() != sc || s.GetActiveRound() != rd || a.Speed.Result != freeSpeed+7 || !r.holdsOwnAct(t, r.x) {
					t.Fatal("unrequested scene or modifier change")
				}
				return
			}
			if s.GetActiveScene() != p.Scene || s.GetActiveRound() != p.Round || p.Scene.GetCategory() != battle || p.Scene.BriefInitialDescription != "nova" || p.Round.GetMode() != enum.Free || !p.Scene.GetStoryStartedAt().Equal(*p.Clock.StoryAt) || p.Clock.LimitReason != clock.LimitScene {
				t.Fatal("new scene and round differ from the transaction")
			}
			if p.OldScene.GetID() != sc.GetID() || p.OldRound.GetID() != rd.GetID() || p.OldRound.IsDrained() || !p.OldRound.GetFinishedAt().Equal(now) || !p.OldScene.GetStoryFinishedAt().Equal(*p.Clock.StoryAt) || *p.OldScene.BriefFinalDescription != "encerrada" || a.Speed.Result != freeSpeed || r.holdsOwnAct(t, r.x) {
				t.Fatal("incorrect scene close")
			}
		})
	}
}

func TestMapChangeGuards(t *testing.T) {
	s := raceSingle(t)
	cat := enum.Roleplay
	scene := matchsession.MapChange{Category: &cat}
	long := storyStart.Add(49 * time.Hour)
	skip := matchsession.MapChange{SceneClose: matchsession.SceneClose{StoryAt: &long}}
	reject := func(c matchsession.MapChange, want error) {
		t.Helper()
		if p, err := s.PlanMapChange(c, realT0); p != nil || !errors.Is(err, want) {
			t.Fatalf("plan = %+v, err %v want %v", p, err, want)
		}
	}
	reject(scene, matchsession.ErrMapChangeRace)
	reject(skip, matchsession.ErrMapChangeRace)
	mustOpenNext(t, s)
	reject(matchsession.MapChange{}, matchsession.ErrRoundHasOpenTurn)
	s = raceSingle(t)
	s.GetActiveRound().SetMode(enum.Free)
	s.SetClock(clock.NewUnset())
	if p, err := s.PlanMapChange(matchsession.MapChange{}, realT0); err != nil || p.Clock.StoryAt != nil {
		t.Fatalf("unset clock: %+v %v", p, err)
	}
	reject(scene, clock.ErrNotSet)
	reject(skip, clock.ErrNotSet)
	s.SetClock(clock.NewAt(storyStart))
	if err := s.Clock().Play(realT0.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	reject(matchsession.MapChange{SceneClose: matchsession.SceneClose{StoryAt: &storyStart}}, clock.ErrBelowLimit)
	reject(skip, clock.ErrLongSkipUnconfirmed)
	over := strings.Repeat("a", 256)
	scene.BriefFinalDescription = &over
	reject(scene, matchsession.ErrBriefFinalTooLong)
	skip.ConfirmLongSkip = true
	p, err := s.PlanMapChange(skip, realT0)
	if err != nil || !p.Clock.StoryAt.Equal(long) || !s.Clock().Running() {
		t.Fatalf("confirmed jump: %+v %v", p, err)
	}
	if _, err := s.EndMatchAt(long, true, realT0); err != nil {
		t.Fatal(err)
	}
	reject(matchsession.MapChange{}, matchsession.ErrMatchEnded)
}
