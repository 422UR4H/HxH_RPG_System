package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
)

func TestCounterattackChoice(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		grid                     mapentity.GridShape
		pos                      [2]int
		weapon                   string
		blocked, missing, accept bool
	}{
		{"square diagonal", squareGeomGrid, [2]int{4, 5}, "Sword", false, false, true},
		{"hex diagonal", hexGeomGrid, [2]int{4, 5}, "Sword", false, false, false},
		{"hex neighbor", hexGeomGrid, [2]int{4, 3}, "Sword", false, false, true},
		{"same cell", squareGeomGrid, [2]int{3, 4}, "Sword", false, false, true},
		{"long melee weapon", squareGeomGrid, [2]int{3, 6}, "Longspear", false, false, false},
		{"long range", squareGeomGrid, [2]int{3, 14}, "Bow", false, false, true},
		{"closed door", squareGeomGrid, [2]int{3, 14}, "Bow", true, false, false},
		{"melee blocked", squareGeomGrid, [2]int{3, 5}, "Sword", true, false, false},
		{"missing piece", squareGeomGrid, [2]int{3, 5}, "Bow", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			piece := squarePiece
			if tc.grid.Kind == mapentity.GridKindHex {
				piece = hexPiece
			}
			pieces := []mapentity.Piece{piece(attackerPieceID, f.attackerID, 3, 4)}
			if !tc.missing {
				pieces = append(pieces, piece(victimPieceID, f.victimID, tc.pos[0], tc.pos[1]))
			}
			var walls []mapentity.WallSegment
			if tc.blocked {
				walls = []mapentity.WallSegment{reachDoor(true)}
			}
			seedGeomBoard(t, f, tc.grid, pieces, walls)
			master, player, blind, mc, pc, bc := f.connectTable(t)
			defer master.Close()
			defer player.Close()
			defer blind.Close()
			m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
			chatBarrier(t, master, mc, pc, bc)
			f.setMargin(t, m, -10)
			openNext(t, master, mc)
			p := game.ActionPayload{ActorID: f.victimID, ReactToID: m.ActionID, ReactionKind: "counterattack"}
			sendWS(t, player, "attach_reaction", p)
			awaitErrorWithCode(t, pc, "invalid_action", 2*time.Second)
			p.Attack = &game.AttackPayload{Weapon: &tc.weapon}
			sendWS(t, player, "attach_reaction", p)
			if !tc.accept {
				awaitErrorWithCode(t, pc, "game_error", 2*time.Second)
				return
			}
			if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatalf("counterattack refused %v", errorCodes(t, pc))
			}
			if tc.name == "square diagonal" {
				sendMasterMove(t, master, f.victimID, [3]int{9, 9})
				chatBarrier(t, master, mc, pc, bc)
				f.inRoomLock(t, func() {
					reactions := f.session.GetActiveRound().CurrentTurn().GetReactions()
					if len(reactions) != 1 || !reactions[0].StrikeSuspended {
						t.Errorf("drag did not suspend strike: %+v", reactions)
					}
				})
			}
		})
	}
}

func TestCounterattackChoiceWithdrawsRushFromReaders(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.victimID, 4, 4)}, nil)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close()
	defer player.Close()
	defer blind.Close()
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	enqueueChainAttack(t, player, f.victimID, f.attackerID, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 1}}})
	if !awaitCount(pc, game.MsgTypeActionEnqueued, 2, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	sword := "Sword"
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &sword}})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	rid := lastReactionAttached(t, pc).ReactionID
	sendWS(t, master, "open_reaction", map[string]any{"reactionId": rid})
	if !mc.await(game.MsgTypeReactionOpened, 2*time.Second) {
		t.Fatal(errorCodes(t, mc))
	}
	chatBarrier(t, master, mc, pc, bc)
	assertRush := func(count int) {
		t.Helper()
		updates := chainUpdates(t, pc)
		for i := len(updates) - 1; i >= 0; i-- {
			if updates[i].ActionID == rid {
				if len(updates[i].Chain.Tests) != count {
					t.Fatalf("expected %d rush tests on owner, got %v", count, updates[i].Chain.Tests)
				}
				return
			}
		}
		t.Fatal("missing rush update")
	}
	assertRush(1)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "breaks": "no"})
	chatBarrier(t, master, mc, pc, bc)
	assertRush(0)
}
