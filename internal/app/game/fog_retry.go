package game

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// Só Run altera a fila. As entradas que chegam durante a mesma consulta
// compartilham a leitura e reservam um lugar por conta, na ordem de chegada.
// A conexão só entra em clients quando pode receber o primeiro retrato.
type fogRetry struct {
	ready   <-chan fogRead
	waiting []*Client
}

type fogRead struct {
	session          *matchsession.MatchSession
	mapID            uuid.UUID
	revision         int64
	memories         []fog.PlayerMemory
	failed, canceled bool
}

func (f *fogRetry) previous(id uuid.UUID) *Client {
	for _, c := range f.waiting {
		if c.userUUID == id {
			return c
		}
	}
	return nil
}

// Run segura r.mu ao capturar a sessão e o mapa. Só a consulta sai
// da goroutine da sala. O resultado sempre tem lugar no canal.
func (f *fogRetry) waitLocked(r *Room, client *Client) {
	delete(r.clients, client.userUUID)
	for i, c := range f.waiting {
		if c.userUUID == client.userUUID {
			f.waiting[i] = client
			return
		}
	}
	f.waiting = append(f.waiting, client)
	if f.ready != nil {
		return
	}

	result := fogRead{session: r.session, mapID: r.mapUUID, revision: r.mapRevision}
	ready := make(chan fogRead, 1)
	ctx, cancel := r.contextUntilStop()
	f.ready = ready
	go func() {
		defer cancel()
		memories, err := r.readPlayerMemories(ctx, result.mapID)
		result.memories = memories
		result.failed = err != nil
		result.canceled = err != nil && ctx.Err() != nil
		ready <- result
	}()
}
