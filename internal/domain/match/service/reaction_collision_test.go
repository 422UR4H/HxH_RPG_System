package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

func reactionInput(t *testing.T, kind action.ReactionKind, r *action.Action, hit int) service.ReactionInput {
	t.Helper()
	ledger := match.NewModifierLedger()
	return service.ReactionInput{
		Kind: kind, Reaction: r, Target: plainSheet(t), Ledger: &ledger,
		AttackerID: uuid.New(), HitTotal: hit, Rules: match.NewDefaultMatchRules(),
	}
}

// reactionWith builds a reaction whose dice have already fallen, which is the state the
// session hands the resolver.
func reactionWith(kind action.ReactionKind, dodge, evasion, repel []int) *action.Action {
	a := action.NewAction(uuid.New(), nil, uuid.New(), nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil)
	a.ReactionKind = kind
	if dodge != nil {
		a.Dodge = &action.Dodge{RollCheck: action.RollCheck{
			SkillName: enum.Reflex.String(), Attempts: action.RollAttempts{Primary: dodge},
		}}
	}
	if evasion != nil {
		a.Skills = []action.Skill{{SkillName: enum.Evasion.String(), RollCheck: action.RollCheck{
			SkillName: enum.Evasion.String(), Attempts: action.RollAttempts{Primary: evasion},
		}}}
	}
	if repel != nil {
		a.Repel = &action.Repel{RollCheck: action.RollCheck{
			SkillName: enum.Repel.String(), Attempts: action.RollAttempts{Primary: repel},
		}}
	}
	return a
}

func TestResolveReaction(t *testing.T) {
	// A fresh sheet has every skill at 0, so a passive test is 0 + 11 = 11 and a rolled test
	// is just the dice.
	t.Run("nothing sent: the passives apply, in order", func(t *testing.T) {
		out := service.ResolveReaction(reactionInput(t, "", nil, 9))
		if !out.Avoided {
			t.Fatal("a passive reflex dodge of 11 stops a hit of 9")
		}
		out = service.ResolveReaction(reactionInput(t, "", nil, 15))
		if out.Avoided {
			t.Fatal("11 does not reach 15")
		}
		// The defense is one ladder step easier: CD 15 − 10 = 5, and 11 clears it.
		if !out.Defended {
			t.Fatal("the default defense comes in when the dodge fails")
		}
	})

	t.Run("nothing: refuses even the passives", func(t *testing.T) {
		out := service.ResolveReaction(reactionInput(t, action.ReactNothing, reactionWith(action.ReactNothing, nil, nil, nil), 9))
		if out.Avoided || out.Defended {
			t.Fatal("sending 'nothing' takes the blow raw — that is the whole point")
		}
	})

	t.Run("dodge: gambles the roll instead of the average", func(t *testing.T) {
		r := reactionWith(action.ReactDodge, []int{10, 8}, nil, nil) // 18, above the passive 11
		out := service.ResolveReaction(reactionInput(t, action.ReactDodge, r, 15))
		if !out.Avoided {
			t.Fatal("a rolled 18 clears a hit of 15 where the passive 11 would not")
		}
	})

	t.Run("closed dodge: the worse of the two counts, and the gap is the reserve", func(t *testing.T) {
		// Reflex 18, Evasion 13 → the dodge is 13, and 5 is banked against third parties.
		r := reactionWith(action.ReactClosedDodge, []int{10, 8}, []int{9, 4}, nil)
		out := service.ResolveReaction(reactionInput(t, action.ReactClosedDodge, r, 12))
		if out.Dodge.Total != 13 {
			t.Fatalf("dodge total = %d, want 13 — Evasion enters as Disadvantage, it does not add", out.Dodge.Total)
		}
		if !out.Avoided {
			t.Fatal("13 clears a hit of 12")
		}
		if len(out.Payouts) != 1 || out.Payouts[0].Amount != 5 {
			t.Fatalf("payouts = %+v, want a single +5 reserve", out.Payouts)
		}
		p := out.Payouts[0]
		if p.Applies != match.DimDodge {
			t.Error("the closed dodge's reserve is dodge, not actionSpeed — that law is the duel's, not the system's")
		}
		if p.ExpiresAt != match.LifetimeNextOwnAct {
			t.Error("the reserve lasts until the target's next own act, while the flow does not stop")
		}
	})

	t.Run("free round keeps the lower roll without a reserve", func(t *testing.T) {
		r := reactionWith(action.ReactClosedDodge, []int{10, 8}, []int{9, 4}, nil)
		in := reactionInput(t, action.ReactClosedDodge, r, 14)
		in.FreeRound = true
		out := service.ResolveReaction(in)
		if out.Dodge.Total != 13 || out.Evasion.Total != 13 || out.Avoided || len(out.Payouts) != 0 {
			t.Fatalf("dodge=%d evasion=%d avoided=%v payouts=%v", out.Dodge.Total, out.Evasion.Total, out.Avoided, out.Payouts)
		}
	})

	t.Run("escape abandons the safety net; escapeGuard keeps it", func(t *testing.T) {
		fail := []int{1, 2} // 3, nowhere near
		out := service.ResolveReaction(reactionInput(t, action.ReactEscape,
			reactionWith(action.ReactEscape, fail, nil, nil), 15))
		if out.Defended {
			t.Fatal("forcing the dodge by displacing gives up the automatic defense")
		}
		out = service.ResolveReaction(reactionInput(t, action.ReactEscapeGuard,
			reactionWith(action.ReactEscapeGuard, fail, nil, nil), 15))
		if !out.Defended {
			t.Fatal("the defensive escape is the one that keeps the net")
		}
	})

	t.Run("the repel bonus is targeted and the parry penalty is general", func(t *testing.T) {
		attacker := uuid.New()
		in := reactionInput(t, action.ReactRepel, reactionWith(action.ReactRepel, nil, nil, []int{10, 10}), 10)
		in.AttackerID = attacker
		bonus := service.ResolveReaction(in).Payouts[0]
		third := uuid.New()
		if !bonus.Against.AppliesToAny([]uuid.UUID{attacker}) || bonus.Against.AppliesToAny([]uuid.UUID{third}) {
			t.Fatal("you learned to read THAT opponent — the bonus does not generalize")
		}

		in = reactionInput(t, action.ReactRepel, reactionWith(action.ReactRepel, nil, nil, []int{5, 3}), 12)
		in.AttackerID = attacker
		penalty := service.ResolveReaction(in).Payouts[0]
		if !penalty.Against.AppliesToAny([]uuid.UUID{third}) {
			t.Fatal("you were left off balance, and anyone can take advantage")
		}
	})

	t.Run("the repel bonus remembers what the repel was made with; the penalty does not", func(t *testing.T) {
		katana := enum.Katana
		r := reactionWith(action.ReactRepel, nil, nil, []int{10, 10})
		r.Repel.Weapon = &katana
		bonus := service.ResolveReaction(reactionInput(t, action.ReactRepel, r, 10)).Payouts[0]
		if bonus.MadeWith == nil || bonus.MadeWith.Weapon == nil || *bonus.MadeWith.Weapon != enum.Katana {
			t.Fatalf("MadeWith = %+v, want the katana", bonus.MadeWith)
		}
		bare := service.ResolveReaction(reactionInput(t, action.ReactRepel,
			reactionWith(action.ReactRepel, nil, nil, []int{10, 10}), 10)).Payouts[0]
		if bare.MadeWith == nil || bare.MadeWith.Weapon != nil {
			t.Fatalf("MadeWith = %+v, want bare hands (a flow bonus with no weapon)", bare.MadeWith)
		}

		p := reactionWith(action.ReactRepel, nil, nil, []int{5, 3})
		p.Repel.Weapon = &katana
		if penalty := service.ResolveReaction(reactionInput(t, action.ReactRepel, p, 12)).Payouts[0]; penalty.MadeWith != nil {
			t.Fatal("the parry penalty is general: it is not a flow bonus")
		}
	})
}

// TestResolveReaction_EscapeRequiresBothDodgeAndMove pins B13: an escape is a dodge AND a
// move — both have to clear the attacker's hit, the same CD every defensive test on this turn
// is read against. Failing either one is not escaping, and the blow is read as if the target
// had stayed: escapeGuard still falls back to the defense (it KeepsDefault), the other two
// escapes take the whole blow. Only a plain dodge — which does not displace — is untouched by
// any of this, and its Escape stays nil.
func TestResolveReaction_EscapeRequiresBothDodgeAndMove(t *testing.T) {
	const hit = 15
	pass := []int{8, 7} // 15, exactly clears the hit
	fail := []int{1, 2} // 3, nowhere near

	withMove := func(r *action.Action, finalSpeed int) *action.Action {
		r.Move = &action.Move{FinalSpeed: finalSpeed}
		return r
	}

	cases := []struct {
		name            string
		kind            action.ReactionKind
		build           func() *action.Action
		wantAvoided     bool
		wantDefended    bool
		wantEscapeNil   bool
		wantEscaped     bool
		wantDodgePassed bool
		wantMovePassed  bool
	}{
		{
			name: "escape: dodge and move both clear the hit — the only way to actually escape",
			kind: action.ReactEscape,
			build: func() *action.Action {
				return withMove(reactionWith(action.ReactEscape, pass, nil, nil), 20)
			},
			wantAvoided: true, wantDodgePassed: true, wantMovePassed: true, wantEscaped: true,
		},
		{
			name: "escape: dodge clears but the move fails — B13, takes the whole blow, not Avoided",
			kind: action.ReactEscape,
			build: func() *action.Action {
				return withMove(reactionWith(action.ReactEscape, pass, nil, nil), 5)
			},
			wantAvoided: false, wantDefended: false, wantDodgePassed: true, wantMovePassed: false,
		},
		{
			name: "escape: move clears but the dodge fails — still not escaping",
			kind: action.ReactEscape,
			build: func() *action.Action {
				return withMove(reactionWith(action.ReactEscape, fail, nil, nil), 20)
			},
			wantAvoided: false, wantDefended: false, wantDodgePassed: false, wantMovePassed: true,
		},
		{
			name: "escapeGuard: dodge clears but the move fails — the defensive escape falls back to the defense",
			kind: action.ReactEscapeGuard,
			build: func() *action.Action {
				return withMove(reactionWith(action.ReactEscapeGuard, pass, nil, nil), 5)
			},
			wantAvoided: false, wantDefended: true, wantDodgePassed: true, wantMovePassed: false,
		},
		{
			name: "closedEscape: Reflex/Evasion clear but the Shift's passive Brake fails — no fallback",
			kind: action.ReactClosedEscape,
			build: func() *action.Action {
				return withMove(reactionWith(action.ReactClosedEscape, pass, pass, nil), 5)
			},
			wantAvoided: false, wantDefended: false, wantDodgePassed: true, wantMovePassed: false,
		},
		{
			// Should not happen in production (Task 5 refuses a move-less escape at the WS
			// boundary), but the engine must not crash or silently pass on a nil Move.
			name: "escape with no Move at all: MovePassed is false, never a nil-pointer panic",
			kind: action.ReactEscape,
			build: func() *action.Action {
				return reactionWith(action.ReactEscape, pass, nil, nil) // Move stays nil
			},
			wantAvoided: false, wantDefended: false, wantDodgePassed: true, wantMovePassed: false,
		},
		{
			name: "plain dodge does not displace: Escape stays nil even carrying a Move",
			kind: action.ReactDodge,
			build: func() *action.Action {
				return withMove(reactionWith(action.ReactDodge, pass, nil, nil), 20)
			},
			wantAvoided: true, wantEscapeNil: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := service.ResolveReaction(reactionInput(t, tc.kind, tc.build(), hit))
			if out.Avoided != tc.wantAvoided {
				t.Errorf("Avoided = %v, want %v", out.Avoided, tc.wantAvoided)
			}
			if out.Defended != tc.wantDefended {
				t.Errorf("Defended = %v, want %v", out.Defended, tc.wantDefended)
			}
			if tc.wantEscapeNil {
				if out.Escape != nil {
					t.Fatalf("Escape = %+v, want nil — this kind does not displace", out.Escape)
				}
				return
			}
			if out.Escape == nil {
				t.Fatal("Escape must not be nil for a displacing reaction")
			}
			if out.Escape.DodgePassed != tc.wantDodgePassed {
				t.Errorf("DodgePassed = %v, want %v", out.Escape.DodgePassed, tc.wantDodgePassed)
			}
			if out.Escape.MovePassed != tc.wantMovePassed {
				t.Errorf("MovePassed = %v, want %v", out.Escape.MovePassed, tc.wantMovePassed)
			}
			if out.Escape.Escaped != tc.wantEscaped {
				t.Errorf("Escaped = %v, want %v", out.Escape.Escaped, tc.wantEscaped)
			}
		})
	}
}

// TestResolveReaction_ReadsTheMastersCondition pins the bug AGENTS.md carried as "known": the
// master's edit_action on a reaction's dodge, Evasion or repel was accepted, captured, and
// never read. A plain sheet has every skill at 0, so a rolled test is just its dice plus the
// condition.
func TestResolveReaction_ReadsTheMastersCondition(t *testing.T) {
	t.Run("dodge: the modifier moves the reflex", func(t *testing.T) {
		r := reactionWith(action.ReactDodge, []int{5, 5}, nil, nil)
		r.Dodge.Context.Condition = &action.RollCondition{Modifier: 4}
		out := service.ResolveReaction(reactionInput(t, action.ReactDodge, r, 30))
		if out.Dodge.Total != 14 {
			t.Fatalf("Dodge.Total = %d, want 14 (dice 10 + modifier 4)", out.Dodge.Total)
		}
	})

	t.Run("dodge: advantage reads the extra die that already fell", func(t *testing.T) {
		r := reactionWith(action.ReactDodge, []int{2, 2}, nil, nil)
		r.Dodge.Attempts.Extra = []int{9}
		r.Dodge.Context.Condition = &action.RollCondition{Bias: 1}
		out := service.ResolveReaction(reactionInput(t, action.ReactDodge, r, 30))
		if out.Dodge.Total != 11 {
			t.Fatalf("Dodge.Total = %d, want 11 (the best pair of [2 2 9])", out.Dodge.Total)
		}
	})

	t.Run("repel: the modifier moves the repel total", func(t *testing.T) {
		r := reactionWith(action.ReactRepel, nil, nil, []int{6, 6})
		r.Repel.Context.Condition = &action.RollCondition{Modifier: -3}
		out := service.ResolveReaction(reactionInput(t, action.ReactRepel, r, 30))
		if out.Repel.Total != 9 {
			t.Fatalf("Repel.Total = %d, want 9 (dice 12 − 3)", out.Repel.Total)
		}
	})

	t.Run("closed dodge: the Evasion condition moves Evasion, and the reserve with it", func(t *testing.T) {
		// Reflex 18, Evasion 10 + 3 = 13: the dodge is the worse (13) and the reserve is the
		// gap between the two READINGS — 5, not the 8 the bare dice would give (spec D4).
		r := reactionWith(action.ReactClosedDodge, []int{9, 9}, []int{5, 5}, nil)
		r.Skills[0].Context.Condition = &action.RollCondition{Modifier: 3}
		out := service.ResolveReaction(reactionInput(t, action.ReactClosedDodge, r, 30))
		if out.Evasion.Total != 13 {
			t.Fatalf("Evasion.Total = %d, want 13", out.Evasion.Total)
		}
		if out.Dodge.Total != 13 {
			t.Fatalf("Dodge.Total = %d, want 13 (the worse of 18 and 13)", out.Dodge.Total)
		}
		if len(out.Payouts) != 1 || out.Payouts[0].Amount != 5 {
			t.Fatalf("Payouts = %+v, want one reserve of 5", out.Payouts)
		}
	})
}

func TestResolveReaction_TheDefaultDefenseReadsItsCarrier(t *testing.T) {
	// A dodge that fails (2 vs a hit of 30) falls back on the default defense, which is
	// always passive: 0 skill + 11. The master's +4 on it lives in DefaultDefense.
	r := reactionWith(action.ReactDodge, []int{1, 1}, nil, nil)
	before := service.ResolveReaction(reactionInput(t, action.ReactDodge, r, 30)).Defense.Total

	r.DefaultDefense = &action.RollCheck{
		SkillName: enum.Defense.String(),
		Context:   action.RollContext{Condition: &action.RollCondition{Modifier: 4}},
	}
	after := service.ResolveReaction(reactionInput(t, action.ReactDodge, r, 30)).Defense.Total
	if after != before+4 {
		t.Fatalf("Defense.Total = %d, want %d (the passive %d + 4)", after, before+4, before)
	}
}

func TestRepelBalance(t *testing.T) {
	for _, tc := range []struct {
		name         string
		repel, speed int
		rung         service.LadderRung
		balance      int
	}{
		{"success pays the delay first", 25, 21, service.RungSuccess, 2},
		{"exactly covers delay", 23, 21, service.RungSuccess, 0},
		{"success with penalty", 22, 21, service.RungSuccess, -1},
		{"parry adds delay", 14, 21, service.RungNearMiss, -9},
		{"last parry", 11, 21, service.RungNearMiss, -12},
		{"full hit despite speed advantage", 10, 45, service.RungFailure, 0},
		{"tied hit still stops attack", 20, 21, service.RungSuccess, -3},
		{"full step has no special reward", 30, 21, service.RungSuccess, 7},
		{"faster parry earns bonus", 17, 29, service.RungNearMiss, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sword := enum.Sword
			r := reactionWith(action.ReactRepel, nil, nil, []int{6, 5})
			r.Repel.Weapon = &sword
			r.Repel.Context.Condition = &action.RollCondition{Modifier: tc.repel - 11}
			r.Speed.Result = tc.speed
			attacker, target := uuid.New(), r.GetActorID()
			tn := attackTurn(attacker, target, []int{6, 5}, []int{7, 3}, &sword)
			a := tn.ActionRef()
			a.Speed.Result = 24
			a.Attack.Hit.Context.Condition = &action.RollCondition{Modifier: 9}
			r.ReactToID = a.GetID()
			tn.AddReaction(r)
			in := resolveInput(t, attacker, target, tn)
			cr := service.TurnResolver{}.Resolve(in).CharacterResults[0]
			if cr.Ladder.Rung != tc.rung || cr.Ladder.Margin != tc.repel-20 || cr.Avoided != (tc.rung != service.RungFailure) ||
				cr.ReactionStopsAttack != (tc.rung == service.RungSuccess) || cr.Defended != (tc.rung == service.RungNearMiss) {
				t.Fatalf("contato incorreto para %s: %+v", tc.rung, cr)
			}
			if (cr.EffectiveDamage == 0) != cr.Avoided {
				t.Fatalf("dano = %d, evitou = %v", cr.EffectiveDamage, cr.Avoided)
			}
			if tc.balance == 0 {
				if len(cr.Payouts) != 0 {
					t.Fatalf("saldo zero gerou %+v", cr.Payouts)
				}
				return
			}
			if len(cr.Payouts) != 1 || cr.Payouts[0].Amount != tc.balance {
				t.Fatalf("saldo esperado %+d, obtido %+v", tc.balance, cr.Payouts)
			}
			m := cr.Payouts[0]
			if m.Applies != match.DimActionSpeed || m.ExpiresAt != match.LifetimeNextOwnAct || m.Source != match.SourceSystem {
				t.Fatalf("modificador incorreto: %+v", m)
			}
			if tc.balance > 0 {
				if m.Against != match.ScopeOnly(attacker) || m.MadeWith == nil || m.MadeWith.Weapon == nil || *m.MadeWith.Weapon != sword {
					t.Fatalf("bônus sem oponente ou arma: %+v", m)
				}
			} else if m.Against != match.ScopeAnyone() || m.MadeWith != nil {
				t.Fatalf("penalidade com restrição: %+v", m)
			}
		})
	}
}
