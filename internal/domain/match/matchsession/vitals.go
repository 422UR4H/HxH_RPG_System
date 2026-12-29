package matchsession

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

var (
	ErrStaleStatusBar = errtext.Sentence("O valor da barra mudou. Confira a prévia e tente de novo.")
	errStatusBarLimit = errtext.Sentence("Escolha um valor dentro dos limites da barra.")
)

// AdjustStatusBar corrige uma barra da ficha sem gastar ação. A comparação com a
// prévia e a mudança acontecem juntas, sob a trava de escrita da sala.
func (s *MatchSession) AdjustStatusBar(charID uuid.UUID, resource, operation string, value, expectedCurrent int) (int, error) {
	sheet := s.charSheets[charID]
	if sheet == nil || s.statuses[charID] == nil {
		return 0, ErrCharSheetNotFound
	}
	var name enum.StatusName
	switch resource {
	case "hp":
		if s.IsDead(charID) {
			return 0, errtext.Sentence("Remova o efeito Morto para escolher com quanta Vida o personagem volta.")
		}
		name = enum.Health
	case "sp":
		name = enum.Stamina
	case "aura":
		name = enum.Aura
	default:
		return 0, errtext.Sentence("Escolha Vida, Stamina ou Aura.")
	}
	bar := sheet.AvailableStatusBar(name)
	if bar == nil {
		return 0, errtext.Sentence("Esse personagem não tem essa barra.")
	}
	current := bar.GetCurrent()
	if current != expectedCurrent {
		return 0, ErrStaleStatusBar
	}
	var next int
	switch operation {
	case "add":
		if value <= 0 || value > bar.GetMax()-current {
			return 0, errStatusBarLimit
		}
		next = current + value
	case "subtract":
		if value <= 0 || value > current-bar.GetMin() {
			return 0, errStatusBarLimit
		}
		next = current - value
	case "set":
		next = value
	default:
		return 0, errtext.Sentence("Escolha Retirar, Somar ou Definir.")
	}
	// A Vida aceita valores abaixo do mínimo em combate. A correção manual não.
	if next < bar.GetMin() || next > bar.GetMax() {
		return 0, errStatusBarLimit
	}
	if next == current {
		return 0, errtext.Sentence("A barra já tem esse valor.")
	}
	if err := bar.SetCurrent(next); err != nil {
		return 0, errStatusBarLimit
	}
	// A Vida entra na cobrança dos status: uma prévia do relógio feita antes fica velha.
	if name == enum.Health {
		s.statusVersion++
	}
	return next, nil
}

// VitalViewers pertence à partida. A escolha individual prevalece sobre o atalho dos PJs.
type VitalViewers struct {
	AllPCs     bool
	ChangedAt  time.Time
	Characters map[uuid.UUID]VitalGrant
}

type VitalGrant struct {
	Audience  statuseffect.Audience
	GrantedAt time.Time
}

// Os retratos são imutáveis. Uma nova escolha produz outro mapa sem mexer no que está valendo.
func (s *MatchSession) LoadVitalViewers(v VitalViewers) { s.vitalViewers = v }
func (s *MatchSession) VitalViewers() VitalViewers      { return s.vitalViewers }

// PlanVitalViewers prepara a troca completa. A sala só a aplica depois de gravar.
func (s *MatchSession) PlanVitalViewers(id uuid.UUID, a *statuseffect.Audience, all *bool) (VitalViewers, error) {
	next := s.vitalViewers
	next.Characters = make(map[uuid.UUID]VitalGrant)
	for key, grant := range s.vitalViewers.Characters {
		if all == nil || !s.IsPlayerParticipant(s.charToPlayer[key.String()]) {
			next.Characters[key] = grant
		}
	}
	now := s.now().Truncate(time.Microsecond)
	next.ChangedAt = now
	if all != nil {
		if id != uuid.Nil || a != nil {
			return VitalViewers{}, errtext.Sentence("Escolha um personagem ou todos os personagens de jogador.")
		}
		next.AllPCs = *all
		return next, nil
	}
	if s.charSheets[id] == nil || s.statuses[id] == nil {
		return VitalViewers{}, ErrCharSheetNotFound
	}
	if a == nil || (!a.Everyone && !a.Owner && len(a.Players) == 0) {
		return VitalViewers{}, errtext.Sentence("Escolha quem pode ver as barras.")
	}
	if err := a.Validate(); err != nil {
		return VitalViewers{}, err
	}
	for _, pid := range a.Players {
		if !s.IsPlayerParticipant(pid) {
			return VitalViewers{}, errtext.Sentence("Escolha apenas jogadores desta partida.")
		}
	}
	audience := *a
	audience.Players = slices.Clone(a.Players)
	next.Characters[id] = VitalGrant{Audience: audience, GrantedAt: now}
	return next, nil
}

// CanReadVitals considera a permissão do jogador. A sala verifica a visão no instante do envio.
func (s *MatchSession) CanReadVitals(playerID, id uuid.UUID) bool {
	owner, ok := s.charToPlayer[id.String()]
	if !ok || !s.IsPlayerParticipant(playerID) {
		return false
	}
	if owner == playerID {
		return true
	}
	if grant, ok := s.vitalViewers.Characters[id]; ok {
		return grant.Audience.Lists(playerID)
	}
	return s.vitalViewers.AllPCs && s.IsPlayerParticipant(owner)
}
