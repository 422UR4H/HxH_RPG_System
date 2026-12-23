package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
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
