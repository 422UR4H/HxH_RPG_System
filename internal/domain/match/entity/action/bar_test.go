package action_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

func attackOnly(speed int) *action.Action {
	return action.NewAction(uuid.New(), nil, uuid.Nil, nil,
		action.ActionSpeed{RollCheck: action.RollCheck{Result: speed}},
		nil, nil, &action.Attack{}, nil, nil, nil, nil)
}

func moveOnly(speed int) *action.Action {
	return action.NewAction(uuid.New(), nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, &action.Move{Category: enum.Dash, FinalSpeed: speed}, nil, nil, nil, nil, nil)
}

// moveWithActionSpeed é um movimento PURO que ainda assim carrega um resultado de actionSpeed.
// MatchSession.deriveSpeeds não preenche mais esse resultado num movimento puro (D1, 2026-11-06),
// mas uma action ainda pode trazê-lo por construção (um teste, uma linha gravada antes) — e
// SpeedOn não pode deixá-lo vazar para a barra de ação, que essa action não cobra.
func moveWithActionSpeed(moveSpeed, actionSpeed int) *action.Action {
	return action.NewAction(uuid.New(), nil, uuid.Nil, nil,
		action.ActionSpeed{RollCheck: action.RollCheck{Result: actionSpeed}},
		nil, &action.Move{Category: enum.Dash, FinalSpeed: moveSpeed}, nil, nil, nil, nil, nil)
}

func combined(actionSpeed, moveSpeed int) *action.Action {
	return action.NewAction(uuid.New(), nil, uuid.Nil, nil,
		action.ActionSpeed{RollCheck: action.RollCheck{Result: actionSpeed}},
		nil, &action.Move{Category: enum.Dash, FinalSpeed: moveSpeed},
		&action.Attack{}, nil, nil, nil, nil)
}

func TestAction_Bars(t *testing.T) {
	tests := []struct {
		name string
		a    *action.Action
		want []action.Bar
	}{
		{"an attack pays from the action bar", attackOnly(10), []action.Bar{action.BarAction}},
		{"a movement pays from the move bar", moveOnly(10), []action.Bar{action.BarMove}},
		{
			"an investida is ONE action that pays from both",
			combined(25, 5),
			[]action.Bar{action.BarAction, action.BarMove},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.a.Bars()
			if len(got) != len(tt.want) {
				t.Fatalf("Bars() = %v, want %v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("Bars()[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}

	t.Run("an action with nothing in it still pays from the action bar", func(t *testing.T) {
		a := action.NewAction(uuid.New(), nil, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, nil)
		if bars := a.Bars(); len(bars) != 1 || bars[0] != action.BarAction {
			t.Errorf("Bars() = %v, want just the action bar — never an empty set, or it would be unschedulable", bars)
		}
	})
}

func TestAction_SpeedOn(t *testing.T) {
	t.Run("each bar reads its own speed", func(t *testing.T) {
		a := combined(25, 5)
		if got := a.SpeedOn(action.BarAction); got != 25 {
			t.Errorf("SpeedOn(action) = %d, want 25", got)
		}
		if got := a.SpeedOn(action.BarMove); got != 5 {
			t.Errorf("SpeedOn(move) = %d, want 5", got)
		}
	})

	t.Run("a bar the action does not charge reads zero", func(t *testing.T) {
		if got := attackOnly(10).SpeedOn(action.BarMove); got != 0 {
			t.Errorf("SpeedOn(move) = %d, want 0 — this action does not move", got)
		}
	})

	t.Run("a pure movement reads zero on the action bar even carrying an actionSpeed", func(t *testing.T) {
		// The actionSpeed result is there (built in, not derived — see moveWithActionSpeed) and
		// it must not leak onto a clock this action never charges. Letting 19 through would put a number
		// into the action bar's price and average for a character who did not act on it.
		a := moveWithActionSpeed(7, 19)
		if got := a.SpeedOn(action.BarAction); got != 0 {
			t.Errorf("SpeedOn(action) = %d, want 0 — a pure movement does not charge the action bar", got)
		}
		if got := a.SpeedOn(action.BarMove); got != 7 {
			t.Errorf("SpeedOn(move) = %d, want 7", got)
		}
	})
}

func TestAction_ChargesActionBar(t *testing.T) {
	if moveOnly(5).ChargesActionBar() {
		t.Error("a pure move must not charge the action bar")
	}
	if !attackOnly(5).ChargesActionBar() || !combined(5, 5).ChargesActionBar() {
		t.Error("an attack and a combined action charge the action bar")
	}
	closed := moveOnly(5)
	closed.ReactionKind = action.ReactClosedEscape
	if closed.ChargesActionBar() {
		t.Error("a closed escape is move-only")
	}
}

func TestAction_OrderSpeed(t *testing.T) {
	if got := moveOnly(20).OrderSpeed(); got != 20 {
		t.Errorf("pure move = %d, want its moveSpeed 20", got)
	}
	if got := attackOnly(15).OrderSpeed(); got != 15 {
		t.Errorf("attack = %d, want 15", got)
	}
	if got := combined(15, 20).OrderSpeed(); got != 15 {
		t.Errorf("combined = %d, want the lower, 15", got)
	}
	if got := combined(30, 20).OrderSpeed(); got != 20 {
		t.Errorf("combined = %d, want the lower, 20", got)
	}
	none := attackOnly(9)
	none.ReactionKind = action.ReactNothing
	if got := none.OrderSpeed(); got != 0 {
		t.Errorf("no bars = %d, want 0", got)
	}
}

func TestBarsMoveWithChainTestChargesActionBar(t *testing.T) {
	withMove := moveOnly(10)
	withMove.Chain.Tests = 1
	got := withMove.Bars()
	if len(got) != 2 || got[0] != action.BarAction || got[1] != action.BarMove {
		t.Errorf("move + chain test: got %v", got)
	}
	testOnly := attackOnly(5)
	testOnly.Attack = nil
	testOnly.Chain.Tests = 1
	got = testOnly.Bars()
	if len(got) != 1 || got[0] != action.BarAction {
		t.Errorf("chain test only: got %v", got)
	}
}
