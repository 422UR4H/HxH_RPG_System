package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// O status que a própria corrente causa não muda os testes que ela já fez: "o que veio antes
// vale" (docs/game/testes.md, o patamar do 10). O último desconto do tratamento mata o ator.
func TestChainIgnoresStatusItCaused(t *testing.T) {
	for _, skill := range []enum.SkillName{enum.Acrobatics, enum.Vision} {
		t.Run(skill.String(), func(t *testing.T) {
			f := newChainFixture(t)
			me := f.chars[0]
			bar := f.sheets[me].GetAllStatusBar()[enum.Health]
			bar.DecreaseAt(bar.GetCurrent() - bar.GetMin())
			bleed := effectOf(me, statuseffect.KindBleeding, statuseffect.Params{Intensity: 5, Reserve: 9})
			setEffects(f.s, me, bleed)
			a := attackOn(me, f.chars[1])
			if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{
				Tests: f.subjects(skill, enum.Legerity), Against: []uuid.UUID{uuid.Nil, bleed.ID},
			}); err != nil {
				t.Fatal(err)
			}
			c := f.s.Chain(a.GetID())
			setChainCD(t, f, c.Tests[0].ID, 10)
			before := c.Tests[0].Outcome.Total
			op := mustOpen(t, f.s).ActionRef()
			if !f.s.IsDead(me) {
				t.Fatal("setup: the treatment did not kill the actor")
			}
			for range 2 { // a releitura de um comando seguinte dá o mesmo
				if got := c.Tests[0].Outcome.Total; got != before {
					t.Errorf("earlier test total = %d, want %d", got, before)
				}
				if op.Chain.Skipped {
					t.Error("the strike was skipped by the chain's own consequence")
				}
				f.s.ResolveOpenTurn()
			}
		})
	}
}

// Um status que o mestre põe no turno aberto continua mudando a leitura (skill-tests.md,
// "Mudança de status no turno").
func TestChainStillReadsStatusFromOutside(t *testing.T) {
	f := newChainFixture(t)
	a := attackOn(f.chars[0], f.chars[1])
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Vision)}); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, f.s)
	c := f.s.Chain(a.GetID())
	before := c.Tests[0].Outcome.Total
	weak := effectOf(f.chars[0], statuseffect.KindWeakened, statuseffect.Params{Penalty: 3})
	weak.Aptitude = statuseffect.AptitudePhysical
	blind := effectOf(f.chars[0], statuseffect.KindUnconscious, statuseffect.Params{})
	changeStatus(f.s, f.chars[0], weak, blind)
	if c.Tests[0].Outcome.Total == before && !c.Tests[0].Outcome.AutoFailed {
		t.Error("the master's status did not change the reading")
	}
}

func setChainCD(t *testing.T, f *chainFixture, id uuid.UUID, value int) {
	t.Helper()
	if _, _, err := f.s.EditChainTest(id, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: value}}); err != nil {
		t.Fatal(err)
	}
}
