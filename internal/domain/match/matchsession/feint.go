package matchsession

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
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
	s.barAccounts.beforeReveal = nil
	s.feintBars = nil
	clear(s.suspendedFeints)
	if p := s.feintPreview; p != nil {
		if s.feintEdges == nil {
			s.feintEdges = make(map[uuid.UUID]feintReading)
		}
		if seq := s.feintSequences[p.actor]; seq != nil {
			s.feintEdges[p.actor] = *p
			s.recordBarChange(waitChange{actor: p.actor, revealed: &barReading{
				speed: seq.link.Speed, margin: action.FeintMargin{Target: p.target, Amount: p.edge.Margin},
			}})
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
	s.recordBarChange(waitChange{actor: actor, arrival: id})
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
func (p *queueProjection) ProjectFeint(origin, next *action.Action) *action.Action {
	var margin action.FeintMargin
	if origin != nil && origin.Feint == nil {
		margin = origin.Chain.Feint
	} else if origin != nil {
		s := p.session
		id := origin.TargetID[0]
		sub := skilltest.Subject{Skill: enum.Vision}
		out := service.RollCalculator{}.Derive(s.rules, action.RollAttempts{}, service.RollInput{
			SkillName: sub.Name(), SkillValue: skillValueOn(s.charSheets[id], enum.Vision), Passive: true,
			Status: s.statusRoll(id, sub.StatusTest()),
		})
		if !out.AutoFailed && out.Short == 0 {
			margin = action.FeintMargin{Target: id, Amount: origin.Speed.Result - out.Total}
		}
	}
	return p.projectSpeed(next, margin)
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
	clear(s.suspendedFeints)
	actor, id := a.GetActorID(), a.GetID()
	var owed float64
	if seq := s.feintSequences[actor]; seq != nil && seq.next == id {
		owed = seq.link.OwedBy(a)
	}
	for owner, seq := range s.feintSequences {
		if seq.endsOnOpening(owner, a) {
			s.stopFeint(owner)
		}
	}
	if seq := s.feintSequences[actor]; seq != nil && a.HasRealMove() && !a.ChargesActionBar() {
		seq.link = service.FeintLink{MarginOnly: true}
		seq.acted, seq.next = true, s.nextAfterMove(a)
		s.refreshSuccessor(actor)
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
		link: service.FeintLink{Priority: priority, Speed: a.Speed.Result, Owed: owed}}
}

func (seq feintSequence) endsOnOpening(owner uuid.UUID, a *action.Action) bool {
	return seq.next == uuid.Nil && !seq.link.MarginOnly || owner == a.GetActorID() && seq.next != a.GetID()
}

func (s *MatchSession) nextAfterMove(a *action.Action) uuid.UUID {
	for _, q := range s.activeQueue.All() {
		if q.GetActorID() == a.GetActorID() && s.arrivals[q.GetID()] > s.arrivals[a.GetID()] {
			return q.GetID()
		}
	}
	return uuid.Nil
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
	if held := s.suspendedFeints[actor]; held != nil {
		if r.ChargesActionBar() {
			delete(s.suspendedFeints, actor)
		} else {
			held.seq.acted = true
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

// suspendedFeint é a sequência que um status interrompeu com o turno aberto. Ela só espera o
// desfazer desse status: a próxima abertura, o fechamento do turno, o fim da batalha ou uma
// reação que gasta a barra de ação a encerram de vez.
type suspendedFeint struct {
	seq      *feintSequence
	edge     feintReading
	blockers []uuid.UUID // os efeitos que impedem de agir e cujo desfazer devolve a vez
}

// suspendFeint interrompe a sequência de charID como stopFeint, guardando o que resumeFeint
// devolve. Quem chama já sabe que o status tira a sucessora ou impede de agir.
func (s *MatchSession) suspendFeint(charID uuid.UUID) {
	seq := s.feintSequences[charID]
	if seq == nil {
		return
	}
	held := &suspendedFeint{seq: seq, edge: s.feintEdges[charID], blockers: s.effectsBlockingAction(charID)}
	if s.suspendedFeints == nil {
		s.suspendedFeints = make(map[uuid.UUID]*suspendedFeint)
	}
	s.stopFeint(charID)
	// Mesmo sem sucessora para sair da fila, o status tira a vez.
	s.recordBarChange(waitChange{actor: charID, interrupted: true})
	s.suspendedFeints[charID] = held
}

// ResumeFeint devolve a sequência de quem ainda não tinha declarado a continuação, quando o
// mestre desfaz o efeito que o impedia de agir. Com a continuação declarada, quem devolve é a
// volta dela à fila (RestoreCancelledByStatus).
func (s *MatchSession) ResumeFeint(charID, effectID uuid.UUID) {
	held := s.suspendedFeints[charID]
	if held == nil || held.seq.next != uuid.Nil || !slices.Contains(held.blockers, effectID) {
		return
	}
	if now := s.effectsBlockingAction(charID); len(now) > 0 {
		// Outro status chegou depois e ainda o impede. Desfazer esse também devolve a vez.
		held.blockers = append(held.blockers, now...)
		return
	}
	s.resumeFeint(charID)
}

func (s *MatchSession) effectsBlockingAction(charID uuid.UUID) []uuid.UUID {
	var ids []uuid.UUID
	for _, e := range s.statusEffects[charID] {
		if statuseffect.Summarize([]statuseffect.Effect{e}).CannotAct {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

func (s *MatchSession) resumeFeint(charID uuid.UUID) {
	s.barAccounts.changes = slices.DeleteFunc(s.barAccounts.changes, func(c waitChange) bool {
		return c.interrupted && c.actor == charID
	})
	held := s.suspendedFeints[charID]
	delete(s.suspendedFeints, charID)
	s.feintSequences[charID] = held.seq
	if held.edge.actor != uuid.Nil {
		s.feintEdges[charID] = held.edge
	}
	// O mestre pode ter editado a finta durante a suspensão.
	if t := s.openTurn(); t != nil && t.ActionRef().GetID() == held.seq.origin {
		held.seq.link.Speed = t.ActionRef().Speed.Result
	}
	s.refreshSuccessor(charID)
	s.noteLedgerChanged(charID)
}

func (s *MatchSession) closeFeintRound(actor uuid.UUID, couldAct bool, turns int) {
	seq := s.feintSequences[actor]
	if seq == nil {
		return
	}
	if seq.expire(couldAct, turns) {
		s.stopFeint(actor)
	}
}

func (seq *feintSequence) expire(couldAct bool, turns int) bool {
	if couldAct && !seq.acted && turns > seq.turnsAtEarn {
		return true
	}
	seq.acted, seq.turnsAtEarn = false, 0
	if !seq.link.MarginOnly {
		seq.link.Late = true
	}
	return false
}

func (s *MatchSession) endFeints() {
	s.battleEpoch++
	for actor := range s.feintSequences {
		s.stopFeint(actor)
	}
	clear(s.suspendedFeints)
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
