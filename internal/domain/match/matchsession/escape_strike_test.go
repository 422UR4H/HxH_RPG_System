package matchsession_test

import (
	"fmt"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestEscapeThenChargedStrikeAcrossMargins(t *testing.T) {
	for _, margin := range []int{-11, -10, -9, -1, 0, 1, 9, 10, 11} {
		for points := 1; points <= 10; points++ {
			for _, face := range []int{2, 5, 9} {
				t.Run(fmt.Sprintf("margin=%d/points=%d/face=%d", margin, points, face), func(t *testing.T) {
					checkEscapeThenStrike(t, margin, points, face)
				})
			}
		}
	}
}

func checkEscapeThenStrike(t *testing.T, margin, points, face int) {
	t.Helper()
	f := newChainFixture(t)
	link := heldLink(f)
	f.src.face = face
	a := attackOn(f.chars[0], f.chars[2])
	a.Attack.Weapon = nil
	err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{
		Tests:        f.subjects(enum.Force, enum.Charge),
		Against:      []uuid.UUID{link.ID, uuid.Nil},
		ChargePoints: []*int{nil, &points},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := f.s.Chain(a.GetID())
	// O dono do vínculo resiste com dois noves na abertura.
	totalTo(t, f, c.Tests[0], 18+margin)
	f.src.face = 9
	tn := mustOpen(t, f.s)
	ck := c.Tests[1]
	broken := margin <= -10
	lack := max(0, 10+points-2*face-margin)
	bonus := max(0, points-lack)
	strike := tn.ActionRef().Chain
	if strike.Skipped != broken || (ck.State == skilltest.StateSkipped) != broken ||
		(!broken && (strike.Bonus != -lack || strike.ChargeBonus != bonus || ck.StrikeSpeed != tn.ActionRef().Speed.Result+bonus)) {
		t.Fatalf("%d %d %d %+v %+v", margin, points, face, strike, ck)
	}
	_, held := effectByID(f.s, f.chars[1], link.ID)
	if held != (margin <= 0) {
		t.Fatal("wrong restraint")
	}
	guard := false
	for _, ef := range f.s.StatusEffectsOf(f.chars[0]) {
		guard = guard || ef.Kind == statuseffect.KindOpenGuard
	}
	if guard != (broken || lack >= 10) {
		t.Fatal("wrong guard")
	}
	res := f.s.ResolveTurn(tn)
	rolls := f.src.rolls
	closed, err := f.s.CloseOpenTurn()
	if err != nil || len(closed.ClosedResolution.DiceShort) > 0 || rolls != f.src.rolls ||
		res.ActionResult.Total != closed.ClosedResolution.ActionResult.Total || tn.ActionRef().Chain != strike {
		t.Fatalf("unstable close %d %d %d %v", margin, points, face, err)
	}
}
