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
