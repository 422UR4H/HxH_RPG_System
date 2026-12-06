package game

import (
	"bytes"
	"encoding/json"
	"log"
	"slices"
	"sync"

	"github.com/google/uuid"
)

// npcCardLedger é o livro de cards de NPC de UMA conexão de jogador (decisão 5 do plano,
// 2026-12-06): o jogador recebe nome, avatar e dono de um NPC logo antes da primeira mensagem
// desta conexão que cita o id dele — peça, barras, status, turno, reação, resultado, estado
// completo, o que vier no futuro —, nunca de um Escondido que ele não percebe. Vive no Client:
// uma reconexão começa vazia e manda tudo de novo.
//
// mu é uma folha: tomada por último (a sala a toma com r.mu na mão, ordem r.mu → mu; o
// SendMessage a toma sozinho) e, com ela na mão, nada mais é travado — o enqueue é o select
// sem bloqueio do canal send.
type npcCardLedger struct {
	mu sync.Mutex
	// catalog: o card de cada NPC da sessão (personagem cujo dono no charToPlayer é o mestre).
	catalog map[uuid.UUID]NPCCardPayload
	// hidden: os NPCs Escondidos para este jogador agora (hiddenFromLocked).
	hidden map[uuid.UUID]bool
	// sent: os cards já enfileirados nesta conexão.
	sent map[uuid.UUID]bool
}

func newNPCCardLedger() *npcCardLedger {
	return &npcCardLedger{sent: make(map[uuid.UUID]bool)}
}

// reset troca o catálogo e o conjunto de Escondidos; o que já foi enviado continua enviado. Os
// mapas passam a ser do livro e não são mais mexidos por quem os montou.
func (l *npcCardLedger) reset(catalog map[uuid.UUID]NPCCardPayload, hidden map[uuid.UUID]bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.catalog = catalog
	l.hidden = hidden
}

// sendWith enfileira data e, logo antes, um npc_cards com todo NPC do catálogo que data cita,
// ainda não enviado nesta conexão e não Escondido para o jogador. Tudo sob l.mu: dois envios
// concorrentes não se intercalam entre o card e a mensagem que o pede.
func (l *npcCardLedger) sendWith(data []byte, enqueue func([]byte)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var cards []NPCCardPayload
	for id, card := range l.catalog {
		if l.sent[id] || l.hidden[id] {
			continue
		}
		if bytes.Contains(data, []byte(id.String())) {
			cards = append(cards, card)
		}
	}
	if len(cards) > 0 {
		slices.SortFunc(cards, func(a, b NPCCardPayload) int {
			return bytes.Compare(a.CharacterID[:], b.CharacterID[:])
		})
		card, err := json.Marshal(NewServerMessage(MsgTypeNPCCards, NPCCardsPayload{Cards: cards}))
		if err != nil {
			log.Printf("error marshaling npc_cards: %v", err)
		} else {
			for _, c := range cards {
				l.sent[c.CharacterID] = true
			}
			enqueue(card)
		}
	}
	enqueue(data)
}

// refreshNPCCardsLocked refaz o catálogo de cards (todo NPC da sessão, com nome e avatar da
// ficha) e, para cada jogador conectado, o conjunto dos NPCs Escondidos para ele. Chamado onde
// um dos dois pode mudar: o registro de uma conexão, a troca da sessão, a entrada de um NPC e
// toda mudança de Escondido — sempre antes de qualquer mensagem da mesma mudança sair.
//
// O chamador segura r.mu (leitura basta); cada livro tem a própria trava (r.mu → livro).
func (r *Room) refreshNPCCardsLocked() {
	catalog := make(map[uuid.UUID]NPCCardPayload)
	if r.session != nil {
		for key, owner := range r.session.GetCharToPlayer() {
			if owner != r.masterUUID {
				continue
			}
			id, err := uuid.Parse(key)
			if err != nil {
				continue
			}
			card := NPCCardPayload{CharacterID: id, MasterUUID: r.masterUUID}
			if cs, err := r.session.GetCharSheet(id); err == nil && cs != nil {
				p := cs.GetProfile()
				card.NickName = p.NickName
				if p.AvatarURL != nil {
					url := *p.AvatarURL
					card.AvatarURL = &url
				}
			}
			catalog[id] = card
		}
	}
	for pid, c := range r.clients {
		if c.npcCards == nil || pid == r.masterUUID {
			continue
		}
		var hidden map[uuid.UUID]bool
		for id := range catalog {
			if r.hiddenFromLocked(pid, id) {
				if hidden == nil {
					hidden = make(map[uuid.UUID]bool)
				}
				hidden[id] = true
			}
		}
		c.npcCards.reset(catalog, hidden)
	}
}
