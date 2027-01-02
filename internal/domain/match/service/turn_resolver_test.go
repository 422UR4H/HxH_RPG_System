package service_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/item"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// resolveWith builds the input for a resolution that carries no sheets — the wall and
// lifecycle paths never touch one.
func resolveWith(tn *turn.Turn, targets service.TargetReader) service.ResolveInput {
	return service.ResolveInput{
		Turn:    tn,
		Targets: targets,
		Rules:   match.NewDefaultMatchRules(),
		Weapons: item.NewWeaponsManagerFactory().Build(),
	}
}

type noopTargetReader struct{}

func (noopTargetReader) CategorizeTarget(uuid.UUID) service.TargetKind {
	return service.TargetKindUnknown
}
func (noopTargetReader) GetWall(string) (mapentity.WallSegment, bool) {
	return mapentity.WallSegment{}, false
}

func TestTurnResolver_Resolve(t *testing.T) {
	resolver := service.TurnResolver{}

	t.Run("returns non-nil TurnResolution for a Turn with only an action", func(t *testing.T) {
		tRn := makeTurn()
		res := resolver.Resolve(resolveWith(tRn, noopTargetReader{}))
		if res == nil {
			t.Fatal("expected non-nil TurnResolution")
		}
	})

	t.Run("IsSettled is false when turn has no finishedAt", func(t *testing.T) {
		tRn := makeTurn()
		res := resolver.Resolve(resolveWith(tRn, noopTargetReader{}))
		if res.IsSettled {
			t.Error("expected IsSettled=false for open turn")
		}
	})

	t.Run("IsSettled is true when turn is closed", func(t *testing.T) {
		tRn := makeTurn()
		tRn.Close(time.Now())
		res := resolver.Resolve(resolveWith(tRn, noopTargetReader{}))
		if !res.IsSettled {
			t.Error("expected IsSettled=true for closed turn")
		}
	})

	// This replaces a subtest that pinned ReactionResults — a stub list with one zero-Roll
	// entry per reaction, whose only populated field held the wrong UUID. The fact it was
	// gesturing at is reported here instead, and an OPENED reaction's outcome lands on the
	// CharacterResult of the target that sent it. See TurnResolution for why the list is gone.
	t.Run("an attached reaction is named in PendingReactions until it is opened", func(t *testing.T) {
		tRn := makeTurn()
		act := tRn.GetAction()
		reaction := makeReactionTo((&act).GetID())
		tRn.AddReaction(reaction)

		res := resolver.Resolve(resolveWith(tRn, noopTargetReader{}))

		if len(res.PendingReactions) != 1 {
			t.Fatalf("expected 1 PendingReaction, got %d", len(res.PendingReactions))
		}
		if got := res.PendingReactions[0].ActorID; got != reaction.GetActorID() {
			t.Errorf("PendingReactions[0].ActorID = %s, want the REACTOR %s",
				got, reaction.GetActorID())
		}
		if got := res.PendingReactions[0].ReactionID; got != reaction.GetID() {
			t.Errorf("PendingReactions[0].ReactionID = %s, want %s", got, reaction.GetID())
		}
	})

	// The master has to know what the engine already applied before adding a condition: a
	// reaction that swapped out a queued action carries the system's Disadvantage.
	t.Run("a pending reaction carries the engine's own bias", func(t *testing.T) {
		tRn := makeTurn()
		act := tRn.GetAction()
		reaction := makeReactionTo((&act).GetID())
		reaction.SystemBias = -1
		tRn.AddReaction(reaction)

		res := resolver.Resolve(resolveWith(tRn, noopTargetReader{}))

		if got := res.PendingReactions[0].SystemBias; got != -1 {
			t.Errorf("PendingReactions[0].SystemBias = %d, want -1", got)
		}
	})
}

func makeTurn() *turn.Turn {
	a := action.NewAction(
		uuid.New(),
		[]uuid.UUID{uuid.New()},
		uuid.Nil,
		nil,
		action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil,
	)
	return turn.NewTurn(*a)
}

// mockWallReader implements TargetReader with one pre-configured wall.
type mockWallReader struct {
	wallID string
	wall   mapentity.WallSegment
}

func (m mockWallReader) CategorizeTarget(id uuid.UUID) service.TargetKind {
	if id.String() == m.wallID {
		return service.TargetKindWallSegment
	}
	return service.TargetKindUnknown
}

func (m mockWallReader) GetWall(id string) (mapentity.WallSegment, bool) {
	if id == m.wallID {
		return m.wall, true
	}
	return mapentity.WallSegment{}, false
}

func TestTurnResolver_Resolve_WallTargets(t *testing.T) {
	resolver := service.TurnResolver{}
	wallID := uuid.New()
	wall := mapentity.WallSegment{
		ID:         wallID.String(),
		WallType:   mapentity.WallTypeDoor, // a passage: the interact case opens it
		HP:         40,
		MaxHP:      40,
		Resistance: 5,
	}
	reader := mockWallReader{wallID: wallID.String(), wall: wall}

	t.Run("Attack on wall produces WallResult with Kind=attack", func(t *testing.T) {
		a := action.NewAction(
			uuid.New(),
			[]uuid.UUID{wallID},
			uuid.Nil,
			nil,
			action.ActionSpeed{},
			nil, nil,
			&action.Attack{},
			nil, nil, nil, nil,
		)
		tRn := turn.NewTurn(*a)

		res := resolver.Resolve(resolveWith(tRn, reader))

		if len(res.WallResults) != 1 {
			t.Fatalf("expected 1 WallResult, got %d", len(res.WallResults))
		}
		if res.WallResults[0].Kind != service.WallResultKindAttack {
			t.Errorf("expected Kind=attack, got %s", res.WallResults[0].Kind)
		}
		if res.WallResults[0].UpdatedWall.ID != wallID.String() {
			t.Errorf("UpdatedWall.ID mismatch")
		}
	})

	t.Run("Interact (open) on wall produces WallResult with Kind=interact", func(t *testing.T) {
		a := action.NewAction(
			uuid.New(),
			[]uuid.UUID{wallID},
			uuid.Nil,
			nil,
			action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil,
			&action.Interact{Kind: action.InteractOpen},
		)
		tRn := turn.NewTurn(*a)

		res := resolver.Resolve(resolveWith(tRn, reader))

		if len(res.WallResults) != 1 {
			t.Fatalf("expected 1 WallResult, got %d", len(res.WallResults))
		}
		if res.WallResults[0].Kind != service.WallResultKindInteract {
			t.Errorf("expected Kind=interact, got %s", res.WallResults[0].Kind)
		}
		if !res.WallResults[0].UpdatedWall.Open {
			t.Error("expected UpdatedWall.Open=true after InteractOpen")
		}
	})

	t.Run("a destroyed wall takes nothing: no result, attack or interact", func(t *testing.T) {
		rubble := wall
		rubble.Destroyed = true
		for _, a := range []*action.Action{
			action.NewAction(uuid.New(), []uuid.UUID{wallID}, uuid.Nil, nil, action.ActionSpeed{},
				nil, nil, &action.Attack{}, nil, nil, nil, nil),
			action.NewAction(uuid.New(), []uuid.UUID{wallID}, uuid.Nil, nil, action.ActionSpeed{},
				nil, nil, nil, nil, nil, nil, &action.Interact{Kind: action.InteractOpen}),
		} {
			res := resolver.Resolve(resolveWith(turn.NewTurn(*a), mockWallReader{wallID: wallID.String(), wall: rubble}))
			if len(res.WallResults) != 0 {
				t.Errorf("expected no WallResult on a destroyed wall, got %+v", res.WallResults)
			}
		}
	})

	t.Run("opening a locked door changes nothing and says why", func(t *testing.T) {
		locked := wall
		locked.Locked = true
		a := action.NewAction(uuid.New(), []uuid.UUID{wallID}, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, &action.Interact{Kind: action.InteractOpen})
		res := resolver.Resolve(resolveWith(turn.NewTurn(*a), mockWallReader{wallID: wallID.String(), wall: locked}))
		if len(res.WallResults) != 1 {
			t.Fatalf("expected 1 WallResult, got %d", len(res.WallResults))
		}
		wr := res.WallResults[0]
		if wr.Failure != "locked" || wr.UpdatedWall.Open {
			t.Errorf("got failure=%q open=%v, want locked and still shut", wr.Failure, wr.UpdatedWall.Open)
		}
	})

	t.Run("a blow reads the live door while the failed interaction stays locked", func(t *testing.T) {
		a := action.NewAction(uuid.New(), []uuid.UUID{wallID}, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, &action.Attack{}, nil, nil, nil, &action.Interact{Kind: action.InteractToggle})
		locked := wall
		locked.Locked = true
		in := resolveWith(turn.NewTurn(*a), mockWallReader{wallID: wallID.String(), wall: locked})
		opening := resolver.Resolve(in)
		if len(opening.WallResults) != 2 || opening.WallResults[1].Failure != "locked" {
			t.Fatalf("expected attack and failed interaction, got %+v", opening.WallResults)
		}
		in.InteractionsAtOpen = opening.WallResults[1:]
		in.Targets = reader
		got := resolver.Resolve(in).WallResults
		if len(got) != 2 || got[0].Kind != service.WallResultKindAttack || got[0].UpdatedWall.Locked || got[1] != opening.WallResults[1] {
			t.Errorf("expected attack on unlocked door and original failure, got %+v", got)
		}
	})

	t.Run("lockpick has no roll yet: changes nothing, says so", func(t *testing.T) {
		a := action.NewAction(uuid.New(), []uuid.UUID{wallID}, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, &action.Interact{Kind: action.InteractLockpick})
		res := resolver.Resolve(resolveWith(turn.NewTurn(*a), reader))
		if len(res.WallResults) != 1 || res.WallResults[0].Failure != "noRoll" {
			t.Errorf("got %+v, want one noRoll result", res.WallResults)
		}
	})

	t.Run("nil targets skips wall routing", func(t *testing.T) {
		a := action.NewAction(
			uuid.New(),
			[]uuid.UUID{wallID},
			uuid.Nil,
			nil,
			action.ActionSpeed{},
			nil, nil, &action.Attack{}, nil, nil, nil, nil,
		)
		tRn := turn.NewTurn(*a)

		res := resolver.Resolve(resolveWith(tRn, nil))

		if len(res.WallResults) != 0 {
			t.Errorf("expected 0 WallResults when targets=nil, got %d", len(res.WallResults))
		}
	})
}

func TestTurnResolver_OpeningInteractionsByOccurrence(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	opened := func(id uuid.UUID) service.WallResult {
		return service.WallResult{
			UpdatedWall: mapentity.WallSegment{ID: id.String(), WallType: mapentity.WallTypeDoor, Open: true},
			Kind:        service.WallResultKindInteract,
		}
	}
	first, second := opened(a), opened(a)
	// Resultados distintos tornam visível qual ocorrência foi consumida.
	first.UpdatedWall.Locked, first.UpdatedWall.Open, first.Failure = true, false, "locked"
	doorB, doorC := opened(b), opened(c)
	for _, tc := range []struct {
		name    string
		targets []uuid.UUID
		want    []service.WallResult
	}{
		{"extra occurrence does not toggle again", []uuid.UUID{a, a, a}, []service.WallResult{first, second, doorB, doorC}},
		{"removed occurrences keep opening order", []uuid.UUID{a}, []service.WallResult{first, doorB, doorC, second}},
		{"absent wall keeps its place", []uuid.UUID{c, a}, []service.WallResult{doorC, first, doorB, second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			act := action.NewAction(uuid.New(), tc.targets, uuid.Nil, nil, action.ActionSpeed{},
				nil, nil, nil, nil, nil, nil, &action.Interact{Kind: action.InteractToggle})
			in := resolveWith(turn.NewTurn(*act), mockWallReader{wallID: a.String(), wall: second.UpdatedWall})
			opening := []service.WallResult{doorB, first, doorC, second}
			in.InteractionsAtOpen = slices.Clone(opening)
			got := service.TurnResolver{}.Resolve(in).WallResults
			if !slices.Equal(got, tc.want) {
				t.Fatalf("walls = %+v, want %+v", got, tc.want)
			}
			if !slices.Equal(in.InteractionsAtOpen, opening) {
				t.Fatal("reading the turn changed the opening interactions")
			}
		})
	}
}

// TestResolve_ClosedDodgeReserveIsRead pins the wiring from round 1 review: a closed dodge's
// banked reserve (match.Modifier, Dimension: DimDodge, Against: ScopeAllBut(originalAttacker))
// only does anything if a LATER resolution can see it. Before this fix, ResolveInput had no
// way to reach a character's ModifierLedger and deriveReflex/deriveEvasion never read
// ReactionInput.Ledger — the reserve was written and never applied, for anyone.
//
// This test goes through TurnResolver.Resolve with ResolveInput.Statuses populated, the same
// way MatchSession.ResolveTurn now populates it from its own statuses map — not a narrower
// ResolveReaction-level check, which would prove Derive reads a ledger but not that the
// resolver actually threads one to it.
func TestResolve_ClosedDodgeReserveIsRead(t *testing.T) {
	target := uuid.New()
	bankedAgainst := uuid.New() // the attacker the reserve does NOT apply to
	otherAttacker := uuid.New() // per ScopeAllBut, anyone else gets it

	ledger := match.NewModifierLedger()
	ledger.Add(match.Modifier{
		Amount: 5, Applies: match.DimDodge, Source: match.SourceSystem,
		Against: match.ScopeAllBut(bankedAgainst), ExpiresAt: match.LifetimeEndOfTurn,
		Reason: "test: banked closed dodge reserve",
	})
	statuses := map[uuid.UUID]*match.CharacterStatus{
		target: {Ledger: ledger},
	}

	dodgeTotalAgainst := func(t *testing.T, attackerID uuid.UUID) int {
		t.Helper()
		// A weak hit (5) so the passive path resolves without a reaction opened — the
		// reserve should still count, because deriveReflex reads it regardless of kind.
		tn := attackTurn(attackerID, target, []int{3, 2}, []int{1}, nil)
		in := resolveInput(t, attackerID, target, tn)
		in.Statuses = statuses
		res := service.TurnResolver{}.Resolve(in)
		if len(res.CharacterResults) != 1 {
			t.Fatalf("expected 1 character result, got %d", len(res.CharacterResults))
		}
		return res.CharacterResults[0].Dodge.Total
	}

	t.Run("against the attacker the reserve was earned against, it does not count", func(t *testing.T) {
		if got := dodgeTotalAgainst(t, bankedAgainst); got != 11 {
			t.Fatalf("dodge total = %d, want 11 (passive, no bonus)", got)
		}
	})

	t.Run("against a different attacker, the reserve counts", func(t *testing.T) {
		if got := dodgeTotalAgainst(t, otherAttacker); got != 16 {
			t.Fatalf("dodge total = %d, want 16 (11 passive + 5 reserve) — ScopeAllBut must actually be read", got)
		}
	})
}

func TestResolve_EscapeReserveWithRecovery(t *testing.T) {
	y, z := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name        string
		attacker    uuid.UUID
		kind        action.ReactionKind
		credit      int
		wantDodge   int
		wantAvoided bool
		wantLeft    int
	}{
		{"third party without credit", z, action.ReactClosedEscape, 0, 17, true, 5},
		{"third party with credit", z, action.ReactClosedEscape, 6, 17, true, 5},
		{"original attacker without credit", y, action.ReactClosedEscape, 0, 12, false, 5},
		{"original attacker with credit", y, action.ReactClosedEscape, 6, 12, false, 5},
		{"standard escape spends both", z, action.ReactEscape, 6, 17, true, 0},
		{"defensive escape spends both", z, action.ReactEscapeGuard, 6, 17, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var evasion []int
			if tc.kind == action.ReactClosedEscape {
				evasion = []int{6, 6}
			}
			re := reactionWith(tc.kind, []int{6, 6}, evasion, nil)
			x := re.GetActorID()
			tn := attackTurn(tc.attacker, x, []int{8, 8}, []int{1, 1}, nil)
			re.ReactToID = tn.ActionRef().GetID()
			category, _ := tc.kind.RequiredMoveCategory()
			re.Move = &action.Move{Category: category, FinalSpeed: 16}
			tn.AddReaction(re)
			in := resolveInput(t, tc.attacker, x, tn)

			// Duas reservas contra terceiros. O movimento já alcança o acerto em todos os casos.
			status := &match.CharacterStatus{}
			if tc.credit > 0 {
				status.Ledger.Add(match.Modifier{
					Applies: match.DimBarSpeed, Amount: tc.credit, Against: match.ScopeAnyone(),
					ExpiresAt: match.LifetimeNextOwnAct, Source: match.SourceSystem,
				})
			}
			for _, amount := range []int{2, 3} {
				status.Ledger.Add(match.Modifier{
					Applies: match.DimDodge, Amount: amount, Against: match.ScopeAllBut(y),
					ExpiresAt: match.LifetimeNextOwnAct, Source: match.SourceSystem,
				})
			}
			in.Statuses = map[uuid.UUID]*match.CharacterStatus{x: status}
			spent, changed := status.Ledger.Act(match.OwnActOf(re, []uuid.UUID{tc.attacker}))
			if changed {
				in.ActLedgers = map[uuid.UUID]*match.ModifierLedger{re.GetID(): &spent}
			}
			res := service.TurnResolver{}.Resolve(in)
			if len(res.CharacterResults) != 1 {
				t.Fatalf("got %d results, want one", len(res.CharacterResults))
			}
			result := res.CharacterResults[0]
			if result.Hit.Total != 16 || result.Escape == nil || !result.Escape.MovePassed ||
				result.Dodge.Total != tc.wantDodge || result.Avoided != tc.wantAvoided || result.Escape.Escaped != tc.wantAvoided {
				t.Errorf("hit %d, dodge %d, avoided %t, escape %+v, want hit 16, dodge %d, avoided %t",
					result.Hit.Total, result.Dodge.Total, result.Avoided, result.Escape, tc.wantDodge, tc.wantAvoided)
			}
			if status.Ledger.TotalAmount(match.DimDodge, []uuid.UUID{z}) != tc.wantLeft || status.Ledger.TotalAmount(match.DimBarSpeed, nil) != 0 {
				t.Errorf("ledger %+v, want reserve %d and no credit", status.Ledger.All(), tc.wantLeft)
			}
		})
	}
}
