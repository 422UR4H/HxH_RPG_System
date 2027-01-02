package game_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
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
	f := &endRollFixture{store: &fakeSkillTestStore{}, dice: &scriptedFaces{faces: []int{3, 3, 3, 3}}}
	f.clockFixture = newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}),
		withRoomDeps(func(d *game.RoomDeps) {
			d.SkillTestsUC = appmatch.NewSkillTestsUC()
			d.SkillTestRepo = f.store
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
