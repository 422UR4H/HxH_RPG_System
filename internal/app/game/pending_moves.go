package game

import "github.com/google/uuid"

const MsgTypePendingMoves MessageType = "pending_moves"

type PendingMove struct {
	ActionID uuid.UUID `json:"actionId"`
	ActorID  uuid.UUID `json:"actorId"`
	Category string    `json:"category"`
	From     *[3]int   `json:"from,omitempty"`
	Position *[3]int   `json:"position,omitempty"`
}
type PendingMovesPayload struct {
	MapRevision int64         `json:"mapRevision"`
	Moves       []PendingMove `json:"moves"`
}

// A troca instala o tabuleiro e recalcula a fila na mesma seção crítica.
// Arrumar, a execução de um trecho e uma fuga também podem mudar as origens.
func (r *Room) rebaseMovesLocked() {
	if r.session == nil {
		return
	}
	r.session.RebaseMoves(func(id uuid.UUID) *[3]int {
		from, _ := r.pieceSlotOf(id.String())
		return from
	})
}

// A projeção é uma atualização das ações já na fila. Mandar só ao dono e ao
// mestre evita até mesmo revelar a existência de uma declaração aos demais.
// SendMessage enfileira sem bloquear. Sob a trava de leitura, uma projeção
// anterior ao arrasto não pode entrar no canal depois da nova.
func (r *Room) sendPendingMoves() {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.session == nil {
		return
	}
	byPlayer := make(map[uuid.UUID][]PendingMove)
	owners := r.session.GetCharToPlayer()
	for _, a := range r.session.PendingActions() {
		m := a.Move
		if !a.HasRealMove() {
			continue
		}
		p := PendingMove{ActionID: a.GetID(), ActorID: a.GetActorID(), Category: string(m.Category)}
		if m.Vector != nil && !m.Unplaced {
			p.From = m.From
			p.Position = &m.Position
		}
		byPlayer[r.masterUUID] = append(byPlayer[r.masterUUID], p)
		if owner, ok := owners[p.ActorID.String()]; ok && owner != r.masterUUID {
			byPlayer[owner] = append(byPlayer[owner], p)
		}
	}
	for id, moves := range byPlayer {
		if c := r.clients[id]; c != nil {
			c.SendMessage(NewServerMessage(MsgTypePendingMoves, PendingMovesPayload{MapRevision: r.mapRevision, Moves: moves}))
		}
	}
}
