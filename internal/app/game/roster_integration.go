//go:build integration

package game

// ObserveMasterWait informa se o comando chegou à trava do mestre
// enquanto outro comando o impedia de prosseguir. A prova de integração
// solta a transação de controle só depois dessa chegada.
func (d *RoomDeps) ObserveMasterWait() <-chan bool {
	waits := make(chan bool, 1)
	d.beforeMasterLock = func(r *Room, exclusive bool) {
		var available bool
		if exclusive {
			available = r.masterTurnMu.TryLock()
			if available {
				r.masterTurnMu.Unlock()
			}
		} else {
			available = r.masterTurnMu.TryRLock()
			if available {
				r.masterTurnMu.RUnlock()
			}
		}
		select {
		case waits <- !available:
		default:
		}
	}
	return waits
}
