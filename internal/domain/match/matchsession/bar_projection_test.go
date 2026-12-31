package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// Pela ação, a simples tem chave 16,5 na conta real e 21,5 na pública.
// A combinada tem chave 17 pelo movimento. O bônus só vale contra Y.
func TestWaitingBonusFollowsEachChoiceOnce(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		bonusOnSimple, cancelSimple bool
		actual, public, nextSpeed   int
	}{
		{"only public spends then waits again", true, false, 7, 3, 6},
		{"only real spends then other target cancels", false, true, 4, 7, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.status(t, r.x).BarFor(action.BarAction).SetCarry(10.5, 15.5)
			r.status(t, r.x).BarFor(action.BarMove).SetCarry(10, 10)
			r.grant(t, r.x, repelBonus(r.y, 3))
			r.grant(t, r.x, dodgeReserve(r.y, 4))
			declare := func(target uuid.UUID, speed int, move bool) *action.Action {
				a := attackOn(r.x, target)
				if move {
					a.Move = dashBy(r.x).Move
				}
				r.s.SetRollSource(&scriptedFaces{faces: []int{1, speed - 1, 3, 4, 2, 2, 2, 2, 2}})
				return r.enqueue(t, r.px, a)
			}
			var simple, combined *action.Action
			if tc.bonusOnSimple {
				simple, combined = declare(r.y, 3, false), declare(r.z, 7, true)
			} else {
				simple, combined = declare(r.z, 6, false), declare(r.y, 4, true)
			}
			if simple.Speed.Result != 6 || combined.Speed.Result != 7 || combined.Move.FinalSpeed != 7 {
				t.Fatal("expected the same initial queue")
			}
			// Outra ficha espera com uma imitação. Ela não pode trocar a
			// leitura do bônus de X pela do observador na conta do dono.
			fake := fakeAttack(r.z, r.y)
			fake.Attack, fake.Move = nil, dashBy(r.z).Move
			r.enqueue(t, r.pz, fake)
			wait := func(real, shown float64) {
				t.Helper()
				for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
					r.s.GetActiveRound().FreezePrice(bar, 40)
				}
				if _, err := r.s.CloseRound(); err != nil {
					t.Fatal(err)
				}
				if owner := charView(t, r.s.PlayerBarsView(r.px, nil), r.x); owner.Action.Carry != real {
					t.Errorf("owner carry %v, want %v", owner.Action.Carry, real)
				}
				got, _ := r.s.BarState(r.x, action.BarAction)
				view, _ := r.s.PublicBarState(r.x, action.BarAction)
				if got != real || view != shown {
					t.Errorf("carry %v/%v, want %v/%v", got, view, real, shown)
				}
			}
			wait(17.5, 21.5)
			if changed := slices.Contains(r.s.TakeLedgerChanged(), r.x); changed == tc.bonusOnSimple {
				t.Errorf("real queue rederived on wrong spend: %t", changed)
			}
			next := simple
			if tc.cancelSimple {
				if _, err := r.s.CancelAction(r.px, simple.GetID()); err != nil {
					t.Fatal(err)
				}
				next = combined
			}
			wait(17.5+float64(tc.actual), 21.5+float64(tc.public))
			if next.Speed.Result != tc.nextSpeed || !r.holdsOwnAct(t, r.x) {
				t.Fatalf("projected choice changed the real speed or spent the dodge reserve: %d", next.Speed.Result)
			}
			if _, err := r.s.PullAction(next.GetID()); err != nil {
				t.Fatal(err)
			}
			if _, speeds := r.s.PublicBarState(r.x, action.BarAction); !slices.Equal(speeds, []int{tc.nextSpeed}) || r.holdsOwnAct(t, r.x) {
				t.Fatalf("opened action must pay the real speed and use the reserve: %v", speeds)
			}
		})
	}
}

func TestPublicChoiceUsesMovementCarryToo(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.status(t, r.x).BarFor(action.BarMove).SetCarry(-2, 1)
	r.s.SetRollSource(fixedSource{face: 3})
	r.enqueue(t, r.px, bareAction(r.x))
	r.s.SetRollSource(&scriptedFaces{faces: []int{3, 4, 3, 4, 2, 2}})
	r.enqueue(t, r.px, attackMoveBy(r.x, r.y))
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		r.s.GetActiveRound().FreezePrice(bar, 40)
	}
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	real, _ := r.s.BarState(r.x, action.BarAction)
	public, _ := r.s.PublicBarState(r.x, action.BarAction)
	if real != 6 || public != 7 {
		t.Fatalf("action carry %v/%v, want 6/7", real, public)
	}
}

// O bônus real já foi usado pela combinada. O público ficaria guardado
// para Y, mas X cancelou ambas e deixou passar um round em que podia agir.
func TestWaitingBonusExpiresAfterCancellationAndIdleRound(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.status(t, r.x).BarFor(action.BarAction).SetCarry(10.5, 15.5)
	r.status(t, r.x).BarFor(action.BarMove).SetCarry(10, 10)
	r.grant(t, r.x, repelBonus(r.y, 3))
	r.s.SetRollSource(fixedSource{face: 3})
	simple := r.enqueue(t, r.px, attackOn(r.x, r.z))
	r.s.SetRollSource(&scriptedFaces{faces: []int{2, 2, 3, 4, 2, 2, 2, 2, 2}})
	q := attackOn(r.x, r.y)
	q.Move = dashBy(r.x).Move
	r.enqueue(t, r.px, q)
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		r.s.GetActiveRound().FreezePrice(bar, 40)
	}
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.s.PublicBarState(r.x, action.BarAction); got != 21.5 || q.Speed.Result != 4 {
		t.Fatalf("first wait %+v, speed %d", got, q.Speed.Result)
	}
	for _, id := range []uuid.UUID{simple.GetID(), q.GetID()} {
		if _, err := r.s.CancelAction(r.px, id); err != nil {
			t.Fatal(err)
		}
	}
	r.s.SetRollSource(fixedSource{face: 5})
	r.enqueue(t, r.py, bareAction(r.y))
	closeRoundWhenNoActionCanPay(t, r.s)
	r.enqueue(t, r.px, attackOn(r.x, r.y))
	r.s.GetActiveRound().FreezePrice(action.BarAction, 40)
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.s.PublicBarState(r.x, action.BarAction); got != 20 {
		t.Fatalf("observer carried expired bonus: %v, want 10 + 10", got)
	}
}

// O saldo público deixa X pagar 20 com o golpe de 6 contra Z. A passiva
// privada não basta. A perda do bônus guardado para Y também precisa de
// duas leituras, senão a próxima espera revela qual saldo pagava.
func TestWaitingBonusExpiryUsesTheProjectedGate(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.status(t, r.x).BarFor(action.BarAction).SetCarry(10.5, 15.5)
	r.grant(t, r.x, repelBonus(r.y, 3))
	r.s.SetRollSource(fixedSource{face: 3})
	z := r.enqueue(t, r.px, attackOn(r.x, r.z))
	r.priceRound(t, 20, 25)
	closeRoundWhenNoActionCanPay(t, r.s)
	if _, err := r.s.CancelAction(r.px, z.GetID()); err != nil {
		t.Fatal(err)
	}
	r.s.SetRollSource(fixedSource{face: 5})
	y := r.enqueue(t, r.px, attackOn(r.x, r.y))
	if y.Speed.Result != 13 {
		t.Fatalf("real bonus should survive, speed %d", y.Speed.Result)
	}
	r.s.GetActiveRound().FreezePrice(action.BarAction, 40)
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	real, _ := r.s.BarState(r.x, action.BarAction)
	shown, _ := r.s.PublicBarState(r.x, action.BarAction)
	if real != 29.5 || shown != 30 {
		t.Fatalf("carry %v/%v, want 29.5/30", real, shown)
	}
}
