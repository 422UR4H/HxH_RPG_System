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

// "Nada é rolado de novo. Um dado que já caiu continua valendo" e "Tirar não é jogar fora"
// (docs/game/combate/o-mestre.md). Cada caso muda a face da fonte depois da primeira rolagem.

func retargetTo(t *testing.T, f *chainFixture, ids ...uuid.UUID) {
	t.Helper()
	ma := action.NewMasterAction()
	ma.TargetID = ids
	if _, err := f.s.ApplyMasterAction(ma, f.master); err != nil {
		t.Fatal(err)
	}
}

func TestSeatedReflexKeepsDiceWithinTurn(t *testing.T) {
	for _, tc := range []struct {
		name            string
		prone, byStatus bool
	}{
		{name: "prone target leaves and returns", prone: true},
		{name: "master bias set again after the target returns"},
		{name: "status blocks and frees the reaction", prone: true, byStatus: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			actor, target, other := f.chars[0], f.chars[1], f.chars[2]
			prone := effectOf(target, statuseffect.KindProne, statuseffect.Params{})
			if tc.prone {
				changeStatus(f.s, target, prone)
			}
			f.src.face = 9
			mustEnqueue(t, f.s, f.players[0], attackOn(actor, target))
			f.src.face = 3
			tn := mustOpen(t, f.s)
			bias := func() {
				if tc.prone {
					return
				}
				ma := conditionOn(tn.SeatedFor(target).GetID(), action.FieldDodge, action.RollCondition{Bias: -1})
				if _, err := f.s.ApplyMasterAction(ma, f.master); err != nil {
					t.Fatal(err)
				}
			}
			read := func() []int { return f.s.ResolveTurn(tn).CharacterResults[0].Dodge.Rolled }
			bias()
			before := read()
			if len(before) == 0 {
				t.Fatal("setup: the reflex did not roll")
			}
			f.src.face = 10
			if tc.byStatus {
				changeStatus(f.s, target, prone, effectOf(target, statuseffect.KindStunned, statuseffect.Params{Points: 3}))
				f.s.ResolveTurn(tn)
				changeStatus(f.s, target, prone)
			} else {
				retargetTo(t, f, other)
				retargetTo(t, f, target)
				bias()
			}
			if after := read(); !slices.Equal(before, after) {
				t.Errorf("reflex dice = %v, want the first ones %v", after, before)
			}
		})
	}
}

// Outro turno rola de novo: os dados guardados são do turno, não do personagem.
func TestSeatedReflexRollsAgainInAnotherTurn(t *testing.T) {
	f := newChainFixture(t)
	target := f.chars[1]
	changeStatus(f.s, target, effectOf(target, statuseffect.KindProne, statuseffect.Params{}))
	var got [][]int
	for _, face := range []int{3, 10} {
		f.src.face = 9
		mustEnqueue(t, f.s, f.players[0], attackOn(f.chars[0], target))
		f.src.face = face
		got = append(got, f.s.ResolveTurn(mustOpen(t, f.s)).CharacterResults[0].Dodge.Rolled)
	}
	if slices.Equal(got[0], got[1]) {
		t.Errorf("second turn reused the dice of the first: %v", got)
	}
}

func TestGrabKeepsAttackerDiceAcrossRetarget(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	a.Attack.Weapon, a.Attack.Grab = nil, "simple"
	f.src.face = 9
	mustEnqueue(t, f.s, f.players[0], a)
	f.src.face = 3
	tn := mustOpen(t, f.s)
	first := f.s.ResolveTurn(tn).CharacterResults[0].Grab
	f.src.face = 9
	retargetTo(t, f, f.chars[2])
	second := f.s.ResolveTurn(tn).CharacterResults[0].Grab
	if !first.Contact || !second.Contact {
		t.Fatal("setup: no contact")
	}
	if !slices.Equal(first.Grab.Rolled, second.Grab.Rolled) {
		t.Errorf("attacker's Grab dice = %v, want %v", second.Grab.Rolled, first.Grab.Rolled)
	}
}

func TestRemovedChainTestKeepsDice(t *testing.T) {
	points, more := 5, 8
	for _, tc := range []struct {
		name       string
		skill      enum.SkillName
		sent, back *int
	}{
		{name: "plain test", skill: enum.Acrobatics},
		{name: "charge with other points", skill: enum.Charge, sent: &points, back: &more},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			a := attackOn(f.chars[0], f.chars[1])
			a.Attack.Weapon = nil
			spec := &matchsession.ChainSpec{Tests: f.subjects(tc.skill)}
			if tc.sent != nil {
				spec.ChargePoints = []*int{tc.sent}
			}
			f.src.face = 2
			if err := f.s.EnqueueActionWithChain(f.players[0], a, spec); err != nil {
				t.Fatal(err)
			}
			mustOpen(t, f.s)
			ck := f.s.Chain(a.GetID()).Tests[0]
			before := slices.Clone(ck.Attempts.Primary)
			if len(before) == 0 {
				t.Fatal("setup: the test did not roll")
			}
			if _, _, _, err := f.s.RemoveChainTest(ck.ID); err != nil {
				t.Fatal(err)
			}
			f.src.face = 9
			add := func() []int {
				t.Helper()
				_, again, _, err := f.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: tc.skill}, 0,
					matchsession.ChainTestEdit{ChargePoints: tc.back})
				if err != nil {
					t.Fatal(err)
				}
				return again.Attempts.Primary
			}
			if after := add(); !slices.Equal(before, after) {
				t.Errorf("dice put back = %v, want %v", after, before)
			}
			if tc.sent == nil {
				// A memória devolve uma vez: um segundo teste da mesma perícia é novo.
				if second := add(); slices.Equal(before, second) {
					t.Errorf("a second test reused the same dice: %v", second)
				}
			}
		})
	}
}

// O teste retirado da reação sentada volta com os mesmos dados na reação que a substituiu.
func TestRemovedChainTestKeepsDiceInReplacingReaction(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	mustEnqueue(t, f.s, f.players[0], a)
	tn := mustOpen(t, f.s)
	seat := tn.SeatedFor(f.chars[1]).GetID()
	f.src.face = 2
	sub := skilltest.Subject{Skill: enum.Acrobatics}
	_, ck, _, err := f.s.AddChainTest(seat, sub, 0, matchsession.ChainTestEdit{})
	if err != nil {
		t.Fatal(err)
	}
	before := slices.Clone(ck.Attempts.Primary)
	if _, _, _, err := f.s.RemoveChainTest(ck.ID); err != nil {
		t.Fatal(err)
	}
	f.src.face = 9
	r := reactionBy(f.chars[1], a.GetID(), action.ReactDodge)
	if _, err := f.s.AttachReaction(f.players[1], r); err != nil {
		t.Fatal(err)
	}
	_, again, _, err := f.s.AddChainTest(r.GetID(), sub, 0, matchsession.ChainTestEdit{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, again.Attempts.Primary) {
		t.Errorf("dice put back = %v, want %v", again.Attempts.Primary, before)
	}
}

// Tirar o teste não é o único jeito de ele sair: a reação padrão pode deixar o turno, ou o mestre
// trocar a perícia antes de tirar.
func TestChainTestKeepsDiceWhenItsReactionLeaves(t *testing.T) {
	sub := skilltest.Subject{Skill: enum.Acrobatics}
	for _, tc := range []struct {
		name  string
		leave func(t *testing.T, f *chainFixture, target uuid.UUID)
	}{
		{"target leaves and returns", func(t *testing.T, f *chainFixture, target uuid.UUID) {
			retargetTo(t, f, f.chars[2])
			retargetTo(t, f, target)
		}},
		{"status swaps the reaction and goes", func(t *testing.T, f *chainFixture, target uuid.UUID) {
			changeStatus(f.s, target, effectOf(target, statuseffect.KindStunned, statuseffect.Params{Points: 3}))
			changeStatus(f.s, target)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChainFixture(t)
			target := f.chars[1]
			mustEnqueue(t, f.s, f.players[0], attackOn(f.chars[0], target))
			tn := mustOpen(t, f.s)
			f.src.face = 2
			before := addChainTest(t, f, tn.SeatedFor(target).GetID(), sub)
			tc.leave(t, f, target)
			f.src.face = 9
			if after := addChainTest(t, f, tn.SeatedFor(target).GetID(), sub); !slices.Equal(before, after) {
				t.Errorf("dice put back = %v, want %v", after, before)
			}
		})
	}
}

// A reação que o desfazer devolve volta com o teste: os mesmos dados não servem a outro.
func TestRestoredReactionDoesNotLendItsDice(t *testing.T) {
	f := newChainFixture(t)
	target, sub := f.chars[1], skilltest.Subject{Skill: enum.Acrobatics}
	mustEnqueue(t, f.s, f.players[0], attackOn(f.chars[0], target))
	tn := mustOpen(t, f.s)
	seat := tn.SeatedFor(target).GetID()
	f.src.face = 2
	before := addChainTest(t, f, seat, sub)
	f.s.ReplaceStatusEffects(target, []statuseffect.Effect{effectOf(target, statuseffect.KindStunned, statuseffect.Params{Points: 3})})
	_, drops := f.s.DropRefusedByStatusWithReactions(target)
	changeStatus(f.s, target)
	if _, refused := f.s.RestoreSwappedReactions(drops); len(drops) == 0 || len(refused) > 0 {
		t.Fatalf("setup: swapped %d, refused %+v", len(drops), refused)
	}
	if got := f.s.Chain(seat).Tests[0].Attempts.Primary; !slices.Equal(got, before) {
		t.Fatalf("restored dice = %v, want %v", got, before)
	}
	f.src.face = 9
	if second := addChainTest(t, f, seat, sub); slices.Equal(second, before) {
		t.Errorf("a second test reused the dice of the restored one: %v", second)
	}
}

func TestRemovedChainTestKeepsDiceUnderEverySubjectItHad(t *testing.T) {
	first, swapped := skilltest.Subject{Skill: enum.Acrobatics}, skilltest.Subject{Skill: enum.Legerity}
	for _, back := range []skilltest.Subject{first, swapped} {
		t.Run(back.Name(), func(t *testing.T) {
			f := newChainFixture(t)
			a := attackOn(f.chars[0], f.chars[1])
			mustEnqueue(t, f.s, f.players[0], a)
			mustOpen(t, f.s)
			f.src.face = 2
			before := addChainTest(t, f, a.GetID(), first)
			id := f.s.Chain(a.GetID()).Tests[0].ID
			if _, _, err := f.s.EditChainTest(id, matchsession.ChainTestEdit{Subject: &swapped}); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := f.s.RemoveChainTest(id); err != nil {
				t.Fatal(err)
			}
			f.src.face = 9
			if after := addChainTest(t, f, a.GetID(), back); !slices.Equal(before, after) {
				t.Errorf("dice put back = %v, want %v", after, before)
			}
		})
	}
}

// A ação que um status tirou da fila e o desfazer devolve traz também os dados guardados dela.
func TestRestoredActionKeepsTheDiceOfItsRemovedTests(t *testing.T) {
	f := newChainFixture(t)
	a, sub := bareAction(f.chars[0]), skilltest.Subject{Skill: enum.Acrobatics}
	f.src.face = 2
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics, enum.Stealth)}); err != nil {
		t.Fatal(err)
	}
	ck := f.s.Chain(a.GetID()).Tests[0]
	before := slices.Clone(ck.Attempts.Primary)
	if _, _, _, err := f.s.RemoveChainTest(ck.ID); err != nil {
		t.Fatal(err)
	}
	f.s.ReplaceStatusEffects(f.chars[0], []statuseffect.Effect{kindOnly(f.chars[0], statuseffect.KindStunned)})
	drops := f.s.DropRefusedByStatus(f.chars[0])
	f.s.ReplaceStatusEffects(f.chars[0], nil)
	if restored, refused := f.s.RestoreCancelledByStatus(drops); len(restored) != 1 {
		t.Fatalf("setup: refused %+v", refused)
	}
	mustOpen(t, f.s)
	f.src.face = 9
	if after := addChainTest(t, f, a.GetID(), sub); !slices.Equal(before, after) {
		t.Errorf("dice put back = %v, want %v", after, before)
	}
}

func addChainTest(t *testing.T, f *chainFixture, id uuid.UUID, sub skilltest.Subject) []int {
	t.Helper()
	_, ck, _, err := f.s.AddChainTest(id, sub, 0, matchsession.ChainTestEdit{})
	if err != nil {
		t.Fatal(err)
	}
	return slices.Clone(ck.Attempts.Primary)
}

func TestCounterattackDefenseRemovedTestDiceExpireAtClose(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	a, b := openCounterattacks(t, f, parent)
	tn := f.s.GetActiveRound().CurrentTurn()
	var defenses []*action.Action
	for _, counter := range []*action.Action{a, b} {
		defense := tn.SeatedForParent(parent.GetActorID(), counter.GetID())
		if defense == nil {
			t.Fatal("faltou defesa do contra-ataque")
		}
		_, ck, _, err := f.s.AddChainTest(defense.GetID(), skilltest.Subject{Skill: enum.Acrobatics}, 0, matchsession.ChainTestEdit{})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := f.s.RemoveChainTest(ck.ID); err != nil {
			t.Fatal(err)
		}
		if !f.s.HasParkedChainDiceForTest(defense) {
			t.Fatal("dados perdidos antes do fechamento")
		}
		defenses = append(defenses, defense)
	}
	tr, err := f.s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	f.s.TakeOverridesFor(tr.Closed)
	for _, defense := range defenses {
		if f.s.HasParkedChainDiceForTest(defense) {
			t.Errorf("dados da defesa ainda guardados para o golpe %s", defense.ReactToID)
		}
	}
}
