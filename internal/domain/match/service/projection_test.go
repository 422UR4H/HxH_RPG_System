package service_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

func TestProjectResolution(t *testing.T) {
	owner, third := uuid.New(), uuid.New()

	base := func() *service.TurnResolution {
		return &service.TurnResolution{
			IsSettled:    true,
			ActionResult: service.RollResult{SkillName: "Legerity", Total: 18, DiceRolled: []int{9, 9}},
			CharacterResults: []service.CharacterResult{{
				TargetID:        owner,
				ReactionKind:    string(action.ReactClosedDodge),
				ReactionTotal:   15,
				RawDamage:       7,
				EffectiveDamage: 0,
				Payouts: []match.Modifier{{
					Amount: 4, Applies: match.DimDodge, Source: match.SourceSystem,
					Against: match.ScopeAllBut(uuid.New()), ExpiresAt: match.LifetimeEndOfRound,
					Reason: "closed dodge reserve",
				}},
			}},
			PendingReactions: []service.PendingReaction{{ReactionID: uuid.New(), ActorID: owner, Kind: "dodge"}},
		}
	}

	t.Run("the master sees the closed dodge as a closed dodge", func(t *testing.T) {
		got := service.ProjectResolution(base(), service.Viewer{IsMaster: true})
		if got.CharacterResults[0].ReactionKind != string(action.ReactClosedDodge) {
			t.Fatalf("ReactionKind = %q, want closedDodge", got.CharacterResults[0].ReactionKind)
		}
		if len(got.CharacterResults[0].Payouts) != 1 {
			t.Fatal("the master lost the reserve")
		}
		if len(got.PendingReactions) != 1 {
			t.Fatal("the master lost their own to-do list")
		}
	})

	t.Run("the owner sees their own closed dodge", func(t *testing.T) {
		v := service.Viewer{Owns: map[uuid.UUID]bool{owner: true}}
		got := service.ProjectResolution(base(), v)
		if got.CharacterResults[0].ReactionKind != string(action.ReactClosedDodge) {
			t.Fatalf("the owner was lied to about their own reaction: %q",
				got.CharacterResults[0].ReactionKind)
		}
		if len(got.CharacterResults[0].Payouts) != 1 {
			t.Fatal("the owner lost their own reserve")
		}
	})

	t.Run("a third party sees a plain dodge, and no reserve", func(t *testing.T) {
		v := service.Viewer{Owns: map[uuid.UUID]bool{third: true}}
		got := service.ProjectResolution(base(), v)
		if got.CharacterResults[0].ReactionKind != string(action.ReactDodge) {
			t.Fatalf("ReactionKind = %q, want dodge — the label is the leak",
				got.CharacterResults[0].ReactionKind)
		}
		if len(got.CharacterResults[0].Payouts) != 0 {
			t.Fatal("a third party can see the closed dodge's reserve")
		}
		if len(got.PendingReactions) != 0 {
			t.Fatal("a third party can read the master's to-do list")
		}
	})

	t.Run("the numbers stay public — deduction needs them", func(t *testing.T) {
		v := service.Viewer{Owns: map[uuid.UUID]bool{third: true}}
		got := service.ProjectResolution(base(), v)
		if got.ActionResult.Total != 18 || len(got.ActionResult.DiceRolled) != 2 {
			t.Fatal("the attack's numbers were hidden; the opponent has nothing to deduce from")
		}
		if got.CharacterResults[0].RawDamage != 7 {
			t.Fatal("damage is public")
		}
	})

	t.Run("closed escape reaches a third party as escape", func(t *testing.T) {
		res := base()
		res.CharacterResults[0].ReactionKind = string(action.ReactClosedEscape)
		v := service.Viewer{Owns: map[uuid.UUID]bool{third: true}}
		got := service.ProjectResolution(res, v)
		if got.CharacterResults[0].ReactionKind != string(action.ReactEscape) {
			t.Fatalf("ReactionKind = %q, want escape", got.CharacterResults[0].ReactionKind)
		}
	})

	t.Run("projecting does not mutate the original", func(t *testing.T) {
		res := base()
		v := service.Viewer{Owns: map[uuid.UUID]bool{third: true}}
		_ = service.ProjectResolution(res, v)
		if res.CharacterResults[0].ReactionKind != string(action.ReactClosedDodge) {
			t.Fatal("ProjectResolution mutated its input — the master's copy is now a lie")
		}
	})
}

func TestProjectAction(t *testing.T) {
	owner, third := uuid.New(), uuid.New()
	mk := func() action.Action {
		a := action.NewAction(owner, nil, uuid.New(),
			[]action.Skill{
				{SkillName: enum.Evasion.String()},
				{SkillName: enum.Legerity.String()},
			},
			action.ActionSpeed{}, &action.RollCheck{SkillName: enum.Legerity.String()},
			nil, nil, nil, &action.Dodge{}, nil, nil)
		a.ReactionKind = action.ReactClosedDodge
		return *a
	}

	t.Run("a third party sees neither the feint nor the evasion entry, on an open turn", func(t *testing.T) {
		got := service.ProjectAction(mk(), service.Viewer{Owns: map[uuid.UUID]bool{third: true}}, false)
		if got.Feint != nil {
			t.Fatal("a revealed feint is not a feint")
		}
		for _, s := range got.Skills {
			if s.SkillName == enum.Evasion.String() {
				t.Fatal("the evasion entry leaked")
			}
		}
		if got.ReactionKind != action.ReactDodge {
			t.Fatalf("ReactionKind = %q, want dodge", got.ReactionKind)
		}
	})

	t.Run("the owner keeps everything", func(t *testing.T) {
		got := service.ProjectAction(mk(), service.Viewer{Owns: map[uuid.UUID]bool{owner: true}}, false)
		if got.Feint == nil || len(got.Skills) != 2 || got.ReactionKind != action.ReactClosedDodge {
			t.Fatal("the owner was projected away from their own action")
		}
	})
}

// TestProjectActionRevealsFeintOnceTheTurnIsSettled pins the TIME axis: a feint is secret
// while the turn is open and public once it closes. The target who fell for it discovers
// inside that same turn's resolution — their success was against a false attack and the real
// one comes next. Hiding it after the turn closed hides it forever, which is not the rule.
func TestProjectActionRevealsFeintOnceTheTurnIsSettled(t *testing.T) {
	feint := action.RollCheck{SkillName: enum.Feint.String()}
	a := action.Action{Feint: &feint}
	stranger := service.Viewer{} // neither master nor owner

	open := service.ProjectAction(a, stranger, false)
	if open.Feint != nil {
		t.Fatal("an open turn leaked the feint; the target would be warned before falling for it")
	}

	settled := service.ProjectAction(a, stranger, true)
	if settled.Feint == nil {
		t.Fatal("a settled turn still hid the feint; it would stay hidden forever")
	}
}

// TestProjectActionFeintForPerceiver: com o turno aberto, a finta vai também a quem a percebeu
// (o dono do alvo que passou no teste), e só para aquela ação.
func TestProjectActionFeintForPerceiver(t *testing.T) {
	feint := action.RollCheck{SkillName: enum.Feint.String()}
	a := action.Action{Feint: &feint}
	other := action.Action{Feint: &feint}
	perceiver := service.Viewer{PerceivedFeints: map[uuid.UUID]bool{a.GetID(): true}}

	if got := service.ProjectAction(a, perceiver, false); got.Feint == nil {
		t.Fatal("the target who passed the test did not get the feint")
	}
	if got := service.ProjectAction(other, service.Viewer{PerceivedFeints: map[uuid.UUID]bool{uuid.New(): true}}, false); got.Feint != nil {
		t.Fatal("a perceived feint of ANOTHER action leaked this one")
	}
	if got := service.ProjectAction(a, service.Viewer{}, false); got.Feint != nil {
		t.Fatal("a viewer who perceived nothing got the feint")
	}
}

// TestFeintPublicAfterClose: fechado o turno, a finta é de todos, tenha o leitor percebido ou não.
func TestFeintPublicAfterClose(t *testing.T) {
	feint := action.RollCheck{SkillName: enum.Feint.String()}
	a := action.Action{Feint: &feint}
	for name, v := range map[string]service.Viewer{
		"stranger":  {},
		"perceiver": {PerceivedFeints: map[uuid.UUID]bool{a.GetID(): true}},
	} {
		if got := service.ProjectAction(a, v, true); got.Feint == nil {
			t.Errorf("%s: a settled turn hid the feint", name)
		}
	}
}

// TestProjectResolutionKeepsTheRepelPenaltyPublic pins the discriminator that decides whether
// a payout is a secret: the LABEL, not the field.
//
// The closed dodge's reserve is hidden because the closed dodge itself is hidden — the size of
// the dodge that was not spent is the other half of the same secret (see publicKind). A repel
// is not hidden from anybody, and reacoes.md is explicit that the penalty it leaves behind is
// not either: "a penalidade de quem aparou vale contra todo mundo — qualquer um pode
// aproveitar". Zeroing the whole Payouts list for every third party took the second with the
// first, and left the one payout the rules say anyone may use deducible only by algebra off
// Ladder.Difference — exactly the reconstruction ReactionTotal exists to spare a client.
func TestProjectResolutionKeepsTheRepelPenaltyPublic(t *testing.T) {
	target, third := uuid.New(), uuid.New()

	penalty := match.Modifier{
		Amount: -3, Applies: match.DimActionSpeed, Source: match.SourceSystem,
		Against: match.ScopeAnyone(), ExpiresAt: match.LifetimeNextOwnAct,
		Reason: "repel: near miss penalty",
	}
	res := &service.TurnResolution{
		IsSettled: true,
		CharacterResults: []service.CharacterResult{{
			TargetID:     target,
			ReactionKind: string(action.ReactRepel),
			Ladder:       service.LadderOutcome{Rung: service.RungNearMiss, Difference: 3},
			Payouts:      []match.Modifier{penalty},
		}},
	}

	v := service.Viewer{Owns: map[uuid.UUID]bool{third: true}}
	got := service.ProjectResolution(res, v)

	if got.CharacterResults[0].ReactionKind != string(action.ReactRepel) {
		t.Fatalf("ReactionKind = %q, want repel — a repel is never demoted",
			got.CharacterResults[0].ReactionKind)
	}
	if len(got.CharacterResults[0].Payouts) != 1 {
		t.Fatalf("a third party lost the repel penalty: Payouts = %+v — the rule says "+
			"anyone may exploit it", got.CharacterResults[0].Payouts)
	}
	if got.CharacterResults[0].Payouts[0] != penalty {
		t.Fatalf("Payouts[0] = %+v, want %+v", got.CharacterResults[0].Payouts[0], penalty)
	}
}

// TestProjectResolutionHidesAClosedDodgeReserveFromAThirdParty is the other side of the same
// discriminator: the reserve stays secret precisely because the closed dodge's label was
// demoted on the way out.
func TestProjectResolutionHidesAClosedDodgeReserveFromAThirdParty(t *testing.T) {
	target, third := uuid.New(), uuid.New()

	res := &service.TurnResolution{
		IsSettled: true,
		CharacterResults: []service.CharacterResult{{
			TargetID:     target,
			ReactionKind: string(action.ReactClosedDodge),
			Payouts: []match.Modifier{{
				Amount: 4, Applies: match.DimDodge, Source: match.SourceSystem,
				Against: match.ScopeAllBut(uuid.New()), ExpiresAt: match.LifetimeNextOwnAct,
				Reason: "closed dodge reserve",
			}},
		}},
	}

	got := service.ProjectResolution(res, service.Viewer{Owns: map[uuid.UUID]bool{third: true}})
	if len(got.CharacterResults[0].Payouts) != 0 {
		t.Fatalf("the closed dodge's reserve reached a third party: %+v",
			got.CharacterResults[0].Payouts)
	}
}

// TestProjectResolutionKeepsEngineFaultsMasterOnly pins Errors on the same side of the fence
// as PendingReactions: it is diagnostics about the ENGINE, not a fact about the fiction, and
// a player has nothing to do with it. A target the engine could not classify is also, in
// practice, a name the table was never told about.
func TestProjectResolutionKeepsEngineFaultsMasterOnly(t *testing.T) {
	owner := uuid.New()
	base := func() *service.TurnResolution {
		return &service.TurnResolution{
			IsSettled:        true,
			CharacterResults: []service.CharacterResult{{TargetID: owner}},
			Errors: []service.ResolutionError{{
				Subject: uuid.New(), Kind: service.ResolutionErrUnknownTarget,
				Detail: "action target is neither a character nor a wall segment",
			}},
		}
	}

	if got := service.ProjectResolution(base(), service.Viewer{IsMaster: true}); len(got.Errors) != 1 {
		t.Fatalf("the master lost the engine fault: %+v", got.Errors)
	}
	v := service.Viewer{Owns: map[uuid.UUID]bool{owner: true}}
	if got := service.ProjectResolution(base(), v); len(got.Errors) != 0 {
		t.Fatalf("an owner read the engine's diagnostics: %+v", got.Errors)
	}
}

func TestProjectAction_ConsumedActionIDsAreTheOwnersAndTheMasters(t *testing.T) {
	reactor := uuid.New()
	consumed := []uuid.UUID{uuid.New()}
	r := action.NewAction(reactor, nil, uuid.New(), nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	r.ReactionKind = action.ReactRepel
	r.ConsumedActionIDs = consumed

	tests := []struct {
		name   string
		viewer service.Viewer
		want   int
	}{
		{"master", service.Viewer{IsMaster: true}, 1},
		{"owner", service.Viewer{Owns: map[uuid.UUID]bool{reactor: true}}, 1},
		{"third party", service.Viewer{Owns: map[uuid.UUID]bool{}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := service.ProjectAction(*r, tt.viewer, false)
			if len(got.ConsumedActionIDs) != tt.want {
				t.Fatalf("ConsumedActionIDs = %v, want %d entries", got.ConsumedActionIDs, tt.want)
			}
		})
	}
}

// D3 (2026-11-06): a cadeia é segredo da fila — só o mestre e o dono veem move.stackedOn.
func TestProjectAction_StackedOnIsTheOwnersAndTheMasters(t *testing.T) {
	actor, prev := uuid.New(), uuid.New()
	a := action.NewAction(actor, nil, uuid.Nil, nil, action.ActionSpeed{}, nil,
		&action.Move{Category: enum.Dash, Position: [3]int{2, 2, 0}, StackedOn: prev}, nil, nil, nil, nil, nil)

	tests := []struct {
		name   string
		viewer service.Viewer
		want   uuid.UUID
	}{
		{"master", service.Viewer{IsMaster: true}, prev},
		{"owner", service.Viewer{Owns: map[uuid.UUID]bool{actor: true}}, prev},
		{"third party", service.Viewer{Owns: map[uuid.UUID]bool{}}, uuid.Nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := service.ProjectAction(*a, tt.viewer, false)
			if got.Move.StackedOn != tt.want {
				t.Fatalf("Move.StackedOn = %v, want %v", got.Move.StackedOn, tt.want)
			}
		})
	}
	if a.Move.StackedOn != prev {
		t.Fatal("projecting for a third party wrote through to the live action's Move")
	}
}

func TestProjectResolution_TheConditionsAreTheMasters(t *testing.T) {
	res := &service.TurnResolution{
		DamageSkill: "Grab",
		Conditions: []service.CheckCondition{
			{ActionID: uuid.New(), Field: "hit", Condition: action.RollCondition{Modifier: 2}},
		},
	}
	if got := service.ProjectResolution(res, service.Viewer{IsMaster: true}); len(got.Conditions) != 1 {
		t.Fatalf("the master lost the conditions: %+v", got.Conditions)
	}
	player := service.ProjectResolution(res, service.Viewer{})
	if player.Conditions != nil {
		t.Fatalf("a player received the master's conditions: %+v", player.Conditions)
	}
	if player.DamageSkill != "Grab" {
		t.Fatalf("DamageSkill = %q for a player, want Grab — it is public, like rawDamage", player.DamageSkill)
	}
	if len(res.Conditions) != 1 {
		t.Fatal("ProjectResolution mutated the master's copy")
	}
}

func TestProjectResolution_DiesOnlyForTheMaster(t *testing.T) {
	target := uuid.New()
	for _, settled := range []bool{false, true} {
		res := &service.TurnResolution{
			IsSettled: settled,
			CharacterResults: []service.CharacterResult{{
				TargetID: target, EffectiveDamage: 30, CriticalDamage: true, Dies: true,
			}},
		}
		master := service.ProjectResolution(res, service.Viewer{IsMaster: true})
		if !master.CharacterResults[0].Dies {
			t.Errorf("settled=%v: the master must see dies", settled)
		}
		for name, v := range map[string]service.Viewer{
			"owner": {Owns: map[uuid.UUID]bool{target: true}},
			"third": {},
		} {
			got := service.ProjectResolution(res, v)
			if got.CharacterResults[0].Dies {
				t.Errorf("settled=%v %s: dies leaked", settled, name)
			}
			if !got.CharacterResults[0].CriticalDamage {
				t.Errorf("settled=%v %s: criticalDamage must travel like the damage", settled, name)
			}
		}
		if !res.CharacterResults[0].Dies {
			t.Errorf("settled=%v: projection mutated the master's resolution", settled)
		}
	}
}

// Um total que levou uma penalidade de CD oculta sai com todo número que o entregaria por conta;
// os dados, os críticos, o degrau e o dano ficam (dono, 2026-12-23).
func TestProjectResolutionHidesTotalsThatCarryAHiddenShortfall(t *testing.T) {
	target, reaction := uuid.New(), uuid.New()
	base := func(kind action.ReactionKind) *service.TurnResolution {
		margin := 6
		cr := service.CharacterResult{
			TargetID: target, ReactionID: reaction, ReactionKind: string(kind),
			Hit: service.RollOutcome{Total: 24, Dice: []int{10, 10}, IsCritical: true}, CriticalDamage: true,
			Dodge: service.RollOutcome{Total: 18}, ReactionTotal: 18, Defense: service.RollOutcome{Total: 9},
			RawDamage: 12, DefenseApplied: 2, EffectiveDamage: 20,
		}
		if kind == action.ReactRepel {
			cr.Dodge, cr.ReactionTotal = service.RollOutcome{}, 18
			cr.Ladder = service.LadderOutcome{Rung: service.RungNearMiss, Margin: -6, Difference: 6}
			cr.Payouts = []match.Modifier{{Amount: -6, Against: match.ScopeAnyone()}}
		}
		return &service.TurnResolution{
			IsSettled:        true,
			ActionResult:     service.RollResult{SkillValue: 4, Total: 24, DiceRolled: []int{10, 10}, IsCritical: true, Margin: &margin},
			CharacterResults: []service.CharacterResult{cr},
		}
	}
	for _, tc := range []struct {
		name          string
		viewer        service.Viewer
		hit, reaction bool
	}{
		{"nothing hidden", service.Viewer{}, false, false},
		{"hit", service.Viewer{HideHitTotal: true}, true, false},
		{"reaction", service.Viewer{HideReactionTotals: map[uuid.UUID]bool{reaction: true}}, false, true},
		{"another reaction", service.Viewer{HideReactionTotals: map[uuid.UUID]bool{uuid.New(): true}}, false, false},
		{"the owner of the target", service.Viewer{HideHitTotal: true, Owns: map[uuid.UUID]bool{target: true}}, true, false},
		{"the master", service.Viewer{IsMaster: true, HideHitTotal: true}, false, false},
	} {
		for _, kind := range []action.ReactionKind{action.ReactDodge, action.ReactRepel} {
			t.Run(tc.name+" "+string(kind), func(t *testing.T) {
				res := base(kind)
				got := service.ProjectResolution(res, tc.viewer)
				cr, any := got.CharacterResults[0], tc.hit || tc.reaction
				if got.HitTotalHidden != tc.hit || (got.ActionResult.Total == 0) != tc.hit || (cr.Hit.Total == 0) != tc.hit {
					t.Errorf("hit total: %+v, hidden %v, target %+v", got.ActionResult, got.HitTotalHidden, cr.Hit)
				}
				if cr.ReactionTotalHidden != tc.reaction || (cr.ReactionTotal == 0) != tc.reaction || (cr.Dodge.Total == 0) != (tc.reaction || kind == action.ReactRepel) {
					t.Errorf("reaction total: %+v", cr)
				}
				if (got.ActionResult.Margin == nil) != any {
					t.Errorf("margin = %v, want hidden %v", got.ActionResult.Margin, any)
				}
				if kind == action.ReactRepel && ((cr.Ladder.Difference == 0) != any || (cr.Ladder.Margin == 0) != any || (len(cr.Payouts) == 0) != any || cr.Ladder.Rung != service.RungNearMiss) {
					t.Errorf("repel: ladder %+v, payouts %+v", cr.Ladder, cr.Payouts)
				}
				if len(got.ActionResult.DiceRolled) != 2 || !got.ActionResult.IsCritical || got.ActionResult.SkillValue != 4 ||
					!cr.CriticalDamage || cr.EffectiveDamage != 20 || cr.RawDamage != 12 || cr.Defense.Total != 9 {
					t.Errorf("the dice, the critical and the damage must stay: %+v %+v", got.ActionResult, cr)
				}
				if res.ActionResult.Total != 24 || res.ActionResult.Margin == nil || res.CharacterResults[0].ReactionTotal != 18 {
					t.Error("the projection edited the master's resolution")
				}
			})
		}
	}
}

// A reserva da esquiva fechada é reflexo − Evasão: com um crítico num deles, entrega a falta ao dono.
func TestProjectResolutionHidesTheReserveOfAHiddenDodge(t *testing.T) {
	target, reaction := uuid.New(), uuid.New()
	res := &service.TurnResolution{IsSettled: true, CharacterResults: []service.CharacterResult{{
		TargetID: target, ReactionID: reaction, ReactionKind: string(action.ReactClosedDodge),
		ReactionTotal: 37, Payouts: []match.Modifier{{Amount: 37}},
	}}}
	for _, hidden := range []bool{false, true} {
		v := service.Viewer{Owns: map[uuid.UUID]bool{target: true}, HideReactionTotals: map[uuid.UUID]bool{reaction: hidden}}
		if got := service.ProjectResolution(res, v).CharacterResults[0].Payouts; (len(got) == 0) != hidden {
			t.Errorf("total hidden = %v, payouts %+v", hidden, got)
		}
	}
}

func TestFeintAudienceInheritedSpeed(t *testing.T) {
	for _, kind := range []action.ReactionKind{action.ReactRepel, action.ReactCounterattack} {
		id := uuid.New()
		a := action.NewAction(id, nil, uuid.New(), nil, action.ActionSpeed{RollCheck: action.RollCheck{SkillName: "Feint", SkillValue: 3, Result: 19, Attempts: action.RollAttempts{Primary: []int{8, 8}}}}, nil, nil, nil, nil, nil, nil, nil)
		a.ReactionKind = kind
		a.ConsumedActionIDs = []uuid.UUID{uuid.New()}
		for _, settled := range []bool{false, true} {
			got := service.ProjectAction(*a, service.Viewer{}, settled)
			if got.Speed.SkillName != "Legerity" || got.Speed.Result != 19 || got.Speed.SkillValue != 0 || len(got.Speed.Attempts.Primary) > 0 || len(got.ConsumedActionIDs) > 0 {
				t.Errorf("velocidade herdada %+v", got.Speed)
			}
			full := service.ProjectAction(*a, service.Viewer{Owns: map[uuid.UUID]bool{id: true}}, settled)
			if full.Speed.SkillName != "Feint" || full.Speed.SkillValue != 3 || len(full.Speed.Attempts.Primary) != 2 {
				t.Fatal("dados do dono perdidos")
			}
		}
	}
}
