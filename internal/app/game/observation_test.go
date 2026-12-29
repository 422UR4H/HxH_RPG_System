package game

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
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

func TestBoardCannotOutrunStealthReaders(t *testing.T) {
	for _, changeMap := range []bool{false, true} {
		name := "board save"
		if changeMap {
			name = "map change"
		}
		t.Run(name, func(t *testing.T) {
			grid := mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 20, Rows: 20, CellSize: 64}
			r, _ := fogRoomOn(t, grid, nil, squareSlot(2, 3))
			r.mapUUID = uuid.New()
			dest := uuid.New()
			maps := &switchStore{boards: map[uuid.UUID]*matchboard.Board{dest: {MapUUID: dest, MatchUUID: r.matchUUID, Grid: grid}}}
			r.deps.MapDestination, r.deps.MapWriter = maps, maps
			board := &recordingSaveUC{}
			r.deps.SaveBoardUC = board
			repo := &observationStore{failure: errors.New("falha de gravação")}
			r.deps.SkillTestRepo = repo
			renewed := skilltest.Observation{ID: uuid.New(), EffectID: uuid.New(), Kind: "stealth"}
			r.unwrittenObservations = []skilltest.Observation{renewed}
			save := func() int {
				if !changeMap {
					r.persistBoardOutsideTurn("master_piece")
					return board.calls
				}
				req, _ := json.Marshal(map[string]any{"mapUuid": dest, "expectedRevision": 0})
				r.handleChangeMap(&Client{userUUID: r.masterUUID, send: make(chan []byte, 10)}, req)
				return len(maps.writes)
			}
			if n := save(); n != 0 || len(r.unwrittenObservations) != 1 {
				t.Fatalf("saved a position with old readers: %d writes", n)
			}
			repo.failure = nil
			r.unwrittenStatusEffects = []statuseffect.Write{{Effect: statuseffect.Effect{Kind: statuseffect.KindHidden, ID: renewed.EffectID}}}
			if save() != 0 {
				t.Fatal("position saved without hidden status")
			}
			r.unwrittenStatusEffects = nil
			if n := save(); n != 1 || len(repo.saved) != 1 || repo.saved[0].ID != renewed.ID || len(r.unwrittenObservations) != 0 {
				t.Fatalf("recovery: %d writes, %d observations", n, len(repo.saved))
			}
		})
	}
}

func TestUnavailableBoardNeverGrantsFreePerception(t *testing.T) {
	from, to := uuid.New(), uuid.New()
	r := &Room{boardLoadFailed: true}
	if _, ok := r.perceptionPathLocked(from, to); ok {
		t.Error("compared missing pieces at zero distance after a failed load")
	}
	r.boardLoadFailed = false
	if got, ok := r.perceptionPathLocked(from, to); !ok || !got.CanSee || got.Distance != 0 {
		t.Fatalf("match without a map: %+v %t", got, ok)
	}
}
