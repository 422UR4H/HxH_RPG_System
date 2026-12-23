package game

import "github.com/google/uuid"

// WithSessionLockForTest roda fn sob a trava de escrita da sala (r.mu), como um comando: um
// teste que mexe direto na sessão (MatchSession não tem trava própria) não corre junto com o
// recolhimento das correntes que todo comando faz depois de responder (drainChainsAfterCommand).
func (r *Room) WithSessionLockForTest(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn()
}

// SetAfterTickChargeForTest instala o gancho que o tick do tempo real chama logo depois da
// cobrança, já fora de r.mu.
func (r *Room) SetAfterTickChargeForTest(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.afterTickCharge = fn
}

// SetAfterTickPersistForTest põe o gancho que roda no tick do tempo real depois da gravação do
// relógio, antes da decisão de avisar.
func (r *Room) SetAfterTickPersistForTest(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.afterTickPersist = fn
}

// PauseDeliveryForTest segura o envio ao cliente sem travar a sessão.
// Assim outro comando pode avançar o turno antes da confirmação da reação.
func (r *Room) PauseDeliveryForTest(id uuid.UUID) func() {
	r.mu.RLock()
	cards := r.clients[id].npcCards
	r.mu.RUnlock()
	cards.mu.Lock()
	return cards.mu.Unlock
}
