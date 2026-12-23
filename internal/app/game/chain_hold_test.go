package game

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestHoldReadersAreFixedWhenTheContestHappens(t *testing.T) {
	r, _, owner, actor := liveMatchRoom(t)
	holder := uuid.New()
	newContest := func() *skilltest.Check {
		return &skilltest.Check{ID: uuid.New(), CharacterID: actor, Display: skilltest.DisplayAfterRoll, Hold: &skilltest.HoldContest{HolderID: holder}}
	}
	first := newContest()
	ch := &skilltest.Chain{Tests: []*skilltest.Check{first}}
	r.grantChainViewersLocked(ch, time.Now())
	if len(first.Viewers) != 1 || len(first.Hold.Viewers) != 0 {
		t.Fatalf("holder without a piece on the board should be unseen: %+v", first)
	}
	// Sem tabuleiro, o jogador passa a perceber quem segura.
	clear(r.pieces)
	clear(r.walls)
	second := newContest()
	ch.Tests = append(ch.Tests, second)
	r.grantChainViewersLocked(ch, time.Now())
	if len(first.Hold.Viewers) != 0 || !slices.Equal(second.Hold.Viewers, []uuid.UUID{owner}) {
		t.Fatalf("expected only new opposition to be visible, got %v and %v", first.Hold.Viewers, second.Hold.Viewers)
	}
}

func TestHoldRemovalReadersAreIndependentOfChainReaders(t *testing.T) {
	r, _, owner, actor := liveMatchRoom(t)
	holder := uuid.New()
	removed := statuseffect.Write{
		Delete: true, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved},
		Effect: statuseffect.Effect{CharacterID: actor, Kind: statuseffect.KindRestrained, Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder}},
	}
	r.grantHoldRemovalViewersLocked(removed)
	if v := removed.Event.HolderViewers; v == nil || len(v) != 0 {
		t.Fatalf("expected no witnesses, got %#v", v)
	}
	clear(r.pieces)
	clear(r.walls)
	removed.Event = &statuseffect.Event{Change: statuseffect.ChangeRemoved}
	r.grantHoldRemovalViewersLocked(removed)
	if !slices.Equal(removed.Event.HolderViewers, []uuid.UUID{owner}) {
		t.Fatalf("expected player to see holder, got %v", removed.Event.HolderViewers)
	}
}
