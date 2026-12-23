package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// Um round novo começa sem velocidade gasta em barra nenhuma. Uma velocidade velha contaria como
// ação já paga e negaria ao personagem a primeira ação dele no round.
func TestNewRoundStartsWithNoSpeedSpent(t *testing.T) {
	t.Run("scene change in the middle of a battle", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.enqueue(t, r.px, presetAttack(r.x, [2]int{1, 1}, r.z))
		mustOpenNext(t, r.s)
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := r.s.ChangeScene(enum.Roleplay, "", matchsession.SceneClose{}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.s.SetRoundMode(enum.Race); err != nil {
			t.Fatal(err)
		}
		if _, speeds := r.s.BarState(r.x, action.BarAction); len(speeds) != 0 {
			t.Errorf("speeds = %v, want none", speeds)
		}
		r.enqueue(t, r.px, presetAttack(r.x, [2]int{1, 1}, r.z))
		if tr, err := r.s.OpenNextAction(); err != nil || tr.Opened == nil {
			t.Errorf("first action of the new battle did not open (err %v)", err)
		}
	})
	// O escape fechado cobra a barra de movimento num round em que ninguém se deslocou, e a barra
	// nunca ganhou preço.
	t.Run("escape charged a bar that never priced", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.enqueue(t, r.px, presetAttack(r.x, [2]int{1, 1}, r.y))
		mustOpenNext(t, r.s)
		r.attach(t, r.py, reactionBy(r.y, r.s.GetActiveRound().CurrentTurn().ActionRef().GetID(), action.ReactClosedEscape))
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		if _, err := r.s.CloseRound(); err != nil {
			t.Fatal(err)
		}
		if _, speeds := r.s.BarState(r.y, action.BarMove); len(speeds) != 0 {
			t.Errorf("speeds = %v, want none", speeds)
		}
		r.s.SetRollSource(fixedSource{face: 8})
		r.enqueue(t, r.py, dashBy(r.y))
		if tr, err := r.s.OpenNextAction(); err != nil || tr.Opened == nil {
			t.Errorf("first move of the new round did not open (err %v)", err)
		}
	})
}

// A troca de cena no meio da batalha mantém cada barra como estava: a sobra ou a dívida de quem
// agiu vira o saldo dele, e quem não agiu segue com o que tinha.
func TestSceneChangeKeepsTheBars(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.status(t, r.x).ActionBar.Balance = 3
	r.status(t, r.z).ActionBar.Balance = -2
	r.enqueue(t, r.px, presetAttack(r.x, [2]int{1, 1}, r.z))
	r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.z))
	mustOpenNext(t, r.s)
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	before := map[uuid.UUID]float64{}
	acted := false
	for _, c := range r.s.BarsViewFor(true, func(uuid.UUID) bool { return true }).Characters {
		before[c.CharacterID] = c.Action.Carry
		if len(c.Action.Acted) > 0 {
			price, _ := r.s.GetActiveRound().Price(action.BarAction)
			before[c.CharacterID] = min(service.BarEconomy{}.Balance(c.Action.Carry, c.Action.Acted, price), float64(price))
			acted = acted || before[c.CharacterID] != c.Action.Carry
		}
	}
	if !acted {
		t.Fatal("setup: someone must have acted with something left to pay or to spend")
	}
	if _, _, _, err := r.s.ChangeScene(enum.Battle, "", matchsession.SceneClose{}); err != nil {
		t.Fatal(err)
	}
	for id, want := range before {
		if got, speeds := r.s.BarState(id, action.BarAction); got != want || len(speeds) != 0 {
			t.Errorf("bar of %v = %v with speeds %v, want balance %v and none", id, got, speeds, want)
		}
	}
}
