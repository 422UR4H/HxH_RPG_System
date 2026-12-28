package game

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

type Hub struct {
	rooms   map[uuid.UUID]*Room
	joining map[uuid.UUID]*roomEntry
	mu      sync.RWMutex
	stop    chan struct{}
}

type roomEntry struct {
	done   chan struct{}
	cancel context.CancelFunc
}

func NewHub() *Hub {
	return &Hub{
		rooms:   make(map[uuid.UUID]*Room),
		joining: make(map[uuid.UUID]*roomEntry),
		stop:    make(chan struct{}),
	}
}

func (h *Hub) Run() {
	<-h.stop
}

func (h *Hub) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.stop:
		return
	default:
		close(h.stop)
	}
	for _, entry := range h.joining {
		entry.cancel()
	}
	for _, room := range h.rooms {
		room.Stop()
	}
}

// A entrada do mestre pode reconstruir a sessão. Quem chega à mesma partida
// espera o registro dele, sem segurar a trava do hub durante as leituras.
func (h *Hub) lockEntry(ctx context.Context, id uuid.UUID) (context.Context, func()) {
	h.mu.Lock()
	for h.joining[id] != nil {
		done := h.joining[id].done
		h.mu.Unlock()
		select {
		case <-done:
		case <-h.stop:
			return nil, nil
		case <-ctx.Done():
			return nil, nil
		}
		h.mu.Lock()
	}
	select {
	case <-h.stop:
		h.mu.Unlock()
		return nil, nil
	default:
	}
	ctx, cancel := context.WithCancel(ctx)
	entry := &roomEntry{done: make(chan struct{}), cancel: cancel}
	h.joining[id] = entry
	h.mu.Unlock()
	return ctx, func() {
		cancel()
		h.mu.Lock()
		delete(h.joining, id)
		close(entry.done)
		h.mu.Unlock()
	}
}

func (h *Hub) GetOrCreateRoom(matchUUID, masterUUID uuid.UUID, deps RoomDeps) *Room {
	_, unlock := h.lockEntry(context.Background(), matchUUID)
	if unlock == nil {
		return nil
	}
	defer unlock()
	if room, ok := h.GetRoom(matchUUID); ok {
		return room
	}
	return h.publishRoom(NewRoom(matchUUID, masterUUID, deps))
}

// O chamador reservou a entrada da partida e terminou de preparar a sala.
func (h *Hub) publishRoom(room *Room) *Room {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.stop:
		return nil
	default:
	}
	h.rooms[room.matchUUID] = room
	go room.Run()
	return room
}

func (h *Hub) GetRoom(matchUUID uuid.UUID) (*Room, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	room, ok := h.rooms[matchUUID]
	if !ok || room.GetState() == RoomStateClosed {
		return nil, false
	}
	return room, ok
}

func (h *Hub) RemoveRoom(matchUUID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if room, ok := h.rooms[matchUUID]; ok {
		room.Stop()
		delete(h.rooms, matchUUID)
	}
}

func (h *Hub) RoomCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.rooms)
}
