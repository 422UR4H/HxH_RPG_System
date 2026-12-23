package matchsession

import (
	"log"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// applyGrab executa a previsão final de Preso. Quem morreu com o esmagamento
// não recebe o vínculo e o mestre pode vetá-lo sem anular o dano.
func (s *MatchSession) applyGrab(holder uuid.UUID, res *service.TurnResolution, now time.Time) ([]statuseffect.Write, []StatusDrop) {
	if res == nil || len(res.CharacterResults) != 1 {
		return nil, nil
	}
	cr := &res.CharacterResults[0]
	if cr.Grab == nil || !cr.Grab.ApplyRestraint || s.IsDead(cr.TargetID) {
		return nil, nil
	}
	next, added, merged, err := statuseffect.Apply(s.statusEffects[cr.TargetID], cr.TargetID, statuseffect.Draft{
		Kind:   statuseffect.KindRestrained,
		Params: statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder},
	}, uuid.New, now)
	if err != nil {
		log.Printf("matchsession: falha ao aplicar Preso em %s: %v", cr.TargetID, err)
		return nil, nil
	}
	s.ReplaceStatusEffects(cr.TargetID, next)
	// Um agarrão tem um só alvo. Retirar o movimento antes de escolher a próxima ação.
	return statuseffect.ApplyWrites(added, merged), s.DropRefusedByStatus(cr.TargetID)
}
