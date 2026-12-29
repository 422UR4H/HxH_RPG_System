package game

import (
	"sync"

	"github.com/google/uuid"
)

// Trava só a fila desse jogador pelo livro de cards. A sessão continua
// atendendo os demais enquanto ele espera o envio da reação.
func (r *Room) PausePlayerDeliveryForTest(pid uuid.UUID) func() {
	r.mu.RLock()
	book := r.clients[pid].npcCards
	r.mu.RUnlock()
	book.mu.Lock()
	return sync.OnceFunc(book.mu.Unlock)
}
