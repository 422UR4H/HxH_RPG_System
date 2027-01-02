//go:build integration

package round_test

import (
	"bytes"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Interrompe uma única confirmação no protocolo do PostgreSQL. No controle
// o banco recebe ROLLBACK. No outro caso só se perde a resposta ao COMMIT.
type startWire struct {
	io.Reader
	io.Writer
	armed               *atomic.Bool
	rollback            bool
	starting, loseReply bool
	interrupt           func()
}

func (w *startWire) Write(p []byte) (int, error) {
	// GetMatch também usa uma transação. Só o UPDATE identifica a do início.
	if bytes.Contains(p, []byte("SET game_start_at")) {
		w.starting = true
	}
	if w.starting && bytes.HasSuffix(p, []byte("commit\x00")) && w.armed.CompareAndSwap(true, false) {
		w.loseReply = true
		if w.rollback {
			rollback, err := (&pgproto3.Query{String: "rollback"}).Encode(nil)
			if err != nil {
				return 0, err
			}
			if _, err = w.Writer.Write(rollback); err != nil {
				return 0, err
			}
			return len(p), nil
		}
	}
	return w.Writer.Write(p)
}

func (w *startWire) Read(p []byte) (int, error) {
	n, err := w.Reader.Read(p)
	if w.loseReply && n > 0 {
		w.loseReply = false
		w.interrupt()
		return 0, io.ErrUnexpectedEOF
	}
	return n, err
}

func interruptedStart(t *testing.T, rollback bool) (*openingTable, *websocket.Conn, func()) {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(pgtest.GetDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	var armed atomic.Bool
	interrupted, resume := make(chan struct{}), make(chan struct{})
	cfg.ConnConfig.BuildFrontend = func(r io.Reader, w io.Writer) *pgproto3.Frontend {
		wire := &startWire{Reader: r, Writer: w, armed: &armed, rollback: rollback, interrupt: func() {
			close(interrupted)
			<-resume
		}}
		return pgproto3.NewFrontend(wire, wire)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := newOpeningTable(t, pool, true)
	master := f.lobby(t, f.master)
	// O mapa anexado depois de abrir o lobby precisa chegar à sessão.
	f.attach(t)
	release := sync.OnceFunc(func() { close(resume) })
	t.Cleanup(release)
	armed.Store(true)
	command(t, master, "start_match", struct{}{})
	select {
	case <-interrupted:
	case <-time.After(5 * time.Second):
		t.Fatal("o início não chegou à confirmação")
	}
	return f, master, release
}

func (f *openingTable) verifyStart(t *testing.T, master *websocket.Conn, at time.Time) {
	t.Helper()
	player := f.connect(t, f.player)
	f.filtered(t, player, game.MsgTypeRoomState, game.MsgTypeMatchFullState)
	if got := f.startedAt(t); !at.IsZero() && !at.Equal(got) {
		t.Errorf("início mudou de %v para %v", at, got)
	}
	f.checkOpenPairs(t, 1)
	f.turns(t, master, player)
}

func TestMatchStartLostConfirmation(t *testing.T) {
	pgtest.SetupTestDB(t).Close()
	t.Run("committed", func(t *testing.T) {
		f, master, release := interruptedStart(t, false)
		at := f.startedAt(t)
		release()
		readWS(t, master, game.MsgTypeMatchStarted, nil)
		f.verifyStart(t, master, at)
	})
	t.Run("rolled back", func(t *testing.T) {
		f, master, release := interruptedStart(t, true)
		release()
		var p game.ErrorPayload
		readWS(t, master, game.MsgTypeError, &p)
		if p.Code != "forbidden" {
			t.Fatalf("início desfeito = %+v", p)
		}
		if started, err := pgmatch.NewRepository(f.pool).IsStarted(t.Context(), f.match); err != nil || started {
			t.Fatalf("início sem COMMIT = %t, erro = %v", started, err)
		}
		command(t, master, "start_match", struct{}{})
		readWS(t, master, game.MsgTypeMatchStarted, nil)
		f.verifyStart(t, master, time.Time{})
	})
}

// A escrita já terminou, mas a conexão ainda espera a resposta. Bloqueie
// a conferência na linha da partida para cancelar apenas essa leitura.
func (f *openingTable) failConfirmationRead(t *testing.T, master *websocket.Conn, release func()) {
	t.Helper()
	db := liveNPCMatch{pool: f.pool}
	row := db.hold(t, "SELECT uuid FROM matches WHERE uuid=$1 FOR UPDATE", f.match)
	release()
	db.waitBlocked(t, row, "game_start_at")
	waiting := f.waitingPlayer(t)
	db.cancelBlocked(t, row, "game_start_at")
	var p game.ErrorPayload
	readWS(t, master, game.MsgTypeError, &p)
	if p.Code != "forbidden" {
		t.Fatalf("confirmação indisponível = %+v", p)
	}
	if msg := f.playerMessage(t, waiting); msg.Type != game.MsgTypeLobbyNotOpen {
		t.Fatalf("jogador recebeu %s com confirmação pendente", msg.Type)
	}
	if _, _, err := waiting.ReadMessage(); !websocket.IsCloseError(err, 4001) {
		t.Fatalf("fechamento do jogador = %v", err)
	}
	retry := f.connect(t, f.master)
	db.waitBlocked(t, row, "game_start_at")
	db.cancelBlocked(t, row, "game_start_at")
	readWS(t, retry, game.MsgTypeError, &p)
	if _, _, err := retry.ReadMessage(); p.Code != "game_error" || !websocket.IsCloseError(err, 1013) {
		t.Fatalf("reconexão sem confirmação = %+v, fechamento = %v", p, err)
	}
	if err := row.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	command(t, master, "chat", game.ChatPayload{Message: "aguardando"})
	readWS(t, master, game.MsgTypeChatMessage, nil)
}

func (f *openingTable) checkKickRefused(t *testing.T, master *websocket.Conn) {
	t.Helper()
	command(t, master, "kick_player", game.KickPlayerPayload{PlayerUUID: f.player})
	// Expulsar um jogador desconectado não gera aviso. O eco no mesmo
	// socket confirma que a sala já processou o pedido.
	command(t, master, "chat", game.ChatPayload{Message: "depois da expulsão"})
	var reply struct {
		Type    game.MessageType  `json:"type"`
		Payload game.ErrorPayload `json:"payload"`
	}
	if err := master.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := master.ReadJSON(&reply); err != nil {
		t.Fatal(err)
	}
	if reply.Type != game.MsgTypeError || reply.Payload.Code != "forbidden" {
		t.Errorf("kick_player com confirmação pendente = %+v", reply)
	}
	if reply.Type != game.MsgTypeChatMessage {
		readWS(t, master, game.MsgTypeChatMessage, nil)
	}
	var status string
	err := f.pool.QueryRow(t.Context(), `
		SELECT status FROM enrollments
		WHERE match_uuid = $1 AND character_sheet_uuid = $2`, f.match, f.pc).Scan(&status)
	if err != nil || status != "accepted" {
		t.Errorf("inscrição após kick_player = %q, erro = %v", status, err)
	}
}

func TestMatchStartAfterConfirmationReadFailure(t *testing.T) {
	pgtest.SetupTestDB(t).Close()
	for _, tc := range []struct {
		name                string
		rollback, reconnect bool
	}{
		{name: "same socket"},
		{name: "reconnect", reconnect: true},
		{name: "same socket after rollback", rollback: true},
		{name: "reconnect after rollback", rollback: true, reconnect: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, master, release := interruptedStart(t, tc.rollback)
			var at time.Time
			if !tc.rollback {
				at = f.startedAt(t)
			}
			f.failConfirmationRead(t, master, release)
			if tc.rollback {
				f.checkKickRefused(t, master)
			}
			if tc.reconnect && !tc.rollback {
				master = f.connect(t, f.master)
				readWS(t, master, game.MsgTypeMatchFullState, nil)
			} else {
				if tc.reconnect {
					master = f.lobby(t, f.master)
				}
				command(t, master, "start_match", struct{}{})
				readWS(t, master, game.MsgTypeMatchStarted, nil)
			}
			f.verifyStart(t, master, at)
		})
	}
}

func TestMatchStartStopsDuringConfirmation(t *testing.T) {
	pgtest.SetupTestDB(t).Close()
	f, _, release := interruptedStart(t, false)
	db := liveNPCMatch{pool: f.pool, hub: f.hub, match: f.match}
	row := db.hold(t, "SELECT uuid FROM matches WHERE uuid=$1 FOR UPDATE", f.match)
	release()
	db.waitBlocked(t, row, "game_start_at")
	waiting := f.waitingPlayer(t)
	f.hub.Stop()
	_ = waiting.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, raw, err := waiting.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNoStatusReceived, websocket.CloseAbnormalClosure) {
		t.Fatalf("jogador durante a parada = %s, erro = %v", raw, err)
	}
	db.waitClosed(t)
	if err := row.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.reopenAfterStop(t)
}

func TestMatchStartWaitsForPreviousTransaction(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	f := newOpeningTable(t, pool, true)
	// O gateway usa um savepoint dentro da transação externa. Outra
	// conexão ainda vê game_start_at nulo até o COMMIT dessa transação.
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	at := time.Now().UTC().Truncate(time.Microsecond)
	if err := pgmatch.NewRepository(tx).StartMatch(t.Context(), f.match, at); err != nil {
		t.Fatal(err)
	}
	master := f.connect(t, f.master)
	liveNPCMatch{pool: pool}.waitBlocked(t, tx, "game_start_at")
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	readWS(t, master, game.MsgTypeMatchFullState, nil)
	f.verifyStart(t, master, at)
}
