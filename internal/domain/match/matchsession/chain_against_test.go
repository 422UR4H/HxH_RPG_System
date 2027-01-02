package matchsession_test

import (
	"errors"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A corrente contra um status (E12): tratar o Sangrando/Queimando/Envenenado e sair do Preso
// por coisa, uma vez, quando a corrente acontece.

func burning(char uuid.UUID, intensity, reserve int) statuseffect.Effect {
	return effectOf(char, statuseffect.KindBurning, statuseffect.Params{Intensity: intensity, Reserve: reserve})
}

func restrainedByThing(char uuid.UUID, cd *int, display statuseffect.DifficultyDisplay) statuseffect.Effect {
	p := statuseffect.Params{RestrainedBy: statuseffect.RestraintThing, DisplayMode: display}
	if cd != nil {
		p.Difficulty = &statuseffect.Difficulty{Value: *cd}
	}
	return effectOf(char, statuseffect.KindRestrained, p)
}

func intp(v int) *int { return &v }

// enqueueAgainst enfileira uma ação só de teste de chars[0] contra o efeito e devolve a ação
// e o teste.
func (f *chainFixture) enqueueAgainst(t *testing.T, effectID uuid.UUID) (*action.Action, *skilltest.Check) {
	t.Helper()
	a := bareAction(f.chars[0])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{effectID}}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	return a, f.s.Chain(a.GetID()).Tests[0]
}

// totalTo leva o total do teste a want pelo modificador do mestre (os dados não caem de novo).
func totalTo(t *testing.T, f *chainFixture, ck *skilltest.Check, want int) {
	t.Helper()
	mod := ck.Condition.Modifier + want - ck.Outcome.Total
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Modifier: &mod}); err != nil {
		t.Fatal(err)
	}
	if ck.Outcome.Total != want {
		t.Fatalf("total = %d, want %d", ck.Outcome.Total, want)
	}
}

func TestChainTreatBurningDiscountsIntensity(t *testing.T) {
	f := newChainFixture(t)
	fire := burning(f.chars[1], 30, 0) // um aliado trata o outro
	setEffects(f.s, f.chars[1], fire)
	a, ck := f.enqueueAgainst(t, fire.ID)
	if ck.Against == nil || *ck.Against != fire.ID || !ck.NoDifficulty {
		t.Fatalf("check = %+v", ck)
	}
	totalTo(t, f, ck, 18)
	if e, _ := effectByID(f.s, f.chars[1], fire.ID); e.Params.Intensity != 30 {
		t.Fatalf("intensity moved before the chain happened: %d", e.Params.Intensity)
	}
	version := f.s.StatusVersion()

	h := mustOpenNext(t, f.s).OpenedChain

	e, ok := effectByID(f.s, f.chars[1], fire.ID)
	if !ok || e.Params.Intensity != 12 {
		t.Fatalf("effect = %+v, ok %v", e, ok)
	}
	if len(h.AgainstWrites) != 1 || h.AgainstWrites[0].Delete || h.AgainstWrites[0].Effect.Params.Intensity != 12 ||
		h.AgainstWrites[0].Event == nil || h.AgainstWrites[0].Event.Change != statuseffect.ChangeEdited ||
		h.AgainstWrites[0].Event.ActionID == nil || *h.AgainstWrites[0].Event.ActionID != a.GetID() {
		t.Fatalf("writes = %+v", h.AgainstWrites)
	}
	if len(h.AgainstHP) != 0 || f.s.StatusVersion() == version || !ck.AgainstSettled {
		t.Fatalf("hp = %+v, version %d → %d, settled %v", h.AgainstHP, version, f.s.StatusVersion(), ck.AgainstSettled)
	}
}

func TestChainTreatToZeroRemovesAndCostsLastDiscount(t *testing.T) {
	f := newChainFixture(t)
	bleed := effectOf(f.chars[1], statuseffect.KindBleeding, statuseffect.Params{Intensity: 10, Reserve: 6})
	setEffects(f.s, f.chars[1], bleed)
	_, ck := f.enqueueAgainst(t, bleed.ID)
	totalTo(t, f, ck, 15)
	hp := currentHP(t, f.sheets[f.chars[1]])

	h := mustOpenNext(t, f.s).OpenedChain

	if _, ok := effectByID(f.s, f.chars[1], bleed.ID); ok {
		t.Fatal("the bleeding stayed")
	}
	if len(h.AgainstWrites) != 1 || !h.AgainstWrites[0].Delete || h.AgainstWrites[0].Event.Change != statuseffect.ChangeRemoved {
		t.Fatalf("writes = %+v", h.AgainstWrites)
	}
	if got := currentHP(t, f.sheets[f.chars[1]]); got != hp-1 {
		t.Fatalf("hp = %d, want %d", got, hp-1)
	}
	if len(h.AgainstHP) != 1 || h.AgainstHP[0].CharacterID != f.chars[1] || h.AgainstHP[0].Delta != -1 || h.AgainstHP[0].NewHP != hp-1 {
		t.Fatalf("hp changes = %+v", h.AgainstHP)
	}
}

func TestChainEscapeRestrainedByThing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		total int
		gone  bool
	}{
		{"total equal to the CD gets out", 20, true},
		{"one short stays", 19, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			held := restrainedByThing(f.chars[0], intp(20), statuseffect.DisplayHidden)
			setEffects(f.s, f.chars[0], held)
			_, ck := f.enqueueAgainst(t, held.ID)
			if ck.NoDifficulty || ck.Difficulty.Value != 20 || ck.Display != skilltest.DisplayHidden {
				t.Fatalf("check = %+v", ck)
			}
			totalTo(t, f, ck, tc.total)

			h := mustOpenNext(t, f.s).OpenedChain

			_, stays := effectByID(f.s, f.chars[0], held.ID)
			if stays == tc.gone {
				t.Fatalf("restrained stays = %v", stays)
			}
			if tc.gone && (len(h.AgainstWrites) != 1 || !h.AgainstWrites[0].Delete ||
				h.AgainstWrites[0].Event.Change != statuseffect.ChangeRemoved) {
				t.Fatalf("writes = %+v", h.AgainstWrites)
			}
			if !tc.gone && len(h.AgainstWrites) != 0 {
				t.Fatalf("writes = %+v", h.AgainstWrites)
			}
		})
	}
}

func TestChainEscapeDisplayAndMissingCD(t *testing.T) {
	for _, tc := range []struct {
		in   statuseffect.DifficultyDisplay
		want skilltest.DisplayMode
	}{
		{statuseffect.DisplayExplicit, skilltest.DisplayExplicit},
		{statuseffect.DisplayAfterRoll, skilltest.DisplayAfterRoll},
		{statuseffect.DisplayHidden, skilltest.DisplayHidden},
	} {
		f := newChainFixture(t)
		held := restrainedByThing(f.chars[0], intp(12), tc.in)
		setEffects(f.s, f.chars[0], held)
		if _, ck := f.enqueueAgainst(t, held.ID); ck.Display != tc.want {
			t.Fatalf("%s: display = %s", tc.in, ck.Display)
		}
	}

	t.Run("no CD stays without CD and the restrained stays", func(t *testing.T) {
		f := newChainFixture(t)
		held := restrainedByThing(f.chars[0], nil, statuseffect.DisplayHidden)
		setEffects(f.s, f.chars[0], held)
		_, ck := f.enqueueAgainst(t, held.ID)
		if !ck.NoDifficulty {
			t.Fatalf("check = %+v", ck)
		}
		h := mustOpenNext(t, f.s).OpenedChain
		if _, ok := effectByID(f.s, f.chars[0], held.ID); !ok || len(h.AgainstWrites) != 0 {
			t.Fatalf("stays %v, writes %+v", ok, h.AgainstWrites)
		}
	})

	t.Run("the CD is the effect's at the instant the chain happens", func(t *testing.T) {
		f := newChainFixture(t)
		held := restrainedByThing(f.chars[0], intp(30), statuseffect.DisplayHidden)
		setEffects(f.s, f.chars[0], held)
		_, ck := f.enqueueAgainst(t, held.ID)
		totalTo(t, f, ck, 20)
		// O mestre baixa a CD do Preso antes de abrir a ação.
		lower := restrainedByThing(f.chars[0], intp(20), statuseffect.DisplayHidden)
		lower.ID = held.ID
		setEffects(f.s, f.chars[0], lower)

		mustOpenNext(t, f.s)
		if _, ok := effectByID(f.s, f.chars[0], held.ID); ok || ck.Difficulty.Value != 20 {
			t.Fatalf("stays %v, CD %d", ok, ck.Difficulty.Value)
		}
	})
}

func TestChainAgainstRefusals(t *testing.T) {
	f := newChainFixture(t)
	byChar := effectOf(f.chars[1], statuseffect.KindRestrained, statuseffect.Params{
		RestrainedBy: statuseffect.RestraintCharacter, HolderID: &f.chars[2]})
	freezing := effectOf(f.chars[1], statuseffect.KindFreezing, statuseffect.Params{Intensity: 10})
	stunned := effectOf(f.chars[1], statuseffect.KindStunned, statuseffect.Params{Points: 3})
	fire := burning(f.chars[1], 10, 0)
	setEffects(f.s, f.chars[1], byChar, freezing, stunned, fire)
	blind := func(uuid.UUID) bool { return false }

	for _, tc := range []struct {
		name   string
		id     uuid.UUID
		canSee func(uuid.UUID) bool
		want   string
	}{
		{"freezing is out of this PR", freezing.ID, nil, "Esse teste não age sobre esse efeito."},
		{"another kind", stunned.ID, nil, "Esse teste não age sobre esse efeito."},
		{"no such effect", uuid.New(), nil, "Esse efeito não existe."},
		{"invisible to the sender", fire.ID, blind, "Esse efeito não existe."},
		// A existência e a visão vêm antes da frase pelo tipo.
		{"invisible restrained by a character", byChar.ID, blind, "Esse efeito não existe."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := bareAction(f.chars[0])
			spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{tc.id}, CanSee: tc.canSee}
			err := f.s.EnqueueActionWithChain(f.players[0], a, spec)
			if !errors.Is(err, matchsession.ErrChainInvalid) {
				t.Fatalf("err = %v", err)
			}
			if got, _ := errtext.Of(err); got != tc.want {
				t.Fatalf("message = %q, want %q", got, tc.want)
			}
			if f.s.Chain(a.GetID()) != nil {
				t.Fatal("a refused chain was stored")
			}
		})
	}

	t.Run("visible to the sender is accepted", func(t *testing.T) {
		a := bareAction(f.chars[0])
		see := func(id uuid.UUID) bool { return id == fire.ID }
		spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{fire.ID}, CanSee: see}
		if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
			t.Fatal(err)
		}
	})
}

func TestChainAgainstChangingTheChainLaterDoesNotUndo(t *testing.T) {
	f := newChainFixture(t)
	fire := burning(f.chars[1], 30, 0)
	setEffects(f.s, f.chars[1], fire)
	a, ck := f.enqueueAgainst(t, fire.ID)
	totalTo(t, f, ck, 18)
	tr := mustOpenNext(t, f.s)
	if tr.Opened.ActionRef().GetID() != a.GetID() {
		t.Fatal("another action opened")
	}

	// Mudar o total, tirar o teste: o efeito fica como a corrente o deixou.
	mod := ck.Condition.Modifier + 10
	_, h, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Modifier: &mod})
	if err != nil || len(h.AgainstWrites) != 0 {
		t.Fatalf("err = %v, writes = %+v", err, h.AgainstWrites)
	}
	if e, _ := effectByID(f.s, f.chars[1], fire.ID); e.Params.Intensity != 12 {
		t.Fatalf("intensity after edit = %d", e.Params.Intensity)
	}
	if _, _, h, err := f.s.RemoveChainTest(ck.ID); err != nil || len(h.AgainstWrites) != 0 {
		t.Fatalf("err = %v, writes = %+v", err, h.AgainstWrites)
	}
	if e, _ := effectByID(f.s, f.chars[1], fire.ID); e.Params.Intensity != 12 {
		t.Fatalf("intensity after remove = %d", e.Params.Intensity)
	}
}

func TestChainAgainstEffectGoneBeforeHappeningIsSkipped(t *testing.T) {
	f := newChainFixture(t)
	fire := burning(f.chars[1], 30, 0)
	setEffects(f.s, f.chars[1], fire)
	f.enqueueAgainst(t, fire.ID)
	setEffects(f.s, f.chars[1]) // o mestre o tirou

	h := mustOpenNext(t, f.s).OpenedChain
	if len(h.AgainstWrites) != 0 || len(h.AgainstHP) != 0 {
		t.Fatalf("happening = %+v", h)
	}
}

func TestChainAgainstMasterAddInOpenTurnAppliesOnce(t *testing.T) {
	f := newChainFixture(t)
	fire := burning(f.chars[1], 30, 0)
	setEffects(f.s, f.chars[1], fire)
	a := f.queuedWithTests(t, 1)
	mustOpenNext(t, f.s)

	_, ck, h, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Accuracy}, 0,
		matchsession.ChainTestEdit{Against: fire.ID})
	if err != nil {
		t.Fatal(err)
	}
	if ck.Against == nil || *ck.Against != fire.ID || !ck.NoDifficulty || !ck.AgainstSettled {
		t.Fatalf("check = %+v", ck)
	}
	want := 30 - ck.Outcome.Total
	if e, _ := effectByID(f.s, f.chars[1], fire.ID); len(h.AgainstWrites) != 1 || e.Params.Intensity != want {
		t.Fatalf("intensity = %d, want %d; writes = %+v", e.Params.Intensity, want, h.AgainstWrites)
	}

	t.Run("master adds a contest", func(t *testing.T) {
		byChar := effectOf(f.chars[2], statuseffect.KindRestrained, statuseffect.Params{
			RestrainedBy: statuseffect.RestraintCharacter, HolderID: &f.chars[1]})
		setEffects(f.s, f.chars[2], byChar)
		_, check, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Accuracy}, 0,
			matchsession.ChainTestEdit{Against: byChar.ID})
		if err != nil || check.Hold == nil || check.NoDifficulty {
			t.Fatalf("contest %v, error %v", check, err)
		}
	})
}

func TestChainAgainstTreatRefusesDifficultyEdit(t *testing.T) {
	f := newChainFixture(t)
	fire := burning(f.chars[1], 30, 0)
	setEffects(f.s, f.chars[1], fire)
	_, ck := f.enqueueAgainst(t, fire.ID)
	_, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 5}})
	if !errors.Is(err, matchsession.ErrSkillTestInvalid) || !ck.NoDifficulty {
		t.Fatalf("err = %v, check = %+v", err, ck)
	}
}

func TestChainAgainstUnopenedReactionHappensAtCloseOnce(t *testing.T) {
	f := newChainFixture(t)
	_, react := f.reactionRig(t)
	fire := burning(f.chars[1], 30, 0)
	setEffects(f.s, f.chars[1], fire)
	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{fire.ID}})
	if err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(r.GetID()).Tests[0]
	totalTo(t, f, ck, 18)

	tr, err := f.s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.ClosedChains.AgainstWrites) != 1 || *tr.ClosedChains.AgainstWrites[0].Event.ActionID != r.GetID() {
		t.Fatalf("closed chains = %+v", tr.ClosedChains)
	}
	if e, _ := effectByID(f.s, f.chars[1], fire.ID); e.Params.Intensity != 12 {
		t.Fatalf("intensity = %d", e.Params.Intensity)
	}
}

// O último desconto da reação ainda fechada esvazia a fila antes da escolha da próxima ação.
func TestChainAgainstUnopenedReactionDropsLastActionBeforeNextTurn(t *testing.T) {
	f := newChainFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	_, react := f.reactionRig(t)
	ally := f.chars[2]
	bleed := effectOf(ally, statuseffect.KindBleeding, statuseffect.Params{Intensity: 10, Reserve: 5})
	setEffects(f.s, ally, bleed)
	bar := f.sheets[ally].GetAllStatusBar()[enum.Health]
	if err := bar.SetCurrent(bar.GetMin()); err != nil {
		t.Fatal(err)
	}
	queued := bareAction(ally)
	if err := f.s.EnqueueActionWithChain(f.players[2], queued, &matchsession.ChainSpec{Tests: f.subjects(enum.Force)}); err != nil {
		t.Fatal(err)
	}
	r, err := react(&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics), Against: []uuid.UUID{bleed.ID}})
	if err != nil {
		t.Fatal(err)
	}
	totalTo(t, f, f.s.Chain(r.GetID()).Tests[0], 17)
	if f.s.IsDead(ally) || len(f.s.PendingActions()) != 1 {
		t.Fatal("o tratamento aconteceu antes do fechamento")
	}

	tr, err := f.s.OpenNextAction()
	if err != nil || !tr.NoActionCanPay || tr.Opened != nil || tr.Closed == nil || tr.Closed.IsOpened(r.GetID()) {
		t.Fatalf("transição = %+v, erro = %v", tr, err)
	}
	h := tr.ClosedChains
	if len(h.AgainstHP) != 1 || h.AgainstHP[0].CharacterID != ally || h.AgainstHP[0].Delta != -1 {
		t.Fatalf("desconto final = %+v", h.AgainstHP)
	}
	if !f.s.IsDead(ally) || len(f.s.PendingActions()) != 0 || len(h.DeathDrops) != 1 || h.DeathDrops[0].Action.GetID() != queued.GetID() {
		t.Fatalf("morte do aliado e cancelamento da última ação = %+v", h)
	}
	if len(h.AgainstWrites) != 2 || !h.AgainstWrites[0].Delete || h.AgainstWrites[0].Effect.ID != bleed.ID ||
		h.AgainstWrites[1].Effect.Kind != statuseffect.KindDead {
		t.Fatalf("efeitos do tratamento = %+v", h.AgainstWrites)
	}
	for _, w := range h.AgainstWrites {
		if w.Event == nil || w.Event.ActionID == nil || *w.Event.ActionID != r.GetID() {
			t.Errorf("evento sem vínculo com a reação %v = %+v", r.GetID(), w.Event)
		}
	}
}

// A morte pelo último desconto tira a fila do morto, como toda morte (death.go).
func TestChainTreatDeathByLastDiscountDropsTheQueue(t *testing.T) {
	f := newChainFixture(t)
	bleed := effectOf(f.chars[1], statuseffect.KindBleeding, statuseffect.Params{Intensity: 10, Reserve: 6})
	setEffects(f.s, f.chars[1], bleed)
	a := f.queuedWithTests(t, 1)
	mustOpenNext(t, f.s)
	// O tratado tem uma ação na fila, que a morte tira.
	queued := bareAction(f.chars[1])
	if err := f.s.EnqueueAction(f.players[1], queued); err != nil {
		t.Fatal(err)
	}
	bar := f.sheets[f.chars[1]].GetAllStatusBar()[enum.Health]
	if err := bar.SetCurrent(bar.GetMin()); err != nil {
		t.Fatal(err)
	}

	_, _, h, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Accuracy}, 0,
		matchsession.ChainTestEdit{Against: bleed.ID, Modifier: intp(20)})
	if err != nil {
		t.Fatal(err)
	}
	if !f.s.IsDead(f.chars[1]) {
		t.Fatal("the last discount did not kill")
	}
	if len(h.DeathDrops) != 1 || h.DeathDrops[0].Action.GetID() != queued.GetID() {
		t.Fatalf("death drops = %+v, want the dead one's queued action", h.DeathDrops)
	}
	for _, p := range f.s.PendingActions() {
		if p.GetID() == queued.GetID() {
			t.Fatal("the dead one's action stayed in the queue")
		}
	}
}

// Um Preso trocado para "por personagem" antes de a corrente acontecer não sai: pulado.
func TestChainEscapeSkipsRestrainedSwitchedToCharacter(t *testing.T) {
	f := newChainFixture(t)
	held := restrainedByThing(f.chars[0], intp(20), statuseffect.DisplayAfterRoll)
	setEffects(f.s, f.chars[0], held)
	_, ck := f.enqueueAgainst(t, held.ID)
	totalTo(t, f, ck, 30)
	byChar := held
	byChar.Params = statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &f.chars[1]}
	setEffects(f.s, f.chars[0], byChar)

	h := mustOpenNext(t, f.s).OpenedChain

	if _, ok := effectByID(f.s, f.chars[0], held.ID); !ok || len(h.AgainstWrites) != 0 {
		t.Fatalf("restrained stays = %v, writes = %+v", ok, h.AgainstWrites)
	}
}

// A saída do Preso grava a remoção com o instante dela (UpdatedAt), como o tratar.
func TestChainEscapeRemovalCarriesUpdatedAt(t *testing.T) {
	f := newChainFixture(t)
	held := restrainedByThing(f.chars[0], intp(20), statuseffect.DisplayAfterRoll)
	setEffects(f.s, f.chars[0], held)
	_, ck := f.enqueueAgainst(t, held.ID)
	totalTo(t, f, ck, 25)

	h := mustOpenNext(t, f.s).OpenedChain

	if len(h.AgainstWrites) != 1 || h.AgainstWrites[0].Effect.UpdatedAt.IsZero() {
		t.Fatalf("writes = %+v, want the removal with UpdatedAt", h.AgainstWrites)
	}
}

func TestChainTreatCounterattackChoiceSuspendedEdit(t *testing.T) {
	for _, tc := range []struct {
		name             string
		existing, resume bool
	}{
		{"first test", false, true}, {"existing chain", true, true}, {"never resumed", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			parent, _, reach := incomingBlow(t, f, true)
			other := f.chars[2]
			fire := burning(other, 50, 0)
			setEffects(f.s, other, fire)
			r := counterChoice(f.chars[0], parent.GetID())
			var spec *matchsession.ChainSpec
			if tc.existing {
				spec = &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}
			}
			if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec); err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
				t.Fatal(err)
			}
			*reach = false
			f.s.ResolveOpenTurn()
			c, ck, h, err := f.s.AddChainTest(r.GetID(), skilltest.Subject{Skill: enum.Acrobatics}, 0, matchsession.ChainTestEdit{Against: fire.ID})
			if err != nil {
				t.Fatal(err)
			}
			if e, _ := effectByID(f.s, other, fire.ID); e.Params.Intensity != 50 || ck.AgainstSettled || len(h.AgainstWrites) != 0 || (c.HappenedAt != nil) != tc.existing {
				t.Fatalf("settled while suspended: effect=%+v writes=%v", e, h.AgainstWrites)
			}
			want := 50
			if tc.resume {
				totalTo(t, f, ck, 12)
				*reach = true
				f.s.ResolveOpenTurn()
				f.s.ResolveOpenTurn()
				if !ck.AgainstSettled || len(f.s.TakeChainHappening().AgainstWrites) != 1 {
					t.Fatal("did not settle once on return")
				}
				want -= 12
			}
			tr, err := f.s.CloseOpenTurn()
			if err != nil {
				t.Fatal(err)
			}
			if e, _ := effectByID(f.s, other, fire.ID); e.Params.Intensity != want || len(tr.ClosedChains.AgainstWrites) != 0 || len(f.s.TakeChainHappening().AgainstWrites) != 0 {
				t.Fatalf("unexpected treatment at close: effect=%+v", e)
			}
		})
	}
}

// A tentativa pode remover o Preso. O mestre pode editar a margem em seguida.
// A sala ainda precisa da lista da disputa para ler essa nova falha.
func TestRestraintAudienceAtSettlement(t *testing.T) {
	f := newChainFixture(t)
	held := restrainedByThing(f.chars[1], intp(20), statuseffect.DisplayExplicit)
	setEffects(f.s, f.chars[1], held)
	a, ck := f.enqueueAgainst(t, held.ID)
	totalTo(t, f, ck, 20)
	held.Audience = &statuseffect.Audience{Players: []uuid.UUID{f.players[1]}}
	setEffects(f.s, f.chars[1], held)
	mustOpenNext(t, f.s)
	totalTo(t, f, ck, 16)
	if _, ok := effectByID(f.s, f.chars[1], held.ID); ok {
		t.Fatal("the restraint returned after an edit")
	}
	if e := ck.ThingRestraint; e == nil || e.CharacterID != f.chars[1] || e.Audience == nil || len(e.Audience.Players) != 1 || e.Audience.Players[0] != f.players[1] {
		t.Fatalf("the audience at settlement was lost: %+v", e)
	}
	ck.ThingViewers = []uuid.UUID{f.players[1]}
	frozen := f.s.Chain(a.GetID()).Clone()
	ck.ThingViewers[0] = uuid.Nil
	ck.ThingRestraint.Audience.Players[0] = uuid.Nil
	if c := frozen.Tests[0]; c.ThingViewers[0] != f.players[1] || c.ThingRestraint.Audience.Players[0] != f.players[1] {
		t.Fatal("the frozen chain shares the live audience")
	}
}

// Toda a corrente lê a CD antes de aplicar qualquer remoção.
func TestRestraintChecksShareTheOpeningAudience(t *testing.T) {
	f := newChainFixture(t)
	held := restrainedByThing(f.chars[1], intp(20), statuseffect.DisplayExplicit)
	setEffects(f.s, f.chars[1], held)
	a := bareAction(f.chars[0])
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Force, enum.Acrobatics), Against: []uuid.UUID{held.ID, held.ID}}
	if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
		t.Fatal(err)
	}
	checks := f.s.Chain(a.GetID()).Tests
	totalTo(t, f, checks[0], 20)
	totalTo(t, f, checks[1], 16)
	mustOpenNext(t, f.s)
	if !checks[0].Passed() || checks[1].Passed() || checks[1].ThingRestraint == nil || checks[1].ThingRestraint.ID != held.ID {
		t.Fatal("the first removal erased the second check's difficulty audience")
	}
}

// Forçar entrou com o contra-ataque suspenso. A falha sem queda não
// muda a Guarda nem remove o Preso, mas a sala precisa fixar quem lê a CD.
func TestRestraintOnResumedCounterattack(t *testing.T) {
	f := newChainFixture(t)
	parent, _, reach := incomingBlow(t, f, true)
	held := restrainedByThing(f.chars[2], intp(20), statuseffect.DisplayAfterRoll)
	setEffects(f.s, f.chars[2], held)
	r := counterChoice(f.chars[0], parent.GetID())
	spec := &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}
	if _, _, err := f.s.AttachReactionWithChain(f.players[0], r, spec); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
		t.Fatal(err)
	}
	*reach = false
	f.s.ResolveOpenTurn()
	f.s.TakeChainHappening()
	c, ck, _, err := f.s.AddChainTest(r.GetID(), skilltest.Subject{Skill: enum.Force}, 0, matchsession.ChainTestEdit{Against: held.ID})
	if err != nil {
		t.Fatal(err)
	}
	totalTo(t, f, ck, 16)
	if c.HappenedAt == nil || ck.AgainstSettled {
		t.Fatal("expected an open chain with a pending contest")
	}
	*reach = true
	f.s.ResolveOpenTurn()
	h := f.s.TakeChainHappening()
	if !ck.AgainstSettled || ck.ThingRestraint == nil || ck.Passed() || len(h.Writes) != 0 || len(h.AgainstWrites) != 0 {
		t.Fatalf("expected a failed contest without status changes: %+v", h)
	}
	if len(h.Chains) != 1 || h.Chains[0] != r.GetID() {
		t.Errorf("missing counterattack on settlement: %v", h.Chains)
	}
	*reach = false
	f.s.ResolveOpenTurn()
	*reach = true
	f.s.ResolveOpenTurn()
	if h := f.s.TakeChainHappening(); !h.Empty() {
		t.Errorf("unchanged counterattack announced again: %+v", h)
	}
}
