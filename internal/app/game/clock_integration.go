//go:build integration

package game

import "sync"

// PauseFirstClockSnapshot segura o primeiro comando antes da cópia para
// o Save, sem r.mu. O tick ainda pode cobrar na sessão.
func (d *RoomDeps) PauseFirstClockSnapshot() (<-chan struct{}, func()) {
	return clockBarrier(&d.beforeClockSnapshot)
}

// PauseTickAfterCharge segura o tick depois de cobrar, antes de gravar.
// Assim o teste lê no banco apenas o que o comando levou.
func (r *Room) PauseTickAfterCharge() (<-chan struct{}, func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return clockBarrier(&r.afterTickCharge)
}

func clockBarrier(hook *func()) (<-chan struct{}, func()) {
	ready, resume := make(chan struct{}), make(chan struct{})
	*hook = sync.OnceFunc(func() {
		close(ready)
		<-resume
	})
	return ready, sync.OnceFunc(func() { close(resume) })
}
