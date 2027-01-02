package game_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/google/uuid"
)

// This file is the e2e guarantee for B14's server-side piece ownership check (spec §4.3,
// "Quem move o quê"): `piece_moved`/`piece_removed` are a LOBBY-ONLY pair, and even in the
// lobby a player only moves a piece that is already theirs. Every other case (master in the
// lobby, either role once a match has a session) was already covered by the fixture's
// existing tests before this file existed; what is new here is the refusal paths themselves.
//
// combatFixture.sheets (handler_test.go's fakeSheetOwnership) backs RoomDeps.SheetOwnership —
// the lobby has no charToPlayer, so this is what handlePieceMoved reads instead.

// awaitError waits for an `error` message on the collector and returns its payload.
func awaitError(t *testing.T, c *collector) game.ErrorPayload {
	t.Helper()
	if !c.await(game.MsgTypeError, 2*time.Second) {
		t.Fatal("no error message arrived")
	}
	msg := findMessage(t, c.snapshotMessages(), game.MsgTypeError)
	var p game.ErrorPayload
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	return p
}

// O mestre arrasta QUALQUER peça no lobby — inclusive uma que não é do personagem dele —
// e ela é aplicada, retransmitida para a mesa e persistida exatamente uma vez.
func TestLobbyPieceMoved_MasterMovesAnyPiece(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board — the fixture never started")
	}
	baseline := f.boards.saveCount()

	// The attacker piece belongs to f.playerUUID, not the master — proving "any piece",
	// not just one the master happens to own.
	sendPieceMoved(t, master, attackerPieceID, f.attackerID.String(), 6, 4)

	if !playerMsgs.await(game.MsgTypePieceMoved, 2*time.Second) {
		t.Fatal("the master's lobby move was never relayed to the player")
	}
	moved := findMessage(t, playerMsgs.snapshotMessages(), game.MsgTypePieceMoved)
	var mp game.PieceMovedPayload
	if err := json.Unmarshal(moved.Payload, &mp); err != nil {
		t.Fatalf("unmarshal piece_moved: %v", err)
	}
	if mp.Slot.Col == nil || *mp.Slot.Col != 6 || mp.Slot.Row == nil || *mp.Slot.Row != 4 {
		t.Fatalf("piece landed on %+v, want (6,4)", mp.Slot)
	}
	if n := masterMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("the master was echoed their own drag back %d time(s)", n)
	}
	if codes := errorCodes(t, masterMsgs); len(codes) != 0 {
		t.Fatalf("the master, who runs the lobby, was refused: %v", codes)
	}
	f.boards.awaitSaves(baseline+1, 2*time.Second)
	if got := f.boards.saveCount(); got != baseline+1 {
		t.Fatalf("saveCount = %d, want %d — a lobby move persists exactly once", got, baseline+1)
	}
}

// O jogador arrasta a peça JÁ EXISTENTE do próprio personagem, no lobby: aplicado, o mestre
// é avisado, e o remetente não recebe erro nenhum.
func TestLobbyPieceMoved_PlayerMovesOwnExistingPiece(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board — the fixture never started")
	}
	baseline := f.boards.saveCount()

	sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 6, 4)

	if !masterMsgs.await(game.MsgTypePieceMoved, 2*time.Second) {
		t.Fatal("the master was never told the player moved their own piece")
	}
	moved := findMessage(t, masterMsgs.snapshotMessages(), game.MsgTypePieceMoved)
	if moved.SenderID != f.playerUUID {
		t.Fatalf("piece_moved senderId = %s, want the mover's own UUID %s",
			moved.SenderID, f.playerUUID)
	}
	if codes := errorCodes(t, playerMsgs); len(codes) != 0 {
		t.Fatalf("the player, moving their own existing piece, was refused: %v", codes)
	}
	f.boards.awaitSaves(baseline+1, 2*time.Second)
	if got := f.boards.saveCount(); got != baseline+1 {
		t.Fatalf("saveCount = %d, want %d — a lobby move persists exactly once", got, baseline+1)
	}
}

// O jogador tenta arrastar a peça do personagem de OUTRO jogador (o "bystander"): forbidden,
// nada muda — nem a peça, nem a persistência.
func TestLobbyPieceMoved_PlayerMovingAnotherCharactersPieceIsForbidden(t *testing.T) {
	f := newCombatFixture(t, inLobby, withBystander)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board — the fixture never started")
	}
	baseline := f.boards.saveCount()

	// f.bystanderID belongs to f.bystanderUUID, not f.playerUUID — the sender here.
	sendPieceMoved(t, player, bystanderPieceID, f.bystanderID.String(), 6, 4)

	p := awaitError(t, playerMsgs)
	if p.Code != "forbidden" {
		t.Fatalf("error code = %q, want %q", p.Code, "forbidden")
	}
	if n := masterMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("a refused move was relayed to the master anyway (%d time(s))", n)
	}
	if got := f.boards.saveCount(); got != baseline {
		t.Fatalf("saveCount = %d, want %d — a refused move must not persist", got, baseline)
	}
}

// O jogador manda piece_moved com um pieceId que o tabuleiro não conhece — na prática, uma
// tentativa de CRIAR uma peça por esse caminho: forbidden. Só o mestre "põe" peça nova
// (Task 5, enqueue_master_action).
func TestLobbyPieceMoved_PlayerCannotCreateAPieceViaAnUnknownPieceID(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board — the fixture never started")
	}
	baseline := f.boards.saveCount()

	unknownPieceID := uuid.New().String()
	sendPieceMoved(t, player, unknownPieceID, f.attackerID.String(), 6, 4)

	p := awaitError(t, playerMsgs)
	if p.Code != "forbidden" {
		t.Fatalf("error code = %q, want %q", p.Code, "forbidden")
	}
	if n := masterMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("a piece was relayed for an id the board never had (%d time(s))", n)
	}
	if got := f.boards.saveCount(); got != baseline {
		t.Fatalf("saveCount = %d, want %d — a refused move must not persist", got, baseline)
	}
}

// No lobby, remover é só do mestre: o jogador é recusado sem tirar nada do tabuleiro; o
// mestre remove e o tabuleiro persiste.
func TestLobbyPieceRemoved_OnlyTheMasterMayRemove(t *testing.T) {
	t.Run("player is forbidden", func(t *testing.T) {
		f := newCombatFixture(t, inLobby)
		f.seedBoard(t)
		master, player := f.connect(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		masterMsgs := collectFrom(master)
		playerMsgs := collectFrom(player)
		if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
			t.Fatal("the player never got the board — the fixture never started")
		}
		baseline := f.boards.saveCount()

		sendWS(t, player, string(game.MsgTypePieceRemoved),
			game.PieceRemovedPayload{PieceID: attackerPieceID})

		p := awaitError(t, playerMsgs)
		if p.Code != "forbidden" {
			t.Fatalf("error code = %q, want %q", p.Code, "forbidden")
		}
		if n := masterMsgs.count(game.MsgTypePieceRemoved); n != 0 {
			t.Fatalf("a player's piece_removed reached the master anyway (%d time(s))", n)
		}
		if got := f.boards.saveCount(); got != baseline {
			t.Fatalf("saveCount = %d, want %d — a refused removal must not persist", got, baseline)
		}
	})

	t.Run("master is applied and persisted", func(t *testing.T) {
		f := newCombatFixture(t, inLobby)
		f.seedBoard(t)
		master, player := f.connect(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		masterMsgs := collectFrom(master)
		playerMsgs := collectFrom(player)
		if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
			t.Fatal("the player never got the board — the fixture never started")
		}
		baseline := f.boards.saveCount()

		sendWS(t, master, string(game.MsgTypePieceRemoved),
			game.PieceRemovedPayload{PieceID: attackerPieceID})

		if !playerMsgs.await(game.MsgTypePieceRemoved, 2*time.Second) {
			t.Fatal("the master's removal was never relayed to the player")
		}
		if codes := errorCodes(t, masterMsgs); len(codes) != 0 {
			t.Fatalf("the master's own removal was refused: %v", codes)
		}
		f.boards.awaitSaves(baseline+1, 2*time.Second)
		if got := f.boards.saveCount(); got != baseline+1 {
			t.Fatalf("saveCount = %d, want %d — a lobby removal persists exactly once",
				got, baseline+1)
		}
	})
}

// Uma vez com sessão viva (partida, não lobby), piece_moved/piece_removed são recusados
// PARA OS DOIS papéis — o mestre passa a mover/pôr/tirar peça por enqueue_master_action
// (Task 5), e o jogador só move agindo (spec §4.3, "Quem move o quê"). O brief só lista os
// dois casos de piece_moved; os dois de piece_removed entram pela mesma linha da tabela
// ("partida | jogador | só por ação | piece_moved/piece_removed recusados") e reaproveitam
// as duas mesmas mensagens — não há um texto exato distinto dado para "remove" e
// enqueue_master_action é o mesmo mecanismo citado para os dois verbos.
func TestPieceMovedAndRemoved_ForbiddenDuringAMatch(t *testing.T) {
	const (
		masterMustUseMasterAction = "Durante a partida o mestre move as peças pela ação do mestre."
		playersMoveByAction       = "Os jogadores movem pelas ações do personagem."
	)
	cases := []struct {
		name     string
		msgType  game.MessageType
		asMaster bool
		wantMsg  string
	}{
		{"master piece_moved", game.MsgTypePieceMoved, true, masterMustUseMasterAction},
		{"player piece_moved", game.MsgTypePieceMoved, false, playersMoveByAction},
		{"master piece_removed", game.MsgTypePieceRemoved, true, masterMustUseMasterAction},
		{"player piece_removed", game.MsgTypePieceRemoved, false, playersMoveByAction},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No inLobby opt: the default fixture is an already-started match, so the
			// session is live the moment the master registers (combatFixture.connect).
			f := newCombatFixture(t)
			f.seedBoard(t)

			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			masterMsgs := collectFrom(master)
			playerMsgs := collectFrom(player)
			if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("the player never got the board — the fixture never started")
			}
			baseline := f.boards.saveCount()

			sender, senderMsgs, otherMsgs := master, masterMsgs, playerMsgs
			if !tc.asMaster {
				sender, senderMsgs, otherMsgs = player, playerMsgs, masterMsgs
			}

			if tc.msgType == game.MsgTypePieceMoved {
				sendPieceMoved(t, sender, attackerPieceID, f.attackerID.String(), 6, 4)
			} else {
				sendWS(t, sender, string(game.MsgTypePieceRemoved),
					game.PieceRemovedPayload{PieceID: attackerPieceID})
			}

			p := awaitError(t, senderMsgs)
			if p.Code != "forbidden" {
				t.Fatalf("error code = %q, want %q", p.Code, "forbidden")
			}
			if p.Message != tc.wantMsg {
				t.Fatalf("error message = %q, want %q", p.Message, tc.wantMsg)
			}
			if n := otherMsgs.count(tc.msgType); n != 0 {
				t.Fatalf("a refused %s reached the other party anyway (%d time(s))",
					tc.msgType, n)
			}
			if got := f.boards.saveCount(); got != baseline {
				t.Fatalf("saveCount = %d, want %d — a refused %s must not persist",
					got, baseline, tc.msgType)
			}
		})
	}
}

// O jogador manda um piece_moved válido para a peça própria — a checagem de posse passa —,
// mas ENQUANTO essa leitura (I/O, sem r.mu) ainda está em voo, o MESTRE remove essa mesma
// peça. A aprovação ficou stale: sem o recheck atômico de applyAndRelayPieceMoveIfOwned, o
// movimento do jogador ressuscitaria a peça que o mestre acabou de tirar, retransmitindo e
// persistindo como se a remoção nunca tivesse acontecido (review round 1, Important 1).
func TestLobbyPieceMoved_ARemovalDuringTheOwnershipCheckIsNotResurrected(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board — the fixture never started")
	}
	baseline := f.boards.saveCount()

	entered, release := f.sheets.armBlock(f.attackerID)

	// Starts the player's move — its ownership check for the attacker's sheet blocks.
	sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 6, 4)

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the player's ownership check never started blocking — " +
			"this test would prove nothing about the race")
	}

	// While that check is stuck in flight, the MASTER removes the exact same piece.
	sendWS(t, master, string(game.MsgTypePieceRemoved),
		game.PieceRemovedPayload{PieceID: attackerPieceID})
	if !playerMsgs.await(game.MsgTypePieceRemoved, 2*time.Second) {
		t.Fatal("the master's removal was never relayed to the player")
	}
	f.boards.awaitSaves(baseline+1, 2*time.Second)
	afterRemoval := f.boards.saveCount()
	if afterRemoval != baseline+1 {
		t.Fatalf("saveCount after the master's removal = %d, want %d", afterRemoval, baseline+1)
	}

	// Now the player's stale-approved move is allowed to proceed.
	release()

	p := awaitError(t, playerMsgs)
	if p.Code != "forbidden" {
		t.Fatalf("error code = %q, want %q — a move approved before the removal must not "+
			"resurrect the piece", p.Code, "forbidden")
	}
	if n := masterMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("the stale-approved move was relayed to the master anyway (%d time(s)) — "+
			"the removed piece came back", n)
	}
	if got := f.boards.saveCount(); got != afterRemoval {
		t.Fatalf("saveCount = %d, want %d — the refused, stale-approved move must not persist "+
			"a resurrection on top of the removal", got, afterRemoval)
	}
}

// Só a conexão que arrastou ou apagou a peça já desenhou a mudança.
// Na troca, a mesma conta pode receber um mapa capturado antes dela.
func TestLobbyFirstMapFromReplacedSocket(t *testing.T) {
	for _, tc := range []struct {
		name             string
		remove, inFlight bool
	}{
		{name: "map before move", inFlight: true},
		{name: "move before map"},
		{name: "map before removal", remove: true, inFlight: true},
		{name: "removal before map", remove: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t, inLobby)
			hidden := squarePiece("hidden", uuid.New(), 4, 3)
			hidden.Visible = false
			seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
				squarePiece(attackerPieceID, f.attackerID, 2, 3), hidden,
			}, nil)
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			mc, pc := collectFrom(master), collectFrom(player)
			if !pc.await(game.MsgTypeMapFullState, 2*time.Second) || !mc.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("faltou o mapa inicial do lobby")
			}
			room, _ := f.hub.GetRoom(f.matchUUID)
			saves, loads := f.boards.saveCount(), f.boards.loadCount()
			sender, observer := player, master
			who, origin, other, action := f.playerUUID, pc, mc, game.MsgTypePieceMoved
			send := func() { sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 3, 3) }
			if tc.remove {
				sender, observer = master, player
				who, origin, other, action = f.masterUUID, mc, pc, game.MsgTypePieceRemoved
				send = func() { sendWS(t, master, string(action), game.PieceRemovedPayload{PieceID: attackerPieceID}) }
			}
			connect := func() *collector {
				c := connectWS(t, f.server.URL, who, f.matchUUID)
				t.Cleanup(func() { _ = c.Close() })
				return collectFrom(c)
			}
			var next *collector
			switch {
			case !tc.inFlight:
				send()
				chatBarrier(t, sender, mc, pc)
				next = connect()
			case tc.remove:
				// masterRoom já soltou transitionMu. O registro espera o
				// comando da conexão anterior passar pela conferência de client.done.
				register, remove, capture := pauseLobby(t), pauseLobby(t), pauseLobby(t)
				room.SetLobbyHooksForTest(register.pause, remove.pause)
				next = connect()
				register.await(t)
				send()
				remove.await(t)
				// A recarga reenvia o mapa ao jogador antes da captura do mestre.
				room.SetAfterMapSnapshotForTest(func() { room.SetAfterMapSnapshotForTest(capture.pause) })
				register.resume()
				capture.await(t)
				room.SetAfterMapSnapshotForTest(nil)
				if f.boards.loadCount() != loads+1 {
					t.Fatal("faltou a recarga do mestre")
				}
				remove.resume()
				if !waitUntil(2*time.Second, func() bool {
					_, exists := room.LobbyPieceForTest(attackerPieceID)
					return !exists
				}) {
					t.Fatal("a sala não removeu a peça com a captura suspensa")
				}
				capture.resume()
			default:
				entered, unblock := f.sheets.armBlock(f.attackerID)
				move := sync.OnceFunc(unblock)
				defer move()
				send()
				select {
				case <-entered:
				case <-time.After(2 * time.Second):
					t.Fatal("faltou a consulta de posse")
				}
				captured, resume := pauseMapSnapshot(room)
				defer resume()
				next = connect()
				awaitMapCapture(t, captured)
				move()
				if !waitUntil(2*time.Second, func() bool {
					p, ok := room.LobbyPieceForTest(attackerPieceID)
					return ok && p.Slot.Col != nil && *p.Slot.Col == 3
				}) {
					t.Fatal("a sala não moveu a peça com a captura suspensa")
				}
				resume()
			}
			f.boards.awaitSaves(saves+1, 2*time.Second)
			if f.boards.saveCount() != saves+1 || !next.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("faltou a gravação única ou o mapa do substituto")
			}
			chatBarrier(t, observer, other, next)
			if other.count(action) != 1 || findMessage(t, other.snapshotMessages(), action).SenderID != who {
				t.Fatalf("aviso ao outro participante = %v", messageTypes(other.snapshotMessages()))
			}
			if origin.count(action) != 0 || next.count(action) != 0 || origin.count(game.MsgTypeMapFullState) != 1 {
				t.Fatalf("eco à conta de origem, antes %v, depois %v", messageTypes(origin.snapshotMessages()), messageTypes(next.snapshotMessages()))
			}
			if tc.remove {
				board, err := f.boards.Load(context.Background(), f.matchUUID)
				if err != nil || board == nil || len(board.Pieces) != 1 || board.Pieces[0].ID != hidden.ID {
					t.Fatalf("remoção não persistida, tabuleiro %v, erro %v", board, err)
				}
			} else if col, row := storedSquare(t, f, attackerPieceID); col != 3 || row != 3 {
				t.Fatalf("posição gravada = (%d, %d)", col, row)
			}
			checkReplacementMaps(t, next, tc.remove, tc.inFlight)
		})
	}
}

func checkReplacementMaps(t *testing.T, next *collector, master, inFlight bool) {
	t.Helper()
	msgs := next.snapshotMessages()
	wantMaps := 1
	if inFlight {
		wantMaps = 2
	}
	if msgs[0].Type != game.MsgTypeRoomState || next.count(game.MsgTypeMapFullState) != wantMaps {
		t.Fatalf("substituto recebeu %v, esperava room_state e %d mapa(s)", messageTypes(msgs), wantMaps)
	}
	if inFlight {
		var first game.MapFullStatePayload
		if err := json.Unmarshal(findMessage(t, msgs, game.MsgTypeMapFullState).Payload, &first); err != nil {
			t.Fatal(err)
		}
		p := findPayloadPiece(t, first.Pieces, attackerPieceID)
		if p.Slot.Col == nil || *p.Slot.Col != 2 || hasPiece(first.Pieces, "hidden") != master {
			t.Fatalf("primeira captura incorreta, peças %v", first.Pieces)
		}
	}
	last := lastMapFullState(t, next)
	if hasPiece(last.Pieces, "hidden") != master {
		t.Fatal("o mapa atualizado não respeitou a visibilidade da peça")
	}
	if master {
		if hasPiece(last.Pieces, attackerPieceID) {
			t.Fatal("o mestre ainda vê a peça removida")
		}
		return
	}
	p := findPayloadPiece(t, last.Pieces, attackerPieceID)
	if p.Slot.Col == nil || *p.Slot.Col != 3 {
		t.Fatal("o jogador não recebeu a peça na coluna 3")
	}
}

type lobbyBarrier struct {
	entered       chan struct{}
	pause, resume func()
}

func pauseLobby(t *testing.T) lobbyBarrier {
	entered, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	t.Cleanup(resume)
	return lobbyBarrier{entered, func() { close(entered); <-release }, resume}
}

func (b lobbyBarrier) await(t *testing.T) {
	t.Helper()
	select {
	case <-b.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("a sala não atingiu a barreira")
	}
}

// Ao contrário da primeira captura, a atualização chega a uma conexão que
// já pode arrastar a própria peça. O aviso desse arrasto também pula sua conta.
func TestLobbyReplacementMapKeepsNewSocketMove(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 2, 3),
	}, nil)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	if !pc.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("faltou o primeiro mapa do jogador")
	}
	saves := f.boards.saveCount()
	room, _ := f.hub.GetRoom(f.matchUUID)
	entered, unblock := f.sheets.armBlock(f.attackerID)
	move := sync.OnceFunc(unblock)
	defer move()
	sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 3, 3)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("faltou a consulta de posse")
	}
	next := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer next.Close() //nolint:errcheck
	nc := collectFrom(next)
	if !nc.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("faltou o primeiro mapa do substituto")
	}
	first := findPayloadPiece(t, lastMapFullState(t, nc).Pieces, attackerPieceID)
	if first.Slot.Col == nil || *first.Slot.Col != 2 {
		t.Fatal("o primeiro mapa do substituto não trouxe a coluna 2")
	}
	captured, resume := pauseMapSnapshot(room)
	defer resume()
	move()
	awaitMapCapture(t, captured)
	if p, ok := room.LobbyPieceForTest(attackerPieceID); !ok || p.Slot.Col == nil || *p.Slot.Col != 3 {
		t.Fatal("a atualização não capturou a coluna 3")
	}
	// Outra consulta, agora liberada de imediato para o substituto.
	_, allow := f.sheets.armBlock(f.attackerID)
	allow()
	sendPieceMoved(t, next, attackerPieceID, f.attackerID.String(), 4, 3)
	if !waitUntil(2*time.Second, func() bool {
		p, ok := room.LobbyPieceForTest(attackerPieceID)
		return ok && p.Slot.Col != nil && *p.Slot.Col == 4
	}) {
		t.Fatal("a sala não aplicou o segundo arrasto durante a atualização")
	}
	pending, allowSave := f.boards.holdNextSave()
	save := sync.OnceFunc(func() { close(allowSave) })
	defer save()
	resume()
	select {
	case <-pending:
	case <-time.After(2 * time.Second):
		t.Fatal("a gravação não começou")
	}
	if !awaitCount(mc, game.MsgTypePieceMoved, 2, 2*time.Second) || !awaitCount(nc, game.MsgTypeMapFullState, 2, 2*time.Second) {
		t.Fatal("a gravação segurou um aviso ou a atualização do substituto")
	}
	save()
	chatBarrier(t, next, nc, mc)
	f.boards.awaitSaves(saves+2, 2*time.Second)
	if f.boards.saveCount() != saves+2 {
		t.Fatal("faltou gravar os dois arrastos")
	}
	if col, row := storedSquare(t, f, attackerPieceID); col != 4 || row != 3 {
		t.Fatalf("posição gravada = (%d, %d)", col, row)
	}
	moves := 0
	for _, msg := range mc.snapshotMessages() {
		if msg.Type != game.MsgTypePieceMoved {
			continue
		}
		moves++
		var p game.PieceMovedPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil || p.Slot.Col == nil || *p.Slot.Col != 2+moves || msg.SenderID != f.playerUUID {
			t.Fatalf("aviso %d do mestre = %s", moves, msg.Payload)
		}
	}
	if moves != 2 || nc.count(game.MsgTypePieceMoved) != 0 || nc.count(game.MsgTypeMapFullState) != 2 {
		t.Fatalf("avisos ao mestre %d, mensagens do substituto %v", moves, messageTypes(nc.snapshotMessages()))
	}
	p := findPayloadPiece(t, lastMapFullState(t, nc).Pieces, attackerPieceID)
	if p.Slot.Col == nil || *p.Slot.Col != 4 {
		t.Fatal("a gravação e o mestre chegaram à coluna 4, mas o substituto recebeu o mapa anterior")
	}
}

func TestLobbyMissingRemovalKeepsBoardUnavailableOnReplacement(t *testing.T) {
	loader := &flakyBoardLoader{outcomes: []bool{false, true}}
	f := newCombatFixture(t, inLobby, withRoomDeps(func(d *game.RoomDeps) { d.LoadBoardUC = loader }))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	pc := collectFrom(player)
	room, _ := f.hub.GetRoom(f.matchUUID)
	register, remove := pauseLobby(t), pauseLobby(t)
	room.SetLobbyHooksForTest(register.pause, remove.pause)
	next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer next.Close() //nolint:errcheck
	nc := collectFrom(next)
	register.await(t)
	sendWS(t, master, string(game.MsgTypePieceRemoved), game.PieceRemovedPayload{PieceID: attackerPieceID})
	remove.await(t)
	register.resume()
	if got := awaitError(t, nc); got.Code != "board_unavailable" || loader.count() != 2 {
		t.Fatalf("faltou o erro na recarga do mestre, recebi %v", got)
	}
	remove.resume()
	// O comando exclusivo espera a remoção inteira. A recusa do lobby
	// delimita as mensagens do mestre sem aguardar silêncio no socket.
	sendWS(t, next, string(game.MsgTypeOpenNextAction), struct{}{})
	if !awaitCount(nc, game.MsgTypeError, 2, 2*time.Second) {
		t.Fatal("o mestre não concluiu a remoção")
	}
	chatBarrier(t, next, nc, pc)
	if pc.count(game.MsgTypePieceRemoved) != 1 || nc.count(game.MsgTypePieceRemoved) != 0 {
		t.Fatal("a remoção de peça ausente só deve ser avisada ao outro participante")
	}
	if countBoardUnavailable(t, nc.snapshotMessages()) != 1 || nc.count(game.MsgTypeMapFullState) != 0 || pc.count(game.MsgTypeMapFullState) != 0 {
		t.Fatalf("o mapa vazio apagou a falha de carga, mensagens %v", messageTypes(nc.snapshotMessages()))
	}
}

// O mestre pode editar outra peça enquanto a sala prepara a atualização.
// Descartar o mapa sem recapturar perderia a remoção da primeira peça.
func TestLobbyReplacementMapKeepsBothMasterEdits(t *testing.T) {
	for _, edit := range []game.MessageType{game.MsgTypePieceMoved, game.MsgTypePieceRemoved} {
		t.Run(string(edit), func(t *testing.T) {
			f := newCombatFixture(t, inLobby)
			seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
				squarePiece(attackerPieceID, f.attackerID, 2, 3),
				squarePiece("other", uuid.New(), 2, 4),
			}, nil)
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			pc := collectFrom(player)
			room, _ := f.hub.GetRoom(f.matchUUID)
			register, remove := pauseLobby(t), pauseLobby(t)
			room.SetLobbyHooksForTest(register.pause, remove.pause)
			next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer next.Close() //nolint:errcheck
			nc := collectFrom(next)
			register.await(t)
			sendWS(t, master, string(game.MsgTypePieceRemoved), game.PieceRemovedPayload{PieceID: attackerPieceID})
			remove.await(t)
			register.resume()
			if !nc.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("faltou o primeiro mapa do novo mestre")
			}
			room.SetLobbyHooksForTest(nil, nil)
			captured, resume := pauseMapSnapshot(room)
			defer resume()
			remove.resume()
			awaitMapCapture(t, captured)
			if edit == game.MsgTypePieceMoved {
				p := findPayloadPiece(t, lastMapFullState(t, nc).Pieces, "other")
				sendPieceMoved(t, next, "other", p.CharacterID, 3, 4)
			} else {
				sendWS(t, next, string(edit), game.PieceRemovedPayload{PieceID: "other"})
			}
			if !waitUntil(2*time.Second, func() bool {
				p, exists := room.LobbyPieceForTest("other")
				if edit == game.MsgTypePieceRemoved {
					return !exists
				}
				return exists && p.Slot.Col != nil && *p.Slot.Col == 3
			}) {
				t.Fatal("o novo mestre não editou a segunda peça")
			}
			resume()
			chatBarrier(t, next, nc, pc)
			pieces := lastMapFullState(t, nc).Pieces
			if nc.count(game.MsgTypeMapFullState) != 2 || nc.count(game.MsgTypePieceRemoved)+nc.count(game.MsgTypePieceMoved) != 0 || hasPiece(pieces, attackerPieceID) {
				t.Fatalf("o novo mestre perdeu a remoção ou recebeu eco, mensagens %v", messageTypes(nc.snapshotMessages()))
			}
			if edit == game.MsgTypePieceMoved {
				p := findPayloadPiece(t, pieces, "other")
				if p.Slot.Col == nil || *p.Slot.Col != 3 {
					t.Fatal("o mapa do mestre desfez o arrasto")
				}
			} else if hasPiece(pieces, "other") {
				t.Fatal("o mapa do mestre desfez a remoção")
			}
		})
	}
}

// Os dois jogadores continuam conectados. A ordem de captura varia, por
// isso ambos arrastam a própria peça enquanto o primeiro reenvio espera.
func TestLobbyMasterReconnectKeepsPlayerMoves(t *testing.T) {
	f := newCombatFixture(t, inLobby, withBystander)
	hidden := squarePiece("hidden", uuid.New(), 5, 3)
	hidden.Visible = false
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
		squarePiece(attackerPieceID, f.attackerID, 2, 3),
		squarePiece(bystanderPieceID, f.bystanderID, 2, 4),
		hidden,
	}, nil)
	master, player, other, _, pc, oc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	room, _ := f.hub.GetRoom(f.matchUUID)
	loads, saves := f.boards.loadCount(), f.boards.saveCount()
	captured, resume := pauseMapSnapshot(room)
	defer resume()
	next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer next.Close() //nolint:errcheck
	nc := collectFrom(next)
	awaitMapCapture(t, captured)
	if f.boards.loadCount() != loads+1 {
		t.Fatal("faltou recarregar o tabuleiro do lobby")
	}
	sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 3, 3)
	sendPieceMoved(t, other, bystanderPieceID, f.bystanderID.String(), 4, 4)
	if !waitUntil(2*time.Second, func() bool {
		a, ok := room.LobbyPieceForTest(attackerPieceID)
		b, otherOK := room.LobbyPieceForTest(bystanderPieceID)
		return ok && otherOK && a.Slot.Col != nil && b.Slot.Col != nil && *a.Slot.Col == 3 && *b.Slot.Col == 4
	}) {
		t.Fatal("a sala não aplicou os dois arrastos durante a captura")
	}
	resume()
	chatBarrier(t, player, pc, oc, nc)
	chatBarrier(t, other, pc, oc, nc)
	if f.boards.saveCount() != saves+2 || nc.count(game.MsgTypePieceMoved) != 2 || !hasPiece(lastMapFullState(t, nc).Pieces, "hidden") {
		t.Fatal("faltaram gravações ou o mestre não recebeu os dois movimentos e o mapa completo")
	}
	for _, tc := range []struct {
		owner, viewer *collector
		piece         string
		id            uuid.UUID
		col           int
	}{
		{pc, oc, attackerPieceID, f.playerUUID, 3},
		{oc, pc, bystanderPieceID, f.bystanderUUID, 4},
	} {
		if col, row := storedSquare(t, f, tc.piece); col != tc.col || row != tc.col {
			t.Errorf("posição gravada de %s = (%d, %d)", tc.piece, col, row)
		}
		for name, c := range map[string]*collector{"mestre": nc, "dono": tc.owner} {
			p := findPayloadPiece(t, lastMapFullState(t, c).Pieces, tc.piece)
			if p.Slot.Col == nil {
				t.Fatalf("faltou a coluna de %s para o %s", tc.piece, name)
			}
			if *p.Slot.Col != tc.col {
				t.Errorf("mapa do %s com %s na coluna %d, esperava %d", name, tc.piece, *p.Slot.Col, tc.col)
			}
		}
		if tc.owner.count(game.MsgTypeMapFullState) != 2 || hasPiece(lastMapFullState(t, tc.owner).Pieces, "hidden") {
			t.Errorf("o dono de %s deveria receber um único reenvio sem a peça invisível", tc.piece)
		}
		moves := piecesMovedOf(t, tc.viewer, tc.piece)
		if tc.viewer.count(game.MsgTypePieceMoved) != 1 || len(moves) != 1 ||
			moves[0].Slot.Col == nil || *moves[0].Slot.Col != tc.col ||
			findMessage(t, tc.viewer.snapshotMessages(), game.MsgTypePieceMoved).SenderID != tc.id {
			t.Errorf("esperava só o aviso do movimento de %s ao outro jogador, recebi %v", tc.piece, messageTypes(tc.viewer.snapshotMessages()))
		}
	}
}
