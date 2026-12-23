package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

func TestHoldTieBelongsToItsOwnTurnEvenAfterTestRemoval(t *testing.T) {
	f := newChainFixture(t)
	raceWithCredit(t, f)
	e := heldLink(f)
	_, first := f.enqueueAgainst(t, e.ID)
	_, second := f.enqueueAgainst(t, e.ID)
	totalTo(t, f, first, 9)
	totalTo(t, f, second, 10)
	mustOpenNext(t, f.s)
	tr := mustOpenNext(t, f.s)
	if _, _, _, err := f.s.RemoveChainTest(second.ID); err != nil {
		t.Fatal(err)
	}
	if len(tr.Closed.TiedHolds()) != 0 {
		t.Fatal("previous turn would persist a future tie")
	}
	want := turn.HoldTie{EffectID: e.ID, HolderID: *e.Params.HolderID}
	if ties := tr.Opened.TiedHolds(); len(ties) != 1 || ties[0] != want {
		t.Fatalf("lost tie after removal: %v", ties)
	}
}

func TestRecoveredTieLastsUntilTheRoundEnds(t *testing.T) {
	s := newDuelRig(t, enum.Race).s
	tie := turn.HoldTie{EffectID: uuid.New(), HolderID: uuid.New()}
	s.LoadTiedHolds([]turn.HoldTie{tie})
	p, err := s.PlanMapChange(matchsession.MapChange{}, realT0)
	if err != nil {
		t.Fatal(err)
	}
	s.ApplyMapChange(p)
	if !s.HoldTied(tie.EffectID, tie.HolderID) {
		t.Fatal("a map change inside the round lost the tie")
	}
	// A cena nova começa outro round.
	if _, _, _, err := s.ChangeScene(enum.Battle, "nova", matchsession.SceneClose{}); err != nil {
		t.Fatal(err)
	}
	setMode(t, s, enum.Race)
	if s.HoldTied(tie.EffectID, tie.HolderID) {
		t.Fatal("the tie outlived its round")
	}
}
