package matchsession

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// StrikeReach consulta as peças e paredes vivas sob a mesma trava da sessão.
type StrikeReach func(from, to uuid.UUID, weapon *enum.WeaponName) bool

func (s *MatchSession) SetStrikeReach(reach StrikeReach) { s.strikeReach = reach }

// StrikeConfig descreve a intenção do dono, sem dados, condições ou outros alvos.
type StrikeConfig struct {
	Weapon       *enum.WeaponName
	HitSkill     string
	DamageSkill  string
	ChargePoints int
}

// PreparedStrike consulta a mesma pendente que o envio consumirá, para montar
// as escolhas de repelir e contra-atacar do dono ou do mestre.
func (s *MatchSession) PreparedStrike(actorID, parentID uuid.UUID) *StrikeConfig {
	t := s.openTurn()
	if t == nil || s.Surprised(parentID, actorID) || t.ActionRef().GetID() != parentID || !slices.Contains(t.ActionRef().TargetID, actorID) {
		return nil
	}
	for _, r := range t.GetReactions() {
		if r.GetActorID() != actorID || r.ReactToID != parentID || t.IsSeated(r.GetID()) {
			continue
		}
		b := s.strikes[r.GetID()]
		if b == nil {
			return nil
		}
		points := 0
		if b.charge != nil {
			points = b.charge.ChargePoints
		}
		return strikeConfig(b.attack, points)
	}
	pending := s.pendingForBars(actorID, []action.Bar{action.BarAction})
	if len(pending) == 0 || !queuedStrike(pending[0], t.ActionRef().GetActorID()) {
		return nil
	}
	a := pending[0]
	return strikeConfig(a.Attack, a.Chain.ChargePoints)
}

func strikeConfig(attack *action.Attack, points int) *StrikeConfig {
	config := &StrikeConfig{HitSkill: attack.Hit.SkillName, DamageSkill: enum.Force.String(), ChargePoints: points}
	if config.HitSkill == "" {
		config.HitSkill = enum.Accuracy.String()
	}
	if attack.Weapon != nil {
		weapon := *attack.Weapon
		config.Weapon = &weapon
	}
	return config
}

func queuedStrike(a *action.Action, attacker uuid.UUID) bool {
	return a.Attack != nil && a.Attack.Grab == "" && a.Feint == nil && slices.Contains(a.TargetID, attacker)
}

func matchesStrike(a *action.Action, attacker uuid.UUID, weapon *enum.WeaponName) bool {
	return queuedStrike(a, attacker) && (match.MadeWith{Weapon: a.Attack.Weapon}).Same(match.MadeWith{Weapon: weapon})
}

func isStrikeReaction(r *action.Action) bool {
	return r.ReactionKind == action.ReactRepel || r.ReactionKind == action.ReactCounterattack
}

func strikeWeapon(r *action.Action) *enum.WeaponName {
	if r.Repel != nil {
		return r.Repel.Weapon
	}
	if r.Attack != nil {
		return r.Attack.Weapon
	}
	return nil
}

// CounterattackAvailable é a consulta sem efeitos para a oferta. O envio
// confere o alcance de novo, para a arma efetivamente escolhida.
func (s *MatchSession) CounterattackAvailable(actorID, parentID uuid.UUID, reachable bool) bool {
	t := s.openTurn()
	if !reachable || t == nil || t.ActionRef().GetID() != parentID ||
		!s.offersCounterattack(t.ActionRef()) || !s.canCounter(t.ActionRef(), actorID) {
		return false
	}
	for _, r := range t.GetReactions() {
		if r.ReactToID == parentID && r.GetActorID() == actorID && !t.IsSeated(r.GetID()) {
			return false
		}
	}
	return true
}

// HasCounterattackOpeningFor distingue a queda pública da oportunidade
// particular. Uma Guarda mantida por uma falta menor não dá novo golpe.
func (s *MatchSession) HasCounterattackOpeningFor(parent *action.Action, actor uuid.UUID) bool {
	return s.offersCounterattack(parent) && !s.Surprised(parent.GetID(), actor) && s.counterOpening(parent, actor)
}

func (s *MatchSession) offersCounterattack(parent *action.Action) bool {
	if parent == nil {
		return false
	}
	if parent.Feint == nil {
		return true
	}
	seq := s.feintSequences[parent.GetActorID()]
	return seq != nil && seq.origin == parent.GetID()
}

// A interrupção retira a oferta, mas a leitura do confronto ainda é
// necessária às reedições e às defesas de golpes já pagos.
func (s *MatchSession) counterOpening(parent *action.Action, actor uuid.UUID) bool {
	if parent == nil || !slices.Contains(parent.TargetID, actor) {
		return false
	}
	if parent.Feint == nil {
		return s.HasCounterattackOpening(parent)
	}
	p := s.feintPreview
	return parent.Attack != nil && p != nil && p.actor == parent.GetActorID() && p.target == actor && p.edge.Margin <= -10
}

func (s *MatchSession) canCounter(parent *action.Action, actor uuid.UUID) bool {
	return !s.Surprised(parent.GetID(), actor) && parent.GetActorID() != actor && s.charSheets[actor] != nil && slices.Contains(parent.TargetID, actor) &&
		s.counterOpening(parent, actor) && s.strikeAllowed(actor, action.ReactCounterattack)
}

// A posição e a brecha podem ter mudado desde a última prévia.
func (s *MatchSession) canStrike(root *action.Action, actor uuid.UUID, weapon *enum.WeaponName) bool {
	return s.canCounter(root, actor) && s.strikeReach != nil && s.strikeReach(actor, root.GetActorID(), weapon)
}

// A abertura da resposta e o envio revalidam o mesmo golpe sem
// reconciliar ou lançar dados enquanto o pedido ainda pode ser recusado.
func (s *MatchSession) activeParent(t *turn.Turn, id uuid.UUID) bool {
	if id == t.ActionRef().GetID() {
		return true
	}
	parent := t.Counterattack(id)
	return parent != nil && s.canStrike(t.ActionRef(), parent.GetActorID(), parent.Attack.Weapon)
}

func (s *MatchSession) strikeAllowed(actor uuid.UUID, kind action.ReactionKind) bool {
	return statusBlock(s.StatusSummaryOf(actor), &action.Action{ReactionKind: kind}) == nil
}

func (s *MatchSession) canRepel(parent *action.Action, actor uuid.UUID) bool {
	return !parent.Chain.Skipped && (parent.Feint == nil || (parent.Attack != nil && !s.perceivedFeint[actor]))
}

func (s *MatchSession) validateStrike(parent, r *action.Action) error {
	if r.ReactionKind == action.ReactRepel {
		if parent.Chain.Skipped {
			return errtext.Sentence("O golpe caiu e não pode ser repelido.")
		}
		if !s.canRepel(parent, r.GetActorID()) {
			return errtext.Sentence("Não é possível repelir agora.")
		}
	}
	if err := validateStrikeShape(r); err != nil {
		return err
	}
	if r.ReactionKind == action.ReactCounterattack && (!s.offersCounterattack(parent) || !s.canStrike(parent, r.GetActorID(), r.Attack.Weapon)) {
		return errtext.Sentence("Não é possível contra-atacar agora.")
	}
	return validateStrikeTarget(parent, r)
}

// Só a forma e o alvo são fixos antes de acertar o relógio. Na execução,
// a brecha e o alcance continuam tendo precedência sobre o erro de alvo.
func validateStrikeShape(r *action.Action) error {
	switch r.ReactionKind {
	case action.ReactRepel:
		if r.Attack != nil {
			return errtext.Sentence("Só o contra-ataque leva um ataque.")
		}
	case action.ReactCounterattack:
		if r.Attack == nil || r.Attack.Charge != nil || r.Attack.Spread != "" ||
			r.Repel != nil || r.Move != nil || r.Interact != nil || r.Feint != nil ||
			r.Defense != nil || r.Dodge != nil || r.Trigger != nil {
			return errtext.Sentence("O contra-ataque exige só um ataque comum.")
		}
	}
	return nil
}

func validateStrikeTarget(parent, r *action.Action) error {
	if r.ReactionKind == action.ReactCounterattack && len(r.TargetID) > 0 &&
		(len(r.TargetID) != 1 || r.TargetID[0] != parent.GetActorID()) {
		return errtext.Sentence("Só é possível contra-atacar o autor da ação.")
	}
	return nil
}

// reactionStrike mantém os componentes alternativos do mesmo golpe até o
// fechamento. Só o componente em uso aparece na reação viva.
type reactionStrike struct {
	paidRepel bool
	attack    *action.Attack
	repel     *action.Repel
	charge    *skilltest.Check
	// freeAtOpening: nenhum status impedia o repelir quando o mestre abriu a reação.
	freeAtOpening bool
	// dodge é o reflexo da reação padrão em que o golpe caiu, com os dados e as edições dele.
	dodge *action.Dodge
	// defense é a Defesa padrão editada pelo mestre, guardada enquanto a resposta volta ao golpe.
	defense *action.RollCheck
}

func copyStrikeRoll(rc action.RollCheck) action.RollCheck {
	rc.Attempts.Primary = slices.Clone(rc.Attempts.Primary)
	rc.Attempts.Extra = slices.Clone(rc.Attempts.Extra)
	if rc.Context.Condition != nil {
		cond := *rc.Context.Condition
		rc.Context.Condition = &cond
	}
	return rc
}

// A saída da fila desfaz as edições e descarta a corrente. Antes dela,
// copie apenas o golpe e a Carga que o acompanhava contra este oponente.
func (s *MatchSession) prepareStrike(parent, r *action.Action, pending []*action.Action) {
	if !isStrikeReaction(r) {
		return
	}
	actor := parent.GetActorID()
	weapon := strikeWeapon(r)
	b := &reactionStrike{paidRepel: r.ReactionKind == action.ReactRepel, attack: r.Attack, repel: r.Repel}
	if b.attack == nil {
		b.attack = &action.Attack{Weapon: weapon}
	}
	if b.repel == nil {
		b.repel = &action.Repel{Weapon: weapon, RollCheck: action.RollCheck{SkillName: enum.Repel.String()}}
	}
	if len(pending) > 0 {
		q := pending[0]
		s.inheritStrikeSpeed(q, r)
		if matchesStrike(q, actor, weapon) {
			b.attack.Hit = copyStrikeRoll(q.Attack.Hit)
			b.attack.Damage = copyStrikeRoll(q.Attack.Damage)
			s.inheritConditionOverride(q, r, action.FieldHit)
			s.inheritConditionOverride(q, r, action.FieldDamage)
			b.charge = s.transferCharge(q.GetID(), r.GetID())
		}
	}
	if b.attack.Hit.SkillName == "" {
		b.attack.Hit.SkillName = enum.Accuracy.String()
	}
	if r.ReactionKind == action.ReactCounterattack {
		r.TargetID = []uuid.UUID{actor}
	} else {
		r.Repel = b.repel
	}
	if s.strikes == nil {
		s.strikes = make(map[uuid.UUID]*reactionStrike)
	}
	s.strikes[r.GetID()] = b
}

func (s *MatchSession) transferCharge(queuedID, reactionID uuid.UUID) *skilltest.Check {
	c := s.chains[queuedID]
	if c == nil {
		return nil
	}
	for _, ck := range c.Tests {
		if ck.ChargePoints > 0 {
			ck.Origin = skilltest.Origin{Kind: skilltest.OriginReaction, ActionID: reactionID}
			return ck
		}
	}
	return nil
}

// A corrente do atacante já foi lida. Mudanças de CD, alvo, status ou
// posição podem mudar a resposta. Nunca há nova cobrança nem nova ação.
func (s *MatchSession) reconcileStrikes(t *turn.Turn) {
	if len(s.strikes) == 0 {
		return
	}
	parent := t.ActionRef()
	for _, v := range t.GetReactions() {
		b := s.strikes[v.GetID()]
		if b == nil || v.ReactToID != parent.GetID() {
			continue
		}
		r := t.ReactionRef(v.GetID())
		actor := r.GetActorID()
		switch {
		case s.canStrike(parent, actor, b.attack.Weapon):
			r.StrikeSuspended = false
			if r.ReactionKind != action.ReactCounterattack {
				s.turnStrikeInto(r, b, action.ReactCounterattack)
				r.Attack, r.TargetID = b.attack, []uuid.UUID{parent.GetActorID()}
				s.rollStrikeDice(r)
			}
		case s.standingRepel(parent, r):
			// Nada caiu e nada se converteu. Um status que o recuse agora já
			// trocou a reação fechada pela padrão, e a aberta fica como está.
		case s.canRestoreRepel(parent, r, b):
			r.StrikeSuspended = false
			if r.ReactionKind != action.ReactRepel {
				s.turnStrikeInto(r, b, action.ReactRepel)
				r.Repel = b.repel
				s.rollStrikeDice(r)
			}
		case s.fallsToDefault(parent, actor):
			// A brecha acabou e nem o repelir cabe. O alvo volta à reação padrão, sem perder a
			// configuração nem o que já pagou.
			r.StrikeSuspended = false
			if isStrikeReaction(r) || !t.IsOpened(r.GetID()) {
				seat := seatedReactionUnder(statuseffect.Summarize(s.strikeEffects(parent, r)), actor, parent.GetID())
				s.turnStrikeInto(r, b, seat.ReactionKind)
				if seat.Dodge != nil {
					if b.dodge == nil {
						b.dodge = seat.Dodge
					}
					r.Dodge = b.dodge
				}
				if r.DefaultDefense == nil {
					r.DefaultDefense = b.defense
				}
				r.WithoutReflexDodge, r.WithoutDefaultDefense = seat.WithoutReflexDodge, seat.WithoutDefaultDefense
			}
		default:
			r.StrikeSuspended = true
		}
		if b.charge != nil {
			s.syncRush(t, r, b.charge)
		}
		if c := s.chains[v.GetID()]; c != nil && t.IsOpened(v.GetID()) && !r.StrikeSuspended && (c.HappenedAt == nil || v.StrikeSuspended) {
			s.resumeChain(r, c)
		}
	}
}

// fallsToDefault: o golpe do autor está de pé contra actor, ou a finta já não lhe dá brecha.
func (s *MatchSession) fallsToDefault(parent *action.Action, actor uuid.UUID) bool {
	return !parent.Chain.Skipped && slices.Contains(parent.TargetID, actor) &&
		(parent.Feint == nil || !s.counterOpening(parent, actor))
}

// turnStrikeInto troca o tipo do golpe pago e tira os componentes do anterior. A reação padrão
// não lê velocidade, então quem volta dela a relê, com os mesmos dados.
func (s *MatchSession) turnStrikeInto(r *action.Action, b *reactionStrike, kind action.ReactionKind) {
	fromDefault := !isStrikeReaction(r)
	// Com testes na corrente, a Defesa padrão também serve ao golpe que cai e fica onde está.
	if fromDefault && r.Chain.Tests == 0 {
		b.defense, r.DefaultDefense = r.DefaultDefense, nil
	}
	r.ReactionKind = kind
	r.Attack, r.Repel, r.Dodge, r.TargetID = nil, nil, nil, nil
	r.WithoutReflexDodge, r.WithoutDefaultDefense = false, false
	if fromDefault && isStrikeReaction(r) {
		s.deriveSpeeds(r, r.SystemBias)
	}
}

// dropIdleDefenses tira do turno fechado a reação padrão que o motor pôs diante de um
// contra-ataque que não aconteceu: ninguém a enviou e ela não respondeu a nada. Fica só a que o
// mestre abriu com testes, porque eles foram rolados à vista da mesa.
func (s *MatchSession) dropIdleDefenses(t *turn.Turn) {
	for _, r := range t.GetReactions() {
		if !r.StrikeSuspended || !t.IsSeated(r.GetID()) {
			continue
		}
		if c := s.chains[r.GetID()]; c != nil && c.HappenedAt != nil && len(c.Tests) > 0 {
			continue
		}
		t.Unseat(r.GetID())
		s.dropEdits(r.GetID())
		s.noteAnchorMove(t.GetID(), r.GetID(), r.ReactToID)
	}
}

// A Carga entra por último, depois dos testes da reação. Ao voltar a repelir,
// sai dos passos sem perder o dado ou o ajuste que o mestre já fez.
func (s *MatchSession) syncRush(t *turn.Turn, r *action.Action, ck *skilltest.Check) {
	id := r.GetID()
	c := s.chains[id]
	active := r.ReactionKind == action.ReactCounterattack && !r.StrikeSuspended
	present := c != nil && c.Test(ck.ID) != nil
	if active == present {
		return
	}
	if c == nil {
		c = &skilltest.Chain{ActionID: id, ActorID: r.GetActorID(), Origin: skilltest.OriginReaction, Steps: defaultChainSteps(r)}
		s.storeChain(c)
	}
	if active {
		c.Tests = append(c.Tests, ck)
		c.Steps = slices.Insert(c.Steps, len(c.Steps)-1, skilltest.Step{Kind: skilltest.StepTest, TestID: ck.ID})
	} else {
		c.Tests = slices.DeleteFunc(c.Tests, func(test *skilltest.Check) bool { return test.ID == ck.ID })
		c.Steps = slices.DeleteFunc(c.Steps, func(st skilltest.Step) bool { return st.TestID == ck.ID })
	}
	r.Chain.Tests = len(c.Tests)
	if !t.IsOpened(id) || c.HappenedAt != nil {
		s.addChainHappening(ChainHappening{Chains: []uuid.UUID{id}})
	}
}

// HasReactionStrikes evita recalcular o turno a cada mudança do tabuleiro
// quando nenhum golpe de reação depende das posições.
func (s *MatchSession) HasReactionStrikes() bool { return len(s.strikes) > 0 }

// standingRepel é o repelir comum: o golpe do atacante está de pé e nenhuma
// brecha o alcança. Só a queda, a brecha ou a troca de alvo o levam à conversão.
func (s *MatchSession) standingRepel(parent, r *action.Action) bool {
	actor := r.GetActorID()
	return r.ReactionKind == action.ReactRepel && !r.StrikeSuspended && !parent.Chain.Skipped &&
		slices.Contains(parent.TargetID, actor) && (parent.Feint == nil || !s.counterOpening(parent, actor))
}

// Na finta, só um repelir enviado enquanto o alvo estava enganado
// conserva a resolução. Um contra-ataque direto não inventa um repelir.
// Se a brecha persiste, falta de alcance ou impedimento suspende o golpe.
// O repelir já aberto fica como está sob um status posterior à abertura, e
// volta quando o golpe torna a ficar de pé.
func (s *MatchSession) canRestoreRepel(parent, r *action.Action, b *reactionStrike) bool {
	actor := r.GetActorID()
	if parent.Chain.Skipped || !slices.Contains(parent.TargetID, actor) {
		return false
	}
	if parent.Feint != nil && (!b.paidRepel || s.counterOpening(parent, actor)) {
		return false
	}
	return b.paidRepel && b.freeAtOpening || s.statusAllowsRepel(parent, r)
}

// noteStrikeOpening guarda se os status deixavam repelir no instante em que o mestre abre r.
func (s *MatchSession) noteStrikeOpening(parent, r *action.Action) {
	if b := s.strikes[r.GetID()]; b != nil && r.ReactToID == parent.GetID() {
		b.freeAtOpening = s.statusAllowsRepel(parent, r)
	}
}

func (s *MatchSession) statusAllowsRepel(parent, r *action.Action) bool {
	return statusBlock(statuseffect.Summarize(s.strikeEffects(parent, r)), &action.Action{ReactionKind: action.ReactRepel}) == nil
}

// strikeEffects são os status que pesam sobre a resposta de r quando o golpe pago deixa de valer.
func (s *MatchSession) strikeEffects(parent, r *action.Action) []statuseffect.Effect {
	actor := r.GetActorID()
	// Ao voltar a repelir, a Guarda pública da Carga sai. Só depois
	// incorporamos a particular, que pode continuar limitando este golpe.
	effects := s.statusEffects[actor]
	if c := s.chains[r.GetID()]; c != nil && c.GuardEffectID != nil {
		effects = slices.DeleteFunc(slices.Clone(effects), func(e statuseffect.Effect) bool { return e.ID == *c.GuardEffectID })
	}
	return s.withFeintGuard(effects, actor, parent.GetActorID())
}

// ReadWithdrawnCharge permite avisar quem já via o teste que saiu,
// mesmo se esse era o último teste que a pessoa podia ler.
func (s *MatchSession) ReadWithdrawnCharge(actionID, playerID uuid.UUID) bool {
	b := s.strikes[actionID]
	c := s.chains[actionID]
	return b != nil && b.charge != nil && c != nil && c.Test(b.charge.ID) == nil &&
		slices.ContainsFunc(b.charge.Viewers, func(v skilltest.Viewer) bool { return v.PlayerID == playerID })
}

// A prévia já considera a Defesa de quem caiu, mesmo sem abrir o golpe.
// Ao perder a brecha guardamos a resposta inteira para uma eventual volta.
func (s *MatchSession) syncCounterDefenses(t *turn.Turn) {
	root := t.ActionRef()
	actor := root.GetActorID()
	for _, r := range t.GetReactions() {
		if r.ReactToID != root.GetID() || t.Counterattack(r.GetID()) == nil || t.ReactionForParent(actor, r.GetID()) != nil {
			continue
		}
		t.Seat(s.seatedReactionFor(actor, r.GetID()))
	}
	for _, v := range t.GetReactions() {
		if v.ReactToID == root.GetID() {
			continue
		}
		r := t.ReactionRef(v.GetID())
		r.StrikeSuspended = t.Counterattack(r.ReactToID) == nil
		if !r.StrikeSuspended && !t.IsOpened(r.GetID()) {
			// A Guarda pode ter saído enquanto o golpe estava suspenso.
			s.applyStatusPassives(r)
		}
		if !r.StrikeSuspended && v.StrikeSuspended {
			// A edição durante a suspensão pode ter relido a velocidade
			// sem a Guarda. Reaplique a desvantagem com os dados guardados.
			if r.ReactionKind.Displaces() {
				s.deriveSpeeds(r, r.SystemBias)
			}
			if c := s.chains[r.GetID()]; c != nil && t.IsOpened(r.GetID()) {
				s.resumeChain(r, c)
				continue
			}
		}
		s.addChainHappening(s.walkChainOn(r.GetID(), r))
	}
}

// ReactionChoices consulta o par ficha e golpe. A reação sentada ainda
// pode ser substituída. Uma reação enviada já gastou a escolha desse par.
func (s *MatchSession) ReactionChoices(actorID, parentID uuid.UUID, reachable bool) []action.ReactionKind {
	kinds := []action.ReactionKind{}
	t := s.openTurn()
	if t == nil || t.SeatedForParent(actorID, parentID) == nil {
		return kinds
	}
	parent := t.ActionRef()
	root := parent.GetID() == parentID
	if !root {
		if !t.IsOpened(parentID) || actorID != parent.GetActorID() || !s.activeParent(t, parentID) {
			return kinds
		}
		parent = t.Counterattack(parentID)
	}
	if !slices.Contains(parent.TargetID, actorID) {
		return kinds
	}
	displaced := slices.ContainsFunc(t.GetReactions(), func(r action.Action) bool { return r.GetActorID() == actorID && r.ReactionKind.Displaces() })
	sum := s.reactionSummary(actorID, parentID)
	if s.Surprised(parentID, actorID) {
		if s.surprises[surpriseKey{parentID, actorID}] == surpriseFailed && statusBlock(sum, &action.Action{ReactionKind: action.ReactDefault}) == nil {
			kinds = append(kinds, action.ReactDefault)
		}
		return kinds
	}
	for _, kind := range []action.ReactionKind{
		action.ReactNothing, action.ReactDefault, action.ReactDodge, action.ReactClosedDodge,
		action.ReactEscape, action.ReactEscapeGuard, action.ReactClosedEscape, action.ReactRepel,
	} {
		if (kind.Displaces() && displaced) || (kind == action.ReactRepel && (!root || !s.canRepel(parent, actorID))) {
			continue
		}
		if statusBlock(sum, &action.Action{ReactionKind: kind}) == nil {
			kinds = append(kinds, kind)
		}
	}
	if root && s.CounterattackAvailable(actorID, parentID, reachable) {
		kinds = append(kinds, action.ReactCounterattack)
	}
	return kinds
}
