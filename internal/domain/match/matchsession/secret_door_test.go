package matchsession_test

import (
	"testing"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

func TestSecretDoorDiscoveryNeedsSightAndSurvivesClosure(t *testing.T) {
	for _, mode := range []fog.FogMode{fog.FogModeLive, fog.FogModeExplored} {
		t.Run(string(mode), func(t *testing.T) {
			id, player, board := uuid.New(), uuid.New(), uuid.New()
			s := matchsession.NewMatchSession(id, nil, []*match.Participant{makeParticipant(id, &player)})
			door := mapentity.WallSegment{ID: "door", WallType: mapentity.WallTypeSecretDoor, P1: [2]float64{64, 80}, P2: [2]float64{64, 100}, Locked: true}
			s.SyncMapState([]mapentity.WallSegment{door}, mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 10, Rows: 10, CellSize: 64})
			s.SetMapUUID(board)
			s.SyncPlayerMemories(nil, mode)
			src := &fakePieceSource{}
			s.SetPieceSource(src)
			see := func(open, near, known bool) {
				t.Helper()
				door.Open = open
				s.UpdateWall(door)
				src.setPosition(player)
				if near {
					src.setPosition(player, service.Point2D{X: 48, Y: 96})
				}
				polys, err := s.RecomputeVisibility(player)
				if err != nil {
					t.Fatal(err)
				}
				mem, _ := s.GetPlayerMemory(player)
				walls, _ := service.FilterMapState(s.GetWalls(), nil, polys, mem, mode, player, nil, false)
				if !near && mode == fog.FogModeLive {
					if len(walls) != 0 {
						t.Errorf("remembered geometry in live fog: %+v", walls)
					}
					return
				}
				typ := mapentity.WallTypeWall
				if known {
					typ = mapentity.WallTypeSecretDoor
				}
				if len(walls) != 1 || walls[0].WallType != typ || walls[0].Revealed != known || walls[0].Open != (open && known) || walls[0].Locked != known {
					t.Errorf("near=%t, open=%t, want known=%t: %+v", near, open, known, walls)
				}
			}
			see(false, true, false)
			see(true, false, false)
			see(false, true, false)
			see(true, true, true)
			see(false, false, true)
			see(false, true, true)
			if w, _ := s.GetWall(door.ID); w.Revealed {
				t.Error("discovery leaked to board")
			}
			memory, ok := s.GetPlayerMemory(player)
			if !ok || memory.MapID != board || memory.MatchID != id || memory.PlayerID != player {
				t.Fatalf("missing scoped memory: %+v", memory)
			}
			s.SetMapUUID(uuid.New())
			s.SyncPlayerMemories([]fog.PlayerMemory{*memory}, mode)
			see(false, true, false)
			s.SetMapUUID(board)
			other := *memory
			other.MatchID = uuid.New()
			s.SyncPlayerMemories([]fog.PlayerMemory{other}, mode)
			see(false, true, false)
			s.SyncPlayerMemories([]fog.PlayerMemory{*memory}, mode)
			see(false, true, true)
		})
	}
}

func TestSecretDoorConfirmationStaysOnDeclaredMap(t *testing.T) {
	id, master, board, door := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	npc := makeNPCParticipant(id, &master)
	s := matchsession.NewMatchSession(id, nil, []*match.Participant{npc})
	s.SyncMapState([]mapentity.WallSegment{{ID: door.String(), WallType: mapentity.WallTypeSecretDoor}}, mapentity.GridShape{})
	s.SetMapUUID(board)
	a := makeAction(npc.Sheet.UUID)
	a.TargetID = []uuid.UUID{door}
	a.Interact = &action.Interact{Kind: action.InteractOpen, ConfirmedMap: &board}
	if err := s.EnqueueAction(master, a); err != nil {
		t.Fatal(err)
	}
	// A fila sobrevive à troca e o outro mapa reutiliza o id da parede.
	s.SetMapUUID(uuid.New())
	res := mustOpenNext(t, s).OpenedResolution
	if len(res.WallResults) != 1 || res.WallResults[0].UpdatedWall.Open || res.WallResults[0].Failure != "notApplicable" {
		t.Errorf("opened on the wrong map: %+v", res.WallResults)
	}
}
