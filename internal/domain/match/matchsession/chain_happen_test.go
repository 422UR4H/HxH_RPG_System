package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A corrente acontece quando a ação ou a reação abre (ou no fechamento do turno, para a reação
// que ninguém abriu): a Guarda aberta, o movimento pulado e os testes contra a finta.

func hasOpenGuard(f *chainFixture, char uuid.UUID) bool {
	for _, e := range f.s.StatusEffectsOf(char) {
		if e.Kind == statuseffect.KindOpenGuard {
			return true
		}
	}
	return false
}

func openGuardCount(f *chainFixture, char uuid.UUID) int {
	n := 0
	for _, e := range f.s.StatusEffectsOf(char) {
		if e.Kind == statuseffect.KindOpenGuard {
			n++
		}
	}
	return n
}

// failBy dá a CD que o teste nunca alcança: faltar 10 ou mais derruba a corrente.
func failBy(t *testing.T, f *chainFixture, ck *skilltest.Check) {
	t.Helper()
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 999}}); err != nil {
		t.Fatal(err)
	}
}

// brokenAttack enfileira um ataque de chars[0] em chars[1] cuja corrente (um teste) já cai.
func (f *chainFixture) brokenAttack(t *testing.T) *action.Action {
	t.Helper()
	a := f.queuedWithTests(t, 1)
	failBy(t, f, f.s.Chain(a.GetID()).Tests[0])
	return a
}

func TestOpenActionWithBrokenChainAppliesOpenGuard(t *testing.T) {
	f := newChainFixture(t)
	a := f.brokenAttack(t)

	tr := mustOpenNext(t, f.s)

	h := tr.OpenedChain
	if len(h.Writes) != 1 || h.Writes[0].Delete || h.Writes[0].Event == nil ||
		h.Writes[0].Event.Change != statuseffect.ChangeApplied || h.Writes[0].Effect.Kind != statuseffect.KindOpenGuard ||
		h.Writes[0].Effect.CharacterID != f.chars[0] {
		t.Fatalf("writes = %+v", h.Writes)
	}
	c := f.s.Chain(a.GetID())
	if c.HappenedAt == nil || c.GuardEffectID == nil || *c.GuardEffectID != h.Writes[0].Effect.ID {
		t.Fatalf("chain = %+v", c)
	}
	if !slices.Equal(h.Chains, []uuid.UUID{a.GetID()}) || !hasOpenGuard(f, f.chars[0]) {
		t.Fatalf("chains = %v, guard = %v", h.Chains, hasOpenGuard(f, f.chars[0]))
	}
	if c.Tests[0].ResolvedAt == nil {
		t.Fatal("the test did not get a resolvedAt on opening")
	}
}

func TestOpenActionBrokenBeforeMoveSkipsMove(t *testing.T) {
	f := newChainFixture(t)
	a := moveOnly(f.chars[0])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Steps: []matchsession.ChainStepSpec{
		{Kind: skilltest.StepTest, Test: 0}, {Kind: skilltest.StepMove}}}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	failBy(t, f, f.s.Chain(a.GetID()).Tests[0])

	tr := mustOpenNext(t, f.s)
	if !tr.Opened.ActionRef().Chain.MoveSkipped {
		t.Fatal("the move was not skipped")
	}
}

func TestOpenActionBrokenAfterMoveKeepsMove(t *testing.T) {
	f := newChainFixture(t)
	a := moveOnly(f.chars[0])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Steps: []matchsession.ChainStepSpec{
		{Kind: skilltest.StepMove}, {Kind: skilltest.StepTest, Test: 0}}}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	failBy(t, f, f.s.Chain(a.GetID()).Tests[0])

	tr := mustOpenNext(t, f.s)
	if tr.Opened.ActionRef().Chain.MoveSkipped {
		t.Fatal("the move was skipped though it came before the fall")
	}
	if !hasOpenGuard(f, f.chars[0]) {
		t.Fatal("the fall still puts the open guard")
	}
}

func TestOpenActionAlreadyOpenGuardAddsNothing(t *testing.T) {
	f := newChainFixture(t)
	setEffects(f.s, f.chars[0], effectOf(f.chars[0], statuseffect.KindOpenGuard, statuseffect.Params{}))
	a := f.brokenAttack(t)

	tr := mustOpenNext(t, f.s)

	if len(tr.OpenedChain.Writes) != 0 || f.s.Chain(a.GetID()).GuardEffectID != nil || openGuardCount(f, f.chars[0]) != 1 {
		t.Fatalf("writes = %+v, guards = %d", tr.OpenedChain.Writes, openGuardCount(f, f.chars[0]))
	}
	// A corrente não pôs a Guarda: desligar a marca depois não a tira.
	ck := f.s.Chain(a.GetID()).Tests[0]
	no := matchsession.BreaksNo
	_, h, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: &no})
	if err != nil || len(h.Writes) != 0 || openGuardCount(f, f.chars[0]) != 1 {
		t.Fatalf("err = %v, writes = %+v, guards = %d", err, h.Writes, openGuardCount(f, f.chars[0]))
	}
}

func TestUnmarkBreaksAfterOpenRemovesChainGuard(t *testing.T) {
	f := newChainFixture(t)
	a := f.brokenAttack(t)
	mustOpenNext(t, f.s)
	ck := f.s.Chain(a.GetID()).Tests[0]
	put := *f.s.Chain(a.GetID()).GuardEffectID

	no := matchsession.BreaksNo
	c, h, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: &no})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Writes) != 1 || !h.Writes[0].Delete || h.Writes[0].Effect.ID != put ||
		h.Writes[0].Event == nil || h.Writes[0].Event.Change != statuseffect.ChangeRemoved {
		t.Fatalf("writes = %+v", h.Writes)
	}
	if c.GuardEffectID != nil || hasOpenGuard(f, f.chars[0]) {
		t.Fatalf("guard id = %v, guard present = %v", c.GuardEffectID, hasOpenGuard(f, f.chars[0]))
	}
}

func TestMarkBreaksAfterOpenAddsGuard(t *testing.T) {
	f := newChainFixture(t)
	a := f.queuedWithTests(t, 1)
	ck := f.s.Chain(a.GetID()).Tests[0]
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 1}}); err != nil {
		t.Fatal(err)
	}
	tr := mustOpenNext(t, f.s)
	if len(tr.OpenedChain.Writes) != 0 || hasOpenGuard(f, f.chars[0]) {
		t.Fatalf("an unbroken chain put a guard: %+v", tr.OpenedChain.Writes)
	}

	yes := matchsession.BreaksYes
	c, h, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: &yes})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Writes) != 1 || h.Writes[0].Delete || h.Writes[0].Event.Change != statuseffect.ChangeApplied ||
		c.GuardEffectID == nil || *c.GuardEffectID != h.Writes[0].Effect.ID || !hasOpenGuard(f, f.chars[0]) {
		t.Fatalf("writes = %+v, chain = %+v", h.Writes, c)
	}
}

func TestMasterRemovedGuardIsNotRestored(t *testing.T) {
	f := newChainFixture(t)
	a := f.brokenAttack(t)
	mustOpenNext(t, f.s)
	ck := f.s.Chain(a.GetID()).Tests[0]

	// O mestre tira a Guarda por conta própria (remove_status_effect).
	f.s.ReplaceStatusEffects(f.chars[0], nil)
	mod := 1
	c, h, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Modifier: &mod})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Writes) != 0 || hasOpenGuard(f, f.chars[0]) || c.GuardEffectID != nil {
		t.Fatalf("writes = %+v, guard = %v, id = %v", h.Writes, hasOpenGuard(f, f.chars[0]), c.GuardEffectID)
	}
	// Uma mudança de status que anda a corrente de novo também não a repõe.
	changeStatus(f.s, f.chars[0])
	if hasOpenGuard(f, f.chars[0]) {
		t.Fatal("the chain put the guard back")
	}
}

func TestChainBeforeOpeningAppliesNothing(t *testing.T) {
	f := newChainFixture(t)
	a := f.brokenAttack(t)
	// Falta de 12 na fila: a previsão do mestre, nenhum status.
	if got := a.Chain.Skipped; !got {
		t.Fatalf("the forecast does not show the fall: %+v", a.Chain)
	}
	if hasOpenGuard(f, f.chars[0]) || f.s.Chain(a.GetID()).HappenedAt != nil || f.s.Chain(a.GetID()).GuardEffectID != nil {
		t.Fatal("a chain that has not happened changed the character")
	}
	// Uma mudança de status que anda a corrente ainda na fila também não.
	changeStatus(f.s, f.chars[0])
	if hasOpenGuard(f, f.chars[0]) {
		t.Fatal("rederiving a queued chain put the guard")
	}
}

func TestOpenReactionWithBrokenChain(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)})
	if err != nil {
		t.Fatal(err)
	}
	failBy(t, f, f.s.Chain(r.GetID()).Tests[0])
	if hasOpenGuard(f, f.chars[1]) {
		t.Fatal("the guard came before the reaction opened")
	}

	opened, _, h, err := f.s.OpenReactionWithChain(r.GetID())
	if err != nil {
		t.Fatal(err)
	}
	if !opened.Chain.Skipped {
		t.Fatalf("the reaction did not fail: %+v", opened.Chain)
	}
	if len(h.Writes) != 1 || h.Writes[0].Effect.Kind != statuseffect.KindOpenGuard || h.Writes[0].Effect.CharacterID != f.chars[1] ||
		!slices.Equal(h.Chains, []uuid.UUID{r.GetID()}) || !hasOpenGuard(f, f.chars[1]) {
		t.Fatalf("happening = %+v", h)
	}
	// Abrir de novo não acontece de novo.
	_, _, again, err := f.s.OpenReactionWithChain(r.GetID())
	if err != nil || len(again.Writes) != 0 || len(again.Chains) != 0 || openGuardCount(f, f.chars[1]) != 1 {
		t.Fatalf("err = %v, happening = %+v", err, again)
	}
}

func TestOpenReactionKeepsWorkingForOldCallers(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)})
	if err != nil {
		t.Fatal(err)
	}
	failBy(t, f, f.s.Chain(r.GetID()).Tests[0])
	if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
		t.Fatal(err)
	}
	// O caminho antigo não perde o que a corrente fez: fica para a sala recolher.
	h := f.s.TakeChainHappening()
	if len(h.Writes) != 1 || !slices.Equal(h.Chains, []uuid.UUID{r.GetID()}) {
		t.Fatalf("pending = %+v", h)
	}
	if again := f.s.TakeChainHappening(); len(again.Writes)+len(again.Chains)+len(again.Feints) != 0 {
		t.Fatalf("the pending happening was not drained: %+v", again)
	}
}

func TestCloseTurnHappensUnopenedReactionChains(t *testing.T) {
	f := newChainFixture(t)
	atk, react := f.reactionRig(t)
	_ = atk
	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)})
	if err != nil {
		t.Fatal(err)
	}
	failBy(t, f, f.s.Chain(r.GetID()).Tests[0])

	tr, err := f.s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	h := tr.ClosedChains
	if len(h.Writes) != 1 || h.Writes[0].Effect.CharacterID != f.chars[1] || !slices.Equal(h.Chains, []uuid.UUID{r.GetID()}) {
		t.Fatalf("closed chains = %+v", h)
	}
	if f.s.Chain(r.GetID()).HappenedAt == nil || !hasOpenGuard(f, f.chars[1]) {
		t.Fatal("the unopened reaction's chain did not happen at the close")
	}
}

// feintAttack é um ataque com finta de chars[0] em um personagem no round disputado.
func (f *chainFixture) feintAttack(t *testing.T, mod int, target uuid.UUID) *action.Action {
	t.Helper()
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	a := attackOn(f.chars[0], target)
	a.Feint = &action.RollCheck{}
	a.Feint.Context.Condition = &action.RollCondition{Modifier: mod}
	if err := f.s.EnqueueAction(f.players[0], a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestFeintChecksBornOnOpen(t *testing.T) {
	f := newChainFixture(t)
	a := f.feintAttack(t, 0, f.chars[1])
	rolls := f.src.rolls

	tr := mustOpenNext(t, f.s)

	if f.src.rolls != rolls {
		t.Fatalf("the feint checks rolled %d dice; they are passive", f.src.rolls-rolls)
	}
	c := f.s.Chain(a.GetID())
	if c == nil || len(c.FeintChecks) != 1 {
		t.Fatalf("chain = %+v", c)
	}
	feint := tr.Opened.ActionRef().Feint
	if feint.SkillName != enum.Feint.String() || feint.Result == 0 {
		t.Fatalf("the feint total was not derived: %+v", feint)
	}
	var passed []uuid.UUID
	for i, ck := range c.FeintChecks {
		if ck.Origin.Kind != skilltest.OriginFeint || ck.Origin.ActionID != a.GetID() || ck.CharacterID != a.TargetID[i] ||
			ck.Subject.Skill != enum.Vision || ck.Producer != skilltest.ProducerSystem || ck.Display != skilltest.DisplaySecret ||
			ck.State != skilltest.StateRolled || ck.Outcome == nil || ck.NoDifficulty || ck.ResolvedAt == nil ||
			ck.Difficulty.Value != feint.Result || len(ck.Difficulty.Dice) != 0 {
			t.Fatalf("feint check %d = %+v (feint total %d)", i, ck, feint.Result)
		}
		if ck.Passed() {
			passed = append(passed, ck.ID)
		}
	}
	if !slices.Equal(tr.OpenedChain.Feints, passed) {
		t.Fatalf("feints = %v, passed = %v", tr.OpenedChain.Feints, passed)
	}
}

func TestFeintCheckFollowsFeintEdit(t *testing.T) {
	f := newChainFixture(t)
	// A finta nasce altíssima: ninguém a vê passar.
	a := f.feintAttack(t, 1000, f.chars[1])
	tr := mustOpenNext(t, f.s)
	c := f.s.Chain(a.GetID())
	ck := c.FeintChecks[0]
	high := ck.Difficulty.Value
	if ck.Passed() || len(tr.OpenedChain.Feints) != 0 || high < 1000 {
		t.Fatalf("passed = %v, feints = %v, cd = %d", ck.Passed(), tr.OpenedChain.Feints, high)
	}

	// O mestre baixa a condição da finta: a CD acompanha e quem passa a passar aparece.
	ma := action.NewMasterAction()
	ma.Conditions = []action.ConditionEdit{{Field: action.FieldFeint, Condition: action.RollCondition{Modifier: -1000}}}
	if _, err := f.s.ApplyMasterAction(ma, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if ck.Difficulty.Value >= high || !ck.Passed() {
		t.Fatalf("cd = %d (was %d), passed = %v", ck.Difficulty.Value, high, ck.Passed())
	}
	h := f.s.TakeChainHappening()
	if !slices.Equal(h.Feints, []uuid.UUID{ck.ID}) {
		t.Fatalf("feints = %v, want %v", h.Feints, ck.ID)
	}

	// Subir de novo não tira a linha de ninguém, e passar de novo não repete.
	ma = action.NewMasterAction()
	ma.Conditions = []action.ConditionEdit{{Field: action.FieldFeint, Condition: action.RollCondition{Modifier: 1000}}}
	if _, err := f.s.ApplyMasterAction(ma, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if ck.Passed() || len(f.s.TakeChainHappening().Feints) != 0 {
		t.Fatal("a feint check that stopped passing was announced")
	}

	// Editar o teste do alvo (a perícia dele) também anuncia o que passa a passar.
	ma = action.NewMasterAction()
	ma.Conditions = []action.ConditionEdit{{Field: action.FieldFeint, Condition: action.RollCondition{Modifier: -1000}}}
	if _, err := f.s.ApplyMasterAction(ma, uuid.New()); err != nil {
		t.Fatal(err)
	}
	_ = f.s.TakeChainHappening()
	bias := 0
	_, h2, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Bias: &bias})
	if err != nil || len(h2.Feints) != 0 {
		t.Fatalf("err = %v, feints = %v", err, h2.Feints)
	}
}

func TestRemoveLastBreakingTestAfterOpenRemovesGuardThenDropsChain(t *testing.T) {
	f := newChainFixture(t)
	a := f.brokenAttack(t)
	mustOpenNext(t, f.s)
	ck := f.s.Chain(a.GetID()).Tests[0]
	put := *f.s.Chain(a.GetID()).GuardEffectID

	_, _, h, err := f.s.RemoveChainTest(ck.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Writes) != 1 || !h.Writes[0].Delete || h.Writes[0].Effect.ID != put || hasOpenGuard(f, f.chars[0]) {
		t.Fatalf("writes = %+v", h.Writes)
	}
	if f.s.Chain(a.GetID()) != nil {
		t.Fatal("the empty chain stayed")
	}
}

func TestStatusChangeWalkingAHappenedChainDoesNotRepeatTheGuard(t *testing.T) {
	f := newChainFixture(t)
	a := f.brokenAttack(t)
	mustOpenNext(t, f.s)
	_ = f.s.TakeChainHappening()

	changeStatus(f.s, f.chars[0], f.s.StatusEffectsOf(f.chars[0])...)
	if h := f.s.TakeChainHappening(); len(h.Writes) != 0 {
		t.Fatalf("a rederive repeated the guard: %+v", h.Writes)
	}
	if openGuardCount(f, f.chars[0]) != 1 || f.s.Chain(a.GetID()).GuardEffectID == nil {
		t.Fatal("the guard changed")
	}
}
