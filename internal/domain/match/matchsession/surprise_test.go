package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestSurpriseBeforeDeclaration(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	id, actor := parent.GetID(), f.chars[0]
	q := attackOn(actor, f.chars[1])
	if err := f.s.EnqueueAction(f.players[0], q); err != nil {
		t.Fatal(err)
	}
	f.s.SetSurprised(id, actor, true)
	if !slices.Equal(f.s.ReactionChoices(actor, id, true), []action.ReactionKind{action.ReactDefault}) ||
		f.s.HasCounterattackOpeningFor(parent, actor) || f.s.CounterattackAvailable(actor, id, true) || f.s.PreparedStrike(actor, id) != nil {
		t.Fatal("offered an active response to a surprised target")
	}
	if !slices.Contains(f.s.ReactionChoices(f.npc, id, true), action.ReactCounterattack) {
		t.Fatal("other target lost its opening")
	}
	before := f.src.rolls
	disguised := counterChoice(actor, id)
	disguised.ReactionKind = action.ReactDefault
	for _, r := range []*action.Action{
		counterChoice(actor, id), repelTo(actor, id, [2]int{1, 2}), dodgeTo(actor, id, action.ReactNothing),
		dodgeTo(actor, id, action.ReactDodge), dodgeTo(actor, id, action.ReactClosedEscape), disguised,
	} {
		if _, err := f.s.AttachReaction(f.players[0], r); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	if _, _, err := f.s.AttachReactionWithChain(f.players[0], dodgeTo(actor, id, action.ReactDefault),
		&matchsession.ChainSpec{Tests: f.subjects(enum.Acrobatics)}); err == nil {
		t.Fatal("passive response accepted active tests")
	}
	if _, speeds := f.s.BarState(actor, action.BarAction); len(speeds) > 0 || before != f.src.rolls || !f.s.IsQueued(q.GetID()) {
		t.Fatal("refused response consumed resources")
	}
	f.s.SetSurprised(id, actor, false)
	if !slices.Contains(f.s.ReactionChoices(actor, id, true), action.ReactCounterattack) {
		t.Fatal("correction did not restore choices")
	}
	f.s.SetSurprised(id, actor, true)
	changeStatus(f.s, actor, effectOf(actor, statuseffect.KindUnconscious, statuseffect.Params{}))
	if len(f.s.ReactionChoices(actor, id, true)) != 0 {
		t.Fatal("surprise restored disabled passives")
	}
	changeStatus(f.s, actor)
	if _, err := f.s.AttachReaction(f.players[0], dodgeTo(actor, id, action.ReactDefault)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	if f.s.Surprised(id, actor) {
		t.Fatal("stale surprise")
	}
}

func TestSurprisePerCounterattack(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	victim := f.chars[1]
	first, second := counterChoice(f.chars[0], parent.GetID()), counterChoice(f.npc, parent.GetID())
	for i, r := range []*action.Action{first, second} {
		owner := []uuid.UUID{f.players[0], f.master}[i]
		if _, err := f.s.AttachReaction(owner, r); err != nil {
			t.Fatal(err)
		}
		if err := f.s.SetHiddenAttackPolicy(r.GetID(), "remove"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.s.OpenReaction(r.GetID()); err != nil {
			t.Fatal(err)
		}
		if f.s.HiddenAttackPolicy(r.GetID()) != "remove" || f.s.SetHiddenAttackPolicy(r.GetID(), "keep") == nil {
			t.Fatal("policy changed after opening")
		}
		f.s.SetSurprised(r.GetID(), victim, i == 0)
	}
	if !slices.Equal(f.s.ReactionChoices(victim, first.GetID(), true), []action.ReactionKind{action.ReactDefault}) {
		t.Fatal("counterattack did not restrict target")
	}
	if _, err := f.s.AttachReaction(f.players[1], dodgeTo(victim, first.GetID(), action.ReactNothing)); err == nil {
		t.Fatal("allowed dodge against first counterattack")
	}
	if _, err := f.s.AttachReaction(f.players[1], dodgeTo(victim, second.GetID(), action.ReactNothing)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	if f.s.HiddenAttackPolicy(first.GetID()) != "remove" {
		t.Fatal("lost policy before closing announcement")
	}
	if len(f.s.HiddenAttackPolicies()) != 0 {
		t.Fatal("stale counterattack policy")
	}
}

func TestHiddenAttackPolicyLifetime(t *testing.T) {
	f := newChainFixture(t)
	move := pureMove(f.chars[0])
	if err := f.s.EnqueueAction(f.players[0], move); err != nil {
		t.Fatal(err)
	}
	if f.s.SetHiddenAttackPolicy(uuid.New(), "keep") == nil || f.s.SetHiddenAttackPolicy(move.GetID(), "keep") == nil {
		t.Fatal("accepted policy for absent or non-attack action")
	}
	if _, err := f.s.CancelAction(f.players[0], move.GetID()); err != nil {
		t.Fatal(err)
	}
	for _, cancel := range []bool{true, false} {
		a := attackOn(f.chars[1], f.chars[0])
		id := a.GetID()
		if err := f.s.EnqueueAction(f.players[1], a); err != nil {
			t.Fatal(err)
		}
		if f.s.SetHiddenAttackPolicy(id, "other") == nil {
			t.Fatal("accepted invalid policy")
		}
		for _, p := range []string{"remove", "", "keep"} {
			if err := f.s.SetHiddenAttackPolicy(id, p); err != nil || f.s.HiddenAttackPolicy(id) != p {
				t.Fatalf("policy %q: %v", p, err)
			}
		}
		delete(f.s.HiddenAttackPolicies(), id)
		if f.s.HiddenAttackPolicy(id) != "keep" {
			t.Fatal("leaked mutable state")
		}
		if cancel {
			if _, err := f.s.CancelAction(f.players[1], id); err != nil {
				t.Fatal(err)
			}
		} else {
			mustOpen(t, f.s)
			if f.s.HiddenAttackPolicy(id) != "keep" || f.s.SetHiddenAttackPolicy(id, "remove") == nil {
				t.Fatal("policy changed after opening")
			}
			if _, err := f.s.CloseOpenTurn(); err != nil {
				t.Fatal(err)
			}
		}
		if len(f.s.HiddenAttackPolicies()) != 0 || (cancel && f.s.HiddenAttackPolicy(id) != "") {
			t.Fatal("stale attack policy")
		}
	}
}

func TestPendingSurpriseBlocksAllReplies(t *testing.T) {
	f := newChainFixture(t)
	parent, _, _ := incomingBlow(t, f, true)
	id, actor := parent.GetID(), f.chars[0]
	f.s.MarkSurprisePending(parent)
	if len(f.s.ReactionChoices(actor, id, true)) != 0 || f.s.CounterattackAvailable(actor, id, true) || f.s.HasCounterattackOpeningFor(parent, actor) {
		t.Fatal("choices before perception")
	}
	if _, err := f.s.AttachReaction(f.players[0], dodgeTo(actor, id, action.ReactDefault)); err == nil {
		t.Fatal("premature reply")
	}
	f.s.SetSurprised(id, actor, false)
	if len(f.s.ReactionChoices(f.npc, id, true)) != 0 || !f.s.CounterattackAvailable(actor, id, true) {
		t.Fatal("wrong pending target")
	}
	f.s.SetSurprised(id, f.npc, true)
	if !slices.Equal(f.s.ReactionChoices(f.npc, id, true), []action.ReactionKind{action.ReactDefault}) {
		t.Fatal("missing default after failure")
	}
}

func TestUnopenedCounterattackReadsPerceptionBeforeDamage(t *testing.T) {
	f := newChainFixture(t)
	f.s.SetPerceptionPath(unobstructedSight)
	parent, _, _ := incomingBlow(t, f, true)
	if _, _, err := f.s.Hide(f.npc, uuid.New(), uuid.New(), false, unobstructedSight); err != nil {
		t.Fatal(err)
	}
	counter := counterChoice(f.npc, parent.GetID())
	if _, err := f.s.AttachReaction(f.master, counter); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetHiddenAttackPolicy(counter.GetID(), "keep"); err != nil {
		t.Fatal(err)
	}
	tr, err := f.s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	// Uma condição adquirida depois do golpe não pode transformar em falha
	// automática a leitura de quem tinha a Guarda aberta na hora do ataque.
	victim := f.chars[1]
	f.s.ReplaceStatusEffects(victim, []statuseffect.Effect{{Kind: statuseffect.KindStunned}})
	rolls := f.src.rolls
	o, readers, err := f.s.Ambush(f.npc, tr.Closed.GetID(), counter.GetID(), []uuid.UUID{victim})
	if err != nil || len(o.Readings) != 1 || !o.Readings[0].Check.Passed() || len(o.Readings[0].Check.Outcome.Rolled) != 3 ||
		f.src.rolls != rolls || f.s.Surprised(counter.GetID(), victim) || readers == nil || readers.Grants[f.players[1]].IsZero() {
		t.Fatalf("late perception: %+v, readers %v, extra dice %d, err %v", o.Readings, readers, f.src.rolls-rolls, err)
	}
}

func TestLateAmbushTargetRollsOnceAgainstOpeningStealth(t *testing.T) {
	for _, mode := range []string{"exposed", "keep", "renewed", "removed"} {
		t.Run(mode, func(t *testing.T) {
			f := newChainFixture(t)
			f.s.SetPerceptionPath(unobstructedSight)
			gon, leorio := f.chars[0], f.chars[1]
			attack := attackOn(f.npc, gon)
			if err := f.s.EnqueueAction(f.master, attack); err != nil {
				t.Fatal(err)
			}
			if mode != "exposed" {
				if err := f.s.SetHiddenAttackPolicy(attack.GetID(), "keep"); err != nil {
					t.Fatal(err)
				}
			}
			first, _, err := f.s.Hide(f.npc, uuid.New(), uuid.New(), false, unobstructedSight)
			if err != nil {
				t.Fatal(err)
			}
			turn := mustOpen(t, f.s)
			opening, _, err := f.s.Ambush(f.npc, turn.GetID(), attack.GetID(), attack.TargetID)
			if err != nil || len(opening.Readings) != 1 || !opening.Readings[0].Check.Passed() {
				t.Fatalf("opening: %+v, %v", opening, err)
			}
			switch mode {
			case "exposed", "removed":
				f.s.Expose(f.npc)
			case "renewed":
				// O efeito é o mesmo, mas a nova CD 18 não é a CD 10 da abertura.
				f.src.face = 9
				next, _, err := f.s.Hide(f.npc, turn.GetID(), uuid.New(), false, unobstructedSight)
				if err != nil || first.ID == next.ID || first.EffectID != next.EffectID {
					t.Fatalf("renewal: %+v, %v", next, err)
				}
			}
			fail := mode == "exposed"
			f.src.face = 5
			if fail {
				f.src.face = 4
			}
			before := f.src.rolls
			edit := &action.MasterAction{TargetID: []uuid.UUID{gon, leorio, leorio},
				Conditions: []action.ConditionEdit{{Field: action.FieldDamage, Condition: action.RollCondition{Bias: 1}}}}
			if _, err := f.s.ApplyMasterAction(edit, f.master); err == nil || f.src.rolls != before {
				t.Fatalf("invalid edit rolled or succeeded: %v", err)
			}
			edit.Conditions = nil
			if _, err := f.s.ApplyMasterAction(edit, f.master); err != nil {
				t.Fatal(err)
			}
			if f.src.rolls != before+2 || f.s.Surprised(attack.GetID(), leorio) != fail || f.s.Surprised(attack.GetID(), gon) {
				t.Fatalf("late target rolled %d dice, surprised=%t, want %t", f.src.rolls-before, f.s.Surprised(attack.GetID(), leorio), fail)
			}
			update := f.s.TakeAmbushUpdate()
			if update == nil || update.Report.ID != opening.ID || len(update.Report.Readings) != 2 ||
				update.Report.Readings[1].Check.Difficulty.Value != first.Stealth.Outcome.Total {
				t.Fatalf("lost opening difficulty or roll: %+v", update)
			}
			if mode == "keep" {
				if update.Readers == nil || !slices.Equal(update.Viewers, []uuid.UUID{f.players[1]}) {
					t.Fatalf("wrong new viewer: %+v", update)
				}
			} else if update.Readers != nil || len(update.Viewers) != 0 {
				t.Fatal("granted sight despite a different or expired attempt")
			}
			current, active := f.s.CurrentStealth(f.npc)
			_, revealed := current.Grants[f.players[1]]
			if active != (mode == "keep" || mode == "renewed") || revealed != (mode == "keep") {
				t.Fatalf("wrong attempt or grants: active=%t, grants=%v", active, current.Grants)
			}
			if len(opening.Readings) != 1 {
				t.Fatal("edit changed the earlier snapshot")
			}
			f.src.face = 10
			for _, targets := range [][]uuid.UUID{{}, {leorio, gon}, {gon, leorio}} {
				if _, err := f.s.ApplyMasterAction(&action.MasterAction{ActionID: attack.GetID(), TargetID: targets}, f.master); err != nil {
					t.Fatal(err)
				}
			}
			if f.src.rolls != before+2 || f.s.Surprised(attack.GetID(), leorio) != fail || f.s.TakeAmbushUpdate() != nil {
				t.Fatal("re-adding the target changed the first roll")
			}
		})
	}
}
