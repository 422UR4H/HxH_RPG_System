package matchsession_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// steadyAgainstStun põe dados altos no teste de atordoamento do personagem no turno (o golpe da
// fixture não o atordoa), para os testes que não são sobre o atordoamento: o Atordoado tiraria
// da fila as ações dele.
func steadyAgainstStun(tn *turn.Turn, chars ...uuid.UUID) {
	for _, c := range chars {
		a := tn.StunAttemptsRef(c)
		a.Primary = []int{99, 99}
		a.Extra = nil
	}
}

// stunOn é o resultado do alvo na resolução.
func stunOn(t *testing.T, res *service.TurnResolution, target uuid.UUID) service.CharacterResult {
	t.Helper()
	for _, cr := range res.CharacterResults {
		if cr.TargetID == target {
			return cr
		}
	}
	t.Fatalf("no result for %v", target)
	return service.CharacterResult{}
}

// editDamage põe o ajuste do mestre no dano do golpe aberto.
func editDamage(t *testing.T, s *matchsession.MatchSession, tn *turn.Turn, mod int) {
	t.Helper()
	ma := action.NewMasterAction()
	ma.ActionID = tn.ActionRef().GetID()
	ma.Conditions = []action.ConditionEdit{{Field: action.FieldDamage, Condition: action.RollCondition{Modifier: mod}}}
	if _, err := s.ApplyMasterAction(ma, uuid.New()); err != nil {
		t.Fatalf("ApplyMasterAction(damage %+d): %v", mod, err)
	}
}

func stunnedEffectOf(s *matchsession.MatchSession, charID uuid.UUID) *statuseffect.Effect {
	for _, e := range s.StatusEffectsOf(charID) {
		if e.Kind == statuseffect.KindStunned {
			return &e
		}
	}
	return nil
}

func TestStunAfterTheBlow(t *testing.T) {
	noEffects := func(uuid.UUID) []statuseffect.Effect { return nil }

	t.Run("a failed test stuns the target at the close", func(t *testing.T) {
		// Dados 9: o golpe dá 20, a Tenacidade 0 + 9 + 9 = 18 falha por 2.
		s, tn, b := openAttackOn(t, 9, noEffects)
		cr := stunOn(t, s.ResolveTurn(tn), b)
		if cr.Stun == nil || !cr.Stun.Failed || cr.Stun.Points != cr.EffectiveDamage-cr.Stun.Roll.Total {
			t.Fatalf("stun = %+v (damage %d), want a failure", cr.Stun, cr.EffectiveDamage)
		}
		version := s.StatusVersion()

		tr, err := s.CloseOpenTurn()
		if err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		st := stunnedEffectOf(s, b)
		if st == nil || st.Params.Points != cr.Stun.Points {
			t.Fatalf("B's stunned = %+v, want %d points", st, cr.Stun.Points)
		}
		if len(tr.Stuns) != 1 || tr.Stuns[0].Effect.ID != st.ID || tr.Stuns[0].Event == nil ||
			tr.Stuns[0].Event.Change != statuseffect.ChangeApplied {
			t.Fatalf("Stuns = %+v, want B's stunned applied", tr.Stuns)
		}
		if len(tr.StunTests) != 1 {
			t.Fatalf("StunTests = %d, want 1", len(tr.StunTests))
		}
		ck := tr.StunTests[0]
		if ck.CharacterID != b || ck.Origin.Kind != skilltest.OriginAutomatic || ck.Origin.ActionID != tn.ActionRef().GetID() ||
			ck.Origin.BatchID != uuid.Nil || ck.Cause != matchsession.StunCauseHit || ck.Producer != skilltest.ProducerSystem ||
			ck.State != skilltest.StateRolled || ck.Subject.Skill != enum.Tenacity || ck.NoDifficulty ||
			ck.Difficulty.Value != cr.EffectiveDamage || ck.Against == nil || *ck.Against != st.ID ||
			ck.Outcome == nil || ck.Outcome.Total != cr.Stun.Roll.Total || ck.ResolvedAt == nil || ck.Passed() {
			t.Fatalf("stun test = %+v, want the automatic Tenacity test of the blow against B's stunned", ck)
		}
		if len(ck.Attempts.Primary) != 2 {
			t.Fatalf("stun test attempts = %+v, want the dice the turn kept", ck.Attempts)
		}
		if s.StatusVersion() == version {
			t.Fatal("the stun did not bump the status version")
		}
	})

	t.Run("the stunned drops what the target had queued", func(t *testing.T) {
		s, _, b := openAttackOn(t, 9, noEffects)
		queued := mustEnqueue(t, s, lastPlayerB, moveBy(b))
		tr, err := s.CloseOpenTurn()
		if err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		if len(tr.Stuns) != 1 || len(tr.StunDrops) != 1 || tr.StunDrops[0].Action.GetID() != queued.GetID() {
			t.Fatalf("Stuns %d, StunDrops %+v, want B's queued move dropped", len(tr.Stuns), tr.StunDrops)
		}
		if s.IsQueued(queued.GetID()) {
			t.Fatal("B's move is still queued")
		}
	})

	t.Run("the dice fall once and are reread against the edited damage", func(t *testing.T) {
		s, tn, b := openAttackOn(t, 9, noEffects)
		first := stunOn(t, s.ResolveTurn(tn), b)
		if first.Stun == nil {
			t.Fatal("no stun test on the landed blow")
		}
		src := &countingSource{face: 1}
		s.SetRollSource(src)

		editDamage(t, s, tn, 5)
		again := stunOn(t, s.ResolveTurn(tn), b)
		if src.rolls != 0 {
			t.Fatalf("%d die/dice rolled again after the edit, want none", src.rolls)
		}
		if again.Stun == nil || again.Stun.Roll.Total != first.Stun.Roll.Total {
			t.Fatalf("stun = %+v, want the same total %d", again.Stun, first.Stun.Roll.Total)
		}
		if again.Stun.FinalDamage != again.EffectiveDamage || again.EffectiveDamage == first.EffectiveDamage {
			t.Fatalf("final damage %d (stun reads %d), want the edited one, not %d",
				again.EffectiveDamage, again.Stun.FinalDamage, first.EffectiveDamage)
		}
		if again.Stun.Points != again.EffectiveDamage-again.Stun.Roll.Total {
			t.Fatalf("points = %d, want %d", again.Stun.Points, again.EffectiveDamage-again.Stun.Roll.Total)
		}

		// O mestre baixa o dano até o total: empate passa, e o fechamento não atordoa.
		editDamage(t, s, tn, 5-(again.EffectiveDamage-again.Stun.Roll.Total))
		tied := stunOn(t, s.ResolveTurn(tn), b)
		if tied.Stun == nil || tied.Stun.Failed || tied.EffectiveDamage != tied.Stun.Roll.Total {
			t.Fatalf("stun = %+v (damage %d), want a pass on the tie", tied.Stun, tied.EffectiveDamage)
		}
		tr, err := s.CloseOpenTurn()
		if err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		if src.rolls != 0 || len(tr.Stuns) != 0 || stunnedEffectOf(s, b) != nil {
			t.Fatalf("rolls %d, Stuns %+v, B's stunned %+v: want a pass with no new dice", src.rolls, tr.Stuns, stunnedEffectOf(s, b))
		}
		if len(tr.StunTests) != 1 || tr.StunTests[0].Against != nil || !tr.StunTests[0].Passed() {
			t.Fatalf("StunTests = %+v, want the passed test against nothing", tr.StunTests)
		}
	})

	t.Run("killed by the blow, not stunned", func(t *testing.T) {
		f := newDeathFixture(t)
		f.setHP(t, f.healthBar(t).GetMin()-1+f.damage)
		cr := stunOn(t, f.session.ResolveTurn(f.turn), f.b)
		if cr.Stun == nil || !cr.Dies {
			t.Fatalf("stun = %+v, dies %v: want the test shown on a killing blow", cr.Stun, cr.Dies)
		}
		tr := f.close(t)
		if len(tr.Deaths) != 1 || len(tr.Stuns) != 0 || len(tr.StunTests) != 0 || stunnedEffectOf(f.session, f.b) != nil {
			t.Fatalf("Deaths %d, Stuns %+v, StunTests %d: want dead and not stunned", len(tr.Deaths), tr.Stuns, len(tr.StunTests))
		}
		if stunOn(t, tr.ClosedResolution, f.b).Stun == nil {
			t.Fatal("the closed resolution lost the stun test the master reads")
		}
	})

	t.Run("a failure sums into the stunned the target has", func(t *testing.T) {
		var existing statuseffect.Effect
		s, tn, b := openAttackOn(t, 9, func(b uuid.UUID) []statuseffect.Effect {
			existing = effectOf(b, statuseffect.KindStunned, statuseffect.Params{Points: 5})
			// Apelido e quem vê restritos: a soma fica com os do existente.
			existing.Alias = "Golpe na nuca"
			existing.Audience = &statuseffect.Audience{Players: []uuid.UUID{uuid.New()}}
			return []statuseffect.Effect{existing}
		})
		cr := stunOn(t, s.ResolveTurn(tn), b)
		// O mestre acerta o dano para a falha ser por 3.
		editDamage(t, s, tn, cr.Stun.Roll.Total+3-cr.EffectiveDamage)
		cr = stunOn(t, s.ResolveTurn(tn), b)
		if cr.Stun == nil || cr.Stun.Points != 3 {
			t.Fatalf("setup: stun = %+v, want a failure by 3", cr.Stun)
		}
		tr, err := s.CloseOpenTurn()
		if err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		st := stunnedEffectOf(s, b)
		if st == nil || st.ID != existing.ID || st.Params.Points != 8 {
			t.Fatalf("B's stunned = %+v, want the existing one at 5 + 3 = 8", st)
		}
		if len(tr.Stuns) != 1 || tr.Stuns[0].Event == nil || tr.Stuns[0].Event.Change != statuseffect.ChangeEdited ||
			tr.Stuns[0].Effect.Params.Points != 8 {
			t.Fatalf("Stuns = %+v, want the sum recorded as an edit", tr.Stuns)
		}
		for where, e := range map[string]statuseffect.Effect{"session": *st, "write": tr.Stuns[0].Effect} {
			if e.Alias != existing.Alias || e.Audience == nil || len(e.Audience.Players) != 1 ||
				e.Audience.Players[0] != existing.Audience.Players[0] || e.Audience.Everyone || e.Audience.Owner {
				t.Fatalf("%s: alias %q audience %+v, want the existing %q %+v", where, e.Alias, e.Audience, existing.Alias, existing.Audience)
			}
		}
		if len(tr.StunTests) != 1 || tr.StunTests[0].Against == nil || *tr.StunTests[0].Against != existing.ID {
			t.Fatalf("StunTests = %+v, want the test against the summed stunned", tr.StunTests)
		}
	})
}

func TestStunFromSkillTest(t *testing.T) {
	t.Run("damage 12 against Tenacity 7 stuns for 5", func(t *testing.T) {
		s, _, b := openAttackOn(t, 9, func(uuid.UUID) []statuseffect.Effect { return nil })
		// Tenacidade 0 na ficha nova; os dados 3 e 4 dão 7.
		s.SetRollSource(&scriptedFaces{faces: []int{3, 4}})
		batch := uuid.New()
		version := s.StatusVersion()

		ck, w, err := s.StunFromSkillTest(b, 12, batch, time.Now())
		if err != nil {
			t.Fatalf("StunFromSkillTest: %v", err)
		}
		st := stunnedEffectOf(s, b)
		if st == nil || st.Params.Points != 5 {
			t.Fatalf("B's stunned = %+v, want 5 points", st)
		}
		if w == nil || w.Effect.ID != st.ID || w.Event == nil || w.Event.Change != statuseffect.ChangeApplied {
			t.Fatalf("write = %+v, want B's stunned applied", w)
		}
		if ck == nil || ck.Outcome == nil || ck.Outcome.Total != 7 || ck.Difficulty.Value != 12 ||
			ck.Origin.Kind != skilltest.OriginAutomatic || ck.Origin.BatchID != batch || ck.Origin.ActionID != uuid.Nil ||
			ck.Cause != matchsession.StunCauseSkillTest || ck.Against == nil || *ck.Against != st.ID ||
			ck.Producer != skilltest.ProducerSystem || ck.State != skilltest.StateRolled || ck.ResolvedAt == nil {
			t.Fatalf("stun test = %+v, want Tenacity 7 against 12 in the batch", ck)
		}
		if s.StatusVersion() == version {
			t.Fatal("the stun did not bump the status version")
		}
	})

	t.Run("no damage or dead, no test", func(t *testing.T) {
		s, _, b := openAttackOn(t, 9, func(b uuid.UUID) []statuseffect.Effect { return nil })
		if ck, w, err := s.StunFromSkillTest(b, 0, uuid.New(), time.Now()); ck != nil || w != nil || err != nil {
			t.Fatalf("damage 0: %+v, %+v, %v, want nothing", ck, w, err)
		}
		setEffects(s, b, effectOf(b, statuseffect.KindDead, statuseffect.Params{}))
		if ck, w, err := s.StunFromSkillTest(b, 12, uuid.New(), time.Now()); ck != nil || w != nil || err != nil {
			t.Fatalf("dead: %+v, %+v, %v, want nothing", ck, w, err)
		}
	})
}
