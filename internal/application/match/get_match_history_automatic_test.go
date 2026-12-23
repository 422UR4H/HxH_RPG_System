package match_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	matchEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

type fakeStatusTickLister struct{ charges []statustick.Charge }

func (f *fakeStatusTickLister) ListForMatch(_ context.Context, _ uuid.UUID) ([]statustick.Charge, error) {
	return f.charges, nil
}

type fakeAutomaticTestLister struct{ checks []skilltest.Check }

func (f *fakeAutomaticTestLister) ListAutomaticForMatch(_ context.Context, _ uuid.UUID) ([]skilltest.Check, error) {
	return f.checks, nil
}

// automaticFixture é uma partida pública com dois PJs (A e B), um forasteiro e um NPC, um round
// com um turno cujo golpe é a ação turnActionID.
type automaticFixture struct {
	master, match, ownerA, ownerB, outsider uuid.UUID
	pcA, pcB, npc                           uuid.UUID
	scene, round, turn, turnAction          uuid.UUID
	base                                    time.Time
}

func newAutomaticFixture() automaticFixture {
	return automaticFixture{
		master: uuid.New(), match: uuid.New(), ownerA: uuid.New(), ownerB: uuid.New(), outsider: uuid.New(),
		pcA: uuid.New(), pcB: uuid.New(), npc: uuid.New(),
		scene: uuid.New(), round: uuid.New(), turn: uuid.New(), turnAction: uuid.New(),
		base: time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC),
	}
}

func (f automaticFixture) at(sec int) time.Time { return f.base.Add(time.Duration(sec) * time.Second) }

// check é um teste automático rolado no segundo sec, com os leitores dados (granted no mesmo
// instante, salvo late).
func (f automaticFixture) check(pc uuid.UUID, origin skilltest.Origin, cause skilltest.Cause, cd, total, sec int, viewers ...uuid.UUID) skilltest.Check {
	resolved := f.at(sec)
	c := skilltest.Check{
		ID: uuid.New(), CharacterID: pc, Origin: origin, Cause: cause,
		Subject:  skilltest.Subject{Skill: enum.Tenacity},
		Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
		Difficulty: skilltest.Difficulty{Value: cd}, NoDifficulty: cd == 0,
		Outcome:    &service.RollOutcome{Total: total, Dice: []int{3, 5}, Rolled: []int{3, 5}, DiceTotal: 8},
		ResolvedAt: &resolved,
	}
	for _, v := range viewers {
		c.Viewers = append(c.Viewers, skilltest.Viewer{PlayerID: v, GrantedAt: resolved})
	}
	return c
}

func (f automaticFixture) uc(ticks []statustick.Charge, checks []skilltest.Check) *match.GetMatchHistoryUC {
	return f.ucWithEvents(nil, ticks, checks)
}

func (f automaticFixture) ucWithEvents(events match.IEventLister, ticks []statustick.Charge, checks []skilltest.Check) *match.GetMatchHistoryUC {
	return match.NewGetMatchHistoryUC(
		&testutil.MockMatchRepo{
			GetMatchFn: func(_ context.Context, _ uuid.UUID) (*matchEntity.Match, error) {
				return &matchEntity.Match{UUID: f.match, MasterUUID: f.master, IsPublic: true}, nil
			},
			ListParticipantsByMatchUUIDFn: func(_ context.Context, _ uuid.UUID) ([]*matchEntity.Participant, error) {
				return []*matchEntity.Participant{
					{Sheet: csEntity.Summary{UUID: f.pcA, NickName: "A", PlayerUUID: &f.ownerA}},
					{Sheet: csEntity.Summary{UUID: f.pcB, NickName: "B", PlayerUUID: &f.ownerB}},
					{Sheet: csEntity.Summary{UUID: f.npc, NickName: "NPC"}},
				}, nil
			},
		},
		&mockHistoryRoundRepo{fn: func(_ context.Context, _ uuid.UUID) ([]match.HistoryScene, error) {
			return []match.HistoryScene{{
				UUID: f.scene, Category: "battle",
				Rounds: []match.HistoryRound{{
					UUID: f.round, Mode: "Race",
					Turns: []match.HistoryTurn{{
						UUID: f.turn, CreatedAt: f.at(1), FinishedAt: f.at(100),
						Action: *action.NewAction(f.npc, nil, uuid.Nil, nil, action.ActionSpeed{},
							nil, nil, nil, nil, nil, nil, nil, action.WithReconstructedID(f.turnAction)),
						Reactions: []action.Action{},
					}},
				}},
			}}, nil
		}},
		&mockParticipationChecker{}, events, nil, nil,
	).WithStatusTicks(&fakeStatusTickLister{ticks}).WithAutomaticTests(&fakeAutomaticTestLister{checks})
}

func (f automaticFixture) get(t *testing.T, uc *match.GetMatchHistoryUC, reader uuid.UUID) match.HistoryRound {
	t.Helper()
	res, err := uc.Get(context.Background(), f.match, reader)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return res.Scenes[0].Rounds[0]
}

func roundTicks(t *testing.T, ro match.HistoryRound) []match.HistoryStatusTick {
	t.Helper()
	var out []match.HistoryStatusTick
	for _, ev := range ro.Events {
		if ev.Kind != match.HistoryEventStatusTick {
			continue
		}
		if ev.StatusTick == nil {
			t.Fatal("statusTick event without its payload")
		}
		if !ev.At.Equal(ev.StatusTick.CreatedAt) {
			t.Fatalf("event At = %v, want the tick createdAt", ev.At)
		}
		out = append(out, *ev.StatusTick)
	}
	return out
}

func TestGetMatchHistoryStatusTicks(t *testing.T) {
	f := newAutomaticFixture()
	tickID := uuid.New()
	refunded := f.at(30)
	charge := statustick.Charge{
		ID: tickID, MatchID: f.match, SceneID: f.scene, RoundID: f.round, Cause: statustick.CauseClock,
		From: time.Date(2000, 1, 1, 8, 30, 0, 0, time.UTC), To: time.Date(2000, 1, 1, 8, 40, 0, 0, time.UTC),
		Characters: []statustick.CharacterCharge{
			{CharacterID: f.pcA, Losses: []statustick.Loss{{HP: 2}, {HP: 4}}},
			{CharacterID: f.npc, Losses: []statustick.Loss{{HP: 9}}, Died: true},
			// Só a reserva mudou: nada a mostrar.
			{CharacterID: f.pcB},
		},
		RefundedAt: &refunded, CreatedAt: f.at(20),
	}
	tickOrigin := skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: tickID}
	// A recuperação de B: lida pelo dono B e pelo A (o status era público).
	recB := f.check(f.pcB, tickOrigin, skilltest.CauseClock, 0, 12, 20, f.ownerB, f.ownerA)
	// A Cura do NPC: status só do mestre, ninguém lê.
	healNPC := f.check(f.npc, tickOrigin, skilltest.CauseClock, 0, 7, 20)
	uc := f.uc([]statustick.Charge{charge}, []skilltest.Check{recB, healNPC})

	t.Run("master gets every character that lost HP and every test, refund included", func(t *testing.T) {
		got := roundTicks(t, f.get(t, uc, f.master))
		if len(got) != 1 {
			t.Fatalf("ticks = %d, want 1", len(got))
		}
		tk := got[0]
		if tk.ID != tickID || tk.Cause != statustick.CauseClock || !tk.From.Equal(charge.From) || !tk.To.Equal(charge.To) {
			t.Fatalf("tick header = %+v", tk)
		}
		if tk.RefundedAt == nil || !tk.RefundedAt.Equal(refunded) {
			t.Fatalf("refundedAt = %v, want %v", tk.RefundedAt, refunded)
		}
		want := []match.HistoryTickCharacter{{CharacterID: f.pcA, HPLost: 6}, {CharacterID: f.npc, HPLost: 9, Died: true}}
		if len(tk.Characters) != len(want) || tk.Characters[0] != want[0] || tk.Characters[1] != want[1] {
			t.Fatalf("characters = %+v, want %+v", tk.Characters, want)
		}
		if len(tk.Tests) != 2 || !tk.Tests[0].Master || tk.Tests[0].Check.ID != recB.ID || tk.Tests[1].Check.ID != healNPC.ID {
			t.Fatalf("tests = %+v", tk.Tests)
		}
	})

	t.Run("owner gets only their own character and the tests they read", func(t *testing.T) {
		got := roundTicks(t, f.get(t, uc, f.ownerA))
		if len(got) != 1 {
			t.Fatalf("ticks = %d, want 1", len(got))
		}
		tk := got[0]
		if len(tk.Characters) != 1 || tk.Characters[0].CharacterID != f.pcA || tk.Characters[0].HPLost != 6 {
			t.Fatalf("characters = %+v, want only pcA", tk.Characters)
		}
		if len(tk.Tests) != 1 || tk.Tests[0].Master || tk.Tests[0].View.ID != recB.ID {
			t.Fatalf("tests = %+v, want only B's recovery cut by ViewFor", tk.Tests)
		}
		if tk.Tests[0].View.Total == nil || *tk.Tests[0].View.Total != 12 {
			t.Fatalf("view total = %v, want 12 (afterRoll)", tk.Tests[0].View.Total)
		}
		if tk.RefundedAt == nil {
			t.Fatal("refundedAt goes to whoever gets the event")
		}
	})

	t.Run("a player who only reads a test gets the event with no characters", func(t *testing.T) {
		got := roundTicks(t, f.get(t, uc, f.ownerB))
		if len(got) != 1 || len(got[0].Characters) != 0 || got[0].Characters == nil || len(got[0].Tests) != 1 {
			t.Fatalf("owner B tick = %+v", got)
		}
	})

	t.Run("a player with nothing in the tick gets no event", func(t *testing.T) {
		if got := roundTicks(t, f.get(t, uc, f.outsider)); len(got) != 0 {
			t.Fatalf("outsider ticks = %+v, want none", got)
		}
	})

	t.Run("a reader granted after the test was rolled does not read it", func(t *testing.T) {
		late := f.check(f.pcB, tickOrigin, skilltest.CauseClock, 0, 12, 20)
		late.Viewers = []skilltest.Viewer{{PlayerID: f.outsider, GrantedAt: f.at(21)}}
		got := roundTicks(t, f.get(t, f.uc([]statustick.Charge{charge}, []skilltest.Check{late}), f.outsider))
		if len(got) != 0 {
			t.Fatalf("late reader ticks = %+v, want none", got)
		}
	})

	t.Run("an empty row reaches no reader, the master included", func(t *testing.T) {
		empty := charge
		empty.ID, empty.Characters = uuid.New(), []statustick.CharacterCharge{{CharacterID: f.pcA}}
		testsOnly := charge
		testsOnly.ID, testsOnly.Characters, testsOnly.RefundedAt = uuid.New(), nil, nil
		onlyTest := f.check(f.npc, skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: testsOnly.ID},
			skilltest.CauseClock, 0, 7, 20)
		got := roundTicks(t, f.get(t, f.uc([]statustick.Charge{empty, testsOnly}, []skilltest.Check{onlyTest}), f.master))
		if len(got) != 1 || got[0].ID != testsOnly.ID {
			t.Fatalf("master ticks = %+v, want only the tick with a test", got)
		}
	})

	t.Run("a tick whose round is not in the tree is dropped", func(t *testing.T) {
		lost := charge
		lost.ID, lost.RoundID = uuid.New(), uuid.New()
		if got := roundTicks(t, f.get(t, f.uc([]statustick.Charge{lost}, nil), f.master)); len(got) != 0 {
			t.Fatalf("ticks = %+v, want none", got)
		}
	})
}

func TestGetMatchHistoryTickStatusEventsGoToTheRound(t *testing.T) {
	f := newAutomaticFixture()
	tickID := uuid.New()
	everyone := statuseffect.Audience{Everyone: true}
	turn := f.turn
	// Carimbado com o turno aberto (um comando de relógio com turno aberto), mas é da cobrança.
	ev := statuseffect.EventRecord{
		Event: statuseffect.Event{
			ID: uuid.New(), Change: statuseffect.ChangeEdited, MatchID: f.match, SceneID: f.scene, RoundID: f.round,
			TurnID: &turn, TickID: &tickID, Listing: everyone,
			Views: map[uuid.UUID]masteraction.View{f.ownerA: masteraction.ViewFull}, HappenedAt: f.at(20),
		},
		Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: f.pcB, Kind: statuseffect.KindStunned,
			Params: statuseffect.Params{Points: 3}, Audience: &everyone, AppliedAt: f.at(5)},
	}
	uc := f.uc(nil, nil).WithStatusEffectEvents(&fakeStatusEventLister{
		recs: []statuseffect.EventRecord{ev}, latest: map[uuid.UUID]statuseffect.Audience{ev.Effect.ID: everyone},
	})
	for _, reader := range []uuid.UUID{f.master, f.ownerA} {
		ro := f.get(t, uc, reader)
		if n := len(ro.Turns[0].StatusEffects); n != 0 {
			t.Fatalf("reader %s: turn status effects = %d, want 0", reader, n)
		}
		var got []match.HistoryStatusEffect
		for _, e := range ro.Events {
			if e.Kind == match.HistoryEventStatusEffect {
				got = append(got, *e.StatusEffect)
			}
		}
		if len(got) != 1 || got[0].TickID == nil || *got[0].TickID != tickID {
			t.Fatalf("reader %s: round status events = %+v, want one with tickId", reader, got)
		}
	}
}

func TestGetMatchHistoryHitStun(t *testing.T) {
	f := newAutomaticFixture()
	hit := skilltest.Origin{Kind: skilltest.OriginAutomatic, ActionID: f.turnAction}
	// A falhou: 12 contra 20 → Atordoado 8, lido pelo dono A. B passou: 25 contra 10, lido por B.
	stunA := f.check(f.pcA, hit, skilltest.CauseHit, 20, 12, 100, f.ownerA)
	stunB := f.check(f.pcB, hit, skilltest.CauseHit, 10, 25, 100, f.ownerB)
	uc := f.uc(nil, []skilltest.Check{stunA, stunB})

	t.Run("master gets every hit test and every stun with the roll", func(t *testing.T) {
		tu := f.get(t, uc, f.master).Turns[0]
		if len(tu.AutomaticTests) != 2 || !tu.AutomaticTests[0].Master {
			t.Fatalf("automatic tests = %+v", tu.AutomaticTests)
		}
		sa, ok := tu.Stuns[f.pcA]
		if !ok || !sa.Master || !sa.Outcome.Failed || sa.Outcome.Points != 8 || sa.Outcome.FinalDamage != 20 {
			t.Fatalf("stun A = %+v", sa)
		}
		sb := tu.Stuns[f.pcB]
		if sb.Outcome.Failed || sb.Outcome.Points != 0 {
			t.Fatalf("stun B = %+v", sb)
		}
	})

	t.Run("a player gets only the hit tests and stuns they read", func(t *testing.T) {
		tu := f.get(t, uc, f.ownerA).Turns[0]
		if len(tu.AutomaticTests) != 1 || tu.AutomaticTests[0].Master || tu.AutomaticTests[0].View.ID != stunA.ID {
			t.Fatalf("automatic tests = %+v", tu.AutomaticTests)
		}
		if len(tu.Stuns) != 1 || tu.Stuns[f.pcA].Master || tu.Stuns[f.pcA].Outcome.Points != 8 {
			t.Fatalf("stuns = %+v", tu.Stuns)
		}
	})

	t.Run("a player who reads none gets an empty list and no stun", func(t *testing.T) {
		tu := f.get(t, uc, f.outsider).Turns[0]
		if tu.AutomaticTests == nil || len(tu.AutomaticTests) != 0 || tu.Stuns != nil {
			t.Fatalf("outsider turn = %+v / %+v", tu.AutomaticTests, tu.Stuns)
		}
	})
}

func TestGetMatchHistoryBatchAutomaticTests(t *testing.T) {
	f := newAutomaticFixture()
	batchID := uuid.New()
	concluded := f.at(15)
	// O teste do lote é secreto para A: o dono não o lê; o atordoamento da falha é público.
	b := skilltest.Batch{
		ID: batchID, MatchID: f.match, MasterID: f.master, SceneID: f.scene, RoundID: f.round,
		Display: skilltest.DisplaySecret, CreatedAt: f.at(10), ConcludedAt: &concluded,
		Checks: []*skilltest.Check{{
			ID: uuid.New(), CharacterID: f.pcA, Subject: skilltest.Subject{Skill: enum.Stealth},
			Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
			Difficulty: skilltest.Difficulty{Value: 15}, Outcome: &service.RollOutcome{Total: 4},
		}},
	}
	stun := f.check(f.pcA, skilltest.Origin{Kind: skilltest.OriginAutomatic, BatchID: batchID},
		skilltest.CauseSkillTest, 6, 3, 15, f.ownerA, f.ownerB)
	uc := f.uc(nil, []skilltest.Check{stun}).WithSkillTests(&fakeSkillTestLister{[]skilltest.Batch{b}})
	batches := func(ro match.HistoryRound) []match.HistorySkillTestBatch {
		var out []match.HistorySkillTestBatch
		for _, e := range ro.Events {
			if e.Kind == match.HistoryEventSkillTestBatch {
				out = append(out, *e.SkillTestBatch)
			}
		}
		return out
	}

	t.Run("master gets the batch with its automatic test", func(t *testing.T) {
		got := batches(f.get(t, uc, f.master))
		if len(got) != 1 || len(got[0].AutomaticTests) != 1 || !got[0].AutomaticTests[0].Master {
			t.Fatalf("master batches = %+v", got)
		}
	})

	t.Run("a player who reads only the stun gets the header with it", func(t *testing.T) {
		got := batches(f.get(t, uc, f.ownerB))
		if len(got) != 1 || len(got[0].Views) != 0 || len(got[0].AutomaticTests) != 1 ||
			got[0].AutomaticTests[0].View.ID != stun.ID || got[0].Batch.Checks != nil {
			t.Fatalf("owner B batches = %+v", got)
		}
	})

	t.Run("a player who reads nothing gets no batch", func(t *testing.T) {
		if got := batches(f.get(t, uc, f.outsider)); len(got) != 0 {
			t.Fatalf("outsider batches = %+v", got)
		}
	})

	t.Run("a batch without automatic tests carries an empty list", func(t *testing.T) {
		got := batches(f.get(t, f.uc(nil, nil).WithSkillTests(&fakeSkillTestLister{[]skilltest.Batch{b}}), f.master))
		if len(got) != 1 || got[0].AutomaticTests == nil || len(got[0].AutomaticTests) != 0 {
			t.Fatalf("batches = %+v", got)
		}
	})
}

func TestGetMatchHistoryDyingPauseReachesPlayersAsAwaitingMaster(t *testing.T) {
	f := newAutomaticFixture()
	pause := func(reason string) matchevent.Event {
		p, _ := json.Marshal(map[string]any{
			"from": "2000-01-01T08:00:00", "to": "2000-01-01T08:00:05", "elapsedSeconds": 5, "reason": reason,
		})
		return matchevent.Event{UUID: uuid.New(), MatchUUID: f.match, SceneUUID: f.scene, RoundUUID: f.round,
			Kind: matchevent.KindClockRealTime, Payload: p, CreatedAt: f.at(50)}
	}
	dying, manual := pause("dying"), pause("manual")
	uc := f.ucWithEvents(&fakeEventLister{[]matchevent.Event{dying, manual}}, nil, nil)
	reasons := func(t *testing.T, reader uuid.UUID) []string {
		t.Helper()
		var out []string
		for _, e := range f.get(t, uc, reader).Events {
			if e.Kind != match.HistoryEventClockRealTime {
				continue
			}
			var p map[string]any
			if err := json.Unmarshal(e.ClockChange.Payload, &p); err != nil {
				t.Fatalf("payload: %v", err)
			}
			if p["from"] != "2000-01-01T08:00:00" || p["elapsedSeconds"] != float64(5) {
				t.Fatalf("payload lost its fields: %v", p)
			}
			out = append(out, p["reason"].(string))
		}
		return out
	}
	if got := reasons(t, f.master); len(got) != 2 || got[0] != "dying" || got[1] != "manual" {
		t.Fatalf("master reasons = %v, want [dying manual]", got)
	}
	for _, reader := range []uuid.UUID{f.ownerA, f.outsider} {
		if got := reasons(t, reader); len(got) != 2 || got[0] != "awaitingMaster" || got[1] != "manual" {
			t.Fatalf("player reasons = %v, want [awaitingMaster manual]", got)
		}
	}
	// O corte do jogador não muda o que o mestre lê depois (o payload não é compartilhado).
	if got := reasons(t, f.master); got[0] != "dying" {
		t.Fatalf("master reason after a player read = %v", got)
	}
}

func TestPhase4HistoryOnlyHitTestsProduceStun(t *testing.T) {
	f := newAutomaticFixture()
	origin := skilltest.Origin{Kind: skilltest.OriginAutomatic, ActionID: f.turnAction}
	tests := []skilltest.Check{
		f.check(f.npc, origin, skilltest.CauseHit, 8, 6, 100, f.ownerA),
		f.check(f.npc, origin, skilltest.CauseRound, 0, 20, 100, f.ownerA),
	}
	uc := f.uc(nil, tests)
	for _, reader := range []uuid.UUID{f.master, f.ownerA} {
		tu := f.get(t, uc, reader).Turns[0]
		if tu.Master != (reader == f.master) {
			t.Fatal("wrong return defense visibility")
		}
		if got := tu.Stuns[f.npc].Outcome; got.FinalDamage != 8 || got.Points != 2 {
			t.Fatalf("return stun = %+v", got)
		}
	}
}

func TestFreezingHistoryWithoutDamageOrRoll(t *testing.T) {
	f := newAutomaticFixture()
	tick := statustick.Charge{ID: uuid.New(), MatchID: f.match, SceneID: f.scene, RoundID: f.round, Cause: statustick.CauseClock, CreatedAt: f.at(20)}
	readers := statuseffect.Audience{Players: []uuid.UUID{f.ownerA}}
	ev := statuseffect.EventRecord{
		Event:  statuseffect.Event{ID: uuid.New(), Change: statuseffect.ChangeEdited, MatchID: f.match, SceneID: f.scene, RoundID: f.round, TickID: &tick.ID, Listing: readers, Views: map[uuid.UUID]masteraction.View{f.ownerA: masteraction.ViewFull, f.ownerB: masteraction.ViewFull}, HappenedAt: tick.CreatedAt},
		Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: f.pcA, Kind: statuseffect.KindFreezing, Params: statuseffect.Params{Cold: statuseffect.ColdState{Mode: "warmed", Bar: 12}}, Audience: &readers, AppliedAt: f.at(5)}}
	uc := f.uc([]statustick.Charge{tick}, nil).WithStatusEffectEvents(&fakeStatusEventLister{recs: []statuseffect.EventRecord{ev}, latest: map[uuid.UUID]statuseffect.Audience{ev.Effect.ID: readers}})
	for _, reader := range []uuid.UUID{f.master, f.ownerA, f.ownerB} {
		ro := f.get(t, uc, reader)
		got := roundTicks(t, ro)
		if reader == f.ownerB {
			if len(got) > 0 {
				t.Fatal("private tick leaked")
			}
			continue
		}
		if len(got) != 1 || got[0].ID != tick.ID || len(got[0].Tests) > 0 || len(got[0].Characters) > 0 {
			t.Fatalf("warming tick = %+v", got)
		}
	}
}
