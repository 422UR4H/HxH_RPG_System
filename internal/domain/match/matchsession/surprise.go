package matchsession

import (
	"maps"
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// Cada contra-ataque abre sua própria defesa, mesmo contra a mesma ficha.
type surpriseKey struct {
	parent, actor uuid.UUID
}

type surpriseState uint8

const (
	surprisePending surpriseState = iota + 1
	surpriseFailed
)

// MarkSurprisePending trava as respostas até a sala assentar os movimentos
// do turno anterior e chamar SetSurprised para cada alvo, ainda sem anúncio.
func (s *MatchSession) MarkSurprisePending(a *action.Action) {
	if a == nil || a.Attack == nil || a.Feint != nil {
		return
	}
	if s.surprises == nil {
		s.surprises = make(map[surpriseKey]surpriseState)
	}
	for _, actor := range a.TargetID {
		s.surprises[surpriseKey{a.GetID(), actor}] = surprisePending
	}
}

// SetSurprised guarda a leitura da abertura ou da edição só para esse golpe.
func (s *MatchSession) SetSurprised(parentID, actorID uuid.UUID, surprised bool) {
	key := surpriseKey{parentID, actorID}
	if !surprised {
		delete(s.surprises, key)
		return
	}
	if s.surprises == nil {
		s.surprises = make(map[surpriseKey]surpriseState)
	}
	s.surprises[key] = surpriseFailed
}

// Surprised bloqueia a oferta de respostas ativas tanto durante o teste quanto após uma falha.
func (s *MatchSession) Surprised(parentID, actorID uuid.UUID) bool {
	return s.surprises[surpriseKey{parentID, actorID}] != 0
}

// A resposta explícita só pode confirmar as passivas já sentadas. Verificar
// os componentes também impede enviar um ataque com o nome de reação padrão.
func (s *MatchSession) surpriseRefusal(r *action.Action, spec *ChainSpec) error {
	if !s.Surprised(r.ReactToID, r.GetActorID()) {
		return nil
	}
	if s.surprises[surpriseKey{r.ReactToID, r.GetActorID()}] == surprisePending ||
		r.ReactionKind != action.ReactDefault || r.Dodge == nil || r.Dodge.SkillName != enum.Reflex.String() ||
		r.Move != nil || r.Attack != nil || r.Repel != nil || r.Defense != nil || r.Interact != nil ||
		r.Trigger != nil || len(r.Skills) != 0 || (spec != nil && len(spec.Tests) != 0) {
		return errtext.Sentence("Essa reação não está disponível para este golpe.")
	}
	return nil
}

// SetHiddenAttackPolicy registra a decisão do mestre antes da abertura.
// Uma escolha vazia restaura a regra da arma. A sala verifica a autoria.
func (s *MatchSession) SetHiddenAttackPolicy(id uuid.UUID, policy string) error {
	if policy != "" && policy != "keep" && policy != "remove" {
		return errtext.Sentence("Escolha manter ou retirar Escondido, ou restaure a regra do golpe.")
	}
	a := s.queuedAction(id)
	if t := s.openTurn(); a == nil && t != nil && !t.IsOpened(id) {
		a = t.Counterattack(id)
	}
	if a == nil || a.Attack == nil || a.Feint != nil {
		return errtext.Sentence("Escolha um ataque ou contra-ataque ainda não aberto.")
	}
	if policy == "" {
		delete(s.hiddenAttackPolicies, id)
		return nil
	}
	if s.hiddenAttackPolicies == nil {
		s.hiddenAttackPolicies = make(map[uuid.UUID]string)
	}
	s.hiddenAttackPolicies[id] = policy
	return nil
}

func (s *MatchSession) HiddenAttackPolicy(actionID uuid.UUID) string {
	if policy := s.hiddenAttackPolicies[actionID]; policy != "" {
		return policy
	}
	return s.closedAttacks[actionID].policy
}

// HiddenAttackPolicies entrega uma cópia apenas ao estado privado do mestre.
func (s *MatchSession) HiddenAttackPolicies() map[uuid.UUID]string {
	return maps.Clone(s.hiddenAttackPolicies)
}

// A CD vem da abertura, mesmo que o golpe retire Escondido. Uma nova
// Furtividade pode reutilizar o efeito, mas nunca o ID da tentativa.
type openingAmbush struct {
	report     skilltest.Observation
	attemptID  uuid.UUID
	difficulty int
	included   map[uuid.UUID]bool
	pending    *AmbushUpdate
}

// AmbushUpdate mantém uma única ocorrência por golpe. Viewers são os
// jogadores que perceberam o atacante pelos alvos acrescentados nesta edição.
type AmbushUpdate struct {
	Report  skilltest.Observation
	Readers *skilltest.Observation
	Viewers []uuid.UUID
}

func (s *MatchSession) includeAmbushTargets(act uuid.UUID, targets []uuid.UUID) error {
	a := s.openAmbush
	if a == nil || a.report.ActionID != act {
		return nil
	}
	var added []uuid.UUID
	for _, id := range targets {
		if !a.included[id] {
			added = append(added, id)
		}
	}
	if len(added) == 0 {
		return nil
	}
	// O primeiro anúncio e a transação anterior podem conservar a lista
	// original. Acrescente as leituras sem escrever no retrato já entregue.
	report := a.report
	n := len(report.Readings)
	report.Readings = slices.Clip(report.Readings)
	if err := s.observeHidden(&report, added, a.difficulty, s.perceptionPath); err != nil {
		return err
	}
	for _, id := range added {
		a.included[id] = true
	}
	if len(report.Readings) > n {
		readers, viewers := s.applyAmbushReadings(report, a.attemptID, report.Readings[n:], true)
		a.report = report
		a.pending = &AmbushUpdate{Report: report, Readers: readers, Viewers: viewers}
	}
	return nil
}

// TakeAmbushUpdate entrega à sala o que a edição acrescentou, sob a mesma
// trava que alterou os alvos. Uma ficha que só voltou não gera novo anúncio.
func (s *MatchSession) TakeAmbushUpdate() *AmbushUpdate {
	a := s.openAmbush
	if a == nil {
		return nil
	}
	update := a.pending
	a.pending = nil
	return update
}

// O anúncio do fechamento ainda processa os contra-ataques que ninguém abriu.
// Conservar só esse turno, sem devolver as escolhas encerradas na reconexão.
type closedAttack struct {
	policy string
	ambush *skilltest.Observation
	err    error
}

func (s *MatchSession) SetPerceptionPath(path PerceptionPath) { s.perceptionPath = path }

// O contra-ataque fechado acontece antes do dano. Um Atordoado causado pelo
// próprio golpe não pode anular a percepção da vítima retroativamente.
func (s *MatchSession) closeHiddenAttacks(t *turn.Turn) {
	s.closedAttacks = nil
	archive := func(a *action.Action) {
		id := a.GetID()
		c := closedAttack{policy: s.hiddenAttackPolicies[id]}
		delete(s.hiddenAttackPolicies, id)
		if !t.IsOpened(id) && t.Counterattack(id) != nil && IsMeleeWeapon(a.Attack.Weapon) {
			if o, ok := s.CurrentStealth(a.GetActorID()); ok && o.Stealth != nil {
				c.ambush, c.err = s.rollAmbush(o, t.GetID(), id, a.TargetID)
			}
		}
		if c.policy != "" || c.ambush != nil || c.err != nil {
			if s.closedAttacks == nil {
				s.closedAttacks = make(map[uuid.UUID]closedAttack)
			}
			s.closedAttacks[id] = c
		}
	}
	archive(t.ActionRef())
	for _, r := range t.GetReactions() {
		archive(&r)
	}
}
