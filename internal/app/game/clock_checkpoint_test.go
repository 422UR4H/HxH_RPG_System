package game

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

type countingClockRepo struct {
	mu        sync.Mutex
	saves     []clock.Snapshot
	cancelled []uuid.UUID
}

func (r *countingClockRepo) Load(context.Context, uuid.UUID) (*clock.Snapshot, error) {
	return nil, nil
}

func (r *countingClockRepo) Save(_ context.Context, _ uuid.UUID, snap clock.Snapshot, _ *appmatch.ClockEvent, w appmatch.RoundCloseWrites) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saves = append(r.saves, snap)
	for _, rec := range w.Automatic.CancelledActions {
		r.cancelled = append(r.cancelled, rec.UUID)
	}
	return nil
}

func (r *countingClockRepo) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.saves)
}

// Um checkpoint cujo retrato é mais velho que outra gravação do relógio (um fechamento de turno,
// uma troca de cena) não grava: sobrescreveria o relógio mais novo com o dele.
func TestClockCheckpointSkipsWhenANewerWriteHappened(t *testing.T) {
	repo := &countingClockRepo{}
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	r := NewRoom(uuid.New(), uuid.New(), RoomDeps{ClockRepo: repo, Now: func() time.Time { return now }})
	sess := matchsession.NewMatchSession(r.matchUUID, nil, nil)
	if err := sess.Clock().Play(now); err != nil {
		t.Fatal(err)
	}

	r.mu.RLock()
	stale := sess.ClockSnapshot(r.now())
	gen := r.clockWriteGen.Load()
	// outra gravação leva um retrato depois do do checkpoint (ex.: PersistTurnClose)
	_ = r.clockSnapshotForWriteLocked(sess)
	r.mu.RUnlock()

	if r.writeClockCheckpoint(sess, stale, gen) || repo.count() != 0 {
		t.Fatalf("a checkpoint older than another clock write was written (%d saves)", repo.count())
	}

	r.mu.RLock()
	fresh := sess.ClockSnapshot(r.now())
	gen = r.clockWriteGen.Load()
	r.mu.RUnlock()
	if !r.writeClockCheckpoint(sess, fresh, gen) || repo.count() != 1 {
		t.Fatalf("a current checkpoint was not written (%d saves)", repo.count())
	}
}

// M-1: um checkpoint cujo retrato leva uma marca "cobrado até" mais velha que a da sessão (uma
// cobrança foi gravada depois, sem o relógio) não grava: recuaria a marca no banco.
func TestClockCheckpointNeverRewindsTheChargedMark(t *testing.T) {
	repo := &countingClockRepo{}
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	r := NewRoom(uuid.New(), uuid.New(), RoomDeps{ClockRepo: repo, Now: func() time.Time { return now }})
	sess := matchsession.NewMatchSession(r.matchUUID, nil, nil)
	story := time.Date(2000, 1, 1, 8, 0, 0, 0, time.UTC)
	if _, err := sess.Clock().Set(story, false, now); err != nil {
		t.Fatal(err)
	}
	if err := sess.Clock().Play(now); err != nil {
		t.Fatal(err)
	}

	r.mu.RLock()
	stale := sess.ClockSnapshot(r.now())
	gen := r.clockWriteGen.Load()
	r.mu.RUnlock()
	// uma cobrança gravada por outro caminho subiu a marca, sem tocar em clockWriteGen
	r.mu.Lock()
	sess.Clock().MarkCharged(story.Add(5 * time.Second))
	r.mu.Unlock()

	if r.writeClockCheckpoint(sess, stale, gen) || repo.count() != 0 {
		t.Fatalf("a checkpoint with an older charged mark was written (%d saves)", repo.count())
	}
}

type checkpointDuringEnd func(appmatch.MatchEndData) error

func (write checkpointDuringEnd) PersistMatchEnd(_ context.Context, data appmatch.MatchEndData) error {
	return write(data)
}

func (checkpointDuringEnd) ReadMatchEnd(context.Context, uuid.UUID) (*appmatch.MatchEndState, error) {
	return nil, nil
}

// O fim avança a geração ao montar o plano, antes de gravar. Capture o
// checkpoint dentro da gravação e execute a escrita depois do resultado,
// como a goroutine que esperou a liberação de clockPersistMu.
func TestClockCheckpointTakenDuringMatchEnd(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failure   error
		wantSaves int
	}{
		{name: "committed"},
		{name: "failed", failure: errors.New("end write failed"), wantSaves: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &countingClockRepo{}
			now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
			r := NewRoom(uuid.New(), uuid.New(), RoomDeps{ClockRepo: repo, Now: func() time.Time { return now }})
			sess := matchsession.NewMatchSession(r.matchUUID, nil, nil)
			r.session = sess
			if err := sess.Clock().Play(now); err != nil {
				t.Fatal(err)
			}
			var snap clock.Snapshot
			var gen uint64
			r.deps.MatchEndRepo = checkpointDuringEnd(func(data appmatch.MatchEndData) error {
				r.mu.RLock()
				defer r.mu.RUnlock()
				gen = r.clockWriteGen.Load()
				snap = sess.ClockSnapshot(now.Add(5 * time.Second))
				if !snap.Running || snap.StoryAt == nil || !snap.StoryAt.Equal(data.StoryAt.Add(5*time.Second)) {
					t.Fatalf("checkpoint %+v, final time %v", snap, data.StoryAt)
				}
				return tc.failure
			})
			master := NewClient(r.masterUUID, nil, "master")
			r.handleEndMatch(master, []byte(`{"storyAt":"2000-01-01T00:00:00"}`))
			if gen == 0 || gen != r.clockWriteGen.Load() || sess.IsEnded() != (tc.failure == nil) {
				t.Fatalf("checkpoint generation=%d, current=%d, ended=%t", gen, r.clockWriteGen.Load(), sess.IsEnded())
			}
			if wrote := r.writeClockCheckpoint(sess, snap, gen); wrote != (tc.wantSaves == 1) || repo.count() != tc.wantSaves {
				t.Fatalf("checkpoint wrote=%t, saves=%d, want %d", wrote, repo.count(), tc.wantSaves)
			}
		})
	}
}

func TestElapsedOnMasterExitDuringMatchEnd(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		want    int
	}{
		{name: "committed"},
		{name: "failed", failure: errors.New("end write failed"), want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &countingClockRepo{}
			now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
			r := NewRoom(uuid.New(), uuid.New(), RoomDeps{ClockRepo: repo, Now: func() time.Time { return now }})
			sess := matchsession.NewMatchSession(r.matchUUID, nil, nil)
			r.session = sess
			if err := sess.Clock().Play(now); err != nil {
				t.Fatal(err)
			}
			start := sess.Clock().ChargedThrough()
			r.deps.MatchEndRepo = checkpointDuringEnd(func(data appmatch.MatchEndData) error {
				now = now.Add(1100 * time.Millisecond)
				r.pauseClockMasterLeft()
				if sess.Clock().Running() || !sess.Clock().ChargedThrough().Equal(start) {
					t.Fatal("exit should pause but defer charging while end_match owns the write")
				}
				now = now.Add(2 * time.Second)
				return tc.failure
			})
			master := NewClient(r.masterUUID, nil, "master")
			r.handleEndMatch(master, []byte(`{"storyAt":"2000-01-01T00:00:00"}`))
			want := start.Add(time.Duration(tc.want) * time.Second)
			if got := sess.Clock().ChargedThrough(); !got.Equal(want) || repo.count() != tc.want || sess.Clock().Running() || sess.IsEnded() != (tc.failure == nil) {
				t.Fatalf("charged through %v, saves %d, ended %t, want %v, %d, %t", got, repo.count(), sess.IsEnded(), want, tc.want, tc.failure == nil)
			}
		})
	}
}
