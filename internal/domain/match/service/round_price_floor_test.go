package service_test

import (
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
		{-10, -2, 1}, {-10, 0, 1}, {0, 4, 1}, {1, 12, 3}, {1, 13, 4}, {5, 13, 5}, {0, math.MaxInt, math.MaxInt/4 + 1},
	} {
		q := action.NewActionPriorityQueue(nil)
		x, y := chargeAt(uuid.New(), tc.low, 17), chargeAt(uuid.New(), tc.high, 2)
		q.Insert(x)
		q.Insert(y)
		in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race)}
		prices := sch.ProvisionalPrices(in)
		if prices[action.BarAction] != tc.want || prices[action.BarMove] != 5 {
			t.Errorf("speeds %d, %d: prices %v, want action %d and move 5", tc.low, tc.high, prices, tc.want)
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
