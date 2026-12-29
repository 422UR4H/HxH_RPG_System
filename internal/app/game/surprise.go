package game

import (
	"encoding/json"

	"github.com/google/uuid"
)

type HiddenAttackPolicyPayload struct {
	ActionID uuid.UUID `json:"actionId"`
	Policy   string    `json:"policy"`
}

func (r *Room) handleSetHiddenAttackPolicy(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre pode decidir se o golpe retira Escondido."))
		return
	}
	// Uma cadeia vazia restaura o padrão. Ausência ou null são erros.
	var p struct {
		ActionID uuid.UUID `json:"actionId"`
		Policy   *string   `json:"policy"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ActionID == uuid.Nil || p.Policy == nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Informe o golpe e a escolha para Escondido."))
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session == nil {
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	}
	if err := r.session.SetHiddenAttackPolicy(p.ActionID, *p.Policy); err != nil {
		client.SendMessage(NewErrorMessage("game_error", gameErrorText(err)))
		return
	}
	if master := r.clients[r.masterUUID]; master != nil {
		master.SendMessage(NewServerMessage(MsgTypeHiddenAttackPolicyUpdated, HiddenAttackPolicyPayload{ActionID: p.ActionID, Policy: *p.Policy}))
	}
}
