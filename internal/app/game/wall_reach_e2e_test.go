package game_test

// A character's hand on a wall (enqueue_action with interact) needs the wall within reach, and
// only the master locks, unlocks or reveals. The move check measures in LOCAL grid space, the
// space walls live in — on a rotated grid the transformed centers it used to read sat elsewhere.

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
)

// reachDoorID is a UUID: targetId travels as one.
const reachDoorID = "7d0c0a3e-6f0b-4c1e-9a43-1f2d3c4b5a69"

// reachDoor is a one-cell door on the horizontal edge between (3,4) and (3,5) of the 64px grid.
func reachDoor(locked bool) mapentity.WallSegment {
	return mapentity.WallSegment{
		ID: reachDoorID, P1: [2]float64{192, 320}, P2: [2]float64{256, 320},
		WallType: mapentity.WallTypeDoor, Material: mapentity.WallMaterialWood,
		Move: true, Direction: mapentity.WallDirectionBoth, Locked: locked, HP: 10, MaxHP: 10,
	}
}

func TestE2E_WallInteract_Reach(t *testing.T) {
	const tooFar = "A parede está fora de alcance."
	cases := []struct {
		name        string
		at          [2]int
		noPiece     bool
		move        *[3]int
		kind        string
		wantCode    string // "" = accepted
		wantMessage string
	}{
		{name: "open from afar is out of reach", at: [2]int{3, 0}, kind: "open", wantCode: "out_of_reach", wantMessage: tooFar},
		{name: "open without a piece", noPiece: true, kind: "open", wantCode: "out_of_reach", wantMessage: "O personagem precisa de uma peça no mapa."},
		{name: "open while touching the door is accepted", at: [2]int{3, 4}, kind: "open"},
		{name: "open from the far side, touching it, is accepted", at: [2]int{3, 5}, kind: "open"},
		{name: "open after walking up to the door is accepted", at: [2]int{3, 0}, move: &[3]int{3, 4, 0}, kind: "open"},
		{name: "walking somewhere that does not touch the door is out of reach", at: [2]int{3, 0}, move: &[3]int{3, 2, 0}, kind: "open", wantCode: "out_of_reach", wantMessage: tooFar},
		{name: "lockpick from afar is out of reach", at: [2]int{3, 0}, kind: "lockpick", wantCode: "out_of_reach", wantMessage: tooFar},
		{name: "a character never locks", at: [2]int{3, 4}, kind: "lock", wantCode: "invalid_action"},
		{name: "a character never unlocks", at: [2]int{3, 4}, kind: "unlock", wantCode: "invalid_action"},
		{name: "an unknown kind is refused", at: [2]int{3, 4}, kind: "smash", wantCode: "invalid_action"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t)
			var pieces []mapentity.Piece
			if !tc.noPiece {
				pieces = []mapentity.Piece{squarePiece("p-attacker", f.attackerID, tc.at[0], tc.at[1])}
			}
			seedGeomBoard(t, f, squareGeomGrid, pieces, []mapentity.WallSegment{reachDoor(false)})
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			masterMsgs, playerMsgs := collectFrom(master), collectFrom(player)
			if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("the master never got the board — the fixture never started")
			}

			board := lastMapFullState(t, masterMsgs)
			state, _ := fullStateFrom(t, "master", masterMsgs)
			payload := map[string]any{
				"actorId":  f.attackerID.String(),
				"targetId": []string{reachDoorID},
				"interact": map[string]any{"kind": tc.kind},
			}
			if tc.move != nil {
				payload["move"] = map[string]any{"category": string(enum.Dash), "position": *tc.move}
			}
			sendWS(t, player, "enqueue_action", payload)
			if tc.wantCode == "" {
				refutesErrorAfter(t, playerMsgs, "out_of_reach", game.MsgTypeActionEnqueued, 2*time.Second)
				return
			}
			refusal := awaitErrorWithCode(t, playerMsgs, tc.wantCode, 2*time.Second)
			if tc.wantMessage == "" {
				return
			}
			if refusal.Message != tc.wantMessage {
				t.Errorf("got %q, want %q", refusal.Message, tc.wantMessage)
			}
			chatBarrier(t, player, playerMsgs, masterMsgs)
			if playerMsgs.count(game.MsgTypeActionEnqueued) != 0 || masterMsgs.count(game.MsgTypeActionQueued) != 0 {
				t.Error("refused interaction announced as queued")
			}
			_, _, afterBoard, after := f.reconnectSight(t, master, f.masterUUID)
			if len(after.Queue) != 0 || !reflect.DeepEqual(after.Bars, state.Bars) {
				t.Errorf("refusal changed queue or bars: %+v, %+v", after.Queue, after.Bars)
			}
			if !reflect.DeepEqual(afterBoard.Walls, board.Walls) || !reflect.DeepEqual(afterBoard.Pieces, board.Pieces) {
				t.Errorf("refusal changed board: %+v", afterBoard)
			}
		})
	}
}

func TestE2E_WallInteract_AttackNeedsNoReach(t *testing.T) {
	f := newCombatFixture(t)
	seedGeomBoard(t, f, squareGeomGrid,
		[]mapentity.Piece{squarePiece("p-attacker", f.attackerID, 3, 0)},
		[]mapentity.WallSegment{reachDoor(false)})
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	playerMsgs := collectFrom(player)
	if !collectFrom(master).await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board — the fixture never started")
	}
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID.String(), "targetId": []string{reachDoorID}, "attack": map[string]any{},
	})
	refutesErrorAfter(t, playerMsgs, "out_of_reach", game.MsgTypeActionEnqueued, 2*time.Second)
}

// awaitWallState waits for a wall_state_changed of this wall and returns it.
func awaitWallState(t *testing.T, c *collector, wallID string, d time.Duration) game.WallStateChangedPayload {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		for _, m := range c.snapshotMessages() {
			if m.Type != game.MsgTypeWallStateChanged {
				continue
			}
			var p game.WallStateChangedPayload
			if err := json.Unmarshal(m.Payload, &p); err == nil && p.WallID == wallID {
				return p
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("never saw wall_state_changed for %s", wallID)
	return game.WallStateChangedPayload{}
}

func TestE2E_MasterLocksAndUnlocksADoor(t *testing.T) {
	for _, tc := range []struct {
		kind       string
		startLock  bool
		wantLocked bool
	}{
		{kind: "lock", startLock: false, wantLocked: true},
		{kind: "unlock", startLock: true, wantLocked: false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := newCombatFixture(t)
			seedGeomBoard(t, f, squareGeomGrid,
				[]mapentity.Piece{squarePiece("p-attacker", f.attackerID, 3, 4)},
				[]mapentity.WallSegment{reachDoor(tc.startLock)})
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			masterMsgs := collectFrom(master)
			if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("the master never got the board — the fixture never started")
			}
			sendWS(t, master, "enqueue_master_action", map[string]any{
				"targetIds": []string{reachDoorID}, "interact": map[string]any{"kind": tc.kind},
			})
			got := awaitWallState(t, masterMsgs, reachDoorID, 2*time.Second)
			if got.Locked != tc.wantLocked || got.Open {
				t.Errorf("got locked=%v open=%v, want locked=%v open=false", got.Locked, got.Open, tc.wantLocked)
			}
		})
	}
}

// On a grid rotated 90°, the transformed center of (4,4) sits nowhere near the local one. A
// wall between the LOCAL centers of (4,4) and (5,4) must block the Dash between them.
func TestE2E_MoveWallCheck_RotatedGridMeasuresInLocalSpace(t *testing.T) {
	f := newCombatFixture(t)
	rotated := squareGeomGrid
	rotated.Rotation = 90
	fx, fy := mapservice.SlotCenterToLocal(4, 4, rotated)
	tx, ty := mapservice.SlotCenterToLocal(5, 4, rotated)
	wall := bandWall("band", (fx+tx)/2, (fy+ty)/2, rotated.CellSize)
	seedGeomBoard(t, f, rotated,
		[]mapentity.Piece{squarePiece("p-attacker", f.attackerID, 4, 4)},
		[]mapentity.WallSegment{wall})
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	playerMsgs := collectFrom(player)
	if !collectFrom(master).await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board — the fixture never started")
	}
	sendGeomDash(t, player, f.attackerID, [3]int{4, 4, 0}, [3]int{5, 4, 0})
	awaitErrorWithCode(t, playerMsgs, "move_blocked", 2*time.Second)
}

// The master's hand brings a wall down — the indestructible included (an earthquake is not an
// attack). The table hears it as HP news: hp 0, destroyed.
func TestE2E_MasterDestroysAWall(t *testing.T) {
	f := newCombatFixture(t)
	solid := reachDoor(false)
	solid.WallType = mapentity.WallTypeWall
	solid.HP, solid.MaxHP = 0, 0
	seedGeomBoard(t, f, squareGeomGrid,
		[]mapentity.Piece{squarePiece("p-attacker", f.attackerID, 3, 4)},
		[]mapentity.WallSegment{solid})
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board — the fixture never started")
	}
	sendWS(t, master, "enqueue_master_action", map[string]any{
		"targetIds": []string{reachDoorID}, "interact": map[string]any{"kind": "destroy"},
	})
	got := awaitWallHp(t, masterMsgs, reachDoorID, 2*time.Second)
	if !got.Destroyed || got.HP != 0 {
		t.Errorf("got %+v, want destroyed with hp 0", got)
	}
}

// The live history refetches on master_action_recorded, which leaves only after the row is
// written — the board news alone went out before the insert and the refetch missed it. It
// reaches whoever can read the record (Record.ProjectFor): the master always, and the player
// standing beside the door, who saw it come down. (Until IsWallSeen, the wall's midpoint sat on
// the edge of that player's own sight polygon and they read as not having seen it.)
func TestE2E_AMasterActionOutsideATurnAnnouncesItsRecord(t *testing.T) {
	f := newCombatFixture(t)
	seedGeomBoard(t, f, squareGeomGrid,
		[]mapentity.Piece{squarePiece("p-attacker", f.attackerID, 3, 4)},
		[]mapentity.WallSegment{reachDoor(false)})
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)
	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board — the fixture never started")
	}
	sendWS(t, master, "enqueue_master_action", map[string]any{
		"targetIds": []string{reachDoorID}, "interact": map[string]any{"kind": "destroy"},
	})
	if !masterMsgs.await(game.MsgTypeMasterActionRecorded, 2*time.Second) {
		t.Fatal("the master got no master_action_recorded after the destroy")
	}
	rec := f.masterActions.await(t, 1, 2*time.Second)[0]
	if _, saw := rec.Views[f.playerUUID]; !saw {
		t.Fatal("the player beside the door has no view of its destruction")
	}
	if !playerMsgs.await(game.MsgTypeWallHpChanged, 2*time.Second) {
		t.Error("the player beside the door got no wall_hp_changed")
	}
	if !playerMsgs.await(game.MsgTypeMasterActionRecorded, 2*time.Second) {
		t.Error("the player who saw the wall got no master_action_recorded")
	}
}

func awaitWallHp(t *testing.T, c *collector, wallID string, d time.Duration) game.WallHpChangedPayload {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		for _, m := range c.snapshotMessages() {
			if m.Type != game.MsgTypeWallHpChanged {
				continue
			}
			var p game.WallHpChangedPayload
			if err := json.Unmarshal(m.Payload, &p); err == nil && p.WallID == wallID {
				return p
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("never saw wall_hp_changed for %s", wallID)
	return game.WallHpChangedPayload{}
}

// A blow on a wall lands with the blows on characters — at the close. While the turn is open the
// master reads it in the resolution (walls[]); the board only changes when the turn closes. The
// master's "no skill measures the damage" reaches the wall too.
func TestE2E_WallBlowLandsAtTheClose(t *testing.T) {
	f := newCombatFixture(t)
	door := reachDoor(false)
	door.HP, door.MaxHP, door.Resistance = 1000, 1000, 0
	seedGeomBoard(t, f, squareGeomGrid,
		[]mapentity.Piece{squarePiece("p-attacker", f.attackerID, 3, 0)},
		[]mapentity.WallSegment{door})
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	if !mc.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board — the fixture never started")
	}
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID.String(), "targetId": []string{reachDoorID}, "attack": map[string]any{},
	})
	if !pc.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the attack was never enqueued")
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("no resolution for the opened turn")
	}
	res := lastResolutionUpdated(t, mc)
	if len(res.Walls) != 1 || res.Walls[0].WallID != reachDoorID || res.Walls[0].Kind != "attack" {
		t.Fatalf("walls = %+v, want the door's attack result", res.Walls)
	}
	if res.Walls[0].HP != 1000-res.Walls[0].EffectiveDamage {
		t.Errorf("projected hp %d, want 1000 - %d", res.Walls[0].HP, res.Walls[0].EffectiveDamage)
	}
	if mc.count(game.MsgTypeWallHpChanged) != 0 {
		t.Fatal("the wall changed when the turn opened — the blow lands at the close")
	}

	if res.DamageSkill != "Force" {
		t.Fatalf("damageSkill = %q, want Force", res.DamageSkill)
	}
	edited := res

	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	got := awaitWallHp(t, mc, reachDoorID, 2*time.Second)
	if got.HP != 1000-edited.Walls[0].EffectiveDamage {
		t.Errorf("hp after close = %d, want %d", got.HP, 1000-edited.Walls[0].EffectiveDamage)
	}
}

// A interação já estava na fila quando o golpe caiu. A abertura tem de ler a
// porta que o turno anterior deixou, mesmo se um só comando faz as duas coisas.
func TestE2E_QueuedDoorInteractionAfterBlow(t *testing.T) {
	for _, command := range []string{"open_next_action", "pull_action", "close_turn"} {
		for _, tc := range []struct {
			name, kind    string
			hp, remaining int
		}{
			{"destroyed", "close", 1, 0},
			{"damaged", "close", 100, 68},
			{"toggle", "toggle", 100, 68},
		} {
			t.Run(command+"/"+tc.name, func(t *testing.T) {
				checkDoorInteractionAfterBlow(t, command, tc.kind, tc.hp, tc.remaining)
			})
		}
	}
}

func checkDoorInteractionAfterBlow(t *testing.T, command, kind string, hp, remaining int) {
	f := newCombatFixture(t, withBystander)
	door := reachDoor(false)
	door.Open, door.HP, door.MaxHP = true, hp, hp
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{
		squarePiece("attacker", f.attackerID, 3, 5),
		squarePiece("walker", f.bystanderID, 3, 4),
	}, []mapentity.WallSegment{door})
	master, attacker, walker, mc, ac, wc := f.connectTable(t)
	defer master.Close()   //nolint:errcheck
	defer attacker.Close() //nolint:errcheck
	defer walker.Close()   //nolint:errcheck

	sendWS(t, attacker, "enqueue_action", map[string]any{
		"actorId": f.attackerID, "targetId": []string{door.ID}, "attack": map[string]any{},
	})
	if !ac.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("attack not enqueued")
	}
	openNext(t, master, mc)
	sendWS(t, walker, "enqueue_action", map[string]any{
		"actorId": f.bystanderID, "targetId": []string{door.ID}, "interact": map[string]any{"kind": kind},
	})
	if !wc.await(game.MsgTypeActionEnqueued, 2*time.Second) || !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal("interaction not enqueued")
	}
	id := lastActionQueuedID(t, mc)
	switch command {
	case "pull_action":
		sendWS(t, master, command, game.PullActionPayload{ActionID: id})
	case "close_turn":
		sendWS(t, master, command, game.CloseTurnPayload{Confirm: true})
		openNext(t, master, mc)
	default:
		openNext(t, master, mc)
	}
	chatBarrier(t, master, mc, wc)
	opened := lastTurnOpened(t, mc)
	preview := lastResolutionUpdated(t, mc)
	if opened.ActionID != id || preview.TurnID != opened.TurnID || preview.IsSettled {
		t.Fatal("missing preview of the queued interaction")
	}
	destroyed := remaining == 0
	if notice := awaitWallHp(t, mc, door.ID, 2*time.Second); notice.HP != remaining || notice.Destroyed != destroyed {
		t.Fatalf("wrong damage notice: %+v", notice)
	}
	first := lastClose(t, f)
	if first.Board == nil || len(first.Board.Walls) != 1 || first.Board.Walls[0].HP != remaining || (!destroyed && !first.Board.Walls[0].Open) {
		t.Fatalf("first close must save the blow alone: %+v", first.Board)
	}
	if destroyed {
		if len(preview.Walls) != 0 || mc.count(game.MsgTypeWallStateChanged) != 0 || wc.count(game.MsgTypeWallStateChanged) != 0 {
			t.Errorf("interaction on rubble: %+v", preview.Walls)
		}
	} else if len(preview.Walls) != 1 || preview.Walls[0].HP != remaining || preview.Walls[0].Open || wc.count(game.MsgTypeWallStateChanged) != 1 {
		t.Errorf("expected a closed damaged door: %+v", preview.Walls)
	}

	walker, wc, board, _ := f.reconnectSight(t, walker, f.bystanderUUID)
	if len(board.Walls) != 1 || board.Walls[0].HP != remaining || board.Walls[0].Destroyed != destroyed || (!destroyed && board.Walls[0].Open) {
		t.Errorf("reconnect: %+v", board.Walls)
	}
	sendWS(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
	if !awaitCount(mc, game.MsgTypeTurnClosed, 2, 2*time.Second) {
		t.Fatal("interaction did not close")
	}
	second := lastClose(t, f)
	if second.Board == nil || len(second.Board.Walls) != 1 || second.Board.Walls[0].HP != remaining || second.Board.Walls[0].Destroyed != destroyed || (!destroyed && second.Board.Walls[0].Open) {
		t.Fatalf("interaction changed door state: %+v", second.Board)
	}
	if second.Resolution == nil || len(second.Resolution.WallResults) != len(preview.Walls) {
		t.Errorf("saved interaction disagrees with preview: %+v", second.Resolution)
	} else if len(second.Resolution.WallResults) > 0 && second.Resolution.WallResults[0].UpdatedWall != second.Board.Walls[0] {
		t.Errorf("saved interaction disagrees with board: %+v", second.Resolution.WallResults)
	}
	chatBarrier(t, master, mc, ac, wc)
	checkSettledDoor(t, preview, mc, ac, wc)
	sendGeomDash(t, walker, f.bystanderID, [3]int{3, 4}, [3]int{3, 5})
	chatBarrier(t, walker, wc)
	if destroyed && wc.count(game.MsgTypeActionEnqueued) != 1 {
		t.Errorf("rubble blocked movement: %v", errorCodes(t, wc))
	}
	if !destroyed {
		awaitErrorWithCode(t, wc, "move_blocked", 2*time.Second)
	}
}

func checkSettledDoor(t *testing.T, preview game.ResolutionUpdatedPayload, readers ...*collector) {
	t.Helper()
	for _, c := range readers {
		settled := lastResolutionUpdated(t, c)
		if !settled.IsSettled || settled.TurnID != preview.TurnID || !slices.Equal(settled.Walls, preview.Walls) {
			t.Errorf("settled interaction %+v, opening left %+v", settled.Walls, preview.Walls)
		}
	}
}

// A interação conta o que a abertura fez, mesmo se o mestre já mudou a porta outra vez.
func TestE2E_ToggleFromClosedKeepsOpeningOnReconnectAndSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, masterAction string
		open, destroyed    bool
	}{
		{"stays open", "", true, false},
		{"master closes later", "close", false, false},
		{"master destroys later", "destroy", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t)
			door := reachDoor(false)
			seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{
				squarePiece("attacker", f.attackerID, 3, 4),
			}, []mapentity.WallSegment{door})
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			mc, pc := collectFrom(master), collectFrom(player)
			if !mc.await(game.MsgTypeMapFullState, 2*time.Second) || !pc.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("missing initial board")
			}
			sendWS(t, player, "enqueue_action", map[string]any{
				"actorId": f.attackerID, "targetId": []string{door.ID}, "interact": map[string]any{"kind": "toggle"},
			})
			if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatal("interaction not enqueued")
			}
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc)
			preview := lastResolutionUpdated(t, mc)
			if preview.IsSettled || len(preview.Walls) != 1 || !preview.Walls[0].Open || preview.Walls[0].Failure != "" {
				t.Fatalf("toggle did not open door: %+v", preview.Walls)
			}
			if tc.masterAction != "" {
				sendWS(t, master, "enqueue_master_action", map[string]any{
					"targetIds": []string{door.ID}, "interact": map[string]any{"kind": tc.masterAction},
				})
				chatBarrier(t, master, mc, pc)
			}

			master, mc, board, state := f.reconnectSight(t, master, f.masterUUID)
			if len(board.Walls) != 1 || board.Walls[0].Open != tc.open || board.Walls[0].Destroyed != tc.destroyed {
				t.Fatalf("master reconnect board: %+v", board.Walls)
			}
			if state.Resolution == nil || !slices.Equal(state.Resolution.Walls, preview.Walls) {
				t.Errorf("reconnected resolution differs from opening: %+v", state.Resolution)
			}
			sendWS(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
			chatBarrier(t, master, mc, pc)
			checkSettledDoor(t, preview, mc, pc)
			saved := lastClose(t, f)
			if saved.Board == nil || len(saved.Board.Walls) != 1 || saved.Board.Walls[0].Open != tc.open || saved.Board.Walls[0].Destroyed != tc.destroyed {
				t.Errorf("saved board: %+v", saved.Board)
			}
			door.Open = true
			if saved.Resolution == nil || len(saved.Resolution.WallResults) != 1 || saved.Resolution.WallResults[0].UpdatedWall != door {
				t.Errorf("saved resolution differs from opening: %+v", saved.Resolution)
			}
		})
	}
}
