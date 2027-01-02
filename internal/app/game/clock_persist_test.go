package game

import (
	"context"
	"slices"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

type clockRoundRows struct {
	appmatch.IRoundRepository
	ensure func()
}

func (r clockRoundRows) EnsureSceneAndRound(context.Context, uuid.UUID, *scene.Scene, *round.Round) error {
	r.ensure()
	return nil
}

// A primeira escrita de linhas confirma o round antigo. Uma cancelada do
// novo round que apareceu enquanto a sala esperava ainda não pode ir.
func TestClockRechecksRoundRowsAfterWait(t *testing.T) {
	repo := &countingClockRepo{}
	r := NewRoom(uuid.New(), uuid.New(), RoomDeps{ClockRepo: repo})
	sess := matchsession.NewMatchSession(r.matchUUID, nil, nil)
	r.session = sess
	cancel := func() uuid.UUID {
		rec := cancelledaction.Record{UUID: uuid.New(), RoundUUID: sess.GetActiveRound().GetID()}
		r.unwrittenAutomatic.CancelledActions = append(r.unwrittenAutomatic.CancelledActions, rec)
		return rec.UUID
	}
	first := cancel()
	entered, resume := make(chan struct{}), make(chan struct{})
	r.deps.RoundRepo = clockRoundRows{ensure: func() {
		close(entered)
		<-resume
	}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.persistClock(sess, nil, "tick")
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("round write did not start")
	}
	if !r.mu.TryLock() {
		close(resume)
		t.Fatal("room locked while writing the round")
	}
	_, err := sess.CloseRound()
	second := cancel()
	r.mu.Unlock()
	close(resume)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("clock write did not return")
	}
	if err != nil {
		t.Fatal(err)
	}
	if repo.count() != 0 || len(r.unwrittenAutomatic.CancelledActions) != 2 {
		t.Fatalf("before new round exists: saves=%d, pending=%d", repo.count(), len(r.unwrittenAutomatic.CancelledActions))
	}
	r.deps.RoundRepo = clockRoundRows{ensure: func() {}}
	r.persistClock(sess, nil, "retry")
	if repo.count() != 1 || !r.unwrittenAutomatic.Empty() || !sess.IsRoundPersisted() {
		t.Fatalf("after retry: saves=%d, pending=%d, persisted=%t", repo.count(), len(r.unwrittenAutomatic.CancelledActions), sess.IsRoundPersisted())
	}
	if ids := repo.cancelled; len(ids) != 2 || !slices.Contains(ids, first) || !slices.Contains(ids, second) {
		t.Fatalf("cancelled actions on retry = %v, want %s and %s", ids, first, second)
	}
}
