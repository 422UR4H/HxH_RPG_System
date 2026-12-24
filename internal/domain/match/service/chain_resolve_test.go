package service_test

import (
	"testing"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/item"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// chainHitTurn monta um ataque de espada contra um personagem, com os dados já caídos e o
// efeito da corrente na ação — o estado que a sessão entrega ao resolvedor.
func chainHitTurn(t *testing.T, targets []uuid.UUID, chain action.ChainEffect) (*turn.Turn, uuid.UUID) {
	t.Helper()
	sword := enum.Sword
	actorID := uuid.New()
	atk := &action.Attack{
		Weapon: &sword,
		Hit: action.RollCheck{
			SkillName: enum.Accuracy.String(),
			Attempts:  action.RollAttempts{Primary: []int{6, 4}},
		},
		Damage: action.RollCheck{Attempts: action.RollAttempts{Primary: []int{7, 3}}},
	}
	a := action.NewAction(actorID, targets, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, atk, nil, nil, nil, nil)
	a.Chain = chain
	return turn.NewTurn(*a), actorID
}

func resolveChainHit(t *testing.T, chain action.ChainEffect) *service.TurnResolution {
	t.Helper()
	target := uuid.New()
	tn, actorID := chainHitTurn(t, []uuid.UUID{target}, chain)
	return service.TurnResolver{}.Resolve(service.ResolveInput{
		Turn:    tn,
		Sheets:  map[uuid.UUID]*csSheet.CharacterSheet{actorID: plainSheet(t), target: plainSheet(t)},
		Targets: charTargets{chars: map[uuid.UUID]bool{target: true}},
		Rules:   match.NewDefaultMatchRules(),
		Weapons: item.NewWeaponsManagerFactory().Build(),
	})
}

func TestChainBonusAddsToHit(t *testing.T) {
	base := resolveChainHit(t, action.ChainEffect{})
	with := resolveChainHit(t, action.ChainEffect{Bonus: 5})
	if len(base.CharacterResults) != 1 || len(with.CharacterResults) != 1 {
		t.Fatalf("results = %d / %d, want 1 / 1", len(base.CharacterResults), len(with.CharacterResults))
	}
	b, w := base.CharacterResults[0].Hit, with.CharacterResults[0].Hit
	if w.Total != b.Total+5 {
		t.Errorf("Hit.Total = %d, want %d", w.Total, b.Total+5)
	}
	if w.Modifier != b.Modifier+5 {
		t.Errorf("Hit.Modifier = %d, want %d", w.Modifier, b.Modifier+5)
	}
}

func TestChainSkippedAttackDoesNotLand(t *testing.T) {
	res := resolveChainHit(t, action.ChainEffect{Skipped: true})
	if len(res.CharacterResults) != 0 {
		t.Errorf("CharacterResults = %d, want 0 — a fallen attack does not happen", len(res.CharacterResults))
	}
	if len(res.Blows) != 0 {
		t.Errorf("Blows = %d, want 0", len(res.Blows))
	}
	if res.ActionResult.Total != 0 || res.ActionResult.SkillName != "" {
		t.Errorf("ActionResult = %+v, want zero", res.ActionResult)
	}
}

func TestChainSkippedAttackDoesNotHitWall(t *testing.T) {
	wallID := uuid.New()
	wall := mapentity.WallSegment{ID: wallID.String(), WallType: mapentity.WallTypeDoor, HP: 40, MaxHP: 40, Resistance: 5}
	reader := mockWallReader{wallID: wallID.String(), wall: wall}
	a := action.NewAction(uuid.New(), []uuid.UUID{wallID}, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, &action.Attack{}, nil, nil, nil, nil)
	a.Chain = action.ChainEffect{Skipped: true}
	res := service.TurnResolver{}.Resolve(resolveWith(turn.NewTurn(*a), reader))
	if len(res.WallResults) != 0 {
		t.Errorf("WallResults = %d, want 0 — the fallen attack does not strike the wall", len(res.WallResults))
	}
}

func TestChainSkippedInteractChangesNoWall(t *testing.T) {
	wallID := uuid.New()
	wall := mapentity.WallSegment{ID: wallID.String(), WallType: mapentity.WallTypeDoor, HP: 40, MaxHP: 40, Resistance: 5}
	reader := mockWallReader{wallID: wallID.String(), wall: wall}
	build := func(chain action.ChainEffect) *service.TurnResolution {
		a := action.NewAction(uuid.New(), []uuid.UUID{wallID}, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, &action.Interact{Kind: action.InteractOpen})
		a.Chain = chain
		return service.TurnResolver{}.Resolve(resolveWith(turn.NewTurn(*a), reader))
	}
	if got := len(build(action.ChainEffect{}).WallResults); got != 1 {
		t.Fatalf("control: WallResults = %d, want 1", got)
	}
	if got := len(build(action.ChainEffect{InteractSkipped: true}).WallResults); got != 0 {
		t.Errorf("WallResults = %d, want 0 — the fallen interaction changes no wall", got)
	}
}

func withChain(r *action.Action, c action.ChainEffect) *action.Action {
	r.Chain = c
	return r
}

func TestReactionChainBonusAddsToDodge(t *testing.T) {
	dice := []int{5, 4}
	base := service.ResolveReaction(reactionInput(t, action.ReactDodge, reactionWith(action.ReactDodge, dice, nil, nil), 20))
	with := service.ResolveReaction(reactionInput(t, action.ReactDodge,
		withChain(reactionWith(action.ReactDodge, dice, nil, nil), action.ChainEffect{Bonus: 4}), 20))
	if with.Dodge.Total != base.Dodge.Total+4 || with.Dodge.Modifier != base.Dodge.Modifier+4 {
		t.Errorf("Dodge total/modifier = %d/%d, want %d/%d",
			with.Dodge.Total, with.Dodge.Modifier, base.Dodge.Total+4, base.Dodge.Modifier+4)
	}
}

func TestReactionChainBonusAddsToRepel(t *testing.T) {
	dice := []int{5, 4}
	base := service.ResolveReaction(reactionInput(t, action.ReactRepel, reactionWith(action.ReactRepel, nil, nil, dice), 20))
	with := service.ResolveReaction(reactionInput(t, action.ReactRepel,
		withChain(reactionWith(action.ReactRepel, nil, nil, dice), action.ChainEffect{Bonus: 4}), 20))
	if with.Repel.Total != base.Repel.Total+4 || with.Repel.Modifier != base.Repel.Modifier+4 {
		t.Errorf("Repel total/modifier = %d/%d, want %d/%d",
			with.Repel.Total, with.Repel.Modifier, base.Repel.Total+4, base.Repel.Modifier+4)
	}
}

func TestReactionChainBonusAddsToClosedDodgeBothRolls(t *testing.T) {
	mk := func(c action.ChainEffect) service.ReactionOutcome {
		r := withChain(reactionWith(action.ReactClosedDodge, []int{10, 8}, []int{9, 4}, nil), c)
		return service.ResolveReaction(reactionInput(t, action.ReactClosedDodge, r, 12))
	}
	base, with := mk(action.ChainEffect{}), mk(action.ChainEffect{Bonus: 3})
	// Reflexo 18, Evasion 13: o dodge é a Evasion; a reserva (diferença) não muda.
	if with.Evasion.Total != base.Evasion.Total+3 {
		t.Errorf("Evasion = %d, want %d", with.Evasion.Total, base.Evasion.Total+3)
	}
	if with.Dodge.Total != base.Dodge.Total+3 {
		t.Errorf("Dodge = %d, want %d — the margin reaches both rolls, so the worse one moves by it",
			with.Dodge.Total, base.Dodge.Total+3)
	}
	if len(with.Payouts) != 1 || len(base.Payouts) != 1 || with.Payouts[0].Amount != base.Payouts[0].Amount {
		t.Errorf("payouts = %+v vs %+v, want the same reserve", with.Payouts, base.Payouts)
	}
}

func TestReactionChainSkippedWithOpenGuardFallsToRolledDefense(t *testing.T) {
	kinds := []action.ReactionKind{action.ReactDodge, action.ReactEscape, action.ReactClosedEscape, action.ReactRepel}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			skipped := action.ChainEffect{Skipped: true}
			// Dados de esquiva/repelir altíssimos: se fossem lidos, o golpe seria evitado.
			r := withChain(reactionWith(kind, []int{10, 10}, []int{10, 10}, []int{10, 10}), skipped)
			r.Move = &action.Move{}
			// Sem dados da defesa: pede o conjunto pelo endereço da defesa.
			in := reactionInput(t, kind, r, 20)
			in.Effects = []statuseffect.Effect{{Kind: statuseffect.KindOpenGuard}}
			out := service.ResolveReaction(in)
			if out.Avoided {
				t.Error("Avoided = true, want false — the reaction fell")
			}
			if out.Escape != nil {
				t.Errorf("Escape = %+v, want nil", out.Escape)
			}
			if out.Defense.Passive {
				t.Error("Defense is passive, want it rolled (RolledOnly)")
			}
			if len(out.DiceShort) != 1 || out.DiceShort[0].Ref.Field != action.FieldDefense {
				t.Fatalf("DiceShort = %+v, want one shortage on the defense", out.DiceShort)
			}
			if out.Dodge.Total != 0 || out.Repel.Total != 0 {
				t.Errorf("dodge/repel were read (%d/%d), want neither", out.Dodge.Total, out.Repel.Total)
			}

			// Com os dados caídos, a defesa é lida com eles.
			r.DefaultDefense = &action.RollCheck{
				SkillName: enum.Defense.String(), Attempts: action.RollAttempts{Primary: []int{6, 6}},
			}
			out = service.ResolveReaction(in)
			if out.Defense.Total != 12 || out.Defense.Passive || len(out.DiceShort) != 0 {
				t.Errorf("Defense = %+v short=%v, want a rolled 12", out.Defense, out.DiceShort)
			}
			if !out.Defended {
				t.Error("Defended = false, want true: 12 clears the hit of 20 less one ladder step")
			}
		})
	}

	t.Run("a status that removed the default defense still removes it", func(t *testing.T) {
		r := withChain(reactionWith(action.ReactDodge, nil, nil, nil), action.ChainEffect{Skipped: true})
		r.WithoutDefaultDefense = true
		out := service.ResolveReaction(reactionInput(t, action.ReactDodge, r, 20))
		if out.Defended || len(out.DiceShort) != 0 {
			t.Errorf("Defended=%v short=%v, want nothing", out.Defended, out.DiceShort)
		}
	})
}

func TestReactionChainSkippedNothingStaysNothing(t *testing.T) {
	r := withChain(reactionWith(action.ReactNothing, nil, nil, nil), action.ChainEffect{Skipped: true})
	out := service.ResolveReaction(reactionInput(t, action.ReactNothing, r, 9))
	if out.Avoided || out.Defended || len(out.DiceShort) != 0 {
		t.Errorf("out = %+v, want nothing at all", out)
	}
}
