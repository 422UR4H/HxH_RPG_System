package service_test

import (
	"slices"
	"testing"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/item"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

func TestStoppedAttackProjection(t *testing.T) {
	actor, repeller, next, last := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	build := func(repelDie int) *service.TurnResolution {
		t.Helper()
		repel := action.NewAction(repeller, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		repel.ReactionKind = action.ReactRepel
		repel.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: enum.Repel.String(), Attempts: action.RollAttempts{Primary: []int{repelDie, 4}}}}
		nothing := action.NewAction(next, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		nothing.ReactionKind = action.ReactNothing
		sword := enum.Sword
		turn := areaTurn(t, actor, []uuid.UUID{repeller, next, last}, []int{6, 4}, []int{7, 3}, &sword,
			map[int]*action.Action{0: repel, 1: nothing}, []int{0, 1})
		return service.TurnResolver{}.Resolve(service.ResolveInput{
			Turn: turn, Sheets: map[uuid.UUID]*csSheet.CharacterSheet{actor: plainSheet(t), repeller: plainSheet(t), next: plainSheet(t), last: plainSheet(t)},
			Targets: charTargets{chars: map[uuid.UUID]bool{repeller: true, next: true, last: true}},
			Rules:   match.NewDefaultMatchRules(), Weapons: item.NewWeaponsManagerFactory().Build(),
		})
	}
	res := build(7)
	both := map[uuid.UUID]bool{actor: true, repeller: true}
	hiddenRepel := map[uuid.UUID]bool{res.CharacterResults[0].ReactionID: true}
	for _, tc := range []struct {
		name string
		view service.Viewer
		want []uuid.UUID
	}{
		{"master", service.Viewer{IsMaster: true, Hidden: both}, []uuid.UUID{repeller, next, last}},
		{"repeller visible", service.Viewer{Hidden: map[uuid.UUID]bool{actor: true}}, []uuid.UUID{repeller, next, last}},
		{"attacker visible", service.Viewer{Hidden: map[uuid.UUID]bool{repeller: true}}, []uuid.UUID{next, last}},
		{"neither visible", service.Viewer{Hidden: both}, nil},
		{"repeller visible only as reactor", service.Viewer{Hidden: both, HiddenReactions: map[uuid.UUID]bool{}}, []uuid.UUID{next, last}},
		{"attacker visible only at opening", service.Viewer{Hidden: both, HiddenReactions: hiddenRepel, SawAttackerAtOpen: true}, []uuid.UUID{next, last}},
		{"repeller hidden at reaction", service.Viewer{Hidden: both, HiddenReactions: hiddenRepel}, nil},
		{"next target owner sees neither", service.Viewer{Hidden: both, Owns: map[uuid.UUID]bool{next: true}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := service.ProjectResolution(res, tc.view)
			var targets, blows []uuid.UUID
			for _, cr := range got.CharacterResults {
				targets = append(targets, cr.TargetID)
				if cr.TargetID == next && (!cr.AttackStopped || cr.EffectiveDamage != 0 || cr.ReactionKind != "nothing") {
					t.Fatalf("next target = %+v", cr)
				}
			}
			for _, blow := range got.Blows {
				blows = append(blows, blow.GetTargetID())
			}
			if !slices.Equal(targets, tc.want) || !slices.Equal(blows, tc.want) || got.HiddenTargetsHit != 0 {
				t.Fatalf("targets %v, blows %v, anonymous hits %d, want %v and zero", targets, blows, got.HiddenTargetsHit, tc.want)
			}
		})
	}
	t.Run("near miss passes the hit to the next target", func(t *testing.T) {
		got := service.ProjectResolution(build(5), service.Viewer{Hidden: both})
		if len(got.CharacterResults) != 2 || got.CharacterResults[0].TargetID != next || got.CharacterResults[0].AttackStopped || got.CharacterResults[0].EffectiveDamage == 0 {
			t.Fatalf("next target should be hit: %+v", got.CharacterResults)
		}
	})
}

// Dois personagens podem obter sucesso no teste de Repelir. O primeiro já
// parou o golpe. Enxergar o segundo não dá acesso ao restante da cadeia.
func TestOnlyTheRepelThatStoppedTheChainDeterminesVisibility(t *testing.T) {
	actor, before, stopper, laterRepel, escape := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	res := &service.TurnResolution{
		AttackerID: actor,
		CharacterResults: []service.CharacterResult{
			{TargetID: before, EffectiveDamage: 3},
			{TargetID: stopper, Avoided: true, ReactionStopsAttack: true},
			{TargetID: laterRepel, AttackStopped: true, Avoided: true, ReactionStopsAttack: true},
			{TargetID: escape, AttackStopped: true, Escape: &service.EscapeResult{Landing: &[3]int{1, 2, 0}}},
		},
	}
	// Um resultado antigo sem o id da reação só tem a percepção da ficha.
	hidden := service.Viewer{Hidden: map[uuid.UUID]bool{actor: true, stopper: true}, HiddenReactions: map[uuid.UUID]bool{}}
	got := service.ProjectResolution(res, hidden)
	if len(got.CharacterResults) != 1 || got.CharacterResults[0].TargetID != before || got.CharacterResults[0].EffectiveDamage != 3 || got.HiddenTargetsHit != 0 {
		t.Fatalf("only the hit preceding the first repel should remain: %+v", got)
	}
	delete(hidden.Hidden, stopper)
	shown := service.ProjectResolution(res, hidden)
	if len(shown.CharacterResults) != 4 || shown.CharacterResults[3].Escape == nil || shown.CharacterResults[3].Escape.Landing == nil {
		t.Fatalf("revealing the first repeller did not restore the escape: %+v", shown)
	}
}
