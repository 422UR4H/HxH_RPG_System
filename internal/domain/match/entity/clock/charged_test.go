package clock_test

import (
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
