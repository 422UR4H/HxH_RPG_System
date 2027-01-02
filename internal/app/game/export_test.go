package game

import (
	"sync"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
)

// WithSessionLockForTest roda fn sob a trava de escrita da sala (r.mu), como um comando: um
// teste que mexe direto na sessão (MatchSession não tem trava própria) não corre junto com o
// recolhimento das correntes que todo comando faz depois de responder (drainChainsAfterCommand).
func (r *Room) WithSessionLockForTest(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn()
}

// ObserveNextSkillTestForTest sinaliza a entrada sob r.mu e o retorno, mesmo
// quando o fim já fechou o socket e não há outra mensagem a esperar.
func (r *Room) ObserveNextSkillTestForTest() (arrived, done <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	start, finish := make(chan struct{}), make(chan struct{})
	r.deps.observeSkillTestChange = func() func() {
		close(start)
		r.deps.observeSkillTestChange = nil
		return func() { close(finish) }
	}
	return start, finish
}

// ObserveExclusiveCommandForTest sinaliza a chegada do primeiro comando
// exclusivo do mestre, enquanto a gravação do jogador ainda está retida.
func (d *RoomDeps) ObserveExclusiveCommandForTest() <-chan struct{} {
	arrived := make(chan struct{})
	notify := sync.OnceFunc(func() { close(arrived) })
	d.beforeMasterLock = func(_ *sync.RWMutex, exclusive bool) {
		if exclusive {
			notify()
		}
	}
	return arrived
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

// PauseResolutionForTest segura a prévia sem travar a sessão. Outro comando
// pode editar ou avançar o turno antes que a confirmação termine.
func (r *Room) PauseResolutionForTest() func() {
	r.resolutionSendMu.Lock()
	return r.resolutionSendMu.Unlock
}

func (r *Room) SetAfterSessionWallUpdateForTest(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.afterSessionWallUpdate = fn
}

func (r *Room) TryWallCopiesForTest(id string) (board, session mapentity.WallSegment, readable bool) {
	if !r.mu.TryRLock() {
		return board, session, false
	}
	defer r.mu.RUnlock()
	session, _ = r.session.GetWall(id)
	return r.walls[id], session, true
}

func (r *Room) SetAfterMapSnapshotForTest(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.afterMapSnapshot = fn
}
