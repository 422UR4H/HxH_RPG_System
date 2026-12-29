package game

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/statuswire"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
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

type VitalChange struct {
	Resource string `json:"resource"`
	Delta    int    `json:"delta"`
}

type CharacterVitalsUpdatedPayload struct {
	Change      *VitalChange    `json:"change,omitempty"`
	CharacterID uuid.UUID       `json:"characterId"`
	Vitals      CharacterVitals `json:"vitals"`
	Revoked     bool            `json:"revoked,omitempty"`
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
		r.publishVitals(p.CharacterID, nil, 0)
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
	r.publishVitals(p.CharacterID, &p, next)
}

type SetVitalViewersPayload struct {
	CharacterID uuid.UUID                      `json:"characterId,omitzero"`
	Visibility  *StatusEffectVisibilityPayload `json:"visibility,omitempty"`
	AllPCs      *bool                          `json:"allPcs,omitempty"`
}

// Um UUID zerado ou um campo nulo ainda conta como campo enviado.
// Misturar a seleção individual com o atalho pode expor todos os PJs.
func (p SetVitalViewersPayload) validTarget(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	if p.AllPCs != nil {
		return len(fields) == 1 && fields["allPcs"] != nil
	}
	return len(fields) == 2 && fields["characterId"] != nil && fields["visibility"] != nil &&
		p.CharacterID != uuid.Nil && p.Visibility != nil
}

type VitalViewersPayload struct {
	AllPCs     bool                                        `json:"allPcs"`
	Characters map[uuid.UUID]StatusEffectVisibilityPayload `json:"characters"`
}

func vitalViewersPayload(v matchsession.VitalViewers) *VitalViewersPayload {
	p := &VitalViewersPayload{AllPCs: v.AllPCs, Characters: make(map[uuid.UUID]StatusEffectVisibilityPayload, len(v.Characters))}
	for id, g := range v.Characters {
		p.Characters[id] = statuswire.VisibilityOf(&g.Audience)
	}
	return p
}

// A configuração é da partida, mesmo dentro de um turno. A gravação precede
// a aplicação. A sala continua enviando pela permissão anterior até o sucesso.
func (r *Room) handleSetVitalViewers(c *Client, raw json.RawMessage) {
	refuse := func(code, message string) {
		c.SendMessage(NewServerMessage(MsgTypeError, ErrorPayload{Code: code, Message: message, SentType: MsgTypeSetVitalViewers}))
	}
	if !r.IsMaster(c.userUUID) {
		refuse("forbidden", "Só o mestre pode fazer isso.")
		return
	}
	var p SetVitalViewersPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || !p.validTarget(raw) {
		refuse("invalid_payload", "Escolha um personagem ou o atalho dos personagens de jogador.")
		return
	}
	var a *statuseffect.Audience
	if p.Visibility != nil {
		var err error
		a, err = audienceOf(*p.Visibility)
		if err != nil || a == nil || (p.Visibility.Mode != "players" && p.Visibility.PlayerIDs != nil) {
			refuse("invalid_payload", "Confira a lista de quem pode ver as barras.")
			return
		}
	}

	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	s := r.session
	if s == nil {
		r.mu.RUnlock()
		refuse("match_not_started", "A partida ainda não começou.")
		return
	}
	if s.IsEnded() || r.endedMsg != nil {
		r.mu.RUnlock()
		refuse("match_already_ended", matchsession.ErrMatchEnded.Error())
		return
	}
	next, err := s.PlanVitalViewers(p.CharacterID, a, p.AllPCs)
	r.mu.RUnlock()
	if err != nil {
		refuse("invalid_payload", gameErrorText(err))
		return
	}
	if repo := r.deps.VitalViewersRepo; repo != nil {
		if err := repo.SaveVitalViewers(context.Background(), r.matchUUID, next); err != nil {
			refuse("game_error", gameErrorText(err))
			return
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s.LoadVitalViewers(next)
	if master := r.clients[r.masterUUID]; master != nil {
		master.SendMessage(NewServerMessage(MsgTypeVitalViewersUpdated, vitalViewersPayload(next)))
	}
	r.syncVitalSightLocked()
}

type vitalAccess uint8

const (
	vitalDenied vitalAccess = iota
	vitalOutOfSight
	vitalShared
	vitalFull
)

func (a vitalAccess) visible() bool { return a == vitalFull || a == vitalShared }

// Corte comum ao estado inicial, à pilha e à variação de Vida.
func (r *Room) vitalAccessLocked(pid, id uuid.UUID) vitalAccess {
	if r.IsMaster(pid) {
		return vitalFull
	}
	if r.session == nil || !r.session.CanReadVitals(pid, id) {
		return vitalDenied
	}
	if r.session.GetCharToPlayer()[id.String()] == pid {
		return vitalFull
	}
	if !r.seesCharacterLocked(pid, id) {
		return vitalOutOfSight
	}
	return vitalShared
}

func (a vitalAccess) project(v CharacterVitals) CharacterVitals {
	if !a.visible() {
		return CharacterVitals{}
	}
	if a == vitalShared && v.Aura != nil {
		v.SP = nil
	}
	return v
}

func (r *Room) vitalsForLocked(c *Client) map[uuid.UUID]CharacterVitals {
	out := make(map[uuid.UUID]CharacterVitals)
	c.vitalSight = make(map[uuid.UUID]bool)
	for _, id := range r.session.CharacterIDs() {
		a := r.vitalAccessLocked(c.userUUID, id)
		if !a.visible() {
			continue
		}
		if sh, err := r.session.GetCharSheet(id); err == nil && sh != nil {
			out[id] = a.project(snapshotVitals(sh))
			if a == vitalShared {
				c.vitalSight[id] = true
			}
		}
	}
	return out
}

// nil envia só ao mestre, na entrada do NPC ou quando a prévia está velha.
// A confirmação usa os valores atuais, mesmo após uma espera pelo banco.
func (r *Room) publishVitals(id uuid.UUID, adjustment *AdjustStatusBarPayload, next int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sh, err := r.session.GetCharSheet(id)
	if err != nil || sh == nil {
		return
	}
	v := snapshotVitals(sh)
	for pid, c := range r.clients {
		if !r.IsMaster(pid) && adjustment == nil {
			continue
		}
		a := r.vitalAccessLocked(pid, id)
		if !a.visible() {
			continue
		}
		update := CharacterVitalsUpdatedPayload{CharacterID: id, Vitals: a.project(v)}
		if adjustment != nil {
			if r.IsMaster(pid) {
				update.RequestID = adjustment.RequestID
			}
			// Vida anuncia sua variação em character_hp_changed.
			if adjustment.Resource != "hp" {
				bar := update.Vitals.SP
				if adjustment.Resource == "aura" {
					bar = update.Vitals.Aura
				}
				if bar == nil {
					continue
				}
				if bar.Current == next {
					update.Change = &VitalChange{Resource: adjustment.Resource, Delta: next - *adjustment.ExpectedCurrent}
				}
			}
		}
		c.sendVitalsLocked(update, a)
	}
}

func (c *Client) sendVitalsLocked(update CharacterVitalsUpdatedPayload, a vitalAccess) {
	if a == vitalShared {
		if c.vitalSight == nil {
			c.vitalSight = make(map[uuid.UUID]bool)
		}
		c.vitalSight[update.CharacterID] = true
	}
	c.SendMessage(NewServerMessage(MsgTypeCharacterVitalsUpdated, update))
}

func (r *Room) syncVitalSight() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.syncVitalSightLocked()
}

// Só quem recebeu as barras conhece o id para apagá-las. Perder a visão
// conserva a última leitura. Voltar a ver traz uma pilha inteira, sem delta.
func (r *Room) syncVitalSightLocked() {
	if r.session == nil {
		return
	}
	ids := r.session.CharacterIDs()
	for pid, c := range r.clients {
		if r.IsMaster(pid) {
			continue
		}
		for _, id := range ids {
			visible, known := c.vitalSight[id]
			switch a := r.vitalAccessLocked(pid, id); a {
			case vitalDenied:
				if known {
					delete(c.vitalSight, id)
					c.sendVitalsLocked(CharacterVitalsUpdatedPayload{CharacterID: id, Revoked: true}, a)
				}
			case vitalOutOfSight:
				if known {
					c.vitalSight[id] = false
				}
			case vitalShared:
				if !visible {
					if sh, err := r.session.GetCharSheet(id); err == nil && sh != nil {
						c.sendVitalsLocked(CharacterVitalsUpdatedPayload{CharacterID: id, Vitals: a.project(snapshotVitals(sh))}, a)
					}
				}
			}
		}
	}
}
