package game_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type endRollFixture struct {
	*clockFixture
	store          *fakeSkillTestStore
	dice           *scriptedFaces
	master, player *collector
	testID         uuid.UUID
	hp             int
}

func newEndRollFixture(t *testing.T) *endRollFixture {
	t.Helper()
	return newEndRollFixtureWithDeps(t, nil)
}

func newEndRollFixtureWithDeps(t *testing.T, configure func(*game.RoomDeps)) *endRollFixture {
	t.Helper()
	f := &endRollFixture{store: &fakeSkillTestStore{}, dice: &scriptedFaces{faces: []int{3, 3, 3, 3}}}
	f.clockFixture = newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}),
		withRoomDeps(func(d *game.RoomDeps) {
			d.SkillTestsUC = appmatch.NewSkillTestsUC()
			d.SkillTestRepo = f.store
			if configure != nil {
				configure(d)
			}
		}))
	f.setRollSource(f.dice)
	f.hp = f.victimHP(t)
	f.master, f.player = f.connectCollectors(t)
	req := skillRequest(999, f.victimID)
	req["failure"] = map[string]any{
		"statuses": []map[string]any{{"kind": "prone"}},
		"damage":   map[string]any{"value": 2, "defendable": false},
	}
	sendRequestSkillTest(t, f.masterConn, req)
	awaitSkillTestCount(t, "owner", f.player, 1)
	f.testID = lastSkillTestUpdate(t, "owner", f.player).Batch.Tests[0].ID
	calls := f.store.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected one request write, got %d", len(calls))
	}
	f.checkBatch(t, calls[0].batches, 1, skilltest.StateAwaiting)
	return f
}

func (f *endRollFixture) end(t *testing.T) {
	t.Helper()
	sendWS(t, f.masterConn, "end_match", map[string]any{"storyAt": "2000-01-01T05:00:00"})
}

func (f *endRollFixture) awaitEnd(t *testing.T) appmatch.MatchEndData {
	t.Helper()
	for _, c := range []*collector{f.master, f.player} {
		awaitMatchEnded(t, c)
		if code, text := awaitCloseCode(t, c); code != 4002 || text != "match ended" {
			t.Fatalf("close = %d %q, want 4002 match ended", code, text)
		}
	}
	written := f.ends.writes()
	if len(written) != 1 {
		t.Fatalf("got %d match ends, want one", len(written))
	}
	return written[0]
}

func (f *endRollFixture) checkBatch(t *testing.T, batches []skilltest.Batch, version int, state skilltest.State) *skilltest.Check {
	t.Helper()
	if len(batches) != 1 || batches[0].Version != version || batches[0].Concluded() {
		t.Fatalf("expected an open batch v%d, got %+v", version, batches)
	}
	c := batches[0].Check(f.testID)
	if c == nil || c.State != state {
		t.Fatalf("expected %s for %s, got %+v", state, f.testID, c)
	}
	return c
}

func (f *endRollFixture) checkFailure(t *testing.T, write skillTestWrite) {
	t.Helper()
	c := f.checkBatch(t, write.batches, 3, skilltest.StateRolled)
	if c.Producer != skilltest.ProducerPlayer || c.Consequence == nil || c.Consequence.Damage == nil || c.Consequence.Damage.NewHP != f.hp-2 {
		t.Errorf("expected the player's roll and its damage, got %+v", c)
	}
	assertOps(t, "roll", write.ops, op(f.victimID, "prone"))
	if bar, ok := barsOf(write.bars, f.victimID); !ok || bar.Health.GetCurrent() != f.hp-2 {
		t.Errorf("bars = %+v, want HP %d", write.bars, f.hp-2)
	}
}

func (f *endRollFixture) checkAwaiting(t *testing.T, room *game.Room) {
	t.Helper()
	room.WithSessionLockForTest(func() {
		batches := f.session.SkillTestBatches()
		if len(batches) != 1 || batches[0].Check(f.testID) == nil {
			t.Fatalf("missing open test %s", f.testID)
		}
		b := batches[0]
		c := b.Check(f.testID)
		effects := f.session.StatusEffectsOf(f.victimID)
		if b.Version != 1 || c.State != skilltest.StateAwaiting || c.SwapTo != nil || c.Outcome != nil || c.Consequence != nil || f.dice.i != 0 ||
			f.victimHP(t) != f.hp || len(effects) != 0 {
			t.Errorf("expected untouched request: v%d %s, %d dice, HP %d, %d effects", b.Version, c.State, f.dice.i, f.victimHP(t), len(effects))
		}
	})
}

func waitRollSignal(t *testing.T, ch <-chan struct{}, stage string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timeout waiting for %s", stage)
	}
}

func TestSkillTestRollDuringMatchEnd(t *testing.T) {
	for _, tc := range []struct {
		name       string
		fail, swap bool
	}{
		{name: "end commits"},
		{name: "end commits before swap", swap: true},
		{name: "end fails", fail: true},
		{name: "end fails before swap", fail: true, swap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newEndRollFixture(t)
			room, ok := f.hub.GetRoom(f.matchUUID)
			if !ok {
				t.Fatal("missing room")
			}
			entered, resume := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			f.ends.setFail(tc.fail)
			room.WithSessionLockForTest(func() {
				f.ends.onPersist = func() { close(entered); <-resume }
			})
			f.end(t)
			waitRollSignal(t, entered, "match end write")

			arrived, done := room.ObserveNextSkillTestForTest()
			payload := map[string]any{"testId": f.testID}
			if tc.swap {
				payload["swapTo"] = map[string]any{"skill": "Evasion"}
			}
			sendWS(t, f.playerConn, "roll_skill_test", payload)
			waitRollSignal(t, arrived, "player roll")
			// O comando já tomou r.mu. Verificamos o que ele deixou ao soltá-la,
			// ainda com a gravação do fim parada depois da cópia.
			f.checkAwaiting(t, room)
			release()
			waitRollSignal(t, done, "roll handler return")

			if !tc.fail {
				end := f.awaitEnd(t)
				f.checkAwaiting(t, room)
				if len(end.SkillTests)+len(end.StatusEffects)+len(end.StatusBars) != 0 || len(f.store.snapshot()) != 1 {
					t.Error("the roll changed the final write or caused another write")
				}
				for _, c := range []*collector{f.master, f.player} {
					assertSkillTestCount(t, "recipient", c, 1)
					for _, typ := range []game.MessageType{game.MsgTypeCharacterHpChanged, game.MsgTypeStatusEffectsUpdated, game.MsgTypeAutomaticTests, game.MsgTypeError} {
						if c.count(typ) != 0 {
							t.Errorf("unexpected %s for a roll after the end", typ)
						}
					}
				}
				return
			}

			awaitClockError(t, f.master, "game_error")
			awaitSkillTestCount(t, "owner", f.player, 2)
			_, retried := room.ObserveNextSkillTestForTest()
			rolled := f.dice.i
			sendRollSkillTest(t, f.playerConn, f.testID)
			waitRollSignal(t, retried, "second roll handler return")
			awaitSkillTestError(t, "owner", f.player, "skill_test_state")
			assertSkillTestCount(t, "owner", f.player, 2)
			calls := f.store.snapshot()
			if len(calls) != 2 || rolled == 0 || f.dice.i != rolled || f.dice.overran {
				t.Fatalf("writes = %d, dice = %d then %d, want a single roll", len(calls), rolled, f.dice.i)
			}
			if tc.swap {
				w := calls[1]
				if c := f.checkBatch(t, w.batches, 2, skilltest.StateSwapRequested); c.SwapTo == nil || len(w.ops)+len(w.bars) != 0 {
					t.Fatalf("expected a pending swap without consequences: %+v", w)
				}
			} else {
				f.checkFailure(t, calls[1])
				assertKinds(t, "owner", lastStatusUpdate(t, f.player).StatusEffects, "prone")
				if f.player.count(game.MsgTypeCharacterHpChanged) != 1 {
					t.Error("expected exactly one HP change after the failed end")
				}
			}
		})
	}
}

func TestSkillTestRollBeforeMatchEndCarriesFailedWrite(t *testing.T) {
	f := newEndRollFixture(t)
	f.store.setFail(errors.New("roll write failed"))
	sendRollSkillTest(t, f.playerConn, f.testID)
	awaitSkillTestCount(t, "owner", f.player, 2)
	awaitStatusCount(t, "owner", f.player, 1)
	assertKinds(t, "owner", lastStatusUpdate(t, f.player).StatusEffects, "prone")
	if len(f.store.snapshot()) != 1 {
		t.Fatal("expected only the request on disk before match end")
	}
	f.end(t)
	end := f.awaitEnd(t)
	f.checkFailure(t, skillTestWrite{batches: end.SkillTests, ops: end.StatusEffects, bars: end.StatusBars})
}

// O pedido grava normalmente. O banco só devolve o erro de prazo da
// rolagem quando o teste confirma que o mestre já pediu o fim.
type stalledRollWriter struct {
	game.ISkillTestRepo
	appmatch.IRoundRepository
	rolling chan struct{}
	entered chan context.Context
	expire  chan struct{}
}

func (w *stalledRollWriter) Write(ctx context.Context, batches []skilltest.Batch, ops []statuseffect.Write,
	bars []appmatch.SheetStatusBars, auto appmatch.AutomaticWrites,
) error {
	if len(bars) == 0 {
		return w.ISkillTestRepo.Write(ctx, batches, ops, bars, auto)
	}
	return w.stall(ctx)
}

func (w *stalledRollWriter) PersistRoundClose(ctx context.Context, _ uuid.UUID, _ []appmatch.RoundEnd,
	_ *scene.Scene, _ *round.Round, _ *clock.Snapshot, _ appmatch.RoundCloseWrites,
) error {
	select {
	case <-w.rolling:
		return w.stall(ctx)
	default:
		return errors.New("new scene write failed")
	}
}

func (w *stalledRollWriter) stall(ctx context.Context) error {
	w.entered <- ctx
	<-w.expire
	return context.DeadlineExceeded
}

func TestSkillTestRollWriteDeadlineReleasesMatchEnd(t *testing.T) {
	var endStarted <-chan struct{}
	writer := &stalledRollWriter{entered: make(chan context.Context, 1), expire: make(chan struct{})}
	f := newEndRollFixtureWithDeps(t, func(d *game.RoomDeps) {
		endStarted = d.ObserveExclusiveCommandForTest()
		writer.ISkillTestRepo, d.SkillTestRepo = d.SkillTestRepo, writer
	})
	writer.rollAndEnd(t, f, endStarted)
}

func TestSkillTestRollPreparationDeadlineReleasesMatchEnd(t *testing.T) {
	var endStarted <-chan struct{}
	writer := &stalledRollWriter{rolling: make(chan struct{}), entered: make(chan context.Context, 1), expire: make(chan struct{})}
	f := newEndRollFixtureWithDeps(t, func(d *game.RoomDeps) {
		endStarted = d.ObserveExclusiveCommandForTest()
		writer.IRoundRepository, d.RoundRepo = d.RoundRepo, writer
	})
	f.inRoomLock(t, func() { f.setRollSource(faceSource(3)) })
	sendWS(t, f.masterConn, "change_scene", map[string]any{"category": "battle"})
	battle := awaitSceneChanged(t, f.master, 1)
	switchMode(t, f.masterConn, f.master, enum.Race)
	f.enqueueFeintingAttackFrom(t, f.playerConn, f.attackerID, f.victimID)
	if !f.master.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatalf("feint not queued: %v", errorCodes(t, f.player))
	}
	feint := lastActionQueuedID(t, f.master)

	// As duas gravações da troca falham. A rolagem precisa garantir o
	// round da finta cancelada antes de gravar o lote e seus efeitos.
	f.roundRepo.setFailCloseScene(errors.New("battle close failed"))
	sendWS(t, f.masterConn, "change_scene", map[string]any{"category": "roleplay"})
	awaitSceneChanged(t, f.master, 2)
	awaitCancelled(t, "master", f.master, feint)
	close(writer.rolling)
	end := writer.rollAndEnd(t, f, endStarted)
	if len(end.UnwrittenRoundEnds) != 1 || end.UnwrittenRoundEnds[0].Scene.GetID() != battle.SceneID {
		t.Fatalf("missing battle in final write: %+v", end.UnwrittenRoundEnds)
	}
	cancelled := end.Automatic.CancelledActions
	if len(cancelled) != 1 || cancelled[0].UUID != feint || cancelled[0].RoundUUID != end.UnwrittenRoundEnds[0].Round.GetID() {
		t.Errorf("expected cancelled feint %s with its round, got %+v", feint, cancelled)
	}
}

func (writer *stalledRollWriter) rollAndEnd(t *testing.T, f *endRollFixture, endStarted <-chan struct{}) appmatch.MatchEndData {
	t.Helper()
	expire := sync.OnceFunc(func() { close(writer.expire) })
	defer expire()
	sendRollSkillTest(t, f.playerConn, f.testID)
	var ctx context.Context
	select {
	case ctx = <-writer.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("roll never reached persistence")
	}
	f.end(t)
	waitRollSignal(t, endStarted, "end_match during the roll write")
	if deadline, ok := ctx.Deadline(); !ok || deadline.After(time.Now().Add(15*time.Second)) || ctx.Err() != nil {
		t.Errorf("roll write needs an active deadline of at most 15s, got %v (%v)", deadline, ctx.Err())
	}
	expire()
	end := f.awaitEnd(t)
	f.checkFailure(t, skillTestWrite{batches: end.SkillTests, ops: end.StatusEffects, bars: end.StatusBars})
	if len(f.store.snapshot()) != 1 || len(end.StatusBars) != 1 {
		t.Error("expected one request write and one final write carrying all roll changes")
	}
	return end
}
