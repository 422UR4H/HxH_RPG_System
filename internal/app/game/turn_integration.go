//go:build integration

package game

import "sync"

// PauseFirstTurnWrite permite gravar uma cobrança entre a abertura do
// turno seguinte e a cópia do anterior, sem segurar nenhuma trava de gravação.
func (d *RoomDeps) PauseFirstTurnWrite() (<-chan struct{}, func()) {
	ready, resume := make(chan struct{}), make(chan struct{})
	d.beforeTurnWrite = sync.OnceFunc(func() {
		close(ready)
		<-resume
	})
	return ready, sync.OnceFunc(func() { close(resume) })
}

// ObserveNextRoll sinaliza quando o próximo comando de teste entra sob r.mu.
// Outra leitura da sala já observa o resultado ou a decisão de esperar.
func (r *Room) ObserveNextRoll() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	arrived := make(chan struct{})
	r.deps.observeSkillTestChange = func() func() {
		r.deps.observeSkillTestChange = nil
		close(arrived)
		return func() {}
	}
	return arrived
}
