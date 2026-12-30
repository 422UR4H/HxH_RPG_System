package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// fakeBars is a test double for service.BarStateSource. It is deliberately dumb: the
// scheduler's job is the selection, and the arithmetic is BarEconomy's, already tested.
type fakeBars struct {
	carry map[uuid.UUID]map[action.Bar]float64
	acted map[uuid.UUID]map[action.Bar][]int
}

func newFakeBars() *fakeBars {
	return &fakeBars{
		carry: map[uuid.UUID]map[action.Bar]float64{},
		acted: map[uuid.UUID]map[action.Bar][]int{},
	}
}

func (f *fakeBars) BarState(charID uuid.UUID, bar action.Bar) (float64, []int) {
	return f.carry[charID][bar], f.acted[charID][bar]
}

func (*fakeBars) OrderAdjustment(uuid.UUID, action.Bar) int { return 0 }

// act records that an action opened, on every bar it charges — which is what moves the average.
func (f *fakeBars) act(a *action.Action) {
	charID := a.GetActorID()
	if f.acted[charID] == nil {
		f.acted[charID] = map[action.Bar][]int{}
	}
	for _, bar := range a.Bars() {
		f.acted[charID][bar] = append(f.acted[charID][bar], a.SpeedOn(bar))
	}
}

func (f *fakeBars) setCarry(charID uuid.UUID, bar action.Bar, carry float64) {
	if f.carry[charID] == nil {
		f.carry[charID] = map[action.Bar]float64{}
	}
	f.carry[charID][bar] = carry
}

// attackAt builds an action-bar action that entered the round at the given speed.
func attackAt(actorID uuid.UUID, speed int) *action.Action {
	return action.NewAction(actorID, nil, uuid.Nil, nil,
		action.ActionSpeed{RollCheck: action.RollCheck{Result: speed}},
		nil, nil, &action.Attack{}, nil, nil, nil, nil)
}

// moveAt builds a move-bar action that entered the round at the given speed.
func moveAt(actorID uuid.UUID, speed int) *action.Action {
	return action.NewAction(actorID, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, &action.Move{Category: enum.Dash, FinalSpeed: speed}, nil, nil, nil, nil, nil)
}

// chargeAt builds an investida: ONE action charging both bars.
func chargeAt(actorID uuid.UUID, actionSpeed, moveSpeed int) *action.Action {
	return action.NewAction(actorID, nil, uuid.Nil, nil,
		action.ActionSpeed{RollCheck: action.RollCheck{Result: actionSpeed}},
		nil, &action.Move{Category: enum.Dash, FinalSpeed: moveSpeed},
		&action.Attack{}, nil, nil, nil, nil)
}

// TestRoundScheduler_CanonicalExample is the phase's done-criterion, at the level where the
// rule lives. Speeds are injected; nothing here depends on luck.
//
// docs/game/combate/barra-de-acao.md: p1 = 20, p2 = 23, p3 = 11, and p2's second roll = 17.
// Expected order p2 → p1 → p3 → p2, and closing balances p1 = +9, p3 = 0, p2 = −2.
func TestRoundScheduler_CanonicalExample(t *testing.T) {
	sch := service.RoundScheduler{}
	eco := service.BarEconomy{}
	bars := newFakeBars()
	p1, p2, p3 := uuid.New(), uuid.New(), uuid.New()

	r := round.NewRound(enum.Race)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(p1, 20))
	q.Insert(attackAt(p2, 23))
	q.Insert(attackAt(p3, 11))

	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	// The master opens the first action: this is the moment the price freezes, at the
	// smallest speed on the bar among everything pending — 11.
	sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))
	price, frozen := r.Price(action.BarAction)
	if !frozen || price != 11 {
		t.Fatalf("frozen price = (%d, %v), want (11, true)", price, frozen)
	}

	// open drains one action and records it as acted, the way MatchSession will.
	open := func() uuid.UUID {
		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))
		next := sch.SelectNext(in)
		if next == nil {
			t.Fatal("expected an action to open")
		}
		q.ExtractByID(next.GetID())
		r.AppendTurn(turn.NewTurn(*next))
		bars.act(next)
		return next.GetActorID()
	}

	var order []uuid.UUID
	order = append(order, open()) // p2 at 23
	order = append(order, open()) // p1 at 20
	order = append(order, open()) // p3 at 11

	// p2 sees a leftover of 23 − 11 = 12 and sends a second action, which rolls 17. The
	// right to act was granted by the leftover, BEFORE this roll.
	if !eco.IsEligible(0, []int{23}, 17, price) {
		t.Fatal("precondition: a leftover of 12 buys p2 another action")
	}
	q.Insert(attackAt(p2, 17))
	order = append(order, open()) // p2 again, now at key 9

	want := []uuid.UUID{p2, p1, p3, p2}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %v, want %v (full order %v, want %v)", i, order[i], want[i], order, want)
		}
	}

	t.Run("the round is over: nothing pending, nothing eligible", func(t *testing.T) {
		if sch.AnyEligible(in) {
			t.Error("the queue is empty, so the round must be closeable")
		}
	})

	t.Run("closing balances", func(t *testing.T) {
		cases := []struct {
			name string
			char uuid.UUID
			want float64
		}{
			{"p1 acted once at 20 and carries +9", p1, 9},
			{"p3 acted once at 11 and carries 0", p3, 0},
			{"p2 acted twice and carries the debt", p2, -2},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				carry, acted := bars.BarState(c.char, action.BarAction)
				if got := eco.CloseBalance(carry, acted, price); !closeTo(got, c.want) {
					t.Errorf("CloseBalance = %v, want %v", got, c.want)
				}
			})
		}
	})
}

func TestRoundScheduler_Gates(t *testing.T) {
	sch := service.RoundScheduler{}
	eco := service.BarEconomy{}
	p1, p2 := uuid.New(), uuid.New()

	t.Run("an action that never reaches the price sits the round out", func(t *testing.T) {
		bars := newFakeBars()
		r := round.NewRound(enum.Race)
		q := action.NewActionPriorityQueue(nil)
		q.Insert(attackAt(p1, 20))
		q.Insert(attackAt(p2, 7))
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))
		// The price is the smallest pending speed, so p2 sits exactly ON it and DOES act.
		if p, _ := r.Price(action.BarAction); p != 7 {
			t.Fatalf("price = %d, want 7", p)
		}

		// Now a genuinely late, slow action arrives after the freeze.
		late := attackAt(p2, 3)
		q.Insert(late)
		first := sch.SelectNext(in)
		q.ExtractByID(first.GetID())
		bars.act(first)

		carry, acted := bars.BarState(late.GetActorID(), action.BarAction)
		if eco.IsEligible(carry, acted, 3, 7) {
			t.Error("a speed of 3 against a frozen price of 7 must not act")
		}
	})

	t.Run("a late but fast action jumps the rest of the queue", func(t *testing.T) {
		bars := newFakeBars()
		r := round.NewRound(enum.Race)
		q := action.NewActionPriorityQueue(nil)
		q.Insert(attackAt(p1, 12))
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))

		q.Insert(attackAt(p2, 30))
		next := sch.SelectNext(in)
		if next.GetActorID() != p2 {
			t.Error("the late action rolled higher, so it opens next — the system never reorders what already played, but it does not hold back what has not")
		}
	})

	t.Run("standing credit rescues a roll below the price", func(t *testing.T) {
		bars := newFakeBars()
		bars.setCarry(p2, action.BarAction, 6)
		r := round.NewRound(enum.Race)
		q := action.NewActionPriorityQueue(nil)
		q.Insert(attackAt(p1, 9))
		q.Insert(attackAt(p2, 5))
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))

		if p, _ := r.Price(action.BarAction); p != 5 {
			t.Fatalf("price = %d, want 5", p)
		}
		if !sch.AnyEligible(in) {
			t.Error("carry 6 + roll 5 = 11 clears a price of 5")
		}
	})
}

func TestRoundScheduler_BarsPriceIndependently(t *testing.T) {
	sch := service.RoundScheduler{}
	bars := newFakeBars()
	p1 := uuid.New()

	r := round.NewRound(enum.Race)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(p1, 20))
	q.Insert(moveAt(p1, 6))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
	sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))

	if p, _ := r.Price(action.BarAction); p != 20 {
		t.Errorf("action price = %d, want 20 — the move action must not price the action bar", p)
	}
	if p, _ := r.Price(action.BarMove); p != 6 {
		t.Errorf("move price = %d, want 6", p)
	}
}

// TestRoundScheduler_CombinedAction covers the investida: ONE action charging both bars,
// opened once, happening at the time of its slower half.
func TestRoundScheduler_CombinedAction(t *testing.T) {
	sch := service.RoundScheduler{}
	p1, p2 := uuid.New(), uuid.New()

	t.Run("it is scheduled at its slower half, not its faster one", func(t *testing.T) {
		bars := newFakeBars()
		r := round.NewRound(enum.Race)
		q := action.NewActionPriorityQueue(nil)
		// p1 is quick of hand (25) and slow of foot (5). The blow does not get to jump the
		// queue at 25: the investida happens when the feet get there.
		q.Insert(chargeAt(p1, 25, 5))
		q.Insert(attackAt(p2, 12))
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))

		next := sch.SelectNext(in)
		if next.GetActorID() != p2 {
			t.Error("the investida is keyed on min(25, 5) = 5, so the plain attack at 12 goes first")
		}
	})

	t.Run("it opens ONCE and charges both bars", func(t *testing.T) {
		bars := newFakeBars()
		r := round.NewRound(enum.Race)
		q := action.NewActionPriorityQueue(nil)
		a := chargeAt(p1, 25, 5)
		q.Insert(a)
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))

		next := sch.SelectNext(in)
		if next == nil || next.GetID() != a.GetID() {
			t.Fatal("the investida must open")
		}
		q.ExtractByID(next.GetID())
		bars.act(next)

		if sch.SelectNext(in) != nil {
			t.Error("one action, one opening — there is no second half left in the queue")
		}
		if _, acted := bars.BarState(p1, action.BarAction); len(acted) != 1 {
			t.Error("the action bar must have been charged")
		}
		if _, acted := bars.BarState(p1, action.BarMove); len(acted) != 1 {
			t.Error("the move bar must have been charged too — it pays both")
		}
	})

	t.Run("it needs both gates: a spent action bar keeps the whole investida out", func(t *testing.T) {
		bars := newFakeBars()
		r := round.NewRound(enum.Race)
		q := action.NewActionPriorityQueue(nil)
		// Two plain actions price both bars at 10, then the investida arrives able to pay
		// the movement (12) but not the blow (4).
		q.Insert(attackAt(p2, 10))
		q.Insert(moveAt(p2, 10))
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))

		q.Insert(chargeAt(p1, 4, 12))
		for _, slot := range sch.ProjectOrder(in) {
			if slot.ActorID == p1 {
				t.Error("the investida charges both bars, so it must clear both gates — riding the move bar into a free attack would void the economy")
			}
		}
	})
}

func TestRoundScheduler_FreeRoundHasNoEconomy(t *testing.T) {
	sch := service.RoundScheduler{}
	bars := newFakeBars()
	p1, p2 := uuid.New(), uuid.New()

	r := round.NewRound(enum.Free)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(p1, 4))
	q.Insert(attackAt(p2, 9))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))
	if _, frozen := r.Price(action.BarAction); frozen {
		t.Error("a Free round has no price at all — the economy is Race's, and Free's rule is not written yet")
	}

	next := sch.SelectNext(in)
	if next.GetActorID() != p2 {
		t.Error("with no economy the rolled speed is the whole order")
	}
	if !sch.AnyEligible(in) {
		t.Error("a Free round never auto-closes while anything is pending")
	}
}

func TestRoundScheduler_ProjectOrder(t *testing.T) {
	sch := service.RoundScheduler{}
	bars := newFakeBars()
	p1, p2, p3 := uuid.New(), uuid.New(), uuid.New()

	r := round.NewRound(enum.Race)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(p1, 20))
	q.Insert(attackAt(p2, 23))
	q.Insert(attackAt(p3, 11))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
	sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))

	slots := sch.ProjectOrder(in)
	if len(slots) != 3 {
		t.Fatalf("slots = %d, want 3", len(slots))
	}
	want := []uuid.UUID{p2, p1, p3}
	for i := range want {
		if slots[i].ActorID != want[i] {
			t.Errorf("slot[%d] = %v, want %v — highest key first", i, slots[i].ActorID, want[i])
		}
	}
	if !closeTo(slots[0].Key, 23) {
		t.Errorf("slot[0].Key = %v, want 23", slots[0].Key)
	}
}

// TestRoundScheduler_ProjectOrderMatchesWhatIsPlayed pins the promise combat-engine.md makes
// about the general bar: what ProjectOrder publishes is what SelectNext then plays.
//
// The canonical numbers, with p2's second action already pending: price 11, p2 at 23 and 17,
// p1 at 20, p3 at 11. The published order must be p2 → p1 → p3 → p2, with keys 23, 20, 11 and
// 9 — NOT p2 → p1 → p2 → p3, which is what scoring every entry against the same untouched
// `acted` produces, because it keys p2's second action at 17 as though the first had not
// opened. Position 1 is right either way; everything after it is not.
func TestRoundScheduler_ProjectOrderMatchesWhatIsPlayed(t *testing.T) {
	sch := service.RoundScheduler{}
	bars := newFakeBars()
	p1, p2, p3 := uuid.New(), uuid.New(), uuid.New()

	r := round.NewRound(enum.Race)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(p1, 20))
	q.Insert(attackAt(p2, 23))
	q.Insert(attackAt(p3, 11))
	q.Insert(attackAt(p2, 17))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))
	if price, frozen := r.Price(action.BarAction); !frozen || price != 11 {
		t.Fatalf("frozen price = (%d, %v), want (11, true)", price, frozen)
	}

	wantOrder := []uuid.UUID{p2, p1, p3, p2}
	wantKeys := []float64{23, 20, 11, 9}

	t.Run("the projection walks the round forward", func(t *testing.T) {
		slots := sch.ProjectOrder(in)
		if len(slots) != len(wantOrder) {
			t.Fatalf("slots = %d, want %d", len(slots), len(wantOrder))
		}
		for i := range wantOrder {
			if slots[i].ActorID != wantOrder[i] {
				t.Errorf("slot[%d] actor = %v, want %v", i, slots[i].ActorID, wantOrder[i])
			}
			if !closeTo(slots[i].Key, wantKeys[i]) {
				t.Errorf("slot[%d].Key = %v, want %v", i, slots[i].Key, wantKeys[i])
			}
		}
	})

	t.Run("and the round is played in exactly that order", func(t *testing.T) {
		projected := sch.ProjectOrder(in)

		var played []uuid.UUID
		var playedKeys []float64
		for {
			// The key SelectNext scores against is read before the action opens — the same
			// instant ProjectOrder read it in its own walk.
			slots := sch.ProjectOrder(in)
			next := sch.SelectNext(in)
			if next == nil {
				break
			}
			played = append(played, next.GetActorID())
			playedKeys = append(playedKeys, slots[0].Key)
			q.ExtractByID(next.GetID())
			r.AppendTurn(turn.NewTurn(*next))
			bars.act(next)
		}

		if len(played) != len(projected) {
			t.Fatalf("played %d actions, projected %d", len(played), len(projected))
		}
		for i := range played {
			if played[i] != projected[i].ActorID {
				t.Errorf("position %d: played %v, projected %v", i, played[i], projected[i].ActorID)
			}
			if !closeTo(playedKeys[i], projected[i].Key) {
				t.Errorf("position %d: played key %v, projected %v", i, playedKeys[i], projected[i].Key)
			}
		}
	})
}

func TestRoundScheduler_BestPendingFor(t *testing.T) {
	t.Run("picks the pending action that would have opened first for that character", func(t *testing.T) {
		actor, other := uuid.New(), uuid.New()
		slow := attackAt(actor, 8)
		fast := attackAt(actor, 20)
		theirs := attackAt(other, 30)
		q := action.NewActionPriorityQueue(&[]*action.Action{slow, theirs, fast})
		r := round.NewRound(enum.Race)
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: newFakeBars()}

		got := service.RoundScheduler{}.BestPendingFor(in, actor, action.BarAction)
		if got == nil || got.GetID() != fast.GetID() {
			t.Fatal("the reaction consumes the moment that was about to be spent, not the leftovers")
		}
	})

	t.Run("answers nil when that character has nothing pending on that bar", func(t *testing.T) {
		actor := uuid.New()
		q := action.NewActionPriorityQueue(nil)
		r := round.NewRound(enum.Race)
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: newFakeBars()}
		if got := (service.RoundScheduler{}).BestPendingFor(in, actor, action.BarAction); got != nil {
			t.Fatal("nothing pending means the reaction simply becomes the action")
		}
	})

	// keyOnBar used to answer (0, false) for an ineligible candidate, discarding its real key.
	// BestPendingFor deliberately ignores the "false" (the gate is not consulted here — see
	// its own doc comment), but it must not end up trusting the discarded literal 0 either: a
	// real key can be negative (a heavily-penalised speed pushes a bar's frozen price
	// negative too), and 0 used to outrank a genuinely negative ELIGIBLE key, consuming the
	// wrong action.
	t.Run("an ineligible candidate's real (negative) key must not be replaced by a 0 that outranks an eligible one", func(t *testing.T) {
		actor := uuid.New()
		r := round.NewRound(enum.Race)
		r.FreezePrice(action.BarAction, -20)

		// First-action rule: eligible iff carry(0) + speed >= price(-20).
		eligible := attackAt(actor, -15)   // key = -15, -15 >= -20: eligible
		ineligible := attackAt(actor, -25) // key = -25, -25 <  -20: ineligible, but its real
		// key (-25) is still LOWER than the eligible action's (-15) — the eligible one must win.

		for _, order := range [][2]*action.Action{{ineligible, eligible}, {eligible, ineligible}} {
			q := action.NewActionPriorityQueue(&[]*action.Action{order[0], order[1]})
			in := service.ScheduleInput{Queue: &q, Round: r, Bars: newFakeBars()}

			got := service.RoundScheduler{}.BestPendingFor(in, actor, action.BarAction)
			if got == nil || got.GetID() != eligible.GetID() {
				t.Fatalf("BestPendingFor = %v, want the eligible action (key -15), not the ineligible one masquerading as key 0 (real key -25)", got)
			}
		}
	})
}

func TestRoundScheduler_ProjectRoundBeforeTheFirstOpenUsesTheProvisionalPrice(t *testing.T) {
	sch := service.RoundScheduler{}
	bars := newFakeBars()
	p1, p2, p3 := uuid.New(), uuid.New(), uuid.New()

	r := round.NewRound(enum.Race)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(p2, 23))
	q.Insert(attackAt(p2, 17))
	q.Insert(attackAt(p1, 20))
	q.Insert(attackAt(p3, 11))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	prov := sch.ProvisionalPrices(in)
	if len(prov) != 1 || prov[action.BarAction] != 11 {
		t.Fatalf("ProvisionalPrices = %v, want {action: 11}", prov)
	}

	proj := sch.ProjectRound(in)
	wantActors := []uuid.UUID{p2, p1, p3, p2}
	wantKeys := []float64{23, 20, 11, 9}
	if len(proj.Order) != len(wantActors) {
		t.Fatalf("Order = %d slots, want %d", len(proj.Order), len(wantActors))
	}
	for i := range wantActors {
		if proj.Order[i].ActorID != wantActors[i] {
			t.Errorf("Order[%d] actor = %v, want %v", i, proj.Order[i].ActorID, wantActors[i])
		}
		if !closeTo(proj.Order[i].Key, wantKeys[i]) {
			t.Errorf("Order[%d].Key = %v, want %v", i, proj.Order[i].Key, wantKeys[i])
		}
	}
	if len(proj.Deferred) != 0 {
		t.Errorf("Deferred = %d, want 0", len(proj.Deferred))
	}
	if _, frozen := in.Round.Price(action.BarAction); frozen {
		t.Error("projecting must not freeze the round's price")
	}
}

func TestRoundScheduler_ProjectRoundDefersWhatCannotPay(t *testing.T) {
	sch := service.RoundScheduler{}
	bars := newFakeBars()
	p1, p2 := uuid.New(), uuid.New()
	bars.setCarry(p1, action.BarAction, -5)

	r := round.NewRound(enum.Race)
	r.FreezePrice(action.BarAction, 11)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(p1, 14))
	q.Insert(attackAt(p2, 15))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	proj := sch.ProjectRound(in)
	if len(proj.Order) != 1 || proj.Order[0].ActorID != p2 {
		t.Fatalf("Order = %+v, want only p2", proj.Order)
	}
	if len(proj.Deferred) != 1 || proj.Deferred[0].ActorID != p1 {
		t.Fatalf("Deferred = %+v, want only p1", proj.Deferred)
	}
	if proj.Deferred[0].Speeds[action.BarAction] != 14 {
		t.Errorf("Deferred speeds = %v, want action: 14", proj.Deferred[0].Speeds)
	}
}

// TestRoundScheduler_ContractBarsExample pins the numbers of the master's bars_updated example
// in docs/dev/api/match-combat-ws.md, so the contract cannot drift from the rules again.
// Nothing open yet: 1111 carries −1.5 and queues 11; 2222 carries 0 and queues 15 and 9.
func TestRoundScheduler_ContractBarsExample(t *testing.T) {
	sch := service.RoundScheduler{}
	eco := service.BarEconomy{}
	bars := newFakeBars()
	c1, c2 := uuid.New(), uuid.New()
	bars.setCarry(c1, action.BarAction, -1.5)

	r := round.NewRound(enum.Race)
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(c1, 11))
	q.Insert(attackAt(c2, 15))
	q.Insert(attackAt(c2, 9))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	// The deferred 9 still sets the provisional price: it is the smallest speed in the queue.
	if prov := sch.ProvisionalPrices(in); len(prov) != 1 || prov[action.BarAction] != 9 {
		t.Fatalf("ProvisionalPrices = %v, want {action: 9}", prov)
	}
	proj := sch.ProjectRound(in)
	wantActors := []uuid.UUID{c2, c1}
	wantKeys := []float64{15, 9.5} // first actions: carry + speed
	if len(proj.Order) != len(wantActors) {
		t.Fatalf("Order = %+v, want %d slots", proj.Order, len(wantActors))
	}
	for i := range wantActors {
		if proj.Order[i].ActorID != wantActors[i] || !closeTo(proj.Order[i].Key, wantKeys[i]) {
			t.Errorf("Order[%d] = %v key %v, want %v key %v",
				i, proj.Order[i].ActorID, proj.Order[i].Key, wantActors[i], wantKeys[i])
		}
	}
	// 2222's 9 gates on what the 15 leaves: 15 − 9 = 6 < 9.
	if len(proj.Deferred) != 1 || proj.Deferred[0].ActorID != c2 || proj.Deferred[0].Speeds[action.BarAction] != 9 {
		t.Fatalf("Deferred = %+v, want only 2222's 9", proj.Deferred)
	}
	// The master's live balances: carry + mean(pending) − n × provisional price.
	if b := eco.Balance(-1.5, []int{11}, 9); !closeTo(b, 0.5) {
		t.Errorf("1111 balance = %v, want 0.5", b)
	}
	if b := eco.Balance(0, []int{15}, 9); !closeTo(b, 6) {
		t.Errorf("2222 balance = %v, want 6", b)
	}
}

func TestRoundScheduler_CombinedActionIsPendingOrDeferredOnBothBars(t *testing.T) {
	sch := service.RoundScheduler{}
	bars := newFakeBars()
	p1 := uuid.New()

	r := round.NewRound(enum.Race)
	r.FreezePrice(action.BarAction, 11)
	r.FreezePrice(action.BarMove, 5)
	q := action.NewActionPriorityQueue(nil)
	// Clears the move gate (20 >= 5) but not the action gate (8 < 11).
	q.Insert(chargeAt(p1, 8, 20))
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	proj := sch.ProjectRound(in)
	if len(proj.Order) != 0 {
		t.Fatalf("Order = %+v, want empty", proj.Order)
	}
	if len(proj.Deferred) != 1 {
		t.Fatalf("Deferred = %d, want exactly 1", len(proj.Deferred))
	}
	sp := proj.Deferred[0].Speeds
	if len(sp) != 2 || sp[action.BarAction] != 8 || sp[action.BarMove] != 20 {
		t.Errorf("Speeds = %v, want action: 8 and move: 20", sp)
	}
}

func TestRoundScheduler_ProvisionalPricesIsRaceOnly(t *testing.T) {
	sch := service.RoundScheduler{}
	q := action.NewActionPriorityQueue(nil)
	q.Insert(attackAt(uuid.New(), 10))
	in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Free), Bars: newFakeBars()}
	if got := sch.ProvisionalPrices(in); got != nil {
		t.Errorf("ProvisionalPrices in a Free round = %v, want nil", got)
	}
}

// TestRoundScheduler_Admits é o portão de UMA ação, o mesmo que SelectNext aplica (a sessão o lê
// no fechamento de um round disputado para saber se o dono do bônus do repelir ainda podia agir).
func TestRoundScheduler_Admits(t *testing.T) {
	sch := service.RoundScheduler{}
	p1, p2 := uuid.New(), uuid.New()
	// O preço das duas barras congela em 10 com duas ações de p2.
	priced := func() (service.ScheduleInput, *fakeBars) {
		bars := newFakeBars()
		r := round.NewRound(enum.Race)
		q := action.NewActionPriorityQueue(nil)
		q.Insert(attackAt(p2, 10))
		q.Insert(moveAt(p2, 10))
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
		sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))
		return in, bars
	}
	cases := []struct {
		name  string
		build func(bars *fakeBars) *action.Action
		want  bool
	}{
		{"a first action that reaches the price", func(*fakeBars) *action.Action { return attackAt(p1, 12) }, true},
		{"a first action below the price", func(*fakeBars) *action.Action { return attackAt(p1, 4) }, false},
		{"carry rescues a slow first action", func(b *fakeBars) *action.Action {
			b.setCarry(p1, action.BarAction, 8)
			return attackAt(p1, 4)
		}, true},
		{"a second action whose leftover is below the price", func(b *fakeBars) *action.Action {
			b.act(attackAt(p1, 15)) // sobra 15 − 10 = 5
			return attackAt(p1, 30)
		}, false},
		{"an investida must clear both bars", func(*fakeBars) *action.Action { return chargeAt(p1, 4, 12) }, false},
		{"an investida that clears both", func(*fakeBars) *action.Action { return chargeAt(p1, 12, 12) }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, bars := priced()
			if got := sch.Admits(in, tc.build(bars)); got != tc.want {
				t.Errorf("Admits = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("a Free round admits everything", func(t *testing.T) {
		q := action.NewActionPriorityQueue(nil)
		in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Free), Bars: newFakeBars()}
		if !sch.Admits(in, attackAt(p1, 1)) {
			t.Error("no economy in Free: nothing gates")
		}
	})
}

func TestChargedStrikeOrder(t *testing.T) {
	sch := service.RoundScheduler{}
	actor := uuid.New()
	charged := chargeAt(actor, 40, 25)
	charged.Chain = action.ChainEffect{Tests: 1, ChargePoints: 20, ChargeBonus: 16, StrikeSpeed: 56}
	other := attackAt(uuid.New(), 23)

	t.Run("free delays only action before comparing movement", func(t *testing.T) {
		q := newQueue(charged, other)
		r := round.NewRound(enum.Free)
		in := service.ScheduleInput{Queue: &q, Round: r}
		order := sch.ProjectOrder(in)
		if len(order) != 2 || order[1].ActorID != actor || order[1].Key != 20 || sch.ProvisionalPrices(in) != nil {
			t.Errorf("free order = %+v", order)
		}
		opened, err := (service.RoundOrchestrator{}).NextAction(r, &q)
		if err != nil || opened.ActionRef().GetID() != other.GetID() {
			t.Fatalf("free opening = %v, %v", opened, err)
		}
	})

	t.Run("race delays after averaging and preserves economy", func(t *testing.T) {
		bars := newFakeBars()
		bars.act(attackAt(actor, 30))
		q := newQueue(charged, other)
		r := round.NewRound(enum.Race)
		r.FreezePrice(action.BarAction, 10)
		in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}
		in.Provisional = sch.ProvisionalPrices(in)
		order := sch.ProjectOrder(in)
		// (30 + 40)/2 - 10 - 20 = 5. O movimento mantém os 25.
		if len(order) != 2 || order[1].ActorID != actor || order[1].Key != 5 || order[1].Speeds[action.BarAction] != 40 || in.Provisional[action.BarMove] != 25 || sch.SelectNext(in) != other {
			t.Fatalf("race order = %+v, prices = %v", order, in.Provisional)
		}
	})

	t.Run("charge does not lower price or affect eligibility", func(t *testing.T) {
		q := newQueue(charged)
		in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race)}
		in.Provisional = sch.ProvisionalPrices(in)
		if in.Provisional[action.BarAction] != 40 || !sch.Admits(in, charged) {
			t.Fatalf("prices = %v, expected eligible at 40", in.Provisional)
		}
	})
}

func TestChargedStrikeAfterSwitchToFreeRound(t *testing.T) {
	sch := service.RoundScheduler{}
	actor := uuid.New()
	charged, normal := attackAt(actor, 20), attackAt(actor, 11)
	charged.Chain = action.ChainEffect{Tests: 1, ChargePoints: 6}
	bars := newFakeBars()
	bars.act(attackAt(actor, 22))
	bars.setCarry(actor, action.BarAction, 1)
	q := newQueue(charged, normal)
	r := round.NewRound(enum.Race)
	r.FreezePrice(action.BarAction, 10)
	r.SetMode(enum.Free)
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars}

	order := sch.ProjectOrder(in)
	if len(order) != 2 || order[0].Key != 14 || order[1].Key != 11 {
		t.Errorf("free order = %+v, want 14 then 11", order)
	}
	if sch.BestPendingWhere(in, actor, action.BarAction, true, nil) != charged {
		t.Error("repel would consume the slower attack")
	}
	opened, err := (service.RoundOrchestrator{}).NextAction(r, &q)
	if err != nil || opened.ActionRef().GetID() != charged.GetID() {
		t.Fatalf("free opening = %v, %v", opened, err)
	}
}

func TestChargedStrikeNegativeOrder(t *testing.T) {
	actor := uuid.New()
	a := attackAt(actor, 4)
	a.Chain = action.ChainEffect{Tests: 1, ChargePoints: 12, ChargeBonus: 10}
	other := attackAt(uuid.New(), 6)
	q := newQueue(a, other)
	in := service.ScheduleInput{Queue: &q, Round: round.NewRound(enum.Race)}
	sch := service.RoundScheduler{}
	sch.FreezeAt(in.Round, sch.ProvisionalPrices(in))
	order := sch.ProjectOrder(in)
	if len(order) != 2 || order[1].ActorID != actor || order[1].Key != -8 {
		t.Fatalf("negative order = %+v", order)
	}
}

func TestFeintSequence(t *testing.T) {
	rs := service.RoundScheduler{}
	x, y := uuid.New(), uuid.New()
	q := action.NewActionPriorityQueue(nil)
	r := round.NewRound(enum.Race)
	r.FreezePrice(action.BarAction, 17)
	bars := newFakeBars()
	bars.act(attackAt(x, 24))
	b := attackAt(y, 17)
	a := chargeAt(x, 39, 28)
	a.Chain.ChargePoints = 3
	q.Insert(b)
	q.Insert(a)
	in := service.ScheduleInput{Queue: &q, Round: r, Bars: bars, Feints: map[uuid.UUID]service.FeintLink{
		a.GetID(): {Priority: 24, Speed: 24},
	}}
	// 24 − (28 − 24) − 3. A Carga é um atraso único, e a sequência ganha o empate.
	if order := rs.ProjectOrder(in); len(order) != 2 || order[0].Key != 17 || rs.SelectNext(in) != a || !rs.Admits(in, a) {
		t.Fatalf("ordem = %+v", order)
	}
	r.FreezePrice(action.BarMove, 30)
	q.ExtractByID(b.GetID())
	if rs.AnyEligible(in) || rs.Admits(in, a) {
		t.Fatal("ignorou a barra de movimento")
	}
	c := attackAt(x, 30)
	q.Insert(c)
	if rs.BestPendingFor(in, x, action.BarAction) != a {
		t.Fatal("a reação não usou a chave efetiva")
	}
	in.Feints[a.GetID()] = service.FeintLink{Priority: 8, Speed: 24}
	if rs.BestPendingFor(in, x, action.BarAction) != c {
		t.Fatal("a reação ignorou o atraso")
	}
}
