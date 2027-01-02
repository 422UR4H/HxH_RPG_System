package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

func editCheck(t *testing.T, s *matchsession.MatchSession, a *action.Action, field action.ConditionField, cond action.RollCondition) {
	t.Helper()
	if _, err := s.ApplyMasterAction(conditionOn(a.GetID(), field, cond), uuid.New()); err != nil {
		t.Fatal(err)
	}
}

func TestBattleEndKeepsRolledSpeedAndAppliesNewStatus(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	src := &countingSource{face: 8}
	r.s.SetRollSource(src)
	a := presetAttack(r.x, [2]int{3, 4}, r.y)
	a.Move = dashBy(r.x).Move
	r.enqueue(t, r.px, a)
	setMode(t, r.s, enum.Free)
	before := src.rolls
	editCheck(t, r.s, a, action.FieldHit, action.RollCondition{Modifier: 1})
	if a.Speed.Result != 16 || a.Move.FinalSpeed != 16 || src.rolls != before {
		t.Fatalf("after hit edit: speed %d, move %d, new dice %d", a.Speed.Result, a.Move.FinalSpeed, src.rolls-before)
	}

	// Lento pede um dado a mais em cada teste. O pior par passa a ser 8 e 5.
	src.face = 5
	changeStatus(r.s, r.x, slowedOf(r.x, 1))
	if a.Speed.Result != 13 || a.Move.FinalSpeed != 13 || src.rolls != before+2 {
		t.Fatalf("slowed: speed %d, move %d, new dice %d", a.Speed.Result, a.Move.FinalSpeed, src.rolls-before)
	}
	editCheck(t, r.s, a, action.FieldSpeed, action.RollCondition{Modifier: 2})
	opened := mustOpen(t, r.s).ActionRef()
	if opened.Speed.Result != 15 || opened.Move.FinalSpeed != 13 || opened.OrderSpeed() != 13 || src.rolls != before+2 {
		t.Fatalf("opened: speed %d, move %d, order %d, new dice %d", opened.Speed.Result, opened.Move.FinalSpeed, opened.OrderSpeed(), src.rolls-before)
	}
}

func TestBattleEndKeepsPureMovementAndDropsFeint(t *testing.T) {
	for _, tc := range []struct {
		category enum.MoveCategory
		speed    int
		dice     []int
	}{
		{enum.Shift, 11, nil},
		{enum.Dash, 16, []int{8, 8}},
	} {
		t.Run(string(tc.category), func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.s.SetRollSource(fixedSource{face: 8})
			feint := r.enqueue(t, r.py, fakeAttack(r.y, r.x))
			move := dashBy(r.x)
			move.Move.Category = tc.category
			r.enqueue(t, r.px, move)
			setMode(t, r.s, enum.Free)
			if drops := r.s.TakeBattleFeints(); len(drops) != 1 || drops[0].GetID() != feint.GetID() || r.s.IsQueued(feint.GetID()) {
				t.Fatalf("unexpected feint cancellation: %v", drops)
			}
			editCheck(t, r.s, move, action.FieldMoveSpeed, action.RollCondition{Modifier: 1})
			opened := mustOpen(t, r.s).ActionRef()
			if opened.GetID() != move.GetID() || opened.Speed.Result != 0 || !opened.Speed.Attempts.IsEmpty() ||
				opened.Move.FinalSpeed != tc.speed+1 || !slices.Equal(opened.Move.Speed.Attempts.Primary, tc.dice) {
				t.Fatalf("opened: speed %+v, move %+v", opened.Speed, opened.Move)
			}
		})
	}
}

func TestChargedSpeedAfterModeChange(t *testing.T) {
	for _, tc := range []struct {
		name     string
		from, to enum.RoundMode
		speed    int
		paid     []int
	}{
		{"rolled", enum.Race, enum.Free, 10, nil},
		{"passive", enum.Free, enum.Race, 11, []int{11}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			setMode(t, f.s, tc.from)
			a := attackOn(f.chars[0], f.chars[1])
			// Carga 10 contra CD 20. A falta de 10 abre a Guarda e força a releitura ao abrir.
			spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Charge), ChargePoints: []*int{intp(10)}}
			if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
				t.Fatal(err)
			}
			before := f.src.rolls
			setMode(t, f.s, tc.to)
			if a.Speed.Result != tc.speed || a.OrderSpeed() != tc.speed-10 {
				t.Fatalf("queued: speed %d, order %d", a.Speed.Result, a.OrderSpeed())
			}
			f.src.face = 1
			opened := mustOpen(t, f.s).ActionRef()
			if !hasOpenGuard(f, a.GetActorID()) {
				t.Fatal("the failed charge should open the guard")
			}
			if opened.Speed.Result != tc.speed || opened.Chain.StrikeSpeed != tc.speed || f.src.rolls != before {
				t.Fatalf("opened: speed %d, strike %d, new dice %d", opened.Speed.Result, opened.Chain.StrikeSpeed, f.src.rolls-before)
			}
			if _, paid := f.s.BarState(a.GetActorID(), action.BarAction); !slices.Equal(paid, tc.paid) {
				t.Fatalf("paid %v, want %v", paid, tc.paid)
			}
		})
	}
}
