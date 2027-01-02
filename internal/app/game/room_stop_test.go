package game

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRoomStopFinishesAcceptedRegistration(t *testing.T) {
	r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
	r.session, _, _ = racingSessionWithTwoActors(t)
	r.state = RoomStatePlaying
	c := NewClient(r.masterUUID, nil, "mestre")

	// Run já recebeu o registro, mas ainda não começou a entregar o
	// retrato. A parada de uma sala pronta preserva essa entrega.
	r.transitionMu.Lock()
	go r.Run()
	err := r.Register(c)
	r.Stop()
	r.transitionMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	waitForStoppedRoom(t, r)
	select {
	case <-c.roomReady:
	default:
		t.Fatal("a sala descartou um registro já aceito")
	}
}

func TestRoomStopReservesCloseBeforeSignal(t *testing.T) {
	hub := NewHub()
	room := hub.GetOrCreateRoom(uuid.New(), uuid.New(), RoomDeps{})
	hubDone := make(chan struct{})
	room.signalStop(func() {
		// A primeira chamada já decidiu fechar. O hub entra com stop ainda aberto.
		go func() {
			hub.Stop()
			close(hubDone)
		}()
		<-hub.stop
	})

	// Só esperamos o retorno do hub fora da trava. Adiar o sinal da primeira
	// chamada até aqui garante que o hub encontrou o canal aberto ao tentar parar.
	select {
	case <-hubDone:
	case <-time.After(2 * time.Second):
		t.Fatal("hub did not return from Stop")
	}
	select {
	case <-room.stop:
		t.Fatal("hub claimed a second close while the first was pending")
	default:
		close(room.stop)
	}
	waitForStoppedRoom(t, room)
}

func TestConcurrentRoomAndHubStop(t *testing.T) {
	hub := NewHub()
	roomID := uuid.New()
	room := hub.GetOrCreateRoom(roomID, uuid.New(), RoomDeps{})
	start := make(chan struct{})
	var stops sync.WaitGroup
	for _, stop := range []func(){room.Stop, hub.Stop, func() { hub.RemoveRoom(roomID) }} {
		stops.Go(func() {
			<-start
			stop()
		})
	}
	close(start)
	stops.Wait()
	room.Stop()
	hub.Stop()
	waitForStoppedRoom(t, room)
}

func waitForStoppedRoom(t *testing.T, room *Room) {
	t.Helper()
	select {
	case <-room.done:
	case <-time.After(2 * time.Second):
		t.Fatal("room did not stop serving")
	}
	if room.GetState() != RoomStateClosed {
		t.Fatal("room did not close")
	}
}
