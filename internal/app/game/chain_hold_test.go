package game

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// conceal põe charID Escondido para todo jogador.
func conceal(r *Room, charID uuid.UUID) {
	r.session.ReplaceStatusEffects(charID, []statuseffect.Effect{{ID: uuid.New(), CharacterID: charID, Kind: statuseffect.KindHidden}})
}

// Só o Escondido esconde quem segura, como no status: a névoa não conta (a sala tem tabuleiro, e
// quem segura não tem peça nele).
func TestHoldReadersAreFixedWhenTheContestHappens(t *testing.T) {
	r, _, owner, actor := liveMatchRoom(t)
	holder := uuid.New()
	if r.seesCharacterLocked(owner, holder) {
		t.Fatal("setup: the player must not see the holder on the board")
	}
	newContest := func() *skilltest.Check {
		return &skilltest.Check{ID: uuid.New(), CharacterID: actor, Display: skilltest.DisplayAfterRoll, Hold: &skilltest.HoldContest{
			HolderID: holder, Restraint: &statuseffect.Effect{CharacterID: actor, Kind: statuseffect.KindRestrained},
		}}
	}
	first := newContest()
	ch := &skilltest.Chain{Tests: []*skilltest.Check{first}}
	r.grantChainViewersLocked(ch, time.Now())
	if len(first.Viewers) != 1 || !slices.Equal(first.Hold.Viewers, []uuid.UUID{owner}) {
		t.Fatalf("a holder in the fog is still known: %+v", first.Hold)
	}
	conceal(r, holder)
	second := newContest()
	ch.Tests = append(ch.Tests, second)
	r.grantChainViewersLocked(ch, time.Now())
	if len(second.Viewers) != 1 || len(second.Hold.Viewers) != 0 || !slices.Equal(first.Hold.Viewers, []uuid.UUID{owner}) {
		t.Fatalf("only the new contest loses the concealed holder, got %v and %v", first.Hold.Viewers, second.Hold.Viewers)
	}
}

// O Preso que o mestre mostra só a alguns não aparece pela disputa: quem não está na lista não
// sabe que ele existe, mesmo enxergando quem segura.
func TestHoldReadersMustBeOnTheRestraintsAudience(t *testing.T) {
	r, _, owner, actor := liveMatchRoom(t)
	clear(r.pieces)
	clear(r.walls)
	for _, tc := range []struct {
		name     string
		audience *statuseffect.Audience
		want     []uuid.UUID
	}{
		{"listed", &statuseffect.Audience{Players: []uuid.UUID{owner}}, []uuid.UUID{owner}},
		{"not listed", &statuseffect.Audience{Players: []uuid.UUID{uuid.New()}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ck := &skilltest.Check{ID: uuid.New(), CharacterID: actor, Display: skilltest.DisplayAfterRoll, Hold: &skilltest.HoldContest{
				HolderID:  uuid.New(),
				Restraint: &statuseffect.Effect{CharacterID: actor, Kind: statuseffect.KindRestrained, Audience: tc.audience},
			}}
			r.grantChainViewersLocked(&skilltest.Chain{Tests: []*skilltest.Check{ck}}, time.Now())
			if len(ck.Viewers) != 1 || !slices.Equal(ck.Hold.Viewers, tc.want) {
				t.Errorf("hold readers = %v, want %v", ck.Hold.Viewers, tc.want)
			}
		})
	}
}

func TestHoldRemovalReadersAreIndependentOfChainReaders(t *testing.T) {
	r, _, owner, actor := liveMatchRoom(t)
	holder := uuid.New()
	removed := statuseffect.Write{
		Delete: true, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved},
		Effect: statuseffect.Effect{CharacterID: actor, Kind: statuseffect.KindRestrained, Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder}},
	}
	r.stampStatusEventsLocked([]statuseffect.Write{removed}, statusInstant{at: time.Now()})
	if !slices.Equal(removed.Event.HolderViewers, []uuid.UUID{owner}) {
		t.Fatalf("a holder in the fog is still known, got %v", removed.Event.HolderViewers)
	}
	conceal(r, holder)
	removed.Event = &statuseffect.Event{Change: statuseffect.ChangeRemoved}
	r.stampStatusEventsLocked([]statuseffect.Write{removed}, statusInstant{at: time.Now()})
	if v := removed.Event.HolderViewers; v == nil || len(v) != 0 {
		t.Fatalf("expected no reader for a concealed holder, got %#v", v)
	}
}
