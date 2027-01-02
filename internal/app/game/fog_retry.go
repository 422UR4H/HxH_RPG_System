package game

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// Só Run altera a fila. As entradas que chegam durante a mesma consulta
// compartilham a leitura e reservam um lugar por conta, na ordem de chegada.
// A conexão só entra em clients quando pode receber o primeiro retrato.
type fogRetry struct {
	ready   <-chan fogRead
	full    chan *Client
	waiting []*Client
	online  map[uuid.UUID]bool
}

type fogWait struct {
	room *Room
	full chan<- *Client
	left chan struct{}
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
	if f.full == nil {
		f.full = make(chan *Client)
		f.online = make(map[uuid.UUID]bool)
	}
	if _, ok := r.clients[client.userUUID]; ok {
		f.online[client.userUUID] = true
		delete(r.clients, client.userUUID)
	}
	client.waitingForFog <- fogWait{room: r, full: f.full}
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

// A saída de uma aba substituída não pode cancelar a espera da nova.
func (f *fogRetry) take(client *Client) bool {
	i := slices.Index(f.waiting, client)
	if i < 0 {
		return false
	}
	f.waiting = slices.Delete(f.waiting, i, i+1)
	delete(f.online, client.userUUID)
	return true
}

// Só anuncie a saída de uma conta que a sala já tinha visto entrar.
func (f *fogRetry) disconnected(r *Room, client *Client) bool {
	online := f.online[client.userUUID]
	if !f.take(client) {
		return false
	}
	if online {
		r.mu.Lock()
		r.clearClientViewsLocked(client.userUUID)
		r.mu.Unlock()
	}
	client.Close()
	return online
}

// A ReadPump continua ouvindo o fechamento enquanto esta goroutine
// guarda os comandos que chegaram antes dos retratos. A fila tem os
// limites de quadros do envio e de bytes de uma mensagem. Quando o
// próximo quadro não cabe, só este registro usa a exploração parcial.
func (c *Client) holdCommands(wait fogWait, commands <-chan []byte, drained chan<- struct{}) {
	defer close(drained)
	var queue [][]byte
	var size int
	var notify chan<- *Client
waiting:
	for {
		select {
		case <-c.done:
			return
		case <-wait.left:
			return
		case <-c.roomReady:
			break waiting
		case notify <- c:
			notify = nil
		case raw := <-commands:
			size += len(raw)
			queue = append(queue, raw)
			if len(queue) > cap(c.send) || size > maxMessageSize {
				// Mesmo sem espaço para ler outro quadro, ainda ouvimos a saída.
				commands, notify = nil, wait.full
			}
		}
	}
	// Se os dois sinais já chegaram, a saída foi necessariamente anterior
	// aos retratos. A ReadPump só pode fechar left até SetRoom.
	select {
	case <-wait.left:
		return
	default:
	}
	for _, raw := range queue {
		select {
		case <-c.done:
			return
		default:
			wait.room.handleClientMessage(c, raw)
		}
	}
}
