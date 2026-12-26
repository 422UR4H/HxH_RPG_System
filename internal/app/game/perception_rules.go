package game

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

type IPerceptionRulesRepo interface {
	SavePerceptionRules(context.Context, uuid.UUID, skilltest.PerceptionRules) error
}

// PerceptionRulesPayload vai apenas ao mestre. As listas têm comprimento fixo
// no domínio. Aqui são fatias para rejeitar valores ausentes ou excedentes.
type PerceptionRulesPayload struct {
	Cuts   []int                        `json:"cuts"`
	Steps  []int                        `json:"steps"`
	Walls  []int                        `json:"walls"`
	Senses map[uuid.UUID]enum.SkillName `json:"senses"`
}

func perceptionRulesPayload(r skilltest.PerceptionRules) *PerceptionRulesPayload {
	return &PerceptionRulesPayload{Cuts: r.Cuts[:], Steps: r.Steps[:], Walls: r.Walls[:], Senses: r.Senses}
}

// O zero é um ajuste válido. Uma entrada null não pode virar zero.
func copyPerceptionValues(dst []int, src []*int) bool {
	if len(src) != len(dst) {
		return false
	}
	for i, n := range src {
		if n == nil {
			return false
		}
		dst[i] = *n
	}
	return true
}

func (r *Room) handleSetPerceptionRules(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre pode mudar as regras de percepção."))
		return
	}
	var p struct {
		BestForAll bool                         `json:"bestForAll"`
		Cuts       []*int                       `json:"cuts"`
		Steps      []*int                       `json:"steps"`
		Walls      []*int                       `json:"walls"`
		Senses     map[uuid.UUID]enum.SkillName `json:"senses"`
	}
	var rules skilltest.PerceptionRules
	if err := json.Unmarshal(raw, &p); err != nil || p.Senses == nil ||
		!copyPerceptionValues(rules.Cuts[:], p.Cuts) || !copyPerceptionValues(rules.Steps[:], p.Steps) ||
		!copyPerceptionValues(rules.Walls[:], p.Walls) {
		client.SendMessage(NewErrorMessage("invalid_payload", "Informe os cortes, os ajustes de distância e de parede e os sentidos."))
		return
	}
	rules.Senses = p.Senses

	// São preferências da partida, independentes do turno. Uma troca de conexão
	// pode sobrepor dois comandos do mestre. Serializar até entregar o retrato.
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	s := r.session
	if s == nil {
		r.mu.RUnlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	}
	if p.BestForAll {
		if len(p.Senses) > 0 {
			r.mu.RUnlock()
			client.SendMessage(NewErrorMessage("invalid_payload", "Para preencher a percepção mais forte de todos, envie a lista de sentidos vazia."))
			return
		}
		for _, id := range s.CharacterIDs() {
			rules.Senses[id] = skilltest.BestSense
		}
	}
	err := s.ValidatePerceptionRules(rules)
	r.mu.RUnlock()
	if err != nil {
		if errors.Is(err, skilltest.ErrInvalidPerceptionRules) {
			client.SendMessage(NewErrorMessage("skill_test_invalid", gameErrorText(err)))
		} else {
			r.refuseSkillTest(client, err)
		}
		return
	}
	if r.deps.PerceptionRulesRepo == nil {
		client.SendMessage(NewErrorMessage("game_error", "Não foi possível salvar as regras de percepção."))
		return
	}
	if err := r.deps.PerceptionRulesRepo.SavePerceptionRules(context.Background(), r.matchUUID, rules); err != nil {
		client.SendMessage(NewErrorMessage("game_error", gameErrorText(err)))
		return
	}
	r.mu.Lock()
	err = s.SetPerceptionRules(rules)
	r.mu.Unlock()
	if err != nil {
		r.refuseSkillTest(client, err)
		return
	}
	r.sendToMaster(NewServerMessage(MsgTypePerceptionRulesUpdated, perceptionRulesPayload(rules)))
}
