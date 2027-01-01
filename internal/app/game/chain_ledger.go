package game

import (
	"sync"

	"github.com/google/uuid"
)

// maxChainLedger limita as correntes lembradas por conexão. Um aviso atrasado é do comando que
// ainda está saindo; as correntes de muitos turnos atrás já não têm nenhum no caminho.
const maxChainLedger = 64

// chainLedger faz a última leitura de cada corrente ficar por último na tela de uma conexão.
//
// O action_chain_updated é montado sob r.mu e muitas vezes sai depois (a abertura grava o turno
// anterior no meio), então o de outro comando, mais novo, pode passar à frente. Cada um leva um
// número tirado sob a mesma trava (Room.chainMessageLocked). O que chega atrasado não some: no
// lugar dele vai de novo a leitura mais nova já enviada, porque ele vem logo depois do
// turn_opened ou do reaction_opened a que pertence.
//
// A trava é segura até a mensagem entrar na fila. Ordem: r.mu → chainLedger → closeMu → npcCardLedger.
type chainLedger struct {
	mu   sync.Mutex
	last map[uuid.UUID]sentChain
}

type sentChain struct {
	revision uint64
	data     []byte
}

func (l *chainLedger) sendWith(id uuid.UUID, revision uint64, data []byte, send func([]byte)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if prev, ok := l.last[id]; ok && prev.revision > revision {
		send(prev.data)
		return
	}
	if l.last == nil {
		l.last = make(map[uuid.UUID]sentChain)
	}
	l.last[id] = sentChain{revision, data}
	if len(l.last) > maxChainLedger {
		oldest := id
		for k, v := range l.last {
			if v.revision < l.last[oldest].revision {
				oldest = k
			}
		}
		delete(l.last, oldest)
	}
	send(data)
}
