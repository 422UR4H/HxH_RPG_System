package game

import mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"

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

func (r *Room) SetLobbyHooksForTest(beforeRegister, beforeRemove func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.beforeRegister = beforeRegister
	r.beforeLobbyRemove = beforeRemove
}

func (r *Room) LobbyPieceForTest(id string) (PieceMovedPayload, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.pieces[id]
	return p, ok
}

// Enquanto a publicação está suspensa, a conexão anterior já pode fechar,
// mas a nova ainda não pode entrar em clients.
func (r *Room) PauseReplacementForTest(old *Client) (<-chan struct{}, func()) {
	r.mapPublishMu.Lock()
	return old.done, r.mapPublishMu.Unlock
}

func (r *Room) StoppedForTest() <-chan struct{} { return r.done }
