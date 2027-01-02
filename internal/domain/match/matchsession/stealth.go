package matchsession

import (
	"bytes"
	"maps"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// PerceptionPath lê a posição de duas fichas, sem juntar a visão do jogador.
type PerceptionPath func(observer, subject uuid.UUID) (PerceptionTarget, bool)

func (s *MatchSession) validateSenses(a *action.Action, spec *ChainSpec) error {
	if !a.Stealth && a.Search == "" {
		return nil
	}
	if a.Search != "" && (!skilltest.IsLocatingSense(enum.SkillName(a.Search)) || a.Stealth || a.Move != nil) {
		return skillTestInvalid("Procurar exige um sentido de localização e uma ação própria.")
	}
	if len(a.TargetID) != 0 || a.Attack != nil || a.Feint != nil || a.Defense != nil ||
		a.Repel != nil || a.Dodge != nil || a.Trigger != nil || a.Interact != nil ||
		a.ReleaseEffectID != nil || len(a.Skills) > 0 ||
		spec != nil && (len(spec.Tests) > 0 || len(spec.Steps) > 0) {
		return skillTestInvalid("Envie a tentativa sem alvo nem outros testes.")
	}
	if m := a.Move; m != nil && m.From != nil {
		// O movimento só paga a tentativa se ela sair da casa de origem do trecho.
		origin := *m.From
		if tail := s.MoveChainTail(a.GetActorID()); tail != nil {
			origin = tail.Move.Position
		}
		if origin[0] == m.Position[0] && origin[1] == m.Position[1] {
			return chainInvalid("Para se esconder parado, envie a tentativa sem movimento.")
		}
	}
	return nil
}

func (s *MatchSession) hiddenEffect(id uuid.UUID) (statuseffect.Effect, bool) {
	for _, e := range s.statusEffects[id] {
		if e.Kind == statuseffect.KindHidden {
			return e, true
		}
	}
	return statuseffect.Effect{}, false
}

func (s *MatchSession) CurrentStealth(id uuid.UUID) (skilltest.Observation, bool) {
	e, ok := s.hiddenEffect(id)
	if !ok {
		return skilltest.Observation{}, false
	}
	o, ok := s.observations[e.ID]
	return o, ok && o.ActorID == id && o.MatchID == s.matchUUID
}

func (s *MatchSession) RememberObservation(o skilltest.Observation) {
	if o.Kind != "stealth" || o.MatchID != s.matchUUID {
		return
	}
	if e, ok := s.hiddenEffect(o.ActorID); !ok || e.ID != o.EffectID {
		return
	}
	if s.observations == nil {
		s.observations = make(map[uuid.UUID]skilltest.Observation)
	}
	// A saída ainda usa a última lista ao carimbar o evento. Uma nova
	// instância não precisa mais da anterior, nem das suas comparações.
	for id, previous := range s.observations {
		if previous.ActorID == o.ActorID && id != o.EffectID {
			delete(s.observations, id)
		}
	}
	s.observations[o.EffectID] = o
}

// PerceivedEffect projeta a lista desta partida. A ficha compartilhada não leva a CD nem as liberações.
func (s *MatchSession) PerceivedEffect(e statuseffect.Effect) statuseffect.Effect {
	if e.Kind != statuseffect.KindHidden {
		return e
	}
	o, ok := s.observations[e.ID]
	if !ok {
		return e
	}
	a := &statuseffect.Audience{Everyone: o.Everyone}
	if !o.Everyone {
		a.Players = slices.Collect(maps.Keys(o.Grants))
		if owner := s.charToPlayer[e.CharacterID.String()]; s.IsPlayerParticipant(owner) && !slices.Contains(a.Players, owner) {
			a.Players = append(a.Players, owner)
		}
		sortCharacters(a.Players)
	}
	e.Audience = a
	return e
}

func sortCharacters(ids []uuid.UUID) {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
}

func (s *MatchSession) newObservation(kind string, actor, turn, act uuid.UUID) skilltest.Observation {
	return skilltest.Observation{
		ID: uuid.New(), Kind: kind, MatchID: s.matchUUID, ActorID: actor,
		TurnID: turn, ActionID: act, At: s.now().Truncate(time.Microsecond),
	}
}

func (s *MatchSession) Hide(actor, turn, act uuid.UUID, forced bool, path PerceptionPath) (skilltest.Observation, []statuseffect.Write, error) {
	o := s.newObservation("stealth", actor, turn, act)
	c := &skilltest.Check{CharacterID: actor}
	if forced {
		c.Condition.Bias = -1
	}
	if err := s.ResolveStealth(c, o.At); err != nil {
		return o, nil, err
	}
	o.Stealth = c
	o.StatusBias = s.skillTestReading(c).Bias
	o.GradeCuts = s.perceptionRules.Cuts
	prev, exists := s.hiddenEffect(actor)
	if c.Outcome.AutoFailed {
		o.EffectID = prev.ID
		return o, s.Expose(actor), nil
	}
	ids := s.CharacterIDs()
	sortCharacters(ids)
	if err := s.observeHidden(&o, ids, c.Outcome.Total, path); err != nil {
		return o, nil, err
	}
	current := s.statusEffects[actor]
	var writes []statuseffect.Write
	if exists {
		next, e, _, _, err := statuseffect.Edit(current, prev.ID, statuseffect.Patch{SetAudience: true}, o.At)
		if err != nil {
			return o, nil, err
		}
		writes = statuseffect.ApplyWrites(nil, &e)
		s.ReplaceStatusEffects(actor, next)
	} else {
		next, added, merged, err := statuseffect.Apply(current, actor, statuseffect.Draft{Kind: statuseffect.KindHidden}, uuid.New, o.At)
		if err != nil {
			return o, nil, err
		}
		writes = statuseffect.ApplyWrites(added, merged)
		s.ReplaceStatusEffects(actor, next)
	}
	o.EffectID = writes[0].Effect.ID
	s.RememberObservation(o)
	return o, writes, nil
}

func (s *MatchSession) Expose(id uuid.UUID) []statuseffect.Write {
	hidden, ok := s.hiddenEffect(id)
	if !ok {
		return nil
	}
	next, e, err := statuseffect.Remove(s.statusEffects[id], hidden.ID)
	if err != nil {
		return nil
	}
	s.ReplaceStatusEffects(id, next)
	return []statuseffect.Write{{Effect: e, Delete: true, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved}}}
}

func (s *MatchSession) observeHidden(o *skilltest.Observation, observers []uuid.UUID, dc int, path PerceptionPath) error {
	seen := make(map[uuid.UUID]bool, len(observers))
	for _, id := range observers {
		if id == o.ActorID || s.charSheets[id] == nil || seen[id] {
			continue
		}
		seen[id] = true
		t, ok := path(id, o.ActorID)
		if !ok {
			continue
		}
		t.CharacterID, t.Difficulty = o.ActorID, dc
		// A surpresa é automática como a observação habitual, mas usa dados
		// próprios de cada alvo, sem comparar a rolagem ao valor passivo.
		t.Active = o.Kind == "ambush"
		c := skilltest.Check{CharacterID: id}
		g, err := s.ResolvePerception(&c, t, o.At)
		if err != nil {
			return err
		}
		o.Readings = append(o.Readings, skilltest.Reading{TargetID: o.ActorID, Check: c, Grade: string(g)})
	}
	return nil
}

func (s *MatchSession) rollAmbush(current skilltest.Observation, turn, act uuid.UUID, targets []uuid.UUID) (*skilltest.Observation, error) {
	o := s.newObservation("ambush", current.ActorID, turn, act)
	o.EffectID = current.EffectID
	if s.perceptionPath == nil {
		return nil, skillTestInvalid("Falta a geometria da percepção para abrir o golpe.")
	}
	err := s.observeHidden(&o, targets, current.Stealth.Outcome.Total, s.perceptionPath)
	return &o, err
}

// Ambush resolve cada defesa apenas para este golpe. Com Escondido mantido,
// devolve também a tentativa vigente se ela ganhou algum leitor. A sala grava
// as duas observações no fechamento do golpe, sem alterar a abertura anterior.
func (s *MatchSession) Ambush(actor, turn, act uuid.UUID, targets []uuid.UUID) (*skilltest.Observation, *skilltest.Observation, error) {
	current, ok := s.CurrentStealth(actor)
	if !ok || current.Stealth == nil {
		return nil, nil, nil
	}
	closed := s.closedAttacks[act]
	o, err := closed.ambush, closed.err
	if o == nil && err == nil {
		o, err = s.rollAmbush(current, turn, act, targets)
	}
	if err != nil {
		return nil, nil, err
	}
	// Só a ação principal aceita troca de alvos. A abertura de uma resposta
	// no mesmo turno não pode substituir a Furtividade do golpe original.
	if t := s.openTurn(); t != nil && t.GetID() == turn && t.ActionRef().GetID() == act {
		s.openAmbush = &openingAmbush{
			report: *o, attemptID: current.ID, difficulty: current.Stealth.Outcome.Total,
			included: make(map[uuid.UUID]bool, len(targets)),
		}
		for _, id := range targets {
			s.openAmbush.included[id] = true
		}
	}
	updated, _ := s.applyAmbushReadings(*o, current.ID, o.Readings, closed.ambush == nil)
	return o, updated, nil
}

// Só as novas leituras concedem visão. Reprocessar a lista inteira devolveria
// uma permissão que o mestre já pode ter retirado de outro jogador.
func (s *MatchSession) applyAmbushReadings(o skilltest.Observation, attemptID uuid.UUID, readings []skilltest.Reading, open bool) (*skilltest.Observation, []uuid.UUID) {
	current, ok := s.CurrentStealth(o.ActorID)
	keep := ok && current.ID == attemptID && s.HiddenAttackPolicy(o.ActionID) == "keep"
	owner := s.charToPlayer[o.ActorID.String()]
	var updated *skilltest.Observation
	var viewers []uuid.UUID
	for _, v := range readings {
		id, passed := v.Check.CharacterID, v.Check.Passed()
		if open {
			s.SetSurprised(o.ActionID, id, !passed)
		}
		if !keep || !passed {
			continue
		}
		player := s.charToPlayer[id.String()]
		if player == owner || !s.IsPlayerParticipant(player) {
			continue
		}
		viewers = append(viewers, player)
		if _, seen := current.Grants[player]; seen || current.Everyone {
			continue
		}
		if updated == nil {
			// A gravação do turno anterior pode ainda usar a lista antiga.
			grants := make(map[uuid.UUID]time.Time, len(current.Grants)+1)
			maps.Copy(grants, current.Grants)
			current.Grants = grants
			updated = &current
		}
		current.Grants[player] = o.At
	}
	if updated != nil {
		s.RememberObservation(current)
	}
	return updated, viewers
}

// Search reutiliza a tentativa inclusive quando a parede muda o sentido de uma comparação.
func (s *MatchSession) Search(actor, turn, act uuid.UUID, sense enum.SkillName, path PerceptionPath) (skilltest.Observation, error) {
	o := s.newObservation("search", actor, turn, act)
	if s.ended {
		return o, ErrMatchEnded
	}
	if s.charSheets[actor] == nil {
		return o, ErrCharSheetNotFound
	}
	if !skilltest.IsLocatingSense(sense) {
		return o, skillTestInvalid("Use um sentido que localiza o personagem.")
	}
	ids := s.CharacterIDs()
	sortCharacters(ids)
	var dice action.RollAttempts
	for _, id := range ids {
		hidden, ok := s.CurrentStealth(id)
		if !ok || id == actor || hidden.Stealth == nil {
			continue
		}
		t, ok := path(actor, id)
		if !ok {
			continue
		}
		t.CharacterID, t.Difficulty, t.Active, t.Sense = id, hidden.Stealth.Outcome.Total, true, sense
		c := skilltest.Check{CharacterID: actor, Attempts: dice}
		g, err := s.ResolvePerception(&c, t, o.At)
		if err != nil {
			return o, err
		}
		if !c.Attempts.IsEmpty() {
			dice = c.Attempts
		}
		o.Readings = append(o.Readings, skilltest.Reading{TargetID: id, Check: c, Grade: string(g)})
	}
	return o, nil
}

func (s *MatchSession) StealthAttempt(id uuid.UUID) (skilltest.Observation, error) {
	for _, o := range s.observations {
		if o.ID == id {
			if current, ok := s.CurrentStealth(o.ActorID); ok && current.ID == id {
				return o, nil
			}
		}
	}
	return skilltest.Observation{}, skillTestInvalid("Esta tentativa de Furtividade já não está em vigor.")
}

// ReviseStealth prepara a edição para o chamador instalar depois de gravar. Muda só a CD. Preserva geometria, observadores e dados do instante da tentativa.
func (s *MatchSession) ReviseStealth(id uuid.UUID, cond action.RollCondition) (skilltest.Observation, error) {
	o, err := s.StealthAttempt(id)
	if err != nil {
		return o, err
	}
	if o.Stealth == nil || o.Stealth.Outcome == nil {
		return o, skillTestInvalid("Escondido sem Furtividade não tem teste para editar.")
	}
	if s.ended {
		return o, ErrMatchEnded
	}
	if s.charSheets[o.ActorID] == nil {
		return o, ErrCharSheetNotFound
	}
	c := *o.Stealth
	prev := c.Outcome
	if o.GradeCuts == ([3]int{}) {
		// O formato anterior guardava apenas o viés líquido limitado e a condição.
		o.StatusBias = prev.Bias - c.Condition.Bias
		o.GradeCuts = s.perceptionRules.Cuts
	}
	rc := action.RollCheck{Attempts: c.Attempts}
	rc.Attempts.Extra = slices.Clip(rc.Attempts.Extra)
	out := s.deriveCheck(&rc, service.RollInput{
		SkillName: c.Subject.Name(), SkillValue: prev.SkillValue, Condition: &cond,
		Status: service.StatusRoll{Bias: o.StatusBias, Penalty: prev.Modifier - c.Condition.Modifier, AutoFail: prev.AutoFailed},
	})
	c.Condition, c.Attempts, c.Outcome = cond, rc.Attempts, &out
	o.Stealth = &c
	delta := out.Total - prev.Total
	if delta == 0 {
		return o, nil
	}
	o.Readings = slices.Clone(o.Readings)
	for i := range o.Readings {
		r := &o.Readings[i]
		r.Check.Difficulty.Value += delta
		r.Grade = string(perceptionGrade(&r.Check, o.GradeCuts))
	}
	return o, nil
}
