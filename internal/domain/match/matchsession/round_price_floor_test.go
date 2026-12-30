package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestPriceFloorCadence(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		price                     int
		control, idle, continuous bool
	}{
		{name: "book", price: 10},
		{name: "standing still", price: 10, idle: true},
		{name: "continuous queue", price: 10, continuous: true},
		{name: "waiting in queue with control", price: 4, control: true, continuous: true},
		{name: "standing still with control", price: 4, control: true, idle: true, continuous: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			chars := append(slices.Clone(f.chars), f.npc)
			owners := append(slices.Clone(f.players), f.master)
			speeds := []int{1, 10, 12, 13}
			if tc.control {
				// O quinto declarante é o único exatamente no piso e baixa o preço de 10 para 4.
				extra := uuid.New()
				if err := f.s.AddNPC(extra, buildPlainSheet(t), f.master); err != nil {
					t.Fatal(err)
				}
				chars = append(chars, extra)
				owners = append(owners, f.master)
				speeds = append(speeds, 4)
			}
			if tc.idle {
				// A passiva de A cai de 11 para 1. Só há declaração nos rounds em que age.
				weak := effectOf(chars[0], statuseffect.KindWeakened, statuseffect.Params{Penalty: 10})
				weak.Aptitude = statuseffect.AptitudePhysical
				changeStatus(f.s, chars[0], weak)
			}
			enqueue := func(i int) *action.Action {
				t.Helper()
				a := bareAction(chars[i])
				if err := f.s.EnqueueAction(owners[i], a); err != nil {
					t.Fatal(err)
				}
				if delta := speeds[i] - a.Speed.Result; delta != 0 {
					edit := conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: delta})
					if _, err := f.s.ApplyMasterAction(edit, f.master); err != nil {
						t.Fatal(err)
					}
				}
				if a.Speed.Result != speeds[i] {
					t.Fatalf("actor %d, speed got %d want %d", i, a.Speed.Result, speeds[i])
				}
				return a
			}
			pending := make([]*action.Action, len(chars))
			var played []int
			for r := 1; r <= 2*tc.price; r++ {
				turns := make([]int, len(chars))
				carry, _ := f.s.BarState(chars[0], action.BarAction)
				for i, a := range pending {
					if a == nil {
						if i != 0 || !tc.idle || carry+float64(speeds[i]) >= float64(tc.price) {
							pending[i] = enqueue(i)
						}
					} else if !f.s.IsQueued(a.GetID()) || a.Speed.Result != speeds[i] {
						t.Fatalf("round %d: missing or changed actor %d", r, i)
					}
				}
				if got := f.s.BarsView(true).Provisional[action.BarAction]; got != tc.price {
					t.Fatalf("round %d: provisional price %d, want %d", r, got, tc.price)
				}
				for turn := 0; ; turn++ {
					if turn > 40 {
						t.Fatal("unexpected number of actions")
					}
					tr, err := f.s.OpenNextAction()
					if err != nil {
						t.Fatal(err)
					}
					if tr.NoActionCanPay {
						break
					}
					if tr.Opened == nil {
						t.Fatal("missing turn")
					}
					a := tr.Opened.ActionRef()
					i := slices.Index(chars, a.GetActorID())
					if i < 0 || pending[i] == nil || pending[i].GetID() != a.GetID() || a.Speed.Result != speeds[i] {
						t.Fatalf("bad opening, actor %d", i)
					}
					if r == 1 && turn == 0 && i != 3 {
						t.Fatalf("first actor %d, want D", i)
					}
					turns[i]++
					pending[i] = nil
					if i == 0 {
						played = append(played, r)
					}
					if tc.continuous && (i != 0 || !tc.idle) {
						pending[i] = enqueue(i)
					}
				}
				for i, speed := range speeds[1:] {
					// Com a fila sempre alimentada, o troco também compra ações.
					want := 1
					if tc.continuous {
						want = r*speed/tc.price - (r-1)*speed/tc.price
					}
					if turns[i+1] != want {
						t.Fatalf("round %d: actor %d took %d turns, want %d", r, i+1, turns[i+1], want)
					}
				}
				if got := f.s.RoundPrices()[action.BarAction]; got != tc.price {
					t.Fatalf("round %d: frozen price %d, want %d", r, got, tc.price)
				}
				if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
					t.Fatal(err)
				}
				after, _ := f.s.BarState(chars[0], action.BarAction)
				if want := float64(r % tc.price); after != want {
					t.Errorf("round %d: carry %.1f, want %.1f", r, after, want)
				}
			}
			if want := []int{tc.price, 2 * tc.price}; !slices.Equal(played, want) {
				t.Errorf("A acted in rounds %v, want %v", played, want)
			}
		})
	}
}

func TestPriceFloorForFeintView(t *testing.T) {
	for _, tc := range []struct{ move, shown int }{{3, 13}, {4, 4}} {
		r := newDuelRig(t, enum.Race)
		r.s.SetRollSource(&scriptedFaces{faces: []int{8, 9, 1, tc.move - 1, 6, 6, 6, 7}})
		a := fakeAttack(r.x, r.y)
		a.Move = dashBy(r.x).Move
		r.enqueue(t, r.px, a)
		other := r.enqueue(t, r.py, dashBy(r.y))
		if a.Move.FinalSpeed != tc.move || other.Move.FinalSpeed != 13 {
			t.Fatalf("move speeds %d, %d", a.Move.FinalSpeed, other.Move.FinalSpeed)
		}
		mustOpen(t, r.s)
		// A imitação entra na conta de quem não percebeu a finta só se atingir o piso 4.
		view := r.s.PlayerBarsView(r.pz, func(uuid.UUID) bool { return true })
		if got := view.Prices[action.BarMove]; got != tc.shown {
			t.Errorf("imitated move %d: shown price %d, want %d", tc.move, got, tc.shown)
		}
		if got := r.s.RoundPrices()[action.BarMove]; got != 13 {
			t.Errorf("real price %d, want 13", got)
		}
	}
}

func TestLateDeclarationReplacesPassiveCreditButNotFrozenPrice(t *testing.T) {
	for _, tc := range []struct {
		name             string
		price, act, move int
		faces            []int
	}{
		{"slower than passive", 12, 10, 8, []int{5, 5, 4, 4}},
		{"faster than passive", 16, 14, 12, []int{7, 7, 6, 6}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, tc.price/2)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			// A primeira abertura fixa o mesmo preço nas duas barras. A terceira ficha fica sem declarar.
			for _, a := range []*action.Action{bareAction(f.chars[0]), dashBy(f.chars[0])} {
				mustEnqueue(t, f.s, f.players[0], a)
			}
			mustOpen(t, f.s)
			late := f.chars[1]
			f.s.SetRollSource(&scriptedFaces{faces: tc.faces})
			a := mustEnqueue(t, f.s, f.players[1], bareAction(late))
			m := mustEnqueue(t, f.s, f.players[1], dashBy(late))
			if a.Speed.Result != tc.act || m.Move.FinalSpeed != tc.move {
				t.Fatalf("late speeds = %d and %d", a.Speed.Result, m.Move.FinalSpeed)
			}
			view := f.s.BarsView(true)
			if view.Prices[action.BarAction] != tc.price || view.Prices[action.BarMove] != tc.price || len(view.Provisional) != 0 {
				t.Fatalf("prices after late entries: frozen %v, provisional %v", view.Prices, view.Provisional)
			}
			closeRoundWhenNoActionCanPay(t, f.s)
			if !f.s.IsQueued(a.GetID()) || !f.s.IsQueued(m.GetID()) {
				t.Fatal("both late entries should still be queued")
			}
			next := f.s.BarsView(true).Provisional
			for bar, want := range map[action.Bar]int{action.BarAction: tc.act, action.BarMove: tc.move} {
				carry, _ := f.s.BarState(late, bar)
				idle, _ := f.s.BarState(f.chars[2], bar)
				if carry != float64(want) || idle != 11 || next[bar] != want {
					t.Errorf("%v: late carry %v, undeclared carry %v, next price %d, want %d, 11, %d",
						bar, carry, idle, next[bar], want, want)
				}
			}
		})
	}
}

func TestLateDeclarationPricesOnlyTheUnfrozenBar(t *testing.T) {
	for _, tc := range []struct {
		name             string
		first, late      func(uuid.UUID) *action.Action
		frozen, unpriced action.Bar
	}{
		{"first move", bareAction, dashBy, action.BarAction, action.BarMove},
		{"first action", dashBy, bareAction, action.BarMove, action.BarAction},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, 5)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			mustEnqueue(t, f.s, f.players[0], tc.first(f.chars[0]))
			mustOpen(t, f.s)
			f.s.SetRollSource(&scriptedFaces{faces: []int{6}})
			late := mustEnqueue(t, f.s, f.players[1], tc.late(f.chars[1]))
			view := f.s.BarsView(true)
			if len(view.Prices) != 1 || view.Prices[tc.frozen] != 10 ||
				len(view.Provisional) != 1 || view.Provisional[tc.unpriced] != 12 {
				t.Fatalf("prices after late entry: frozen %v, provisional %v", view.Prices, view.Provisional)
			}
			opened := mustOpen(t, f.s)
			prices := f.s.RoundPrices()
			if opened == nil || opened.ActionRef().GetID() != late.GetID() ||
				prices[tc.unpriced] != 12 || prices[tc.frozen] != 10 {
				t.Fatalf("late entry did not open at its price: %v", prices)
			}
		})
	}
}

func TestIdleSpeedDoesNotSetPriceOrRollDice(t *testing.T) {
	f := newChainFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	id := f.chars[0]
	weak := effectOf(id, statuseffect.KindWeakened, statuseffect.Params{Penalty: 10})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(f.s, id, weak)
	if err := f.s.EnqueueAction(f.players[1], bareAction(f.chars[1])); err != nil {
		t.Fatal(err)
	}
	rolls := f.src.rolls
	mustOpen(t, f.s)
	if got := f.s.RoundPrices()[action.BarAction]; got != 10 {
		t.Fatalf("price includes idle character: %d, want 10", got)
	}
	if tr, err := f.s.OpenNextAction(); err != nil || !tr.NoActionCanPay {
		t.Fatalf("unexpected turn %v, %v", tr, err)
	}
	if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.BarState(id, action.BarAction); got != 1 {
		t.Errorf("carry %v, want 1", got)
	}
	if got, _ := f.s.BarState(id, action.BarMove); got != 0 {
		t.Errorf("unpriced move carry %v", got)
	}
	if f.src.rolls != rolls {
		t.Errorf("unexpected dice %d", f.src.rolls-rolls)
	}
}

func TestIdleSpeedReadsEachSkillOnTheSheet(t *testing.T) {
	f := newSkillTestFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	id := f.chars[0]
	f.raise(t, id, enum.Brake)
	// Sem declaração, Lento sozinho não cria uma rolagem para aplicar a desvantagem.
	changeStatus(f.s, id, slowedOf(id, 1))
	src := &countingSource{face: 1}
	f.s.SetRollSource(src)
	// Os preços altos isolam o limite da ficha nas duas barras.
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		f.s.GetActiveRound().FreezePrice(bar, 100)
	}
	if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
		t.Fatal(err)
	}
	if src.rolls != 0 {
		t.Fatalf("rolled %d dice for passive credit", src.rolls)
	}
	for bar, skill := range map[action.Bar]enum.SkillName{action.BarAction: enum.Legerity, action.BarMove: enum.Brake} {
		value, err := f.sheets[id].GetValueForTestOfSkill(skill)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := f.s.BarState(id, bar); got != float64(value+11) {
			t.Errorf("bar %v carry %v, want %v", bar, got, value+11)
		}
	}
}

func TestIdleCreditUsesNextActionAcrossBothBars(t *testing.T) {
	f := newSkillTestFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	a, b := f.chars[0], f.chars[1]
	// Combinada 3/1 tem chave 1. A ação simples de chave 2 vem antes dela.
	for _, tc := range []struct {
		owner uuid.UUID
		act   *action.Action
		speed int
	}{
		{f.players[0], attackMoveBy(a, b), 3},
		{f.players[0], bareAction(a), 2},
		{f.players[1], bareAction(b), 16},
	} {
		if err := f.s.EnqueueAction(tc.owner, tc.act); err != nil {
			t.Fatal(err)
		}
		edit := conditionOn(tc.act.GetID(), action.FieldSpeed, action.RollCondition{Modifier: tc.speed - tc.act.Speed.Result})
		if tc.act.Move != nil {
			edit.Conditions = append(edit.Conditions, action.ConditionEdit{Field: action.FieldMoveSpeed, Condition: action.RollCondition{Modifier: 1 - tc.act.Move.FinalSpeed}})
		}
		if _, err := f.s.ApplyMasterAction(edit, f.master); err != nil {
			t.Fatal(err)
		}
	}
	mustOpen(t, f.s)
	if got := f.s.RoundPrices()[action.BarAction]; got != 16 {
		t.Fatalf("price %d, want 16", got)
	}
	if tr, err := f.s.OpenNextAction(); err != nil || !tr.NoActionCanPay {
		t.Fatalf("unexpected opening %v %v", tr, err)
	}
	if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.BarState(a, action.BarAction); got != 2 {
		t.Errorf("action credit %v, want 2", got)
	}
	if got, _ := f.s.BarState(a, action.BarMove); got != 1 {
		t.Errorf("move credit %v, want 1", got)
	}
}
