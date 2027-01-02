package skilltest_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func TestSeesInHistory(t *testing.T) {
	p, other := uuid.New(), uuid.New()
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	before, after := at.Add(-time.Second), at.Add(time.Second)
	cases := []struct {
		name     string
		granted  time.Time
		resolved *time.Time
		player   uuid.UUID
		want     bool
	}{
		{"granted before it happened", before, &at, p, true},
		{"granted at the same instant", at, &at, p, true},
		{"granted after it happened", after, &at, p, false},
		{"not a viewer", before, &at, other, false},
		{"unresolved counts until now", before, nil, p, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			chk := &skilltest.Check{ResolvedAt: c.resolved,
				Viewers: []skilltest.Viewer{{PlayerID: p, GrantedAt: c.granted}}}
			if got := skilltest.SeesInHistory(chk, c.player); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestProjectChainForStepsKeepOnlyTheTestsTheReaderReads(t *testing.T) {
	owner, other := uuid.New(), uuid.New()
	actor := uuid.New()
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	rolled := func(display skilltest.DisplayMode, viewers ...skilltest.Viewer) *skilltest.Check {
		return &skilltest.Check{ID: uuid.New(), CharacterID: actor, Display: display,
			State: skilltest.StateRolled, ResolvedAt: &at, Viewers: viewers}
	}
	read := rolled(skilltest.DisplayAfterRoll, skilltest.Viewer{PlayerID: owner, GrantedAt: at})
	secret := rolled(skilltest.DisplaySecret)
	others := rolled(skilltest.DisplayAfterRoll, skilltest.Viewer{PlayerID: other, GrantedAt: at})
	ch := &skilltest.Chain{ActorID: actor, HappenedAt: &at, Tests: []*skilltest.Check{read, secret, others},
		Steps: []skilltest.Step{
			{Kind: skilltest.StepMove},
			{Kind: skilltest.StepTest, TestID: secret.ID},
			{Kind: skilltest.StepTest, TestID: read.ID},
			{Kind: skilltest.StepTest, TestID: others.ID},
			{Kind: skilltest.StepAttack},
		}}
	for _, history := range []bool{false, true} {
		proj, ok := skilltest.ProjectChainFor(ch, skilltest.ChainReader{
			Player: owner, Perceives: true, History: history,
			Owns: func(c uuid.UUID) bool { return c == actor },
		})
		want := []skilltest.Step{{Kind: skilltest.StepMove}, {Kind: skilltest.StepTest, TestID: read.ID}, {Kind: skilltest.StepAttack}}
		if !ok || len(proj.Tests) != 1 || !slices.Equal(proj.Steps, want) {
			t.Fatalf("history=%v: proj = %+v (ok %v), want steps %+v", history, proj, ok, want)
		}
	}
}

// Sem prova de leitura da oposição (inclusive nas correntes antigas), ser dono do
// teste permite ver o resultado. Mesmo a reação do dono pode carregar a falta.
func TestRestraintWithoutOppositionReaders(t *testing.T) {
	player, effect := uuid.New(), uuid.New()
	at := time.Now()
	check := &skilltest.Check{
		ID: uuid.New(), CharacterID: uuid.New(), Against: &effect, Display: skilltest.DisplayExplicit,
		State: skilltest.StateRolled, ResolvedAt: &at, Viewers: []skilltest.Viewer{{PlayerID: player, GrantedAt: at}},
		Difficulty: skilltest.Difficulty{Value: 20}, Outcome: &service.RollOutcome{Total: 16, Dice: []int{8, 8}},
	}
	ch := skilltest.Chain{Origin: skilltest.OriginReaction, Tests: []*skilltest.Check{check},
		Steps: []skilltest.Step{{Kind: skilltest.StepTest, TestID: check.ID}, {Kind: skilltest.StepReaction}}}
	for _, history := range []bool{false, true} {
		r := skilltest.ChainReader{Player: player, History: history, Owns: func(id uuid.UUID) bool { return id == check.CharacterID }}
		p, ok := skilltest.ProjectChainFor(&ch, r)
		if !ok || len(p.Tests) != 1 {
			t.Fatalf("missing public check: %+v", p)
		}
		v := p.Tests[0].View
		if v.Difficulty != nil || v.Margin != nil || v.Breaks != nil || v.Total == nil || *v.Total != 16 || v.Passed == nil || *v.Passed || !skilltest.HidesFinalTotal(&ch, r) {
			t.Errorf("history=%t: leaked opposition or lost public outcome: %+v", history, v)
		}
	}
}
