package service_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

func TestPriceFloorByBar(t *testing.T) {
	sch := service.RoundScheduler{}
	for _, tc := range []struct{ low, high, want int }{
		{-10, -2, 1}, {-10, 0, 1}, {0, 4, 4}, {1, 12, 12}, {1, 13, 13},
		{3, 12, 3}, {3, 13, 13}, {4, 13, 4}, {5, 13, 5}, {0, math.MaxInt, math.MaxInt},
	} {
		q := action.NewActionPriorityQueue(nil)
		x, y := chargeAt(uuid.New(), tc.low, 17), chargeAt(uuid.New(), tc.high, 2)
		q.Insert(x)
		q.Insert(y)
		in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race)}
		prices := sch.ProvisionalPrices(in)
		if prices[action.BarAction] != tc.want || prices[action.BarMove] != 17 {
			t.Errorf("speeds %d, %d: prices %v, want action %d and move 17", tc.low, tc.high, prices, tc.want)
		}
		if x.SpeedOn(action.BarAction) != tc.low || y.SpeedOn(action.BarAction) != tc.high {
			t.Fatal("price changed a speed")
		}
		sch.FreezeAt(in.Round, prices)
		q.Insert(attackAt(uuid.New(), 80))
		if len(sch.ProvisionalPrices(in)) != 0 {
			t.Fatal("recalculated a frozen price")
		}
	}
}

func TestPriceFloorFiltersEachBarIndependently(t *testing.T) {
	q := action.NewActionPriorityQueue(nil)
	for _, speeds := range [][2]int{{13, 4}, {10, 1}, {1, 16}, {12, 20}} {
		q.Insert(chargeAt(uuid.New(), speeds[0], speeds[1]))
	}
	in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race)}
	got := (service.RoundScheduler{}).ProvisionalPrices(in)
	// Na ação o piso 4 deixa 10, 12 e 13. No movimento o piso 5 deixa 16 e 20.
	if got[action.BarAction] != 10 || got[action.BarMove] != 16 {
		t.Fatalf("prices = %v, want action 10 and move 16", got)
	}
}

func TestPriceFloorKeepsPreviousMinimumWhenAllSpeedsQualify(t *testing.T) {
	x, y := uuid.New(), uuid.New()
	for low := 1; low <= 40; low++ {
		for high := low; high <= low*4; high++ {
			q := action.NewActionPriorityQueue(nil)
			q.Insert(chargeAt(x, low, high))
			q.Insert(chargeAt(y, high, low))
			in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race)}
			got := (service.RoundScheduler{}).ProvisionalPrices(in)
			if got[action.BarAction] != low || got[action.BarMove] != low {
				t.Fatalf("speeds %d and %d: prices %v, want the old minimum %d", low, high, got, low)
			}
		}
	}
}

func TestPriceFloorKeepsRawPriorityWhenNobodyCanPay(t *testing.T) {
	bars := newFakeBars()
	slow, fast := attackAt(uuid.New(), -10), attackAt(uuid.New(), -2)
	bars.setCarry(fast.GetActorID(), action.BarAction, -9)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(fast)
	q.Insert(slow)
	in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race), Bars: bars, Unstarted: true}
	sch := service.RoundScheduler{}
	in.Provisional = sch.ProvisionalPrices(in)
	if in.Provisional[action.BarAction] != 1 || sch.SelectNext(in) != nil {
		t.Fatal("price 1, no debtor with positive speed")
	}
	if key, _ := sch.Priority(in, slow); key != -10 {
		t.Fatalf("raw priority %v, want -10", key)
	}
	if key, _ := sch.Priority(in, fast); key != -11 {
		t.Fatalf("raw priority %v, want -11", key)
	}
	// As mesmas chaves, agora com velocidades positivas e dívida maior.
	slow.Speed.Result, fast.Speed.Result = 1, 2
	bars.setCarry(slow.GetActorID(), action.BarAction, -11)
	bars.setCarry(fast.GetActorID(), action.BarAction, -13)
	in.Provisional = sch.ProvisionalPrices(in)
	if in.Provisional[action.BarAction] != 1 || sch.SelectNext(in) != slow {
		t.Fatal("expected price 1 and priority -10 ahead of -11")
	}
	sch.FreezeAt(in.Round, in.Provisional)
	in.Unstarted = false
	bars.act(slow)
	if sch.SelectNext(in) != nil {
		t.Fatal("a second action bypassed the gate")
	}
}

func TestPriceFloorAtLowSpeedsOnEachBar(t *testing.T) {
	sch := service.RoundScheduler{}
	eco := service.BarEconomy{}
	for _, axis := range []struct {
		name       string
		bar        action.Bar
		makeAction func(uuid.UUID, int) *action.Action
	}{
		{"attack", action.BarAction, attackAt},
		{"move", action.BarMove, moveAt},
	} {
		for _, tc := range []struct {
			low, high, price int
			balance          float64
		}{
			{-10, 0, 1, -1},
			{-10, -1, 1, -2},
			{0, 0, 1, -1},
			{-10, 13, 13, 0},
			{1, 13, 13, 0},
		} {
			t.Run(fmt.Sprintf("%s %d and %d", axis.name, tc.low, tc.high), func(t *testing.T) {
				low, high := axis.makeAction(uuid.New(), tc.low), axis.makeAction(uuid.New(), tc.high)
				q := action.NewActionPriorityQueue(nil)
				q.Insert(low)
				q.Insert(high)
				bars := newFakeBars()
				// A dívida de 1 desempata o par de zeros sem mexer nas velocidades.
				bars.setCarry(low.GetActorID(), axis.bar, -1)
				in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race), Bars: bars, Unstarted: true}
				in.Provisional = sch.ProvisionalPrices(in)
				if len(in.Provisional) != 1 || in.Provisional[axis.bar] != tc.price {
					t.Fatalf("provisional %v, want %d", in.Provisional, tc.price)
				}
				if _, canPay := sch.Priority(in, high); canPay != (tc.high >= tc.price) {
					t.Fatalf("unexpected eligibility %v", canPay)
				}
				if tc.high < 1 {
					if sch.SelectNext(in) != nil || sch.AnyEligible(in) || len(sch.ProjectOrder(in)) != 0 {
						t.Fatal("all stalled, expected no automatic opener")
					}
				} else if sch.SelectNext(in) != high {
					t.Fatal("expected the higher priority to open first")
				}
				// Controle da abertura manual quando a seleção automática parou.
				sch.FreezeAt(in.Round, in.Provisional)
				in.Provisional, in.Unstarted = nil, false
				price, frozen := in.Round.Price(axis.bar)
				if !frozen || price != tc.price {
					t.Fatalf("frozen price %d (%v), want %d", price, frozen, tc.price)
				}
				q.ExtractByID(high.GetID())
				bars.act(high)
				if sch.SelectNext(in) != nil {
					t.Fatal("a second action bypassed the gate")
				}
				if next := sch.WaitingActions(in)[axis.bar][low.GetActorID()]; next != low || next.SpeedOn(axis.bar) != tc.low {
					t.Fatalf("waiting action %+v, want the one with speed %d", next, tc.low)
				}
				carry, acted := bars.BarState(high.GetActorID(), axis.bar)
				if got := eco.CloseBalance(carry, acted, price); got != tc.balance {
					t.Errorf("closing balance %v, want %v", got, tc.balance)
				}
			})
		}
	}
}

func TestIdleBalancePreservesOldCreditAbovePrice(t *testing.T) {
	eco := service.BarEconomy{}
	for price := 1; price <= 40; price++ {
		for _, carry := range []float64{-54.5, -7, -0.5, 0, 0.5, 10, 44} {
			for _, speed := range []int{price, price + 1, price * 4} {
				want := min(carry+float64(price), float64(price))
				if got := eco.IdleBalance(carry, speed, price); got != want {
					t.Fatalf("carry %v, speed %d, price %d: got %v, want %v", carry, speed, price, got, want)
				}
			}
		}
	}
	if got := eco.IdleBalance(-3.5, 1, 4); got != -2.5 {
		t.Errorf("debt got %v, want -2.5", got)
	}
	if got := eco.IdleBalance(3.5, 1, 4); got != 4 {
		t.Errorf("credit got %v, want ceiling 4", got)
	}
}

func TestDebtExceptionChecksEveryChargedBar(t *testing.T) {
	sch := service.RoundScheduler{}
	for _, pair := range [][2]int{{0, 12}, {12, -4}, {1, 12}} {
		bars := newFakeBars()
		both := chargeAt(uuid.New(), pair[0], pair[1])
		other := attackAt(uuid.New(), 10)
		bars.setCarry(other.GetActorID(), action.BarAction, -50)
		bars.setCarry(both.GetActorID(), action.BarAction, -5)
		q := newQueue(both, other)
		in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race), Bars: bars, Unstarted: true}
		in.Provisional = sch.ProvisionalPrices(in)
		want := other
		if pair[0] > 0 && pair[1] > 0 {
			want = both
		}
		order := sch.ProjectOrder(in)
		if sch.SelectNext(in) != want || len(order) != 1 || order[0].ActorID != want.GetActorID() {
			t.Fatalf("speeds %v: order %v, want %s", pair, order, want.GetActorID())
		}
	}
}
