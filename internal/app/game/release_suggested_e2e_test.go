package game_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// O aviso "Soltar" (releaseSuggested, contrato §8): num Preso por personagem, o mestre recebe no
// efeito do PRESO o que aconteceu com quem segura — e o recebe de novo quando quem segura muda de
// status ou de lugar. Mesa: o preso é o PC do jogador (victimID), quem segura é o NPC do mestre.

// statusNPCNextToVictim põe o NPC na casa vizinha da vítima (18,4).
var statusNPCNextToVictim = [2]int{17, 4}

// lastUpdateOf é o último status_effects_updated de charID no coletor; ok=false se não há.
func lastUpdateOf(t *testing.T, c *collector, charID uuid.UUID) (game.StatusEffectsUpdatedPayload, bool) {
	t.Helper()
	all := statusUpdates(t, c)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].CharacterID == charID {
			return all[i], true
		}
	}
	return game.StatusEffectsUpdatedPayload{}, false
}

// awaitReleaseSuggested espera o status_effects_updated da vítima cujo Preso traz exatamente want
// (vazio = campo ausente).
func awaitReleaseSuggested(t *testing.T, c *collector, charID uuid.UUID, want ...string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var got []string
	for time.Now().Before(deadline) {
		if u, ok := lastUpdateOf(t, c, charID); ok {
			for _, e := range u.StatusEffects {
				if e.Kind == "restrained" {
					got = e.ReleaseSuggested
				}
			}
			if strings.Join(got, ",") == strings.Join(want, ",") {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("master: releaseSuggested = %v, want %v", got, want)
}

// assertNoReleaseSuggestedOnWire confere que nenhuma mensagem que o jogador recebeu leva o campo.
func assertNoReleaseSuggestedOnWire(t *testing.T, who string, c *collector) {
	t.Helper()
	for _, m := range c.snapshotMessages() {
		if strings.Contains(string(m.Payload), "releaseSuggested") {
			t.Fatalf("%s got releaseSuggested in %s: %s", who, m.Type, m.Payload)
		}
	}
}

// restrainVictimByNPC aplica o Preso por personagem (o NPC segura a vítima), público.
func (f *combatFixture) restrainVictimByNPC(t *testing.T, master *websocket.Conn, mc *collector) game.StatusEffectPayload {
	t.Helper()
	got := applyAndWait(t, master, mc, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "restrained",
		"params":     map[string]any{"by": "character", "holderId": f.npcID.String()},
		"visibility": map[string]any{"mode": "public"},
	})
	return restrainedOf(t, "master", got.StatusEffects)
}

func TestReleaseSuggestedOnHolderStunned(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	if e := f.restrainVictimByNPC(t, master, mc); len(e.ReleaseSuggested) != 0 {
		t.Fatalf("master: releaseSuggested = %v right after the apply, want absent", e.ReleaseSuggested)
	}
	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "stunned"})
	awaitReleaseSuggested(t, mc, f.victimID, "stunned")

	// Caído junto: a ordem é stunned, prone.
	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "prone"})
	awaitReleaseSuggested(t, mc, f.victimID, "stunned", "prone")

	chatBarrier(t, master, mc, pc, bc)
	assertNoReleaseSuggestedOnWire(t, "owner", pc)
	assertNoReleaseSuggestedOnWire(t, "bystander", bc)
	if n := mc.count(game.MsgTypeError); n != 0 {
		t.Fatalf("master got %d error(s): %+v", n, lastError(t, mc))
	}
}

func TestReleaseSuggestedOnHolderDead(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCNextToVictim)
	f.npcAtTheMinimum(t)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	if e := f.restrainVictimByNPC(t, master, mc); len(e.ReleaseSuggested) != 0 {
		t.Fatalf("master: releaseSuggested = %v next to the holder, want absent", e.ReleaseSuggested)
	}
	f.openAttackOnNPC(t, master, player, mc)
	closeTurnAndWait(t, master, mc)
	awaitDead(t, "master", mc, f.npcID)
	// Morto pela regra: só o dead (sem unconscious), então só "dead".
	awaitReleaseSuggested(t, mc, f.victimID, "dead")

	chatBarrier(t, master, mc, pc, bc)
	assertNoReleaseSuggestedOnWire(t, "owner", pc)
	assertNoReleaseSuggestedOnWire(t, "bystander", bc)
}

func TestReleaseSuggestedOnHolderMovedAway(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCNextToVictim)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	if e := f.restrainVictimByNPC(t, master, mc); len(e.ReleaseSuggested) != 0 {
		t.Fatalf("master: releaseSuggested = %v next to the holder, want absent", e.ReleaseSuggested)
	}
	sendMasterMove(t, master, f.npcID, [3]int{17, 7, 0})
	awaitReleaseSuggested(t, mc, f.victimID, "movedAway")

	// De volta a uma casa vizinha (a diagonal conta): o campo some.
	sendMasterMove(t, master, f.npcID, [3]int{17, 5, 0})
	awaitReleaseSuggested(t, mc, f.victimID)

	chatBarrier(t, master, mc, pc, bc)
	assertNoReleaseSuggestedOnWire(t, "owner", pc)
	assertNoReleaseSuggestedOnWire(t, "bystander", bc)
	if n := mc.count(game.MsgTypeError); n != 0 {
		t.Fatalf("master got %d error(s): %+v", n, lastError(t, mc))
	}
}

func TestReleaseSuggestedInFullState(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	f.restrainVictimByNPC(t, master, mc)
	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "unconscious"})
	awaitReleaseSuggested(t, mc, f.victimID, "stunned", "prone")
	chatBarrier(t, master, mc, pc, bc)

	full := f.reconnectFullState(t, master, f.masterUUID)
	e := restrainedOf(t, "master full state", full[f.victimID])
	// Inconsciente traz o Caído junto (bringAlong padrão): stunned e prone.
	if strings.Join(e.ReleaseSuggested, ",") != "stunned,prone" {
		t.Fatalf("master full state: releaseSuggested = %v, want [stunned prone]", e.ReleaseSuggested)
	}

	// O jogador dono, ao reconectar, não recebe o campo.
	pfull := f.reconnectFullState(t, player, f.playerUUID)
	b, _ := json.Marshal(pfull)
	if strings.Contains(string(b), "releaseSuggested") {
		t.Fatalf("owner full state carries releaseSuggested: %s", b)
	}
}
