package game_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
)

type counterattackCase struct {
	name, policy                string
	inherit, hideDefense, punch bool
}

// A mira, o contra-ataque e a resposta têm três aberturas distintas.
func TestCounterattackOpeningAudience(t *testing.T) {
	for _, tc := range []counterattackCase{
		{name: "visible throughout"},
		{name: "exposed on strike", policy: "remove"},
		{name: "punch exposed on strike", policy: "remove", punch: true},
		{name: "exposed after strike", policy: "keep"},
		{name: "strike inherits hidden seat", inherit: true},
		{name: "defense inherits hidden seat", policy: "remove", hideDefense: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := counterattackTable(t, tc.punch)
			f, master := h.f, h.master
			mc, pc, bc := h.mc, h.pc, h.bc
			turnID, id, hidden := tc.open(t, h)
			visible := tc.strikeVisible()
			var defenseHidden uuid.UUID
			if tc.hideDefense {
				defenseHidden = replaceHiddenDefense(t, h, id)
			}
			chatBarrier(t, master, mc, pc, bc)
			if tc.punch {
				seat := seatedOf(t, h, f.attackerID)
				sendWS(t, master, "edit_action", game.EditActionPayload{
					ActionID: id, Conditions: []game.ConditionEditPayload{{Field: "hit", Modifier: 10}, {Field: "damage", Modifier: 1}},
				})
				sendWS(t, master, "edit_action", game.EditActionPayload{
					ActionID: seat, Conditions: []game.ConditionEditPayload{{Field: "dodge", Modifier: -20}, {Field: "defense", Modifier: 38}},
				})
				chatBarrier(t, master, mc, pc, bc)
			}
			preview := lastResolutionUpdated(t, mc)
			if len(preview.Counterattacks) != 1 || preview.Counterattacks[0].Result.Reaction == nil || pc.count(game.MsgTypeResolutionUpdate) != 0 || bc.count(game.MsgTypeResolutionUpdate) != 0 {
				t.Fatalf("preview: %+v", preview.Counterattacks)
			}
			answer := preview.Counterattacks[0].Result.Reaction.ReactionID
			if tc.hideDefense && answer != lastReactionAttached(t, pc).ReactionID {
				t.Fatal("missing replacement")
			}
			if tc.punch {
				checkCounterReturn(t, preview.Counterattacks[0], f, f.masterUUID)
			}
			_ = h.blind.Close()
			observer := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer observer.Close() //nolint:errcheck
			bc = collectFrom(observer)
			full, _ := fullStateFrom(t, "observer", bc)
			if full.Resolution != nil || full.OpenTurn == nil {
				t.Fatalf("unexpected reconnect: %+v", full.OpenTurn)
			}
			opened := full.OpenTurn.Reactions
			if (visible && (len(opened) != 1 || opened[0].UUID != id)) || (!visible && len(opened) != 0) {
				t.Fatalf("reconnect reactions: %+v", opened)
			}
			closeTurnAndWait(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			f.awaitPersistedTurn(t, turnID)
			at := lastClose(t, f).Turn.GetOpenedAt().Add(time.Hour)
			reveals := historyReveals{hidden: at, defenseHidden: at}
			delete(reveals, uuid.Nil)
			for reader, c := range map[uuid.UUID]*collector{f.masterUUID: mc, f.playerUUID: pc, f.bystanderUUID: bc} {
				want := c == mc || visible && (c == pc || !tc.hideDefense)
				live := findSettledResolution(t, c)
				checkStrike(t, live, id, answer, want)
				recorded := readCounterattack(t, f, reader, nil, c == mc || hidden == uuid.Nil, answer, want)
				checkStrike(t, recorded, id, answer, want)
				revealed := readCounterattack(t, f, reader, reveals, true, answer, true)
				checkStrike(t, revealed, id, answer, true)
				if tc.punch {
					if n := c.count(game.MsgTypeAutomaticTests); c == bc && n != 0 || c != bc && n != 1 {
						t.Error("wrong audience for automatic_tests")
					}
					for _, result := range []game.ResolutionUpdatedPayload{live, recorded, revealed} {
						if len(result.Counterattacks) == 1 {
							checkCounterReturn(t, result.Counterattacks[0], f, reader)
						}
					}
				}
			}
		})
	}
}

func (tc counterattackCase) strikeVisible() bool {
	return tc.policy != "keep" && !tc.inherit
}

func (tc counterattackCase) open(t *testing.T, h *hiddenTable) (turnID, id, hidden uuid.UUID) {
	t.Helper()
	f, master, player := h.f, h.master, h.player
	mc, pc, bc := h.mc, h.pc, h.bc

	if tc.policy != "" || tc.inherit {
		hidden = h.hide(t, f.npcID, nil)
	}
	enqueueChainAttack(t, player, f.attackerID, f.npcID, map[string]any{"tests": chainTests("Acrobatics")})
	awaitChainCount(t, "master", mc, 1)
	m := lastChainUpdate(t, "master", mc)
	f.setMargin(t, m, -10)
	turnID = h.openNext(t)
	for _, c := range []*collector{pc, bc} {
		if got := targetIDsIn(t, rawLast(t, "opening", c, game.MsgTypeTurnOpened)["action"]); slices.Contains(got, f.npcID) != (hidden == uuid.Nil) {
			t.Fatalf("opening targets: %v", got)
		}
	}
	if tc.inherit {
		h.openReaction(t, seatedOf(t, h, f.npcID))
		sendWS(t, master, "remove_status_effect", map[string]any{"statusEffectId": hidden})
	}
	sword := "Sword"
	attack := &game.AttackPayload{}
	if !tc.punch {
		attack.Weapon = &sword
	}
	sendWS(t, master, "attach_reaction", game.ActionPayload{ActorID: f.npcID, ReactToID: m.ActionID, ReactionKind: "counterattack", Attack: attack})
	if !mc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, mc))
	}
	id = lastReactionAttached(t, mc).ReactionID
	if tc.policy != "" {
		sendWS(t, master, "set_hidden_attack_policy", map[string]any{"actionId": id, "policy": tc.policy})
	}
	if !tc.inherit {
		h.openReaction(t, id)
	}
	chatBarrier(t, master, mc, pc, bc)
	visible := tc.strikeVisible()
	for _, c := range []*collector{pc, bc} {
		open := lastOf[game.ReactionOpenedPayload](t, c, game.MsgTypeReactionOpened)
		if open.ActorHidden == visible || (open.ReactionID == id) != visible {
			t.Fatalf("opening: %+v", open)
		}
	}
	if tc.policy == "keep" {
		opts := optionsIn(t, rawLast(t, "owner", pc, game.MsgTypeReactionOptionsUpdated))
		if len(opts) != 1 || opts[0].ReactToID == id || opts[0].ReactToID == uuid.Nil {
			t.Fatalf("missing opaque parent: %+v", opts)
		}
		sendWS(t, master, "remove_status_effect", map[string]any{"statusEffectId": hidden})
	}

	return turnID, id, hidden
}

func readCounterattack(t *testing.T, f *combatFixture, reader uuid.UUID, reveals historyReveals, aimed bool, answer uuid.UUID, visible bool) game.ResolutionUpdatedPayload {
	t.Helper()
	turns := f.historyTurnsJSON(t, reader, reveals)
	if len(turns) != 1 {
		t.Fatalf("expected one turn, got %d", len(turns))
	}
	if targets := targetIDsIn(t, turns[0]["action"]); slices.Contains(targets, f.npcID) != aimed {
		t.Errorf("history targets: %v", targets)
	}
	if strings.Contains(string(turns[0]["reactions"]), answer.String()) != visible {
		t.Errorf("history defense: %s", turns[0]["reactions"])
	}
	var result game.ResolutionUpdatedPayload
	if err := json.Unmarshal(turns[0]["resolution"], &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Counterattacks) == 1 && result.Counterattacks[0].Return != nil && result.Counterattacks[0].Return.Final > 0 {
		var tests []json.RawMessage
		if err := json.Unmarshal(turns[0]["automaticTests"], &tests); err != nil {
			t.Fatal(err)
		}
		if reader == f.bystanderUUID && len(tests) != 0 || reader != f.bystanderUUID && len(tests) != 1 {
			t.Errorf("unexpected automatic tests: %s", turns[0]["automaticTests"])
		}
	}
	return result
}

func checkStrike(t *testing.T, p game.ResolutionUpdatedPayload, id, answer uuid.UUID, visible bool) {
	t.Helper()
	if !p.IsSettled || len(p.Targets) != 0 || p.HiddenTargetsHit != 0 {
		t.Fatalf("unexpected initial hit: %+v", p)
	}
	if !visible {
		if len(p.Counterattacks) != 0 {
			t.Fatalf("hidden strike disclosed: %+v", p.Counterattacks)
		}
		return
	}
	if len(p.Counterattacks) != 1 || p.Counterattacks[0].ActionID != id ||
		p.Counterattacks[0].Result.Reaction == nil || p.Counterattacks[0].Result.Reaction.ReactionID != answer {
		t.Errorf("expected strike %s with answer %s, got %+v", id, answer, p.Counterattacks)
	}
}

func counterattackTable(t *testing.T, punch bool) *hiddenTable {
	t.Helper()
	f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 3, 4), squarePiece(victimPieceID, f.npcID, 4, 4),
	}, nil)

	// O NPC tem Defesa 10. Com dois dados de 6, absorve 22 do retorno.
	if punch {
		npc, err := f.session.GetCharSheet(f.npcID)
		if err != nil {
			t.Fatal(err)
		}
		if err := npc.IncreaseExpForSkill(experience.NewUpgradeCascade(500), enum.Defense); err != nil {
			t.Fatal(err)
		}
		f.setRollSource(faceSource(6))
	}
	master, player, blind, mc, pc, bc := f.connectTable(t)
	t.Cleanup(func() { _ = master.Close(); _ = player.Close(); _ = blind.Close() })
	return &hiddenTable{f: f, master: master, player: player, blind: blind, mc: mc, pc: pc, bc: bc}
}

// O mestre torna a ficha pública depois de abrir a defesa. A substituta
// deve continuar com os leitores da abertura original.
func replaceHiddenDefense(t *testing.T, h *hiddenTable, id uuid.UUID) uuid.UUID {
	t.Helper()
	f, master, player := h.f, h.master, h.player
	mc, pc, bc := h.mc, h.pc, h.bc
	var defenseHidden uuid.UUID
	effects := applyAndWait(t, master, mc, map[string]any{
		"characterIds": []uuid.UUID{f.attackerID}, "kind": "hidden",
		"visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.playerUUID}},
	})
	for _, e := range effects.StatusEffects {
		if e.Kind == "hidden" {
			defenseHidden = e.ID
		}
	}
	if defenseHidden == uuid.Nil {
		t.Fatal("missing hidden effect")
	}
	h.openReaction(t, seatedOf(t, h, f.attackerID))
	chatBarrier(t, master, mc, pc, bc)
	if !lastOf[game.ReactionOpenedPayload](t, bc, game.MsgTypeReactionOpened).ActorHidden {
		t.Fatal("observer saw hidden default defense")
	}
	sendWS(t, master, "edit_status_effect", map[string]any{"statusEffectId": defenseHidden, "visibility": map[string]any{"mode": "public"}})
	chatBarrier(t, master, mc, pc, bc)
	sendWS(t, player, "attach_reaction", game.ActionPayload{ActorID: f.attackerID, ReactToID: id, ReactionKind: "nothing"})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	chatBarrier(t, player, mc, pc, bc)
	return defenseHidden
}

func checkCounterReturn(t *testing.T, strike game.CounterattackPayload, f *combatFixture, reader uuid.UUID) {
	t.Helper()
	back, ret := strike.Result.Returned, strike.Return
	if strike.ActorID != f.npcID || strike.Result.TargetID != f.attackerID ||
		strike.Result.RawDamage != 20 || strike.Result.DefenseTotal != 50 ||
		back == nil || back.Raw != 30 || back.Final != 8 || ret == nil || ret.ActorID != f.npcID || ret.Final != 8 {
		t.Fatalf("expected 50 - 20 - 22 = 8: %+v, returned %+v, return %+v", strike, back, ret)
	}
	if reader == f.masterUUID {
		if back.Defense == nil || back.Defense.Total != 22 || back.DefenseTotal != nil || ret.Stun == nil || ret.Stun.Outcome == nil || ret.Stun.Outcome.Total != 13 {
			t.Fatalf("master defense %+v, stun %+v", back, ret.Stun)
		}
		return
	}
	if back.Defense != nil || back.DefenseTotal == nil || *back.DefenseTotal != 22 {
		t.Fatalf("player defense %+v", back)
	}
	if reader == f.playerUUID {
		if ret.Stun == nil || ret.Stun.Outcome != nil || ret.Stun.Total == nil || *ret.Stun.Total != 13 {
			t.Fatalf("player stun %+v", ret.Stun)
		}
	} else if ret.Stun != nil {
		t.Fatal("stun leaked to an observer out of sight")
	}
}
