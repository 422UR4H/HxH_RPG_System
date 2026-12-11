package skilltest_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func TestSeesInHistory(t *testing.T) {
	p, other := uuid.New(), uuid.New()
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	before, after := at.Add(-time.Second), at.Add(time.Second)
	cases := []struct {
		name     string
		granted  time.Time
		resolved *time.Time
		player   uuid.UUID
		want     bool
	}{
		{"granted before it happened", before, &at, p, true},
		{"granted at the same instant", at, &at, p, true},
		{"granted after it happened", after, &at, p, false},
		{"not a viewer", before, &at, other, false},
		{"unresolved counts until now", before, nil, p, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			chk := &skilltest.Check{ResolvedAt: c.resolved,
				Viewers: []skilltest.Viewer{{PlayerID: p, GrantedAt: c.granted}}}
			if got := skilltest.SeesInHistory(chk, c.player); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}
