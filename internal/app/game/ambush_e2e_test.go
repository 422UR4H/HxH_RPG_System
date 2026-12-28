package game_test

import (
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
	Readings                        []struct {
		TargetID uuid.UUID
		Check    skilltestwire.MasterTest
		Grade    string
	}
}

// O NPC se esconde e o mestre edita a CD antes da ação seguinte.
// As duas faces 3 dão 6. Contra a percepção passiva 11, o ajuste +5 empata
// e +6 surpreende. A Guarda aberta ainda pode reduzir o valor do alvo.
func prepareAmbush(t *testing.T, modifier int) (*hiddenTable, ambushReport) {
	t.Helper()
	f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.npcID, 3, 4), squarePiece(victimPieceID, f.victimID, 4, 4)}, nil)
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

func checkAmbush(t *testing.T, h *hiddenTable, stealth ambushReport, act uuid.UUID, failed bool) {
	t.Helper()
	o := lastOf[ambushReport](t, h.mc, game.MsgTypePerceptionUpdated)
	if h.mc.count(game.MsgTypePerceptionUpdated) != 3 || o.Kind != "ambush" || o.ActorID != h.f.npcID || o.ActionID != act || o.EffectID != stealth.EffectID || len(o.Readings) != 1 {
		t.Fatalf("expected one ambush for %s, got %d reports, last %s for %s", act, h.mc.count(game.MsgTypePerceptionUpdated), o.Kind, o.ActionID)
	}
	v := o.Readings[0]
	if v.TargetID != h.f.npcID || v.Check.CharacterID != h.f.victimID || v.Check.Outcome == nil || !v.Check.Outcome.Passive ||
		v.Check.Difficulty.Value != stealth.Stealth.Outcome.Total || v.Check.Passed == nil || *v.Check.Passed == failed ||
		(v.Grade == "none") != failed || (!failed && v.Check.Outcome.Total != v.Check.Difficulty.Value) {
		t.Fatalf("ambush did not use edited stealth %d: %+v", stealth.Stealth.Outcome.Total, v)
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
		{"melee tie", "Sword", "", 5, false, false},
		{"melee failure", "Sword", "", 6, false, true},
		{"keep after melee failure", "Sword", "keep", 6, true, true},
		{"ranged default", "Bow", "", 6, true, false},
		{"remove after ranged attack", "Bow", "remove", 6, false, false},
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
				checkAmbush(t, h, edited, id, tc.surprised)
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
	}{{"allows counterattack", 5, false}, {"blocks counterattack", 6, true}} {
		t.Run(tc.name, func(t *testing.T) {
			h, edited := prepareAmbush(t, tc.modifier)
			enqueueChainAttack(t, h.master, h.f.npcID, h.f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
			awaitChainCount(t, "master", h.mc, 1)
			m := lastChainUpdate(t, "master", h.mc)
			h.f.setMargin(t, m, -10)
			openNext(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			checkAmbush(t, h, edited, m.ActionID, tc.failed)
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
			h, edited := prepareAmbush(t, 6)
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
				h.openReaction(t, id)
			}
			if tc.reopen {
				h.openReaction(t, id)
				if !awaitCount(h.mc, game.MsgTypeReactionOpened, 2, 2*time.Second) {
					t.Fatal(errorCodes(t, h.mc))
				}
			}
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if tc.open || tc.inherited {
				checkAmbush(t, h, edited, id, true)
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
			checkAmbush(t, h, edited, id, true)
		})
	}
}

func TestAmbushRevealsAttackerWithoutRevealingHiddenMove(t *testing.T) {
	f := newStatusFixture(t, withStatusEffectStore(&fakeStatusEffectStore{}))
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
	turn := h.openNext(t)
	for name, c := range map[string]*collector{"former reader": pc, "bystander": bc} {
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
	reconnected := f.reconnectOpenTurn(t, other, f.bystanderUUID)
	assertMoveShape(t, "reconnect", rawMoveAt(t, reconnected["action"], "move"), moveShape{}, from, to)

	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turn)
	for _, id := range []uuid.UUID{f.playerUUID, f.bystanderUUID} {
		history := f.historyTurnJSON(t, id)
		assertMoveShape(t, "history", rawMoveAt(t, history["action"], "move"), moveShape{}, from, to)
	}
}
