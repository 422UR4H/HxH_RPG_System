package game

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/google/uuid"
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
	for _, tc := range []string{"ready", "stop"} {
		t.Run(tc, func(t *testing.T) {
			r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
			c := NewClient(uuid.New(), nil, "vigia")
			c.send = make(chan []byte, 2)
			full := make(chan *Client)
			raw, drained := make(chan []byte), make(chan struct{})
			go c.holdCommands(fogWait{room: r, full: full}, raw, drained)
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
			select {
			case client := <-full:
				if client != c {
					t.Fatal("a sala recebeu outra conexão")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("os comandos ocuparam a fila sem liberar a entrada")
			}
			if len(r.broadcast) != 0 {
				t.Fatal("um comando chegou à mesa antes dos retratos")
			}
			if tc == "stop" {
				c.Close()
			} else {
				c.SetRoom(r)
			}
			withinTimeout(t, 2*time.Second, "fim da fila de comandos", func() { <-drained })
			if tc == "stop" {
				if len(r.broadcast) != 0 {
					t.Fatal("a sala executou comandos depois da parada")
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
