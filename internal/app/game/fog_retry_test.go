package game

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type heldFogRead struct {
	savedFog
	started, release, done chan struct{}
}

func (m heldFogRead) FindByMatchMap(ctx context.Context, matchID, mapID uuid.UUID) ([]fog.PlayerMemory, error) {
	close(m.started)
	defer close(m.done)
	select {
	case <-m.release:
		return m.savedFog.FindByMatchMap(ctx, matchID, mapID)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func startFogRetry(t *testing.T, r *Room, c *Client) heldFogRead {
	t.Helper()
	loader := heldFogRead{savedFog: r.deps.MemoryLoader.(savedFog), started: make(chan struct{}), release: make(chan struct{}), done: make(chan struct{})}
	r.deps.MemoryLoader = loader
	go r.Run()
	t.Cleanup(func() { r.Stop(); waitForStoppedRoom(t, r) })
	if err := r.Register(c); err != nil {
		t.Fatal(err)
	}
	withinTimeout(t, 2*time.Second, "leitura da exploração", func() { <-loader.started })
	return loader
}

func TestFogRetrySkipsObsoleteRead(t *testing.T) {
	for _, change := range []string{"session", "map", "revision"} {
		t.Run(change, func(t *testing.T) {
			r, _, player, _ := newFogRetryRoom(t, nil)
			joined := NewClient(uuid.New(), nil, "outro")
			read := startFogRetry(t, r, joined)
			other, _, _, _ := newFogRetryRoom(t, nil)
			r.mu.Lock()
			switch change {
			case "session":
				r.session = other.session
			case "map":
				r.mapUUID = uuid.New()
			case "revision":
				r.mapRevision++
			}
			r.mu.Unlock()
			close(read.release)
			withinTimeout(t, 2*time.Second, "registro no mapa atual", func() { <-joined.roomReady })
			r.mu.RLock()
			defer r.mu.RUnlock()
			if !r.partialMemory {
				t.Error("a leitura da versão antiga apagou a pendência atual")
			}
			if got := drainMapFullState(t, player); got != nil {
				t.Errorf("a leitura antiga reenviou o mapa do jogador: %+v", got)
			}
			if got := drainMapFullState(t, joined); got == nil || got.MapUUID != r.mapUUID.String() || got.MapRevision != r.mapRevision {
				t.Errorf("o novo registro não recebeu a revisão atual: %+v", got)
			}
		})
	}
}

func TestFogRetryStopCancelsReadAndClosesPendingClient(t *testing.T) {
	r, _, _, _ := newFogRetryRoom(t, nil)
	joined := NewClient(uuid.New(), nil, "outro")
	read := startFogRetry(t, r, joined)
	r.Stop()
	waitForStoppedRoom(t, r)
	select {
	case <-read.done:
	default:
		t.Error("a sala parou sem cancelar a consulta")
	}
	select {
	case <-joined.done:
	default:
		t.Error("a sala deixou o cliente pendente")
	}
	if len(joined.send) != 0 || !r.partialMemory || r.ClientCount() != 0 {
		t.Fatalf("a parada publicou um retrato cancelado ou deixou conexões na sala")
	}
}

func TestFogRetryKeepsChatAndMovementLive(t *testing.T) {
	r, master, player, move := newFogRetryRoom(t, nil)
	joined := NewClient(uuid.New(), nil, "outro")
	read := startFogRetry(t, r, joined)
	withinTimeout(t, 2*time.Second, "chat e movimento durante a leitura", func() {
		r.handleClientMessage(player, []byte(`{"type":"chat","payload":{"message":"um"}}`))
		r.handleClientMessage(player, []byte(`{"type":"chat","payload":{"message":"dois"}}`))
		r.handleClientMessage(master, move)
	})
	var chats []string
	moved := false
	for !moved || len(chats) < 2 {
		var msg Message
		select {
		case raw := <-player.send:
			if err := json.Unmarshal(raw, &msg); err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a consulta reteve o chat ou o movimento")
		}
		switch msg.Type {
		case MsgTypeChatMessage:
			var chat ChatPayload
			if err := json.Unmarshal(msg.Payload, &chat); err != nil {
				t.Fatal(err)
			}
			chats = append(chats, chat.Message)
		case MsgTypeMapFullState:
			v := decodeMapFull(t, &msg)
			if len(v.Pieces) != 1 || slotPosition(v.Pieces[0].Slot) != [3]int{3, 2, 0} || len(v.Walls) != 1 {
				t.Fatalf("mapa parcial do movimento = %+v", v)
			}
			moved = true
		}
	}
	if !slices.Equal(chats, []string{"um", "dois"}) {
		t.Fatalf("chat fora de ordem: %v", chats)
	}
	close(read.release)
	withinTimeout(t, 2*time.Second, "fim do registro", func() { <-joined.roomReady })
	v := drainMapFullState(t, player)
	if v == nil || len(v.Pieces) != 1 || slotPosition(v.Pieces[0].Slot) != [3]int{3, 2, 0} || len(v.Walls) != 2 {
		t.Fatalf("mapa após recuperar a exploração = %+v", v)
	}
}

// Uma fila pequena exercita o limite de quadros sem lotar o envio do WS.
func TestFogRetryEarlyFrameLimit(t *testing.T) {
	for _, tc := range []string{"ready", "stop", "remote_exit", "remote_exit_after_ready", "waiting_exit", "waiting_exit_after_ready"} {
		t.Run(tc, func(t *testing.T) {
			r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
			c := NewClient(uuid.New(), nil, "vigia")
			if strings.HasPrefix(tc, "waiting_") {
				c.send = make(chan []byte, 3)
			} else {
				c.send = make(chan []byte, 2)
			}
			full := make(chan *Client)
			raw, drained := make(chan []byte), make(chan struct{})
			wait := fogWait{room: r, full: full, left: make(chan struct{})}
			go c.holdCommands(wait, raw, drained)
			defer c.Close()
			for _, text := range []string{"um", "dois", "três"} {
				select {
				case raw <- []byte(`{"type":"chat","payload":{"message":"` + text + `"}}`):
				case <-full:
					t.Fatal("a sala antecipou a entrada com espaço na fila")
				case <-time.After(2 * time.Second):
					t.Fatal("a leitura do cliente parou")
				}
			}
			if cap(c.send) == 2 {
				select {
				case client := <-full:
					if client != c {
						t.Fatal("a sala recebeu outra conexão")
					}
				case <-time.After(2 * time.Second):
					t.Fatal("os comandos ocuparam a fila sem liberar a entrada")
				}
			}
			if len(r.broadcast) != 0 {
				t.Fatal("um comando chegou à mesa antes dos retratos")
			}
			switch tc {
			case "remote_exit", "waiting_exit":
				c.cancelEarlyCommands(wait)
				c.SetRoom(r)
			case "remote_exit_after_ready", "waiting_exit_after_ready":
				c.SetRoom(r)
				c.cancelEarlyCommands(wait)
			case "stop":
				c.Close()
			default:
				c.SetRoom(r)
			}
			withinTimeout(t, 2*time.Second, "fim da fila de comandos", func() { <-drained })
			if tc == "stop" || tc == "remote_exit" || tc == "waiting_exit" {
				if len(r.broadcast) != 0 {
					t.Fatalf("a sala executou %d comandos depois da saída", len(r.broadcast))
				}
				return
			}
			var seen []string
			for len(r.broadcast) > 0 {
				var msg Message
				var payload ChatPayload
				if err := json.Unmarshal(<-r.broadcast, &msg); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(msg.Payload, &payload); err != nil {
					t.Fatal(err)
				}
				seen = append(seen, payload.Message)
			}
			if !slices.Equal(seen, []string{"um", "dois", "três"}) {
				t.Fatalf("chat depois dos retratos = %v", seen)
			}
		})
	}
}

func TestFogRetryClearsViewsOnLastDeparture(t *testing.T) {
	r, first, _, _ := newFogRetryRoom(t, nil)
	id := first.userUUID
	second := NewClient(id, nil, "segunda")
	startFogRetry(t, r, second)
	last := NewClient(id, nil, "última")
	if err := r.Register(last); err != nil {
		t.Fatal(err)
	}
	withinTimeout(t, 2*time.Second, "troca da aba pendente", func() { <-last.waitingForFog })

	r.mu.Lock()
	r.masterViewPieceID = "own"
	r.statusViews[id] = map[uuid.UUID][]byte{}
	r.guardViews = map[uuid.UUID][]FeintGuardPayload{id: {}}
	r.optionViews = map[uuid.UUID]ReactionOptionsUpdatedPayload{id: {}}
	r.barsCacheMu.Lock()
	r.playerBars = map[uuid.UUID][]byte{id: {}}
	r.barsCacheMu.Unlock()
	r.mu.Unlock()

	check := func(want bool, piece string) {
		t.Helper()
		// Ao aceitar o registro seguinte, Run já concluiu a saída anterior.
		if err := r.Register(NewClient(uuid.New(), nil, "outro")); err != nil {
			t.Fatal(err)
		}
		r.mu.RLock()
		defer r.mu.RUnlock()
		_, status := r.statusViews[id]
		_, guards := r.guardViews[id]
		_, options := r.optionViews[id]
		r.barsCacheMu.Lock()
		_, bars := r.playerBars[id]
		r.barsCacheMu.Unlock()
		if r.masterViewPieceID != piece || status != want || guards != want || options != want || bars != want {
			t.Fatalf("esperava presença=%t, recebi peça=%q, status=%t, guardas=%t, opções=%t, barras=%t", want, r.masterViewPieceID, status, guards, options, bars)
		}
	}
	withinTimeout(t, 2*time.Second, "saída das abas substituídas", func() {
		r.unregister <- first
		r.unregister <- second
	})
	check(true, "own")
	withinTimeout(t, 2*time.Second, "saída da última aba", func() { r.unregister <- last })
	check(false, "")
}

// A ReadPump precisa confirmar a saída sem depender de SetRoom, inclusive
// depois que Run recebeu o pedido para entrar com a exploração parcial.
func TestFogRetryRemoteCloseBeforeReady(t *testing.T) {
	for _, tc := range []string{"waiting", "full"} {
		t.Run(tc, func(t *testing.T) {
			r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
			full := make(chan *Client)
			connected := make(chan *Client, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				upgrader := websocket.Upgrader{}
				conn, err := upgrader.Upgrade(w, req, nil)
				if err != nil {
					t.Error(err)
					return
				}
				c := NewClient(r.masterUUID, conn, "mestre")
				c.send = make(chan []byte, 1)
				c.waitingForFog <- fogWait{room: r, full: full}
				connected <- c
				defer func() { _ = conn.Close() }()
				c.ReadPump()
			}))
			defer server.Close()
			defer close(r.done)
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ws.Close() }()
			master := <-connected
			defer master.Close()
			send := func() {
				t.Helper()
				if err := ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"chat","payload":{"message":"cedo"}}`)); err != nil {
					t.Fatal(err)
				}
			}
			send()
			if tc == "full" {
				send()
				withinTimeout(t, 2*time.Second, "pedido de entrada parcial", func() { <-full })
			}
			if err := ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")); err != nil {
				t.Fatal(err)
			}
			select {
			case c := <-r.unregister:
				c.SetRoom(r)
			case <-time.After(2 * time.Second):
				t.Fatal("a saída remota ainda espera a autorização para executar comandos")
			}
			if len(r.broadcast) != 0 {
				t.Fatal("a conexão executou comandos ao sair antes dos retratos")
			}
		})
	}
}
