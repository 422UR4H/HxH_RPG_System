package matchsession_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// O mestre edita, remove, nega, acrescenta e reordena os testes de uma corrente (spec fase 2, §5.5).

func breaksMark(m matchsession.BreaksMark) *matchsession.BreaksMark { return &m }

func displayOf(d skilltest.DisplayMode) *skilltest.DisplayMode { return &d }

// queuedWithTests enfileira uma ação de ataque de chars[0] com n testes e devolve a ação.
func (f *chainFixture) queuedWithTests(t *testing.T, n int) *action.Action {
	t.Helper()
	a := attackOn(f.chars[0], f.chars[1])
	subs := f.subjects(enum.Acrobatics, enum.Stealth, enum.Sneak)[:n]
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: subs}); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestEditChainTestGivesDifficultyAndRecomputes(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	ck := f.s.Chain(a.GetID()).Tests[0]
	if a.Chain.Bonus != 0 || !ck.NoDifficulty {
		t.Fatalf("before: bonus %d, noDifficulty %v", a.Chain.Bonus, ck.NoDifficulty)
	}
	rolls := f.src.rolls

	c, happened, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if c != f.s.Chain(a.GetID()) || ck.NoDifficulty || ck.Difficulty.Value != 1 {
		t.Fatalf("check = %+v", ck)
	}
	if want := ck.Outcome.Total - 1; a.Chain.Bonus != want || want == 0 {
		t.Fatalf("bonus = %d, want %d", a.Chain.Bonus, want)
	}
	if f.src.rolls != rolls {
		t.Fatalf("a fixed CD rolled %d dice", f.src.rolls-rolls)
	}
	if len(happened.Writes)+len(happened.Chains)+len(happened.Feints) != 0 {
		t.Fatalf("happening = %+v, want empty in this task", happened)
	}

	t.Run("dice CD rolls once, now", func(t *testing.T) {
		before := f.src.rolls
		_, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{
			Difficulty: &skilltest.Difficulty{Dice: []enum.DieSides{enum.D6, enum.D6}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if f.src.rolls != before+2 || ck.Difficulty.Value != 10 || len(ck.Difficulty.Rolled) != 2 {
			t.Fatalf("rolls +%d, difficulty %+v", f.src.rolls-before, ck.Difficulty)
		}
		// Ler de novo (outra edição) não rola a CD.
		before = f.src.rolls
		if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Modifier: intPtr(1)}); err != nil {
			t.Fatal(err)
		}
		if f.src.rolls != before || ck.Difficulty.Value != 10 {
			t.Fatalf("an unrelated edit rolled the CD: +%d", f.src.rolls-before)
		}
	})

	t.Run("refused edits change nothing", func(t *testing.T) {
		before := f.src.rolls
		_, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{
			Bias:       intPtr(1),
			Difficulty: &skilltest.Difficulty{Value: 1000},
		})
		if !errors.Is(err, matchsession.ErrSkillTestInvalid) {
			t.Fatalf("err = %v, want ErrSkillTestInvalid", err)
		}
		if ck.Condition.Bias != 0 || f.src.rolls != before {
			t.Fatalf("a refused edit left bias %d and %d dice", ck.Condition.Bias, f.src.rolls-before)
		}
	})

	t.Run("unknown test", func(t *testing.T) {
		_, _, err := f.s.EditChainTest(uuid.New(), matchsession.ChainTestEdit{})
		if !errors.Is(err, matchsession.ErrChainTestNotFound) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestEditChainTestSwapSubjectKeepsDice(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	ck := f.s.Chain(a.GetID()).Tests[0]
	dice := ck.Attempts
	rolls := f.src.rolls

	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{
		Subject: &skilltest.Subject{Skill: enum.Stealth},
	}); err != nil {
		t.Fatal(err)
	}
	if ck.Subject.Skill != enum.Stealth || !reflect.DeepEqual(ck.Attempts, dice) || f.src.rolls != rolls {
		t.Fatalf("swap re-rolled: subject %v, attempts %+v -> %+v, +%d dice", ck.Subject, dice, ck.Attempts, f.src.rolls-rolls)
	}

	t.Run("a grown bias tops up only the missing dice", func(t *testing.T) {
		before := f.src.rolls
		primary := append([]int(nil), ck.Attempts.Primary...)
		if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Bias: intPtr(1)}); err != nil {
			t.Fatal(err)
		}
		if f.src.rolls <= before || !reflect.DeepEqual(ck.Attempts.Primary, primary) {
			t.Fatalf("+%d dice, primary %v -> %v", f.src.rolls-before, primary, ck.Attempts.Primary)
		}
	})

	t.Run("an invalid subject is refused", func(t *testing.T) {
		_, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Subject: &skilltest.Subject{}})
		if !errors.Is(err, matchsession.ErrSkillTestInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestEditChainTestBreaksMark(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	ck := f.s.Chain(a.GetID()).Tests[0]
	// A marca só vale com CD; o teste passa folgado (CD 1), então o automático não derruba.
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 1}}); err != nil {
		t.Fatal(err)
	}
	if ck.Breaks || a.Chain.Skipped {
		t.Fatalf("auto: breaks %v skipped %v", ck.Breaks, a.Chain.Skipped)
	}

	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: breaksMark(matchsession.BreaksYes)}); err != nil {
		t.Fatal(err)
	}
	if ck.BreaksOverride == nil || !*ck.BreaksOverride || !ck.Breaks || !a.Chain.Skipped {
		t.Fatalf("yes: override %v breaks %v skipped %v", ck.BreaksOverride, ck.Breaks, a.Chain.Skipped)
	}

	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: breaksMark(matchsession.BreaksNo)}); err != nil {
		t.Fatal(err)
	}
	if ck.BreaksOverride == nil || *ck.BreaksOverride || ck.Breaks || a.Chain.Skipped {
		t.Fatalf("no: override %v breaks %v skipped %v", ck.BreaksOverride, ck.Breaks, a.Chain.Skipped)
	}

	// "no" também segura um teste que cairia sozinho (CD alta demais).
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 999}}); err != nil {
		t.Fatal(err)
	}
	if ck.Breaks || a.Chain.Skipped {
		t.Fatalf("no over a certain fall: breaks %v skipped %v", ck.Breaks, a.Chain.Skipped)
	}
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: breaksMark(matchsession.BreaksAuto)}); err != nil {
		t.Fatal(err)
	}
	if ck.BreaksOverride != nil || !ck.Breaks || !a.Chain.Skipped {
		t.Fatalf("auto: override %v breaks %v skipped %v", ck.BreaksOverride, ck.Breaks, a.Chain.Skipped)
	}

	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: breaksMark("maybe")}); !errors.Is(err, matchsession.ErrSkillTestInvalid) {
		t.Fatalf("err = %v, want ErrSkillTestInvalid", err)
	}
}

func TestEditChainTestRefusesExplicit(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	ck := f.s.Chain(a.GetID()).Tests[0]
	_, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Display: displayOf(skilltest.DisplayExplicit)})
	if !errors.Is(err, matchsession.ErrSkillTestInvalid) {
		t.Fatalf("err = %v, want ErrSkillTestInvalid", err)
	}
	if text, _ := errtext.Of(err); text != "O teste da corrente não mostra a CD antes da rolagem." {
		t.Fatalf("sentence = %q", text)
	}
	if ck.Display != skilltest.DisplayAfterRoll {
		t.Fatalf("display = %s", ck.Display)
	}
	for _, d := range []skilltest.DisplayMode{skilltest.DisplayHidden, skilltest.DisplaySecret} {
		if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Display: displayOf(d), Public: boolPtr(true)}); err != nil {
			t.Fatal(err)
		}
		if ck.Display != d || !ck.Public {
			t.Fatalf("display %s public %v", ck.Display, ck.Public)
		}
	}
}

func TestRemoveChainTestKeepsAction(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 2)
	c := f.s.Chain(a.GetID())
	first, second := c.Tests[0], c.Tests[1]
	if _, _, err := f.s.EditChainTest(first.ID, matchsession.ChainTestEdit{
		Difficulty: &skilltest.Difficulty{Value: 999}, Breaks: breaksMark(matchsession.BreaksYes),
	}); err != nil {
		t.Fatal(err)
	}
	if !a.Chain.Skipped {
		t.Fatal("setup: the chain should have fallen")
	}

	ch, denied, _, err := f.s.RemoveChainTest(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if denied != nil || ch != c || c.Test(first.ID) != nil || len(c.Tests) != 1 || len(c.Steps) != 2 {
		t.Fatalf("denied %v, tests %d, steps %v", denied, len(c.Tests), stepKinds(c))
	}
	if !f.s.IsQueued(a.GetID()) || a.Chain.Skipped || a.Chain.Tests != 1 {
		t.Fatalf("queued %v, effect %+v: the walk should have recomputed", f.s.IsQueued(a.GetID()), a.Chain)
	}
	if _, _, _, err := f.s.RemoveChainTest(first.ID); !errors.Is(err, matchsession.ErrChainTestNotFound) {
		t.Fatalf("err = %v, want ErrChainTestNotFound", err)
	}

	// Sem testes ativos, só a declaração original continua disponível ao dono.
	if _, denied, _, err := f.s.RemoveChainTest(second.ID); err != nil || denied != nil {
		t.Fatalf("err %v denied %v", err, denied)
	}
	if len(f.s.Chains()) != 0 || !f.s.IsQueued(a.GetID()) || a.Chain.Tests != 0 {
		t.Fatalf("chains %v, effect %+v", f.s.Chains(), a.Chain)
	}
	c = f.s.Chain(a.GetID())
	if c == nil || c.Declared == nil || len(c.Declared.Tests) != 2 || len(c.Tests) != 0 {
		t.Fatalf("missing original declaration or active tests left: %+v", c)
	}
	if _, err := f.s.CancelAction(f.players[0], a.GetID()); err != nil {
		t.Fatal(err)
	}
	if f.s.Chain(a.GetID()) != nil {
		t.Fatal("declaration outlived cancellation")
	}
}

func TestRemoveOnlyTestOfQueuedTestOnlyActionDenies(t *testing.T) {
	f := newChainFixture(t)
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	if len(f.s.PendingActions()) != 1 {
		t.Fatal("setup")
	}
	ck := f.s.Chain(a.GetID()).Tests[0]

	_, denied, _, err := f.s.RemoveChainTest(ck.ID)
	if err != nil {
		t.Fatal(err)
	}
	if denied != a {
		t.Fatalf("denied = %v, want the action", denied)
	}
	if f.s.IsQueued(a.GetID()) || len(f.s.PendingActions()) != 0 || f.s.Chain(a.GetID()) != nil || len(f.s.Chains()) != 0 {
		t.Fatal("the denied action is still in the queue or has a chain")
	}
	// Nada volta: nenhuma marca de troca (o cancelar do jogador marcaria; negar não pune).
	b := bareAction(f.chars[0])
	if err := f.s.EnqueueAction(f.players[0], b); err != nil {
		t.Fatal(err)
	}
	if b.SystemBias != 0 {
		t.Fatalf("systemBias %d after a denial", b.SystemBias)
	}
}

func TestRemoveOnlyTestOnOpenTurnKeepsAction(t *testing.T) {
	f := newChainFixture(t)
	a := bareAction(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	tn := mustOpen(t, f.s)
	ck := f.s.Chain(a.GetID()).Tests[0]

	ch, denied, _, err := f.s.RemoveChainTest(ck.ID)
	if err != nil {
		t.Fatal(err)
	}
	if denied != nil || ch == nil || len(ch.Tests) != 0 {
		t.Fatalf("denied %v chain %+v", denied, ch)
	}
	if tn.ActionRef().GetID() != a.GetID() || f.s.Chain(a.GetID()) != nil {
		t.Fatal("the open action must stay; its empty chain goes")
	}
	// A barra já foi cobrada na abertura: não muda no turno aberto.
	if tn.ActionRef().Chain.Tests != 1 {
		t.Fatalf("Chain.Tests = %d, want the charged count kept", tn.ActionRef().Chain.Tests)
	}
}

func TestAddChainTestOnlyOnOpenTurn(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	rolls := f.src.rolls
	_, _, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Stealth}, 0, matchsession.ChainTestEdit{})
	if !errors.Is(err, matchsession.ErrChainNotOpen) {
		t.Fatalf("err = %v, want ErrChainNotOpen", err)
	}
	if text, _ := errtext.Of(err); text != "Só dá para acrescentar ou reordenar depois de abrir a ação." {
		t.Fatalf("sentence = %q", text)
	}
	if f.src.rolls != rolls || len(f.s.Chain(a.GetID()).Tests) != 1 {
		t.Fatal("a refusal left traces")
	}
	_, _, _, err = f.s.AddChainTest(uuid.New(), skilltest.Subject{Skill: enum.Stealth}, 0, matchsession.ChainTestEdit{})
	if err == nil {
		t.Fatal("an unknown action must be refused")
	}
}

func TestAddChainTestRollsNow(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	tn := mustOpen(t, f.s)
	c := f.s.Chain(a.GetID())
	rolls := f.src.rolls

	_, added, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Stealth}, 0,
		matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 1}, Modifier: intPtr(2)})
	if err != nil {
		t.Fatal(err)
	}
	fell := f.src.rolls - rolls
	if fell == 0 {
		t.Fatal("the system rolled no dice")
	}
	if added.Producer != skilltest.ProducerSystem || added.Origin.Kind != skilltest.OriginAction || added.Origin.ActionID != a.GetID() ||
		added.CharacterID != a.GetActorID() || added.State != skilltest.StateRolled || added.Outcome == nil ||
		added.NoDifficulty || added.Condition.Modifier != 2 || added.Display != skilltest.DisplayAfterRoll {
		t.Fatalf("check = %+v", added)
	}
	if c.Steps[0].Kind != skilltest.StepTest || c.Steps[0].TestID != added.ID || len(c.Tests) != 2 || len(c.Steps) != 3 {
		t.Fatalf("steps = %+v", c.Steps)
	}
	if added.Breaks || tn.ActionRef().Chain.Skipped {
		t.Fatalf("a passing test (CD 1) must not break: %+v", added)
	}
	// Ler de novo não rola.
	after := f.src.rolls
	if _, _, err := f.s.EditChainTest(added.ID, matchsession.ChainTestEdit{Modifier: intPtr(0)}); err != nil {
		t.Fatal(err)
	}
	if f.src.rolls != after {
		t.Fatalf("an edit re-rolled %d dice", f.src.rolls-after)
	}

	t.Run("position out of range is refused before rolling", func(t *testing.T) {
		before := f.src.rolls
		_, _, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Stealth}, 9, matchsession.ChainTestEdit{})
		if !errors.Is(err, matchsession.ErrChainInvalid) || f.src.rolls != before {
			t.Fatalf("err = %v, +%d dice", err, f.src.rolls-before)
		}
	})

	t.Run("a chain that already happened gives the new test a resolvedAt", func(t *testing.T) {
		happened := time.Now()
		c.HappenedAt = &happened
		_, late, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Sneak}, 0, matchsession.ChainTestEdit{})
		if err != nil {
			t.Fatal(err)
		}
		if late.ResolvedAt == nil {
			t.Fatal("resolvedAt missing")
		}
	})
}

func TestAddChainTestCreatesChainOnReactionAndAction(t *testing.T) {
	f := newChainFixture(t)
	turnAction, react := f.reactionRig(t)
	r, err := react(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, ck, _, err := f.s.AddChainTest(r.GetID(), skilltest.Subject{Skill: enum.Acrobatics}, 0, matchsession.ChainTestEdit{})
	if err != nil {
		t.Fatal(err)
	}
	c := f.s.Chain(r.GetID())
	want := []skilltest.StepKind{skilltest.StepTest, skilltest.StepReaction}
	if c == nil || !sameKinds(stepKinds(c), want) || c.Origin != skilltest.OriginReaction || ck.Origin.Kind != skilltest.OriginReaction {
		t.Fatalf("chain = %+v", c)
	}
	// Na reação o teste entra antes do passo final.
	if _, _, _, err := f.s.AddChainTest(r.GetID(), skilltest.Subject{Skill: enum.Stealth}, 2, matchsession.ChainTestEdit{}); !errors.Is(err, matchsession.ErrChainInvalid) {
		t.Fatalf("err = %v, want ErrChainInvalid (after the reaction step)", err)
	}

	// A ação do turno, sem corrente: nasce com a ordem padrão e o teste na posição pedida.
	_, ck2, _, err := f.s.AddChainTest(turnAction, skilltest.Subject{Skill: enum.Acrobatics}, 1, matchsession.ChainTestEdit{})
	if err != nil {
		t.Fatal(err)
	}
	c2 := f.s.Chain(turnAction)
	if c2 == nil || !sameKinds(stepKinds(c2), []skilltest.StepKind{skilltest.StepAttack, skilltest.StepTest}) || c2.Steps[1].TestID != ck2.ID {
		t.Fatalf("chain = %+v", c2)
	}
}

func TestReorderChain(t *testing.T) {
	f := newChainFixture(t)
	a := moveOnly(f.chars[0])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	tn := mustOpen(t, f.s)
	c := f.s.Chain(a.GetID())
	ck := c.Tests[0]
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{
		Difficulty: &skilltest.Difficulty{Value: 1}, Breaks: breaksMark(matchsession.BreaksYes),
	}); err != nil {
		t.Fatal(err)
	}
	// Ordem padrão: movimento, teste. O movimento veio antes da queda.
	if tn.ActionRef().Chain.MoveSkipped {
		t.Fatal("the move happens before the test by default")
	}

	got, _, err := f.s.ReorderChain(a.GetID(), []skilltest.Step{{Kind: skilltest.StepTest, TestID: ck.ID}, {Kind: skilltest.StepMove}})
	if err != nil {
		t.Fatal(err)
	}
	if got != c || !sameKinds(stepKinds(c), []skilltest.StepKind{skilltest.StepTest, skilltest.StepMove}) {
		t.Fatalf("steps = %v", stepKinds(c))
	}
	if !tn.ActionRef().Chain.MoveSkipped {
		t.Fatal("the move now comes after the broken test: MoveSkipped")
	}
}

func TestReorderRefusesMissingStep(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics, enum.Stealth)}); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, f.s)
	c := f.s.Chain(a.GetID())
	t0, t1 := c.Tests[0].ID, c.Tests[1].ID
	before := append([]skilltest.Step(nil), c.Steps...)

	cases := map[string][]skilltest.Step{
		"missing the attack": {{Kind: skilltest.StepTest, TestID: t0}, {Kind: skilltest.StepTest, TestID: t1}},
		"repeated test": {{Kind: skilltest.StepTest, TestID: t0}, {Kind: skilltest.StepTest, TestID: t0},
			{Kind: skilltest.StepAttack}},
		"unknown test": {{Kind: skilltest.StepTest, TestID: t0}, {Kind: skilltest.StepTest, TestID: uuid.New()},
			{Kind: skilltest.StepAttack}},
		"a move the action does not have": {{Kind: skilltest.StepMove}, {Kind: skilltest.StepTest, TestID: t0},
			{Kind: skilltest.StepTest, TestID: t1}, {Kind: skilltest.StepAttack}},
	}
	for name, order := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := f.s.ReorderChain(a.GetID(), order)
			if !errors.Is(err, matchsession.ErrChainInvalid) {
				t.Fatalf("err = %v, want ErrChainInvalid", err)
			}
			if text, _ := errtext.Of(err); text != "A ordem da corrente não bate com a ação." {
				t.Fatalf("sentence = %q", text)
			}
			if !reflect.DeepEqual(c.Steps, before) {
				t.Fatalf("a refusal changed the steps: %v", c.Steps)
			}
		})
	}

	t.Run("queued action is not open", func(t *testing.T) {
		g := bareAction(f.chars[2])
		if err := f.s.EnqueueActionWithChain(f.players[2], g, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
			t.Fatal(err)
		}
		gc := f.s.Chain(g.GetID())
		_, _, err := f.s.ReorderChain(g.GetID(), []skilltest.Step{gc.Steps[0]})
		if !errors.Is(err, matchsession.ErrChainNotOpen) {
			t.Fatalf("err = %v, want ErrChainNotOpen", err)
		}
	})

	t.Run("a reaction takes only the tests", func(t *testing.T) {
		f := newChainFixture(t)
		_, react := f.reactionRig(t)
		r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics, enum.Stealth)})
		if err != nil {
			t.Fatal(err)
		}
		rc := f.s.Chain(r.GetID())
		a0, a1 := rc.Tests[0].ID, rc.Tests[1].ID
		if _, _, err := f.s.ReorderChain(r.GetID(), []skilltest.Step{{Kind: skilltest.StepTest, TestID: a0},
			{Kind: skilltest.StepTest, TestID: a1}, {Kind: skilltest.StepReaction}}); !errors.Is(err, matchsession.ErrChainInvalid) {
			t.Fatalf("err = %v, want the reaction step refused", err)
		}
		if _, _, err := f.s.ReorderChain(r.GetID(), []skilltest.Step{{Kind: skilltest.StepTest, TestID: a1},
			{Kind: skilltest.StepTest, TestID: a0}}); err != nil {
			t.Fatal(err)
		}
		if rc.Steps[0].TestID != a1 || rc.Steps[2].Kind != skilltest.StepReaction {
			t.Fatalf("steps = %+v", rc.Steps)
		}
	})
}

func TestEditFeintCheckOnlySubjectBiasModifier(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	mustOpen(t, f.s)
	c := f.s.Chain(a.GetID())
	feint := &skilltest.Check{
		ID: uuid.New(), CharacterID: f.chars[1],
		Origin:     skilltest.Origin{Kind: skilltest.OriginFeint, ActionID: a.GetID()},
		Subject:    skilltest.Subject{Skill: enum.Vision},
		Difficulty: skilltest.Difficulty{Value: 8},
		State:      skilltest.StateRolled,
		Producer:   skilltest.ProducerSystem,
	}
	c.FeintChecks = append(c.FeintChecks, feint)

	if _, _, err := f.s.EditChainTest(feint.ID, matchsession.ChainTestEdit{
		Subject: &skilltest.Subject{Skill: enum.Hearing}, Bias: intPtr(1), Modifier: intPtr(3),
	}); err != nil {
		t.Fatal(err)
	}
	if feint.Subject.Skill != enum.Hearing || feint.Condition.Bias != 1 || feint.Condition.Modifier != 3 || feint.Outcome == nil {
		t.Fatalf("feint check = %+v", feint)
	}
	if feint.Difficulty.Value != 8 {
		t.Fatal("the CD is the feint's: it must not move")
	}

	refused := []matchsession.ChainTestEdit{
		{Difficulty: &skilltest.Difficulty{Value: 3}},
		{Display: displayOf(skilltest.DisplaySecret)},
		{Public: boolPtr(true)},
		{Breaks: breaksMark(matchsession.BreaksYes)},
	}
	for i, e := range refused {
		_, _, err := f.s.EditChainTest(feint.ID, e)
		if !errors.Is(err, matchsession.ErrSkillTestInvalid) {
			t.Fatalf("case %d: err = %v", i, err)
		}
		if text, _ := errtext.Of(err); text != "No teste contra a finta, só a perícia, o viés e o modificador mudam." {
			t.Fatalf("case %d: sentence = %q", i, text)
		}
	}
	if _, _, _, err := f.s.RemoveChainTest(feint.ID); !errors.Is(err, matchsession.ErrChainTestNotFound) {
		t.Fatalf("a feint check does not leave: err = %v", err)
	}
}

// P2a (Tarefa 2): "defense" numa reação que tem corrente endereça sempre a DefaultDefense, caia
// ela ou não: a marca "derruba" vira Chain.Skipped depois da edição, e o desfazer da edição
// tem de achar o mesmo portador.
func TestMasterDefenseEditOnRepelSurvivesBreaksFlips(t *testing.T) {
	for _, startFallen := range []bool{false, true} {
		name := "standing"
		if startFallen {
			name = "fallen"
		}
		t.Run(name, func(t *testing.T) {
			f := newChainFixture(t)
			atk := attackOn(f.chars[0], f.chars[1])
			if err := f.s.EnqueueAction(f.players[0], atk); err != nil {
				t.Fatal(err)
			}
			tn := mustOpen(t, f.s)
			r := repelReaction(f, atk.GetID())
			if _, _, err := f.s.AttachReactionWithChain(f.players[1], r, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
				t.Fatal(err)
			}
			r = tn.ReactionRef(r.GetID()) // o turno guarda a sua cópia da reação
			ck := f.s.Chain(r.GetID()).Tests[0]
			mark := matchsession.BreaksNo
			if startFallen {
				mark = matchsession.BreaksYes
			}
			if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{
				Difficulty: &skilltest.Difficulty{Value: 1}, Breaks: breaksMark(mark),
			}); err != nil {
				t.Fatal(err)
			}
			if r.Chain.Skipped != startFallen {
				t.Fatalf("setup: skipped = %v", r.Chain.Skipped)
			}

			edit := func(mod int) error {
				ma := action.NewMasterAction()
				ma.ActionID = r.GetID()
				ma.Conditions = []action.ConditionEdit{{Field: action.FieldDefense, Condition: action.RollCondition{Modifier: mod}}}
				_, err := f.s.ApplyMasterAction(ma, f.master)
				return err
			}
			if err := edit(3); err != nil {
				t.Fatalf("the master's defense edit: %v", err)
			}
			read := func() int {
				if r.DefaultDefense == nil || r.DefaultDefense.Context.Condition == nil {
					return -1
				}
				return r.DefaultDefense.Context.Condition.Modifier
			}
			if read() != 3 {
				t.Fatalf("carrier modifier = %d, want 3", read())
			}

			// A marca vira e vira de novo: o que o resolvedor lê continua sendo a do mestre.
			for _, m := range []matchsession.BreaksMark{matchsession.BreaksYes, matchsession.BreaksNo, matchsession.BreaksAuto} {
				if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: breaksMark(m)}); err != nil {
					t.Fatal(err)
				}
				if read() != 3 {
					t.Fatalf("after mark %s (skipped %v): carrier modifier = %d, want 3", m, r.Chain.Skipped, read())
				}
			}
			if got := len(f.s.PeekOverridesFor(tn)); got != 1 {
				t.Fatalf("captures = %d, want the one defense capture", got)
			}

			// Desfazer a edição (zerá-la) acha o mesmo portador e limpa a captura.
			for _, m := range []matchsession.BreaksMark{matchsession.BreaksYes, matchsession.BreaksNo} {
				if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: breaksMark(m)}); err != nil {
					t.Fatal(err)
				}
			}
			if err := edit(0); err != nil {
				t.Fatalf("undoing the defense edit: %v", err)
			}
			// O portador pode ficar (com os dados que a leitura rolada tirou), mas sem condição.
			if (r.DefaultDefense != nil && r.DefaultDefense.Context.Condition != nil) || len(f.s.PeekOverridesFor(tn)) != 0 {
				t.Fatalf("undo left carrier %+v and %d captures", r.DefaultDefense, len(f.s.PeekOverridesFor(tn)))
			}
		})
	}
}

func repelReaction(f *chainFixture, attackID uuid.UUID) *action.Action {
	r := action.NewAction(f.chars[1], nil, attackID, nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil)
	r.ReactionKind = action.ReactRepel
	r.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: enum.Repel.String()}}
	return r
}
