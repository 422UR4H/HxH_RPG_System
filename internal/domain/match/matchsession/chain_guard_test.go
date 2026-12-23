package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

func TestChainGuardSubjectEdit(t *testing.T) {
	f := newChainFixture(t)
	actor := f.chars[0]
	a := attackOn(actor, f.chars[1])
	a.Move = moveOnly(actor).Move
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	c := f.s.Chain(a.GetID())
	ck := c.Tests[0]
	failBy(t, f, ck)
	op := mustOpen(t, f.s).ActionRef()
	if !hasOpenGuard(f, actor) || c.MoveSkippedAtHappen {
		t.Fatal("expected movement before the fall")
	}
	for _, tc := range []struct {
		skill enum.SkillName
		guard bool
	}{{enum.Vision, false}, {enum.Heal, true}} {
		_, h, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Subject: &skilltest.Subject{Skill: tc.skill}})
		if err != nil || !op.Chain.Skipped || hasOpenGuard(f, actor) != tc.guard || len(h.Writes) != 1 || h.Writes[0].Delete == tc.guard {
			t.Fatalf("%s: err=%v chain=%+v writes=%+v", tc.skill, err, op.Chain, h.Writes)
		}
	}
	test := skilltest.Step{Kind: skilltest.StepTest, TestID: ck.ID}
	move, attack := skilltest.Step{Kind: skilltest.StepMove}, skilltest.Step{Kind: skilltest.StepAttack}
	if _, _, err := f.s.ReorderChain(a.GetID(), []skilltest.Step{test, move, attack}); err != nil || !op.Chain.MoveSkipped || c.MoveSkippedAtHappen {
		t.Fatalf("an edit changed the original movement: err=%v chain=%+v", err, op.Chain)
	}
	if _, _, err := f.s.ReorderChain(a.GetID(), []skilltest.Step{move, attack, test}); err != nil || op.Chain.Skipped || f.s.HasCounterattackOpening(op) || !hasOpenGuard(f, actor) {
		t.Fatalf("a fall after the strike must only open the guard: err=%v chain=%+v", err, op.Chain)
	}
}

func TestChainGuardSharedByActionAndReaction(t *testing.T) {
	f := newChainFixture(t)
	actor := f.chars[0]
	a := attackOn(actor, actor)
	if err := f.s.EnqueueActionWithChain(f.players[0], a, &matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err != nil {
		t.Fatal(err)
	}
	first := f.s.Chain(a.GetID()).Tests[0]
	failBy(t, f, first)
	tn := mustOpen(t, f.s)
	guard := f.s.StatusEffectsOf(actor)[0].ID
	r := tn.SeatedFor(actor)
	_, second, _, err := f.s.AddChainTest(r.GetID(), skilltest.Subject{Skill: enum.Heal}, 0, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 999}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, h, err := f.s.OpenReactionWithChain(r.GetID()); err != nil || !second.Breaks || len(h.Writes) != 0 {
		t.Fatalf("second fall: %v, writes=%+v", err, h.Writes)
	}
	off := matchsession.ChainTestEdit{Breaks: breaksMark(matchsession.BreaksNo)}
	if _, h, err := f.s.EditChainTest(first.ID, off); err != nil || len(h.Writes) != 0 || openGuardCount(f, actor) != 1 {
		t.Fatalf("first edit removed the shared guard: %v, writes=%+v", err, h.Writes)
	}
	if _, h, err := f.s.EditChainTest(second.ID, off); err != nil || len(h.Writes) != 1 || !h.Writes[0].Delete || h.Writes[0].Effect.ID != guard || hasOpenGuard(f, actor) {
		t.Fatalf("last edit did not remove the original guard: %v, writes=%+v", err, h.Writes)
	}
}

func TestChainGuardDefense(t *testing.T) {
	for _, kind := range []string{"punch", "crush"} {
		t.Run(kind, func(t *testing.T) {
			f := newChainFixture(t)
			target := f.chars[1]
			a := attackOn(f.chars[0], target)
			a.Attack.Weapon = nil
			if kind == "crush" {
				a.Attack.Grab = "targeted"
			}
			f.src.face = 9
			mustEnqueue(t, f.s, f.players[0], a)
			tn := mustOpen(t, f.s)
			r := tn.SeatedFor(target)
			if kind == "crush" {
				tn.GrabAttemptsRef(target, turn.GrabRoll).Primary = []int{9, 9}
			}
			_, ck, _, err := f.s.AddChainTest(r.GetID(), skilltest.Subject{Skill: enum.Vision}, 0, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 999}})
			if err != nil {
				t.Fatal(err)
			}
			if preview := f.s.ResolveTurn(tn).CharacterResults[0]; !preview.Defense.Passive {
				t.Fatal("perception failure rolled the preview defense")
			}
			if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
				t.Fatal(err)
			}
			check := func(passive bool) {
				t.Helper()
				cr := f.s.ResolveTurn(tn).CharacterResults[0]
				if cr.Avoided || cr.Dodge.Total != 0 || cr.Defense.Total == 0 || cr.Defense.Passive != passive || hasOpenGuard(f, target) == passive {
					t.Fatalf("passive=%t: %+v", passive, cr)
				}
			}
			check(true)
			if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Subject: &skilltest.Subject{Skill: enum.Acrobatics}}); err != nil {
				t.Fatal(err)
			}
			check(false)
			changeStatus(f.s, target)
			check(true)
			changeStatus(f.s, target, effectOf(target, statuseffect.KindParalyzed, statuseffect.Params{Domains: []statuseffect.Domain{statuseffect.DomainDefense}}))
			if cr := f.s.ResolveTurn(tn).CharacterResults[0]; cr.Defense.Total != 0 {
				t.Fatalf("blocked defense: %+v", cr.Defense)
			}
		})
	}
}

func TestChainGuardCounterattackOpening(t *testing.T) {
	f := newChainFixture(t)
	actor := f.chars[0]
	a := f.queuedWithTests(t, 1)
	ck := f.s.Chain(a.GetID()).Tests[0]
	base := ck.Outcome.Total
	setChainCD(t, f, ck.ID, base+9)
	op := mustOpen(t, f.s).ActionRef()
	check := func(skipped, guard, opening bool) {
		t.Helper()
		if op.Chain.Skipped != skipped || hasOpenGuard(f, actor) != guard || f.s.HasCounterattackOpening(op) != opening {
			t.Fatalf("skipped=%t guard=%t opening=%t", op.Chain.Skipped, hasOpenGuard(f, actor), f.s.HasCounterattackOpening(op))
		}
	}
	check(false, false, false)
	mark := func(m matchsession.BreaksMark) {
		t.Helper()
		if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Breaks: &m}); err != nil {
			t.Fatal(err)
		}
	}
	mark(matchsession.BreaksYes)
	check(true, true, true)
	mark(matchsession.BreaksAuto)
	check(false, false, false)
	setChainCD(t, f, ck.ID, base+10)
	check(true, true, true)
	mark(matchsession.BreaksNo)
	check(false, false, false)
	mark(matchsession.BreaksAuto)
	changeStatus(f.s, actor)
	check(true, false, false)
	changeStatus(f.s, actor, effectOf(actor, statuseffect.KindOpenGuard, statuseffect.Params{}))
	check(true, true, true)
	if _, _, err := f.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Subject: &skilltest.Subject{Skill: enum.Vision}}); err != nil {
		t.Fatal(err)
	}
	check(true, true, false)
}
