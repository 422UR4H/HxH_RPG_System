package matchsession_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// A cobrança dos status pelo tempo da história (plano 2026-12-19, Task 4).

type chargeFixture struct {
	s                *matchsession.MatchSession
	src              *countingSource
	playerA, playerB uuid.UUID
	a, b             uuid.UUID
	sheetA, sheetB   *csSheet.CharacterSheet
}

func newChargeFixture(t *testing.T) *chargeFixture {
	t.Helper()
	matchUUID := uuid.New()
	playerA, playerB := uuid.New(), uuid.New()
	pA, pB := makeParticipant(matchUUID, &playerA), makeParticipant(matchUUID, &playerB)
	sheetA, sheetB := buildPlainSheet(t), buildPlainSheet(t)
	s := matchsession.NewMatchSession(matchUUID,
		map[uuid.UUID]*csSheet.CharacterSheet{pA.Sheet.UUID: sheetA, pB.Sheet.UUID: sheetB},
		[]*match.Participant{pA, pB})
	src := &countingSource{face: 5}
	s.SetRollSource(src)
	return &chargeFixture{s: s, src: src, playerA: playerA, playerB: playerB,
		a: pA.Sheet.UUID, b: pB.Sheet.UUID, sheetA: sheetA, sheetB: sheetB}
}

func sec(n int) time.Duration { return time.Duration(n) * time.Second }

func bleedingOf(charID uuid.UUID, intensity, reserve int) statuseffect.Effect {
	return effectOf(charID, statuseffect.KindBleeding, statuseffect.Params{Intensity: intensity, Reserve: reserve})
}

func stunnedOf(charID uuid.UUID, points int) statuseffect.Effect {
	return effectOf(charID, statuseffect.KindStunned, statuseffect.Params{Points: points})
}

func setHP(t *testing.T, cs *csSheet.CharacterSheet, hp int) {
	t.Helper()
	if err := cs.GetAllStatusBar()[enum.Health].SetCurrent(hp); err != nil {
		t.Fatalf("SetCurrent(%d): %v", hp, err)
	}
}

func minHP(cs *csSheet.CharacterSheet) int { return cs.GetAllStatusBar()[enum.Health].GetMin() }

func effectByID(s *matchsession.MatchSession, charID, id uuid.UUID) (statuseffect.Effect, bool) {
	for _, e := range s.StatusEffectsOf(charID) {
		if e.ID == id {
			return e, true
		}
	}
	return statuseffect.Effect{}, false
}

func mustApply(t *testing.T, s *matchsession.MatchSession, p *matchsession.ChargePlan) *matchsession.ChargeResult {
	t.Helper()
	res, err := s.ApplyCharge(p, time.Now().UTC().Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("ApplyCharge: %v", err)
	}
	return res
}

func chargeOf(t *testing.T, res *matchsession.ChargeResult, charID uuid.UUID) statustick.CharacterCharge {
	t.Helper()
	if res == nil {
		t.Fatal("no charge result")
	}
	for _, c := range res.Charge.Characters {
		if c.CharacterID == charID {
			return c
		}
	}
	t.Fatalf("charge has no line for %s", charID)
	return statustick.CharacterCharge{}
}

func TestChargeWithoutEffectsOnlyMovesTheMark(t *testing.T) {
	f := newChargeFixture(t)
	p := f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false)
	if p == nil || !p.Empty() || p.LosesHP() {
		t.Fatalf("plan = %+v, want an empty plan", p)
	}
	if res := mustApply(t, f.s, p); res != nil {
		t.Fatalf("result = %+v, want nil", res)
	}
	if got := f.s.Clock().ChargedThrough(); !got.Equal(storyStart.Add(sec(10))) {
		t.Errorf("mark = %v, want start+10s", got)
	}
	if p := f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false); p != nil {
		t.Errorf("simulating to the mark again = %+v, want nil", p)
	}
}

func TestChargeBleedingPerSecond(t *testing.T) {
	f := newChargeFixture(t)
	bl := bleedingOf(f.a, 14, 0)
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bl})
	hp0 := currentHP(t, f.sheetA)

	p := f.s.SimulateCharge(storyStart.Add(sec(3)), matchsession.ChargeClock, false)
	if !p.LosesHP() || currentHP(t, f.sheetA) != hp0 {
		t.Fatal("the simulation must lose HP without touching the sheet")
	}
	res := mustApply(t, f.s, p)
	// barra 14 → 1 (resto 4); 18 → 1 (8); 22 → 2 (2)
	want := []statustick.Loss{{At: storyStart.Add(sec(1)), HP: 1}, {At: storyStart.Add(sec(2)), HP: 1}, {At: storyStart.Add(sec(3)), HP: 2}}
	if got := chargeOf(t, res, f.a).Losses; !reflect.DeepEqual(got, want) {
		t.Errorf("losses = %+v, want %+v", got, want)
	}
	if got := currentHP(t, f.sheetA); got != hp0-4 {
		t.Errorf("HP = %d, want %d", got, hp0-4)
	}
	if len(res.Damaged) != 1 || res.Damaged[0].Delta != -4 {
		t.Errorf("damaged = %+v", res.Damaged)
	}
	e, _ := effectByID(f.s, f.a, bl.ID)
	if e.Params.Reserve != 2 || e.Params.Intensity != 14 {
		t.Errorf("effect = %+v, want reserve 2 intensity 14", e.Params)
	}
	// Só a reserva mudou: o efeito é gravado sem evento (o statusTick conta a Vida perdida).
	if len(res.Writes) != 1 || res.Writes[0].Event != nil || res.Writes[0].Effect.Params.Reserve != 2 {
		t.Errorf("writes = %+v", res.Writes)
	}
	if res.Charge.From != storyStart || !res.Charge.To.Equal(storyStart.Add(sec(3))) || res.Charge.Cause != statustick.CauseClock {
		t.Errorf("charge span = %v..%v %s", res.Charge.From, res.Charge.To, res.Charge.Cause)
	}
	if got := f.s.Charges(); len(got) != 1 || got[0].ID != res.Charge.ID {
		t.Errorf("ledger = %+v", got)
	}
}

// L4: no mesmo segundo, a perda, depois a Cura, depois a recuperação.
func TestChargeOrderLossThenHealThenRecovery(t *testing.T) {
	f := newChargeFixture(t)
	bl := bleedingOf(f.a, 100, 0)
	st := stunnedOf(f.a, 50)
	un := effectOf(f.a, statuseffect.KindUnconscious, statuseffect.Params{})
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{st, bl, un})
	hp0 := currentHP(t, f.sheetA)

	res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(1)), matchsession.ChargeClock, false))
	if len(res.Tests) != 2 {
		t.Fatalf("tests = %d, want 2 (Heal, then Tenacity)", len(res.Tests))
	}
	heal, ten := res.Tests[0], res.Tests[1]
	if heal.Subject.Skill != enum.Heal || *heal.Against != bl.ID {
		t.Errorf("first test = %+v, want Heal against the Bleeding", heal.Subject)
	}
	if ten.Subject.Skill != enum.Tenacity || *ten.Against != st.ID {
		t.Errorf("second test = %+v, want Tenacity against the Stunned", ten.Subject)
	}
	for _, ck := range res.Tests {
		if ck.Origin.Kind != skilltest.OriginAutomatic || ck.Origin.TickID != res.Charge.ID ||
			ck.Producer != skilltest.ProducerSystem || ck.State != skilltest.StateRolled ||
			!ck.NoDifficulty || ck.Cause != "clock" || ck.Outcome == nil || ck.ResolvedAt == nil ||
			len(ck.Viewers) != 0 || ck.ViewersFixed || ck.Leftover != 0 {
			t.Errorf("automatic check = %+v", ck)
		}
	}
	// A perda leu a intensidade de antes da Cura: barra 100 → 10 de Vida.
	if got := currentHP(t, f.sheetA); got != hp0-10 {
		t.Errorf("HP = %d, want %d", got, hp0-10)
	}
	if e, _ := effectByID(f.s, f.a, bl.ID); e.Params.Intensity != 100-heal.Outcome.Total {
		t.Errorf("bleeding intensity = %d, want 100 - %d", e.Params.Intensity, heal.Outcome.Total)
	}
	if e, _ := effectByID(f.s, f.a, st.ID); e.Params.Points != 50-ten.Outcome.Total {
		t.Errorf("stunned points = %d, want 50 - %d", e.Params.Points, ten.Outcome.Total)
	}
}

func TestChargePreviewAndApplyUseTheSameDice(t *testing.T) {
	f := newChargeFixture(t)
	st := stunnedOf(f.a, 1000)
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{st})
	p := f.s.SimulateCharge(storyStart.Add(sec(5)), matchsession.ChargeClock, false)
	rolled := f.src.rolls
	if rolled == 0 || len(p.Tests()) != 5 {
		t.Fatalf("simulation rolled %d dice in %d tests", rolled, len(p.Tests()))
	}
	if e, _ := effectByID(f.s, f.a, st.ID); e.Params.Points != 1000 {
		t.Fatal("the simulation touched the live effect")
	}
	if p.LosesHP() {
		t.Error("recovery alone does not lose HP")
	}
	res := mustApply(t, f.s, p)
	if f.src.rolls != rolled {
		t.Errorf("apply rolled %d more dice", f.src.rolls-rolled)
	}
	sum := 0
	for i, ck := range res.Tests {
		if ck != p.Tests()[i] {
			t.Errorf("test %d is not the simulated one", i)
		}
		sum += ck.Outcome.Total
	}
	if e, _ := effectByID(f.s, f.a, st.ID); e.Params.Points != 1000-sum {
		t.Errorf("points = %d, want %d", e.Params.Points, 1000-sum)
	}
}

func TestChargePlanStale(t *testing.T) {
	t.Run("an effect applied after the simulation", func(t *testing.T) {
		f := newChargeFixture(t)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
		p := f.s.SimulateCharge(storyStart.Add(sec(5)), matchsession.ChargeClock, false)
		f.s.ReplaceStatusEffects(f.b, []statuseffect.Effect{stunnedOf(f.b, 3)})
		if _, err := f.s.ApplyCharge(p, time.Now()); !errors.Is(err, matchsession.ErrChargePlanStale) {
			t.Fatalf("err = %v, want ErrChargePlanStale", err)
		}
		if !f.s.Clock().ChargedThrough().Equal(storyStart) {
			t.Error("a stale plan must not move the mark")
		}
	})
	t.Run("the mark moved after the simulation", func(t *testing.T) {
		f := newChargeFixture(t)
		p1 := f.s.SimulateCharge(storyStart.Add(sec(5)), matchsession.ChargeClock, false)
		p2 := f.s.SimulateCharge(storyStart.Add(sec(5)), matchsession.ChargeClock, false)
		mustApply(t, f.s, p1)
		if _, err := f.s.ApplyCharge(p2, time.Now()); !errors.Is(err, matchsession.ErrChargePlanStale) {
			t.Fatalf("err = %v, want ErrChargePlanStale", err)
		}
	})
}

// Review Focus 1: o mesmo tempo nunca é cobrado duas vezes.
func TestChargeSameTimeNeverTwice(t *testing.T) {
	f := newChargeFixture(t)
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
	real := time.Now()
	if _, err := f.s.Clock().Set(storyStart.Add(sec(10)), false, real); err != nil {
		t.Fatal(err)
	}
	mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false))
	hp := currentHP(t, f.sheetA)

	// recua sem devolver e avança de novo até o mesmo ponto
	if _, err := f.s.Clock().Set(storyStart.Add(sec(4)), false, real); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Clock().Set(storyStart.Add(sec(10)), false, real); err != nil {
		t.Fatal(err)
	}
	if p := f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false); p != nil {
		t.Fatalf("plan up to the mark = %+v, want nil", p)
	}
	if currentHP(t, f.sheetA) != hp {
		t.Fatal("HP changed")
	}
	// passar do ponto cobra só o excedente
	res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(12)), matchsession.ChargeClock, false))
	if got := chargeOf(t, res, f.a).HPLost(); got != 2 || !res.Charge.From.Equal(storyStart.Add(sec(10))) {
		t.Errorf("lost %d from %v, want 2 from start+10s", got, res.Charge.From)
	}
}

// raceWithAction põe o round em disputa com uma ação de B na fila e o turno dela aberto.
func (f *chargeFixture) raceWithAction(t *testing.T) {
	t.Helper()
	f.s.GetActiveRound().SetMode(enum.Race)
	if err := f.s.EnqueueAction(f.playerB, makeActionWithSpeed(f.b, 5)); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	mustOpenNext(t, f.s)
}

// closeRaceRound fecha o turno aberto e o round, devolvendo a cobrança do round.
func (f *chargeFixture) closeRaceRound(t *testing.T) *matchsession.ChargeResult {
	t.Helper()
	for i := 0; i < 20; i++ {
		tr, err := f.s.OpenNextAction()
		if err != nil {
			t.Fatalf("OpenNextAction: %v", err)
		}
		if tr.NoActionCanPay {
			_, res, err := f.s.CloseRoundWithCharge()
			if err != nil {
				t.Fatalf("CloseRoundWithCharge: %v", err)
			}
			return res
		}
	}
	t.Fatal("the round never closed")
	return nil
}

// Review Focus 2: o Sangrando aplicado com o turno aberto não cobra no fechamento do turno, só
// no fechamento do round, uma vez.
func TestChargeEffectAppliedMidRoundChargesOnceAtRoundClose(t *testing.T) {
	f := newChargeFixture(t)
	f.raceWithAction(t)
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
	hp0 := currentHP(t, f.sheetA)

	if _, err := f.s.CloseOpenTurn(); err != nil {
		t.Fatalf("CloseOpenTurn: %v", err)
	}
	if currentHP(t, f.sheetA) != hp0 {
		t.Fatal("the turn close charged the status")
	}
	res := f.closeRaceRound(t)
	if res == nil || res.Charge.Cause != statustick.CauseRound {
		t.Fatalf("round charge = %+v", res)
	}
	if got := currentHP(t, f.sheetA); got != hp0-1 {
		t.Errorf("HP = %d, want %d (one second)", got, hp0-1)
	}
	if !res.Charge.To.Equal(storyStart.Add(sec(1))) || !f.s.Clock().ChargedThrough().Equal(storyStart.Add(sec(1))) {
		t.Errorf("charge to %v, mark %v", res.Charge.To, f.s.Clock().ChargedThrough())
	}
}

func TestChargeLeftoverOnlyOnRound(t *testing.T) {
	t.Run("round keeps the leftover for the next own act", func(t *testing.T) {
		f := newChargeFixture(t)
		st := stunnedOf(f.a, 1)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{st})
		f.raceWithAction(t)
		res := f.closeRaceRound(t)
		if res == nil || len(res.Tests) != 1 {
			t.Fatalf("result = %+v", res)
		}
		left := res.Tests[0].Outcome.Total - 1
		if left <= 0 || res.Tests[0].Leftover != left {
			t.Fatalf("leftover = %d, want %d", res.Tests[0].Leftover, left)
		}
		if _, ok := effectByID(f.s, f.a, st.ID); ok {
			t.Error("the Stunned must leave")
		}
		if len(res.Recovered) != 1 || res.Recovered[0] != f.a || f.s.RecoveryBonus(f.a) != left {
			t.Fatalf("recovered = %v, ledger bonus = %d, want [%v] / %d", res.Recovered, f.s.RecoveryBonus(f.a), f.a, left)
		}
		// A sobra mora no ledger (LifetimeNextOwnAct): toda ação de A na fila a mostra até a
		// primeira abrir e gastá-la; a outra é re-derivada sem ela.
		first, second := makeAction(f.a), makeAction(f.a)
		if err := f.s.EnqueueAction(f.playerA, first); err != nil {
			t.Fatal(err)
		}
		if err := f.s.EnqueueAction(f.playerA, second); err != nil {
			t.Fatal(err)
		}
		if first.RecoveryBonus.Action != left || second.RecoveryBonus.Action != left {
			t.Errorf("queued bonus = %+v / %+v, want %d on both", first.RecoveryBonus, second.RecoveryBonus, left)
		}
		if _, err := f.s.PullAction(first.GetID()); err != nil {
			t.Fatalf("PullAction: %v", err)
		}
		if first.RecoveryBonus.Action != left || second.RecoveryBonus.Action != 0 {
			t.Errorf("bonus after the first opened = %+v / %+v, want %d / 0", first.RecoveryBonus, second.RecoveryBonus, left)
		}
		if first.Speed.Result-second.Speed.Result != left {
			t.Errorf("speeds %d vs %d, want a difference of %d", first.Speed.Result, second.Speed.Result, left)
		}
		if got := f.s.RecoveryBonus(f.a); got != 0 {
			t.Errorf("ledger bonus after the act = %d, want 0", got)
		}
	})
	t.Run("several leftovers add up and Race to Free drops them", func(t *testing.T) {
		f := newChargeFixture(t)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{stunnedOf(f.a, 1),
			effectOf(f.a, statuseffect.KindParalyzed, statuseffect.Params{Points: 1})})
		f.raceWithAction(t)
		res := f.closeRaceRound(t)
		want := res.Tests[0].Leftover + res.Tests[1].Leftover
		if _, err := f.s.SetRoundMode(enum.Free); err != nil {
			t.Fatal(err)
		}
		if want <= 0 {
			t.Fatalf("leftovers %d", want)
		}
		if got := f.s.RecoveryBonus(f.a); got != 0 {
			t.Errorf("bonus after Race→Free = %d, want 0", got)
		}
	})
	t.Run("a scene change drops it", func(t *testing.T) {
		f := newChargeFixture(t)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{stunnedOf(f.a, 1)})
		f.raceWithAction(t)
		if res := f.closeRaceRound(t); res == nil || res.Tests[0].Leftover <= 0 {
			t.Fatalf("result = %+v", res)
		}
		if _, _, _, err := f.s.ChangeScene(enum.Roleplay, "", matchsession.SceneClose{}); err != nil {
			t.Fatal(err)
		}
		if got := f.s.RecoveryBonus(f.a); got != 0 {
			t.Errorf("bonus after the scene change = %d, want 0", got)
		}
	})
	t.Run("a clock jump loses it", func(t *testing.T) {
		f := newChargeFixture(t)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{stunnedOf(f.a, 1)})
		res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(1)), matchsession.ChargeClock, false))
		if res.Tests[0].Leftover != 0 || f.s.RecoveryBonus(f.a) != 0 {
			t.Error("the leftover must be lost outside the Race round")
		}
	})
}

func TestCombinedActionSplitsTheBonus(t *testing.T) {
	a := dashBy(uuid.New())
	if got := a.SplitSpeedBonus(7); got.Move != 7 || got.Action != 0 {
		t.Errorf("pure move = %+v", got)
	}
	a.Skills = []action.Skill{{SkillName: enum.Legerity.String()}}
	if got := a.SplitSpeedBonus(7); got.Move != 3 || got.Action != 3 {
		t.Errorf("combined = %+v, want 3/3", got)
	}
}

// Review Focus 4: o Morto não perde Vida nem rola; quem morre num segundo para ali.
func TestChargeDeadAndDying(t *testing.T) {
	t.Run("a dead character is not charged", func(t *testing.T) {
		f := newChargeFixture(t)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 50, 0), stunnedOf(f.a, 9),
			effectOf(f.a, statuseffect.KindDead, statuseffect.Params{})})
		hp := currentHP(t, f.sheetA)
		p := f.s.SimulateCharge(storyStart.Add(sec(30)), matchsession.ChargeClock, false)
		if !p.Empty() || f.src.rolls != 0 {
			t.Fatalf("plan not empty (rolls %d)", f.src.rolls)
		}
		if mustApply(t, f.s, p) != nil || currentHP(t, f.sheetA) != hp {
			t.Error("the dead lost HP")
		}
	})
	t.Run("dies at the second and stops", func(t *testing.T) {
		f := newChargeFixture(t)
		setHP(t, f.sheetA, minHP(f.sheetA)+2) // morre na 3ª perda de 1
		st := stunnedOf(f.a, 1000)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0), st})
		p := f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false)
		pv := p.Preview()
		if len(pv) != 1 || !pv[0].Dies || !pv[0].DiesAt.Equal(storyStart.Add(sec(3))) || pv[0].HPLost != 3 {
			t.Fatalf("preview = %+v", pv)
		}
		// recupera nos segundos 1 e 2; no 3 morre antes de rolar
		if len(p.Tests()) != 2 {
			t.Errorf("tests = %d, want 2", len(p.Tests()))
		}
		res := mustApply(t, f.s, p)
		if !f.s.IsDead(f.a) || len(res.Deaths) != 1 {
			t.Fatalf("deaths = %+v", res.Deaths)
		}
		cc := chargeOf(t, res, f.a)
		if !cc.Died || !cc.DiedAt.Equal(storyStart.Add(sec(3))) || cc.DeathEffectID == nil || *cc.DeathEffectID != res.Deaths[0].Effect.ID {
			t.Errorf("charge line = %+v", cc)
		}
		if got := currentHP(t, f.sheetA); got != minHP(f.sheetA)-1 {
			t.Errorf("HP = %d, want min-1", got)
		}
		// já morto: o próximo salto não o cobra
		if p := f.s.SimulateCharge(storyStart.Add(sec(20)), matchsession.ChargeClock, false); !p.Empty() {
			t.Error("the dead was charged again")
		}
	})
	t.Run("stopBeforeDeath pauses the second before", func(t *testing.T) {
		for _, withRolls := range []bool{true, false} {
			f := newChargeFixture(t)
			setHP(t, f.sheetA, minHP(f.sheetA)+2)
			es := []statuseffect.Effect{bleedingOf(f.a, 10, 0)}
			if withRolls {
				es = append(es, stunnedOf(f.a, 1000))
			}
			f.s.ReplaceStatusEffects(f.a, es)
			p := f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeRealTime, true)
			if p.StoppedBeforeDeath == nil || !p.StoppedBeforeDeath.Equal(storyStart.Add(sec(2))) || !p.To.Equal(storyStart.Add(sec(2))) {
				t.Fatalf("rolls=%v stopped at %v, to %v", withRolls, p.StoppedBeforeDeath, p.To)
			}
			if d := p.Dying(); len(d) != 1 || d[0] != f.a {
				t.Errorf("rolls=%v: dying = %v, want the bleeder", withRolls, d)
			}
			res := mustApply(t, f.s, p)
			if f.s.IsDead(f.a) || currentHP(t, f.sheetA) != minHP(f.sheetA) {
				t.Errorf("rolls=%v: died or wrong HP %d", withRolls, currentHP(t, f.sheetA))
			}
			if !f.s.Clock().ChargedThrough().Equal(storyStart.Add(sec(2))) || res.StoppedBeforeDeath == nil {
				t.Errorf("rolls=%v: mark %v", withRolls, f.s.Clock().ChargedThrough())
			}
			if withRolls && len(res.Tests) != 2 {
				t.Errorf("tests = %d, want 2", len(res.Tests))
			}
		}
	})
}

// A conta do fim (sem rolagens) dá o mesmo que andar segundo a segundo.
func TestChargeArithmeticMatchesPerSecond(t *testing.T) {
	run := func(forceLoop bool) ([]statustick.Loss, []statuseffect.Effect) {
		f := newChargeFixture(t)
		ids := []statuseffect.Effect{bleedingOf(f.a, 13, 3), effectOf(f.a, statuseffect.KindBurning, statuseffect.Params{Intensity: 7, Reserve: 9})}
		f.s.ReplaceStatusEffects(f.a, ids)
		if forceLoop {
			// B rola o tempo todo: a simulação anda segundo a segundo para todos.
			f.s.ReplaceStatusEffects(f.b, []statuseffect.Effect{stunnedOf(f.b, 1_000_000)})
		}
		res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(57)), matchsession.ChargeClock, false))
		return chargeOf(t, res, f.a).Losses, f.s.StatusEffectsOf(f.a)
	}
	tailLosses, tailEffects := run(false)
	loopLosses, loopEffects := run(true)
	if !reflect.DeepEqual(tailLosses, loopLosses) {
		t.Errorf("losses differ:\n tail %+v\n loop %+v", tailLosses, loopLosses)
	}
	for i := range tailEffects {
		if tailEffects[i].Params.Reserve != loopEffects[i].Params.Reserve {
			t.Errorf("reserve %d: %d vs %d", i, tailEffects[i].Params.Reserve, loopEffects[i].Params.Reserve)
		}
	}
}

// Um salto de 48 h com um Sangrando consciente não anda 172 800 segundos.
func TestChargeLongJumpIsArithmetic(t *testing.T) {
	f := newChargeFixture(t)
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 1, 0)})
	hp, lo := currentHP(t, f.sheetA), minHP(f.sheetA)
	started := time.Now()
	p := f.s.SimulateCharge(storyStart.Add(48*time.Hour), matchsession.ChargeClock, false)
	if el := time.Since(started); el > 200*time.Millisecond {
		t.Errorf("48 h simulation took %v", el)
	}
	// 1 de Vida a cada 10 s: morre quando perde hp - min + 1.
	want := storyStart.Add(sec(10 * (hp - lo + 1)))
	pv := p.Preview()
	if len(pv) != 1 || !pv[0].Dies || !pv[0].DiesAt.Equal(want) || pv[0].HPLost != hp-lo+1 {
		t.Fatalf("preview = %+v, want death at %v", pv, want)
	}
}

func TestChargeRefund(t *testing.T) {
	t.Run("straddling charge is split and HP comes back", func(t *testing.T) {
		f := newChargeFixture(t)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
		hp0 := currentHP(t, f.sheetA)
		res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false))

		to := storyStart.Add(sec(4))
		lines := f.s.RefundPreview(to)
		if len(lines) != 1 || lines[0].HPRefund != 6 || lines[0].HP != hp0-4 || lines[0].Revives {
			t.Fatalf("preview = %+v", lines)
		}
		now := time.Now().UTC()
		rr, err := f.s.Refund(to, now)
		if err != nil {
			t.Fatal(err)
		}
		if currentHP(t, f.sheetA) != hp0-4 || len(rr.Healed) != 1 || rr.Healed[0].Delta != 6 {
			t.Errorf("HP = %d, healed %+v", currentHP(t, f.sheetA), rr.Healed)
		}
		if len(rr.Refunded) != 1 || rr.Refunded[0] != res.Charge.ID || len(rr.Charges) != 1 {
			t.Fatalf("refunded %v, kept %+v", rr.Refunded, rr.Charges)
		}
		kept := rr.Charges[0]
		if kept.ID == res.Charge.ID || !kept.To.Equal(to) || !kept.From.Equal(storyStart) || kept.Characters[0].HPLost() != 4 {
			t.Errorf("kept = %+v", kept)
		}
		// A linha nova fica onde a cobrança aconteceu: o CreatedAt da original, não o do recuo.
		if !kept.CreatedAt.Equal(res.Charge.CreatedAt) || kept.CreatedAt.Equal(now) {
			t.Errorf("kept createdAt = %v, want the original's %v", kept.CreatedAt, res.Charge.CreatedAt)
		}
		if got := f.s.Charges(); len(got) != 1 || got[0].ID != kept.ID {
			t.Errorf("ledger = %+v", got)
		}
		if !f.s.Clock().ChargedThrough().Equal(to) {
			t.Errorf("mark = %v, want %v", f.s.Clock().ChargedThrough(), to)
		}
		// avançar de novo cobra de novo
		again := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false))
		if chargeOf(t, again, f.a).HPLost() != 6 {
			t.Error("charging again after the refund must charge the refunded span")
		}
	})
	t.Run("a kept part with only reserve has no ledger row", func(t *testing.T) {
		f := newChargeFixture(t)
		// A parte (0, 5] acumulou reserva. A primeira perda de Vida veio no segundo 10.
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 1, 0)})
		res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(20)), matchsession.ChargeClock, false))
		rr, err := f.s.Refund(storyStart.Add(sec(5)), time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		if len(rr.Refunded) != 1 || rr.Refunded[0] != res.Charge.ID || len(rr.Charges) != 0 {
			t.Fatalf("refunded %v, kept %+v; want the original refunded and no kept row", rr.Refunded, rr.Charges)
		}
		if got := f.s.Charges(); len(got) != 0 {
			t.Errorf("ledger = %+v, want empty", got)
		}
		f.s.SetClock(clock.Reconstruct(f.s.ClockSnapshot(time.Now())))
		f.s.LoadCharges(nil)
		f.s.Clock().RewindEmpty(storyStart)
		if !f.s.Clock().ChargedThrough().Equal(storyStart.Add(sec(5))) {
			t.Errorf("mark = %v, want the refund point", f.s.Clock().ChargedThrough())
		}
	})
	t.Run("refund removes the Dead a charge put", func(t *testing.T) {
		f := newChargeFixture(t)
		setHP(t, f.sheetA, minHP(f.sheetA)+2)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
		res := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false))
		if got := res.Charge.ActivityEnd(); !got.Equal(storyStart.Add(sec(3))) {
			t.Fatalf("last active second = %v, want death at second 3", got)
		}
		if !f.s.IsDead(f.a) {
			t.Fatal("fixture: A must die at second 3")
		}
		if lines := f.s.RefundPreview(storyStart.Add(sec(3))); len(lines) != 0 {
			t.Errorf("refunding after the death = %+v, want nothing", lines)
		}
		lines := f.s.RefundPreview(storyStart.Add(sec(2)))
		if len(lines) != 1 || !lines[0].Revives || lines[0].HPRefund != 1 {
			t.Fatalf("preview = %+v", lines)
		}
		rr, err := f.s.Refund(storyStart.Add(sec(2)), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if f.s.IsDead(f.a) || len(rr.Revived) != 1 || rr.Revived[0].Effect.Kind != statuseffect.KindDead ||
			rr.Revived[0].Event.Change != statuseffect.ChangeRemoved {
			t.Errorf("revived = %+v", rr.Revived)
		}
		if currentHP(t, f.sheetA) != minHP(f.sheetA) {
			t.Errorf("HP = %d, want min", currentHP(t, f.sheetA))
		}
	})
	t.Run("a Dead put by someone else stays", func(t *testing.T) {
		f := newChargeFixture(t)
		setHP(t, f.sheetA, minHP(f.sheetA)+2)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
		mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false))
		// o mestre tirou o Morto e pôs outro
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{effectOf(f.a, statuseffect.KindDead, statuseffect.Params{})})
		lines := f.s.RefundPreview(storyStart)
		if len(lines) != 1 || lines[0].Revives {
			t.Fatalf("preview = %+v", lines)
		}
	})
}

func TestLoadChargesPrunesUpToTheLimit(t *testing.T) {
	f := newChargeFixture(t)
	old := statustick.Charge{ID: uuid.New(), From: storyStart.Add(-sec(5)), To: storyStart}
	refunded := statustick.Charge{ID: uuid.New(), From: storyStart, To: storyStart.Add(sec(9)), RefundedAt: &storyStart}
	live := statustick.Charge{ID: uuid.New(), From: storyStart, To: storyStart.Add(sec(5))}
	f.s.LoadCharges([]statustick.Charge{old, refunded, live})
	if got := f.s.Charges(); len(got) != 1 || got[0].ID != live.ID {
		t.Errorf("ledger = %+v, want only the live one", got)
	}
	// I-2: um retrato do relógio gravado atrás do livro (o persistClock falhou e o livro foi com
	// outra gravação) não faz o reinício cobrar de novo: a marca sobe até a cobrança viva.
	if got, want := f.s.Clock().ChargedThrough(), storyStart.Add(sec(5)); !got.Equal(want) {
		t.Errorf("ChargedThrough = %v, want %v (the last non-refunded charge)", got, want)
	}
}

func TestStatusVersionBumps(t *testing.T) {
	f := newChargeFixture(t)
	v := f.s.StatusVersion()
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
	if f.s.StatusVersion() == v {
		t.Error("ReplaceStatusEffects must bump the version")
	}
	v = f.s.StatusVersion()
	if _, _, err := f.s.DamageFromSkillTest(f.b, 3, false); err != nil {
		t.Fatal(err)
	}
	if f.s.StatusVersion() == v {
		t.Error("damage must bump the version")
	}
	v = f.s.StatusVersion()
	mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(2)), matchsession.ChargeClock, false))
	if f.s.StatusVersion() == v {
		t.Error("a charge must bump the version")
	}
	v = f.s.StatusVersion()
	if _, err := f.s.Refund(storyStart, time.Now()); err != nil {
		t.Fatal(err)
	}
	if f.s.StatusVersion() == v {
		t.Error("a refund must bump the version")
	}
}

// ---- Fix round 1 ----

// A troca de cena cobra uma vez, como clock, o trecho todo: o segundo do round contado e o salto.
func TestSceneChangeChargesOneClockCharge(t *testing.T) {
	setup := func(t *testing.T) (*chargeFixture, int) {
		f := newChargeFixture(t)
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
		f.raceWithAction(t) // round disputado contado
		if _, err := f.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		return f, currentHP(t, f.sheetA)
	}
	t.Run("round second plus the jump, in one clock charge", func(t *testing.T) {
		f, hp0 := setup(t)
		oldRound := f.s.GetActiveRound().GetID()
		end := storyStart.Add(sec(10))
		sc := matchsession.SceneClose{StoryAt: &end}
		p, err := f.s.SimulateSceneChange(sc)
		if err != nil {
			t.Fatal(err)
		}
		if p == nil || !p.From.Equal(storyStart) || !p.To.Equal(end) || p.Cause != matchsession.ChargeClock || !p.LosesHP() {
			t.Fatalf("plan = %+v", p)
		}
		if currentHP(t, f.sheetA) != hp0 || f.s.GetActiveRound().GetID() != oldRound {
			t.Fatal("the simulation mutated the session")
		}
		_, _, _, res, err := f.s.ChangeSceneWithCharge(enum.Roleplay, "", sc, p)
		if err != nil {
			t.Fatal(err)
		}
		if res == nil || res.Charge.Cause != statustick.CauseClock || res.Charge.RoundID != oldRound {
			t.Fatalf("result = %+v", res)
		}
		if got := currentHP(t, f.sheetA); got != hp0-10 {
			t.Errorf("HP = %d, want %d", got, hp0-10)
		}
		if !f.s.Clock().ChargedThrough().Equal(end) || f.s.GetActiveRound().GetID() == oldRound {
			t.Errorf("mark %v, round changed %v", f.s.Clock().ChargedThrough(), f.s.GetActiveRound().GetID() != oldRound)
		}
	})
	t.Run("without storyAt it charges the round second", func(t *testing.T) {
		f, hp0 := setup(t)
		p, err := f.s.SimulateSceneChange(matchsession.SceneClose{})
		if err != nil || p == nil || !p.To.Equal(storyStart.Add(sec(1))) {
			t.Fatalf("plan = %+v, %v", p, err)
		}
		if _, _, _, _, err := f.s.ChangeSceneWithCharge(enum.Roleplay, "", matchsession.SceneClose{}, p); err != nil {
			t.Fatal(err)
		}
		if currentHP(t, f.sheetA) != hp0-1 {
			t.Errorf("HP = %d, want %d", currentHP(t, f.sheetA), hp0-1)
		}
	})
	t.Run("a stale plan refuses and leaves the scene", func(t *testing.T) {
		f, hp0 := setup(t)
		end := storyStart.Add(sec(10))
		sc := matchsession.SceneClose{StoryAt: &end}
		p, _ := f.s.SimulateSceneChange(sc)
		f.s.ReplaceStatusEffects(f.b, []statuseffect.Effect{stunnedOf(f.b, 3)})
		scene := f.s.GetActiveScene()
		if _, _, _, _, err := f.s.ChangeSceneWithCharge(enum.Roleplay, "", sc, p); !errors.Is(err, matchsession.ErrChargePlanStale) {
			t.Fatalf("err = %v, want stale", err)
		}
		if f.s.GetActiveScene() != scene || currentHP(t, f.sheetA) != hp0 || !f.s.Clock().ChargedThrough().Equal(storyStart) {
			t.Error("a refused scene change mutated the session")
		}
	})
	t.Run("a plan for another destination is stale", func(t *testing.T) {
		f, _ := setup(t)
		end, other := storyStart.Add(sec(10)), storyStart.Add(sec(20))
		p, _ := f.s.SimulateSceneChange(matchsession.SceneClose{StoryAt: &end})
		if _, _, _, _, err := f.s.ChangeSceneWithCharge(enum.Roleplay, "", matchsession.SceneClose{StoryAt: &other}, p); !errors.Is(err, matchsession.ErrChargePlanStale) {
			t.Fatalf("err = %v, want stale", err)
		}
	})
	t.Run("nil plan when one was due is stale", func(t *testing.T) {
		f, _ := setup(t)
		if _, _, _, _, err := f.s.ChangeSceneWithCharge(enum.Roleplay, "", matchsession.SceneClose{}, nil); !errors.Is(err, matchsession.ErrChargePlanStale) {
			t.Fatalf("err = %v, want stale", err)
		}
	})
}

// Um teste com total <= 0 nunca anda: rola uma vez por cobrança e depois é pulado, e a conta do fim
// entra.
func TestChargeStalledRollRollsOnce(t *testing.T) {
	f := newChargeFixture(t)
	blind := effectOf(f.a, statuseffect.KindSense, statuseffect.Params{
		Level: statuseffect.SenseNullified, Exit: statuseffect.ExitRecovery, Points: 5,
		RecoveryTest: statuseffect.TestRef{Skill: enum.Vision},
	})
	blind.Sense = statuseffect.SenseVision
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{blind, bleedingOf(f.a, 1, 0)})
	started := time.Now()
	p := f.s.SimulateCharge(storyStart.Add(48*time.Hour), matchsession.ChargeClock, false)
	if el := time.Since(started); el > 200*time.Millisecond {
		t.Errorf("simulation took %v", el)
	}
	tests := p.Tests()
	if len(tests) != 1 {
		t.Fatalf("tests = %d, want 1", len(tests))
	}
	if tests[0].Outcome.Total > 0 {
		t.Fatalf("fixture: the annulled Vision must total <= 0, got %d", tests[0].Outcome.Total)
	}
}

// O segundo que mata é detectado antes de qualquer dado cair nele: nada é descartado.
func TestChargeStopBeforeDeathDiscardsNoDice(t *testing.T) {
	f := newChargeFixture(t)
	setHP(t, f.sheetA, minHP(f.sheetA)+2) // A morre no segundo 3
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
	f.s.ReplaceStatusEffects(f.b, []statuseffect.Effect{stunnedOf(f.b, 1000)})
	p := f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeRealTime, true)
	if p.StoppedBeforeDeath == nil || !p.StoppedBeforeDeath.Equal(storyStart.Add(sec(2))) {
		t.Fatalf("stopped at %v", p.StoppedBeforeDeath)
	}
	// B rolou nos segundos 1 e 2; nenhum dado do segundo 3.
	perTest := f.src.rolls / len(p.Tests())
	if len(p.Tests()) != 2 || f.src.rolls != 2*perTest {
		t.Errorf("tests %d, rolls %d", len(p.Tests()), f.src.rolls)
	}
}

func TestRefundNothingIsNoOp(t *testing.T) {
	f := newChargeFixture(t)
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{stunnedOf(f.a, 1000)})
	mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(sec(10)), matchsession.ChargeClock, false))
	// a única cobrança vai até 10; recuar para 10 não tem nada a devolver
	v := f.s.StatusVersion()
	rr, err := f.s.Refund(storyStart.Add(sec(10)), time.Now())
	if err != nil || rr != nil {
		t.Fatalf("refund = %+v, %v", rr, err)
	}
	if f.s.StatusVersion() != v || !f.s.Clock().ChargedThrough().Equal(storyStart.Add(sec(10))) {
		t.Error("a refund with nothing to refund must not move the mark nor the version")
	}
}

// ---- Fix round 2 ----

// Só a falha automática trava: um total <= 0 por falha crítica (ou penalidade) não desconta
// naquele segundo e rola de novo no seguinte.
func TestChargeCriticalFailureDoesNotStall(t *testing.T) {
	f := newChargeFixture(t)
	src := &scriptedFaces{faces: []int{1, 1, 9}} // 9: sem crítico depois
	f.s.SetRollSource(src)
	v, err := f.sheetA.GetValueForTestOfSkill(enum.Heal)
	if err != nil {
		t.Fatal(err)
	}
	bl := bleedingOf(f.a, 40, 0)
	weak := statuseffect.Effect{ID: uuid.New(), CharacterID: f.a, Kind: statuseffect.KindWeakened,
		Aptitude: statuseffect.AptitudeOfSkill(enum.Heal), Params: statuseffect.Params{Penalty: v + 2}}
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bl,
		effectOf(f.a, statuseffect.KindUnconscious, statuseffect.Params{}), weak})
	p := f.s.SimulateCharge(storyStart.Add(sec(3)), matchsession.ChargeClock, false)
	tests := p.Tests()
	if len(tests) != 3 {
		t.Fatalf("tests = %d, want one Heal per second", len(tests))
	}
	first := tests[0].Outcome
	if !first.IsCriticalFailure || first.AutoFailed || first.Total > 0 {
		t.Fatalf("fixture: first Heal = %+v, want a critical failure with total <= 0", first)
	}
	later := tests[1].Outcome.Total + tests[2].Outcome.Total
	if later <= 0 {
		t.Fatalf("fixture: later Heals total %d", later)
	}
	mustApply(t, f.s, p)
	if e, _ := effectByID(f.s, f.a, bl.ID); e.Params.Intensity != 40-later {
		t.Errorf("intensity = %d, want %d", e.Params.Intensity, 40-later)
	}
}

// A troca de cena lê "drained" antes da cobrança: a fila que a morte da cobrança esvazia não
// faz o round fechar como drained.
func TestSceneChangeReadsDrainedBeforeTheCharge(t *testing.T) {
	f := newChargeFixture(t)
	f.raceWithAction(t)
	if _, err := f.s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
	// A morre na cobrança e tem a única ação da fila.
	if err := f.s.EnqueueAction(f.playerA, makeActionWithSpeed(f.a, 5)); err != nil {
		t.Fatal(err)
	}
	setHP(t, f.sheetA, minHP(f.sheetA))
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 50, 0)})
	if len(f.s.PendingActions()) == 0 {
		t.Fatal("fixture: the queue must hold A's action")
	}
	p, err := f.s.SimulateSceneChange(matchsession.SceneClose{})
	if err != nil {
		t.Fatal(err)
	}
	_, old, _, res, err := f.s.ChangeSceneWithCharge(enum.Roleplay, "", matchsession.SceneClose{}, p)
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || len(res.DeathDrops) == 0 {
		t.Fatalf("fixture: the charge must kill A and drop the action: %+v", res)
	}
	if old.IsDrained() {
		t.Error("the round must not read as drained: the queue held an action before the charge")
	}
}

// A troca de mapa cobra como a troca de cena (fase 3 dos testes, PR 2): o plano vem antes da
// cobrança (drained lido antes da morte que esvazia a fila), a marca que a cobrança sobe vai no
// retrato do plano e sobrevive ao ApplyMapChange, e uma prévia feita antes de uma troca fica velha.
func TestMapChangeWithCharge(t *testing.T) {
	roleplay := enum.Roleplay
	end := storyStart.Add(sec(10))
	setup := func(t *testing.T) (*chargeFixture, int) {
		t.Helper()
		f := newChargeFixture(t)
		// A morre na cobrança e tem a única ação da fila (round livre: a troca de mapa recusa a cena
		// e o horário no disputado).
		if err := f.s.EnqueueAction(f.playerA, makeActionWithSpeed(f.a, 5)); err != nil {
			t.Fatal(err)
		}
		setHP(t, f.sheetA, minHP(f.sheetA))
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 50, 0)})
		return f, currentHP(t, f.sheetA)
	}
	t.Run("plan before the charge, mark carried into the plan", func(t *testing.T) {
		f, hp0 := setup(t)
		change := matchsession.MapChange{Category: &roleplay, SceneClose: matchsession.SceneClose{StoryAt: &end}}
		real := time.Now()
		plan, err := f.s.SimulateMapChange(change, real)
		if err != nil {
			t.Fatal(err)
		}
		if plan == nil || !plan.To.Equal(end) || plan.Cause != matchsession.ChargeClock || !plan.LosesHP() {
			t.Fatalf("plan = %+v", plan)
		}
		if currentHP(t, f.sheetA) != hp0 || len(f.s.PendingActions()) != 1 || !f.s.Clock().ChargedThrough().Equal(storyStart) {
			t.Fatal("the simulation mutated the session")
		}
		oldRound := f.s.GetActiveRound().GetID()
		p, res, err := f.s.PlanMapChangeWithCharge(change, plan, real)
		if err != nil {
			t.Fatal(err)
		}
		if res == nil || len(res.DeathDrops) == 0 || res.Charge.RoundID != oldRound {
			t.Fatalf("fixture: the charge must kill A, drop the action and sit on the old round: %+v", res)
		}
		if p.OldRound == nil || p.OldRound.GetID() != oldRound || p.OldRound.IsDrained() {
			t.Fatal("the old round must not read as drained: the queue held an action before the charge")
		}
		if p.Clock.ChargedThrough == nil || !p.Clock.ChargedThrough.Equal(end) {
			t.Fatalf("plan mark = %v, want %v", p.Clock.ChargedThrough, end)
		}
		f.s.ApplyMapChange(p)
		if !f.s.Clock().ChargedThrough().Equal(end) || !f.s.Clock().Now(real).Equal(end) {
			t.Fatalf("after apply: mark %v, clock %v", f.s.Clock().ChargedThrough(), f.s.Clock().Now(real))
		}
	})
	t.Run("a preview made before a map change is stale", func(t *testing.T) {
		f, hp0 := setup(t)
		change := matchsession.MapChange{SceneClose: matchsession.SceneClose{StoryAt: &end}}
		real := time.Now()
		plan, err := f.s.SimulateMapChange(change, real)
		if err != nil || plan == nil {
			t.Fatalf("plan = %+v, %v", plan, err)
		}
		// Uma troca só de mapa (sem cena, sem horário) no meio: nada a cobrar, mas a prévia envelhece.
		keep, err := f.s.PlanMapChange(matchsession.MapChange{}, real)
		if err != nil {
			t.Fatal(err)
		}
		f.s.ApplyMapChange(keep)
		if _, _, err := f.s.PlanMapChangeWithCharge(change, plan, real); !errors.Is(err, matchsession.ErrChargePlanStale) {
			t.Fatalf("err = %v, want stale", err)
		}
		if currentHP(t, f.sheetA) != hp0 || !f.s.Clock().ChargedThrough().Equal(storyStart) || !f.s.Clock().Now(real).Equal(storyStart) {
			t.Error("a refused map change mutated the session")
		}
	})
	t.Run("nil plan when one was due is stale", func(t *testing.T) {
		f, _ := setup(t)
		change := matchsession.MapChange{SceneClose: matchsession.SceneClose{StoryAt: &end}}
		if _, _, err := f.s.PlanMapChangeWithCharge(change, nil, time.Now()); !errors.Is(err, matchsession.ErrChargePlanStale) {
			t.Fatalf("err = %v, want stale", err)
		}
	})
	t.Run("an unset clock charges nothing", func(t *testing.T) {
		f, hp0 := setup(t)
		f.s.SetClock(clock.NewUnset())
		plan, err := f.s.SimulateMapChange(matchsession.MapChange{}, time.Now())
		if err != nil || plan != nil {
			t.Fatalf("plan = %+v, %v; want nothing to charge", plan, err)
		}
		if _, _, err := f.s.PlanMapChangeWithCharge(matchsession.MapChange{}, nil, time.Now()); err != nil {
			t.Fatal(err)
		}
		if currentHP(t, f.sheetA) != hp0 {
			t.Error("an unset clock charged")
		}
	})
}

func TestRewindEmptyChargeTailAfterReload(t *testing.T) {
	for _, path := range []string{"clock", "map", "scene"} {
		t.Run(path, func(t *testing.T) {
			f := newChargeFixture(t)
			f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{stunnedOf(f.a, 1)})
			end := storyStart.Add(sec(60))
			sc := matchsession.SceneClose{StoryAt: &end}
			now := time.Now()
			plan := f.s.SimulateCharge(end, matchsession.ChargeClock, false)
			switch path {
			case "map":
				p, _, err := f.s.PlanMapChangeWithCharge(matchsession.MapChange{SceneClose: sc}, plan, now)
				if err != nil {
					t.Fatal(err)
				}
				f.s.ApplyMapChange(p)
			case "scene":
				if _, _, _, _, err := f.s.ChangeSceneWithCharge(enum.Roleplay, "", sc, plan); err != nil {
					t.Fatal(err)
				}
			default:
				mustApply(t, f.s, plan)
			}
			if len(plan.Tests()) != 1 {
				t.Fatalf("recovery tests = %d, want 1", len(plan.Tests()))
			}
			ledger := f.s.Charges()
			// A troca de cena sobe o limite ao destino. Conferimos seu retrato sem mover o relógio da mesa.
			reload := func() {
				f.s.SetClock(clock.Reconstruct(f.s.ClockSnapshot(now)))
				f.s.LoadCharges(ledger)
			}
			reload()
			to := storyStart.Add(sec(1))
			if path == "scene" {
				snap := f.s.ClockSnapshot(now)
				if snap.EmptySince == nil || !snap.EmptySince.Equal(to) {
					t.Fatalf("scene empty since = %v, want %v", snap.EmptySince, to)
				}
				f.s.Clock().RewindEmpty(to)
				if got := f.s.Clock().ChargedThrough(); !got.Equal(end) {
					t.Fatalf("rewound across scene limit: %v", got)
				}
				return
			}
			f.s.Clock().RewindEmpty(to)
			reload()
			if got := f.s.Clock().ChargedThrough(); !got.Equal(to) {
				t.Fatalf("mark = %v after reload, want %v", got, to)
			}
			f.s.Clock().RewindEmpty(storyStart)
			if got := f.s.Clock().ChargedThrough(); !got.Equal(to) {
				t.Errorf("rewound across the paid recovery: %v", got)
			}
		})
	}
}

func TestRewindKeepsNonHPChargesAfterMissingLedger(t *testing.T) {
	for _, kind := range []string{"reserve", "recovery", "cold"} {
		t.Run(kind, func(t *testing.T) {
			f := newChargeFixture(t)
			e := bleedingOf(f.a, 1, 0)
			switch kind {
			case "recovery":
				e = stunnedOf(f.a, 1000)
			case "cold":
				e = effectOf(f.a, statuseffect.KindFreezing, statuseffect.Params{Intensity: 1, Cold: statuseffect.ColdState{Mode: "cold"}})
			}
			f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{e})
			end := storyStart.Add(sec(2))
			res := mustApply(t, f.s, f.s.SimulateCharge(end, matchsession.ChargeClock, false))
			if res == nil || len(res.Damaged) > 0 {
				t.Fatal("expected a non-HP charge")
			}
			f.s.SetClock(clock.Reconstruct(f.s.ClockSnapshot(time.Now())))
			f.s.LoadCharges(nil)
			f.s.Clock().RewindEmpty(storyStart)
			if got := f.s.Clock().ChargedThrough(); !got.Equal(end) {
				t.Fatalf("mark = %v, want %v", got, end)
			}
		})
	}
}

func TestRefundPreservesEarlierChargeWithEmptyTail(t *testing.T) {
	f := newChargeFixture(t)
	f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{stunnedOf(f.a, 1)})
	earlier := mustApply(t, f.s, f.s.SimulateCharge(storyStart.Add(time.Minute), matchsession.ChargeClock, false))
	to := storyStart.Add(sec(2))
	f.s.Clock().RewindEmpty(to)
	f.s.ReplaceStatusEffects(f.b, []statuseffect.Effect{bleedingOf(f.b, 10, 0)})
	later := mustApply(t, f.s, f.s.SimulateCharge(to.Add(time.Second), matchsession.ChargeRound, false))
	res, err := f.s.Refund(to, time.Now())
	if err != nil || res == nil || len(res.Refunded) != 1 || res.Refunded[0] != later.Charge.ID {
		t.Fatalf("refund = %+v, %v", res, err)
	}
	if kept := f.s.Charges(); len(kept) != 1 || kept[0].ID != earlier.Charge.ID {
		t.Fatalf("kept charges = %+v, want original recovery", kept)
	}
}

func TestFullRefundRestoresPreviousEmptyTime(t *testing.T) {
	for _, path := range []string{"successive refunds", "one refund"} {
		t.Run(path, func(t *testing.T) {
			f := newChargeFixture(t)
			at := func(n int) time.Time { return storyStart.Add(sec(n)) }
			advance := func(n int) { mustApply(t, f.s, f.s.SimulateCharge(at(n), matchsession.ChargeClock, false)) }
			reload := func() {
				ledger := f.s.Charges()
				f.s.SetClock(clock.Reconstruct(f.s.ClockSnapshot(time.Now())))
				f.s.LoadCharges(ledger)
			}
			rewind := func(n int) {
				if _, err := f.s.Refund(at(n), time.Now()); err != nil {
					t.Fatal(err)
				}
				reload()
			}
			advance(60)
			f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
			advance(61)
			f.s.ReplaceStatusEffects(f.a, nil)
			advance(90)
			f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
			advance(91)
			reload()
			if path == "successive refunds" {
				rewind(90)
				f.s.Clock().RewindEmpty(at(61))
				if got := f.s.Clock().ChargedThrough(); !got.Equal(at(61)) {
					t.Errorf("intermediate mark = %v, want %v", got, at(61))
				}
			}
			rewind(60)
			f.s.Clock().RewindEmpty(at(0))
			if got := f.s.Clock().ChargedThrough(); !got.Equal(at(0)) {
				t.Errorf("final mark = %v, want %v", got, at(0))
			}
		})
	}
}

func TestRefundedPrefixKeepsOnlyKnownPreviousEmptyTime(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		f := newChargeFixture(t)
		start := storyStart.Add(time.Minute)
		mustApply(t, f.s, f.s.SimulateCharge(start, matchsession.ChargeClock, false))
		f.s.ReplaceStatusEffects(f.a, []statuseffect.Effect{bleedingOf(f.a, 10, 0)})
		mustApply(t, f.s, f.s.SimulateCharge(start.Add(sec(10)), matchsession.ChargeClock, false))
		ledger := f.s.Charges()
		if legacy {
			ledger[0].PreviousEmptySince = nil
		}
		f.s.SetClock(clock.Reconstruct(f.s.ClockSnapshot(time.Now())))
		f.s.LoadCharges(ledger)
		half := start.Add(sec(5))
		if _, err := f.s.Refund(half, time.Now()); err != nil {
			t.Fatal(err)
		}
		f.s.Clock().RewindEmpty(start)
		if got := f.s.Clock().ChargedThrough(); !got.Equal(half) {
			t.Fatalf("partial refund, legacy %v: mark = %v, want %v", legacy, got, half)
		}
		if _, err := f.s.Refund(start, time.Now()); err != nil {
			t.Fatal(err)
		}
		f.s.Clock().RewindEmpty(storyStart)
		want := storyStart
		if legacy {
			want = start
		}
		if got := f.s.Clock().ChargedThrough(); !got.Equal(want) {
			t.Errorf("full refund, legacy %v: mark = %v, want %v", legacy, got, want)
		}
	}
}
