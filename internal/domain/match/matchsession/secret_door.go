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

// ApplyOpeningInteraction aplica uma ocorrência da lista que resolveOpening
// guardou, sem reexecutar os testes nem o golpe. Entre a previsão e a vez
// desta porta, o fechamento anterior, o passo de chegada ou outra parede
// do lote podem ter permitido ao PJ descobrir a passagem.
func (s *MatchSession) ApplyOpeningInteraction(a *action.Action, index int) service.WallResult {
	wr := &s.interactionsAtOpen[index]
	// Somente uma tentativa sem efeito pode ganhar permissão. Assim um
	// toggle já aceito mantém o sentido, inclusive se o alvo se repetir.
	if wr.Failure != "" && service.PrivateDoor(wr.UpdatedWall) {
		w := wr.UpdatedWall
		*wr = service.ResolveWallInteraction(w, a.Interact, s.canUseSecretDoor(a, w))
	}
	if wr.Failure == "" {
		s.UpdateWall(wr.UpdatedWall)
	}
	return *wr
}

// A sala já aplicou a interação e atualizou a visão. Descobrir a porta
// na mudança seguinte do mesmo lote não permite saber quem a abriu.
func (s *MatchSession) RecordInteractionReaders(index int) {
	s.recordDoorReaders(s.interactionsAtOpen[index:index+1], service.WallResultKindInteract)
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
