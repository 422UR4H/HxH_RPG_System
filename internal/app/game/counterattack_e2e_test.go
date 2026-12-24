package game_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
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
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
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
					if len(reactions) != 2 || !reactions[0].StrikeSuspended || !reactions[1].StrikeSuspended || reactions[1].ReactToID != reactions[0].GetID() {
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
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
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

func TestCounterattackDefenseEscapeAtClose(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.victimID, 4, 4)}, nil)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: &game.AttackPayload{}})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	rid := lastReactionAttached(t, pc).ReactionID
	sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: rid})
	if !mc.await(game.MsgTypeReactionOpened, 2*time.Second) {
		t.Fatal(errorCodes(t, mc))
	}
	sendWS(t, master, "edit_action", game.EditActionPayload{ActionID: rid, Conditions: []game.ConditionEditPayload{{Field: "hit", Modifier: 1000}}})
	if !mc.await(game.MsgTypeActionEdited, 2*time.Second) {
		t.Fatal(errorCodes(t, mc))
	}
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.attackerID, ReactToID: rid, ReactionKind: "escape", Dodge: &game.DodgePayload{}, Move: &game.MovePayload{Category: "Dash", From: [3]int{3, 4}, Position: [3]int{1, 4}}})
	if !awaitCount(pc, game.MsgTypeReactionAttached, 2, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	answer := lastReactionAttached(t, pc).ReactionID
	sendWS(t, master, "close_turn", game.CloseTurnPayload{})
	if !mc.await(game.MsgTypeCloseTurnRefused, 2*time.Second) {
		t.Fatal("missing narration gate")
	}
	pending := lastOf[game.CloseTurnRefusedPayload](t, mc, game.MsgTypeCloseTurnRefused).PendingReactions
	if len(pending) != 1 || pending[0].ReactToID != rid || pending[0].ReactionID != answer {
		t.Fatalf("pending defense %+v", pending)
	}
	pos := [3]int{2, 4}
	f.chooseLanding(t, master, mc, answer, &pos)
	if mc.count(game.MsgTypePieceMoved) != 0 {
		t.Fatal("landed before close")
	}
	sendWS(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) || mc.count(game.MsgTypePieceMoved) != 1 {
		t.Fatalf("missing landing %v", messageTypes(mc.snapshotMessages()))
	}
	var moved game.PieceMovedPayload
	if err := json.Unmarshal(findMessage(t, mc.snapshotMessages(), game.MsgTypePieceMoved).Payload, &moved); err != nil {
		t.Fatal(err)
	}
	if moved.PieceID != attackerPieceID || moved.Slot.Col == nil || moved.Slot.Row == nil || *moved.Slot.Col != 2 || *moved.Slot.Row != 4 {
		t.Fatalf("wrong landing: %+v", moved)
	}
}

type optionView struct {
	ActorID, ReactToID, ReactionID  uuid.UUID
	Kinds                           []string
	ReactionKind                    string
	Suspended                       bool
	MeleeReachable, RangedReachable *bool
	Attack                          *game.AttackPayload
	Repel                           *game.RepelPayload
	ChargePoints                    int
	GrabResistance                  []string
}

func optionsIn(t *testing.T, raw map[string]json.RawMessage) []optionView {
	t.Helper()
	data := raw["reactionOptions"]
	var opts []optionView
	if err := json.Unmarshal(data, &opts); err != nil || opts == nil {
		t.Fatalf("reactionOptions %s: %v", data, err)
	}
	for _, field := range []string{"attempts", "result", "condition", "total", "consumedActionIds", "dice", "chargeBonus"} {
		if strings.Contains(string(data), field) {
			t.Fatalf("%s in %s", field, data)
		}
	}
	return opts
}

func TestCounterattackRoundTrip(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.victimID, 4, 4)}, nil)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	for _, c := range []*collector{mc, pc} {
		opts := optionsIn(t, rawLast(t, "opening", c, game.MsgTypeTurnOpened))
		if len(opts) != 1 || opts[0].ActorID != f.victimID || opts[0].ReactToID != m.ActionID || !slices.Contains(opts[0].Kinds, "counterattack") || slices.Contains(opts[0].Kinds, "repel") || opts[0].Attack == nil {
			t.Fatalf("opening %+v", opts)
		}
	}
	if len(optionsIn(t, rawLast(t, "third", bc, game.MsgTypeTurnOpened))) != 0 {
		t.Fatal("third got options")
	}
	updates := func(c *collector) []optionView {
		return optionsIn(t, rawLast(t, "update", c, "reaction_options_updated"))
	}
	sendMasterMove(t, master, f.victimID, [3]int{8, 8})
	chatBarrier(t, master, mc, pc, bc)
	if opts := updates(pc); len(opts) != 1 || opts[0].MeleeReachable == nil || *opts[0].MeleeReachable || opts[0].RangedReachable == nil || !*opts[0].RangedReachable {
		t.Fatalf("reach %+v", opts)
	}
	sendMasterMove(t, master, f.victimID, [3]int{4, 4})
	chatBarrier(t, master, mc, pc, bc)
	enqueueChainAttack(t, player, f.victimID, f.attackerID, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 1}}})
	if !awaitCount(pc, game.MsgTypeActionEnqueued, 2, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	chatBarrier(t, player, mc, pc, bc)
	opts := updates(pc)
	if len(opts) != 1 || opts[0].MeleeReachable == nil || !*opts[0].MeleeReachable || opts[0].ChargePoints != 1 || opts[0].Attack == nil || opts[0].Attack.Weapon == nil || *opts[0].Attack.Weapon != "Sword" {
		t.Fatalf("queue %+v", opts)
	}
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: opts[0].Attack})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	rid := lastReactionAttached(t, pc).ReactionID
	sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: rid})
	chatBarrier(t, master, mc, pc, bc)
	opts = updates(pc)
	if len(opts) != 2 || opts[1].ReactToID != rid || opts[1].ActorID != f.attackerID || slices.Contains(opts[1].Kinds, "repel") || slices.Contains(opts[1].Kinds, "closedDodge") || !slices.Contains(opts[1].Kinds, "closedEscape") {
		t.Fatalf("defense %+v", opts)
	}
	sendWS(t, player, "configuring_reaction", map[string]any{"actorId": f.attackerID, "reactToId": rid, "configuring": true})
	if !mc.await(game.MsgTypeReactionConfiguring, 2*time.Second) || !strings.Contains(string(rawLast(t, "card", mc, game.MsgTypeReactionConfiguring)["reactToId"]), rid.String()) {
		t.Fatal("missing parent", errorCodes(t, pc))
	}
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.attackerID, ReactToID: rid, ReactionKind: "nothing"})
	if !awaitCount(pc, game.MsgTypeReactionAttached, 2, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	answer := lastReactionAttached(t, pc).ReactionID
	conn, _, raw := reconnectFullState(t, "owner", player, f.server.URL, f.playerUUID, f.matchUUID)
	defer conn.Close() //nolint:errcheck
	opts = optionsIn(t, raw)
	if len(opts) != 2 || opts[1].ReactionID != answer || len(opts[1].Kinds) != 0 || opts[1].Suspended {
		t.Fatalf("rejoined %+v", opts)
	}
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "breaks": "no"})
	chatBarrier(t, master, mc, bc)
	conn2, _, raw := reconnectFullState(t, "owner", conn, f.server.URL, f.playerUUID, f.matchUUID)
	defer conn2.Close() //nolint:errcheck
	opts = optionsIn(t, raw)
	if len(opts) != 2 || opts[0].ReactionID != rid || opts[0].ReactionKind != "repel" || opts[0].Repel == nil || opts[1].ReactionID != answer || !opts[1].Suspended {
		t.Fatalf("after edit %+v", opts)
	}
	if bc.count("reaction_options_updated") != 0 {
		t.Fatal("third got private updates")
	}
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "breaks": "yes"})
	chatBarrier(t, master, mc, bc)
	closeTurnAndWait(t, master, mc)
	chatBarrier(t, master, mc, bc)
	for _, c := range []*collector{mc, bc} {
		result := string(rawLast(t, "settled", c, game.MsgTypeResolutionUpdate)["counterattacks"])
		if !strings.Contains(result, rid.String()) || !strings.Contains(result, answer.String()) || strings.Contains(result, "hitTotal") != (c == mc) {
			t.Fatalf("settled %s", result)
		}
	}
}

func TestCounterattackRoundTripHiddenReference(t *testing.T) {
	h := newHiddenTable(t)
	h.hide(t, h.f.npcID, nil)
	h.openNPCAttack(t)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	parent := lastTurnOpened(t, h.mc).ActionID
	opts := optionsIn(t, rawLast(t, "owner", h.pc, "reaction_options_updated"))
	if len(opts) != 1 || opts[0].ReactToID == parent || opts[0].ReactToID == uuid.Nil || opts[0].MeleeReachable != nil || opts[0].RangedReachable != nil {
		t.Fatalf("hidden %+v", opts)
	}
	p := game.ActionPayload{ActorID: h.f.attackerID, ReactToID: opts[0].ReactToID, ReactionKind: "nothing"}
	sendWS(t, h.player, "attach_reaction", p)
	awaitErrorWithCode(t, h.pc, "game_error", 2*time.Second)
	p.ActorID = h.f.victimID
	sendWS(t, h.player, "attach_reaction", p)
	if !h.pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, h.pc))
	}
	if len(rawLast(t, "owner", h.pc, game.MsgTypeReactionAttached)["reactToId"]) != 0 {
		t.Fatal("hidden parent in acknowledgement")
	}
	sendWS(t, h.player, "attach_reaction", p)
	chatBarrier(t, h.player, h.mc, h.pc, h.bc)
	if len(errorCodes(t, h.pc)) != 2 || h.pc.count(game.MsgTypeReactionAttached) != 1 {
		t.Fatal("stale reference accepted")
	}
}

func TestCounterattackRoundTripHiddenStrike(t *testing.T) {
	f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.npcID, 4, 4)}, nil)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	h := hiddenTable{f: f, master: master, player: player, blind: blind, mc: mc, pc: pc, bc: bc}
	h.hide(t, f.npcID, nil)
	enqueueChainAttack(t, player, f.attackerID, f.npcID, map[string]any{"attack": map[string]any{"grab": "simple"}, "tests": chainTests("Acrobatics")})
	awaitChainCount(t, "master", mc, 1)
	m := lastChainUpdate(t, "master", mc)
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	opts := optionsIn(t, rawLast(t, "master", mc, "turn_opened"))
	if len(opts) != 1 || opts[0].ActorID != f.npcID || !slices.Equal(opts[0].GrabResistance, []string{"Force", "Sneak"}) {
		t.Fatalf("grab %+v", opts)
	}
	sendWS(t, master, "attach_reaction", game.ActionPayload{ActorID: f.npcID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: opts[0].Attack, GrabResistance: "Force"})
	if !mc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, mc))
	}
	rid := lastReactionAttached(t, mc).ReactionID
	chatBarrier(t, master, mc, pc, bc)
	if pc.count("reaction_options_updated") > 0 || bc.count("reaction_options_updated") > 0 {
		t.Fatal("unopened strike leaked")
	}
	sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: rid})
	chatBarrier(t, master, mc, pc, bc)
	opts = optionsIn(t, rawLast(t, "owner", pc, "reaction_options_updated"))
	if len(opts) != 1 || opts[0].ReactToID == rid || !slices.Contains(opts[0].Kinds, "escape") {
		t.Fatalf("hidden parent %+v", opts)
	}
	sendWS(t, player, "configuring_reaction", map[string]any{"actorId": f.attackerID, "reactToId": opts[0].ReactToID, "configuring": true})
	if !mc.await(game.MsgTypeReactionConfiguring, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "breaks": "no"})
	chatBarrier(t, master, mc, pc, bc)
	if opts = optionsIn(t, rawLast(t, "owner", pc, "reaction_options_updated")); len(opts) != 0 {
		t.Fatalf("stale choices %+v", opts)
	}
	if string(rawLast(t, "master", mc, "reaction_configuring")["configuring"]) != "false" {
		t.Fatal("stale card after conversion")
	}
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "breaks": "yes"})
	chatBarrier(t, master, mc, pc, bc)
	opts = optionsIn(t, rawLast(t, "owner", pc, "reaction_options_updated"))
	if len(opts) != 1 {
		t.Fatal("missing choice")
	}
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.attackerID, ReactToID: opts[0].ReactToID, ReactionKind: "nothing"})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	child := lastReactionAttached(t, pc).ReactionID
	sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: child})
	chatBarrier(t, master, mc, pc, bc)
	if !strings.Contains(string(rawLast(t, "master", mc, "reaction_opened")["reaction"]), rid.String()) {
		t.Fatal("master lost the link")
	}
	closeTurnAndWait(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	for _, c := range []*collector{pc, bc} {
		started := false
		for _, msg := range c.snapshotMessages() {
			if msg.Type == game.MsgTypeTurnOpened {
				started = true
			}
			if !started {
				continue
			}
			if strings.Contains(string(msg.Payload), rid.String()) || strings.Contains(string(msg.Payload), f.npcID.String()) {
				t.Fatalf("leaked in %s: %s", msg.Type, msg.Payload)
			}
		}
		if len(rawLast(t, "settled", c, "resolution_updated")["counterattacks"]) != 0 {
			t.Fatal("hidden strike in settlement")
		}
	}
}
