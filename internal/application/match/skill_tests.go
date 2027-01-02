package match

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// ISkillTests é o que a sala chama nos testes de perícia e de atributo (fase 1). Sem I/O: muda a
// sessão (sob o r.mu de quem chama) e devolve o lote e o que a falha causou, para a sala gravar
// e difundir.
type ISkillTests interface {
	Request(s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, req matchsession.SkillTestRequest, now time.Time) (SkillTestChange, error)
	// Roll é o comando do jogador: a sessão confere que o teste é dele; não há guarda de mestre.
	Roll(s *matchsession.MatchSession, callerUUID, testID uuid.UUID, swapTo *skilltest.Subject, now time.Time) (SkillTestChange, error)
	DecideSwap(s *matchsession.MatchSession, masterUUID, callerUUID, testID uuid.UUID, d matchsession.SwapDecision, now time.Time) (SkillTestChange, error)
	Conclude(s *matchsession.MatchSession, masterUUID, callerUUID, batchID uuid.UUID, rollMissing bool, now time.Time) (SkillTestChange, error)
}

// SkillTestChange é o resultado de um comando já aplicado na sessão.
type SkillTestChange struct {
	// Batch é o retrato (cópia profunda) do lote depois do comando.
	Batch skilltest.Batch
	// Status são os status aplicados, o HP movido e os Mortos que as falhas causaram; a sala
	// assenta como assenta os de uma mudança manual de status.
	Status StatusEffectChange
}

type SkillTestsUC struct{}

func NewSkillTestsUC() *SkillTestsUC { return &SkillTestsUC{} }

// guard: só o mestre, e só com a partida aberta.
func (uc *SkillTestsUC) guard(s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID) error {
	if callerUUID != masterUUID {
		return ErrNotMatchMaster
	}
	if s.IsEnded() {
		return matchsession.ErrMatchEnded
	}
	return nil
}

func (uc *SkillTestsUC) Request(
	s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, req matchsession.SkillTestRequest, now time.Time,
) (SkillTestChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return SkillTestChange{}, err
	}
	// Os status da falha passam pela mesma conferência do apply_status_effect (audiência e
	// controlador contra a partida), antes de a sessão gastar um dado.
	if err := checkFailureDrafts(s, masterUUID, req); err != nil {
		return SkillTestChange{}, err
	}
	// O Postgres guarda microssegundos: memória e disco concordam (mesmo motivo do Apply de status).
	now = now.Truncate(time.Microsecond)
	b, resolved, err := s.RequestSkillTests(masterUUID, req, now)
	if err != nil {
		return SkillTestChange{}, err
	}
	return uc.settle(s, b, resolved, now)
}

// ValidateSkillTestRequest repete, sem dados nem escrita, as verificações
// do pedido que precisam anteceder o acerto do tempo real.
func ValidateSkillTestRequest(s *matchsession.MatchSession, masterUUID uuid.UUID, req matchsession.SkillTestRequest, now time.Time) error {
	if err := checkFailureDrafts(s, masterUUID, req); err != nil {
		return err
	}
	_, err := s.ValidateSkillTestRequest(req, now.Truncate(time.Microsecond))
	return err
}

// checkFailureDrafts confere cada status da falha do pedido (a do lote e a de cada personagem)
// com o checkAudience e o checkController que o apply_status_effect usa, e devolve o mesmo erro.
// Quem segura um Preso da falha não pode estar entre os que testam: a falha o prenderia a ele
// mesmo, e a recusa vem antes de algum dado cair.
func checkFailureDrafts(s *matchsession.MatchSession, masterUUID uuid.UUID, req matchsession.SkillTestRequest) error {
	failures := []*skilltest.Failure{req.Shared.Failure}
	tested := make(map[uuid.UUID]bool, len(req.Characters))
	for _, c := range req.Characters {
		failures = append(failures, c.Override.Failure)
		tested[c.CharacterID] = true
	}
	for _, f := range failures {
		if f == nil {
			continue
		}
		for _, d := range f.Statuses {
			if err := checkAudience(s, masterUUID, d.Audience); err != nil {
				return err
			}
			if err := checkController(s, d.Params.ControllerID); err != nil {
				return err
			}
			if err := checkHolder(s, d.Params.HolderID); err != nil {
				return err
			}
			if h := d.Params.HolderID; h != nil && tested[*h] {
				return invalidParams("Quem segura não pode estar entre os que testam.")
			}
		}
	}
	return nil
}

func (uc *SkillTestsUC) Roll(
	s *matchsession.MatchSession, callerUUID, testID uuid.UUID, swapTo *skilltest.Subject, now time.Time,
) (SkillTestChange, error) {
	now = now.Truncate(time.Microsecond)
	b, c, err := s.RollSkillTest(callerUUID, testID, swapTo, now)
	if err != nil {
		return SkillTestChange{}, err
	}
	// Com troca pedida o teste não resolveu: o settle não o toca até a decisão do mestre.
	return uc.settle(s, b, []*skilltest.Check{c}, now)
}

func (uc *SkillTestsUC) DecideSwap(
	s *matchsession.MatchSession, masterUUID, callerUUID, testID uuid.UUID, d matchsession.SwapDecision, now time.Time,
) (SkillTestChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return SkillTestChange{}, err
	}
	now = now.Truncate(time.Microsecond)
	b, c, err := s.DecideSkillTestSwap(testID, d, now)
	if err != nil {
		return SkillTestChange{}, err
	}
	return uc.settle(s, b, []*skilltest.Check{c}, now)
}

func (uc *SkillTestsUC) Conclude(
	s *matchsession.MatchSession, masterUUID, callerUUID, batchID uuid.UUID, rollMissing bool, now time.Time,
) (SkillTestChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return SkillTestChange{}, err
	}
	now = now.Truncate(time.Microsecond)
	b, resolved, err := s.ConcludeSkillTestBatch(batchID, rollMissing, now)
	if err != nil {
		return SkillTestChange{}, err
	}
	return uc.settle(s, b, resolved, now)
}

// settle aplica o que cada teste resolvido neste comando causa e devolve o retrato do lote. A
// sessão já subiu a Version pela rolagem; sobe-se mais uma vez, e só se alguma consequência foi
// gravada nos testes.
func (uc *SkillTestsUC) settle(
	s *matchsession.MatchSession, b *skilltest.Batch, resolved []*skilltest.Check, now time.Time,
) (SkillTestChange, error) {
	var status StatusEffectChange
	wrote := false
	for _, c := range resolved {
		if !c.Resolved() || c.Consequence != nil {
			continue
		}
		cons, err := uc.consequenceOf(s, c, &status, now)
		if err != nil {
			return SkillTestChange{}, err
		}
		if cons != nil {
			c.Consequence = cons
			wrote = true
		}
	}
	if wrote {
		b.Version++
	}
	return SkillTestChange{Batch: b.Clone(), Status: status}, nil
}

// consequenceOf aplica o que a falha causa a um teste (spec §4.6): rolou e falhou, ou não rolou
// (quem não rolou falha), leva os status e o dano inteiro; quem passou não leva nada, nem dano
// nem o atordoamento que viria dele (dono, 2026-12-22). Devolve nil quando nada foi causado: o
// teste passou, a falha não causa nada, ou a ficha saiu da partida (não há em quem aplicar).
func (uc *SkillTestsUC) consequenceOf(
	s *matchsession.MatchSession, c *skilltest.Check, status *StatusEffectChange, now time.Time,
) (*skilltest.Consequence, error) {
	if _, err := s.GetCharSheet(c.CharacterID); err != nil {
		return nil, nil
	}
	if c.Passed() {
		return nil, nil
	}
	dmg := c.Failure.Damage
	hasStatuses := len(c.Failure.Statuses) > 0
	hasDamage := dmg != nil
	if !hasStatuses && !hasDamage {
		return nil, nil
	}

	cons := &skilltest.Consequence{}
	changed := false
	if hasStatuses {
		for _, d := range c.Failure.Statuses {
			// A CD em dados rola agora, uma vez para este personagem (d é cópia do status).
			if err := s.RollStatusDifficulty(&d.Params); err != nil {
				return nil, fmt.Errorf("roll skill test failure status %s difficulty for %s: %w", d.Kind, c.CharacterID, err)
			}
			next, added, merged, err := statuseffect.Apply(s.StatusEffectsOf(c.CharacterID), c.CharacterID, d, uuid.New, now)
			if errors.Is(err, statuseffect.ErrAlreadyApplied) {
				// D6: o que o personagem já tem (e não soma, E11) fica como está; o resto da falha vale.
				cons.Skipped = append(cons.Skipped, d.Kind)
				continue
			}
			if errors.Is(err, statuseffect.ErrSelfHolder) {
				// O pedido recusa quem segura entre os que testam; se ainda assim chegar aqui, o
				// Preso é pulado para este personagem em vez de abortar depois dos dados.
				cons.Skipped = append(cons.Skipped, d.Kind)
				continue
			}
			if err != nil {
				// O pedido validou cada status: chegar aqui é um defeito.
				return nil, fmt.Errorf("apply skill test failure status %s to %s: %w", d.Kind, c.CharacterID, err)
			}
			if merged == nil && len(added) == 0 {
				// Reaplicar sem somar nada (Atordoado sem pontos): o que já tem fica como está.
				cons.Skipped = append(cons.Skipped, d.Kind)
				continue
			}
			next, writes := applicationWrites(next, added, merged, now)
			s.ReplaceStatusEffects(c.CharacterID, next)
			changed = true
			// E11: reaplicar soma no existente; conta como aplicado, gravado como edição.
			for _, w := range writes {
				cons.Applied = append(cons.Applied, w.Effect.ID)
				status.Writes = append(status.Writes, w)
				if w.Effect.Kind == statuseffect.KindHidden {
					status.HiddenChanged = true
				}
			}
		}
	}
	if hasDamage {
		res, dc, err := s.DamageFromSkillTest(c.CharacterID, dmg.Raw(), dmg.Defendable)
		if err != nil {
			return nil, fmt.Errorf("apply skill test damage to %s: %w", c.CharacterID, err)
		}
		cons.Damage = &res
		if dc != nil {
			status.HP = append(status.HP, *dc)
			// D8: o HP abaixo do mínimo da barra aplica o Morto na hora.
			if w, died := s.DeathBySystem(c.CharacterID, now); died {
				status.Writes = append(status.Writes, w)
				cons.Died = true
				changed = true
			}
		}
		// E10: o dano final rola Tenacidade contra ele; a falha põe (ou soma) o Atordoado. Quem
		// morreu com o dano não rola (a sessão devolve nil).
		stun, w, err := s.StunFromSkillTest(c.CharacterID, res.Final, c.Origin.BatchID, now)
		if err != nil {
			return nil, fmt.Errorf("apply skill test stun to %s: %w", c.CharacterID, err)
		}
		cons.Stun = stun
		if w != nil {
			status.Writes = append(status.Writes, *w)
			changed = true
		}
	}
	if changed && !slices.Contains(status.Characters, c.CharacterID) {
		status.Characters = append(status.Characters, c.CharacterID)
	}
	return cons, nil
}

var _ ISkillTests = (*SkillTestsUC)(nil)
