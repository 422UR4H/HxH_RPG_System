package clock_test

import (
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
)

func TestChargedThroughStartsAtStart(t *testing.T) {
	c := clock.NewAt(story)
	if got := c.ChargedThrough(); !got.Equal(story) {
		t.Errorf("ChargedThrough = %v, want %v", got, story)
	}
	snap := c.Snapshot(realStart)
	if snap.ChargedThrough == nil || !snap.ChargedThrough.Equal(story) {
		t.Errorf("Snapshot.ChargedThrough = %v, want %v", snap.ChargedThrough, story)
	}
}

func TestChargedThroughUnsetClock(t *testing.T) {
	c := clock.NewUnset()
	if !c.ChargedThrough().IsZero() {
		t.Error("unset clock must have no mark")
	}
	c.MarkCharged(story)
	if !c.ChargedThrough().IsZero() {
		t.Error("MarkCharged on unset clock must do nothing")
	}
	if c.Snapshot(realStart).ChargedThrough != nil {
		t.Error("unset clock snapshot must have no mark")
	}
}

func TestMarkAndRewindCharged(t *testing.T) {
	tests := []struct {
		name string
		op   func(c *clock.Clock)
		want time.Time
	}{
		{"mark forward", func(c *clock.Clock) { c.MarkCharged(story.Add(sec(10))) }, story.Add(sec(10))},
		{"mark never goes back", func(c *clock.Clock) {
			c.MarkCharged(story.Add(sec(10)))
			c.MarkCharged(story.Add(sec(5)))
		}, story.Add(sec(10))},
		{"mark truncates to the second", func(c *clock.Clock) {
			c.MarkCharged(story.Add(3*time.Second + 700*time.Millisecond))
		}, story.Add(sec(3))},
		{"rewind back", func(c *clock.Clock) {
			c.MarkCharged(story.Add(sec(10)))
			c.RewindCharged(story.Add(sec(4)))
		}, story.Add(sec(4))},
		{"rewind never goes forward", func(c *clock.Clock) {
			c.MarkCharged(story.Add(sec(10)))
			c.RewindCharged(story.Add(sec(20)))
		}, story.Add(sec(10))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := clock.NewAt(story)
			tt.op(c)
			if got := c.ChargedThrough(); !got.Equal(tt.want) {
				t.Errorf("ChargedThrough = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReconstructChargedThrough(t *testing.T) {
	at := story.Add(sec(60))
	mark := story.Add(sec(30))
	tests := []struct {
		name string
		snap clock.Snapshot
		want time.Time
	}{
		{"with mark", clock.Snapshot{StoryAt: &at, ChargedThrough: &mark}, mark},
		{"without mark uses StoryAt", clock.Snapshot{StoryAt: &at}, at},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := clock.Reconstruct(tt.snap)
			if got := c.ChargedThrough(); !got.Equal(tt.want) {
				t.Errorf("ChargedThrough = %v, want %v", got, tt.want)
			}
			if s := c.Snapshot(realStart); s.ChargedThrough == nil || !s.ChargedThrough.Equal(tt.want) {
				t.Errorf("Snapshot.ChargedThrough = %v, want %v", s.ChargedThrough, tt.want)
			}
		})
	}
	if clock.Reconstruct(clock.Snapshot{}).Snapshot(realStart).ChargedThrough != nil {
		t.Error("reconstructed unset clock must have no mark")
	}
}

// PlanMove valida como Set, sem mover.
func TestPlanMoveDoesNotMove(t *testing.T) {
	c := clock.NewAt(story)
	tests := []struct {
		name    string
		to      time.Time
		confirm bool
		want    error
	}{
		{"forward", story.Add(sec(60)), false, nil},
		{"zero", story, false, clock.ErrZeroDelta},
		{"below limit", story.Add(-sec(1)), false, clock.ErrBelowLimit},
		{"long skip", story.Add(clock.LongSkip + sec(1)), false, clock.ErrLongSkipUnconfirmed},
		{"long skip confirmed", story.Add(clock.LongSkip + sec(1)), true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, err := c.PlanMove(tt.to, tt.confirm, realStart)
			if !errors.Is(err, tt.want) || !from.Equal(story) || !c.Now(realStart).Equal(story) {
				t.Fatalf("from %v err %v (clock %v), want err %v and no move", from, err, c.Now(realStart), tt.want)
			}
		})
	}
}

// PauseAt para no segundo pedido quando o tick chegou atrasado; nunca adianta o relógio.
func TestPauseAtStopsAtTheSecondBefore(t *testing.T) {
	c := clock.NewAt(story)
	if err := c.Play(realStart); err != nil {
		t.Fatal(err)
	}
	p := c.PauseAt(clock.PauseDying, story.Add(sec(3)), realStart.Add(sec(5)))
	if p == nil || !p.To.Equal(story.Add(sec(3))) || p.Reason != clock.PauseDying || c.Running() ||
		!c.Now(realStart.Add(sec(9))).Equal(story.Add(sec(3))) {
		t.Fatalf("pause = %+v, clock %v", p, c.Now(realStart))
	}
	c2 := clock.NewAt(story)
	_ = c2.Play(realStart)
	if p := c2.PauseAt(clock.PauseDying, story.Add(sec(9)), realStart.Add(sec(5))); !p.To.Equal(story.Add(sec(5))) {
		t.Fatalf("pause ahead of now moved the clock forward: %+v", p)
	}
	if clock.NewAt(story).PauseAt(clock.PauseDying, story, realStart) != nil {
		t.Fatal("a stopped clock paused")
	}
}

func TestLegacyClockOnlyRewindsNewEmptyTime(t *testing.T) {
	end := story.Add(time.Minute)
	for _, mark := range []*time.Time{nil, &end} {
		c := clock.Reconstruct(clock.Snapshot{StoryAt: &end, LimitAt: &story, ChargedThrough: mark})
		c.MarkEmptyThrough(end.Add(time.Minute))
		c.RewindEmpty(end)
		c.RewindEmpty(story)
		if got := c.ChargedThrough(); !got.Equal(end) {
			t.Errorf("mark = %v, want legacy boundary %v", got, end)
		}
	}
}
