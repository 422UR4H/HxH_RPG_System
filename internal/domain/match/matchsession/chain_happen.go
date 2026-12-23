package matchsession

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A corrente acontece (spec fase 2, §5.5 e T9/T10): quando a ação ou a reação abre — ou no
// fechamento do turno, para a reação que ninguém abriu —, a corrente deixa de ser previsão do
// mestre. Aqui nascem os testes dos alvos contra a finta e a Guarda aberta de quem caiu, e daí
// em diante a corrente acompanha as edições do mestre (walkChainOn). Tudo roda sob o r.mu de quem
// chama.

// addChainHappening junta o que uma corrente fez ao que a sala ainda não recolheu.
func (s *MatchSession) addChainHappening(h ChainHappening) { s.chainPending.add(h) }

// TakeChainHappening devolve, e esquece, o que as correntes fizeram em caminhos que não o
// devolvem (uma mudança de status, ResolveTurn, o desfazer, OpenReaction): a Guarda aberta posta
// ou tirada e os testes contra a finta que passaram. A sala o chama depois de cada comando que
// pode andar uma corrente, sob a mesma trava de escrita.
func (s *MatchSession) TakeChainHappening() ChainHappening {
	h := s.chainPending
	s.chainPending = ChainHappening{}
	return h
}

// happenChain faz a corrente da ação ou reação acontecer, na abertura: marca o instante, nasce o
// teste de cada alvo personagem contra a finta e anda a corrente (a Guarda aberta de quem
// caiu entra aqui). Uma corrente que já aconteceu não acontece de novo.
func (s *MatchSession) happenChain(a *action.Action) ChainHappening {
	if a == nil {
		return ChainHappening{}
	}
	id := a.GetID()
	c := s.chains[id]
	if declarationOnly(c) {
		s.dropChain(id)
		c = nil
	}
	if c != nil && c.HappenedAt != nil {
		return ChainHappening{}
	}
	now := s.now().Truncate(time.Microsecond)
	feints := s.newFeintChecks(a, now)
	if c == nil {
		if len(feints) == 0 {
			return ChainHappening{}
		}
		// Só finta: a corrente existe para guardar os testes dos alvos.
		c = &skilltest.Chain{ActionID: id, ActorID: a.GetActorID(), Origin: skilltest.OriginAction, Steps: defaultChainSteps(a)}
		s.storeChain(c)
	}
	c.FeintChecks = feints
	c.HappenedAt = &now
	// A CD de sair do Preso é a guardada no efeito neste instante (E12).
	s.syncEscapeDifficulties(c)
	h := s.walkChainOn(id, a)
	c.MoveSkippedAtHappen = a.Chain.MoveSkipped
	// Os testes contra um status pesam agora, uma vez, com o desfecho deste instante.
	h.add(s.settleAgainstTests(c, now))
	if len(c.Tests) > 0 {
		h.Chains = append(h.Chains, id)
	}
	return h
}

// happenClosingChains faz acontecer, no fechamento, a corrente de toda reação do turno que ainda
// não aconteceu (a que ninguém abriu), antes da resolução final. A de quem o mestre tirou dos
// alvos não acontece (dono, 2026-12-23): a corrente sai da sessão sem abrir a Guarda de ninguém e
// sem ir ao histórico.
func (s *MatchSession) happenClosingChains(t *turn.Turn) ChainHappening {
	var out ChainHappening
	merge := out.add
	// A ação do turno aconteceu ao abrir; isto só pega um turno que chegou aqui sem passar por lá.
	act := t.ActionRef()
	if s.chains[act.GetID()] != nil {
		merge(s.happenChain(act))
	}
	for _, r := range t.GetReactions() {
		if c := s.chains[r.GetID()]; c != nil {
			if c.HappenedAt == nil && !slices.Contains(act.TargetID, r.GetActorID()) {
				s.dropChain(r.GetID())
				continue
			}
			merge(s.happenChain(t.ReactionRef(r.GetID())))
		}
	}
	return out
}

// newFeintChecks cria o teste de cada alvo personagem contra a finta da ação: Visão passiva
// (o valor base, sem dado — um viés o torna rolado como em todo teste passivo), CD = o total da
// finta, a CD que ninguém vê (secreto), do sistema. Nascem sem desfecho; quem os lê é
// refreshFeintChecks, que os resolve. Sem finta ou sem alvo personagem, nenhum.
func (s *MatchSession) newFeintChecks(a *action.Action, now time.Time) []*skilltest.Check {
	if a.Feint == nil || a.ReactToID != uuid.Nil {
		return nil
	}
	var out []*skilltest.Check
	for _, id := range a.TargetID {
		if s.CategorizeTarget(id) != service.TargetKindCharacter {
			continue
		}
		sub := skilltest.Subject{Skill: enum.Vision}
		at := now
		out = append(out, &skilltest.Check{
			ID: uuid.New(), CharacterID: id,
			Origin:     skilltest.Origin{Kind: skilltest.OriginFeint, ActionID: a.GetID()},
			Subject:    sub,
			Display:    skilltest.DisplaySecret,
			Public:     skilltest.PublicByDefault(sub, nil),
			Producer:   skilltest.ProducerSystem,
			State:      skilltest.StateAwaiting,
			ResolvedAt: &at,
		})
	}
	return out
}

// deriveFeint deriva o total da finta como as velocidades: os dados que caíram no envio, a
// perícia Feint da ficha, a condição do mestre e os status do ator no conjunto do ataque. Hoje
// o total só dá a CD dos testes de Visão dos alvos; o peso dele no golpe ou na reação do alvo
// segue em aberto (spec §17.7, TODO(finta) em service.deriveHit).
func (s *MatchSession) deriveFeint(a *action.Action) {
	sheet := s.charSheets[a.GetActorID()]
	if a.Feint == nil || sheet == nil {
		return
	}
	a.Feint.SkillName = enum.Feint.String()
	a.Feint.SkillValue = skillValueOn(sheet, enum.Feint)
	a.Feint.Result = s.deriveCheck(a.Feint, service.RollInput{
		SkillName:  a.Feint.SkillName,
		SkillValue: a.Feint.SkillValue,
		Condition:  a.Feint.Context.Condition,
		Status: s.statusRoll(a.GetActorID(), statuseffect.Test{
			Skill: enum.Feint, Domains: []statuseffect.Domain{statuseffect.DomainAttack},
		}),
	}).Total
}

// readFeintCheck relê o teste contra a finta, passivo, com os mesmos dados.
func (s *MatchSession) readFeintCheck(ck *skilltest.Check) {
	out := s.deriveSkillTest(ck, true)
	ck.Outcome = &out
	ck.State = skilltest.StateRolled
	ck.AutoFailKinds = nil
	if out.AutoFailed {
		ck.AutoFailKinds = statuseffect.RollEffectOf(s.statusEffects[ck.CharacterID], ck.Subject.StatusTest()).AutoFailKinds
	}
}

// refreshFeintChecks faz a CD de cada teste contra a finta acompanhar o total da finta (uma
// edição do mestre na condição dela, um status do atacante) e o relê. Devolve os ids dos que
// passaram agora; quem já tinha passado não se repete, e a linha de quem viu nunca é tirada.
func (s *MatchSession) refreshFeintChecks(c *skilltest.Chain, a *action.Action) []uuid.UUID {
	if c.HappenedAt == nil || len(c.FeintChecks) == 0 || a.Feint == nil {
		return nil
	}
	s.deriveFeint(a)
	var passed []uuid.UUID
	for _, ck := range c.FeintChecks {
		was := ck.Passed()
		ck.Difficulty = skilltest.Difficulty{Value: a.Feint.Result}
		ck.NoDifficulty = false
		s.readFeintCheck(ck)
		if !was && ck.Passed() {
			passed = append(passed, ck.ID)
		}
	}
	return passed
}

// syncChainGuard, depois de um Walk numa corrente que já aconteceu, põe ou tira a Guarda aberta
// do ator (T9). A quebra da corrente ou a falta de 10 na Carga pede a Guarda (só se o ator ainda não a
// tem: a que ele já tinha não é da corrente); sai se nenhum teste a pede mais, mas só a que
// ela mesma pôs. A Guarda que outro caminho tirou (o mestre) solta o vínculo e não volta
// sozinha. Devolve as escritas de status, com o evento que a sala carimba; vazio se nada mudou
// — e então nada é relido, o que corta a recursão (rederiveForStatus anda a corrente de novo).
func (s *MatchSession) syncChainGuard(ch *skilltest.Chain, now time.Time) []statuseffect.Write {
	if ch == nil || ch.HappenedAt == nil {
		return nil
	}
	broken := slices.ContainsFunc(ch.Tests, func(t *skilltest.Check) bool { return t.Breaks || t.ChargeShortfall >= 10 })
	actor := ch.ActorID
	effects := s.statusEffects[actor]
	var writes []statuseffect.Write
	if ch.GuardEffectID != nil {
		i := slices.IndexFunc(effects, func(e statuseffect.Effect) bool { return e.ID == *ch.GuardEffectID })
		switch {
		case i < 0:
			// Tirada por outro caminho: o vínculo acaba, a corrente não a repõe.
			ch.GuardEffectID = nil
		case !broken:
			gone := effects[i].Clone()
			next := slices.Delete(slices.Clone(effects), i, i+1)
			s.ReplaceStatusEffects(actor, next)
			ch.GuardEffectID = nil
			writes = append(writes, statuseffect.Write{
				Delete: true, Effect: gone, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved},
			})
		}
	}
	if broken && !ch.WasBroken && ch.GuardEffectID == nil &&
		!slices.ContainsFunc(s.statusEffects[actor], func(e statuseffect.Effect) bool { return e.Kind == statuseffect.KindOpenGuard }) {
		next, added, _, err := statuseffect.Apply(s.statusEffects[actor], actor,
			statuseffect.Draft{Kind: statuseffect.KindOpenGuard}, uuid.New, now)
		if err == nil && len(added) > 0 {
			s.ReplaceStatusEffects(actor, next)
			id := added[0].ID
			ch.GuardEffectID = &id
			ch.OwnEffects = append(ch.OwnEffects, id)
			writes = append(writes, statuseffect.Write{
				Effect: added[0].Clone(), Event: &statuseffect.Event{Change: statuseffect.ChangeApplied},
			})
		}
	}
	ch.WasBroken = broken
	if len(writes) > 0 {
		// A Guarda muda o que o ator lê (a fuga, a defesa padrão): refaz o que ele deriva. O
		// estado da corrente já está em ordem, então a releitura dela não entra aqui de novo.
		s.rederiveForStatus(actor)
	}
	return writes
}
