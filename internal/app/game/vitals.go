package game

import (
	"encoding/json"
	"errors"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

type AdjustStatusBarPayload struct {
	CharacterID     uuid.UUID `json:"characterId"`
	Resource        string    `json:"resource"`
	Operation       string    `json:"operation"`
	Value           *int      `json:"value"`
	ExpectedCurrent *int      `json:"expectedCurrent"`
	RequestID       string    `json:"requestId,omitempty"`
}

type VitalBar struct {
	Min     int `json:"min"`
	Current int `json:"current"`
	Max     int `json:"max"`
}

type CharacterVitals struct {
	HP   *VitalBar `json:"hp,omitempty"`
	SP   *VitalBar `json:"sp,omitempty"`
	Aura *VitalBar `json:"aura,omitempty"`
}

type CharacterVitalsUpdatedPayload struct {
	CharacterID uuid.UUID       `json:"characterId"`
	Vitals      CharacterVitals `json:"vitals"`
	RequestID   string          `json:"requestId,omitempty"`
}

// Copia a ficha sob r.mu para que a mensagem nunca leia barras vivas depois da trava.
func snapshotVitals(sheet *csSheet.CharacterSheet) CharacterVitals {
	copyBar := func(name enum.StatusName) *VitalBar {
		b := sheet.AvailableStatusBar(name)
		if b == nil {
			return nil
		}
		return &VitalBar{Min: b.GetMin(), Current: b.GetCurrent(), Max: b.GetMax()}
	}
	return CharacterVitals{HP: copyBar(enum.Health), SP: copyBar(enum.Stamina), Aura: copyBar(enum.Aura)}
}

// Mesmo com a peça à vista, os valores exatos só vão ao mestre e ao dono.
func (r *Room) vitalsForLocked(playerID uuid.UUID, isMaster bool) map[uuid.UUID]CharacterVitals {
	out := make(map[uuid.UUID]CharacterVitals)
	owners := r.session.GetCharToPlayer()
	for _, id := range r.session.CharacterIDs() {
		if !isMaster && owners[id.String()] != playerID {
			continue
		}
		if sh, err := r.session.GetCharSheet(id); err == nil && sh != nil {
			out[id] = snapshotVitals(sh)
		}
	}
	return out
}

func (r *Room) handleAdjustStatusBar(client *Client, raw json.RawMessage) {
	var p AdjustStatusBarPayload
	parseErr := json.Unmarshal(raw, &p)
	refuse := func(code, message string) {
		client.SendMessage(NewServerMessage(MsgTypeError, ErrorPayload{
			Code: code, Message: message, SentType: MsgTypeAdjustStatusBar, RequestID: p.RequestID,
		}))
	}
	if !r.IsMaster(client.userUUID) {
		refuse("forbidden", "Só o mestre pode fazer isso.")
		return
	}
	if parseErr != nil || p.CharacterID == uuid.Nil || p.Value == nil || p.ExpectedCurrent == nil {
		refuse("invalid_payload", "Não entendi o pedido para ajustar a barra.")
		return
	}

	r.mu.Lock()
	s := r.session
	if r.endedMsg != nil || (s != nil && s.IsEnded()) {
		r.mu.Unlock()
		refuse("match_already_ended", matchsession.ErrMatchEnded.Error())
		return
	}
	if s == nil {
		r.mu.Unlock()
		refuse("match_not_started", "A partida ainda não começou.")
		return
	}
	next, err := s.AdjustStatusBar(p.CharacterID, p.Resource, p.Operation, *p.Value, *p.ExpectedCurrent)
	if err != nil && !errors.Is(err, matchsession.ErrStaleStatusBar) {
		r.mu.Unlock()
		refuse("invalid_status_bar", gameErrorText(err))
		return
	}
	if err != nil {
		r.mu.Unlock()
		r.publishVitals(p.CharacterID, "", true)
		refuse("stale_status_bar", gameErrorText(err))
		return
	}
	sheet, _ := s.GetCharSheet(p.CharacterID)
	// As três barras viajam na mesma transação do fechamento ou do próximo flush. Com turno
	// aberto, a ficha espera o fechamento (turnSheets): a gravação de um comando de relógio não a
	// leva antes dele (um comando do mestre, uma transação).
	changed := []matchsession.DamagedCharacter{{CharacterID: p.CharacterID, Sheet: sheet}}
	turnID := r.openTurnIDLocked()
	if turnID != uuid.Nil {
		r.markTurnSheetsUnwrittenLocked(changed)
	} else {
		r.markSheetsUnwrittenLocked(changed)
	}
	var res *domainservice.TurnResolution
	var age uint64
	if p.Resource == "hp" {
		changed[0].NewHP = next
		changed[0].Delta = next - *p.ExpectedCurrent
		if turnID != uuid.Nil {
			res = s.ResolveOpenTurn()
			age = r.stampResolutionLocked()
		}
	}
	r.mu.Unlock()

	if turnID == uuid.Nil {
		r.flushStatusEffects()
	}
	if p.Resource == "hp" {
		r.broadcastHpChanges(changed)
		r.publishResolution(turnID, res, age)
	}
	r.publishVitals(p.CharacterID, p.RequestID, false)
}

// O valor da confirmação é o atual no envio. Uma rolagem pode ter movido a
// Vida depois do ajuste, enquanto a sala aguardava a gravação.
func (r *Room) publishVitals(id uuid.UUID, requestID string, masterOnly bool) {
	r.vitalsSendMu.Lock()
	defer r.vitalsSendMu.Unlock()
	r.mu.RLock()
	sheet, err := r.session.GetCharSheet(id)
	if err != nil || sheet == nil {
		r.mu.RUnlock()
		return
	}
	owner := r.session.GetCharToPlayer()[id.String()]
	update := CharacterVitalsUpdatedPayload{CharacterID: id, Vitals: snapshotVitals(sheet)}
	r.mu.RUnlock()

	r.dispatchPerPlayer(func(pid uuid.UUID, isMaster bool) *Message {
		if !isMaster && (masterOnly || pid != owner) {
			return nil
		}
		payload := update
		if isMaster {
			payload.RequestID = requestID
		}
		msg := NewServerMessage(MsgTypeCharacterVitalsUpdated, payload)
		return &msg
	})
}
