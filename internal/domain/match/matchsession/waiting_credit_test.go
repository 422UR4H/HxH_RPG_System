package matchsession_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Dois outros declarantes mantêm o mesmo preço sem interferir na espera de X.
// O mais rápido fixa o piso acima da velocidade de X mesmo depois do primeiro round.
func (r *duelRig) priceRound(t *testing.T, price, fastest int) {
	t.Helper()
	for _, in := range []struct {
		id, owner uuid.UUID
		speed     int
	}{{r.y, r.py, price}, {r.z, r.pz, fastest}} {
		a := r.enqueue(t, in.owner, bareAction(in.id))
		if delta := in.speed - a.Speed.Result; delta != 0 {
			edit := conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: delta})
			if _, err := r.s.ApplyMasterAction(edit, r.py); err != nil {
				t.Fatal(err)
			}
		}
		if a.Speed.Result != in.speed {
			t.Fatalf("speed %d, want %d", a.Speed.Result, in.speed)
		}
	}
	if got := r.s.BarsView(true).Provisional[action.BarAction]; got != price {
		t.Fatalf("price %d, want %d", got, price)
	}
}

func TestPendingDuelSpeedIsCreditedOnlyOnce(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		modifier, base, price, fastest int
		amounts                        []int
	}{
		{"parry", -14, 10, 12, 41, []int{-4, 6, 16}},
		{"repel", 3, 2, 20, 21, []int{5, 7, 9, 11, 13, 15, 17, 19, 21}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			if tc.modifier > 0 {
				r.grant(t, r.x, repelBonus(r.y, tc.modifier))
			} else {
				r.grant(t, r.x, parryPenalty(-tc.modifier))
			}
			r.grant(t, r.x, dodgeReserve(r.y, 4))
			r.s.SetRollSource(fixedSource{face: 5})
			a := r.enqueue(t, r.px, attackOn(r.x, r.y))
			// Duas faces 1 dão falha crítica. A condição deixa a base em 2 sem mudar os dados.
			if tc.base != 10 {
				edit := conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: tc.base - 10})
				if _, err := r.s.ApplyMasterAction(edit, r.py); err != nil {
					t.Fatal(err)
				}
			}
			dice := slices.Clone(a.Speed.Attempts.Primary)
			for i, want := range tc.amounts {
				r.priceRound(t, tc.price, tc.fastest)
				speed := tc.base
				if i == 0 {
					speed += tc.modifier
				}
				if a.Speed.Result != speed || !slices.Equal(a.Speed.Attempts.Primary, dice) {
					t.Fatalf("round %d speed %d, want %d with original dice %v", i+1, a.Speed.Result, speed, dice)
				}
				final := i == len(tc.amounts)-1
				preview := r.s.BarsView(true)
				index := slices.IndexFunc(preview.Order, func(slot service.OrderSlot) bool { return slot.ActorID == r.x })
				if (index >= 0) != final || final && preview.Order[index].Key != float64(want) {
					t.Fatalf("round %d: projection %v, should open %t", i+1, preview.Order, final)
				}
				closeRoundWhenNoActionCanPay(t, r.s)
				if final {
					want -= tc.price
				}
				if carry, _ := r.s.BarState(r.x, action.BarAction); carry != float64(want) || r.s.IsQueued(a.GetID()) == final {
					t.Fatalf("round %d: carry %v, want %d, queued %v", i+1, carry, want, r.s.IsQueued(a.GetID()))
				}
				if !final && !r.holdsOwnAct(t, r.x) {
					t.Fatal("waiting spent the dodge reserve")
				}
			}
		})
	}
}

func TestPersistentSlowdownDoesNotCreateDebt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		penalty int
		idle    bool
	}{
		{"zero", 10, false}, {"minus two", 12, false}, {"minus four", 14, false}, {"idle passive minus four", 15, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.s.SetRollSource(fixedSource{face: 5})
			weak := effectOf(r.x, statuseffect.KindWeakened, statuseffect.Params{Penalty: tc.penalty})
			weak.Aptitude = statuseffect.AptitudePhysical
			var a *action.Action
			if !tc.idle {
				a = r.enqueue(t, r.px, bareAction(r.x))
			}
			changeStatus(r.s, r.x, weak)
			for i := 1; i <= 30; i++ {
				r.priceRound(t, 12, 41)
				closeRoundWhenNoActionCanPay(t, r.s)
				if a != nil && (!r.s.IsQueued(a.GetID()) || a.Speed.Result != 10-tc.penalty) {
					t.Fatalf("round %d lost queued speed %d", i, 10-tc.penalty)
				}
				if carry, _ := r.s.BarState(r.x, action.BarAction); carry != 0 {
					t.Fatalf("round %d: carry %v, want 0", i, carry)
				}
			}
			changeStatus(r.s, r.x)
			want := 11
			if a != nil {
				want = 10
				if a.Speed.Result != 10 || !slices.Equal(a.Speed.Attempts.Primary, []int{5, 5}) {
					t.Fatalf("queued roll after recovery: %+v", a.Speed)
				}
			}
			r.priceRound(t, 12, 41)
			closeRoundWhenNoActionCanPay(t, r.s)
			if carry, _ := r.s.BarState(r.x, action.BarAction); carry != float64(want) {
				t.Fatalf("after recovery: carry %v, want %d", carry, want)
			}
		})
	}
}

func TestIdleCarryHidesPassiveSpeedAcrossRoundsOnBothBars(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	bars := []action.Bar{action.BarAction, action.BarMove}
	for _, bar := range bars {
		r.status(t, r.x).BarFor(bar).Balance = -17.5
	}
	for i, tc := range []struct{ actual, public float64 }{
		{-6.5, -5.5}, {4.5, 6.5}, {12, 12},
	} {
		for _, bar := range bars {
			r.s.GetActiveRound().FreezePrice(bar, 12)
		}
		if _, _, err := r.s.CloseRoundWithCharge(); err != nil {
			t.Fatal(err)
		}
		for _, bar := range bars {
			actual, _ := r.s.BarState(r.x, bar)
			public, _ := r.s.PublicBarState(r.x, bar)
			if actual != tc.actual || public != tc.public {
				t.Errorf("round %d bar %v: actual %v, public %v, want %+v", i+1, bar, actual, public, tc)
			}
		}
	}
}

// A conta de um round público não pode revelar a passiva do round anterior.
func TestPublicCarryKeepsPriorIdleCreditPrivate(t *testing.T) {
	for _, next := range []string{"acts", "scene after acting", "waits in queue"} {
		t.Run(next, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.s.SetRollSource(fixedSource{face: 6})
			r.enqueue(t, r.py, bareAction(r.y))
			closeRoundWhenNoActionCanPay(t, r.s)
			actual, _ := r.s.BarState(r.x, action.BarAction)
			public, _ := r.s.PublicBarState(r.x, action.BarAction)
			if actual != 11 || public != 12 {
				t.Fatalf("idle: actual %v public %v", actual, public)
			}
			if next == "waits in queue" {
				// Preço 20 e uma pendente de velocidade 6 deixam X esperando.
				r.priceRound(t, 20, 25)
				mustOpenNext(t, r.s)
				r.s.SetRollSource(fixedSource{face: 3})
			}
			r.enqueue(t, r.px, bareAction(r.x))
			if next == "scene after acting" {
				mustOpenNext(t, r.s)
				if _, err := r.s.CloseOpenTurn(); err != nil {
					t.Fatal(err)
				}
				if _, _, _, err := r.s.ChangeScene(enum.Roleplay, "", matchsession.SceneClose{}); err != nil {
					t.Fatal(err)
				}
			} else {
				closeRoundWhenNoActionCanPay(t, r.s)
			}
			want := 11.0
			if next == "waits in queue" {
				want += 6
			}
			actual, _ = r.s.BarState(r.x, action.BarAction)
			public, _ = r.s.PublicBarState(r.x, action.BarAction)
			if actual != want || public != want+1 {
				t.Fatalf("next: actual %v public %v, want %v and %v", actual, public, want, want+1)
			}
		})
	}
}

func TestPersistentSlowdownAndParryChargeOnlyTheParry(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 5})
	weak := effectOf(r.x, statuseffect.KindWeakened, statuseffect.Params{Penalty: 14})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(r.s, r.x, weak)
	r.grant(t, r.x, parryPenalty(14))
	a := r.enqueue(t, r.px, attackOn(r.x, r.y))
	for i, wantSpeed := range []int{-18, -4, -4, 10} {
		if i == 3 {
			changeStatus(r.s, r.x)
		}
		if got := a.Speed.Result; got != wantSpeed {
			t.Fatalf("round %d: speed %d, want %d", i+1, got, wantSpeed)
		}
		r.priceRound(t, 12, 41)
		closeRoundWhenNoActionCanPay(t, r.s)
		want := -14.0
		if i == 3 {
			want += 10
		}
		if got, _ := r.s.BarState(r.x, action.BarAction); got != want {
			t.Fatalf("round %d: carry %v, want %v", i+1, got, want)
		}
	}
}

// A redução persistente fica na ordem. Na barra, o crédito anterior paga sozinho.
func TestStoredCreditPaysThroughPersistentSlowdown(t *testing.T) {
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		for _, test := range []string{"banked", "next debtor", "all stalled"} {
			t.Run(string(bar)+"/"+test, func(t *testing.T) {
				r := newDuelRig(t, enum.Race)
				declare := bareAction
				if bar == action.BarMove {
					declare = dashBy
				}
				r.s.SetRollSource(fixedSource{face: 5})
				weak := effectOf(r.x, statuseffect.KindWeakened, statuseffect.Params{Penalty: 14})
				weak.Aptitude = statuseffect.AptitudePhysical
				changeStatus(r.s, r.x, weak)
				a := r.enqueue(t, r.px, declare(r.x))
				if a.SpeedOn(bar) != -4 {
					t.Fatalf("raw speed %d", a.SpeedOn(bar))
				}
				if test == "banked" {
					r.status(t, r.x).BarFor(bar).Balance = 12
				}
				if test != "all stalled" {
					r.s.SetRollSource(fixedSource{face: 6})
					r.enqueue(t, r.py, declare(r.y))
					if test == "next debtor" {
						r.status(t, r.y).BarFor(bar).Balance = -40
					}
				}
				preview := r.s.BarsView(true)
				if test == "all stalled" {
					tr, err := r.s.OpenNextAction()
					if err != nil || !tr.NoActionCanPay || tr.Opened != nil || len(preview.Order) != 0 ||
						!r.s.IsQueued(a.GetID()) || len(r.s.RoundPrices()) != 0 {
						t.Fatalf("no automatic opener: %v, %v, %v", preview.Order, tr, err)
					}
					return
				}
				if len(preview.Order) == 0 || preview.Order[0].ActorID != r.y {
					t.Fatalf("expected Y before X: %v", preview.Order)
				}
				if test == "banked" {
					if len(preview.Order) != 2 || preview.Order[1].ActorID != r.x || preview.Order[1].Key != 8 {
						t.Fatalf("expected X at 12 - 4: %v", preview.Order)
					}
					for _, row := range preview.Characters {
						if row.CharacterID != r.x {
							continue
						}
						b := row.Action
						if bar == action.BarMove {
							b = row.Move
						}
						if b.Balance != 0 || !slices.Equal(b.Pending, []int{0}) {
							t.Fatalf("preview should spend exactly 12: %+v", b)
						}
					}
				}
				if turn := mustOpen(t, r.s); turn.ActionRef().GetActorID() != r.y {
					t.Fatal("the exception opened a stalled action")
				}
				closeRoundWhenNoActionCanPay(t, r.s)
				carry, _ := r.s.BarState(r.x, bar)
				if got := r.s.IsQueued(a.GetID()); got != (test == "next debtor") || carry != 0 {
					t.Fatalf("X pending %v, carry %v", got, carry)
				}
				if test == "next debtor" {
					if got, _ := r.s.BarState(r.y, bar); got != -40 {
						t.Fatalf("Y lost the debt: %v", got)
					}
				}
			})
		}
	}
}

func TestRawSpeedStillOrdersTheSecondAction(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.status(t, r.x).BarFor(action.BarAction).Balance = 24
	weak := effectOf(r.x, statuseffect.KindWeakened, statuseffect.Params{Penalty: 14})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(r.s, r.x, weak)
	r.s.SetRollSource(fixedSource{face: 5})
	a := r.enqueue(t, r.px, bareAction(r.x))
	r.s.GetActiveRound().FreezePrice(action.BarAction, 12)
	if _, err := r.s.PullAction(a.GetID()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	changeStatus(r.s, r.x)
	r.enqueue(t, r.px, bareAction(r.x))
	order := r.s.BarsView(true).Order
	// 24 + média(−4, 10) − 12. A primeira velocidade contribuiu 0 para pagar.
	if len(order) != 1 || order[0].Key != 15 {
		t.Fatalf("expected second at 15: %+v", order)
	}
	closeRoundWhenNoActionCanPay(t, r.s)
	if got, _ := r.s.BarState(r.x, action.BarAction); got != 5 {
		t.Fatalf("carry %v, want 24 + mean(0,10) - 24", got)
	}
}

func TestRepelBonusWaitsForTheActionThatUsesIt(t *testing.T) {
	for _, path := range []string{"strike Z", "cancel strike against Z"} {
		t.Run(path, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.grant(t, r.x, repelBonus(r.y, 3))
			r.s.SetRollSource(fixedSource{face: 5})
			strike := func(target uuid.UUID, base int) *action.Action {
				a := r.enqueue(t, r.px, attackOn(r.x, target))
				edit := conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: base - 10})
				if _, err := r.s.ApplyMasterAction(edit, r.py); err != nil {
					t.Fatal(err)
				}
				return a
			}
			z := strike(r.z, 5)
			y := strike(r.y, 1)
			dice := slices.Clone(y.Speed.Attempts.Primary)
			checkRound := func(wantCarry float64, nextY int) {
				t.Helper()
				r.priceRound(t, 20, 25)
				closeRoundWhenNoActionCanPay(t, r.s)
				carry, _ := r.s.BarState(r.x, action.BarAction)
				if carry != wantCarry || !r.s.IsQueued(y.GetID()) || y.Speed.Result != nextY || !slices.Equal(y.Speed.Attempts.Primary, dice) {
					t.Fatalf("carry %v and Y speed %d, want %v and %d with original dice %v", carry, y.Speed.Result, wantCarry, nextY, dice)
				}
			}
			checkRound(5, 4)
			if path == "strike Z" {
				checkRound(10, 4)
				checkRound(15, 4)
				checkRound(0, 1)
				if r.s.IsQueued(z.GetID()) || r.holdsOwnAct(t, r.x) {
					t.Fatal("opening the strike against Z should lose the bonus")
				}
				checkRound(1, 1)
				return
			}
			if _, err := r.s.CancelAction(r.px, z.GetID()); err != nil {
				t.Fatal(err)
			}
			if y.Speed.Result != 4 || !r.holdsOwnAct(t, r.x) {
				t.Fatal("cancelling the strike against Z spent the bonus")
			}
			checkRound(9, 1)
			checkRound(10, 1)
		})
	}
}

func TestDebilitatedEscapePaysZeroAndStaysSecretUntilOpened(t *testing.T) {
	s, player, actor, id := swapSetup(t, dashAction)
	s.SetRollSource(fixedSource{face: 5})
	weak := effectOf(actor, statuseffect.KindWeakened, statuseffect.Params{Penalty: 14})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(s, actor, weak)
	escape := escapeTo(actor, id, 3, 2)
	if _, err := s.AttachReaction(player, escape); err != nil {
		t.Fatal(err)
	}
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		_, all := s.BarState(actor, bar)
		_, public := s.PublicBarState(actor, bar)
		if escape.SpeedOn(bar) != -4 || !slices.Equal(all, []int{0}) || len(public) != 0 {
			t.Fatalf("bar %s: speed %d, all %v public %v", bar, escape.SpeedOn(bar), all, public)
		}
	}
	if _, _, err := s.OpenReaction(escape.GetID()); err != nil {
		t.Fatal(err)
	}
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		if _, public := s.PublicBarState(actor, bar); !slices.Equal(public, []int{0}) {
			t.Fatalf("opened %s: %v", bar, public)
		}
	}
}

func TestDebilitatedFeintImitatesTheSameMovePayment(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 5})
	weak := effectOf(r.x, statuseffect.KindWeakened, statuseffect.Params{Penalty: 14})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(r.s, r.x, weak)
	a := fakeAttack(r.x, r.y)
	a.Move = dashBy(r.x).Move
	r.enqueue(t, r.px, a)
	r.status(t, r.x).BarFor(action.BarMove).Balance = 12
	r.s.GetActiveRound().FreezePrice(action.BarMove, 12)
	if _, err := r.s.PullAction(a.GetID()); err != nil {
		t.Fatal(err)
	}
	if a.Move.FinalSpeed != -4 {
		t.Fatalf("raw move %d", a.Move.FinalSpeed)
	}
	for _, c := range r.s.PlayerBarsView(r.pz, func(uuid.UUID) bool { return true }).Characters {
		if c.CharacterID == r.x && (!slices.Equal(c.Move.Acted, []int{0}) || c.Move.Balance != 0) {
			t.Fatalf("fake movement: %v", c.Move)
		}
	}
	if carry, acted := r.s.BarState(r.x, action.BarMove); carry != 12 || len(acted) > 0 {
		t.Fatalf("fake move charged real bar: %v %v", carry, acted)
	}
}

func TestRestoredSpeedKeepsItsStatusAdjustmentOnBothBars(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 5})
	weak := effectOf(r.x, statuseffect.KindWeakened, statuseffect.Params{Penalty: 8})
	weak.Aptitude = statuseffect.AptitudePhysical
	setEffects(r.s, r.x, weak)
	a := attackOn(r.x, r.y)
	a.Move = dashBy(r.x).Move
	a = r.enqueue(t, r.px, a)
	for _, field := range []action.ConditionField{action.FieldSpeed, action.FieldMoveSpeed} {
		if _, err := r.s.ApplyMasterAction(conditionOn(a.GetID(), field, action.RollCondition{Modifier: -6}), r.py); err != nil {
			t.Fatal(err)
		}
	}
	check := func() {
		t.Helper()
		for _, bar := range a.Bars() {
			if a.SpeedOn(bar) != -4 || a.BarSpeed(bar) != 0 {
				t.Errorf("bar %s raw %d, paid %d, want -4 and 0", bar, a.SpeedOn(bar), a.BarSpeed(bar))
			}
		}
	}
	check()
	setEffects(r.s, r.x, weak, kindOnly(r.x, statuseffect.KindStunned))
	drops := r.s.DropRefusedByStatus(r.x)
	setEffects(r.s, r.x, weak)
	restored, refused := r.s.RestoreCancelledByStatus(drops)
	if len(restored) != 1 || len(refused) != 0 {
		t.Fatalf("restored %v, refused %v", restored, refused)
	}
	a = restored[0]
	check()
}

func TestMasterSlowdownOnlyReducesTheOrderBelowZero(t *testing.T) {
	for _, tc := range []struct {
		name       string
		parry      int
		carry, key float64
		wantAction int
	}{
		{"banked credit pays both bars", 0, 12, 8, 0},
		{"one parry still costs fourteen", 14, 26, 8, -14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.s.SetRollSource(fixedSource{face: 5})
			if tc.parry != 0 {
				r.grant(t, r.x, parryPenalty(tc.parry))
			}
			a := r.enqueue(t, r.px, attackMoveBy(r.x, r.y))
			for bar, field := range map[action.Bar]action.ConditionField{
				action.BarAction: action.FieldSpeed, action.BarMove: action.FieldMoveSpeed,
			} {
				r.s.GetActiveRound().FreezePrice(bar, 12)
				r.status(t, r.x).BarFor(bar).Balance = tc.carry
				edit := conditionOn(a.GetID(), field, action.RollCondition{Modifier: -14})
				if _, err := r.s.ApplyMasterAction(edit, r.py); err != nil {
					t.Fatal(err)
				}
			}
			view := r.s.BarsView(true)
			if len(view.Order) != 1 || view.Order[0].Key != tc.key {
				t.Fatalf("preview %+v, want one at key %v (raw speeds %v/%v)", view.Order, tc.key, a.Speed.Result, a.Move.FinalSpeed)
			}
			if got := mustOpen(t, r.s).ActionRef().GetID(); got != a.GetID() {
				t.Fatal("stored credit did not pay for the combined action")
			}
			for bar, want := range map[action.Bar]int{action.BarAction: tc.wantAction, action.BarMove: 0} {
				if _, got := r.s.PublicBarState(r.x, bar); !slices.Equal(got, []int{want}) {
					t.Errorf("opened %s: %v, want [%d]", bar, got, want)
				}
			}
			closeRoundWhenNoActionCanPay(t, r.s)
			if got, _ := r.s.BarState(r.x, action.BarAction); got != 0 {
				t.Errorf("action carry %v, want 0", got)
			}
		})
	}
}

// Com preço 12 nas duas barras, a dívida de Leorio entra uma vez em
// ação. Na mesma espera a barra de movimento recebe os 10 inteiros.
func TestCombinedWaitChargesParryDebtOnlyOnAction(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.grant(t, r.x, parryPenalty(14))
	for i, want := range [][2]float64{{-4, 10}, {6, 10}} {
		r.s.SetRollSource(fixedSource{face: 6})
		r.enqueue(t, r.py, attackMoveBy(r.y, r.z))
		mustOpen(t, r.s)
		if p := r.s.RoundPrices(); i == 0 && (p[action.BarAction] != 12 || p[action.BarMove] != 12) {
			t.Fatalf("prices %v, want 12/12", p)
		}
		if i == 0 {
			r.s.SetRollSource(fixedSource{face: 5})
			r.enqueue(t, r.px, attackMoveBy(r.x, r.y))
		}
		closeRoundWhenNoActionCanPay(t, r.s)
		for _, v := range []matchsession.BarsView{r.s.BarsView(true), r.s.PlayerBarsView(r.px, nil), r.s.PlayerBarsView(r.pz, nil)} {
			row := charView(t, v, r.x)
			if got := [2]float64{row.Action.Carry, row.Move.Carry}; got != want {
				t.Errorf("wait %d: got %v, want %v", i+1, got, want)
			}
		}
	}
}

// A condição do mestre deixa a base em −4. Só o aparar gera dívida.
// A mesma parcela deve sobrar depois de esconder a finta, até quando
// a penalidade nasceu no ato de repelir do próprio jogador.
func TestParryWaitKeepsPersistentPenaltyOnImitatedAttack(t *testing.T) {
	for _, debt := range []int{1, 14} {
		for _, combined := range []bool{false, true} {
			for _, fake := range []bool{false, true} {
				t.Run(fmt.Sprintf("debt_%d/combined_%t/feint_%t", debt, combined, fake), func(t *testing.T) {
					r := newDuelRig(t, enum.Race)
					level := 0
					if fake {
						level = 2
						r.raiseIdleSkill(t, enum.Legerity, level)
					}
					if debt == 1 {
						r.s.SetRollSource(&scriptedFaces{faces: []int{8, 8, 2, 3, 2, 2, 2}})
						hit := r.enqueue(t, r.py, attackOn(r.y, r.x))
						r.s.SetRollSource(&scriptedFaces{faces: []int{8, 8 - level, 6, 6, 6, 6, 6}})
						mustOpen(t, r.s)
						repel := repelTo(r.x, hit.GetID(), [2]int{2, 2})
						res := r.attach(t, r.px, repel)
						if got := res.CharacterResults[0].Payouts; repel.Speed.Result != 16 || len(got) != 1 || got[0].Amount != -1 {
							t.Fatalf("parry %+v, want -1", got)
						}
						if _, _, err := r.s.OpenReaction(repel.GetID()); err != nil {
							t.Fatal(err)
						}
						closeRoundWhenNoActionCanPay(t, r.s)
					} else {
						r.grant(t, r.x, parryPenalty(debt))
					}
					r.s.SetRollSource(&scriptedFaces{faces: []int{8, 8, 8, 8, 2, 3, 2, 2, 2}})
					r.enqueue(t, r.py, attackMoveBy(r.y, r.x))
					r.s.SetRollSource(fixedSource{face: 3})
					mustOpen(t, r.s)
					r.s.SetRollSource(fixedSource{face: 5})
					a := attackOn(r.x, r.y)
					if combined {
						a.Move = dashBy(r.x).Move
					}
					if fake {
						a.Feint = &action.RollCheck{}
					}
					r.enqueue(t, r.px, a)
					if _, err := r.s.ApplyMasterAction(conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: -14}), r.pz); err != nil {
						t.Fatal(err)
					}
					if a.Speed.Result != -4-debt {
						t.Fatalf("adjusted speed %d", a.Speed.Result)
					}
					closeRoundWhenNoActionCanPay(t, r.s)
					wantMove := 16.0
					if combined {
						wantMove = 10
					}
					row := charView(t, r.s.PlayerBarsView(r.pz, nil), r.x)
					if row.Action.Carry != float64(-debt) || row.Move.Carry != wantMove {
						t.Errorf("carry %g/%g, want %d/%g", row.Action.Carry, row.Move.Carry, -debt, wantMove)
					}
					if a.Speed.Result != -4 || r.holdsOwnAct(t, r.x) {
						t.Fatalf("after spending, speed %d, want -4", a.Speed.Result)
					}
				})
			}
		}
	}
}
