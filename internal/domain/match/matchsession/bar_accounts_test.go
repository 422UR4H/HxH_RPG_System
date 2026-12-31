package matchsession_test

import (
	"fmt"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Enquanto duas imitações esperam, Z declara e abre outra a cada round.
// A consulta e a finta nova não precisam refazer as esperas anteriores.
// Revelar cada uma das antigas ainda precisa de todas essas esperas.
func TestOverlappingFeintsAdvanceOncePerRound(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("reverse_%t", reverse), func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			move := func(actor, owner uuid.UUID) *action.Action {
				t.Helper()
				r.s.SetRollSource(fixedSource{face: 5})
				a := fakeAttack(actor, r.z)
				a.Attack, a.Move = nil, dashBy(actor).Move
				r.enqueue(t, owner, a)
				if _, err := r.s.ApplyMasterAction(conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: -10}), r.pz); err != nil {
					t.Fatal(err)
				}
				return a
			}
			x, y := move(r.x, r.px), move(r.y, r.py)
			r.s.SetRollSource(fixedSource{face: 9})
			z := attackOn(r.z)
			z.Move = dashBy(r.z).Move
			r.enqueue(t, r.pz, z)
			closeRoundWhenNoActionCanPay(t, r.s)

			first, second := r.x, r.y
			fresh := func() {
				t.Helper()
				a := fakeAttack(r.z, first)
				first, second = second, first // o elo anterior não acrescenta margem
				a.Attack, a.Move = nil, dashBy(r.z).Move
				r.enqueue(t, r.pz, a)
				if opened := mustOpen(t, r.s); opened == nil || opened.ActionRef().GetID() != a.GetID() {
					t.Fatal("the new feint did not open")
				}
				if p := r.s.PlayerBarsView(r.px, nil).Prices; p[action.BarAction] != 1 || p[action.BarMove] != 18 {
					t.Fatalf("hidden prices %v, want 1/18", p)
				}
				mustCloseOpenTurn(t, r.s)
				if p := r.s.PlayerBarsView(r.px, nil).Prices; p[action.BarAction] != 18 || p[action.BarMove] != 1 {
					t.Fatalf("revealed prices %v, want 18/1", p)
				}
				closeRoundWhenNoActionCanPay(t, r.s)
				if !r.s.IsQueued(x.GetID()) || !r.s.IsQueued(y.GetID()) {
					t.Fatal("stalled imitation opened")
				}
			}
			view := func() { r.s.PlayerBarsView(r.pz, nil) }
			firstView, firstRound := testing.AllocsPerRun(4, view), testing.AllocsPerRun(2, fresh)
			for range 12 {
				fresh()
			}
			if n := testing.AllocsPerRun(4, view); n > 2*firstView {
				t.Errorf("allocations per view grew with elapsed rounds: %.0f to %.0f", firstView, n)
			}
			if n := testing.AllocsPerRun(2, fresh); n > 2*firstRound {
				t.Errorf("allocations per fresh feint grew with elapsed rounds: %.0f to %.0f", firstRound, n)
			}

			check := func(a, b *action.Action, wantA, wantB barPair) {
				t.Helper()
				v := r.s.PlayerBarsView(r.pz, nil)
				for q, want := range map[*action.Action]barPair{a: wantA, b: wantB} {
					c := charView(t, v, q.GetActorID())
					if got := (barPair{c.Action.Carry, c.Move.Carry}); got != want {
						t.Errorf("carry %v, want %v", got, want)
					}
				}
			}
			if reverse {
				x, y = y, x
			}
			// Enquanto sobra uma imitação, ela fixa o movimento em 1.
			// Sem as duas, só o primeiro round cobrou movimento, a 18.
			hidden, revealed := barPair{18, 0}, barPair{0, 1}
			check(x, y, hidden, hidden)
			for i, a := range []*action.Action{x, y} {
				if _, err := r.s.ApplyMasterAction(conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 3}), r.pz); err != nil {
					t.Fatal(err)
				}
				if _, err := r.s.PullAction(a.GetID()); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					check(x, y, hidden, hidden)
				} else {
					check(x, y, revealed, hidden)
				}
				mustCloseOpenTurn(t, r.s)
				if i == 0 {
					check(x, y, revealed, hidden)
				} else {
					check(x, y, barPair{0, 18}, barPair{0, 18})
				}
			}
		})
	}
}

type barPair struct{ action, move float64 }

// O primeiro elo abre em 14 para o dono e em 19 para o terceiro. A
// segunda finta chega devendo 2 só na conta do dono. Como as duas
// prioridades ficaram negativas, Owed é o que limita o próximo atraso.
func TestLateFeintDebtComesFromEachReadersPreviousLink(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 8})
	r.enqueue(t, r.py, bareAction(r.y))
	closeRoundWhenNoActionCanPay(t, r.s)
	for _, tc := range []struct {
		target uuid.UUID
		faces  []int
	}{{r.y, []int{1, 2}}, {r.z, []int{9, 10}}} {
		r.s.SetRollSource(&scriptedFaces{faces: tc.faces})
		a := r.enqueue(t, r.px, fakeAttack(r.x, tc.target))
		r.s.GetActiveRound().FreezePrice(action.BarAction, 40)
		if _, err := r.s.PullAction(a.GetID()); err != nil {
			t.Fatal(err)
		}
		mustCloseOpenTurn(t, r.s)
		if _, err := r.s.CloseRound(); err != nil {
			t.Fatal(err)
		}
	}
	r.s.SetRollSource(&scriptedFaces{faces: []int{9, 10}})
	r.enqueue(t, r.px, attackOn(r.x, r.y))
	r.s.SetRollSource(fixedSource{face: 9})
	r.enqueue(t, r.px, attackOn(r.x, r.y))
	r.s.GetActiveRound().FreezePrice(action.BarAction, 40)
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		player uuid.UUID
		want   float64
	}{{r.px, -29}, {r.pz, -23}} {
		row := charView(t, r.s.PlayerBarsView(tc.player, nil), r.x)
		if row.Action.Carry != tc.want {
			t.Errorf("carry %g, want %g", row.Action.Carry, tc.want)
		}
	}
}

// A primeira finta passou um round sozinha antes da segunda chegar.
// Cancelar uma ou removê-la por status não pode invalidar o saldo da
// outra. O desfazer recupera a mesma identidade, inclusive o passado.
func TestOverlappingFeintsOnlyUndoTheRevealedWait(t *testing.T) {
	for _, removeFirst := range []bool{false, true} {
		for _, restore := range []bool{false, true} {
			t.Run(fmt.Sprintf("withdraw_first_%t/restore_%t", removeFirst, restore), func(t *testing.T) {
				r := newDuelRig(t, enum.Race)
				move := func(owner, actor uuid.UUID, face int) *action.Action {
					r.s.SetRollSource(fixedSource{face: face})
					a := fakeAttack(actor, r.z)
					a.Attack, a.Move = nil, dashBy(actor).Move
					return r.enqueue(t, owner, a)
				}
				wait := func() {
					r.s.GetActiveRound().FreezePrice(action.BarAction, 40)
					r.s.GetActiveRound().FreezePrice(action.BarMove, 40)
					if _, err := r.s.CloseRound(); err != nil {
						t.Fatal(err)
					}
				}
				for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
					r.status(t, r.y).BarFor(bar).SetCarry(-40, -40)
				}
				x := move(r.px, r.x, 3)
				wait()
				y := move(r.py, r.y, 4)
				wait()
				drop, keep, owner := y, x, r.py
				if removeFirst {
					drop, keep, owner = x, y, r.px
				}
				check := func(xKnown, yKnown bool) {
					t.Helper()
					v := r.s.PlayerBarsView(r.pz, nil)
					xWant, yWant := barPair{40, 12}, barPair{40, 8}
					if xKnown {
						xWant = barPair{12, 40}
					}
					if yKnown {
						yWant = barPair{8, 40}
					}
					for id, want := range map[uuid.UUID]barPair{r.x: xWant, r.y: yWant} {
						c := charView(t, v, id)
						if got := (barPair{c.Action.Carry, c.Move.Carry}); got != want {
							t.Errorf("carry %v, want %v", got, want)
						}
					}
				}
				check(false, false)
				if restore {
					id := drop.GetActorID()
					setEffects(r.s, id, kindOnly(id, statuseffect.KindStunned))
					drops := r.s.DropRefusedByStatus(id)
					check(false, false)
					setEffects(r.s, id)
					ok, refused := r.s.RestoreCancelledByStatus(drops)
					if len(ok) != 1 || len(refused) > 0 {
						t.Fatalf("restore %v, refused %v", ok, refused)
					}
				} else if _, err := r.s.CancelAction(owner, drop.GetID()); err != nil {
					t.Fatal(err)
				}
				check(false, false)
				if _, err := r.s.PullAction(keep.GetID()); err != nil {
					t.Fatal(err)
				}
				check(false, false)
				mustCloseOpenTurn(t, r.s)
				check(!removeFirst, removeFirst)
				if restore {
					if _, err := r.s.PullAction(drop.GetID()); err != nil {
						t.Fatal(err)
					}
					mustCloseOpenTurn(t, r.s)
					check(true, true)
				}
			})
		}
	}
}

func (r *duelRig) raiseIdleSkill(t *testing.T, name enum.SkillName, level int) {
	t.Helper()
	sheet, err := r.s.GetCharSheet(r.x)
	if err != nil {
		t.Fatal(err)
	}
	skill := sheet.GetPhysicalSkills()[name]
	for range level {
		xp := skill.GetNextLvlAggregateExp() - skill.GetExpPoints()
		if err := sheet.IncreaseExpForSkill(experience.NewUpgradeCascade(xp), name); err != nil {
			t.Fatal(err)
		}
	}
	if got := skill.GetValueForTest(); got != level {
		t.Fatalf("%s %d, want %d", name, got, level)
	}
}

// Ter uma reserva na ficha não dá ao ataque imitado a Ligeireza,
// nem ao movimento imitado a Aceleração, de quem só testou Finta.
func TestClosedDodgeReserveKeepsTheFeintSkill(t *testing.T) {
	for _, name := range []enum.SkillName{enum.Legerity, enum.Accelerate} {
		for level := range 3 {
			t.Run(fmt.Sprintf("%s_%d", name, level), func(t *testing.T) {
				r := newDuelRig(t, enum.Race)
				r.raiseIdleSkill(t, name, level)
				r.s.SetRollSource(&scriptedFaces{faces: []int{8, 8, 2, 3, 2, 2, 2}})
				hit := r.enqueue(t, r.py, attackOn(r.y, r.x))
				r.s.SetRollSource(fixedSource{face: 3})
				mustOpen(t, r.s)
				dodge := withSkills(dodgeTo(r.x, hit.GetID(), action.ReactClosedDodge), enum.Evasion)
				r.s.SetRollSource(&scriptedFaces{faces: []int{5, 5, 7, 7, 4, 4, 5, 5}})
				r.attach(t, r.px, dodge)
				if _, _, err := r.s.OpenReaction(dodge.GetID()); err != nil {
					t.Fatal(err)
				}
				closeRoundWhenNoActionCanPay(t, r.s)
				if !r.holdsOwnAct(t, r.x) {
					t.Fatal("missing reserve")
				}
				r.s.SetRollSource(fixedSource{face: 10})
				r.enqueue(t, r.py, attackMoveBy(r.y, r.z))
				mustOpen(t, r.s)
				r.s.SetRollSource(fixedSource{face: 4})
				a := fakeAttack(r.x, r.y)
				want := barPair{24, 40}
				if name == enum.Accelerate {
					a.Attack, a.Move = nil, dashBy(r.x).Move
					want = barPair{40, 8}
				}
				r.enqueue(t, r.px, a)
				if a.Speed.Result != 8 {
					t.Fatalf("feint speed %d, want 8", a.Speed.Result)
				}
				closeRoundWhenNoActionCanPay(t, r.s)
				c := charView(t, r.s.PlayerBarsView(r.pz, nil), r.x)
				if got := (barPair{c.Action.Carry, c.Move.Carry}); got != want {
					t.Errorf("carry %v, want %v", got, want)
				}
			})
		}
	}
}

// Se o autor perdeu a vez por status, a declaração que só chegou
// depois não recebe a margem. O desfazer oportuno conserva a sequência.
func TestReadersDiscardAnUnboundFeintInterruptedByStatus(t *testing.T) {
	for _, undo := range []bool{false, true} {
		t.Run(fmt.Sprintf("undo_%t", undo), func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.s.SetRollSource(&scriptedFaces{faces: []int{8, 9, 2, 3, 2, 2, 2}})
			r.enqueue(t, r.px, fakeAttack(r.x, r.y))
			r.s.SetRollSource(fixedSource{face: 3})
			mustOpen(t, r.s)
			mustCloseOpenTurn(t, r.s)
			stun := kindOnly(r.x, statuseffect.KindStunned)
			setEffects(r.s, r.x, stun)
			r.s.DropRefusedByStatus(r.x)
			if undo {
				setEffects(r.s, r.x)
				r.s.ResumeFeint(r.x, stun.ID)
			}
			if _, err := r.s.CloseRound(); err != nil {
				t.Fatal(err)
			}
			setEffects(r.s, r.x)
			r.s.SetRollSource(fixedSource{face: 4})
			r.enqueue(t, r.px, attackMoveBy(r.x, r.y))
			r.s.SetRollSource(fixedSource{face: 10})
			r.enqueue(t, r.py, attackMoveBy(r.y, r.z))
			mustOpen(t, r.s)
			price := 40
			if undo {
				price = 14
			}
			for _, p := range []map[action.Bar]int{r.s.RoundPrices(), r.s.PlayerBarsView(r.px, nil).Prices, r.s.PlayerBarsView(r.pz, nil).Prices} {
				if p[action.BarAction] != price || p[action.BarMove] != price {
					t.Errorf("prices %v, want %d/%d", p, price, price)
				}
			}
		})
	}
}
