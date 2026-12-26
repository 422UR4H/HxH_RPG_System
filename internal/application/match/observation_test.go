package match_test

import (
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestPerceptionReadersRequireCurrentAttemptAndPlayers(t *testing.T) {
	f := newSESession(t)
	now := time.Now().Truncate(time.Microsecond)
	effect := uuid.New()
	f.s.ReplaceStatusEffects(f.pc1, []statuseffect.Effect{{ID: effect, CharacterID: f.pc1, Kind: statuseffect.KindHidden}})
	o := skilltest.Observation{ID: uuid.New(), MatchID: f.s.GetMatchUUID(), ActorID: f.pc1, EffectID: effect, Kind: "stealth"}
	f.s.RememberObservation(o)
	for _, id := range []uuid.UUID{uuid.New(), f.master} {
		if _, err := appmatch.PerceptionReaders(f.s, f.master, o.ID, &statuseffect.Audience{Players: []uuid.UUID{id}}, now); err == nil {
			t.Fatal("invalid grant")
		}
	}
	a := &statuseffect.Audience{Players: []uuid.UUID{f.p2}}
	changed, err := appmatch.PerceptionReaders(f.s, f.master, o.ID, a, now)
	if err != nil || !changed.Grants[f.p2].Equal(now) {
		t.Fatal(err)
	}
	old, _ := f.s.CurrentStealth(f.pc1)
	if len(old.Grants) != 0 {
		t.Fatal("premature change before commit")
	}
	f.s.RememberObservation(changed)
	changed, err = appmatch.PerceptionReaders(f.s, f.master, o.ID, a, now.Add(time.Minute))
	if err != nil || !changed.Grants[f.p2].Equal(now) {
		t.Fatal("grant moved")
	}
	f.s.Expose(f.pc1)
	if _, err = appmatch.PerceptionReaders(f.s, f.master, o.ID, a, now); err == nil {
		t.Fatal("obsolete grant")
	}
}
