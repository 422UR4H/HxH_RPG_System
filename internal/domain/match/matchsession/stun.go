package matchsession

import (
	"fmt"
	"log"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// O atordoamento depois do dano (L9, E10): quem toma dano final > 0 de um golpe ou da falha de um
// teste rola Tenacidade contra esse dano. Passa com total >= dano final; falhou, fica Atordoado
// com pontos = dano final − total, somando num Atordoado que já tenha (E11). Quem morreu com o
// dano não fica Atordoado. Não vale para a perda de Vida por round.

// Causas do teste automático de atordoamento (skilltest.Check.Cause); o enum mora em skilltest.
const (
	StunCauseHit       = skilltest.CauseHit       // o golpe, no fechamento do turno
	StunCauseSkillTest = skilltest.CauseSkillTest // a falha de um teste com dano
)

// StunFromSkillTest rola, pelos dados da sessão, o teste de Tenacidade do personagem contra o dano
// final da falha de um teste e, se falhou, aplica o Atordoado (ou soma nele). Devolve o teste
// automático (Origin = o lote, Cause skillTest; sem leitores: a sala os fixa) e a gravação do
// Atordoado (nil quando passou). Sem teste (nil, nil) quando o dano final é 0, o personagem não
// está na partida ou está Morto (morreu com o dano).
func (s *MatchSession) StunFromSkillTest(
	charID uuid.UUID, finalDamage int, batchID uuid.UUID, now time.Time,
) (*skilltest.Check, *statuseffect.Write, error) {
	if finalDamage <= 0 || s.charSheets[charID] == nil || s.IsDead(charID) {
		return nil, nil, nil
	}
	ck := &skilltest.Check{
		ID: uuid.New(), CharacterID: charID,
		Origin:   skilltest.Origin{Kind: skilltest.OriginAutomatic, BatchID: batchID},
		Subject:  skilltest.Subject{Skill: enum.Tenacity},
		Producer: skilltest.ProducerSystem,
		State:    skilltest.StateRolled,
	}
	roll := s.deriveSkillTestReading(ck, false, 0, s.skillTestReading(ck))
	stun := service.NewStunOutcome(roll, finalDamage)
	w, err := s.settleStun(ck, stun, StunCauseSkillTest, now)
	if err != nil {
		return nil, nil, err
	}
	return ck, w, nil
}

// applyStuns é o atordoamento do golpe no fechamento do turno, depois do dano e do Morto: cada
// alvo vivo da resolução com teste (dano final > 0) ganha o teste automático (Origin = a ação do
// golpe, Cause hit), e quem falhou ganha o Atordoado (ou soma nele) e perde o que a fila tinha e o
// conjunto novo recusa (o mesmo caminho de qualquer status). Os dados são os que o turno guarda:
// nada rola aqui.
func (s *MatchSession) applyStuns(
	t *turn.Turn, res *service.TurnResolution, now time.Time,
) ([]statuseffect.Write, []*skilltest.Check, []StatusDrop) {
	if t == nil || res == nil {
		return nil, nil, nil
	}
	var writes []statuseffect.Write
	var tests []*skilltest.Check
	var drops []StatusDrop
	actionID := t.ActionRef().GetID()
	for _, cr := range res.CharacterResults {
		if cr.Stun == nil || s.charSheets[cr.TargetID] == nil || s.IsDead(cr.TargetID) {
			continue
		}
		ck := &skilltest.Check{
			ID: uuid.New(), CharacterID: cr.TargetID,
			Origin:   skilltest.Origin{Kind: skilltest.OriginAutomatic, ActionID: actionID},
			Subject:  skilltest.Subject{Skill: enum.Tenacity},
			Producer: skilltest.ProducerSystem,
			State:    skilltest.StateRolled,
			Attempts: t.StunAttempts(cr.TargetID),
		}
		roll := cr.Stun.Roll
		roll.Dice = append([]int(nil), roll.Dice...)
		roll.Rolled = append([]int(nil), roll.Rolled...)
		w, err := s.settleStun(ck, service.StunOutcome{
			Roll: roll, FinalDamage: cr.Stun.FinalDamage, Failed: cr.Stun.Failed, Points: cr.Stun.Points,
		}, StunCauseHit, now)
		if err != nil {
			// O Atordoado com pontos >= 1 não tem como ser recusado: chegar aqui é um defeito. O
			// teste e o efeito ficam de fora (vai ao log), e o resto do fechamento segue.
			log.Printf("matchsession: atordoamento do golpe não aplicado: %v", err)
			continue
		}
		tests = append(tests, ck)
		if w != nil {
			writes = append(writes, *w)
			d, _ := s.DropRefusedByStatusWithReactions(cr.TargetID)
			drops = append(drops, d...)
		}
	}
	return writes, tests, drops
}

// settleStun completa o teste automático com o desfecho (CD = o dano final) e, na falha, aplica o
// Atordoado: Against passa a ser o efeito criado ou somado. Devolve a gravação (nil quando passou).
func (s *MatchSession) settleStun(
	ck *skilltest.Check, stun service.StunOutcome, cause skilltest.Cause, now time.Time,
) (*statuseffect.Write, error) {
	out := stun.Roll
	ck.Outcome = &out
	ck.Difficulty = skilltest.Difficulty{Value: stun.FinalDamage}
	ck.Cause = cause
	at := now
	ck.ResolvedAt = &at
	if out.AutoFailed {
		ck.AutoFailKinds = statuseffect.RollEffectOf(s.statusEffects[ck.CharacterID], ck.Subject.StatusTest()).AutoFailKinds
	}
	if !stun.Failed {
		return nil, nil
	}
	w, err := s.applyStunned(ck.CharacterID, stun.Points, now)
	if err != nil {
		return nil, err
	}
	id := w.Effect.ID
	ck.Against = &id
	return &w, nil
}

// applyStunned põe o Atordoado com os pontos no personagem; num que já o tem, soma (E11: apelido,
// quem vê e reserva ficam os do existente) e grava como edição.
func (s *MatchSession) applyStunned(charID uuid.UUID, points int, now time.Time) (statuseffect.Write, error) {
	pts := points
	next, added, merged, err := statuseffect.Apply(s.statusEffects[charID], charID, statuseffect.Draft{
		Kind: statuseffect.KindStunned, Params: statuseffect.ParamsInput{Points: &pts},
	}, uuid.New, now)
	if err != nil {
		return statuseffect.Write{}, fmt.Errorf("apply stunned to %s: %w", charID, err)
	}
	switch {
	case merged != nil:
		s.ReplaceStatusEffects(charID, next)
		return statuseffect.Write{Effect: *merged, Event: &statuseffect.Event{Change: statuseffect.ChangeEdited}}, nil
	case len(added) == 1:
		s.ReplaceStatusEffects(charID, next)
		return statuseffect.Write{Effect: added[0].Clone(), Event: &statuseffect.Event{Change: statuseffect.ChangeApplied}}, nil
	default:
		// Pontos >= 1 sempre somam ou acrescentam: nada mudou é um defeito.
		return statuseffect.Write{}, fmt.Errorf("apply stunned to %s: nothing changed", charID)
	}
}
