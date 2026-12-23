package game

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// A oferta e o envio usam as mesmas peças que o movimento do servidor.
// O chamador segura r.mu. Só a arma corpo a corpo exige vizinhança.
func (r *Room) strikeReachableLocked(from, to uuid.UUID, weapon *enum.WeaponName) bool {
	a, ok := r.pieceSlotOf(from.String())
	if !ok {
		return false
	}
	b, ok := r.pieceSlotOf(to.String())
	if !ok || r.pathBlockedLocked(*a, *b) {
		return false
	}
	return !matchsession.IsMeleeWeapon(weapon) || mapservice.SlotDistance(a[0], a[1], b[0], b[1], r.session.GetGrid()) <= 1
}

// Arrastar, tirar e recolocar uma peça ou mudar uma parede pode suspender
// ou reativar um golpe já pago, mesmo sem editar a ação.
func (r *Room) refreshStrikeReach() {
	r.mu.Lock()
	if r.session == nil || !r.session.HasReactionStrikes() {
		r.mu.Unlock()
		return
	}
	id := r.session.CurrentTurnID()
	res := r.session.ResolveOpenTurn()
	age := r.stampResolutionLocked()
	r.mu.Unlock()
	r.publishResolution(id, res, age)
}
