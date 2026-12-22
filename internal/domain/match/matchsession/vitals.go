package matchsession

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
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
