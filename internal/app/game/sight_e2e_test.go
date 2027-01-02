package game_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Visão (Task 10, decisões do dono 3–6): o Escondido tira a peça, as barras e os status de
// quem não está na lista dele; as barras e os status seguem a névoa; npc_added só ao mestre.
// Mesa: a do seedStatusBoard — o jogador (dono do atacante e da vítima), o bystander (dono da
// sua peça em (20,4)) e o NPC do mestre.

// pieceRemovedIDs lista, em ordem, o pieceId de todo piece_removed que o coletor recebeu.
func pieceRemovedIDs(t *testing.T, c *collector) []string {
	t.Helper()
	var out []string
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypePieceRemoved {
			continue
		}
		var p game.PieceRemovedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal piece_removed: %v", err)
		}
		out = append(out, p.PieceID)
	}
	return out
}

// piecesMovedOf lista, em ordem, todo piece_moved do coletor para a peça pieceID.
func piecesMovedOf(t *testing.T, c *collector, pieceID string) []game.PieceMovedPayload {
	t.Helper()
	var out []game.PieceMovedPayload
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypePieceMoved {
			continue
		}
		var p game.PieceMovedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal piece_moved: %v", err)
		}
		if p.PieceID == pieceID {
			out = append(out, p)
		}
	}
	return out
}

func countOf(ids []string, id string) int {
	n := 0
	for _, x := range ids {
		if x == id {
			n++
		}
	}
	return n
}

// awaitPieceRemoved espera que o coletor tenha n piece_removed de pieceID.
func awaitPieceRemoved(t *testing.T, who string, c *collector, pieceID string, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if countOf(pieceRemovedIDs(t, c), pieceID) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s: got %d piece_removed for %s, want %d", who, countOf(pieceRemovedIDs(t, c), pieceID), pieceID, n)
}

// awaitPieceMoved espera que o coletor tenha n piece_moved de pieceID.
func awaitPieceMoved(t *testing.T, who string, c *collector, pieceID string, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(piecesMovedOf(t, c, pieceID)) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s: got %d piece_moved for %s, want %d", who, len(piecesMovedOf(t, c, pieceID)), pieceID, n)
}

// firstIndexAfter é o índice da primeira mensagem do tipo want a partir de from; -1 se não há.
func firstIndexAfter(c *collector, want game.MessageType, from int) int {
	msgs := c.snapshotMessages()
	for i := from; i < len(msgs); i++ {
		if msgs[i].Type == want {
			return i
		}
	}
	return -1
}

// reconnectSight fecha a conexão de who, liga de novo e devolve a conexão nova, o coletor dela,
// o map_full_state e o match_full_state que ela recebeu.
func (f *combatFixture) reconnectSight(t *testing.T, old *websocket.Conn, who uuid.UUID) (
	*websocket.Conn, *collector, game.MapFullStatePayload, game.MatchFullStatePayload,
) {
	t.Helper()
	_ = old.Close()
	conn := connectWS(t, f.server.URL, who, f.matchUUID)
	t.Cleanup(func() { _ = conn.Close() })
	c := collectFrom(conn)
	if !c.await(game.MsgTypeMapFullState, 2*time.Second) || !c.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatalf("reconnect: got %v, want map_full_state and match_full_state", messageTypes(c.snapshotMessages()))
	}
	var match game.MatchFullStatePayload
	if err := json.Unmarshal(findMessage(t, c.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &match); err != nil {
		t.Fatalf("unmarshal match_full_state: %v", err)
	}
	return conn, c, lastMapFullState(t, c), match
}

func hasPiece(pieces []game.PieceMovedPayload, pieceID string) bool {
	for _, p := range pieces {
		if p.PieceID == pieceID {
			return true
		}
	}
	return false
}

func TestSight_HiddenRemovesPiece(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	// Escondido no NPC, percebido só pelo jogador: o bystander perde a peça, o jogador não.
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.npcID.String()}, "kind": "hidden",
		"visibility": map[string]any{"mode": "players", "playerIds": []string{f.playerUUID.String()}},
	})
	awaitStatusCount(t, "master", mc, 1)
	hiddenID := lastStatusUpdate(t, mc).StatusEffects[0].ID
	awaitPieceRemoved(t, "bystander", bc, statusNPCPieceID, 1)
	chatBarrier(t, master, mc, pc, bc)
	if n := countOf(pieceRemovedIDs(t, pc), statusNPCPieceID); n != 0 {
		t.Fatalf("owner: got %d piece_removed for the NPC, want 0", n)
	}
	if barsCarry(lastBarsUpdated(t, bc), f.npcID) {
		t.Fatal("bystander: bars_updated still lists the hidden NPC")
	}

	// O NPC anda: o bystander não sabe de nada; o jogador vê.
	sendMasterMove(t, master, f.npcID, [3]int{16, 5, 0})
	awaitPieceMoved(t, "owner", pc, statusNPCPieceID, 1)
	chatBarrier(t, master, mc, pc, bc)
	if n := len(piecesMovedOf(t, bc, statusNPCPieceID)); n != 0 {
		t.Fatalf("bystander: got %d piece_moved for the hidden NPC, want 0", n)
	}
	if n := countOf(pieceRemovedIDs(t, bc), statusNPCPieceID); n != 1 {
		t.Fatalf("bystander: got %d piece_removed for the hidden NPC, want 1", n)
	}

	// Reconectado, o bystander não recebe a peça nem as barras do NPC.
	blind, bc, mapState, matchState := f.reconnectSight(t, blind, f.bystanderUUID)
	defer blind.Close() //nolint:errcheck
	if hasPiece(mapState.Pieces, statusNPCPieceID) {
		t.Fatal("bystander reconnect: map_full_state has the hidden NPC piece")
	}
	if barsCarry(matchState.Bars, f.npcID) {
		t.Fatal("bystander reconnect: match_full_state.bars has the hidden NPC")
	}
	if !barsCarry(matchState.Bars, f.bystanderID) {
		t.Fatal("bystander reconnect: match_full_state.bars lost the bystander's own PC")
	}

	// O mestre tira o Escondido: a peça volta ao bystander, no slot de agora, e as barras dela.
	sendWS(t, master, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": hiddenID})
	awaitPieceMoved(t, "bystander", bc, statusNPCPieceID, 1)
	back := piecesMovedOf(t, bc, statusNPCPieceID)[0]
	if back.Slot.Col == nil || back.Slot.Row == nil || *back.Slot.Col != 16 || *back.Slot.Row != 5 {
		t.Fatalf("bystander: piece_moved slot = %+v, want (16,5)", back.Slot)
	}
	if !awaitCount(bc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("bystander: no bars_updated after the NPC came back")
	}
	if !barsCarry(lastBarsUpdated(t, bc), f.npcID) {
		t.Fatal("bystander: bars_updated after the reveal does not list the NPC")
	}
}

func TestSight_StatusOnEnteringSight(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "prone"})
	awaitStatusCount(t, "master", mc, 1)
	proneID := lastStatusUpdate(t, mc).StatusEffects[0].ID
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "bystander", bc, 0)

	// Entra na visão: piece_moved e só então a lista atual.
	start := len(bc.snapshotMessages())
	sendMasterMove(t, master, f.npcID, [3]int{16, 4, 0})
	awaitStatusCount(t, "bystander", bc, 1)
	moved := firstIndexAfter(bc, game.MsgTypePieceMoved, start)
	status := firstIndexAfter(bc, game.MsgTypeStatusEffectsUpdated, start)
	if moved < 0 || status < moved {
		t.Fatalf("bystander: piece_moved at %d, status_effects_updated at %d — the piece goes first", moved, status)
	}
	got := lastStatusUpdate(t, bc)
	if got.CharacterID != f.npcID {
		t.Fatalf("bystander: status for %s, want the NPC", got.CharacterID)
	}
	assertKinds(t, "bystander", got.StatusEffects, "prone")

	// Sai da visão: piece_removed, nenhum status.
	sendMasterMove(t, master, f.npcID, [3]int{4, 4, 0})
	awaitPieceRemoved(t, "bystander", bc, statusNPCPieceID, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "bystander", bc, 1)

	// Editado fora da visão: nada.
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{"statusEffectId": proneID, "alias": "Caído"})
	awaitStatusCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "bystander", bc, 1)

	// De volta à visão: a lista nova.
	sendMasterMove(t, master, f.npcID, [3]int{16, 4, 0})
	awaitStatusCount(t, "bystander", bc, 2)
	got = lastStatusUpdate(t, bc)
	assertKinds(t, "bystander", got.StatusEffects, "prone")
	if got.StatusEffects[0].Alias != "Caído" {
		t.Fatalf("bystander: alias = %q, want the edited one", got.StatusEffects[0].Alias)
	}
}

func TestSight_ClearsLastStatusAfterPieceMoved(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight, moveBoardWall)
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(player)
	defer closeLobbySocket(observer)

	// Os dois veem a peça, só o observador recebe o efeito.
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []uuid.UUID{f.npcID}, "kind": "prone",
		"visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.bystanderUUID}},
	})
	chatBarrier(t, master, mc, pc, bc)
	effects := lastStatusUpdateFor(t, bc, f.npcID).StatusEffects
	assertKinds(t, "observer", effects, "prone")
	id := effects[0].ID

	sendMasterMove(t, master, f.npcID, [3]int{4, 4, 0})
	awaitPieceRemoved(t, "observer", bc, statusNPCPieceID, 1)
	sendWS(t, master, "remove_status_effect", map[string]any{"statusEffectId": id})
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "observer", bc, 1)
	assertStatusCount(t, "master", mc, 2)
	assertEmptyStatusList(t, mc, f.npcID)

	start := len(bc.snapshotMessages())
	sendMasterMove(t, master, f.npcID, [3]int{16, 4, 0})
	chatBarrier(t, master, mc, pc, bc)
	moved := firstIndexAfter(bc, game.MsgTypePieceMoved, start)
	cleared := firstIndexAfter(bc, game.MsgTypeStatusEffectsUpdated, start)
	if moved < 0 || cleared <= moved || lastPieceMoved(t, bc).PieceID != statusNPCPieceID {
		t.Fatalf("expected NPC move then status clear, got %v", messageTypes(bc.snapshotMessages()[start:]))
	}
	assertEmptyStatusList(t, bc, f.npcID)

	// A lista vazia não se repete em outra passagem pela névoa.
	sendMasterMove(t, master, f.npcID, [3]int{4, 4, 0})
	sendMasterMove(t, master, f.npcID, [3]int{16, 4, 0})
	chatBarrier(t, master, mc, pc, bc)
	awaitPieceMoved(t, "player", pc, statusNPCPieceID, 2)
	awaitPieceMoved(t, "observer", bc, statusNPCPieceID, 2)
	assertStatusCount(t, "observer", bc, 2)
	assertStatusCount(t, "master", mc, 2)
	assertStatusCount(t, "player", pc, 0)
	for _, msg := range pc.snapshotMessages() {
		if strings.Contains(string(msg.Payload), id.String()) {
			t.Fatalf("player: %s exposed a private effect", msg.Type)
		}
	}
}

func assertEmptyStatusList(t *testing.T, c *collector, charID uuid.UUID) {
	t.Helper()
	got := lastStatusUpdate(t, c)
	if got.CharacterID != charID || got.StatusEffects == nil || len(got.StatusEffects) != 0 {
		t.Fatalf("expected statusEffects: [] for %s, got %#v", charID, got)
	}
}

func TestSight_HiddenDefersStatusClearUntilReveal(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, observer, mc, pc, bc := f.connectTable(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(observer)

	prone := applyProneAndWait(t, master, mc, f.npcID).StatusEffects[0].ID
	chatBarrier(t, master, mc, pc, bc)
	assertKinds(t, "player", lastStatusUpdateFor(t, pc, f.npcID).StatusEffects, "prone")
	assertKinds(t, "observer", lastStatusUpdateFor(t, bc, f.npcID).StatusEffects, "prone")
	sendApplyStatus(t, master, map[string]any{"characterIds": []uuid.UUID{f.npcID}, "kind": "hidden"})
	chatBarrier(t, master, mc, pc, bc)
	awaitPieceRemoved(t, "observer", bc, statusNPCPieceID, 1)
	awaitPieceRemoved(t, "player", pc, statusNPCPieceID, 1)
	hidden := lastStatusUpdate(t, mc).StatusEffects
	assertKinds(t, "master", hidden, "prone", "hidden")

	// O Caído continua na ficha, mas só o mestre pode lê-lo. O jogador
	// reconectado já começa sem esse efeito. O observador ainda tem a lista antiga.
	start := len(bc.snapshotMessages())
	closeLobbySocket(player)
	player, pc, _, _ = f.reconnectSight(t, player, f.playerUUID)
	defer closeLobbySocket(player)
	sendWS(t, master, "edit_status_effect", map[string]any{
		"statusEffectId": prone, "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{}},
	})
	sendMasterMove(t, master, f.npcID, [3]int{16, 5, 0})
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "observer", bc, 1)
	for _, msg := range append(bc.snapshotMessages()[start:], pc.snapshotMessages()...) {
		for _, secret := range []string{f.npcID.String(), statusNPCPieceID, hidden[1].ID.String(), prone.String()} {
			if strings.Contains(string(msg.Payload), secret) {
				t.Fatalf("%s exposed %s while the NPC was hidden", msg.Type, secret)
			}
		}
	}

	sendWS(t, master, "remove_status_effect", map[string]any{"statusEffectId": hidden[1].ID})
	chatBarrier(t, master, mc, pc, bc)
	awaitPieceMoved(t, "observer", bc, statusNPCPieceID, 1)
	awaitPieceMoved(t, "player", pc, statusNPCPieceID, 1)
	assertKinds(t, "master", lastStatusUpdate(t, mc).StatusEffects, "prone")
	assertStatusCount(t, "observer", bc, 2)
	assertEmptyStatusList(t, bc, f.npcID)
	assertStatusCount(t, "reconnected player", pc, 0)
}

func TestSight_BarsFollowSight(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, blind, mc, pc, _ := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	// Reconectado com o NPC fora da visão: o match_full_state do bystander não o lista.
	blind, bc, _, matchState := f.reconnectSight(t, blind, f.bystanderUUID)
	defer blind.Close() //nolint:errcheck
	if barsCarry(matchState.Bars, f.npcID) {
		t.Fatal("bystander: match_full_state.bars lists the NPC out of sight")
	}
	if !barsCarry(matchState.Bars, f.bystanderID) {
		t.Fatal("bystander: match_full_state.bars lost the bystander's own PC")
	}

	sendMasterMove(t, master, f.npcID, [3]int{16, 4, 0})
	if !awaitCount(bc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("bystander: no bars_updated when the NPC came into sight")
	}
	in := lastBarsUpdated(t, bc)
	if !barsCarry(in, f.npcID) || !barsCarry(in, f.bystanderID) {
		t.Fatalf("bystander in sight: bars = %+v, want the NPC and the own PC", in.Characters)
	}

	sendMasterMove(t, master, f.npcID, [3]int{4, 4, 0})
	if !awaitCount(bc, game.MsgTypeBarsUpdated, 2, 2*time.Second) {
		t.Fatal("bystander: no bars_updated when the NPC left sight")
	}
	out := lastBarsUpdated(t, bc)
	if barsCarry(out, f.npcID) || !barsCarry(out, f.bystanderID) {
		t.Fatalf("bystander out of sight: bars = %+v, want only the own PC side", out.Characters)
	}

	chatBarrier(t, master, mc, pc, bc)
	if !barsCarry(lastBarsUpdated(t, mc), f.npcID) {
		t.Fatal("master: bars_updated lost the NPC")
	}
}

func TestSight_NpcAddedMasterOnly(t *testing.T) {
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withAddLiveNPC(uc))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	npcID := uuid.New()
	sendAddNPC(t, master, npcID)
	if !mc.await(game.MsgTypeNPCAdded, 2*time.Second) {
		t.Fatal("master: no npc_added")
	}
	chatBarrier(t, master, mc, pc)
	if n := pc.count(game.MsgTypeNPCAdded); n != 0 {
		t.Fatalf("player: got %d npc_added, want 0 — the NPC reaches players through the fog", n)
	}
}

// Um NPC que entra na partida já Escondido (os efeitos ficam na ficha, de uma partida para a
// outra) não pode aparecer nas barras de ninguém além do mestre — nem por um instante, numa
// partida sem tabuleiro, entre a inscrição e a leitura dos efeitos.
func TestSight_LiveNPCArrivingHiddenStaysOffTheBars(t *testing.T) {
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
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 1, 2*time.Second) || !barsCarry(lastBarsUpdated(t, mc), npcID) {
		t.Fatal("master: no bars_updated listing the NPC")
	}
	chatBarrier(t, master, mc, pc, bc)
	for who, c := range map[string]*collector{"player": pc, "bystander": bc} {
		for _, m := range c.snapshotMessages() {
			if m.Type != game.MsgTypeBarsUpdated {
				continue
			}
			var p game.BarsUpdatedPayload
			if err := json.Unmarshal(m.Payload, &p); err != nil {
				t.Fatalf("unmarshal bars_updated: %v", err)
			}
			if barsCarry(p, npcID) {
				t.Fatalf("%s: a bars_updated listed the hidden NPC", who)
			}
		}
	}
}

// Nota de turno com névoa: o jogador recebe só os alvos que VÊ (Escondido ou fora da visão
// cortam); o dono sempre vê o seu; o mestre recebe o eco inteiro.
func TestTurnNoteHidesTargetsOutOfSight(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, blind, mc, _, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	f.enqueueAttackAt(t, player, f.attackerID, f.victimID)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("the attack was never queued")
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !bc.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("the bystander never got turn_opened")
	}

	sendWS(t, master, string(game.MsgTypeEnqueueMasterAction), map[string]any{
		"targetIds": []string{f.npcID.String(), f.bystanderID.String()},
		"skills":    []map[string]any{{"skillName": "Accuracy"}},
	})
	for who, c := range map[string]*collector{"master": mc, "bystander": bc} {
		if !awaitCount(c, game.MsgTypeMasterActionEnqueued, 1, 2*time.Second) {
			t.Fatalf("the %s never got the turn note echo", who)
		}
	}
	echo := func(c *collector) (json.RawMessage, []uuid.UUID) {
		t.Helper()
		msgs := c.snapshotMessages()
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Type == game.MsgTypeMasterActionEnqueued {
				var p struct {
					TargetIDs []uuid.UUID `json:"targetIds"`
				}
				if err := json.Unmarshal(msgs[i].Payload, &p); err != nil {
					t.Fatalf("unmarshal echo: %v", err)
				}
				return msgs[i].Payload, p.TargetIDs
			}
		}
		t.Fatal("no master_action_enqueued")
		return nil, nil
	}

	_, got := echo(mc)
	if len(got) != 2 || got[0] != f.npcID || got[1] != f.bystanderID {
		t.Fatalf("master echo targetIds = %v, want both", got)
	}
	raw, got := echo(bc)
	if len(got) != 1 || got[0] != f.bystanderID {
		t.Fatalf("bystander echo targetIds = %v, want only his own PC", got)
	}
	if strings.Contains(string(raw), f.npcID.String()) {
		t.Fatalf("bystander: the out-of-sight NPC id is on the wire: %s", raw)
	}
}
