//go:build integration

package game

import "sync"

// ObserveMasterWait informa se o comando ou a retomada chegou à trava
// enquanto outro comando o impedia de prosseguir. A prova de integração
// solta a transação de controle só depois dessa chegada.
func (d *RoomDeps) ObserveMasterWait() <-chan bool {
	waits := make(chan bool, 1)
	d.beforeMasterLock = func(lock *sync.RWMutex, exclusive bool) {
		var available bool
		if exclusive {
			available = lock.TryLock()
			if available {
				lock.Unlock()
			}
		} else {
			available = lock.TryRLock()
			if available {
				lock.RUnlock()
			}
		}
		select {
		case waits <- !available:
		default:
		}
	}
	return waits
}
