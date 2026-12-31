package game_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Fim da batalha (spec §10, decisão do dono 2026-11-27): o mestre passa o round do turno
// disputado (Race) para o livre (Free) e o sistema tira toda Guarda aberta da mesa. Só essa
// transição; nunca é um desfazer.

// switchRoundMode troca o regime e espera o n-ésimo round_mode_changed do mestre.
func switchRoundMode(t *testing.T, master *websocket.Conn, mc *collector, mode enum.RoundMode, n int) {
	t.Helper()
	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{Mode: string(mode)})
	if !awaitCount(mc, game.MsgTypeRoundModeChanged, n, 2*time.Second) {
		t.Fatalf("round_mode_changed #%d (%s) never arrived; errors: %v", n, mode, errorCodes(t, mc))
	}
}

// statusUpdatesOf são os status_effects_updated de charID recebidos depois dos primeiros skip.
func statusUpdatesOf(t *testing.T, c *collector, charID uuid.UUID, skip int) []game.StatusEffectsUpdatedPayload {
	t.Helper()
	var out []game.StatusEffectsUpdatedPayload
	for _, p := range statusUpdates(t, c)[skip:] {
		if p.CharacterID == charID {
			out = append(out, p)
		}
	}
	return out
}

// assertGuardLeft confere que who recebeu, depois de skip, a lista nova de charID sem a Guarda
// aberta, e com want.
func assertGuardLeft(t *testing.T, who string, c *collector, charID uuid.UUID, skip int, want ...string) {
	t.Helper()
	got := statusUpdatesOf(t, c, charID, skip)
	if len(got) != 1 {
		t.Fatalf("%s: got %d status_effects_updated for %s after the battle end, want 1", who, len(got), charID)
	}
	assertKinds(t, who, got[0].StatusEffects, want...)
}

func assertNoUndo(t *testing.T, c *collector) {
	t.Helper()
	for _, m := range c.snapshotMessages() {
		if m.Type == game.MsgTypeActionRestored || m.Type == game.MsgTypeReactionRestored {
			t.Fatalf("got %s: the battle end is never an undo", m.Type)
		}
	}
	if slices.Contains(errorCodes(t, c), "restore_refused") {
		t.Fatal("got restore_refused: the battle end is never an undo")
	}
}

func TestBattleEndRemovesOpenGuard(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	switchRoundMode(t, master, mc, enum.Race, 1)
	applyStatus(t, master, mc, f.victimID, "openGuard", nil)
	applyStatus(t, master, mc, f.npcID, "openGuard", nil)
	applyStatus(t, master, mc, f.bystanderID, "prone", nil)
	// Sem tabuleiro todos enxergam todos: cada um recebe as três listas.
	awaitStatusCount(t, "player", pc, 3)
	awaitStatusCount(t, "bystander", bc, 3)
	writesBefore, _ := store.snapshot()
	skipM, skipP, skipB := 3, 3, 3

	switchRoundMode(t, master, mc, enum.Free, 2)
	awaitStatusCount(t, "master", mc, skipM+2)
	awaitStatusCount(t, "player", pc, skipP+2)
	awaitStatusCount(t, "bystander", bc, skipB+2)
	for who, c := range map[string]*collector{"master": mc, "player": pc, "bystander": bc} {
		skip := map[string]int{"master": skipM, "player": skipP, "bystander": skipB}[who]
		assertGuardLeft(t, who, c, f.victimID, skip)
		assertGuardLeft(t, who, c, f.npcID, skip)
		if got := statusUpdatesOf(t, c, f.bystanderID, skip); len(got) != 0 {
			t.Fatalf("%s: the prone character got %d update(s), want none", who, len(got))
		}
	}
	assertNoUndo(t, mc)

	// Fora de turno: a saída é gravada já, com o evento de cada remoção, sem âncora.
	writes, _ := store.snapshot()
	if len(writes) != len(writesBefore)+1 {
		t.Fatalf("store got %d write(s) after the battle end, want 1", len(writes)-len(writesBefore))
	}
	assertGuardRemovals(t, f, writes[len(writes)-1])
}

func assertGuardRemovals(t *testing.T, f *combatFixture, exit []statuseffect.Write) {
	t.Helper()
	got := opsOn(exit)
	slices.Sort(got)
	want := []string{"-" + op(f.npcID, "openGuard"), "-" + op(f.victimID, "openGuard")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("exit ops = %v, want %v", got, want)
	}
	for _, w := range exit {
		if w.Event == nil || w.Event.Change != statuseffect.ChangeRemoved || w.Event.ID == uuid.Nil {
			t.Fatalf("event = %+v, want a stamped removal", w.Event)
		}
		if w.Event.ActionID != nil || w.Event.TurnID != nil {
			t.Fatalf("turn/action = %v/%v, want nil outside a turn", w.Event.TurnID, w.Event.ActionID)
		}
	}
}

func TestBattleEndWaitsForTurnClose(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	switchRoundMode(t, master, mc, enum.Race, 1)
	// A Guarda aberta do NPC é de antes do turno (já gravada); a da vítima, deste turno.
	applyStatus(t, master, mc, f.npcID, "openGuard", nil)
	turnID := f.openAttackTurn(t, master, player, mc)
	applyStatus(t, master, mc, f.victimID, "openGuard", nil)
	// O jogador precisa ter recebido as duas aplicações antes de contarmos as saídas.
	awaitStatusCount(t, "player", pc, 2)
	writesBefore, attemptsBefore := store.snapshot()
	skipM := mc.count(game.MsgTypeStatusEffectsUpdated)
	skipP := pc.count(game.MsgTypeStatusEffectsUpdated)

	sendWS(t, master, "change_round_mode", game.ChangeRoundModePayload{Mode: string(enum.Free)})
	awaitErrorWithCode(t, mc, "game_error", 2*time.Second)
	chatBarrier(t, master, mc, pc)
	if mc.count(game.MsgTypeStatusEffectsUpdated) != skipM || pc.count(game.MsgTypeStatusEffectsUpdated) != skipP {
		t.Fatal("refusal removed a guard")
	}
	if writes, attempts := store.snapshot(); len(writes) != len(writesBefore) || attempts != attemptsBefore {
		t.Fatalf("store got %d write(s) (%d attempt(s)) with the turn open, want none",
			len(writes)-len(writesBefore), attempts-attemptsBefore)
	}

	// O fechamento grava só a aplicação da vítima, com o turno dela.
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turnID)
	ops := lastCloseStatusOps(t, f)
	if len(ops) != 1 || opsOn(ops)[0] != op(f.victimID, "openGuard") ||
		ops[0].Event == nil || ops[0].Event.TurnID == nil || *ops[0].Event.TurnID != turnID {
		t.Fatalf("close ops = %+v, want the in-turn apply only", ops)
	}

	// Agora a batalha pode terminar. A saída é gravada fora de turno.
	switchRoundMode(t, master, mc, enum.Free, 2)
	awaitStatusCount(t, "master", mc, skipM+2)
	awaitStatusCount(t, "player", pc, skipP+2)
	assertGuardLeft(t, "master", mc, f.victimID, skipM)
	assertGuardLeft(t, "master", mc, f.npcID, skipM)
	assertGuardLeft(t, "player", pc, f.victimID, skipP)
	assertGuardLeft(t, "player", pc, f.npcID, skipP)
	assertNoUndo(t, mc)
	writes, attempts := store.snapshot()
	if len(writes) != len(writesBefore)+1 || attempts != attemptsBefore+1 {
		t.Fatalf("store got %d write(s) (%d attempt(s)), want one after the close",
			len(writes)-len(writesBefore), attempts-attemptsBefore)
	}
	assertGuardRemovals(t, f, writes[len(writes)-1])
}

func TestRaceDoesNotRemoveOpenGuard(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	applyStatus(t, master, mc, f.victimID, "openGuard", nil)
	writesBefore, _ := store.snapshot()
	skip := mc.count(game.MsgTypeStatusEffectsUpdated)

	switchRoundMode(t, master, mc, enum.Race, 1) // free → race
	switchRoundMode(t, master, mc, enum.Race, 2) // race → race (nada muda)
	// Barreira: a lista de outro personagem chega depois de qualquer coisa que as trocas
	// tivessem mandado.
	applyStatus(t, master, mc, f.bystanderID, "prone", nil)
	if got := statusUpdatesOf(t, mc, f.victimID, skip); len(got) != 0 {
		t.Fatalf("the victim got %d update(s), want none — only race → free ends the battle", len(got))
	}
	writes, _ := store.snapshot()
	for _, w := range writes[len(writesBefore):] {
		for _, o := range w {
			if o.Delete {
				t.Fatalf("store got a removal %v, want none", opsOn(w))
			}
		}
	}
}

func TestRoundModeRequiresClosedTurn(t *testing.T) {
	for _, initial := range []enum.RoundMode{enum.Free, enum.Race} {
		t.Run(string(initial), func(t *testing.T) {
			f := newCombatFixture(t, withBystander)
			master, player, blind, mc, pc, _ := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
			next := enum.Race
			if initial == enum.Race {
				switchRoundMode(t, master, mc, enum.Race, 1)
				next = enum.Free
			}
			turnID := f.openAttackTurn(t, master, player, mc)
			chatBarrier(t, master, mc, pc)
			mode, bars := mc.count(game.MsgTypeRoundModeChanged), mc.count(game.MsgTypeBarsUpdated)
			clock, previews := mc.count(game.MsgTypeClockChanged), mc.count(game.MsgTypeResolutionUpdate)
			sendWS(t, master, "change_round_mode", game.ChangeRoundModePayload{Mode: string(next)})
			chatBarrier(t, master, mc, pc)
			if mc.count(game.MsgTypeError) != 1 || pc.count(game.MsgTypeError) != 0 {
				t.Fatalf("expected one private refusal, master %v player %v", errorCodes(t, mc), errorCodes(t, pc))
			}
			if p := awaitError(t, mc); p.Code != "game_error" || p.Message != "Feche o turno aberto antes de trocar o regime do round." {
				t.Fatalf("unexpected mode refusal: %+v", p)
			}
			if len(f.events.snapshot()) != mode {
				t.Fatal("refused mode change reached history")
			}
			if mc.count(game.MsgTypeRoundModeChanged) != mode || mc.count(game.MsgTypeBarsUpdated) != bars ||
				mc.count(game.MsgTypeClockChanged) != clock || mc.count(game.MsgTypeResolutionUpdate) != previews {
				t.Fatal("refusal changed the round, bars, clock or preview")
			}
			closeTurnAndWait(t, master, mc)
			f.awaitPersistedTurn(t, turnID)
			switchRoundMode(t, master, mc, next, mode+1)
		})
	}
}
