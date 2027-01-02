package matchsession

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

var ErrSecretDoorUnconfirmed = errtext.Sentence("Nenhum jogador conhece esta porta.")

func (s *MatchSession) RememberedFeatures(pid uuid.UUID) int {
	if m := s.memories[pid]; m != nil {
		return len(m.Seen)
	}
	return 0
}

// A memória de uma parede não basta. A passagem precisa estar aberta
// diante de uma das peças do jogador, mesmo que ele esteja desconectado.
func (s *MatchSession) rememberDoors(pid uuid.UUID, walls []mapentity.WallSegment, polys []service.VisibilityPolygon) {
	for _, w := range walls {
		if service.PrivateDoor(w) && w.Open && !w.Destroyed && service.IsWallInSight(w, polys) {
			s.memoryFor(pid).Remember([]fog.FeatureRef{{Kind: fog.FeatureSecretDoor, ID: w.ID}})
		}
	}
}

// KnowsDoor inclui a revelação pública e a descoberta particular.
func (s *MatchSession) KnowsDoor(pid uuid.UUID, w mapentity.WallSegment) bool {
	return !service.PrivateDoor(w) || s.memories[pid].Has(fog.FeatureSecretDoor, w.ID)
}

// Um NPC não precisa de confirmação para fechar. Se a porta fechou
// enquanto o toggle esperava na fila, ele não pode abri-la sem o aviso.
// Uma confirmação de outro mapa não vale para esta passagem.
func (s *MatchSession) canUseSecretDoor(a *action.Action, w mapentity.WallSegment) bool {
	owner, ok := s.charToPlayer[a.GetActorID().String()]
	if !ok {
		return false
	}
	if _, player := s.participants[owner]; player {
		return s.KnowsDoor(owner, w)
	}
	i := a.Interact
	if w.Open || (i.Kind != action.InteractOpen && i.Kind != action.InteractToggle) ||
		(i.ConfirmedMap != nil && *i.ConfirmedMap == s.mapUUID) {
		return true
	}
	for pid := range s.participants {
		if s.KnowsDoor(pid, w) {
			return true
		}
	}
	return false
}

// Só o NPC recebe o aviso. O PJ tenta interagir com uma parede comum.
func (s *MatchSession) checkDoorConfirmation(owner uuid.UUID, a *action.Action) error {
	if _, player := s.participants[owner]; player || a.Interact == nil {
		return nil
	}
	for _, target := range a.TargetID {
		w := s.walls[target.String()]
		if service.PrivateDoor(w) && !w.Destroyed && !s.canUseSecretDoor(a, w) {
			return ErrSecretDoorUnconfirmed
		}
	}
	return nil
}

// A sala já aplicou o passo e a interação da abertura e atualizou a visão.
// Descobrir a passagem depois não permite saber quem a abriu.
func (s *MatchSession) RecordInteractionReaders() {
	s.recordDoorReaders(s.interactionsAtOpen, service.WallResultKindInteract)
}

func (s *MatchSession) recordDoorReaders(results []service.WallResult, kind service.WallResultKind) {
	for i := range results {
		wr := &results[i]
		if wr.Kind != kind || !service.PrivateDoor(wr.UpdatedWall) {
			continue
		}
		for pid := range s.participants {
			if s.KnowsDoor(pid, wr.UpdatedWall) {
				wr.DoorReaders = append(wr.DoorReaders, pid)
			}
		}
	}
}
