package game_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func closeLobbySocket(c *websocket.Conn) {
	_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	_ = c.Close()
}

// O registro já passou pela escrita de transitionMu em masterRoom.
// A conexão anterior ainda pode enviar um comando.
func pauseMasterReload(t *testing.T, f *combatFixture) (*websocket.Conn, *collector, func()) {
	t.Helper()
	room, _ := f.hub.GetRoom(f.matchUUID)
	register := pauseLobby(t)
	room.SetLobbyHooksForTest(register.pause, nil)
	next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	t.Cleanup(func() { closeLobbySocket(next) })
	register.await(t)
	return next, collectFrom(next), register.resume
}

func holdLobbySave(t *testing.T, f *combatFixture) (await, finish func()) {
	t.Helper()
	entered, release := f.boards.holdNextSave()
	finish = sync.OnceFunc(func() { close(release) })
	t.Cleanup(finish)
	return func() {
		t.Helper()
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("a gravação do lobby não começou")
		}
	}, finish
}

// O jogador já recebeu a edição quando a nova conexão do mestre lê
// a coluna 2. Ambos precisam receber o mapa atual ainda durante a gravação.
func TestLobbyReloadDuringSave(t *testing.T) {
	for _, action := range []game.MessageType{game.MsgTypePieceMoved, game.MsgTypePieceRemoved} {
		t.Run(string(action), func(t *testing.T) {
			f := newCombatFixture(t, inLobby)
			hidden := squarePiece("hidden", uuid.New(), 4, 3)
			hidden.Visible = false
			seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{
				squarePiece(attackerPieceID, f.attackerID, 2, 3), hidden,
			}, nil)
			master, player := f.connect(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			mc, pc := collectFrom(master), collectFrom(player)
			if !pc.await(game.MsgTypeMapFullState, 2*time.Second) {
				t.Fatal("faltou o mapa inicial do jogador")
			}
			checkLobbyColumn(t, pc, "jogador", 2)

			_, nc, reload := pauseMasterReload(t, f)

			awaitSave, finish := holdLobbySave(t, f)
			if action == game.MsgTypePieceRemoved {
				sendWS(t, master, string(action), game.PieceRemovedPayload{PieceID: attackerPieceID})
				awaitPieceRemoved(t, "jogador", pc, attackerPieceID, 1)
			} else {
				sendPieceMoved(t, master, attackerPieceID, f.attackerID.String(), 3, 3)
				awaitPieceMoved(t, "jogador", pc, attackerPieceID, 1)
				if col := piecesMovedOf(t, pc, attackerPieceID)[0].Slot.Col; col == nil || *col != 3 {
					t.Fatal("faltou o aviso do arrasto para a coluna 3")
				}
			}
			awaitSave()
			reload()
			chatBarrier(t, player, pc, nc)
			if got := awaitError(t, mc); got.Code != "connection_replaced" {
				t.Fatalf("troca de conexão = %v", got)
			}
			if msgs := nc.snapshotMessages(); len(msgs) < 2 || msgs[0].Type != game.MsgTypeRoomState || msgs[1].Type != game.MsgTypeMapFullState ||
				nc.count(game.MsgTypeMapFullState) != 1 || nc.count(action) != 0 || mc.count(action) != 0 {
				t.Fatalf("avisos ao mestre antes e depois da troca = %v, %v", messageTypes(mc.snapshotMessages()), messageTypes(msgs))
			}
			if pc.count(game.MsgTypeMapFullState) != 2 || pc.count(action) != 1 ||
				firstIndexAfter(pc, game.MsgTypeMapFullState, indexOfMessage(pc.snapshotMessages(), action)+1) < 0 {
				t.Fatalf("avisos ao jogador = %v", messageTypes(pc.snapshotMessages()))
			}
			for who, c := range map[string]*collector{"mestre": nc, "jogador": pc} {
				pieces := lastMapFullState(t, c).Pieces
				if hasPiece(pieces, "hidden") != (c == nc) {
					t.Errorf("visibilidade da peça oculta para o %s", who)
				}
				if action == game.MsgTypePieceMoved {
					checkLobbyColumn(t, c, who, 3)
				} else if hasPiece(pieces, attackerPieceID) {
					t.Errorf("a peça removida voltou ao mapa do %s", who)
				}
			}
			finish()
			f.boards.awaitSaves(1, 2*time.Second)
			board, err := f.boards.Load(t.Context(), f.matchUUID)
			if err != nil || board == nil || f.boards.saveCount() != 1 {
				t.Fatalf("faltou a gravação única da edição, erro %v", err)
			}
			if action == game.MsgTypePieceRemoved {
				if len(board.Pieces) != 1 || board.Pieces[0].ID != "hidden" {
					t.Fatalf("peças gravadas = %v", board.Pieces)
				}
			} else if col, row := squareColRow(t, findPiece(t, board.Pieces, attackerPieceID)); col != 3 || row != 3 {
				t.Fatalf("posição gravada = (%d, %d)", col, row)
			}
		})
	}
}

// A gravação do mestre termina depois do arrasto do jogador. Quando
// a nova aba lê a coluna 3, a sala já aplicou a coluna 4.
func TestLobbyReloadDuringConsecutiveSaves(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 2, 3)}, nil)
	master, player := f.connect(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(player)
	mc, pc := collectFrom(master), collectFrom(player)
	next, nc, reload := pauseMasterReload(t, f)

	first, finishFirst := holdLobbySave(t, f)
	sendPieceMoved(t, master, attackerPieceID, f.attackerID.String(), 3, 3)
	awaitPieceMoved(t, "jogador", pc, attackerPieceID, 1)
	first()
	second, finishSecond := holdLobbySave(t, f)
	sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 4, 3)
	awaitPieceMoved(t, "mestre", mc, attackerPieceID, 1)
	finishFirst()
	second()
	if col, _ := storedSquare(t, f, attackerPieceID); col != 3 {
		t.Fatalf("primeira gravação na coluna %d, esperava 3", col)
	}
	reload()
	chatBarrier(t, next, pc, nc)
	checkLobbyColumn(t, nc, "mestre", 4)
	checkLobbyColumn(t, pc, "jogador", 4)

	finishSecond()
	chatBarrier(t, player, pc, nc)
	if col, _ := storedSquare(t, f, attackerPieceID); col != 4 {
		t.Fatalf("segunda gravação na coluna %d, esperava 4", col)
	}
}

func checkLobbyColumn(t *testing.T, c *collector, who string, want int) {
	t.Helper()
	p := findPayloadPiece(t, lastMapFullState(t, c).Pieces, attackerPieceID)
	if p.Slot.Col == nil {
		t.Fatalf("faltou a coluna da peça para o %s", who)
	}
	if *p.Slot.Col != want {
		t.Errorf("mapa do %s na coluna %d, esperava %d", who, *p.Slot.Col, want)
	}
}

type lobbyBoardLoad func(context.Context, uuid.UUID) (*matchboard.Board, error)

func (load lobbyBoardLoad) Load(ctx context.Context, id uuid.UUID) (*matchboard.Board, error) {
	return load(ctx, id)
}

// A consulta já leu a coluna 2, mas ainda não entregou o resultado à sala.
// Durante essa janela o jogador pode arrastar, publicar e até terminar de gravar.
func TestLobbyReloadDuringPlayerMove(t *testing.T) {
	for _, stop := range []bool{false, true} {
		name := "save finishes before reload"
		if stop {
			name = "hub stops with both operations pending"
		}
		t.Run(name, func(t *testing.T) {
			read, release := make(chan struct{}), make(chan struct{})
			f := newCombatFixture(t, inLobby, withBystander, withRoomDeps(func(d *game.RoomDeps) {
				store := d.LoadBoardUC
				first := true
				d.LoadBoardUC = lobbyBoardLoad(func(ctx context.Context, id uuid.UUID) (*matchboard.Board, error) {
					b, err := store.Load(ctx, id)
					if first {
						first = false
						return b, err
					}
					close(read)
					select {
					case <-release:
						return b, err
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				})
			}))
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 2, 3)}, nil)
			master, player, other, _, pc, oc := f.connectTable(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			defer closeLobbySocket(other)
			room, _ := f.hub.GetRoom(f.matchUUID)
			next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer closeLobbySocket(next)
			nc := collectFrom(next)
			select {
			case <-read:
			case <-time.After(2 * time.Second):
				t.Fatal("a recarga não começou")
			}

			awaitSave, finish := holdLobbySave(t, f)
			sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 3, 3)
			awaitPieceMoved(t, "observador", oc, attackerPieceID, 1)
			awaitSave()
			if stop {
				f.hub.Stop()
				if !waitUntil(2*time.Second, func() bool { return room.GetState() == game.RoomStateClosed }) {
					t.Fatal("a parada não cancelou a recarga com a gravação pendente")
				}
			} else {
				finish()
				// A recusa ao próximo comando vem da mesma ReadPump depois
				// da gravação e independe de Run, ainda na consulta do mestre.
				sendWS(t, player, string(game.MsgTypeMapStateSync), struct{}{})
				if got := awaitError(t, pc); got.Code != "forbidden" {
					t.Fatalf("resposta ao jogador = %v", got)
				}
				resume()
				chatBarrier(t, next, pc, oc, nc)
				if pc.count(game.MsgTypePieceMoved) != 0 || oc.count(game.MsgTypePieceMoved) != 1 {
					t.Fatal("o aviso deveria ir só ao observador")
				}
				checkLobbyColumn(t, nc, "mestre", 3)
				checkLobbyColumn(t, pc, "jogador", 3)
				checkLobbyColumn(t, oc, "observador", 3)
			}
			finish()
			f.boards.awaitSaves(1, 2*time.Second)
			if col, row := storedSquare(t, f, attackerPieceID); col != 3 || row != 3 {
				t.Fatalf("posição gravada = (%d, %d)", col, row)
			}
		})
	}
}

type failedLobbySave struct{}

func (failedLobbySave) Save(context.Context, *matchboard.Board, []fog.PlayerMemory) error {
	return context.DeadlineExceeded
}

func TestLobbyReloadAfterFailedSave(t *testing.T) {
	for _, change := range []string{"same attachment", "new map", "same map reattached", "detached"} {
		t.Run(change, func(t *testing.T) {
			f := newCombatFixture(t, inLobby, withRoomDeps(func(d *game.RoomDeps) {
				d.SaveBoardUC = failedLobbySave{}
			}))
			b := matchboard.Board{
				MatchUUID: f.matchUUID, MapUUID: uuid.New(), LobbyAttachedAt: time.Unix(1, 0),
				Grid: moveBoardGrid, Pieces: []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 2, 3)},
			}
			f.boards.seed(f.matchUUID, &b)
			master, player := f.connect(t)
			defer closeLobbySocket(master)
			defer closeLobbySocket(player)
			mc, pc := collectFrom(master), collectFrom(player)
			sendPieceMoved(t, master, attackerPieceID, f.attackerID.String(), 3, 3)
			chatBarrier(t, master, pc, mc)
			awaitPieceMoved(t, "jogador", pc, attackerPieceID, 1)

			// O vínculo do HTTP distingue inclusive a herança de outro
			// retrato do mesmo mapa, com novo instante de anexo.
			want := b
			switch change {
			case "new map":
				want.MapUUID = uuid.New()
				f.boards.seed(f.matchUUID, &want)
			case "same map reattached":
				want.LobbyAttachedAt = time.Unix(2, 0)
				f.boards.seed(f.matchUUID, &want)
			case "detached":
				f.boards.remove(f.matchUUID)
			}
			next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer closeLobbySocket(next)
			nc := collectFrom(next)
			if !nc.await(game.MsgTypeMapFullState, 2*time.Second) || !awaitCount(pc, game.MsgTypeMapFullState, 2, 2*time.Second) {
				t.Fatal("faltou o reenvio do mapa")
			}
			for who, c := range map[string]*collector{"mestre": nc, "jogador": pc} {
				view := lastMapFullState(t, c)
				if change == "detached" {
					if view.MapUUID != "" || len(view.Pieces) != 0 {
						t.Errorf("mapa desvinculado ainda visível para o %s", who)
					}
					continue
				}
				if view.MapUUID != want.MapUUID.String() {
					t.Errorf("o %s recebeu o mapa %s, esperava %s", who, view.MapUUID, want.MapUUID)
				}
				col := 2
				if change == "same attachment" {
					col = 3
				}
				checkLobbyColumn(t, c, who, col)
			}
		})
	}
}

// A sala já gravou a coluna 3. Um retrato posterior do mesmo anexo
// precisa entrar na próxima recarga, como entraria antes da primeira edição.
func TestLobbyReloadAfterSuccessfulSave(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	seedGeomBoard(t, f, moveBoardGrid, []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 2, 3)}, nil)
	master, player := f.connect(t)
	defer closeLobbySocket(master)
	defer closeLobbySocket(player)
	mc, pc := collectFrom(master), collectFrom(player)
	sendPieceMoved(t, master, attackerPieceID, f.attackerID.String(), 3, 3)
	chatBarrier(t, master, mc, pc)
	if col, _ := storedSquare(t, f, attackerPieceID); col != 3 {
		t.Fatalf("posição gravada na coluna %d, esperava 3", col)
	}
	b, err := f.boards.Load(t.Context(), f.matchUUID)
	if err != nil || b == nil {
		t.Fatalf("faltou o retrato, erro %v", err)
	}
	b.Pieces = []mapentity.Piece{squarePiece(attackerPieceID, f.attackerID, 5, 3)}
	f.boards.seed(f.matchUUID, b)
	next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer closeLobbySocket(next)
	nc := collectFrom(next)
	chatBarrier(t, next, pc, nc)
	checkLobbyColumn(t, nc, "mestre", 5)
	checkLobbyColumn(t, pc, "jogador", 5)
}
