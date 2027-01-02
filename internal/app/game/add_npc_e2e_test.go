package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// add_npc puts a master-controlled character into the match over the socket, driven against
// a real Room and a real session, exactly as TestE2E_EditAction drives edit_action. The use
// case is the only mock: it stands in for the DB write + sheet load, and records whether it
// was reached at all — "the room refused before touching the database" is half of what the
// refusal tests assert.

// recordingAddLiveNPC stands in for AddLiveNPCUC: it hands back a real sheet (or a scripted
// error) and records every input it was called with.
type recordingAddLiveNPC struct {
	mu    sync.Mutex
	calls []appmatch.AddMatchNPCInput
	sheet *csSheet.CharacterSheet
	err   error
}

func (m *recordingAddLiveNPC) Execute(
	_ context.Context, in *appmatch.AddMatchNPCInput,
) (*csSheet.CharacterSheet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, *in)
	if m.err != nil {
		return nil, m.err
	}
	return m.sheet, nil
}

func (m *recordingAddLiveNPC) snapshot() []appmatch.AddMatchNPCInput {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]appmatch.AddMatchNPCInput(nil), m.calls...)
}

func sendAddNPC(t *testing.T, conn *websocket.Conn, sheetUUID uuid.UUID) {
	t.Helper()
	sendWS(t, conn, string(game.MsgTypeAddNPC), game.AddNPCPayload{CharacterSheetUUID: sheetUUID})
}

// errorCodes lists the codes of every error a collector has gathered, in arrival order.
func errorCodes(t *testing.T, c *collector) []string {
	t.Helper()
	var out []string
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeError {
			continue
		}
		var p game.ErrorPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal error payload: %v", err)
		}
		out = append(out, p.Code)
	}
	return out
}

// npcAddedIDs lists the characterId of every npc_added a collector has gathered, in order.
func npcAddedIDs(t *testing.T, c *collector) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeNPCAdded {
			continue
		}
		var p game.NPCAddedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal npc_added: %v", err)
		}
		out = append(out, p.CharacterID)
	}
	return out
}

func barsCarry(p game.BarsUpdatedPayload, charID uuid.UUID) bool {
	for _, c := range p.Characters {
		if c.CharacterID == charID {
			return true
		}
	}
	return false
}

// O caminho feliz: o mestre põe um NPC numa sala viva. Só o mestre ouve npc_added (decisão do
// dono 3); a mesa recebe barras NOVAS (seq maior) que já contam o NPC — e, a prova de que a sessão viva o conhece de
// verdade, o mestre consegue enfileirar uma ação com ele como ator logo em seguida.
func TestE2E_AddNPCPutsTheNPCIntoTheLiveSession(t *testing.T) {
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withAddLiveNPC(uc))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	// A bars_updated already sent, so "newer" below has something to beat. Only the master
	// gets this one: an enqueue changes nothing a player may see (spec 2026-11-04 D1).
	f.enqueueAttack(t, player)
	if !masterMsgs.await(game.MsgTypeBarsUpdated, 2*time.Second) {
		t.Fatal("no bars_updated after the enqueue — the fixture never started")
	}
	baseline := lastBarsUpdated(t, masterMsgs).Seq
	masterBars := masterMsgs.count(game.MsgTypeBarsUpdated)
	playerBars := playerMsgs.count(game.MsgTypeBarsUpdated)

	npcID := uuid.New()
	sendAddNPC(t, master, npcID)

	if !masterMsgs.await(game.MsgTypeNPCAdded, 2*time.Second) {
		t.Fatalf("the master never received npc_added; they received: %v",
			messageTypes(masterMsgs.snapshotMessages()))
	}
	if ids := npcAddedIDs(t, masterMsgs); len(ids) != 1 || ids[0] != npcID {
		t.Fatalf("the master got npc_added for %v, want exactly [%s]", ids, npcID)
	}

	for name, tc := range map[string]struct {
		c      *collector
		before int
	}{"master": {masterMsgs, masterBars}, "player": {playerMsgs, playerBars}} {
		if !awaitCount(tc.c, game.MsgTypeBarsUpdated, tc.before+1, 2*time.Second) {
			t.Fatalf("the %s never received a bars_updated after add_npc", name)
		}
		bars := lastBarsUpdated(t, tc.c)
		if bars.Seq <= baseline {
			t.Fatalf("the %s's bars_updated after add_npc has seq %d, want > %d — a stale seq "+
				"would lose to the snapshot it is meant to replace", name, bars.Seq, baseline)
		}
		if !barsCarry(bars, npcID) {
			t.Fatalf("the %s's bars_updated after add_npc does not list the NPC %s", name, npcID)
		}
	}

	calls := uc.snapshot()
	if len(calls) != 1 {
		t.Fatalf("the use case was called %d time(s), want 1", len(calls))
	}
	want := appmatch.AddMatchNPCInput{RequesterUUID: f.masterUUID, MatchUUID: f.matchUUID, SheetUUID: npcID}
	if calls[0] != want {
		t.Fatalf("the use case got %+v, want %+v", calls[0], want)
	}

	// The live session knows the NPC: the master can act through it.
	f.enqueueAttackFrom(t, master, npcID)
	if !masterMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatalf("the master could not enqueue an action for the NPC; errors: %v",
			errorCodes(t, masterMsgs))
	}
	if codes := errorCodes(t, masterMsgs); len(codes) != 0 {
		t.Fatalf("the master received errors along the way: %v", codes)
	}
	// O npc_added não chega ao jogador: o NPC chega a ele pela névoa.
	chatBarrier(t, master, masterMsgs, playerMsgs)
	if n := playerMsgs.count(game.MsgTypeNPCAdded); n != 0 {
		t.Fatalf("the player got %d npc_added, want 0", n)
	}
}

// Um jogador não põe NPC na mesa — e a recusa vem antes do banco: o use case nem é chamado.
func TestE2E_AddNPCFromAPlayerIsForbidden(t *testing.T) {
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withAddLiveNPC(uc))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	sendAddNPC(t, player, uuid.New())
	if code := awaitErrorCode(t, player, 2*time.Second); code != "forbidden" {
		t.Fatalf("error code = %q, want forbidden", code)
	}
	// The refusal is sent from the same goroutine, before the use case would be reached, so
	// by the time it has arrived the call either happened or never will.
	if n := len(uc.snapshot()); n != 0 {
		t.Fatalf("the use case was called %d time(s) for a player's add_npc, want 0", n)
	}
}

// O mesmo NPC duas vezes: o banco tolera (o UC é chamado de novo — Decisão 2), a SESSÃO recusa,
// e o mestre não ouve um segundo npc_added (o jogador não ouve nenhum — decisão do dono 3).
func TestE2E_AddNPCTwiceIsRefusedByTheSession(t *testing.T) {
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withAddLiveNPC(uc))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	npcID := uuid.New()
	sendAddNPC(t, master, npcID)
	if !masterMsgs.await(game.MsgTypeNPCAdded, 2*time.Second) {
		t.Fatal("the first add_npc never produced npc_added")
	}

	sendAddNPC(t, master, npcID)
	if !masterMsgs.await(game.MsgTypeError, 2*time.Second) {
		t.Fatal("the second add_npc of the same NPC was not refused")
	}
	if codes := errorCodes(t, masterMsgs); len(codes) != 1 || codes[0] != "npc_already_in_match" {
		t.Fatalf("error codes = %v, want [npc_already_in_match]", codes)
	}
	if n := len(uc.snapshot()); n != 2 {
		t.Fatalf("the use case was called %d time(s), want 2 — the database tolerates the "+
			"duplicate, it is the session that refuses it", n)
	}

	// The barrier. A SECOND, different NPC: the master must end up with exactly [first,
	// second], in that order, and a stray duplicate announcement would show up between them.
	second := uuid.New()
	sendAddNPC(t, master, second)
	if !awaitCount(masterMsgs, game.MsgTypeNPCAdded, 2, 2*time.Second) {
		t.Fatal("the master never heard about the second NPC")
	}
	ids := npcAddedIDs(t, masterMsgs)
	if len(ids) != 2 || ids[0] != npcID || ids[1] != second {
		t.Fatalf("the master got npc_added for %v, want [%s %s] — the refused duplicate was "+
			"announced anyway", ids, npcID, second)
	}
	chatBarrier(t, master, masterMsgs, playerMsgs)
	if n := playerMsgs.count(game.MsgTypeNPCAdded); n != 0 {
		t.Fatalf("the player got %d npc_added, want 0", n)
	}
}

// O use case recusa: cada erro do pacote match vira o código que o front sabe tratar, e a
// sessão fica intocada — o mestre não consegue agir pelo NPC recusado.
func TestE2E_AddNPCMapsTheUseCaseErrors(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{appmatch.ErrNotMatchMaster, "forbidden"},
		{appmatch.ErrMatchNotFound, "not_found"},
		{appmatch.ErrCharacterSheetNotFound, "not_found"},
		{appmatch.ErrSheetNotNPC, "invalid_npc"},
		{appmatch.ErrSheetNotOwnedByMaster, "invalid_npc"},
		{appmatch.ErrMatchAlreadyFinished, "invalid_npc"},
		{errors.New("connection reset by peer"), "game_error"},
	}
	for _, tc := range cases {
		t.Run(tc.code+"/"+tc.err.Error(), func(t *testing.T) {
			uc := &recordingAddLiveNPC{err: tc.err}
			f := newCombatFixture(t, withAddLiveNPC(uc))
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			masterMsgs := collectFrom(master)

			npcID := uuid.New()
			sendAddNPC(t, master, npcID)
			if !masterMsgs.await(game.MsgTypeError, 2*time.Second) {
				t.Fatal("the refused add_npc produced no error")
			}
			if codes := errorCodes(t, masterMsgs); len(codes) != 1 || codes[0] != tc.code {
				t.Fatalf("error codes = %v, want [%s]", codes, tc.code)
			}

			// The session was not touched: acting through the refused NPC fails.
			f.enqueueAttackFrom(t, master, npcID)
			if !awaitCount(masterMsgs, game.MsgTypeError, 2, 2*time.Second) {
				t.Fatal("the master enqueued an action for an NPC the use case refused")
			}
			if n := masterMsgs.count(game.MsgTypeNPCAdded); n != 0 {
				t.Fatalf("a refused add_npc was announced %d time(s)", n)
			}
			if n := masterMsgs.count(game.MsgTypeActionEnqueued); n != 0 {
				t.Fatal("the master enqueued an action for an NPC the use case refused")
			}
		})
	}
}

// Payload sem ficha — ou que nem é JSON de objeto — não chega ao banco.
func TestE2E_AddNPCWithAnInvalidPayloadIsRefused(t *testing.T) {
	for name, payload := range map[string]any{
		"zero uuid":   game.AddNPCPayload{},
		"wrong shape": []int{1, 2, 3},
	} {
		t.Run(name, func(t *testing.T) {
			uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
			f := newCombatFixture(t, withAddLiveNPC(uc))
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck

			sendWS(t, master, string(game.MsgTypeAddNPC), payload)
			if code := awaitErrorCode(t, master, 2*time.Second); code != "invalid_payload" {
				t.Fatalf("error code = %q, want invalid_payload", code)
			}
			if n := len(uc.snapshot()); n != 0 {
				t.Fatalf("the use case was called %d time(s) for an invalid payload, want 0", n)
			}
		})
	}
}

// Sala sem sessão (lobby — Decisão 3): o banco é gravado (o Init trará o NPC quando a partida
// começar) e o mestre ouve npc_added (só ele — decisão do dono 3) — mas não há barras para
// publicar.
func TestE2E_AddNPCInTheLobbyRostersItWithoutBars(t *testing.T) {
	uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
	f := newCombatFixture(t, withAddLiveNPC(uc), inLobby)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	npcID := uuid.New()
	sendAddNPC(t, master, npcID)
	if !masterMsgs.await(game.MsgTypeNPCAdded, 2*time.Second) {
		t.Fatalf("the master never received npc_added in the lobby; they received: %v",
			messageTypes(masterMsgs.snapshotMessages()))
	}
	if n := len(uc.snapshot()); n != 1 {
		t.Fatalf("the use case was called %d time(s), want 1 — the lobby still rosters the NPC", n)
	}

	// The barrier: a chat goes out through the same r.broadcast the bars would, and is sent
	// after the add_npc arm returned (the master's messages are handled one at a time), so a
	// bars_updated from that arm would have to be queued no later than this lands.
	sendWS(t, master, string(game.MsgTypeChat), map[string]any{"message": "barrier"})
	if !playerMsgs.await(game.MsgTypeChatMessage, 2*time.Second) {
		t.Fatal("the chat barrier never arrived")
	}
	for name, c := range map[string]*collector{"master": masterMsgs, "player": playerMsgs} {
		if n := c.count(game.MsgTypeBarsUpdated); n != 0 {
			t.Fatalf("the %s got %d bars_updated in a lobby, which has no bars", name, n)
		}
		if codes := errorCodes(t, c); len(codes) != 0 {
			t.Fatalf("the %s received errors: %v", name, codes)
		}
	}
	if n := playerMsgs.count(game.MsgTypeNPCAdded); n != 0 {
		t.Fatalf("the player got %d npc_added in the lobby, want 0", n)
	}
}

func seedUnconfirmedNPC(t *testing.T, f *combatFixture, npc uuid.UUID) {
	t.Helper()
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 2, 3),
		squarePiece("npc", npc, 4, 3),
	}, nil)
}

func TestAddNPCRefreshesWatchedPC(t *testing.T) {
	for _, tc := range []struct {
		name           string
		online, hidden bool
	}{
		{"visible", true, false},
		{"offline owner", false, false},
		{"hidden", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			npc := uuid.New()
			store := &fakeStatusEffectStore{}
			if tc.hidden {
				store.effects = map[uuid.UUID][]statuseffect.Effect{npc: {{
					ID: uuid.New(), CharacterID: npc, Kind: statuseffect.KindHidden,
					AppliedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
				}}}
			}
			uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
			f := newCombatFixture(t, withAddLiveNPC(uc), withStatusEffectStore(store))
			seedUnconfirmedNPC(t, f, npc)
			master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer master.Close() //nolint:errcheck
			mc := collectFrom(master)
			if !mc.await(game.MsgTypeMatchFullState, 2*time.Second) || !hasPiece(lastMapFullState(t, mc).Pieces, "npc") {
				t.Fatal("faltou a peça no mapa do mestre")
			}
			var pc *collector
			clients := []*collector{mc}
			if tc.online {
				player := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
				defer player.Close() //nolint:errcheck
				pc = collectFrom(player)
				if !pc.await(game.MsgTypeMatchFullState, 2*time.Second) || hasPiece(lastMapFullState(t, pc).Pieces, "npc") {
					t.Fatal("o jogador deveria começar sem o NPC")
				}
				clients = append(clients, pc)
			}
			sendWS(t, master, string(game.MsgTypeWatchPieceView), game.WatchPieceViewPayload{PieceID: attackerPieceID})
			before := lastOf[game.PieceViewPayload](t, mc, game.MsgTypePieceView)
			if !slices.Equal(before.PieceIDs, []string{attackerPieceID}) {
				t.Fatalf("perspectiva antes da inscrição = %v", before.PieceIDs)
			}
			sendAddNPC(t, master, npc)
			chatBarrier(t, master, clients...)
			if !slices.Equal(npcAddedIDs(t, mc), []uuid.UUID{npc}) {
				t.Fatal("faltou confirmar a inscrição ao mestre")
			}
			if pc != nil {
				if tc.hidden {
					assertNoCards(t, "jogador", pc)
					if firstNaming(pc, npc, 0) >= 0 {
						t.Fatal("o jogador recebeu o NPC Escondido")
					}
				} else {
					assertCardRightBefore(t, "jogador", pc, f, npc, 0, game.MsgTypePieceMoved)
				}
			}
			want := []string{attackerPieceID}
			if !tc.hidden {
				want = []string{"npc", attackerPieceID}
			}
			after := lastOf[game.PieceViewPayload](t, mc, game.MsgTypePieceView)
			if mc.count(game.MsgTypePieceView) != 2 || after.PieceID != attackerPieceID || !slices.Equal(after.PieceIDs, want) {
				t.Fatalf("esperava nova perspectiva %v, última = %v, mensagens = %v", want, after.PieceIDs, messageTypes(mc.snapshotMessages()))
			}
		})
	}
}

type heldLiveNPC struct {
	sheet            *csSheet.CharacterSheet
	started, release chan struct{}
}

func (u heldLiveNPC) Execute(context.Context, *appmatch.AddMatchNPCInput) (*csSheet.CharacterSheet, error) {
	close(u.started)
	<-u.release
	return u.sheet, nil
}

func TestAddNPCAndOwnerMap(t *testing.T) {
	for _, first := range []string{"map", "enrollment"} {
		t.Run(first, func(t *testing.T) {
			npc := uuid.New()
			uc := heldLiveNPC{sheet: newCombatSheet(t), started: make(chan struct{}), release: make(chan struct{})}
			f := newCombatFixture(t, withAddLiveNPC(uc))
			seedUnconfirmedNPC(t, f, npc)
			resumeNPC := sync.OnceFunc(func() { close(uc.release) })
			defer resumeNPC()
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			mc, pc := collectFrom(master), collectFrom(player)
			if !pc.await(game.MsgTypeMatchFullState, 2*time.Second) || !mc.await(game.MsgTypeMatchFullState, 2*time.Second) {
				t.Fatal("faltou o estado inicial")
			}
			sendAddNPC(t, master, npc)
			select {
			case <-uc.started:
			case <-time.After(2 * time.Second):
				t.Fatal("a inscrição não começou")
			}
			next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer next.Close() //nolint:errcheck
			nc := collectFrom(next)
			if !nc.await(game.MsgTypeMatchFullState, 2*time.Second) {
				t.Fatal("faltou o estado da nova conexão do mestre")
			}
			chatBarrier(t, next, pc, nc)
			start := len(pc.snapshotMessages())
			move := func() { sendMasterMove(t, next, f.attackerID, [3]int{3, 3, 0}) }
			if first == "map" {
				room, _ := f.hub.GetRoom(f.matchUUID)
				captured, release := make(chan struct{}), make(chan struct{})
				resumeMap := sync.OnceFunc(func() { close(release) })
				defer resumeMap()
				room.SetAfterMapSnapshotForTest(func() {
					close(captured)
					<-release
				})
				move()
				select {
				case <-captured:
				case <-time.After(2 * time.Second):
					t.Fatal("o movimento não chegou à captura durante a inscrição")
				}
				resumeNPC()
				// Espere a disputa pela publicação ou, se faltar a exclusão,
				// a confirmação da inscrição antes da entrega do mapa antigo.
				if !waitUntil(2*time.Second, func() bool {
					return room.MapWriterWaitingForTest() || nc.count(game.MsgTypeNPCAdded) > 0
				}) {
					t.Fatal("a inscrição não chegou à publicação")
				}
				resumeMap()
			} else {
				resumeNPC()
				awaitPieceMoved(t, "jogador", pc, "npc", 1)
				move()
			}
			if !nc.await(game.MsgTypeNPCAdded, 2*time.Second) {
				t.Fatal("faltou confirmar a inscrição")
			}
			chatBarrier(t, next, pc, nc)
			assertCardRightBefore(t, "jogador", pc, f, npc, start, game.MsgTypePieceMoved)
			board := firstIndexAfter(pc, game.MsgTypeMapFullState, start)
			piece := firstNaming(pc, npc, start)
			hasNPC := hasPiece(lastMapFullState(t, pc).Pieces, "npc")
			if board < 0 || (first == "map" && (piece < board || hasNPC)) || (first == "enrollment" && (piece > board || !hasNPC)) {
				t.Fatalf("mapa do dono com NPC = %t, mensagens = %v", hasNPC, messageTypes(pc.snapshotMessages()[start:]))
			}
			if !waitUntil(2*time.Second, func() bool {
				return pc.count(game.MsgTypeBarsUpdated) > 0 && barsCarry(lastBarsUpdated(t, pc), npc)
			}) {
				t.Fatal("faltaram as barras do NPC visível")
			}
		})
	}
}
