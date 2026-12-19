package match_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/google/uuid"
)

func TestScope_AppliesToAny(t *testing.T) {
	a, b, z := uuid.New(), uuid.New(), uuid.New()

	t.Run("anyone applies to every set, including nobody in particular", func(t *testing.T) {
		s := match.ScopeAnyone()
		if !s.AppliesToAny(nil) || !s.AppliesToAny([]uuid.UUID{a}) || !s.AppliesToAny([]uuid.UUID{a, b}) {
			t.Fatal("ScopeAnyone must apply to every roll")
		}
	})

	t.Run("only X applies when X is among the targets", func(t *testing.T) {
		s := match.ScopeOnly(b)
		if !s.AppliesToAny([]uuid.UUID{b}) {
			t.Error("ScopeOnly must apply to its own target")
		}
		// Uma ação com vários alvos, entre eles o repelido, recebe o bônus (item 5).
		if !s.AppliesToAny([]uuid.UUID{z, b}) {
			t.Error("ScopeOnly must apply to a set that contains its target")
		}
		if s.AppliesToAny([]uuid.UUID{z}) {
			t.Error("ScopeOnly must not apply to a set without its target")
		}
		// A targeted modifier never applies to an untargeted roll.
		if s.AppliesToAny(nil) || s.AppliesToAny([]uuid.UUID{}) {
			t.Error("ScopeOnly must not apply to a roll with no target")
		}
	})

	t.Run("all but X is the closed dodge's reserve — everyone except the duel opponent", func(t *testing.T) {
		s := match.ScopeAllBut(a)
		if s.AppliesToAny([]uuid.UUID{a}) {
			t.Error("ScopeAllBut must not apply to the excluded target alone")
		}
		if !s.AppliesToAny([]uuid.UUID{b}) {
			t.Error("ScopeAllBut must apply to a third party")
		}
		if !s.AppliesToAny([]uuid.UUID{a, b}) {
			t.Error("ScopeAllBut must apply when some target is not the excluded one")
		}
		// No named target means nobody in particular, which is not the excluded one.
		if !s.AppliesToAny(nil) {
			t.Error("ScopeAllBut must apply to an untargeted roll")
		}
	})
}

func TestScope_KindAndIDRoundTripThroughScopeFrom(t *testing.T) {
	id := uuid.New()

	t.Run("anyone", func(t *testing.T) {
		s := match.ScopeAnyone()
		got := match.ScopeFrom(s.Kind(), s.ID())
		if got.Kind() != s.Kind() {
			t.Fatalf("expected kind %q, got %q", s.Kind(), got.Kind())
		}
		if !got.AppliesToAny(nil) {
			t.Error("round-tripped ScopeAnyone must still apply to everyone")
		}
	})

	t.Run("only", func(t *testing.T) {
		s := match.ScopeOnly(id)
		got := match.ScopeFrom(s.Kind(), s.ID())
		if got.Kind() != s.Kind() || got.ID() != s.ID() {
			t.Fatalf("expected kind %q id %s, got kind %q id %s", s.Kind(), s.ID(), got.Kind(), got.ID())
		}
		if !got.AppliesToAny([]uuid.UUID{id}) {
			t.Error("round-tripped ScopeOnly must still apply to its own target")
		}
	})

	t.Run("all but", func(t *testing.T) {
		s := match.ScopeAllBut(id)
		got := match.ScopeFrom(s.Kind(), s.ID())
		if got.Kind() != s.Kind() || got.ID() != s.ID() {
			t.Fatalf("expected kind %q id %s, got kind %q id %s", s.Kind(), s.ID(), got.Kind(), got.ID())
		}
		if got.AppliesToAny([]uuid.UUID{id}) {
			t.Error("round-tripped ScopeAllBut must still exclude its own target")
		}
	})

	t.Run("an unknown kind reads as anyone, the safe answer for a lost scope", func(t *testing.T) {
		got := match.ScopeFrom("garbage", id)
		if got.Kind() != match.ScopeAnyone().Kind() {
			t.Fatalf("expected unknown kind to read as anyone, got %q", got.Kind())
		}
		if !got.AppliesToAny(nil) {
			t.Error("an unknown kind must apply to everyone, like ScopeAnyone")
		}
	})
}

func TestModifierLedger_TotalsAreScopedByDimension(t *testing.T) {
	attacker := uuid.New()
	l := match.NewModifierLedger()
	// The duel reserve: actionSpeed, only against the attacker.
	l.Add(match.Modifier{
		Amount: 7, Applies: match.DimActionSpeed, Source: match.SourceSystem,
		Against: match.ScopeOnly(attacker), ExpiresAt: match.LifetimeNextOwnAct,
	})
	// The closed dodge reserve: dodge, against everyone but the attacker.
	l.Add(match.Modifier{
		Amount: 4, Applies: match.DimDodge, Source: match.SourceSystem,
		Against: match.ScopeAllBut(attacker), ExpiresAt: match.LifetimeNextOwnAct,
	})

	if got := l.TotalAmount(match.DimActionSpeed, []uuid.UUID{attacker}); got != 7 {
		t.Errorf("actionSpeed against the attacker = %d, want 7", got)
	}
	if got := l.TotalAmount(match.DimDodge, []uuid.UUID{attacker}); got != 0 {
		t.Errorf("dodge against the attacker = %d, want 0 — the reserve is for third parties", got)
	}
	third := uuid.New()
	if got := l.TotalAmount(match.DimDodge, []uuid.UUID{third}); got != 4 {
		t.Errorf("dodge against a third party = %d, want 4", got)
	}
	if got := l.TotalAmount(match.DimActionSpeed, []uuid.UUID{third}); got != 0 {
		t.Errorf("actionSpeed against a third party = %d, want 0 — the duel bonus is targeted", got)
	}
}

func TestModifierLedger_AdvanceTurn(t *testing.T) {
	l := match.NewModifierLedger()
	l.Add(match.Modifier{Amount: 1, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfTurn, Reason: "this turn"})
	l.Add(match.Modifier{Amount: 2, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeNextOwnAct, Reason: "own act"})
	l.Add(match.Modifier{Amount: 4, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfRound, Reason: "the round"})

	l.AdvanceTurn()
	l.AdvanceTurn()

	// end_of_turn morreu com o próprio turno; o do próprio ato não é do relógio da partida.
	if got := l.TotalAmount(match.DimActionSpeed, nil); got != 6 {
		t.Fatalf("after two turns = %d, want 6 (own-act 2 + round-scoped 4)", got)
	}
}

func ownAct(amount int) match.Modifier {
	return match.Modifier{Amount: amount, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeNextOwnAct}
}

func TestModifierLedger_SpendOwnAct(t *testing.T) {
	l := match.NewModifierLedger()
	l.Add(ownAct(3))
	l.Add(match.Modifier{Amount: 10, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfRound})
	l.Add(ownAct(-2))

	spent := l.SpendOwnAct()

	if got := spent.TotalAmount(match.DimActionSpeed, nil); got != 1 {
		t.Fatalf("spent total = %d, want 1 — the act reads every own-act entry (3 − 2)", got)
	}
	if got := len(spent.All()); got != 2 {
		t.Fatalf("spent entries = %d, want 2", got)
	}
	if got := l.TotalAmount(match.DimActionSpeed, nil); got != 10 {
		t.Fatalf("left total = %d, want 10 — only the end-of-round entry stays", got)
	}
	if l.HasOwnAct() {
		t.Fatal("no own-act entry may survive the spend")
	}
	if again := l.SpendOwnAct(); len(again.All()) != 0 {
		t.Fatal("a second act spends nothing")
	}
}

func TestModifierLedger_HasOwnAct(t *testing.T) {
	l := match.NewModifierLedger()
	if l.HasOwnAct() {
		t.Fatal("empty ledger has no own-act entry")
	}
	l.Add(match.Modifier{Amount: 1, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfRound})
	if l.HasOwnAct() {
		t.Fatal("an end-of-round entry is not an own-act entry")
	}
	l.Add(ownAct(1))
	if !l.HasOwnAct() {
		t.Fatal("expected the own-act entry to be live")
	}
}

func TestModifierLedger_CloseRaceRound(t *testing.T) {
	total := func(l *match.ModifierLedger) int { return l.TotalAmount(match.DimActionSpeed, nil) }

	t.Run("a free act keeps the entry, and the kept entry counts afresh next round", func(t *testing.T) {
		l := match.NewModifierLedger()
		l.AddEarned(ownAct(5), 1)
		l.MarkActed()
		if dropped := l.CloseRaceRound(true, 4); dropped {
			t.Fatal("he acted (a free act): the flow did not stop for him")
		}
		if total(&l) != 5 {
			t.Fatalf("total = %d, want 5", total(&l))
		}
		// Reset: no act in the next round, could act, ≥1 turn → drops.
		if dropped := l.CloseRaceRound(true, 1); !dropped {
			t.Fatal("the acted mark must reset at the round close")
		}
		if l.HasOwnAct() {
			t.Fatal("expected the entry to drop")
		}
	})

	t.Run("could not act keeps", func(t *testing.T) {
		l := match.NewModifierLedger()
		l.Add(ownAct(5))
		if dropped := l.CloseRaceRound(false, 3); dropped || total(&l) != 5 {
			t.Fatal("a round in which he could not act does not stop the flow for him")
		}
	})

	t.Run("no turn after the earning keeps (R3)", func(t *testing.T) {
		l := match.NewModifierLedger()
		l.AddEarned(ownAct(5), 3)
		if dropped := l.CloseRaceRound(true, 3); dropped || total(&l) != 5 {
			t.Fatal("earned on the round's last turn: he had no chance to act after it")
		}
		// Kept entry restarts from the round's start: next close with ≥1 turn drops.
		if dropped := l.CloseRaceRound(true, 1); !dropped || l.HasOwnAct() {
			t.Fatal("earned in the previous round, no act, could act, ≥1 turn → drops")
		}
	})

	t.Run("a turn after the earning, no act, could act → drops", func(t *testing.T) {
		l := match.NewModifierLedger()
		l.AddEarned(ownAct(5), 2)
		l.Add(match.Modifier{Amount: 10, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfRound})
		if dropped := l.CloseRaceRound(true, 3); !dropped {
			t.Fatal("expected the own-act entry to drop")
		}
		if total(&l) != 10 {
			t.Fatalf("total = %d, want 10 — other lifetimes are not this operation's", total(&l))
		}
	})

	t.Run("nothing to drop reports false", func(t *testing.T) {
		l := match.NewModifierLedger()
		if l.CloseRaceRound(true, 5) {
			t.Fatal("an empty ledger drops nothing")
		}
	})
}

// TestModifierLedger_ResetRoundWindow é o fechamento de um round livre (R4): nada cai, mas a
// janela do round recomeça, para o round disputado seguinte contar do início dele.
func TestModifierLedger_ResetRoundWindow(t *testing.T) {
	t.Run("earned late in a Free round: the next Race round counts from its start", func(t *testing.T) {
		l := match.NewModifierLedger()
		l.AddEarned(ownAct(5), 5)
		l.ResetRoundWindow()
		if !l.HasOwnAct() {
			t.Fatal("the reset never drops")
		}
		if dropped := l.CloseRaceRound(true, 3); !dropped {
			t.Fatal("3 turns opened in the Race round, he could act and did not: drops")
		}
	})

	t.Run("a free act in a Free round does not carry into the next round", func(t *testing.T) {
		l := match.NewModifierLedger()
		l.Add(ownAct(5))
		l.MarkActed()
		l.ResetRoundWindow()
		if dropped := l.CloseRaceRound(true, 1); !dropped {
			t.Fatal("the acted mark belongs to the round that closed")
		}
	})

	t.Run("other lifetimes are untouched", func(t *testing.T) {
		l := match.NewModifierLedger()
		l.Add(match.Modifier{Amount: 10, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfRound})
		l.ResetRoundWindow()
		if l.TotalAmount(match.DimActionSpeed, nil) != 10 {
			t.Fatal("the reset only touches own-act entries' window")
		}
	})
}

func TestModifierLedger_DropOwnAct(t *testing.T) {
	l := match.NewModifierLedger()
	l.Add(ownAct(5))
	l.Add(match.Modifier{Amount: 10, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfRound})
	if !l.DropOwnAct() {
		t.Fatal("expected the own-act entry to drop")
	}
	if l.HasOwnAct() || l.TotalAmount(match.DimActionSpeed, nil) != 10 {
		t.Fatal("only the own-act entry drops")
	}
	if l.DropOwnAct() {
		t.Fatal("nothing left to drop")
	}
}

func TestModifierLedger_Totals(t *testing.T) {
	enemy := uuid.New()
	other := uuid.New()

	l := match.NewModifierLedger()
	l.Add(match.Modifier{
		Amount: -2, Applies: match.DimActionSpeed, Source: match.SourceSystem, ExpiresAt: match.LifetimeEndOfRound,
		Reason: "off balance after a parry",
	})
	l.Add(match.Modifier{
		Amount: 5, Applies: match.DimActionSpeed, Against: match.ScopeOnly(enemy), Source: match.SourceSystem,
		ExpiresAt: match.LifetimeEndOfTurn, Reason: "read the opponent",
	})
	l.Add(match.Modifier{
		Bias: -1, Applies: match.DimActionSpeed, Source: match.SourceSystem, ExpiresAt: match.LifetimeEndOfTurn,
		Reason: "swapped a declared action",
	})
	l.Add(match.Modifier{
		Bias: -1, Applies: match.DimActionSpeed, Source: match.SourceSystem, ExpiresAt: match.LifetimeEndOfTurn,
		Reason: "converted the action into a reaction",
	})

	t.Run("amounts against the named target include the targeted bonus", func(t *testing.T) {
		if got := l.TotalAmount(match.DimActionSpeed, []uuid.UUID{enemy}); got != 3 { // -2 general + 5 targeted
			t.Errorf("expected 3, got %d", got)
		}
	})

	t.Run("amounts against another target exclude it", func(t *testing.T) {
		if got := l.TotalAmount(match.DimActionSpeed, []uuid.UUID{other}); got != -2 {
			t.Errorf("expected -2, got %d", got)
		}
	})

	t.Run("bias accumulates independently of amount", func(t *testing.T) {
		if got := l.TotalBias(match.DimActionSpeed, []uuid.UUID{enemy}); got != -2 {
			t.Errorf("expected -2, got %d", got)
		}
	})
}

func TestModifierLedger_Expire(t *testing.T) {
	l := match.NewModifierLedger()
	l.Add(match.Modifier{Amount: 1, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfTurn, Reason: "turn scoped"})
	l.Add(match.Modifier{Amount: 10, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfRound, Reason: "round scoped"})

	l.Expire(match.LifetimeEndOfTurn)

	if got := len(l.All()); got != 1 {
		t.Fatalf("expected 1 modifier left, got %d", got)
	}
	if got := l.TotalAmount(match.DimActionSpeed, nil); got != 10 {
		t.Errorf("expected only the round-scoped modifier to survive, got total %d", got)
	}
}

func TestModifierLedger_AllIsACopy(t *testing.T) {
	l := match.NewModifierLedger()
	l.Add(match.Modifier{Amount: 1, Applies: match.DimActionSpeed, ExpiresAt: match.LifetimeEndOfTurn})

	got := l.All()
	got[0].Amount = 999

	if l.TotalAmount(match.DimActionSpeed, nil) != 1 {
		t.Error("expected All() to hand back a copy, not the ledger's own slice")
	}
}
