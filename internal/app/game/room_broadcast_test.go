package game

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
)

type chatStart struct{ session *matchsession.MatchSession }

func (chatStart) Start(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (s chatStart) Init(context.Context, uuid.UUID) (*matchsession.MatchSession, error) {
	return s.session, nil
}

func TestChatDuringRegistrationAndTransition(t *testing.T) {
	for _, command := range []string{"start_match", "change_map"} {
		t.Run(command, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				testChatDuringTransition(t, command)
			})
		})
	}
}

func testChatDuringTransition(t *testing.T, command string) {
	grid := mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 20, Rows: 20, CellSize: 64}
	r, player := fogRoomOn(t, grid, nil, squareSlot(2, 3))
	r.boardLoaded, r.mapUUID = true, uuid.New()
	target := r.mapUUID
	raw := []byte(`{"type":"start_match"}`)
	if command == "start_match" {
		start := chatStart{session: r.session}
		r.deps.StartMatchUC, r.deps.InitSessionUC = start, start
		r.session, r.state = nil, RoomStateLobby
	} else {
		target = uuid.New()
		store := &switchStore{boards: map[uuid.UUID]*matchboard.Board{
			target: {MapUUID: target, MatchUUID: r.matchUUID, Grid: grid},
		}}
		r.deps.MapDestination, r.deps.MapWriter = store, store
		raw = []byte(`{"type":"change_map","payload":{"mapUuid":"` + target.String() + `","expectedRevision":0}}`)
	}
	// Só a fila da sala enche. Os clientes têm espaço para os retratos e para todo o chat.
	client := func(id uuid.UUID) *Client {
		c := NewClient(id, nil, "")
		c.send = make(chan []byte, cap(r.broadcast)+20)
		return c
	}
	master, sender, old := client(r.masterUUID), client(player), client(uuid.New())
	for _, c := range []*Client{master, sender, old} {
		r.clients[c.userUUID] = c
	}
	joined := client(old.userUUID)
	release := make(chan struct{})
	r.beforeRegister = func() { <-release }
	go r.Run()
	defer r.Stop()
	if err := r.Register(joined); err != nil {
		t.Fatal(err)
	}

	// Run já aceitou a conexão. O primeiro envio do jogador fica preso
	// atrás de todas as mensagens que a sala ainda precisa distribuir.
	for range cap(r.broadcast) {
		r.broadcast <- []byte(`{"type":"chat_message","payload":{"message":"antes"}}`)
	}
	sent := make(chan struct{})
	go func() {
		r.handleClientMessage(sender, []byte(`{"type":"chat","payload":{"message":"um"}}`))
		r.handleClientMessage(sender, []byte(`{"type":"chat","payload":{"message":"dois"}}`))
		close(sent)
	}()
	synctest.Wait()
	select {
	case <-sent:
		close(release)
		t.Fatal("chat ignorou a fila cheia")
	default:
	}
	// Se o chat retém a leitura, o escritor à espera impede a leitura
	// de Run no registro e ninguém consegue liberar uma vaga na fila.
	if !r.transitionMu.TryLock() {
		close(release)
		synctest.Wait()
		t.Fatal("o chat espera vaga segurando a leitura de transitionMu")
	}
	r.transitionMu.Unlock()
	r.handleClientMessage(master, raw)
	close(release)
	synctest.Wait()
	for _, ch := range []<-chan struct{}{sent, joined.roomReady, old.done} {
		select {
		case <-ch:
		default:
			t.Fatal("o chat, a entrada ou a troca de conexão não terminou")
		}
	}
	if r.GetState() != RoomStatePlaying || r.mapUUID != target {
		t.Fatalf("a transição não terminou: %s, mapa %s", r.GetState(), r.mapUUID)
	}
	for _, c := range []*Client{master, sender, joined, old} {
		var chats int
		var board, full bool
		for len(c.send) > 0 {
			var m Message
			if err := json.Unmarshal(<-c.send, &m); err != nil {
				t.Fatal(err)
			}
			switch m.Type {
			case MsgTypeMapFullState:
				v := decodeMapFull(t, &m)
				if v.MapUUID != target.String() || c != master && len(v.VisitedMapUUIDs) > 0 {
					t.Fatalf("mapa recebido por %s: %+v", c.userUUID, v)
				}
				board = true
			case MsgTypeMatchFullState:
				full = true
			case MsgTypeChatMessage:
				if !board || c == joined && !full || c == old {
					t.Fatalf("chat antes do retrato ou para a conexão substituída: %s", c.userUUID)
				}
				if chats >= cap(r.broadcast)+2 {
					t.Fatalf("chat duplicado para %s", c.userUUID)
				}
				want := "antes"
				if chats >= cap(r.broadcast) {
					if m.SenderID != sender.userUUID {
						t.Fatalf("remetente = %s", m.SenderID)
					}
					want = []string{"um", "dois"}[chats-cap(r.broadcast)]
				}
				var payload ChatPayload
				if err := json.Unmarshal(m.Payload, &payload); err != nil || payload.Message != want {
					t.Fatalf("mensagem %d = %s, esperava %s", chats, m.Payload, want)
				}
				chats++
			}
		}
		if c != old && chats != cap(r.broadcast)+2 {
			t.Errorf("mensagens para %s = %d", c.userUUID, chats)
		}
	}
}

func TestChatPreservesErrors(t *testing.T) {
	r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
	c := NewClient(uuid.New(), nil, "")
	for _, code := range []string{"invalid_payload", "match_already_ended"} {
		if code == "match_already_ended" {
			r.endedMsg = []byte("{}")
		}
		r.handleClientMessage(c, []byte(`{"type":"chat","payload":1}`))
		if len(r.broadcast) != 0 || len(c.send) != 1 {
			t.Fatal("a recusa do chat deve ir somente ao remetente")
		}
		var m Message
		var p ErrorPayload
		if err := json.Unmarshal(<-c.send, &m); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(m.Payload, &p); err != nil || m.Type != MsgTypeError || p.Code != code {
			t.Fatalf("esperava %s, recebi %s", code, m.Payload)
		}
	}
}

func TestChatStopsWaitingWhenRoomExits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
		go r.Run()
		r.Stop()
		<-r.done
		for range cap(r.broadcast) {
			r.broadcast <- []byte("{}")
		}
		sent := make(chan struct{})
		go func() {
			r.handleClientMessage(NewClient(uuid.New(), nil, ""), []byte(`{"type":"chat","payload":{"message":"fim"}}`))
			close(sent)
		}()
		synctest.Wait()
		select {
		case <-sent:
		default:
			<-r.broadcast
			t.Error("o chat continuou esperando a sala encerrada")
		}
	})
}

func TestRoomBroadcastsAfterExit(t *testing.T) {
	for _, tc := range []struct {
		name string
		send func(*Room)
	}{
		{"single", func(r *Room) { r.Broadcast([]byte("late")) }},
		{"ordered", func(r *Room) { r.broadcastInOrder([]byte("late")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
				go r.Run()
				r.Stop()
				<-r.done
				r.Stop()
				for range cap(r.broadcast) {
					r.broadcast <- []byte("queued")
				}
				go tc.send(r)
				synctest.Wait()

				// Se sobrou um produtor bloqueado, ele ocupa a vaga assim
				// que tiramos uma mensagem, mesmo na goroutine da sequência.
				<-r.broadcast
				synctest.Wait()
				if len(r.broadcast) == cap(r.broadcast) {
					t.Fatal("o envio só terminou quando a fila ganhou uma vaga")
				}
			})
		})
	}
}

func TestOrderedBroadcastDuringExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A última conexão sai. Run já aceitou a saída e vai fechar
		// done sem ler mais nada da fila e sem passar por Stop.
		release := make(chan struct{})
		r := NewRoom(uuid.New(), uuid.New(), RoomDeps{Now: func() time.Time {
			<-release
			return time.Now()
		}})
		r.broadcast = make(chan []byte, 1)
		r.session = matchsession.NewMatchSession(r.matchUUID, nil, nil)
		r.state = RoomStatePlaying
		master := NewClient(r.masterUUID, nil, "")
		r.clients[r.masterUUID] = master
		go r.Run()
		r.unregister <- master

		r.broadcastInOrder([]byte("first"), nil, []byte("second"))
		synctest.Wait()
		full := len(r.broadcast) == cap(r.broadcast)
		close(release)
		<-r.done
		synctest.Wait()
		if !full || string(<-r.broadcast) != "first" {
			t.Fatal("a primeira mensagem deveria ocupar a única vaga antes da saída")
		}
		synctest.Wait()
		if len(r.broadcast) != 0 {
			t.Fatal("a segunda mensagem continuou esperando depois da saída de Run")
		}
	})
}

func TestOrderedBroadcastWaitsForSpace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
		r.broadcast = make(chan []byte, 1)
		master := NewClient(r.masterUUID, nil, "")
		r.clients[r.masterUUID] = master
		r.Broadcast([]byte("queued"))
		r.broadcastInOrder(nil, []byte("first"), nil, []byte("second"))
		synctest.Wait()

		go r.Run()
		defer r.Stop()
		synctest.Wait()
		for _, want := range []string{"queued", "first", "second"} {
			if len(master.send) == 0 {
				t.Fatalf("perdeu %q com a sala ativa", want)
			}
			if got := string(<-master.send); got != want {
				t.Errorf("recebi %q, esperava %q", got, want)
			}
		}
		if len(master.send) != 0 {
			t.Fatal("mensagem extra na fila do mestre")
		}
	})
}
