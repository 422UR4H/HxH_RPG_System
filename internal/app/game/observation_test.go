package game

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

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
	save    func(context.Context, []skilltest.Observation) error
}

func (s *observationStore) SaveObservations(ctx context.Context, obs []skilltest.Observation) error {
	s.saved = obs
	if s.save != nil {
		return s.save(ctx, obs)
	}
	return s.failure
}

func TestPerceptionRevokeReplacesFailedClose(t *testing.T) {
	repo := &observationStore{failure: errors.New("gravação interrompida")}
	old := skilltest.Observation{ID: uuid.New(), Kind: "stealth", Everyone: true}
	r := &Room{unwrittenObservations: []skilltest.Observation{old, {ID: uuid.New(), Kind: "search"}}}
	r.deps.SkillTestRepo = repo
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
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

func refuseObservationGrant(t *testing.T, r *Room, id uuid.UUID, code string) {
	t.Helper()
	c := NewClient(r.masterUUID, nil, "mestre")
	r.clients[r.masterUUID] = c
	raw, err := json.Marshal(perceptionCommand{AttemptID: id, Visibility: &StatusEffectVisibilityPayload{Mode: "public"}})
	if err != nil {
		t.Fatal(err)
	}
	r.handlePerception(c, MsgTypeSetPerceptionViewers, raw)
	var m Message
	var p ErrorPayload
	if len(c.send) != 1 || json.Unmarshal(<-c.send, &m) != nil || m.Type != MsgTypeError || json.Unmarshal(m.Payload, &p) != nil || p.Code != code {
		t.Fatalf("expected only %s, received %q (%s)", code, m.Type, m.Payload)
	}
}

func TestObservationSaveDeadlineKeepsPreviousState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, actor, _ := racingSessionWithTwoQueued(t)
		repo := &observationStore{}
		r := NewRoom(s.GetMatchUUID(), uuid.New(), RoomDeps{SkillTestRepo: repo})
		r.session = s
		old, _, err := s.Hide(actor, uuid.Nil, uuid.Nil, true, r.perceptionPathLocked)
		if err != nil {
			t.Fatal(err)
		}
		reader := s.GetCharToPlayer()[actor.String()]
		old.Grants = map[uuid.UUID]time.Time{reader: old.At}
		s.RememberObservation(old)
		r.unwrittenObservations = []skilltest.Observation{old}
		total := old.Stealth.Outcome.Total
		grade := old.Readings[0].Grade
		repo.save = func(ctx context.Context, rows []skilltest.Observation) error {
			if len(rows) != 1 || rows[0].ID != old.ID {
				t.Fatalf("unexpected rows %+v", rows)
			}
			// Nem o lote enviado deve compartilhar as estruturas da tentativa vigente.
			delete(rows[0].Grants, reader)
			rows[0].Stealth.Outcome.Total = -1000
			rows[0].Readings[0].Grade = "changed"
			rows[0].Readings[0].Check.Outcome.Total = -1000
			if _, ok := ctx.Deadline(); !ok {
				t.Error("observation save without a deadline")
				return context.DeadlineExceeded
			}
			<-ctx.Done()
			return ctx.Err()
		}
		refuseObservationGrant(t, r, old.ID, "game_error")
		if len(repo.saved) != 1 || !repo.saved[0].Everyone {
			t.Fatal("did not attempt the grant")
		}
		r.flushPendingObservations()
		if len(r.unwrittenObservations) != 1 || r.unwrittenObservations[0].Everyone {
			t.Fatal("lost the original pending attempt after timeout")
		}
		got, ok := s.CurrentStealth(actor)
		if !ok || got.Everyone || got.Grants[reader] != old.At || got.Stealth.Outcome.Total != total || got.Readings[0].Grade != grade || got.Readings[0].Check.Outcome.Total == -1000 {
			t.Fatalf("deadline changed current attempt: %+v", got)
		}
		repo.save = nil
		r.flushPendingObservations()
		if len(r.unwrittenObservations) != 0 || len(repo.saved) != 1 || repo.saved[0].Everyone || repo.saved[0].Grants[reader] != old.At || repo.saved[0].Stealth.Outcome.Total != total {
			t.Fatal("retry did not save the original pending attempt")
		}
	})
}

func TestObservationSaveDropsOnlyCapturedPrefix(t *testing.T) {
	for _, renew := range []bool{false, true} {
		name := "removed"
		if renew {
			name = "renewed on the same effect"
		}
		t.Run(name, func(t *testing.T) {
			s, actor, _ := racingSessionWithTwoQueued(t)
			repo := &observationStore{}
			r := NewRoom(s.GetMatchUUID(), uuid.New(), RoomDeps{SkillTestRepo: repo})
			r.session = s
			old, _, err := s.Hide(actor, uuid.Nil, uuid.Nil, true, r.perceptionPathLocked)
			if err != nil {
				t.Fatal(err)
			}
			pending := skilltest.Observation{ID: uuid.New(), Kind: "search", MatchID: r.matchUUID}
			r.unwrittenObservations = []skilltest.Observation{pending}
			var next uuid.UUID
			repo.save = func(_ context.Context, rows []skilltest.Observation) error {
				if len(rows) != 2 || rows[0].ID != pending.ID || rows[1].ID != old.ID || !rows[1].Everyone {
					t.Fatalf("wrong batch: %+v", rows)
				}
				if !r.mu.TryLock() {
					t.Fatal("cannot change the live attempt while saving")
				}
				defer r.mu.Unlock()
				if renew {
					change := r.hideLocked(r.statusBeforeLocked(s, nil), actor, uuid.Nil, uuid.Nil, true)
					next = change.report.ID
					if change.report.EffectID != old.EffectID || next == old.ID {
						t.Fatal("the push did not renew the same effect")
					}
				} else {
					s.Expose(actor)
				}
				return nil
			}
			refuseObservationGrant(t, r, old.ID, "skill_test_invalid")
			current, ok := s.CurrentStealth(actor)
			if ok != renew || current.ID != next || current.Everyone {
				t.Fatalf("stale grant reinstated: %+v", current)
			}
			if (renew && (len(r.unwrittenObservations) != 1 || r.unwrittenObservations[0].ID != next)) || (!renew && len(r.unwrittenObservations) != 0) {
				t.Fatalf("wrong retained prefix: %+v", r.unwrittenObservations)
			}
		})
	}
}

// O primeiro aviso vem do comando da aba original. O segundo marca a
// chegada da outra aba e indica se a escrita do mestre já exclui leitores.
func (d *RoomDeps) ObservePerceptionLockForTest() <-chan bool {
	arrivals := make(chan bool, 2)
	d.beforeMasterLock = func(lock *sync.RWMutex, _ bool) {
		held := !lock.TryRLock()
		if !held {
			lock.RUnlock()
		}
		select {
		case arrivals <- held:
		default:
		}
	}
	return arrivals
}

// O comando de percepção já detém a leitura. A próxima leitura só falha
// quando a escrita da troca de mapa chega à fila.
func (r *Room) WaitForMapChangeForTest(t *testing.T) {
	t.Helper()
	limit := time.After(2 * time.Second)
	for r.transitionMu.TryRLock() {
		r.transitionMu.RUnlock()
		select {
		case <-limit:
			t.Fatal("map change did not reach the transition lock")
		default:
			runtime.Gosched()
		}
	}
}

func TestObservationSaveRejectsChangedSession(t *testing.T) {
	s, actor, _ := racingSessionWithTwoQueued(t)
	repo := &observationStore{}
	r := NewRoom(s.GetMatchUUID(), uuid.New(), RoomDeps{SkillTestRepo: repo})
	r.session = s
	old, _, err := s.Hide(actor, uuid.Nil, uuid.Nil, true, r.perceptionPathLocked)
	if err != nil {
		t.Fatal(err)
	}
	// As travas externas impedem a troca no WebSocket. Aqui chamamos o
	// comando diretamente para conferir a recusa ao recuperar r.mu.
	repo.save = func(context.Context, []skilltest.Observation) error {
		r.mu.Lock()
		r.session = nil
		r.mu.Unlock()
		return nil
	}
	refuseObservationGrant(t, r, old.ID, "skill_test_invalid")
	if got, ok := s.CurrentStealth(actor); !ok || got.ID != old.ID || got.Everyone {
		t.Fatal("published to a detached session")
	}
}
