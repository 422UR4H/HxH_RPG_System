//go:build integration

package game

import "sync"

// ObserveMasterWait informa se o comando ou a retomada chegou à trava
// enquanto outro comando o impedia de prosseguir. A prova de integração
// solta a transação de controle só depois dessa chegada.
func (d *RoomDeps) ObserveMasterWait() <-chan bool {
	waits := make(chan bool, 1)
	notify := func(blocked bool) {
		select {
		case waits <- blocked:
		default:
		}
	}
	d.observeResume = func(lock *sync.RWMutex) sync.Locker {
		return observedResumeLock{RWMutex: lock, notify: notify}
	}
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
		notify(!available)
	}
	return waits
}

// O teste só pode liberar o início quando a retomada tentou mesmo tomar
// a trava. Uma sondagem antes de Lock também daria sinal sem o Lock.
type observedResumeLock struct {
	*sync.RWMutex
	notify func(bool)
}

func (l observedResumeLock) Lock() {
	if l.TryLock() {
		l.notify(false)
		return
	}
	l.notify(true)
	l.RWMutex.Lock()
}
