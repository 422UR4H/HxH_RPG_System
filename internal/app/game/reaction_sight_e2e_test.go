package game_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

// A resposta do jogador herda a abertura da padrão. Uma mudança de
// percepção no intervalo não muda quem pode identificar a corrente.
func TestReplacementChainKeepsOpenedReactionAudience(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		visible             bool
	}{
		{"grant after opening", "owner", "public", false},
		{"revoke after opening", "public", "owner", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHiddenTable(t)
			turn := h.openNPCAttack(t)
			seat := seatedOf(t, h, h.f.victimID)
			effect := h.hide(t, h.f.victimID, map[string]any{"mode": tc.before})
			h.openReaction(t, seat)
			sendWS(t, h.master, "edit_status_effect", map[string]any{
				"statusEffectId": effect, "visibility": map[string]any{"mode": tc.after},
			})
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if codes := errorCodes(t, h.mc); len(codes) > 0 {
				t.Fatalf("could not change sight: %v", codes)
			}
			sendWS(t, h.player, "attach_reaction", map[string]any{
				"actorId": h.f.victimID, "reactToId": lastTurnOpened(t, h.mc).ActionID,
				"reactionKind": "dodge", "dodge": map[string]any{}, "tests": chainTests("Acrobatics"),
			})
			chatBarrier(t, h.player, h.mc, h.pc, h.bc)
			if !h.pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatalf("replacement refused: %v", errorCodes(t, h.pc))
			}
			id := lastReactionAttached(t, h.pc).ReactionID
			for who, c := range map[string]*collector{"master": h.mc, "owner": h.pc, "observer": h.bc} {
				updates := chainUpdates(t, c)
				if who == "observer" && !tc.visible {
					if len(updates) != 0 {
						t.Errorf("hidden replacement sent to observer: %+v", updates)
					}
					continue
				}
				if len(updates) != 1 || updates[0].ActionID != id || updates[0].Chain.ActorID != h.f.victimID || !updates[0].Chain.Happened {
					t.Errorf("%s: missing replacement chain %s: %+v", who, id, updates)
					continue
				}
				// O teste novo fixa leitores ao acontecer. Quem perdeu a visão
				// ainda reconhece a reação, mas não recebe o teste.
				wantTests := 1
				if who == "observer" {
					wantTests = 0
				}
				if got := len(updates[0].Chain.Tests); got != wantTests {
					t.Errorf("%s: got %d tests, want %d", who, got, wantTests)
				}
			}
			opened := h.f.reconnectOpenTurn(t, h.blind, h.f.bystanderUUID)
			if bytes.Contains(opened["reactions"], []byte(id.String())) != tc.visible {
				t.Errorf("unexpected replacement on reconnect: %s", opened["reactions"])
			}
			closeTurnAndWait(t, h.master, h.mc)
			h.f.awaitPersistedTurn(t, turn)
			history := h.f.historyTurnJSON(t, h.f.bystanderUUID)
			if bytes.Contains(history["reactions"], []byte(id.String())) != tc.visible {
				t.Errorf("unexpected replacement in history: %s", history["reactions"])
			}
		})
	}
}

// A troca chega entre a abertura e a entrega a todos. Dois observadores
// aguardam a entrega para que pelo menos um deles venha depois da troca,
// seja qual for a ordem de iteração dos clientes.
func TestOpenedReactionKeepsAudienceDuringReplacement(t *testing.T) {
	h := newHiddenTable(t)
	otherID := uuid.New()
	other := connectWS(t, h.f.server.URL, otherID, h.f.matchUUID)
	defer func() { _ = other.Close() }()
	oc := collectFrom(other)
	if !oc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("missing second observer")
	}
	h.hide(t, h.f.victimID, nil)
	h.openNPCAttack(t)
	seat := seatedOf(t, h, h.f.victimID)
	chatBarrier(t, h.master, h.mc, h.pc, h.bc, oc)
	room, _ := h.f.hub.GetRoom(h.f.matchUUID)
	resumeFirst := room.PausePlayerDeliveryForTest(h.f.bystanderUUID)
	defer resumeFirst()
	resumeSecond := room.PausePlayerDeliveryForTest(otherID)
	defer resumeSecond()
	sendWS(t, h.master, "open_reaction", game.OpenReactionPayload{ReactionID: seat})
	if !waitUntil(2*time.Second, func() bool {
		var opened bool
		h.f.inRoomLock(t, func() { opened = h.f.session.GetActiveRound().CurrentTurn().IsOpened(seat) })
		return opened
	}) {
		t.Fatal("default did not open")
	}
	sendWS(t, h.player, "attach_reaction", game.ActionPayload{
		ActorID: h.f.victimID, ReactToID: lastTurnOpened(t, h.pc).ActionID,
		ReactionKind: "dodge", Dodge: &game.DodgePayload{},
	})
	if !h.pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatalf("replacement refused: %v", errorCodes(t, h.pc))
	}
	resumeSecond()
	resumeFirst()
	chatBarrier(t, h.master, h.mc, h.pc, h.bc, oc)
	for who, c := range map[string]*collector{"master": h.mc, "owner": h.pc} {
		assertWhole(t, who, rawLast(t, who, c, game.MsgTypeReactionOpened), "reactionId", "reaction")
	}
	for who, c := range map[string]*collector{"first": h.bc, "second": oc} {
		assertReduced(t, who, rawLast(t, who, c, game.MsgTypeReactionOpened), "reactionId", "reaction")
	}
}
