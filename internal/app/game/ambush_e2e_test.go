package game_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
)

type ambushReport struct {
	ID, ActorID, ActionID, EffectID uuid.UUID
	Kind                            string
	Stealth                         *skilltestwire.MasterTest
	Visibility                      *game.StatusEffectVisibilityPayload
	Readings                        []struct {
		TargetID uuid.UUID
		Check    skilltestwire.MasterTest
		Grade    string
	}
}

// O NPC se esconde e o mestre edita a CD antes da ação seguinte.
// Tanto a Furtividade quanto a surpresa tiram 3 e 3. Sem ajuste há
// empate. Com +1 o alvo é surpreendido, embora sua passiva seja 11.
func prepareAmbush(t *testing.T, modifier int) (*hiddenTable, ambushReport) {
	t.Helper()
	f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.npcID, 3, 4), squarePiece(victimPieceID, f.victimID, 4, 4), squarePiece(bystanderPieceID, f.bystanderID, 4, 5)}, nil)
	return hideBeforeAmbush(t, f, modifier)
}

func hideBeforeAmbush(t *testing.T, f *combatFixture, modifier int) (*hiddenTable, ambushReport) {
	t.Helper()
	master, player, blind, mc, pc, bc := f.connectTable(t)
	h := &hiddenTable{f: f, master: master, player: player, blind: blind, mc: mc, pc: pc, bc: bc}
	t.Cleanup(func() { _ = master.Close(); _ = player.Close(); _ = blind.Close() })
	p := attemptPayload(f.npcID)
	p["stealth"] = true
	sendWS(t, master, "enqueue_action", p)
	h.openNext(t)
	first := lastOf[ambushReport](t, mc, game.MsgTypePerceptionUpdated)
	if first.Kind != "stealth" || first.Stealth == nil || first.Stealth.Outcome == nil || first.EffectID == uuid.Nil {
		t.Fatalf("initial stealth %+v", first)
	}
	sendWS(t, master, "edit_stealth", map[string]any{"attemptId": first.ID, "modifier": modifier})
	chatBarrier(t, master, mc, pc, bc)
	edited := lastOf[ambushReport](t, mc, game.MsgTypePerceptionUpdated)
	if mc.count(game.MsgTypePerceptionUpdated) != 2 || edited.ID != first.ID || edited.Stealth == nil || edited.Stealth.Outcome == nil ||
		edited.Stealth.Outcome.Total != first.Stealth.Outcome.Total+modifier || !slices.Equal(edited.Stealth.Outcome.Rolled, first.Stealth.Outcome.Rolled) {
		t.Fatalf("edited stealth %+v, errors %v", edited, errorCodes(t, mc))
	}
	return h, edited
}

func checkAmbush(t *testing.T, h *hiddenTable, stealth ambushReport, act uuid.UUID, failed bool, bias int) {
	t.Helper()
	o := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
	var ambushes int
	for _, msg := range h.mc.snapshotMessages() {
		if msg.Type == game.MsgTypePerceptionUpdated {
			var entry ambushReport
			if err := json.Unmarshal(msg.Payload, &entry); err != nil {
				t.Fatal(err)
			}
			if entry.Kind == "ambush" {
				ambushes++
			}
		}
	}
	if ambushes != 1 || o.Kind != "ambush" || o.ActorID != h.f.npcID || o.ActionID != act || o.EffectID != stealth.EffectID || len(o.Readings) != 1 {
		t.Fatalf("expected one ambush for %s, got %d reports, last %s for %s", act, ambushes, o.Kind, o.ActionID)
	}
	v := o.Readings[0]
	rolled := []int{3, 3}
	if bias == -1 {
		// A queda da corrente abriu a Guarda do alvo do contra-ataque.
		rolled = append(rolled, 3)
	}
	if v.TargetID != h.f.npcID || v.Check.CharacterID != h.f.victimID || v.Check.Outcome == nil || v.Check.Outcome.Passive ||
		v.Check.Outcome.Bias != bias || !slices.Equal(v.Check.Outcome.Rolled, rolled) ||
		v.Check.Difficulty.Value != stealth.Stealth.Outcome.Total || v.Check.Passed == nil || *v.Check.Passed == failed ||
		(v.Grade == "none") != failed || (!failed && v.Check.Outcome.Total != v.Check.Difficulty.Value) {
		t.Fatalf("ambush against edited stealth %d: %+v, grade %s", stealth.Stealth.Outcome.Total, v.Check.Outcome, v.Grade)
	}
	if h.pc.count(game.MsgTypePerceptionUpdated) != 0 || h.bc.count(game.MsgTypePerceptionUpdated) != 0 {
		t.Fatal("ambush report reached a player")
	}
}

func TestAmbushOpeningAndMasterPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, weapon, policy string
		modifier             int
		hidden, surprised    bool
	}{
		{"melee tie", "Sword", "", 0, false, false},
		{"melee failure", "Sword", "", 1, false, true},
		{"keep after melee failure", "Sword", "keep", 1, true, true},
		{"ranged default", "Bow", "", 1, true, false},
		{"remove after ranged attack", "Bow", "remove", 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, edited := prepareAmbush(t, tc.modifier)
			enqueueChainAttack(t, h.master, h.f.npcID, h.f.victimID, map[string]any{"attack": game.AttackPayload{Weapon: &tc.weapon}})
			if !awaitCount(h.mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
				t.Fatalf("missing attack %v", errorCodes(t, h.mc))
			}
			id := lastActionQueuedID(t, h.mc)
			if tc.policy != "" {
				sendWS(t, h.master, "set_hidden_attack_policy", map[string]any{"actionId": id, "policy": tc.policy})
				if !h.mc.await(game.MsgTypeHiddenAttackPolicyUpdated, 2*time.Second) {
					t.Fatal(errorCodes(t, h.mc))
				}
			}
			openNext(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if tc.weapon == "Sword" {
				checkAmbush(t, h, edited, id, tc.surprised, 0)
			} else if h.mc.count(game.MsgTypePerceptionUpdated) != 2 || h.pc.count(game.MsgTypePerceptionUpdated) != 0 || h.bc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatal("ranged attack triggered an ambush")
			}
			opening := rawLast(t, "target", h.pc, game.MsgTypeTurnOpened)
			other := rawLast(t, "third", h.bc, game.MsgTypeTurnOpened)
			if tc.hidden {
				assertReduced(t, "target", opening, "actorId", "actionId", "action")
				assertReduced(t, "third", other, "actorId", "actionId", "action")
				opening = rawLast(t, "target", h.pc, game.MsgTypeReactionOptionsUpdated)
			} else {
				assertWhole(t, "target", opening, "actorId", "actionId", "action")
				assertWhole(t, "third", other, "actorId", "actionId", "action")
			}
			opts := optionsIn(t, opening)
			if len(opts) != 1 || opts[0].ActorID != h.f.victimID || (opts[0].ReactToID == id) == tc.hidden {
				t.Fatalf("target options %+v", opts)
			}
			if (tc.surprised && !slices.Equal(opts[0].Kinds, []string{"default"})) ||
				(!tc.surprised && !slices.Contains(opts[0].Kinds, "dodge")) {
				t.Fatalf("kinds %v", opts[0].Kinds)
			}
			sendWS(t, h.player, "attach_reaction", game.ActionPayload{ActorID: h.f.victimID, ReactToID: opts[0].ReactToID, ReactionKind: "dodge", Dodge: &game.DodgePayload{}})
			if tc.surprised {
				awaitSkillTestError(t, "target", h.pc, "game_error")
			} else if !h.pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatal(errorCodes(t, h.pc))
			}
		})
	}
}

func TestAmbushWhenAttackFalls(t *testing.T) {
	for _, tc := range []struct {
		name     string
		modifier int
		failed   bool
	}{{"allows counterattack", 0, false}, {"blocks counterattack", 1, true}} {
		t.Run(tc.name, func(t *testing.T) {
			h, edited := prepareAmbush(t, tc.modifier)
			enqueueChainAttack(t, h.master, h.f.npcID, h.f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
			awaitChainCount(t, "master", h.mc, 1)
			m := lastChainUpdate(t, "master", h.mc)
			h.f.setMargin(t, m, -10)
			openNext(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			checkAmbush(t, h, edited, m.ActionID, tc.failed, 0)
			if h.pc.count(game.MsgTypeActionChainUpdated) != 1 {
				t.Error("visible attacker missing from the opening chain")
			}
			opts := optionsIn(t, rawLast(t, "target", h.pc, game.MsgTypeTurnOpened))
			if len(opts) != 1 || slices.Contains(opts[0].Kinds, "counterattack") == tc.failed {
				t.Fatalf("counterattack options %+v", opts)
			}
			sword := "Sword"
			sendWS(t, h.player, "attach_reaction", game.ActionPayload{ActorID: h.f.victimID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &sword}})
			if tc.failed {
				awaitSkillTestError(t, "target", h.pc, "game_error")
			} else if !h.pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatal(errorCodes(t, h.pc))
			}
		})
	}
}

func TestAmbushCounterattack(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		open, inherited, reopen, keep bool
	}{
		{name: "opened", open: true},
		{name: "at close"},
		{name: "inherits open seat", inherited: true},
		{name: "reopening preserves surprise", open: true, reopen: true},
		{name: "reopening while hidden never rerolls", open: true, reopen: true, keep: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, edited := prepareAmbush(t, 1)
			enqueueChainAttack(t, h.player, h.f.victimID, h.f.npcID, map[string]any{"tests": chainTests("Acrobatics")})
			awaitChainCount(t, "master", h.mc, 1)
			m := lastChainUpdate(t, "master", h.mc)
			h.f.setMargin(t, m, -10)
			openNext(t, h.master, h.mc)
			if tc.inherited {
				chatBarrier(t, h.master, h.mc, h.pc, h.bc)
				h.openReaction(t, seatedOf(t, h, h.f.npcID))
			}
			sword := "Sword"
			sendWS(t, h.master, "attach_reaction", game.ActionPayload{ActorID: h.f.npcID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &sword}})
			if !h.mc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatal(errorCodes(t, h.mc))
			}
			id := lastReactionAttached(t, h.mc).ReactionID
			if tc.keep {
				sendWS(t, h.master, "set_hidden_attack_policy", map[string]any{"actionId": id, "policy": "keep"})
			}
			if tc.open {
				chatBarrier(t, h.master, h.mc, h.pc, h.bc)
				start := len(h.mc.snapshotMessages())
				h.openReaction(t, id)
				chatBarrier(t, h.master, h.mc, h.pc, h.bc)
				opened := firstIndexAfter(h.mc, game.MsgTypeReactionOpened, start)
				resolved := firstIndexAfter(h.mc, game.MsgTypeResolutionUpdate, start)
				if opened < 0 || resolved <= opened {
					t.Errorf("opening must precede the new resolution: %v", messageTypes(h.mc.snapshotMessages()[start:]))
				}
			}
			if tc.reopen {
				h.openReaction(t, id)
				if !awaitCount(h.mc, game.MsgTypeReactionOpened, 2, 2*time.Second) {
					t.Fatal(errorCodes(t, h.mc))
				}
			}
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if tc.open || tc.inherited {
				checkAmbush(t, h, edited, id, true, -1)
				opts := optionsIn(t, rawLast(t, "target", h.pc, game.MsgTypeReactionOptionsUpdated))
				if len(opts) != 1 || !tc.keep && !tc.inherited && opts[0].ReactToID != id || !slices.Equal(opts[0].Kinds, []string{"default"}) {
					t.Fatalf("counterattack options %+v", opts)
				}
			}
			sendWS(t, h.master, "close_turn", game.CloseTurnPayload{Confirm: true})
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if h.mc.count(game.MsgTypeTurnClosed) != 2 {
				t.Fatalf("missing close %v", errorCodes(t, h.mc))
			}
			checkAmbush(t, h, edited, id, true, -1)
		})
	}
}

func TestAmbushRevealsAttackerWithoutRevealingHiddenMove(t *testing.T) {
	t.Run("expose", func(t *testing.T) { checkHiddenApproach(t, false) })
	t.Run("keep", func(t *testing.T) { checkHiddenApproach(t, true) })
}

func checkHiddenApproach(t *testing.T, keep bool) {
	t.Helper()
	f := newStatusFixture(t, withStatusEffectStore(&fakeStatusEffectStore{}))
	f.setRollSource(faceSource(3))
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, other, mc, pc, bc := f.connectTable(t)
	defer func() { _ = master.Close(); _ = player.Close(); _ = other.Close() }()
	h := hiddenTable{f, master, player, other, mc, pc, bc}
	h.hide(t, f.npcID, map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.playerUUID}})
	from, to := [3]int{16, 4, 0}, [3]int{17, 4, 0}
	sendMasterMove(t, master, f.npcID, from)
	chatBarrier(t, master, mc, pc, bc)
	if pc.count(game.MsgTypePieceMoved) != 1 || bc.count(game.MsgTypePieceMoved) != 0 {
		t.Fatal("only the chosen player should see the starting position")
	}

	// A chegada renova a Furtividade. Só o ataque seguinte revela a peça.
	enqueueChainAttack(t, master, f.npcID, f.victimID, map[string]any{
		"move": map[string]any{"category": "Shift", "position": to},
	})
	if keep {
		if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
			t.Fatal(errorCodes(t, mc))
		}
		sendWS(t, master, "set_hidden_attack_policy", map[string]any{"actionId": lastActionQueuedID(t, mc), "policy": "keep"})
	}
	turn := h.openNext(t)
	for name, c := range map[string]*collector{"former reader": pc, "bystander": bc} {
		if keep && c == bc {
			assertReduced(t, name, rawLast(t, name, c, game.MsgTypeTurnOpened), "actorId", "actionId", "action")
			if c.count(game.MsgTypePieceMoved) != 0 {
				t.Fatal("bystander received the hidden attacker's move")
			}
			continue
		}
		piece := lastPieceMoved(t, c)
		if piece.CharacterID != f.npcID.String() || piece.Slot.Col == nil || *piece.Slot.Col != to[0] {
			t.Fatalf("%s: expected the exposed attacker at the destination, got %+v", name, piece)
		}
		open := rawLast(t, name, c, game.MsgTypeTurnOpened)
		assertWhole(t, name, open, "actorId", "actionId", "action")
		assertMoveShape(t, name, rawMoveAt(t, open["action"], "move"), moveShape{}, from, to)
	}
	open := rawLast(t, "master", mc, game.MsgTypeTurnOpened)
	assertMoveShape(t, "master", rawMoveAt(t, open["action"], "move"), moveShape{from: true, position: true}, from, to)
	reconnected := f.reconnectOpenTurn(t, player, f.playerUUID)
	assertMoveShape(t, "reconnect", rawMoveAt(t, reconnected["action"], "move"), moveShape{}, from, to)

	if keep {
		// O terceiro agora é alvo. A três casas, a Visão soma 2 à CD.
		// O sucesso mostra o atacante, mas não o caminho até ele.
		f.inRoomLock(t, func() { f.setRollSource(faceSource(6)) })
		sendWS(t, master, "edit_action", map[string]any{"targetIds": []uuid.UUID{f.victimID, f.bystanderID}})
		chatBarrier(t, master, mc, bc)
		report := lastOf[ambushReport](t, mc, game.MsgTypePerceptionUpdated)
		if len(report.Readings) != 2 || report.Readings[1].Check.Difficulty.Value != report.Readings[0].Check.Difficulty.Value+2 {
			t.Fatalf("missing distance adjustment for the new target: %+v", report.Readings)
		}
		late := f.reconnectOpenTurn(t, other, f.bystanderUUID)
		assertWhole(t, "late target", late, "actorId", "actionId", "action")
		assertMoveShape(t, "late target", rawMoveAt(t, late["action"], "move"), moveShape{}, from, to)
	}
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turn)
	for _, id := range []uuid.UUID{f.playerUUID, f.bystanderUUID} {
		history := f.historyTurnJSON(t, id)
		assertMoveShape(t, "history", rawMoveAt(t, history["action"], "move"), moveShape{}, from, to)
	}
}

func TestAmbushKeepRevealsOnlyToPassingTargetAndEnablesCounterattack(t *testing.T) {
	h, stealth := prepareAmbush(t, 0)
	f := h.f
	enqueueChainAttack(t, h.master, f.npcID, f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
	awaitChainCount(t, "master", h.mc, 1)
	m := lastChainUpdate(t, "master", h.mc)
	f.setMargin(t, m, -10)
	sendWS(t, h.master, "set_hidden_attack_policy", map[string]any{"actionId": m.ActionID, "policy": "keep"})
	openNext(t, h.master, h.mc)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc)
	checkAmbush(t, h, stealth, m.ActionID, false, 0)
	assertWhole(t, "target", rawLast(t, "target", h.pc, game.MsgTypeTurnOpened), "actorId", "actionId", "action")
	assertReduced(t, "other", rawLast(t, "other", h.bc, game.MsgTypeTurnOpened), "actorId", "actionId", "action")
	if h.pc.count(game.MsgTypeActionChainUpdated) != 1 || h.bc.count(game.MsgTypeActionChainUpdated) != 0 ||
		len(piecesMovedOf(t, h.pc, attackerPieceID)) != 1 || len(piecesMovedOf(t, h.bc, attackerPieceID)) != 0 {
		t.Fatal("wrong readers for the attacker or its chain")
	}
	assertKinds(t, "target", lastStatusUpdateFor(t, h.pc, f.npcID).StatusEffects, "hidden", "openGuard")
	var refresh ambushReport
	for _, msg := range h.mc.snapshotMessages() {
		if msg.Type == game.MsgTypePerceptionUpdated {
			var entry ambushReport
			if err := json.Unmarshal(msg.Payload, &entry); err != nil {
				t.Fatal(err)
			}
			if entry.ID == stealth.ID {
				refresh = entry
			}
		}
	}
	if refresh.Visibility == nil || !slices.Equal(refresh.Visibility.PlayerIDs, []uuid.UUID{f.playerUUID}) {
		t.Fatalf("stale visibility for master: %+v", refresh.Visibility)
	}
	conn, pc, board, full := f.reconnectSight(t, h.player, f.playerUUID)
	if !hasPiece(board.Pieces, attackerPieceID) || len(full.Observations) != 0 || len(full.ReactionOptions) != 1 ||
		full.ReactionOptions[0].ReactToID != m.ActionID || !slices.Contains(full.ReactionOptions[0].Kinds, "counterattack") {
		t.Fatalf("reconnect: options %+v, observations %d, pieces %+v", full.ReactionOptions, len(full.Observations), board.Pieces)
	}
	sword := "Sword"
	sendWS(t, conn, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &sword}})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	turn := lastTurnOpened(t, h.mc).TurnID
	closeTurnAndWait(t, h.master, h.mc)
	f.awaitPersistedTurn(t, turn)
	data := lastClose(t, f)
	if len(data.Observations) != 2 || !slices.Equal(data.ActionHiddenFrom[f.npcID].PerceivedBy, []uuid.UUID{f.playerUUID}) {
		t.Fatalf("turn lost ambush or grant: %+v", data.Observations)
	}
	for _, o := range data.Observations {
		if o.Kind == "stealth" && (o.ID != stealth.ID || o.TurnID == turn || len(o.Grants) != 1 || o.Grants[f.playerUUID].IsZero()) {
			t.Fatalf("wrong attempt or reader: %+v", o)
		}
	}
}

func TestAmbushKeepDoesNotOverrideMapSight(t *testing.T) {
	for _, mode := range []string{"manual", "fog"} {
		t.Run(mode, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
			piece := squarePiece(attackerPieceID, f.npcID, 3, 4)
			var walls []mapentity.WallSegment
			if mode == "manual" {
				piece.Visible = false
			} else {
				// A parede corta só a vista. Com o caminho livre, a opção
				// ainda deve depender da névoa depois do sucesso por Olfato.
				walls = []mapentity.WallSegment{{
					ID: "screen", P1: [2]float64{256, 0}, P2: [2]float64{256, 1280},
					WallType: mapentity.WallTypeWall, Material: mapentity.WallMaterialStone,
					Sense: mapentity.SenseSight, HP: 100, MaxHP: 100,
				}}
			}
			seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{piece, squarePiece(victimPieceID, f.victimID, 4, 4)}, walls)
			h, _ := hideBeforeAmbush(t, f, -5)
			enqueueChainAttack(t, h.master, f.npcID, f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
			awaitChainCount(t, "master", h.mc, 1)
			a := lastChainUpdate(t, "master", h.mc)
			f.setMargin(t, a, -10)
			sendWS(t, h.master, "set_hidden_attack_policy", map[string]any{"actionId": a.ActionID, "policy": "keep"})
			openNext(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			o := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
			if o.Kind != "ambush" || len(o.Readings) != 1 || o.Readings[0].Grade == "none" || o.Readings[0].Check.Subject.Skill == "Vision" {
				t.Fatalf("expected a success without sight: %+v", o.Readings)
			}
			if len(piecesMovedOf(t, h.pc, attackerPieceID)) != 0 {
				t.Error("ambush revealed a piece outside the player's sight")
			}
			conn, pc, board, full := f.reconnectSight(t, h.player, f.playerUUID)
			if hasPiece(board.Pieces, attackerPieceID) || len(full.ReactionOptions) != 1 {
				t.Fatalf("unexpected sight or missing options: %+v", full.ReactionOptions)
			}
			opt := full.ReactionOptions[0]
			if !slices.Contains(opt.Kinds, "dodge") || slices.Contains(opt.Kinds, "counterattack") || opt.MeleeReachable != nil || opt.RangedReachable != nil {
				t.Fatalf("unexpected offer: %+v", opt)
			}
			sword := "Sword"
			sendWS(t, conn, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: opt.ReactToID, ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &sword}})
			awaitSkillTestError(t, "target", pc, "game_error")
		})
	}
}

func TestEditingAmbushTargetsUpdatesOnePrivateReport(t *testing.T) {
	for _, tc := range []struct {
		name     string
		keep     bool
		modifier int
	}{
		{"exposed attacker surprises late target", false, 1},
		{"keep reveals attacker to late target", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, stealth := prepareAmbush(t, tc.modifier)
			f := h.f
			enqueueChainAttack(t, h.master, f.npcID, f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
			awaitChainCount(t, "master", h.mc, 1)
			m := lastChainUpdate(t, "master", h.mc)
			f.setMargin(t, m, -10)
			if tc.keep {
				sendWS(t, h.master, "set_hidden_attack_policy", map[string]any{"actionId": m.ActionID, "policy": "keep"})
			}
			openNext(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			first := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
			if first.Kind != "ambush" || len(first.Readings) != 1 {
				t.Fatalf("unexpected opening: %+v", first)
			}
			if tc.keep {
				// Retirar a permissão do primeiro alvo não lhe dá outra chance
				// de perceber o atacante na edição que inclui o segundo.
				sendWS(t, h.master, "set_perception_viewers", map[string]any{
					"attemptId": stealth.ID, "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{}},
				})
				chatBarrier(t, h.master, h.mc, h.pc, h.bc)
				if h.bc.count(game.MsgTypePieceMoved) != 0 || h.mc.count(game.MsgTypeError) > 0 {
					t.Fatalf("attacker visible too early or revocation failed: %v", errorCodes(t, h.mc))
				}
			}
			edit := func(targets ...uuid.UUID) {
				t.Helper()
				n := h.mc.count(game.MsgTypeActionEdited)
				sendWS(t, h.master, "edit_action", map[string]any{"actionId": m.ActionID, "targetIds": targets})
				chatBarrier(t, h.master, h.mc, h.pc, h.bc)
				if h.mc.count(game.MsgTypeActionEdited) != n+1 {
					t.Fatalf("failed target edit: %v", errorCodes(t, h.mc))
				}
			}
			edit(f.victimID, f.bystanderID)
			report := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
			if report.ID != first.ID || report.EffectID != stealth.EffectID || len(report.Readings) != 2 ||
				report.Readings[0].Check.ID != first.Readings[0].Check.ID {
				t.Fatalf("expected the original ambush with both targets, got %+v", report)
			}
			late := report.Readings[1].Check
			if late.CharacterID != f.bystanderID || late.Difficulty.Value != stealth.Stealth.Outcome.Total || late.Passed == nil ||
				*late.Passed != tc.keep || late.Outcome == nil || late.Outcome.Passive || !slices.Equal(late.Outcome.Rolled, []int{3, 3}) ||
				late.ResolvedAt == nil || first.Readings[0].Check.ResolvedAt == nil || !late.ResolvedAt.Equal(*first.Readings[0].Check.ResolvedAt) {
				t.Fatalf("late check: %+v", late)
			}
			count := h.mc.count(game.MsgTypePerceptionUpdated)
			edit(f.victimID)
			edit(f.bystanderID, f.victimID)
			if h.mc.count(game.MsgTypePerceptionUpdated) != count || h.pc.count(game.MsgTypePerceptionUpdated) != 0 || h.bc.count(game.MsgTypePerceptionUpdated) != 0 {
				t.Fatal("duplicate or public ambush roll")
			}
			opts := optionsIn(t, rawLast(t, "late target", h.bc, game.MsgTypeReactionOptionsUpdated))
			if len(opts) != 1 || opts[0].ActorID != f.bystanderID || opts[0].ReactToID != m.ActionID ||
				(tc.keep && !slices.Contains(opts[0].Kinds, "counterattack")) || (!tc.keep && !slices.Equal(opts[0].Kinds, []string{"default"})) {
				t.Fatalf("wrong late reaction options: %+v", opts)
			}
			if tc.keep && len(piecesMovedOf(t, h.bc, attackerPieceID)) != 1 {
				t.Fatal("missing attacker or duplicate reveal")
			}
			conn, pc, board, full := f.reconnectSight(t, h.blind, f.bystanderUUID)
			if !hasPiece(board.Pieces, attackerPieceID) || len(full.Observations) != 0 || len(full.ReactionOptions) != 1 ||
				!slices.Equal(full.ReactionOptions[0].Kinds, opts[0].Kinds) || full.ReactionOptions[0].ReactToID != m.ActionID {
				t.Fatalf("wrong late target reconnect: %+v", full.ReactionOptions)
			}
			sword := "Sword"
			sendWS(t, conn, "attach_reaction", game.ActionPayload{ActorID: f.bystanderID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: &game.AttackPayload{Weapon: &sword}})
			if !tc.keep {
				awaitSkillTestError(t, "late target", pc, "game_error")
			} else if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatal(errorCodes(t, pc))
			}
			turn := lastTurnOpened(t, h.mc).TurnID
			closeTurnAndWait(t, h.master, h.mc)
			f.awaitPersistedTurn(t, turn)
			data := lastClose(t, f)
			var reports, grants int
			for _, o := range data.Observations {
				switch o.Kind {
				case "ambush":
					reports++
					if o.ID != first.ID || len(o.Readings) != 2 || o.Readings[1].Check.ID != late.ID {
						t.Fatalf("changed ambush at close: %+v", o)
					}
				case "stealth":
					grants++
					if o.ID != stealth.ID || len(o.Grants) != 1 || o.Grants[f.bystanderUUID].IsZero() {
						t.Fatalf("wrong readers: %+v", o.Grants)
					}
				}
			}
			if reports != 1 || tc.keep != (grants == 1) {
				t.Fatalf("reports=%d, grants=%d", reports, grants)
			}
			if tc.keep && !slices.Contains(data.ActionHiddenFrom[f.npcID].PerceivedBy, f.bystanderUUID) {
				t.Fatal("late target lost sight of this attack in history")
			}
		})
	}
}
