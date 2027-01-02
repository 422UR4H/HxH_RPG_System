package game

import (
	"bytes"
	"slices"

	"github.com/google/uuid"
)

// A Guarda não é um status e pode durar entre turnos. Só o mestre e o
// dono do alvo que vê o autor recebem o par, nunca a margem.
type FeintGuardPayload struct {
	ActorID  uuid.UUID `json:"actorId"`
	TargetID uuid.UUID `json:"targetId"`
}

type FeintGuardsUpdatedPayload struct {
	FeintGuards []FeintGuardPayload `json:"feintGuards"`
}

func (r *Room) feintGuardsForLocked(pid uuid.UUID, guards map[uuid.UUID]uuid.UUID) []FeintGuardPayload {
	out := []FeintGuardPayload{}
	for actor, target := range guards {
		if r.IsMaster(pid) || (r.session.GetCharToPlayer()[target.String()] == pid && r.seesCharacterLocked(pid, actor)) {
			out = append(out, FeintGuardPayload{ActorID: actor, TargetID: target})
		}
	}
	slices.SortFunc(out, func(a, b FeintGuardPayload) int { return bytes.Compare(a.ActorID[:], b.ActorID[:]) })
	return out
}

// Mesmo lock do retrato de reconexão até o enfileiramento. Uma lista
// vazia só é notícia para quem viu uma Guarda antes.
func (r *Room) syncFeintGuardsLocked() {
	if r.session == nil {
		return
	}
	guards := r.session.OpenFeintGuards()
	for pid, c := range r.clients {
		prev, ready := r.guardViews[pid]
		if !ready || (len(prev) == 0 && len(guards) == 0) {
			continue
		}
		next := r.feintGuardsForLocked(pid, guards)
		if slices.Equal(prev, next) {
			continue
		}
		r.guardViews[pid] = next
		c.SendMessage(NewServerMessage(MsgTypeFeintGuardsUpdated, FeintGuardsUpdatedPayload{FeintGuards: next}))
	}
}

// Quem acabou de adquirir a leitura por edição passa a ver as barras
// verdadeiras imediatamente, mesmo que a fila não tenha mudado.
func (r *Room) syncFeintReaderBars(c *Client) {
	// Esta entrega também atualiza a vista usada por broadcastBars.
	r.mapPublishMu.RLock()
	defer r.mapPublishMu.RUnlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	id := c.userUUID
	if r.session == nil || r.clients[id] != c {
		return
	}
	view := r.playerBarsPayloadLocked(r.session, id)
	if !r.notePlayerBarsSentLocked(id, barsViewKey(view)) {
		return
	}
	r.barsSeq++
	view.Seq = r.barsSeq
	c.SendMessage(NewServerMessage(MsgTypeBarsUpdated, view))
}
