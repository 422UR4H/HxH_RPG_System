package matchsession_test

import (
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
