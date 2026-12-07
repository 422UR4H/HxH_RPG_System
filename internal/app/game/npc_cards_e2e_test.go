package game_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Card do NPC (npc_cards, decisão do dono 2026-12-06): o jogador recebe nome, avatar e dono de
// um NPC logo antes da primeira mensagem desta conexão que o cita — nunca de um Escondido que
// ele não percebe; o mestre nunca recebe. E o controlador Escondido de um Controlado sai do
// controllerId de quem não o percebe.

// npcCardsOf devolve, em ordem, todo npc_cards que o coletor recebeu.
func npcCardsOf(t *testing.T, c *collector) []game.NPCCardsPayload {
	t.Helper()
	var out []game.NPCCardsPayload
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeNPCCards {
			continue
		}
		var p game.NPCCardsPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal npc_cards: %v", err)
		}
		out = append(out, p)
	}
	return out
}

// firstNaming é o índice da primeira mensagem (fora npc_cards) a partir de from cujo payload
// cita id; -1 se nenhuma.
func firstNaming(c *collector, id uuid.UUID, from int) int {
	needle := []byte(id.String())
	msgs := c.snapshotMessages()
	for i := from; i < len(msgs); i++ {
		if msgs[i].Type != game.MsgTypeNPCCards && bytes.Contains(msgs[i].Payload, needle) {
			return i
		}
	}
	return -1
}

// assertCardRightBefore confere que a primeira mensagem a partir de from que cita npcID é do
// tipo want e vem logo depois de um npc_cards com o card do NPC (nome da ficha, dono = mestre).
func assertCardRightBefore(t *testing.T, who string, c *collector, f *combatFixture, npcID uuid.UUID, from int, want game.MessageType) {
	t.Helper()
	i := firstNaming(c, npcID, from)
	msgs := c.snapshotMessages()
	if i < 0 {
		t.Fatalf("%s: no message names the NPC; got %v", who, messageTypes(msgs[from:]))
	}
	if msgs[i].Type != want {
		t.Fatalf("%s: the first message naming the NPC is %s, want %s (%v)", who, msgs[i].Type, want, messageTypes(msgs[from:]))
	}
	if i-1 < from || msgs[i-1].Type != game.MsgTypeNPCCards {
		t.Fatalf("%s: %s naming the NPC is not right after an npc_cards: %v", who, want, messageTypes(msgs[from:]))
	}
	var p game.NPCCardsPayload
	if err := json.Unmarshal(msgs[i-1].Payload, &p); err != nil {
		t.Fatalf("%s: unmarshal npc_cards: %v", who, err)
	}
	for _, card := range p.Cards {
		if card.CharacterID == npcID {
			if card.NickName != "Combatant" || card.MasterUUID != f.masterUUID {
				t.Fatalf("%s: card = %+v, want nickName Combatant and the master as owner", who, card)
			}
			return
		}
	}
	t.Fatalf("%s: npc_cards %+v has no card for the NPC", who, p.Cards)
}

func assertNoCards(t *testing.T, who string, c *collector) {
	t.Helper()
	if n := c.count(game.MsgTypeNPCCards); n != 0 {
		t.Fatalf("%s: got %d npc_cards, want 0", who, n)
	}
}

// seedHiddenNPC deixa o NPC Escondido (padrão: só o mestre o percebe) antes de alguém se
// ligar — direto na sessão, sem ninguém na mesa para disputar a trava.
func (f *combatFixture) seedHiddenNPC() uuid.UUID {
	id := uuid.New()
	f.session.ReplaceStatusEffects(f.npcID, []statuseffect.Effect{{
		ID: id, CharacterID: f.npcID, Kind: statuseffect.KindHidden,
		AppliedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
	}})
	return id
}

func TestNPCCardBeforeFirstSight(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	chatBarrier(t, master, mc, pc, bc)
	assertNoCards(t, "player before sight", pc)

	start := len(pc.snapshotMessages())
	sendMasterMove(t, master, f.npcID, [3]int{16, 4, 0})
	awaitPieceMoved(t, "player", pc, statusNPCPieceID, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertCardRightBefore(t, "player", pc, f, f.npcID, start, game.MsgTypePieceMoved)

	// Outra mensagem com o NPC: nenhum card novo.
	sendMasterMove(t, master, f.npcID, [3]int{16, 5, 0})
	awaitPieceMoved(t, "player", pc, statusNPCPieceID, 2)
	chatBarrier(t, master, mc, pc, bc)
	cards := npcCardsOf(t, pc)
	if len(cards) != 1 || len(cards[0].Cards) != 1 {
		t.Fatalf("player: npc_cards = %+v, want exactly one message with one card", cards)
	}
	if c := cards[0].Cards[0]; c.CharacterID != f.npcID || c.NickName != "Combatant" || c.MasterUUID != f.masterUUID {
		t.Fatalf("player: card = %+v, want the NPC %s, nickName Combatant, owned by the master", c, f.npcID)
	}
	assertNoCards(t, "master", mc)
}

func TestNPCCardBeforeTurnOpened(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	start := len(pc.snapshotMessages())
	f.enqueueAttackAt(t, master, f.npcID, f.victimID)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatalf("the NPC attack was never queued: %v", errorCodes(t, mc))
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !pc.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("player: no turn_opened")
	}
	chatBarrier(t, master, mc, pc, bc)
	assertCardRightBefore(t, "player", pc, f, f.npcID, start, game.MsgTypeTurnOpened)
	assertNoCards(t, "master", mc)
}

func TestNPCCardNeverForHidden(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(&fakeStatusEffectStore{}))
	hiddenID := f.seedHiddenNPC()
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	f.enqueueAttackAt(t, master, f.npcID, f.victimID)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatalf("the NPC attack was never queued: %v", errorCodes(t, mc))
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !pc.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("player: no turn_opened")
	}
	chatBarrier(t, master, mc, pc, bc)
	assertReduced(t, "player", rawLast(t, "player", pc, game.MsgTypeTurnOpened), "action")
	assertNoCards(t, "player", pc)
	assertNoCards(t, "bystander", bc)

	// O mestre tira o Escondido: sem tabuleiro, todos veem o NPC — o card antes da primeira
	// mensagem que o cita.
	start := len(pc.snapshotMessages())
	sendWS(t, master, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": hiddenID})
	if !awaitCount(pc, game.MsgTypeNPCCards, 1, 2*time.Second) {
		t.Fatalf("player: no npc_cards after the NPC was revealed: %v", messageTypes(pc.snapshotMessages()[start:]))
	}
	chatBarrier(t, master, mc, pc, bc)
	i := firstNaming(pc, f.npcID, start)
	if i < 1 || pc.snapshotMessages()[i-1].Type != game.MsgTypeNPCCards {
		t.Fatalf("player: the card is not right before the first message naming the NPC: %v",
			messageTypes(pc.snapshotMessages()[start:]))
	}
	assertNoCards(t, "master", mc)
}

func TestControlledHidesUnperceivedController(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(&fakeStatusEffectStore{}))
	hiddenID := f.seedHiddenNPC()
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	before := pc.count(game.MsgTypeStatusEffectsUpdated)
	got := applyAndWait(t, master, mc, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "controlled",
		"params": map[string]any{"controllerId": f.npcID.String()},
	})
	if c := got.StatusEffects[0].Params.ControllerID; c == nil || *c != f.npcID {
		t.Fatalf("master: controllerId = %v, want the NPC", c)
	}
	awaitStatusCount(t, "player", pc, before+1)
	chatBarrier(t, master, mc, pc, bc)
	raw := rawLast(t, "player", pc, game.MsgTypeStatusEffectsUpdated)
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw["statusEffects"], &list); err != nil || len(list) != 1 {
		t.Fatalf("player: statusEffects = %s (%v)", raw["statusEffects"], err)
	}
	if string(list[0]["params"]) != "{}" {
		t.Fatalf("player: params = %s, want {} — the hidden controller is cut", list[0]["params"])
	}
	assertNoCards(t, "player", pc)

	// O mestre revela o NPC: a lista volta com o controllerId, e o card vem antes.
	start := len(pc.snapshotMessages())
	sendWS(t, master, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": hiddenID})
	awaitStatusCount(t, "player", pc, before+2)
	chatBarrier(t, master, mc, pc, bc)
	var victimList *game.StatusEffectsUpdatedPayload
	for _, u := range statusUpdates(t, pc) {
		if u.CharacterID == f.victimID {
			u := u
			victimList = &u
		}
	}
	if victimList == nil || len(victimList.StatusEffects) != 1 ||
		victimList.StatusEffects[0].Params.ControllerID == nil || *victimList.StatusEffects[0].Params.ControllerID != f.npcID {
		t.Fatalf("player: the victim's list after the reveal = %+v, want controllerId = the NPC", victimList)
	}
	i := firstNaming(pc, f.npcID, start)
	if i < 1 || pc.snapshotMessages()[i-1].Type != game.MsgTypeNPCCards {
		t.Fatalf("player: the card is not right before the first message naming the NPC: %v",
			messageTypes(pc.snapshotMessages()[start:]))
	}
	assertNoCards(t, "master", mc)
}

func TestNPCCardOnReconnect(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(&fakeStatusEffectStore{}))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	chatBarrier(t, master, mc, pc, bc)
	if n := pc.count(game.MsgTypeNPCCards); n != 1 {
		t.Fatalf("player: got %d npc_cards on the first connection, want 1", n)
	}

	_ = player.Close()
	again := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer again.Close() //nolint:errcheck
	ac := collectFrom(again)
	if !ac.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("player reconnect: no match_full_state")
	}
	chatBarrier(t, master, mc, ac)
	assertCardRightBefore(t, "player reconnect", ac, f, f.npcID, 0, game.MsgTypeMatchFullState)
	if n := ac.count(game.MsgTypeNPCCards); n != 1 {
		t.Fatalf("player reconnect: got %d npc_cards, want 1", n)
	}
	assertNoCards(t, "master", mc)
}

func TestNPCCardLiveAddNPC(t *testing.T) {
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withBystander, withStatusEffects, withAddLiveNPC(uc), withStatusEffectStore(&fakeStatusEffectStore{}))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	npcID := uuid.New()
	start := len(pc.snapshotMessages())
	sendAddNPC(t, master, npcID)
	if !mc.await(game.MsgTypeNPCAdded, 2*time.Second) {
		t.Fatal("master: no npc_added")
	}
	if !awaitCount(pc, game.MsgTypeNPCCards, 1, 2*time.Second) {
		t.Fatalf("player: no npc_cards after add_npc: %v", messageTypes(pc.snapshotMessages()[start:]))
	}
	chatBarrier(t, master, mc, pc, bc)
	assertCardRightBefore(t, "player", pc, f, npcID, start, game.MsgTypeBarsUpdated)
	assertNoCards(t, "master", mc)
}

// Um NPC que entra ao vivo já Escondido (efeito guardado na ficha) nunca ganha card de quem não o
// percebe: os efeitos entram na sessão junto com ele, na mesma seção de escrita.
func TestNPCCardLiveAddNPCArrivingHidden(t *testing.T) {
	npcID := uuid.New()
	store := &fakeStatusEffectStore{effects: map[uuid.UUID][]statuseffect.Effect{npcID: {{
		ID: uuid.New(), CharacterID: npcID, Kind: statuseffect.KindHidden,
		AppliedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
	}}}}
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withBystander, withStatusEffects, withAddLiveNPC(uc), withStatusEffectStore(store))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendAddNPC(t, master, npcID)
	if !mc.await(game.MsgTypeNPCAdded, 2*time.Second) {
		t.Fatal("master: no npc_added")
	}
	// Um jogador que entra logo depois também não ganha o card.
	late := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer late.Close() //nolint:errcheck
	lc := collectFrom(late)
	if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("late player: no match_full_state")
	}
	chatBarrier(t, master, mc, bc, lc)
	assertNoCards(t, "bystander", bc)
	assertNoCards(t, "late player", lc)
	assertNoCards(t, "player", pc)
}
