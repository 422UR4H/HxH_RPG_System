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

func TestMapChangeClearsRecoveredTieOnlyOnNewRound(t *testing.T) {
	s := newDuelRig(t, enum.Free).s
	tie := turn.HoldTie{EffectID: uuid.New(), HolderID: uuid.New()}
	s.LoadTiedHolds([]turn.HoldTie{tie})
	battle := enum.Battle
	for _, change := range []matchsession.MapChange{{}, {Category: &battle, BriefInitialDescription: "nova"}} {
		p, err := s.PlanMapChange(change, realT0)
		if err != nil {
			t.Fatal(err)
		}
		if !s.HoldTied(tie.EffectID, tie.HolderID) {
			t.Fatal("lost tie while planning")
		}
		s.ApplyMapChange(p)
		if s.HoldTied(tie.EffectID, tie.HolderID) != (change.Category == nil) {
			t.Fatal("tie must last exactly one round")
		}
	}
}
