package matchsession

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

const feintOnly = "A finta só pode imitar um ataque comum, um movimento ou os dois juntos."

func (s *MatchSession) validateFeintTarget(actor uuid.UUID, targets []uuid.UUID) error {
	if len(targets) != 1 || targets[0] == actor || s.CategorizeTarget(targets[0]) != service.TargetKindCharacter {
		return errtext.Sentence("Escolha um único outro personagem para fintar.")
	}
	return nil
}

func (s *MatchSession) validateFeint(a *action.Action, spec *ChainSpec) error {
	if s.activeRound.GetMode() != enum.Race {
		return errtext.Sentence("Só é possível fintar no round disputado.")
	}
	if err := s.validateFeintTarget(a.GetActorID(), a.TargetID); err != nil {
		return err
	}
	if isReaction(a) || (a.Move == nil && a.Attack == nil) || a.Interact != nil || a.Trigger != nil ||
		a.Defense != nil || a.Dodge != nil || a.Repel != nil || a.ReleaseEffectID != nil ||
		(a.Attack != nil && (a.Attack.Grab != "" || a.Attack.Charge != nil || a.Attack.Spread != "")) ||
		(a.Move != nil && a.Move.Charge != nil) || len(a.Skills) > 0 || (spec != nil && len(spec.Tests) > 0) {
		return errtext.Sentence(feintOnly)
	}
	return nil
}

// Só a Visão do alvo atual entra na corrente. Se o mestre voltar ao alvo
// anterior, ele recupera o mesmo teste, com os dados, ajustes e leitores.
func (s *MatchSession) retargetFeint(a *action.Action) {
	c := s.chains[a.GetID()]
	if c == nil || len(c.FeintChecks) == 0 {
		return
	}
	old := c.FeintChecks[0]
	id := a.TargetID[0]
	if old.CharacterID == id {
		return
	}
	if s.parkedFeintChecks == nil {
		s.parkedFeintChecks = make(map[uuid.UUID]*skilltest.Check)
	}
	s.parkedFeintChecks[old.CharacterID] = old
	if ck := s.parkedFeintChecks[id]; ck != nil {
		c.FeintChecks[0] = ck
		delete(s.parkedFeintChecks, id)
	} else {
		c.FeintChecks = s.newFeintChecks(a, s.now().Truncate(time.Microsecond))
	}
	s.addChainHappening(ChainHappening{Chains: []uuid.UUID{a.GetID()}})
}

// FeintEdge é a diferença que passa ao próximo elo e a Guarda particular
// contra o alvo. A Visão anulada não transmite diferença.
type FeintEdge struct {
	Margin  int
	Exposed bool
}

type feintReading struct {
	actor, target uuid.UUID
	edge          FeintEdge
}

// FeintAgainst consulta a prévia do turno, ou a última leitura liquidada
// daquele autor. Nunca expõe a margem de outro alvo.
func (s *MatchSession) FeintAgainst(actorID, targetID uuid.UUID) (FeintEdge, bool) {
	if s.feintSequences[actorID] == nil {
		return FeintEdge{}, false
	}
	v := s.feintEdges[actorID]
	if p := s.feintPreview; p != nil && p.actor == actorID {
		v = *p
	}
	if targetID == uuid.Nil || v.target != targetID {
		return FeintEdge{}, false
	}
	return v.edge, true
}

// Cada edição parte da última finta fechada. A prévia anterior nunca
// sustenta uma Guarda que só chegou a abrir durante a própria edição.
func (s *MatchSession) previewFeint(a *action.Action, ck *skilltest.Check) {
	if a == nil || a.Feint == nil {
		return
	}
	v := feintReading{actor: a.GetActorID(), target: ck.CharacterID}
	if ck.Passed() {
		if s.perceivedFeint == nil {
			s.perceivedFeint = make(map[uuid.UUID]bool)
		}
		s.perceivedFeint[v.target] = true
	}
	if margin, ok := ck.Margin(); ok {
		v.edge.Margin = -margin
		old := s.feintEdges[v.actor]
		v.edge.Exposed = (a.Attack != nil && margin >= 10) || (margin > 0 && old.target == v.target && old.edge.Exposed)
	}
	if seq := s.feintSequences[v.actor]; seq != nil && seq.origin == a.GetID() {
		seq.link.Speed = a.Speed.Result
		s.feintPreview = &v
		s.refreshSuccessor(v.actor)
	} else if s.feintPreview != nil {
		// Uma resposta à própria finta interrompe a continuação, sem
		// reescrever a brecha do contra-ataque que ainda está em curso.
		s.feintPreview = &v
	}
}

func (s *MatchSession) settleFeint() {
	s.feintBars = nil
	if p := s.feintPreview; p != nil {
		if s.feintEdges == nil {
			s.feintEdges = make(map[uuid.UUID]feintReading)
		}
		if seq := s.feintSequences[p.actor]; seq != nil {
			s.feintEdges[p.actor] = *p
			if seq.next != uuid.Nil && !s.IsQueued(seq.next) {
				s.stopFeint(p.actor)
			}
		}
	}
	clear(s.feintGuards)
	s.feintPreview = nil
	s.perceivedFeint = nil
	s.parkedFeintChecks = nil
}

// FeintReader inclui quem já tinha recebido a leitura antes de o mestre
// mudar o alvo. A troca não dá acesso à Visão do substituto.
func (s *MatchSession) FeintReader(actionID, playerID uuid.UUID) bool {
	c := s.chains[actionID]
	if c == nil || len(c.FeintChecks) == 0 {
		return false
	}
	reads := func(ck *skilltest.Check) bool {
		for _, v := range ck.Viewers {
			if v.PlayerID == playerID {
				return true
			}
		}
		return false
	}
	if reads(c.FeintChecks[0]) {
		return true
	}
	for _, ck := range s.parkedFeintChecks {
		if ck.Origin.ActionID == actionID && reads(ck) {
			return true
		}
	}
	return false
}

// A posição na fila e a margem têm prazos diferentes: depois de um
// movimento puro a próxima declaração conserva só a margem.
type feintSequence struct {
	origin, next uuid.UUID
	link         service.FeintLink
	turnsAtEarn  int
	acted        bool
}

// O vínculo recebe o id uma única vez, na primeira chegada posterior do
// ator. O StatusDrop conserva o mesmo vínculo enquanto a origem está fora,
// mesmo se a sucessora também sair antes do desfazer.
type feintBinding struct{ next uuid.UUID }

func (s *MatchSession) linkFeint(a *action.Action) {
	actor, id := a.GetActorID(), a.GetID()
	if seq := s.feintSequences[actor]; seq != nil && seq.next == uuid.Nil {
		seq.next = id
		s.refreshSuccessor(actor)
	}
	if waiting := s.unboundFeint[actor]; waiting != nil {
		waiting.next = id
		delete(s.unboundFeint, actor)
	}
	if a.Feint != nil {
		if s.feintNext == nil {
			s.feintNext = make(map[uuid.UUID]*feintBinding)
			s.unboundFeint = make(map[uuid.UUID]*feintBinding)
		}
		binding := &feintBinding{}
		s.feintNext[id], s.unboundFeint[actor] = binding, binding
	}
}

func (s *MatchSession) unlinkFeint(a *action.Action) {
	delete(s.feintNext, a.GetID())
	if seq := s.feintSequences[a.GetActorID()]; seq != nil && seq.next == a.GetID() {
		s.stopFeint(a.GetActorID())
	}
}

func (s *MatchSession) scheduleFeints() map[uuid.UUID]service.FeintLink {
	if len(s.feintSequences) == 0 && len(s.feintNext) == 0 {
		return nil
	}
	links := make(map[uuid.UUID]service.FeintLink)
	for origin, binding := range s.feintNext {
		if binding.next != uuid.Nil {
			links[binding.next] = service.FeintLink{PendingOrigin: origin}
		}
	}
	for _, seq := range s.feintSequences {
		if seq.next != uuid.Nil {
			links[seq.next] = seq.link
		}
	}
	return links
}

// Na projeção de uma finta ainda na fila, a Visão passiva já é conhecida.
// Se o status exigir dados, só na abertura teremos a diferença.
func (s *MatchSession) projectFeint(origin, next *action.Action) *action.Action {
	a := *next
	if a.Move != nil {
		m := *a.Move
		a.Move = &m
		if m.Speed != nil {
			v := *m.Speed
			m.Speed = &v
		}
	}
	a.Chain.Feint = action.FeintMargin{}
	if origin != nil && origin.Feint == nil {
		a.Chain.Feint = origin.Chain.Feint
	} else if origin != nil {
		id := origin.TargetID[0]
		sub := skilltest.Subject{Skill: enum.Vision}
		out := service.RollCalculator{}.Derive(s.rules, action.RollAttempts{}, service.RollInput{
			SkillName: sub.Name(), SkillValue: skillValueOn(s.charSheets[id], enum.Vision), Passive: true,
			Status: s.statusRoll(id, sub.StatusTest()),
		})
		if !out.AutoFailed && out.Short == 0 {
			a.Chain.Feint = action.FeintMargin{Target: id, Amount: origin.Speed.Result - out.Total}
		}
	}
	s.readSpeeds(&a, a.SystemBias, true)
	return &a
}

func (s *MatchSession) refreshSuccessor(actor uuid.UUID) {
	seq := s.feintSequences[actor]
	if seq == nil || seq.next == uuid.Nil {
		return
	}
	a := s.queuedAction(seq.next)
	if a == nil {
		return
	}
	v := s.feintEdges[actor]
	if p := s.feintPreview; p != nil && p.actor == actor {
		v = *p
	}
	margin := action.FeintMargin{Target: v.target, Amount: v.edge.Margin}
	if margin != a.Chain.Feint {
		a.Chain.Feint = margin
		s.deriveSpeeds(a, a.SystemBias)
		s.noteLedgerChanged(actor)
	}
}

// A janela sem sucessora só vence quando alguém efetivamente abre um
// turno. Uma escolha manual passa aqui com a mesma chave do agendador.
func (s *MatchSession) openFeintLink(a *action.Action, priority float64) {
	actor, id := a.GetActorID(), a.GetID()
	for owner, seq := range s.feintSequences {
		if seq.next == uuid.Nil && !seq.link.MarginOnly || owner == actor && seq.next != id {
			s.stopFeint(owner)
		}
	}
	if seq := s.feintSequences[actor]; seq != nil && a.HasRealMove() && !a.ChargesActionBar() {
		seq.link = service.FeintLink{MarginOnly: true}
		seq.acted, seq.next = true, uuid.Nil
		for _, q := range s.activeQueue.All() {
			if q.GetActorID() == actor && s.arrivals[q.GetID()] > s.arrivals[id] {
				seq.next = q.GetID()
				s.refreshSuccessor(actor)
				break
			}
		}
		return
	}
	if a.Feint == nil {
		s.stopFeint(actor)
		return
	}
	// A ação é copiada ao abrir. O marcador da finta deve apontar para
	// a velocidade viva do turno, inclusive em edições posteriores.
	a.Feint = &a.Speed.RollCheck
	if s.feintSequences == nil {
		s.feintSequences = make(map[uuid.UUID]*feintSequence)
	}
	binding := s.feintNext[id]
	if s.unboundFeint[actor] == binding {
		delete(s.unboundFeint, actor)
	}
	next := binding.next
	delete(s.feintNext, id)
	s.feintSequences[actor] = &feintSequence{origin: id, next: next, turnsAtEarn: s.activeRound.TurnCount(),
		link: service.FeintLink{Priority: priority, Speed: a.Speed.Result}}
}

func (s *MatchSession) reactDuringFeint(r *action.Action) {
	actor := r.GetActorID()
	if seq := s.feintSequences[actor]; seq != nil {
		if r.ChargesActionBar() {
			s.stopFeint(actor)
		} else {
			seq.acted = true
		}
	}
}

// Até liquidar, a reação continua respondendo ao golpe que encontrou a
// Guarda aberta. Uma mera abertura após vencer a janela não cria retrato.
func (s *MatchSession) keepFeintGuard(actor, attacker uuid.UUID) {
	if edge, ok := s.FeintAgainst(actor, attacker); ok && edge.Exposed {
		if s.feintGuards == nil {
			s.feintGuards = make(map[uuid.UUID]uuid.UUID)
		}
		s.feintGuards[actor] = attacker
	}
}

func (s *MatchSession) stopFeint(actor uuid.UUID) {
	seq := s.feintSequences[actor]
	if seq == nil {
		return
	}
	delete(s.feintSequences, actor)
	delete(s.feintEdges, actor)
	if a := s.queuedAction(seq.next); a != nil {
		a.Chain.Feint = action.FeintMargin{}
		s.deriveSpeeds(a, a.SystemBias)
	}
	s.noteLedgerChanged(actor)
}

func (s *MatchSession) closeFeintRound(in service.ScheduleInput, actor uuid.UUID, couldAct bool, turns int) {
	seq := s.feintSequences[actor]
	if seq == nil {
		return
	}
	if couldAct && !seq.acted && turns > seq.turnsAtEarn {
		s.stopFeint(actor)
		return
	}
	seq.acted, seq.turnsAtEarn = false, 0
	if seq.link.MarginOnly || seq.link.Carried {
		return
	}
	if next := s.queuedAction(seq.next); next != nil {
		key, _ := s.scheduler.Priority(in, next)
		seq.link = service.FeintLink{Carried: true, Priority: min(0, key)}
	} else {
		seq.link.Late = true
	}
}

func (s *MatchSession) endFeints() {
	s.battleEpoch++
	for actor := range s.feintSequences {
		s.stopFeint(actor)
	}
	clear(s.feintGuards)
	clear(s.feintNext)
	clear(s.unboundFeint)
	s.feintPreview = nil
	for _, a := range s.activeQueue.All() {
		if a.Feint != nil {
			s.dropFromQueue(a)
			s.battleFeints = append(s.battleFeints, a)
		}
	}
}

// TakeBattleFeints entrega à sala as fintas canceladas no fim da batalha.
func (s *MatchSession) TakeBattleFeints() []*action.Action {
	drops := s.battleFeints
	s.battleFeints = nil
	return drops
}

// OpenFeintSuccessor é a ação que o mestre precisa rever depois de editar
// a finta aberta ou a Visão. Mesmo com velocidade igual, a prioridade pode mudar.
func (s *MatchSession) OpenFeintSuccessor() uuid.UUID {
	if p := s.feintPreview; p != nil {
		if seq := s.feintSequences[p.actor]; seq != nil && s.IsQueued(seq.next) {
			return seq.next
		}
	}
	return uuid.Nil
}

// OpenFeintGuards entrega somente os pares em que ainda há Guarda
// particular. A prévia substitui o elo fechado mesmo na troca de alvo.
func (s *MatchSession) OpenFeintGuards() map[uuid.UUID]uuid.UUID {
	var out map[uuid.UUID]uuid.UUID
	for actor := range s.feintSequences {
		target := s.feintEdges[actor].target
		if p := s.feintPreview; p != nil && p.actor == actor {
			target = p.target
		}
		if edge, ok := s.FeintAgainst(actor, target); ok && edge.Exposed {
			if out == nil {
				out = make(map[uuid.UUID]uuid.UUID)
			}
			out[actor] = target
		}
	}
	return out
}
