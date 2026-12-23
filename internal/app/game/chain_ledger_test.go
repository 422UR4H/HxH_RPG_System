package game

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestChainLedgerKeepsTheNewestReadingLast(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	type send struct {
		id       uuid.UUID
		revision uint64
		data     string
	}
	for _, tc := range []struct {
		name  string
		sends []send
		want  []string
	}{
		{"in order", []send{{a, 1, "a1"}, {a, 2, "a2"}}, []string{"a1", "a2"}},
		{"a late one becomes the newest again", []send{{a, 2, "a2"}, {a, 1, "a1"}}, []string{"a2", "a2"}},
		{"chains do not mix", []send{{a, 2, "a2"}, {b, 1, "b1"}}, []string{"a2", "b1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var l chainLedger
			var got []string
			for _, s := range tc.sends {
				l.sendWith(s.id, s.revision, []byte(s.data), func(d []byte) { got = append(got, string(d)) })
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("sent %v, want %v", got, tc.want)
			}
		})
	}
}

func TestChainLedgerForgetsTheOldestChains(t *testing.T) {
	var l chainLedger
	ids := make([]uuid.UUID, maxChainLedger+1)
	for i := range ids {
		ids[i] = uuid.New()
		l.sendWith(ids[i], uint64(i+1), nil, func([]byte) {})
	}
	if len(l.last) != maxChainLedger {
		t.Errorf("remembers %d chains, want %d", len(l.last), maxChainLedger)
	}
	if _, ok := l.last[ids[0]]; ok {
		t.Error("the oldest chain is still there")
	}
}
