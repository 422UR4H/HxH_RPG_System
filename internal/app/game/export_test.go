package game

// WithSessionLockForTest roda fn sob a trava de escrita da sala (r.mu), como um comando: um
// teste que mexe direto na sessão (MatchSession não tem trava própria) não corre junto com o
// recolhimento das correntes que todo comando faz depois de responder (drainChainsAfterCommand).
func (r *Room) WithSessionLockForTest(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn()
}
