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
	// O Postgres guarda microssegundos: memória e disco concordam (mesmo motivo do Apply de status).
	now = now.Truncate(time.Microsecond)
	b, resolved, err := s.RequestSkillTests(masterUUID, req, now)
	if err != nil {
		return SkillTestChange{}, err
	}
	return uc.settle(s, b, resolved, now)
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
// (quem não rolou falha), leva os status e o dano inteiro; rolou e passou leva só a metade do
// dano, se o pedido a pede. Devolve nil quando nada foi causado: o teste passou sem metade no
// sucesso, a falha não causa nada, ou a ficha saiu da partida (não há em quem aplicar).
func (uc *SkillTestsUC) consequenceOf(
	s *matchsession.MatchSession, c *skilltest.Check, status *StatusEffectChange, now time.Time,
) (*skilltest.Consequence, error) {
	if _, err := s.GetCharSheet(c.CharacterID); err != nil {
		return nil, nil
	}
	passed := c.Passed()
	dmg := c.Failure.Damage
	hasStatuses := !passed && len(c.Failure.Statuses) > 0
	hasDamage := dmg != nil && (!passed || dmg.HalfOnSuccess)
	if !hasStatuses && !hasDamage {
		return nil, nil
	}

	cons := &skilltest.Consequence{}
	changed := false
	if hasStatuses {
		for _, d := range c.Failure.Statuses {
			next, added, err := statuseffect.Apply(s.StatusEffectsOf(c.CharacterID), c.CharacterID, d, uuid.New, now)
			if errors.Is(err, statuseffect.ErrAlreadyApplied) {
				// D6: o que o personagem já tem fica como está; o resto da falha vale.
				cons.Skipped = append(cons.Skipped, d.Kind)
				continue
			}
			if err != nil {
				// O pedido validou cada status: chegar aqui é um defeito.
				return nil, fmt.Errorf("apply skill test failure status %s to %s: %w", d.Kind, c.CharacterID, err)
			}
			s.ReplaceStatusEffects(c.CharacterID, next)
			changed = true
			for _, e := range added {
				cons.Applied = append(cons.Applied, e.ID)
				status.Writes = append(status.Writes, statuseffect.Write{
					Effect: e, Event: &statuseffect.Event{Change: statuseffect.ChangeApplied},
				})
				if e.Kind == statuseffect.KindHidden {
					status.HiddenChanged = true
				}
			}
		}
	}
	if hasDamage {
		raw := dmg.Raw()
		if passed {
			raw /= 2 // metade do bruto, para baixo, antes da defesa
		}
		res, dc, err := s.DamageFromSkillTest(c.CharacterID, raw, dmg.Defendable)
		if err != nil {
			return nil, fmt.Errorf("apply skill test damage to %s: %w", c.CharacterID, err)
		}
		cons.Damage = &res
		if dc != nil {
			status.HP = append(status.HP, HPChange{
				CharacterID: dc.CharacterID, Sheet: dc.Sheet, NewHP: dc.NewHP, Delta: dc.Delta,
			})
			// D8: o HP abaixo do mínimo da barra aplica o Morto na hora.
			if w, died := s.DeathBySystem(c.CharacterID, now); died {
				status.Writes = append(status.Writes, w)
				cons.Died = true
				changed = true
			}
		}
	}
	if changed && !slices.Contains(status.Characters, c.CharacterID) {
		status.Characters = append(status.Characters, c.CharacterID)
	}
	return cons, nil
}

var _ ISkillTests = (*SkillTestsUC)(nil)
