package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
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

// O preço do movimento de Z troca a escolha de X entre a simples de
// 6 contra Y e a combinada de 7/7 contra Z. Só a simples usa o bônus.
func TestWaitingFeintConsumesBonusOnceAtTheVisiblePrice(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		fake, remove, overlap bool
	}{
		{"actual movement", false, false, false},
		{"imitation", true, false, false},
		{"imitation withdrawn", true, true, false},
		{"two imitations", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
				r.status(t, r.z).BarFor(bar).SetCarry(-20, -20)
			}
			r.s.SetRollSource(fixedSource{face: 4})
			z := dashBy(r.z)
			if tc.fake {
				z = fakeAttack(r.z, r.y)
				z.Attack, z.Move = nil, dashBy(r.z).Move
			}
			r.enqueue(t, r.pz, z)
			wait := func(face int, wantA, wantM float64) {
				t.Helper()
				r.s.SetRollSource(fixedSource{face: face})
				y := attackOn(r.y)
				y.Move = dashBy(r.y).Move
				r.enqueue(t, r.py, y)
				closeRoundWhenNoActionCanPay(t, r.s)
				if !tc.remove && !r.s.IsQueued(z.GetID()) {
					t.Fatal("Z opened unexpectedly")
				}
				row := charView(t, r.s.PlayerBarsView(r.py, nil), r.x)
				if row.Action.Carry != wantA || row.Move.Carry != wantM {
					t.Errorf("X carry %g/%g, want %g/%g", row.Action.Carry, row.Move.Carry, wantA, wantM)
				}
			}
			wait(9, 18, 8)
			if tc.overlap {
				r.s.SetRollSource(fixedSource{face: 3})
				other := fakeAttack(r.z, r.x)
				other.Attack, other.Move = nil, dashBy(r.z).Move
				r.enqueue(t, r.pz, other)
			}
			r.grant(t, r.x, repelBonus(r.y, 3))
			r.s.SetRollSource(&scriptedFaces{faces: []int{1, 2, 2, 2, 2, 2, 2}})
			simple := r.enqueue(t, r.px, attackOn(r.x, r.y))
			r.s.SetRollSource(&scriptedFaces{faces: []int{3, 4, 3, 4, 2, 2, 2, 2, 2}})
			combo := attackOn(r.x, r.z)
			combo.Move = dashBy(r.x).Move
			r.enqueue(t, r.px, combo)
			if simple.Speed.Result != 6 || combo.Speed.Result != 7 || combo.Move.FinalSpeed != 7 {
				t.Fatal("bad speeds")
			}
			wait(10, 24, 15)
			if tc.fake && (!r.holdsOwnAct(t, r.x) || simple.Speed.Result != 6) {
				t.Fatal("projection spent the real bonus")
			}
			if _, err := r.s.CancelAction(r.px, combo.GetID()); err != nil {
				t.Fatal(err)
			}
			if tc.remove {
				if _, err := r.s.CancelAction(r.pz, z.GetID()); err != nil {
					t.Fatal(err)
				}
			}
			wait(10, 27, 40)
			if real, _ := r.s.BarState(r.x, action.BarAction); tc.fake && (real != 21 || simple.Speed.Result != 3 || r.holdsOwnAct(t, r.x)) {
				t.Fatalf("real carry %v, simple speed %d", real, simple.Speed.Result)
			}
			if tc.overlap {
				// Uma releitura da fila por status não altera o crédito passado.
				weak := effectOf(r.x, statuseffect.KindWeakened, statuseffect.Params{Penalty: 8})
				weak.Aptitude = statuseffect.AptitudePhysical
				setEffects(r.s, r.x, weak)
				if row := charView(t, r.s.PlayerBarsView(r.py, nil), r.x); row.Action.Carry != 27 {
					t.Errorf("status changed a previous wait: %+v", row)
				}
			}
		})
	}
}

func TestWaitingFeintExpiresBonusAtTheVisibleGate(t *testing.T) {
	for _, tc := range []struct {
		name             string
		combined, strike bool
	}{
		{"only the observer could pay", false, false},
		{"only the actor could pay", true, false},
		{"actor then strikes another target", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.status(t, r.z).BarFor(action.BarAction).SetCarry(-20, -20)
			r.s.SetRollSource(fixedSource{face: 4})
			z := fakeAttack(r.z, r.y)
			z.Attack, z.Move = nil, dashBy(r.z).Move
			r.enqueue(t, r.pz, z)
			r.s.SetRollSource(fixedSource{face: 9})
			y := attackOn(r.y)
			y.Move = dashBy(r.y).Move
			r.enqueue(t, r.py, y)
			closeRoundWhenNoActionCanPay(t, r.s)
			r.grant(t, r.x, repelBonus(r.y, 3))
			r.s.SetRollSource(fixedSource{face: 3})
			x := attackOn(r.x, r.z)
			// A simples paga 20 só com o saldo imitado de 18. Na
			// combinada o movimento paga 16 só com o saldo real de 11.
			price, wantReal, wantShown := 20, 27.0, 30.0
			if tc.combined {
				x.Move = dashBy(r.x).Move
				price, wantReal, wantShown = 14, 24.0, 27.0
			}
			r.enqueue(t, r.px, x)
			r.s.GetActiveRound().FreezePrice(action.BarAction, price)
			r.s.GetActiveRound().FreezePrice(action.BarMove, 16)
			turn := r.enqueue(t, r.py, bareAction(r.y))
			if _, err := r.s.PullAction(turn.GetID()); err != nil {
				t.Fatal(err)
			}
			if _, err := r.s.CloseOpenTurn(); err != nil {
				t.Fatal(err)
			}
			if _, err := r.s.CloseRound(); err != nil {
				t.Fatal(err)
			}
			if r.holdsOwnAct(t, r.x) == tc.combined {
				t.Fatal("wrong actual expiry")
			}
			if tc.strike {
				// Abertura contra Z perde o bônus que só a projeção conservou.
				r.s.GetActiveRound().FreezePrice(action.BarAction, 6)
				r.s.GetActiveRound().FreezePrice(action.BarMove, 6)
				if _, err := r.s.PullAction(x.GetID()); err != nil {
					t.Fatal(err)
				}
				if _, err := r.s.CloseOpenTurn(); err != nil {
					t.Fatal(err)
				}
				if _, err := r.s.CloseRound(); err != nil {
					t.Fatal(err)
				}
				wantReal, wantShown = 16, 16
			} else if _, err := r.s.CancelAction(r.px, x.GetID()); err != nil {
				t.Fatal(err)
			}
			r.s.SetRollSource(fixedSource{face: 5})
			r.enqueue(t, r.px, attackOn(r.x, r.y))
			r.s.GetActiveRound().FreezePrice(action.BarAction, 40)
			if _, err := r.s.CloseRound(); err != nil {
				t.Fatal(err)
			}
			shown := charView(t, r.s.PlayerBarsView(r.py, nil), r.x)
			real, _ := r.s.BarState(r.x, action.BarAction)
			if real != wantReal || shown.Action.Carry != wantShown {
				t.Fatalf("X carry %g/%g, want %g/%g", real, shown.Action.Carry, wantReal, wantShown)
			}
		})
	}
}

// X e Z esperaram com duas imitações. X cancela em particular e o fim
// da batalha retira Z. Cada dono conhecia só a sua, inclusive no preço
// que Y pagou. A cena interrompida não pode creditar uma nova espera.
func TestWaitingFeintInterruptedSceneKeepsEachReadersPayment(t *testing.T) {
	for _, transition := range []string{"scene", "free then scene"} {
		t.Run(transition, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			move := func(actor, owner uuid.UUID, face int) *action.Action {
				r.s.SetRollSource(fixedSource{face: face})
				a := fakeAttack(actor, r.y)
				a.Attack, a.Move = nil, dashBy(actor).Move
				return r.enqueue(t, owner, a)
			}
			x, z := move(r.x, r.px, 6), move(r.z, r.pz, 7)
			// Com o crédito ocioso de 11 do dono e 16 público, Y traz
			// −2/2 na conta real e −3/3 nas vistas dos demais.
			r.status(t, r.y).BarFor(action.BarAction).SetCarry(-13, -19)
			r.status(t, r.y).BarFor(action.BarMove).SetCarry(-9, -13)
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
			mustCloseOpenTurn(t, r.s)
			if _, err := r.s.CancelAction(r.px, x.GetID()); err != nil {
				t.Fatal(err)
			}
			r.grant(t, r.z, repelBonus(r.y, 3))
			r.s.SetRollSource(fixedSource{face: 3})
			other := r.enqueue(t, r.pz, attackOn(r.z, r.y))
			if other.Speed.Result != 9 {
				t.Fatal("expected the real bonus")
			}
			check := func(stage string, scene bool) {
				t.Helper()
				for _, tc := range []struct {
					owner          uuid.UUID
					action, move   int
					yAction, yMove float64
				}{
					{r.px, 12, 14, 3, 7},
					{r.pz, 14, 12, 1, 9},
					{r.py, 18, 12, -2, 8},
				} {
					view := r.s.PlayerBarsView(tc.owner, nil)
					row := charView(t, view, r.y)
					if row.Action.Balance != tc.yAction || row.Move.Balance != tc.yMove {
						t.Errorf("%s Y %v/%v, want %v/%v", stage, row.Action.Balance, row.Move.Balance, tc.yAction, tc.yMove)
					}
					if scene {
						if len(view.Prices) > 0 || len(row.Action.Acted)+len(row.Move.Acted) > 0 {
							t.Errorf("%s previous prices or speeds: %+v", stage, view)
						}
					} else if view.Prices[action.BarAction] != tc.action || view.Prices[action.BarMove] != tc.move {
						t.Errorf("%s prices %v, want %d/%d", stage, view.Prices, tc.action, tc.move)
					}
				}
				view := r.s.PlayerBarsView(r.py, nil)
				a, b := charView(t, view, r.x), charView(t, view, r.z)
				if a.Action.Carry != 16 || a.Move.Carry != 12 || b.Action.Carry != 16 || b.Move.Carry != 14 {
					t.Errorf("%s changed the previous wait: X %+v Z %+v", stage, a, b)
				}
			}
			check("before", false)
			if transition == "free then scene" {
				if _, err := r.s.SetRoundMode(enum.Free); err != nil {
					t.Fatal(err)
				}
				check("free", false)
			}
			if _, _, _, err := r.s.ChangeScene(enum.Roleplay, "", matchsession.SceneClose{}); err != nil {
				t.Fatal(err)
			}
			check("scene", true)
			if r.s.IsQueued(z.GetID()) || !r.s.IsQueued(other.GetID()) || other.Speed.Result != 6 || r.holdsOwnAct(t, r.z) {
				t.Fatalf("battle cleanup changed the wrong actions: %v, speed %d", r.s.PendingActions(), other.Speed.Result)
			}
			if _, err := r.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			check("new race", true)
			for _, tc := range []struct {
				bar  action.Bar
				want float64
			}{{action.BarAction, 4}, {action.BarMove, 2}} {
				if got, speeds := r.s.BarState(r.y, tc.bar); got != tc.want || len(speeds) != 0 {
					t.Errorf("real Y %s %v %v, want %v", tc.bar, got, speeds, tc.want)
				}
			}
			// O primeiro ato da nova batalha custa a própria velocidade
			// nas duas barras. As diferenças anteriores devem sobreviver.
			if _, err := r.s.CancelAction(r.pz, other.GetID()); err != nil {
				t.Fatal(err)
			}
			r.s.SetRollSource(fixedSource{face: 9})
			next := attackOn(r.y)
			next.Move = dashBy(r.y).Move
			r.enqueue(t, r.py, next)
			if _, err := r.s.PullAction(next.GetID()); err != nil {
				t.Fatal(err)
			}
			closeRoundWhenNoActionCanPay(t, r.s)
			if row := charView(t, r.s.PlayerBarsView(r.pz, nil), r.y); row.Action.Carry != 1 || row.Move.Carry != 9 {
				t.Errorf("following round Y %v/%v, want 1/9", row.Action.Carry, row.Move.Carry)
			}
		})
	}
}
