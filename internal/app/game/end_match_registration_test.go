package game

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func newRegistrationRoom() (*Room, *Client) {
	r := NewRoom(uuid.New(), uuid.New(), RoomDeps{
		MatchEndRepo: checkpointDuringEnd(func(appmatch.MatchEndData) error { return nil }),
	})
	r.session = matchsession.NewMatchSession(r.matchUUID, nil, nil)
	r.state, r.mapUUID, r.boardLoaded = RoomStatePlaying, uuid.New(), true
	master := NewClient(r.masterUUID, nil, "mestre")
	r.clients[master.userUUID] = master
	return r, master
}

func checkLastMessages(t *testing.T, c *Client, frame []byte, want ...MessageType) {
	t.Helper()
	var got []MessageType
	for len(c.send) > 0 {
		var msg Message
		if err := json.Unmarshal(<-c.send, &msg); err != nil {
			t.Fatal(err)
		}
		got = append(got, msg.Type)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s recebeu %v, esperava %v", c.nickname, got, want)
	}
	if closeFrame := c.closeMessage(); !slices.Equal(closeFrame, frame) {
		t.Errorf("%s recebeu fechamento %q, esperava %q", c.nickname, closeFrame, frame)
	}
}

// Run retoma a entrada depois que a sala confirmou o fim. Deixe a fila
// intacta até lá, como se a WritePump ainda tivesse uma escrita em curso.
func TestMatchEndDuringRegistrationDrainsOnlyThroughMatchEnded(t *testing.T) {
	r, master := newRegistrationRoom()
	player := NewClient(uuid.New(), nil, "jogador")

	captured, resume := make(chan struct{}), make(chan struct{})
	r.afterMapSnapshot = func() {
		close(captured)
		<-resume
	}
	go r.Run()
	defer r.Stop()
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	if err := r.Register(player); err != nil {
		t.Fatal(err)
	}
	select {
	case <-captured:
	case <-time.After(2 * time.Second):
		t.Fatal("o registro não capturou o primeiro mapa")
	}

	// Enquanto a parada ainda não chegou ao select de Run, ele pode
	// concluir o registro e atender uma saída. Nenhum dos dois avisos
	// pode entrar depois de match_ended.
	r.signalStop(func() {
		defer close(r.stop)
		go r.handleEndMatch(master, []byte(`{"storyAt":"2000-01-01T00:00:00"}`))
		for _, c := range []*Client{master, player} {
			select {
			case <-c.done:
			case <-time.After(2 * time.Second):
				t.Fatal("o fim esperou pelo primeiro mapa")
			}
		}
		release()
		select {
		case r.unregister <- player:
		case <-time.After(2 * time.Second):
			t.Fatal("a sala não retomou o atendimento")
		}
	})
	waitForStoppedRoom(t, r)
	frame := websocket.FormatCloseMessage(4002, "match ended")
	checkLastMessages(t, master, frame, MsgTypeMatchEnded)
	checkLastMessages(t, player, frame, MsgTypeRoomState, MsgTypeMatchEnded)
}

// A anterior já recebeu connection_replaced, mas continua em clients
// enquanto a nova espera para publicar o mapa.
func TestMatchEndDoesNotAppendToReplacedConnection(t *testing.T) {
	r, master := newRegistrationRoom()
	old := NewClient(uuid.New(), nil, "anterior")
	r.clients[old.userUUID] = old
	replacement := NewClient(old.userUUID, nil, "nova")
	r.mapPublishMu.Lock()
	go r.Run()
	defer r.Stop()
	release := sync.OnceFunc(r.mapPublishMu.Unlock)
	defer release()
	if err := r.Register(replacement); err != nil {
		t.Fatal(err)
	}
	select {
	case <-old.done:
	case <-time.After(2 * time.Second):
		t.Fatal("a conexão anterior não fechou")
	}
	go r.handleEndMatch(master, []byte(`{"storyAt":"2000-01-01T00:00:00"}`))
	select {
	case <-r.stop:
	case <-time.After(2 * time.Second):
		t.Fatal("o fim esperou pela troca de conexão")
	}
	release()
	waitForStoppedRoom(t, r)
	checkLastMessages(t, old, nil, MsgTypeError)
	checkLastMessages(t, replacement, websocket.FormatCloseMessage(4002, "match ended"), MsgTypeMatchEnded)
}
