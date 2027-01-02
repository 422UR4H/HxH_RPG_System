package game_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// O observador na coluna 14 só vê as colunas 5 a 9 com a porta aberta.
// A parede atrás das peças fica na borda da coluna 5. A outra nunca aparece.
func seedSightDoor(t *testing.T, f *combatFixture, open bool) {
	t.Helper()
	door := moveBoardWall
	door.ID, door.WallType, door.Open = doorID.String(), mapentity.WallTypeDoor, open
	door.HP, door.MaxHP = 1, 1
	back, far := moveBoardWall, moveBoardWall
	back.ID, back.P1[0], back.P2[0] = "back-wall", 320, 320
	far.ID, far.P1[0], far.P2[0] = "far-wall", 128, 128
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 9, 4),
		squarePiece(statusVictimPieceID, f.victimID, 7, 4),
		squarePiece(statusNPCPieceID, f.npcID, 6, 4),
		squarePiece(bystanderPieceID, f.bystanderID, 14, 4),
	}, []mapentity.WallSegment{door, back, far})
}

func changeSightDoor(t *testing.T, master *websocket.Conn, kind string) {
	t.Helper()
	sendWS(t, master, "enqueue_master_action", map[string]any{
		"targetIds": []uuid.UUID{doorID}, "interact": map[string]any{"kind": kind},
	})
}

func TestWallSightRestoresBoardBeforeStatus(t *testing.T) {
	f := newStatusFixture(t, withStatusEffectStore(&fakeStatusEffectStore{}))
	rolls := new(chargedStrikeRolls)
	f.setRollSource(rolls)
	seedSightDoor(t, f, false)
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer master.Close()   //nolint:errcheck
	defer player.Close()   //nolint:errcheck
	defer observer.Close() //nolint:errcheck

	// Uma tentativa de Furtividade já decidiu o Escondido do segundo PJ.
	attempt := attemptPayload(f.victimID)
	attempt["stealth"] = true
	sendWS(t, player, "enqueue_action", attempt)
	h := hiddenTable{f, master, player, observer, mc, pc, bc}
	h.openNext(t)
	closeTurnAndWait(t, master, mc)
	applyProneAndWait(t, master, mc, f.npcID)
	chatBarrier(t, master, mc, pc, bc)
	startRolls := rolls.count.Load()
	if startRolls == 0 || mc.count(game.MsgTypePerceptionUpdated) != 1 {
		t.Fatal("missing initial stealth check")
	}
	assertKinds(t, "master", lastStatusUpdateFor(t, mc, f.victimID).StatusEffects, "hidden")
	initial := lastMapFullState(t, bc)
	if hasWall(initial.Walls, "back-wall") || len(initial.Pieces) != 1 || !hasPiece(initial.Pieces, bystanderPieceID) {
		t.Fatalf("expected only observer in front of closed door, got %+v, %+v", initial.Pieces, initial.Walls)
	}

	for i, kind := range []string{"open", "close", "destroy"} {
		if kind == "destroy" {
			// O jogador só fica sabendo da edição se a parede cair.
			prone := lastStatusUpdateFor(t, mc, f.npcID).StatusEffects[0]
			sendWS(t, master, "edit_status_effect", map[string]any{"statusEffectId": prone.ID, "alias": "Fora de vista"})
			chatBarrier(t, master, mc, pc, bc)
			assertStatusCount(t, "observer", bc, 1)
		}
		start := len(bc.snapshotMessages())
		before := bc.count(game.MsgTypeMapFullState)
		changeSightDoor(t, master, kind)
		chatBarrier(t, master, mc, pc, bc)
		wall := game.MsgTypeWallStateChanged
		if kind == "destroy" {
			wall = game.MsgTypeWallHpChanged
		}
		notice := firstIndexAfter(bc, wall, start)
		vis := firstIndexAfter(bc, game.MsgTypeVisibilityUpdated, start)
		board := firstIndexAfter(bc, game.MsgTypeMapFullState, start)
		bars := firstIndexAfter(bc, game.MsgTypeBarsUpdated, start)
		status := firstIndexAfter(bc, game.MsgTypeStatusEffectsUpdated, start)
		if notice < 0 || vis <= notice || board <= vis || bars <= board || bc.count(game.MsgTypeMapFullState) != before+1 {
			t.Errorf("%s: expected wall, visibility, one map, bars in order, got %v", kind, messageTypes(bc.snapshotMessages()[start:]))
		}
		wantSight := kind != "close"
		if (wantSight && status <= bars) || (!wantSight && status >= 0) {
			t.Errorf("%s: unexpected status order %v", kind, messageTypes(bc.snapshotMessages()[start:]))
		}
		if wantSight {
			effects := lastStatusUpdateFor(t, bc, f.npcID).StatusEffects
			assertKinds(t, "observer", effects, "prone")
			if kind == "destroy" && effects[0].Alias != "Fora de vista" {
				t.Error("observer did not get the status edited out of sight")
			}
		}
		// Do outro lado da porta só muda a peça do observador. O dono
		// continua vendo seu próprio Escondido e o NPC nas três mudanças.
		owner := lastMapFullState(t, pc)
		if pc.count(game.MsgTypeMapFullState) != i+2 || hasPiece(owner.Pieces, bystanderPieceID) != wantSight ||
			!hasPiece(owner.Pieces, statusVictimPieceID) || !hasPiece(owner.Pieces, statusNPCPieceID) {
			t.Errorf("%s: owner did not get the right pieces: %+v", kind, owner.Pieces)
		}
		got := lastMapFullState(t, bc)
		polys := lastOf[game.VisibilityUpdatedPayload](t, bc, game.MsgTypeVisibilityUpdated).VisiblePolygons
		if len(got.VisiblePolygons) != 1 || len(polys) != 1 || !slices.Equal(got.VisiblePolygons[0], polys[0]) {
			t.Errorf("%s: map and visibility disagree", kind)
		}
		if got.FogMode != "explored" || !hasWall(got.Walls, "back-wall") || !hasPiece(got.Pieces, bystanderPieceID) ||
			hasPiece(got.Pieces, statusNPCPieceID) != wantSight || hasPiece(got.Pieces, attackerPieceID) != wantSight ||
			barsCarry(lastBarsUpdated(t, bc), f.npcID) != wantSight {
			t.Errorf("%s: unexpected observer map or bars, pieces %+v walls %+v", kind, got.Pieces, got.Walls)
		}
		for _, msg := range bc.snapshotMessages()[start:] {
			for _, secret := range []string{f.victimID.String(), statusVictimPieceID, "far-wall"} {
				if bytes.Contains(msg.Payload, []byte(secret)) {
					t.Errorf("%s: %s exposed %s", kind, msg.Type, secret)
				}
			}
		}
	}
	if rolls.count.Load() != startRolls || mc.count(game.MsgTypePerceptionUpdated) != 1 {
		t.Error("changing the door repeated perception")
	}
	if mc.count(game.MsgTypeVisibilityUpdated) != 0 || mc.count(game.MsgTypeMapFullState) != 1 {
		t.Error("master received a player's sight update")
	}
}

func TestWallSightOfflinePublicTestReaders(t *testing.T) {
	for _, kind := range []string{"close", "open"} {
		t.Run(kind, func(t *testing.T) {
			store := &fakeSkillTestStore{}
			f := newSkillTestFixture(t, store, nil)
			visible := kind == "open"
			seedSightDoor(t, f, !visible)
			master, player, observer, mc, pc, bc := f.connectTable(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			oldRoom, _ := f.hub.GetRoom(f.matchUUID)
			if hasPiece(lastMapFullState(t, bc).Pieces, statusVictimPieceID) == visible {
				t.Fatal("wrong sight before leaving")
			}
			_ = observer.Close()
			if !mc.await(game.MsgTypePlayerLeft, 2*time.Second) {
				t.Fatal("observer did not leave before wall change")
			}

			changeSightDoor(t, master, kind)
			req := skillRequest(10, f.victimID)
			req["public"] = true
			sendRequestSkillTest(t, master, req)
			chatBarrier(t, master, mc, pc)
			m := lastSkillTestUpdate(t, "master", mc)
			assertTestCharacters(t, "owner", lastSkillTestUpdate(t, "owner", pc), f.victimID)
			writes := store.snapshot()
			if len(writes) != 1 || len(writes[0].batches) != 1 || len(writes[0].batches[0].Checks) != 1 {
				t.Fatal("missing public check at request time")
			}
			var readers []uuid.UUID
			for _, v := range writes[0].batches[0].Checks[0].Viewers {
				readers = append(readers, v.PlayerID)
			}
			if !slices.Contains(readers, f.playerUUID) || slices.Contains(readers, f.bystanderUUID) != visible {
				t.Errorf("saved readers %v, expected owner and observer only if visible=%t", readers, visible)
			}

			_, back, board, state := f.reconnectSight(t, observer, f.bystanderUUID)
			if current, ok := f.hub.GetRoom(f.matchUUID); !ok || oldRoom != current {
				t.Fatal("observer returned to a different room")
			}
			if hasPiece(board.Pieces, statusVictimPieceID) != visible || barsCarry(state.Bars, f.victimID) != visible ||
				!hasWall(board.Walls, "back-wall") || hasWall(board.Walls, "far-wall") {
				t.Errorf("stale reconnect map or bars, pieces %+v walls %+v", board.Pieces, board.Walls)
			}
			testID := m.Batch.Tests[0].ID
			raw := findMessage(t, back.snapshotMessages(), game.MsgTypeMatchFullState).Payload
			if bytes.Contains(raw, []byte(testID.String())) != visible || bytes.Contains(raw, []byte(f.victimID.String())) != visible {
				t.Errorf("reconnect used stale readers, want visible=%t", visible)
			}
			sendRollSkillTest(t, player, testID)
			awaitSkillTestCount(t, "master", mc, 2)
			awaitSkillTestCount(t, "owner", pc, 2)
			chatBarrier(t, master, mc, pc, back)
			if visible {
				assertTestCharacters(t, "observer", lastSkillTestUpdate(t, "observer", back), f.victimID)
			} else {
				assertSkillTestCount(t, "observer", back, 0)
			}
		})
	}
}

func TestWallSightBlowRestoresMapAtClose(t *testing.T) {
	f := newStatusFixture(t)
	seedSightDoor(t, f, false)
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer master.Close()   //nolint:errcheck
	defer player.Close()   //nolint:errcheck
	defer observer.Close() //nolint:errcheck
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID, "targetId": []uuid.UUID{doorID}, "attack": map[string]any{},
	})
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("wall attack did not enter the queue")
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	if hasPiece(lastMapFullState(t, bc).Pieces, statusNPCPieceID) || bc.count(game.MsgTypeWallHpChanged) != 0 {
		t.Fatal("door fell before turn close")
	}
	start := len(bc.snapshotMessages())
	closeTurnAndWait(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	hp := firstIndexAfter(bc, game.MsgTypeWallHpChanged, start)
	board := firstIndexAfter(bc, game.MsgTypeMapFullState, start)
	end := firstIndexAfter(bc, game.MsgTypeTurnClosed, start)
	if hp < 0 || board <= hp || end <= board || !hasPiece(lastMapFullState(t, bc).Pieces, statusNPCPieceID) {
		t.Errorf("expected wall damage, map with NPC, turn close, got %v", messageTypes(bc.snapshotMessages()[start:]))
	}
	for _, m := range lastClose(t, f).Memories {
		if m.PlayerID == f.bystanderUUID && m.Has(fog.FeatureWall, "back-wall") {
			return
		}
	}
	t.Error("turn close did not persist the newly seen wall")
}

// O PJ abre a porta para uma sala sem peças. Só ele descobre a parede do fundo.
// O observador, do outro lado dessa parede, nunca vê a porta.
func TestWallSightNewWallOnlyForAffectedPlayer(t *testing.T) {
	f := newCombatFixture(t, withBystander)
	door := moveBoardWall
	door.ID, door.WallType = doorID.String(), mapentity.WallTypeDoor
	back := moveBoardWall
	back.P1[0], back.P2[0] = 320, 320
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 10, 4),
		squarePiece(bystanderPieceID, f.bystanderID, 1, 4),
	}, []mapentity.WallSegment{door, back})
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer master.Close()   //nolint:errcheck
	defer player.Close()   //nolint:errcheck
	defer observer.Close() //nolint:errcheck
	if hasWall(lastMapFullState(t, pc).Walls, back.ID) || hasWall(lastMapFullState(t, bc).Walls, door.ID) {
		t.Fatal("each player should see only the nearest wall")
	}
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID, "targetId": []uuid.UUID{doorID}, "interact": map[string]any{"kind": "open"},
	})
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("door interaction did not enter the queue")
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	if pc.count(game.MsgTypeMapFullState) != 2 || !hasWall(lastMapFullState(t, pc).Walls, back.ID) {
		t.Error("player did not discover the back wall at turn opening")
	}
	if bc.count(game.MsgTypeMapFullState) != 1 || bc.count(game.MsgTypeVisibilityUpdated) != 1 {
		t.Error("observer should only receive the polygons")
	}
	before := pc.count(game.MsgTypeMapFullState)
	changeSightDoor(t, master, "lock")
	chatBarrier(t, master, mc, pc, bc)
	if pc.count(game.MsgTypeVisibilityUpdated) != 2 || pc.count(game.MsgTypeMapFullState) != before {
		t.Error("a lock must preserve visibility_updated without another map")
	}
	closeTurnAndWait(t, master, mc)
}
