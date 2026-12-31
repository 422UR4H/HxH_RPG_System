package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestWaitingMoveFeintLooksLikeMovementUntilSettlement(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 4})
	a := fakeAttack(r.x, r.y)
	a.Attack, a.Move = nil, dashBy(r.x).Move
	r.enqueue(t, r.px, a)
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		r.s.GetActiveRound().FreezePrice(bar, 12)
	}
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	check := func(pid uuid.UUID, act, move float64) {
		t.Helper()
		row := charView(t, r.s.PlayerBarsView(pid, nil), r.x)
		if row.Action.Carry != act || row.Move.Carry != move {
			t.Errorf("carry %v/%v, want %v/%v", row.Action.Carry, row.Move.Carry, act, move)
		}
	}
	check(r.pz, 12, 8)
	check(r.py, 12, 8)
	check(r.px, 8, 11)
	mustOpen(t, r.s)
	check(r.pz, 12, 8)
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	check(r.pz, 8, 12)
}

func TestSettlingOneFeintKeepsAnotherMasked(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	move := func(actor, owner uuid.UUID, face int) *action.Action {
		r.s.SetRollSource(fixedSource{face: face})
		a := fakeAttack(actor, r.z)
		a.Attack, a.Move = nil, dashBy(actor).Move
		return r.enqueue(t, owner, a)
	}
	x := move(r.x, r.px, 6)
	y := move(r.y, r.py, 7)
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		r.s.GetActiveRound().FreezePrice(bar, 16)
	}
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	r.s.SetRollSource(fixedSource{face: 9})
	z := attackOn(r.z)
	z.Move = dashBy(r.z).Move
	r.enqueue(t, r.pz, z)
	if _, err := r.s.PullAction(z.GetID()); err != nil {
		t.Fatal(err)
	}
	check := func(pid uuid.UUID, act, move int) {
		t.Helper()
		prices := r.s.PlayerBarsView(pid, nil).Prices
		if prices[action.BarAction] != act || prices[action.BarMove] != move {
			t.Errorf("prices %v, want %d/%d", prices, act, move)
		}
	}
	check(r.pz, 18, 12)
	check(r.px, 12, 14)
	check(r.py, 14, 12)
	// A edição posterior não altera o preço congelado por Z.
	if _, err := r.s.ApplyMasterAction(conditionOn(y.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 1}), r.py); err != nil {
		t.Fatal(err)
	}
	check(r.pz, 18, 12)
	if _, err := r.s.PullAction(x.GetID()); err != nil {
		t.Fatal(err)
	}
	check(r.pz, 18, 12)
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	check(r.pz, 12, 14)
	view := r.s.PlayerBarsView(r.pz, nil)
	xRow, yRow := charView(t, view, r.x), charView(t, view, r.y)
	if xRow.Action.Carry != 12 || xRow.Move.Carry != 16 || yRow.Action.Carry != 16 || yRow.Move.Carry != 14 {
		t.Errorf("only the settled carry should change: X %+v Y %+v", xRow, yRow)
	}
	if _, err := r.s.PullAction(y.GetID()); err != nil {
		t.Fatal(err)
	}
	check(r.pz, 12, 14)
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	check(r.pz, 12, 18)
}

func TestWaitingFeintAfterSeveralRoundsWithDifferentPrices(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 3})
	a := fakeAttack(r.x, r.y)
	a.Attack, a.Move = nil, dashBy(r.x).Move
	r.enqueue(t, r.px, a)
	for i := 1; i <= 4; i++ {
		r.s.SetRollSource(fixedSource{face: 10})
		y := attackOn(r.y)
		y.Move = dashBy(r.y).Move
		r.enqueue(t, r.py, y)
		closeRoundWhenNoActionCanPay(t, r.s)
		row := charView(t, r.s.PlayerBarsView(r.pz, nil), r.x)
		if row.Action.Carry != 40 || row.Move.Carry != float64(6*i) {
			t.Fatalf("wait %d carry %v/%v", i, row.Action.Carry, row.Move.Carry)
		}
	}
	mustOpen(t, r.s)
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	row := charView(t, r.s.PlayerBarsView(r.pz, nil), r.x)
	if row.Action.Carry != 24 || row.Move.Carry != 40 {
		t.Fatalf("settled carry %v/%v", row.Action.Carry, row.Move.Carry)
	}
}

// Só a imitação usa movimento nesta mesa. Para quem não percebeu,
// o preço dessa barra existe e o teto da outra também é diferente.
func TestWaitingFeintPricesAlsoApplyToTheOtherRows(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.status(t, r.x).BarFor(action.BarAction).Balance = -20
	r.s.SetRollSource(fixedSource{face: 4})
	a := fakeAttack(r.x, r.y)
	a.Attack, a.Move = nil, dashBy(r.x).Move
	r.enqueue(t, r.px, a)
	r.s.SetRollSource(fixedSource{face: 6})
	r.enqueue(t, r.py, bareAction(r.y))
	mustOpen(t, r.s)
	before := r.s.PlayerBarsView(r.pz, nil)
	if before.Prices[action.BarAction] != 12 || before.Prices[action.BarMove] != 8 || charView(t, before, r.y).Action.Balance != 0 {
		t.Fatalf("wrong imitated price on Y: %+v", before)
	}
	closeRoundWhenNoActionCanPay(t, r.s)
	for _, pid := range []uuid.UUID{r.py, r.pz} {
		after := r.s.PlayerBarsView(pid, nil)
		y := charView(t, after, r.y)
		if y.Action.Carry != 0 || y.Move.Carry != 8 {
			t.Fatalf("Y should settle at the visible prices: %+v", y)
		}
	}
	if _, err := r.s.PullAction(a.GetID()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	y := charView(t, r.s.PlayerBarsView(r.pz, nil), r.y)
	if y.Action.Carry != 4 || y.Move.Carry != 0 {
		t.Fatalf("Y should return to true prices after settlement: %+v", y)
	}
}

func TestWaitingFeintRestoredByStatusCanStillBeRevealed(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 6})
	x := fakeAttack(r.x, r.y)
	x.Attack, x.Move = nil, dashBy(r.x).Move
	r.enqueue(t, r.px, x)
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		r.s.GetActiveRound().FreezePrice(bar, 16)
	}
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	r.s.SetRollSource(fixedSource{face: 9})
	y := attackOn(r.y)
	y.Move = dashBy(r.y).Move
	r.enqueue(t, r.py, y)
	if _, err := r.s.PullAction(y.GetID()); err != nil {
		t.Fatal(err)
	}
	check := func(p, m int, act, move float64) {
		t.Helper()
		view := r.s.PlayerBarsView(r.pz, nil)
		row := charView(t, view, r.x)
		if view.Prices[action.BarAction] != p || view.Prices[action.BarMove] != m || row.Action.Carry != act || row.Move.Carry != move {
			t.Errorf("prices %v, X %v/%v, want %d/%d and %v/%v", view.Prices, row.Action.Carry, row.Move.Carry, p, m, act, move)
		}
	}
	check(18, 12, 16, 12)
	setEffects(r.s, r.x, kindOnly(r.x, statuseffect.KindStunned))
	drops := r.s.DropRefusedByStatus(r.x)
	check(18, 12, 16, 12)
	setEffects(r.s, r.x)
	if restored, refused := r.s.RestoreCancelledByStatus(drops); len(restored) != 1 || restored[0].GetID() != x.GetID() {
		t.Fatalf("restored %v, refused %v", restored, refused)
	}
	check(18, 12, 16, 12)
	if _, err := r.s.PullAction(x.GetID()); err != nil {
		t.Fatal(err)
	}
	check(18, 12, 16, 12)
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	check(12, 18, 12, 16)
}
