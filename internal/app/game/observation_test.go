package game

import (
	"context"
	"errors"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

type observationStore struct {
	ISkillTestRepo
	saved   []skilltest.Observation
	failure error
}

func (s *observationStore) SaveObservations(_ context.Context, obs []skilltest.Observation) error {
	s.saved = obs
	return s.failure
}

func TestPerceptionRevokeReplacesFailedClose(t *testing.T) {
	repo := &observationStore{failure: errors.New("gravação interrompida")}
	old := skilltest.Observation{ID: uuid.New(), Kind: "stealth", Everyone: true}
	r := &Room{unwrittenObservations: []skilltest.Observation{old, {ID: uuid.New(), Kind: "search"}}}
	r.deps.SkillTestRepo = repo
	revoked := old
	revoked.Everyone = false
	if err := r.saveObservationLocked(revoked, uuid.Nil); err == nil || len(r.unwrittenObservations) != 2 || !r.unwrittenObservations[0].Everyone {
		t.Fatal("failed command changed pending readers")
	}
	repo.failure = nil
	if err := r.saveObservationLocked(revoked, uuid.Nil); err != nil || len(r.unwrittenObservations) != 0 || len(repo.saved) != 2 || repo.saved[0].Everyone {
		t.Fatal("grant from failed close will reappear")
	}
}
