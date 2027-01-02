package matchsession_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A corrente de testes chega com a ação, rola uma vez e segue a ação (spec fase 2, §5).

type chainFixture struct {
	*skillTestFixture
	src *countingSource
}

func newChainFixture(t *testing.T) *chainFixture {
	t.Helper()
	f := newSkillTestFixture(t)
	src := &countingSource{face: 5}
	f.s.SetRollSource(src)
	return &chainFixture{skillTestFixture: f, src: src}
}

func (f *chainFixture) subjects(skills ...enum.SkillName) []skilltest.Subject {
	var out []skilltest.Subject
	for _, k := range skills {
		out = append(out, skilltest.Subject{Skill: k})
	}
	return out
}

func moveOnly(actor uuid.UUID) *action.Action {
	return dashBy(actor)
}

func attackOn(actor uuid.UUID, targets ...uuid.UUID) *action.Action {
	sword := enum.Sword
	return action.NewAction(actor, targets, uuid.Nil, nil, action.ActionSpeed{}, nil, nil,
		&action.Attack{Weapon: &sword, Hit: action.RollCheck{SkillName: enum.Accuracy.String()}},
		nil, nil, nil, nil)
}

func bareAction(actor uuid.UUID) *action.Action {
	return action.NewAction(actor, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
}

func stepKinds(c *skilltest.Chain) []skilltest.StepKind {
	var out []skilltest.StepKind
	for _, st := range c.Steps {
		out = append(out, st.Kind)
	}
	return out
}

func sameKinds(a, b []skilltest.StepKind) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestEnqueueWithChainRollsTestsOnArrival(t *testing.T) {
	f := newChainFixture(t)
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics, enum.Stealth)}

	a := bareAction(f.chars[0])
	before := f.src.rolls
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatalf("EnqueueActionWithChain: %v", err)
	}
	perSet := (f.src.rolls - before) / 2
	if perSet == 0 || f.src.rolls-before != 2*perSet {
		t.Fatalf("%d dice fell for two tests", f.src.rolls-before)
	}
	c := f.s.Chain(a.GetID())
	if c == nil || len(c.Tests) != 2 || a.Chain.Tests != 2 {
		t.Fatalf("chain = %+v, a.Chain = %+v", c, a.Chain)
	}
	for _, ck := range c.Tests {
		if ck.Producer != skilltest.ProducerPlayer || ck.Origin.Kind != skilltest.OriginAction || ck.Origin.ActionID != a.GetID() ||
			!ck.NoDifficulty || ck.Display != skilltest.DisplayAfterRoll || ck.State != skilltest.StateRolled || ck.Outcome == nil {
			t.Fatalf("check = %+v", ck)
		}
	}
	// Ler de novo (resolver o turno, mudar status) não rola nada.
	after := f.src.rolls
	f.s.ReplaceStatusEffects(f.chars[0], nil)
	mustOpen(t, f.s)
	if f.src.rolls != after {
		t.Fatalf("reading rolled %d dice", f.src.rolls-after)
	}

	t.Run("NPC do mestre: producer system", func(t *testing.T) {
		n := bareAction(f.npc)
		if err := f.s.EnqueueActionWithChain(f.master, n, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
			t.Fatal(err)
		}
		if got := f.s.Chain(n.GetID()).Tests[0].Producer; got != skilltest.ProducerSystem {
			t.Fatalf("producer = %s, want system", got)
		}
	})

	t.Run("Tato vai sempre no toque", func(t *testing.T) {
		g := bareAction(f.chars[1])
		spec := &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Tact, Face: statuseffect.FaceTouch}}}
		if err := f.s.EnqueueActionWithChain(f.players[1], g, spec); err != nil {
			t.Fatal(err)
		}
		if face := f.s.Chain(g.GetID()).Tests[0].Subject.Face; face != "" {
			t.Fatalf("face = %q, want the default touch", face)
		}
	})
}

func TestEnqueueWithChainDefaultOrder(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	a.Move = &action.Move{Category: enum.Dash, Position: [3]int{1, 1, 0}}
	a.Interact = &action.Interact{}
	if err := f.s.EnqueueActionWithChain(f.players[0], a,
		&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics, enum.Stealth)}); err != nil {
		t.Fatal(err)
	}
	want := []skilltest.StepKind{skilltest.StepMove, skilltest.StepTest, skilltest.StepTest, skilltest.StepAttack, skilltest.StepInteract}
	if got := stepKinds(f.s.Chain(a.GetID())); !sameKinds(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}
}

func TestEnqueueWithChainRefusesMismatch(t *testing.T) {
	two := func(f *chainFixture) []skilltest.Subject { return f.subjects(enum.Acrobatics, enum.Stealth) }
	cases := []struct {
		name  string
		build func(f *chainFixture) (*action.Action, *matchsession.ChainSpec)
	}{
		{"attack step without Attack", func(f *chainFixture) (*action.Action, *matchsession.ChainSpec) {
			return bareAction(f.chars[0]), &matchsession.ChainSpec{Tests: two(f), Steps: []matchsession.ChainStepSpec{
				{Kind: skilltest.StepTest, Test: 0}, {Kind: skilltest.StepTest, Test: 1}, {Kind: skilltest.StepAttack}}}
		}},
		{"missing move", func(f *chainFixture) (*action.Action, *matchsession.ChainSpec) {
			return moveOnly(f.chars[0]), &matchsession.ChainSpec{Tests: two(f), Steps: []matchsession.ChainStepSpec{
				{Kind: skilltest.StepTest, Test: 0}, {Kind: skilltest.StepTest, Test: 1}}}
		}},
		{"repeated test", func(f *chainFixture) (*action.Action, *matchsession.ChainSpec) {
			return bareAction(f.chars[0]), &matchsession.ChainSpec{Tests: two(f), Steps: []matchsession.ChainStepSpec{
				{Kind: skilltest.StepTest, Test: 0}, {Kind: skilltest.StepTest, Test: 0}}}
		}},
		{"unreferenced test", func(f *chainFixture) (*action.Action, *matchsession.ChainSpec) {
			return bareAction(f.chars[0]), &matchsession.ChainSpec{Tests: two(f), Steps: []matchsession.ChainStepSpec{
				{Kind: skilltest.StepTest, Test: 0}}}
		}},
		{"eleven tests", func(f *chainFixture) (*action.Action, *matchsession.ChainSpec) {
			var subs []skilltest.Subject
			for i := 0; i < 11; i++ {
				subs = append(subs, skilltest.Subject{Skill: enum.Acrobatics})
			}
			return bareAction(f.chars[0]), &matchsession.ChainSpec{Tests: subs}
		}},
		{"invalid subject", func(f *chainFixture) (*action.Action, *matchsession.ChainSpec) {
			return bareAction(f.chars[0]), &matchsession.ChainSpec{Tests: []skilltest.Subject{{}}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newChainFixture(t)
			a, spec := c.build(f)
			err := f.s.EnqueueActionWithChain(f.players[0], a, spec)
			if !errors.Is(err, matchsession.ErrChainInvalid) && !errors.Is(err, matchsession.ErrSkillTestInvalid) {
				t.Fatalf("err = %v, want a chain refusal", err)
			}
			if len(f.s.PendingActions()) != 0 || f.src.rolls != 0 || f.s.Chain(a.GetID()) != nil || a.Chain.Tests != 0 {
				t.Fatalf("a refusal left traces: queue %d, dice %d", len(f.s.PendingActions()), f.src.rolls)
			}
		})
	}
}

func TestTestOnlyActionChargesActionBar(t *testing.T) {
	f := newChainFixture(t)
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	if bars := a.Bars(); len(bars) != 1 || bars[0] != action.BarAction {
		t.Fatalf("bars = %v, want only the action bar", bars)
	}
}

func TestMoveWithTestChargesBothBars(t *testing.T) {
	f := newChainFixture(t)
	a := moveOnly(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	if bars := a.Bars(); len(bars) != 2 {
		t.Fatalf("bars = %v, want action and move", bars)
	}
}

// reactionRig abre um ataque de chars[0] em chars[1] e devolve a ação de reação a mandar.
func (f *chainFixture) reactionRig(t *testing.T) (turnAction uuid.UUID, react func(spec *matchsession.ChainSpec) (*action.Action, error)) {
	t.Helper()
	atk := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueAction(f.players[0], atk); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, f.s)
	return atk.GetID(), func(spec *matchsession.ChainSpec) (*action.Action, error) {
		r := action.NewAction(f.chars[1], nil, atk.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil,
			&action.Dodge{RollCheck: action.RollCheck{SkillName: enum.Reflex.String()}}, nil, nil)
		r.ReactionKind = action.ReactDodge
		_, _, err := f.s.AttachReactionWithChain(f.players[1], r, spec)
		return r, err
	}
}

func TestAttachReactionWithChainPutsTestsBeforeReaction(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics, enum.Stealth)})
	if err != nil {
		t.Fatal(err)
	}
	c := f.s.Chain(r.GetID())
	want := []skilltest.StepKind{skilltest.StepTest, skilltest.StepTest, skilltest.StepReaction}
	if c == nil || !sameKinds(stepKinds(c), want) || c.Origin != skilltest.OriginReaction || c.Tests[0].Origin.Kind != skilltest.OriginReaction {
		t.Fatalf("chain = %+v, want steps %v", c, want)
	}
}

func TestAttachReactionWithChainRefusesSteps(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	rolls := f.src.rolls
	r, err := react(&matchsession.ChainSpec{
		Tests: f.subjects(enum.Acrobatics),
		Steps: []matchsession.ChainStepSpec{{Kind: skilltest.StepTest, Test: 0}, {Kind: skilltest.StepReaction}},
	})
	if !errors.Is(err, matchsession.ErrChainInvalid) {
		t.Fatalf("err = %v, want ErrChainInvalid", err)
	}
	if f.s.Chain(r.GetID()) != nil || f.src.rolls != rolls {
		t.Fatal("a refused reaction left a chain or dice")
	}
}

func TestChainWalkWritesChainEffect(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(a.GetID()).Tests[0]
	ck.NoDifficulty = false
	ck.Difficulty = skilltest.Difficulty{Value: 5}
	tn := mustOpen(t, f.s)
	f.s.ResolveTurn(tn)
	got := tn.ActionRef().Chain
	want := ck.Outcome.Total - 5
	if got.Bonus != want || got.Tests != 1 || got.Skipped {
		t.Fatalf("chain effect = %+v, want bonus %d", got, want)
	}
}

func TestChainRederivesOnStatusChange(t *testing.T) {
	f := newChainFixture(t)
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(a.GetID()).Tests[0]
	before := ck.Outcome.Total
	rolls := f.src.rolls
	// Debilitado físico com penalidade pesa em toda perícia física do ator.
	weak := effectOf(f.chars[0], statuseffect.KindWeakened, statuseffect.Params{Penalty: 4})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(f.s, f.chars[0], weak)
	if ck.Outcome.Total != before-4 {
		t.Fatalf("total %d -> %d, want a 4 point drop", before, ck.Outcome.Total)
	}
	if f.src.rolls != rolls {
		t.Fatalf("the status change rolled %d dice", f.src.rolls-rolls)
	}
}

func TestChainAutoFailChangesWithTheReading(t *testing.T) {
	f := newChainFixture(t)
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Hearing)}); err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(a.GetID()).Tests[0]
	rolls := f.src.rolls
	cause := effectOf(f.chars[0], statuseffect.KindSense, statuseffect.Params{Level: statuseffect.SenseNullified})
	cause.Sense = statuseffect.SenseHearing
	changeStatus(f.s, f.chars[0], cause)
	if !ck.Outcome.AutoFailed || !slices.Equal(ck.AutoFailEffectIDs, []uuid.UUID{cause.ID}) {
		t.Errorf("causes = %v, want hearing %s", ck.AutoFailEffectIDs, cause.ID)
	}
	changeStatus(f.s, f.chars[0])
	if ck.Outcome.AutoFailed || len(ck.AutoFailEffectIDs) != 0 || len(ck.AutoFailKinds) != 0 || f.src.rolls != rolls {
		t.Fatalf("expected the original roll without causes, got %+v (%d new rolls)", ck, f.src.rolls-rolls)
	}
}

func TestChainDroppedWithCancel(t *testing.T) {
	f := newChainFixture(t)
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CancelAction(f.players[0], a.GetID()); err != nil {
		t.Fatal(err)
	}
	if f.s.Chain(a.GetID()) != nil || len(f.s.Chains()) != 0 {
		t.Fatal("the chain outlived the cancelled action")
	}
}

func TestChainDroppedWithConsume(t *testing.T) {
	f := newChainFixture(t)
	// chars[1] tem uma ação com corrente na fila; o ataque de chars[0] abre, e a reação não
	// livre de chars[1] a consome.
	q := moveOnly(f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[1], q, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	atk := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueAction(f.players[0], atk); err != nil {
		t.Fatal(err)
	}
	// O ataque precisa abrir antes da ação de chars[1]: puxa-se pelo id.
	if _, err := f.s.PullAction(atk.GetID()); err != nil {
		t.Fatal(err)
	}
	// Uma fuga padrão cobra as barras e consome o que o personagem tem pendente.
	r := action.NewAction(f.chars[1], nil, atk.GetID(), nil, action.ActionSpeed{}, nil,
		&action.Move{Category: enum.Dash, Position: [3]int{3, 3, 0}}, nil, nil, nil, nil, nil)
	r.ReactionKind = action.ReactEscape
	if _, _, err := f.s.AttachReactionWithChain(f.players[1], r, nil); err != nil {
		t.Fatal(err)
	}
	if f.s.IsQueued(q.GetID()) {
		t.Fatal("setup: the reaction should have consumed the queued action")
	}
	if f.s.Chain(q.GetID()) != nil {
		t.Fatal("the chain outlived the consumed action")
	}
}

func TestChainDroppedWithStatusDrop(t *testing.T) {
	f := newChainFixture(t)
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	changeStatus(f.s, f.chars[0], kindOnly(f.chars[0], statuseffect.KindStunned))
	if f.s.IsQueued(a.GetID()) {
		t.Fatal("setup: the status should have dropped the action")
	}
	if f.s.Chain(a.GetID()) != nil {
		t.Fatal("the chain outlived the dropped action")
	}
}

func TestChainDroppedWithUnseat(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)})
	if err != nil {
		t.Fatal(err)
	}
	if f.s.Chain(r.GetID()) == nil {
		t.Fatal("setup: no chain")
	}
	// Um status que proíbe a reação a tira do turno (DropUnopened) e senta outra.
	changeStatus(f.s, f.chars[1], kindOnly(f.chars[1], statuseffect.KindStunned))
	if f.s.Chain(r.GetID()) != nil {
		t.Fatal("the chain outlived the reaction that left the turn")
	}
}

func TestChainOfDeclaredReactionSurvivesReplacingSeated(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	r1, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)})
	if err != nil {
		t.Fatal(err)
	}
	if f.s.Chain(r1.GetID()) == nil || len(f.s.Chains()) != 1 {
		t.Fatalf("chains = %d", len(f.s.Chains()))
	}
}

func TestForgetClosedChains(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	tn := mustOpen(t, f.s)
	if _, err := f.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	if f.s.Chain(a.GetID()) == nil {
		t.Fatal("closing the turn must not erase the chain")
	}
	if _, err := f.s.CloseRound(); err != nil {
		t.Fatal(err)
	}
	f.s.ForgetClosedChains(tn)
	if f.s.Chain(a.GetID()) != nil || len(f.s.Chains()) != 0 {
		t.Fatal("ForgetClosedChains left the chain")
	}
}

func TestPeekTurnResolutionLeavesChainsUntouched(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	tn := mustOpen(t, f.s)
	f.s.ResolveTurn(tn)
	c := f.s.Chain(a.GetID())
	// Um viés que pede dados novos e uma CD mudariam o que um walk escreveria.
	c.Tests[0].Condition.Bias = 3
	c.Tests[0].NoDifficulty = false
	before := c.Clone()
	effect := tn.ActionRef().Chain
	rolls := f.src.rolls

	f.s.PeekTurnResolution(tn)

	if f.src.rolls != rolls {
		t.Fatalf("Peek drew %d dice", f.src.rolls-rolls)
	}
	if !reflect.DeepEqual(before, c.Clone()) || tn.ActionRef().Chain != effect {
		t.Fatal("Peek changed the chain or its effect on the action")
	}
}

func TestStatusRestoredActionKeepsItsChain(t *testing.T) {
	f := newChainFixture(t)
	first := bareAction(f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[1], first, &matchsession.ChainSpec{Tests: f.subjects(enum.Stealth)}); err != nil {
		t.Fatal(err)
	}
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics, enum.Stealth)}); err != nil {
		t.Fatal(err)
	}
	chain := f.s.Chain(a.GetID())
	dice := [][]int{chain.Tests[0].Attempts.Primary, chain.Tests[1].Attempts.Primary}
	ids := []uuid.UUID{chain.Tests[0].ID, chain.Tests[1].ID}
	barsBefore := a.Bars()

	f.s.ReplaceStatusEffects(f.chars[0], []statuseffect.Effect{kindOnly(f.chars[0], statuseffect.KindStunned)})
	drops := f.s.DropRefusedByStatus(f.chars[0])
	if f.s.Chain(a.GetID()) != nil || len(f.s.Chains()) != 1 {
		t.Fatal("the chain should leave with the dropped action")
	}

	f.s.ReplaceStatusEffects(f.chars[0], nil)
	rolls := f.src.rolls
	restored, refused := f.s.RestoreCancelledByStatus(drops)
	if len(restored) != 1 || len(refused) != 0 {
		t.Fatalf("restored %d, refused %v", len(restored), refused)
	}
	got := f.s.Chain(a.GetID())
	if got == nil || len(got.Tests) != 2 || got.Tests[0].ID != ids[0] || got.Tests[1].ID != ids[1] ||
		!reflect.DeepEqual(got.Tests[0].Attempts.Primary, dice[0]) || !reflect.DeepEqual(got.Tests[1].Attempts.Primary, dice[1]) {
		t.Fatalf("restored chain = %+v", got)
	}
	if f.src.rolls != rolls {
		t.Fatalf("restoring rolled %d dice", f.src.rolls-rolls)
	}
	if restored[0].Chain.Tests != 2 || !reflect.DeepEqual(restored[0].Bars(), barsBefore) {
		t.Fatalf("effect %+v bars %v, want tests 2 and bars %v", restored[0].Chain, restored[0].Bars(), barsBefore)
	}
	if order := f.s.Chains(); len(order) != 2 || order[1].ActionID != a.GetID() {
		t.Fatalf("arrival order lost: %d chains", len(order))
	}
}

// TestDeclaredReactionCarriesTheSeatedChainTests: o teste que o mestre acrescentou à reação
// sentada vai para a reação que o alvo declarou (como inheritSeated leva dados e edições): com os
// mesmos dados, depois dos testes do jogador e antes do passo da reação.
func TestDeclaredReactionCarriesTheSeatedChainTests(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	seated := f.s.GetActiveRound().CurrentTurn().SeatedFor(f.chars[1])
	if seated == nil {
		t.Fatal("no seated default reaction for the target")
	}
	seatedID := seated.GetID()
	_, added, _, err := f.s.AddChainTest(seatedID, skilltest.Subject{Skill: enum.Vision}, 0, matchsession.ChainTestEdit{})
	if err != nil {
		t.Fatal(err)
	}
	dice := added.Attempts

	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)})
	if err != nil {
		t.Fatal(err)
	}
	if f.s.Chain(seatedID) != nil {
		t.Fatal("the seated reaction's chain is still in the session")
	}
	c := f.s.Chain(r.GetID())
	want := []skilltest.StepKind{skilltest.StepTest, skilltest.StepTest, skilltest.StepReaction}
	if c == nil || !sameKinds(stepKinds(c), want) {
		t.Fatalf("chain = %+v, want steps %v", c, want)
	}
	if c.Steps[1].TestID != added.ID || c.Tests[0].Subject.Skill != enum.Acrobatics {
		t.Fatalf("steps = %+v, want the player's Acrobatics then the master's Vision", c.Steps)
	}
	carried := c.Test(added.ID)
	if carried == nil || carried.Origin.ActionID != r.GetID() || !reflect.DeepEqual(carried.Attempts, dice) {
		t.Fatalf("carried test = %+v, want it re-keyed to the reaction with the same dice", carried)
	}
	// A declaração do dono é só o que ele mandou: o teste do mestre não entra nela.
	if c.Declared == nil || len(c.Declared.Tests) != 1 || c.Declared.Tests[0].Subject.Skill != enum.Acrobatics {
		t.Fatalf("declaration = %+v, want only the player's own test", c.Declared)
	}
}

// TestDeclaredReactionWithoutTestsCarriesTheSeatedChain: sem testes do jogador, a corrente da
// sentada passa inteira para a reação declarada.
func TestDeclaredReactionWithoutTestsCarriesTheSeatedChain(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	seatedID := f.s.GetActiveRound().CurrentTurn().SeatedFor(f.chars[1]).GetID()
	_, added, _, err := f.s.AddChainTest(seatedID, skilltest.Subject{Skill: enum.Vision}, 0, matchsession.ChainTestEdit{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := react(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := f.s.Chain(r.GetID())
	if c == nil || len(c.Tests) != 1 || c.Tests[0].ID != added.ID || c.ActionID != r.GetID() ||
		!sameKinds(stepKinds(c), []skilltest.StepKind{skilltest.StepTest, skilltest.StepReaction}) {
		t.Fatalf("chain = %+v, want the seated chain carried to the declared reaction", c)
	}
	if c.Declared != nil {
		t.Fatalf("declaration = %+v, want none (the player declared no test)", c.Declared)
	}
}

// O mestre tirou dos alvos quem já tinha reagido: a reação que ninguém abriu não acontece no
// fechamento, nem abre a Guarda dele, nem deixa testes para o histórico.
func TestUnopenedReactionOfARemovedTargetDoesNotHappenAtClose(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		opened, back, happens bool
	}{
		{"removed", false, false, false},
		{"opened before the removal", true, false, true},
		{"named again before the close", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			atk, react := f.reactionRig(t)
			r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)})
			if err != nil {
				t.Fatal(err)
			}
			ck := f.s.Chain(r.GetID()).Tests[0]
			cd := skilltest.Difficulty{Value: ck.Outcome.Total + 10}
			if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &cd}); err != nil {
				t.Fatal(err)
			}
			if tc.opened {
				if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
					t.Fatal(err)
				}
			}
			targets := []uuid.UUID{f.chars[2]}
			if tc.back {
				targets = []uuid.UUID{f.chars[2], f.chars[1]}
			}
			for _, ids := range [][]uuid.UUID{{f.chars[2]}, targets} {
				if _, err := f.s.ApplyMasterAction(&action.MasterAction{ActionID: atk, TargetID: ids}, f.master); err != nil {
					t.Fatal(err)
				}
			}
			tr, err := f.s.CloseOpenTurn()
			if err != nil {
				t.Fatal(err)
			}
			guard := slices.ContainsFunc(f.s.StatusEffectsOf(f.chars[1]), func(e statuseffect.Effect) bool { return e.Kind == statuseffect.KindOpenGuard })
			c := f.s.Chain(r.GetID())
			if guard != tc.happens || (c != nil) != tc.happens {
				t.Errorf("guard %t, chain %+v, want happened = %t (closed %+v)", guard, c, tc.happens, tr.ClosedChains)
			}
		})
	}
}
