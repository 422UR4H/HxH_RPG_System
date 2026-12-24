package matchsession

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A corrente de testes de uma ação ou reação (spec 2026-12-06 §5, fase 2): chega com a ação, os
// dados caem uma vez no envio, a sessão a anda a cada mudança (skilltest.Chain.Walk, puro) e ela
// sai quando a ação sai sem fechamento (dropEdits). Tudo aqui roda sob o r.mu de quem chama.

// ChainHappening é o que a corrente fez quando aconteceu, ou depois, por uma edição do mestre:
// as escritas de status da Guarda aberta, as correntes que a sala deve anunciar (e dar aos
// leitores) e os testes contra a finta que passaram agora. Cada comando do mestre o devolve; a
// sala é quem grava e difunde. Vazio quando nada disso mudou.
type ChainHappening struct {
	Writes []statuseffect.Write
	Chains []uuid.UUID
	Feints []uuid.UUID
	// AgainstWrites são as escritas dos testes contra um status (E12), uma vez, quando a
	// corrente aconteceu: o tratar (edited com a intensidade nova, ou removed quando zerou), o
	// Preso que saiu (removed) e o Morto que o último desconto causou (applied). O
	// Event leva o ActionID da ação ou reação dona do teste; a sala carimba o resto. Ficam fora
	// de Writes porque são de qualquer personagem, não da Guarda do ator.
	AgainstWrites []statuseffect.Write
	// AgainstHP é a Vida que o último desconto de um tratar tirou (applyDamage); um por teste.
	AgainstHP []DamagedCharacter
	// DeathDrops são as ações da fila (e as reações não abertas do turno, refeitas) que o Morto
	// do último desconto tirou — o mesmo caminho de toda morte (DropRefusedByStatusWithReactions,
	// death.go); a sala as grava como canceladas pelo mestre e as anuncia como no fechamento.
	DeathDrops []StatusDrop
	// DeathSwaps são as reações não abertas do morto que o Morto trocou pela sentada no turno
	// aberto (o segundo retorno de DropRefusedByStatusWithReactions): a sala as registra como as
	// trocas de toda mudança de status (noteReactionSwap, pelo Morto) e refaz a resolução.
	DeathSwaps []DeathSwap
}

// DeathSwap são as reações trocadas pela morte de um personagem (EffectID = o Morto).
type DeathSwap struct {
	CharacterID, EffectID uuid.UUID
	Reactions             []ReactionDrop
}

// Empty diz se nada aconteceu.
func (h ChainHappening) Empty() bool {
	return len(h.Writes) == 0 && len(h.Chains) == 0 && len(h.Feints) == 0 && len(h.AgainstWrites) == 0 &&
		len(h.AgainstHP) == 0 && len(h.DeathDrops) == 0 && len(h.DeathSwaps) == 0
}

// add junta o que outra passagem da corrente fez a este.
func (h *ChainHappening) add(o ChainHappening) {
	h.Writes = append(h.Writes, o.Writes...)
	h.Chains = append(h.Chains, o.Chains...)
	h.Feints = append(h.Feints, o.Feints...)
	h.AgainstWrites = append(h.AgainstWrites, o.AgainstWrites...)
	h.AgainstHP = append(h.AgainstHP, o.AgainstHP...)
	h.DeathDrops = append(h.DeathDrops, o.DeathDrops...)
	h.DeathSwaps = append(h.DeathSwaps, o.DeathSwaps...)
}

// maxChainTests limita os testes declarados ou inseridos pelo mestre, sem as rolagens automáticas.
const maxChainTests = 10

// ChainSpec é a corrente como o jogador a manda (o mapper da sala a monta).
type ChainSpec struct {
	ChargePoints []*int
	Steps        []ChainStepSpec     // vazio = ordem padrão (T5)
	Tests        []skilltest.Subject // reação: os testes, na ordem; ação: os sujeitos referidos por Steps
	// Against é paralelo a Tests: o efeito de status contra o qual cada teste é (E12);
	// uuid.Nil (ou o índice ausente) = contra nenhum.
	Against []uuid.UUID
	// CanSee é o corte da sala: o remetente vê este efeito agora (lista e visão, como no
	// status_effects_updated). nil = vê todos (o mestre).
	CanSee func(effectID uuid.UUID) bool
}

// ChainStepSpec é um passo pedido; Test é o índice em ChainSpec.Tests (só em StepTest).
type ChainStepSpec struct {
	Kind skilltest.StepKind
	Test int
}

func chainInvalid(msg string) error { return errtext.Wrap(ErrChainInvalid, msg) }

// chainPlan é a corrente validada, ainda sem dados nem ids: ordem dos passos como índices.
type chainPlan struct {
	chargeIndex, chargePoints int
	subjects                  []skilltest.Subject
	against                   []uuid.UUID // paralelo a subjects; Nil = contra nenhum
	steps                     []ChainStepSpec
	reaction                  bool
}

func (p *chainPlan) testCount() int {
	if p == nil {
		return 0
	}
	return len(p.subjects)
}

// planChain valida a corrente contra a ação ou reação, sem mudar nem rolar nada. nil, nil = sem
// corrente (spec nil, ou nenhum teste).
func (s *MatchSession) planChain(a *action.Action, spec *ChainSpec, inherited int) (*chainPlan, error) {
	if inherited > maxChainTests || (spec != nil && len(spec.Tests)+inherited > maxChainTests) {
		return nil, chainInvalid("Uma corrente aceita até 10 testes.")
	}
	if spec == nil {
		return nil, nil
	}
	for _, sub := range spec.Tests {
		if err := validSkillTestSubject(sub); err != nil {
			return nil, err
		}
	}
	if len(spec.Against) > len(spec.Tests) {
		return nil, chainInvalid("A ordem da corrente não bate com a ação.")
	}
	against := make([]uuid.UUID, len(spec.Tests))
	escape := false
	for i, id := range spec.Against {
		if id == uuid.Nil {
			continue
		}
		effect, err := s.againstEffect(id, a.GetActorID(), a.ReactToID != uuid.Nil, spec.CanSee)
		if err != nil {
			return nil, err
		}
		if held(effect) {
			if escape {
				return nil, chainInvalid(escapeCost)
			}
			escape = true
		}
		against[i] = id
	}
	reaction := a.ReactToID != uuid.Nil
	plan := &chainPlan{subjects: slices.Clone(spec.Tests), against: against, reaction: reaction}
	if err := s.planCharge(a, plan, spec.ChargePoints); err != nil {
		return nil, err
	}
	if reaction {
		if len(spec.Steps) > 0 {
			return nil, chainInvalid("A reação não tem ordem: os testes vêm antes dela.")
		}
		for i := range spec.Tests {
			plan.steps = append(plan.steps, ChainStepSpec{Kind: skilltest.StepTest, Test: i})
		}
		plan.steps = append(plan.steps, ChainStepSpec{Kind: skilltest.StepReaction})
		if len(plan.subjects) == 0 {
			return nil, nil
		}
		return plan, nil
	}
	if len(spec.Steps) == 0 {
		if a.Move != nil {
			plan.steps = append(plan.steps, ChainStepSpec{Kind: skilltest.StepMove})
		}
		for i := range spec.Tests {
			plan.steps = append(plan.steps, ChainStepSpec{Kind: skilltest.StepTest, Test: i})
		}
		if a.Attack != nil {
			plan.steps = append(plan.steps, ChainStepSpec{Kind: skilltest.StepAttack})
		}
		if a.Interact != nil {
			plan.steps = append(plan.steps, ChainStepSpec{Kind: skilltest.StepInteract})
		}
	} else {
		// Cada componente da ação uma vez, cada teste uma vez, nada a mais.
		usedKind := map[skilltest.StepKind]bool{}
		usedTest := make([]bool, len(spec.Tests))
		for _, st := range spec.Steps {
			switch st.Kind {
			case skilltest.StepMove, skilltest.StepAttack, skilltest.StepInteract:
				has := (st.Kind == skilltest.StepMove && a.Move != nil) ||
					(st.Kind == skilltest.StepAttack && a.Attack != nil) ||
					(st.Kind == skilltest.StepInteract && a.Interact != nil)
				if !has || usedKind[st.Kind] {
					return nil, chainInvalid("A ordem da corrente não bate com a ação.")
				}
				usedKind[st.Kind] = true
			case skilltest.StepTest:
				if st.Test < 0 || st.Test >= len(usedTest) || usedTest[st.Test] {
					return nil, chainInvalid("A ordem da corrente não bate com a ação.")
				}
				usedTest[st.Test] = true
			default:
				return nil, chainInvalid("A ordem da corrente não bate com a ação.")
			}
			plan.steps = append(plan.steps, st)
		}
		if (a.Move != nil && !usedKind[skilltest.StepMove]) ||
			(a.Attack != nil && !usedKind[skilltest.StepAttack]) ||
			(a.Interact != nil && !usedKind[skilltest.StepInteract]) ||
			slices.Contains(usedTest, false) {
			return nil, chainInvalid("A ordem da corrente não bate com a ação.")
		}
	}
	if err := plan.validateChargeOrder(); err != nil {
		return nil, err
	}
	if len(plan.subjects) == 0 {
		return nil, nil
	}
	return plan, nil
}

// buildChain cria os testes da corrente e rola os dados deles, uma vez, na ordem em que foram
// enviados. Sem plano devolve nil. O jogador não escolhe a face: o Tato vai sempre no toque
// (§9.2); só o mestre a troca.
func (s *MatchSession) buildChain(a *action.Action, plan *chainPlan) *skilltest.Chain {
	if plan == nil {
		return nil
	}
	origin := skilltest.OriginAction
	if plan.reaction {
		origin = skilltest.OriginReaction
	}
	producer := skilltest.ProducerPlayer
	if s.isNPCCharacter(a.GetActorID()) {
		producer = skilltest.ProducerSystem
	}

	c := &skilltest.Chain{ActionID: a.GetID(), ActorID: a.GetActorID(), Origin: origin}
	ids := make([]uuid.UUID, len(plan.subjects))
	for i, sub := range plan.subjects {
		sub.Face = ""
		ids[i] = uuid.New()
		c.Tests = append(c.Tests, &skilltest.Check{
			ID: ids[i], CharacterID: a.GetActorID(),
			Origin:       skilltest.Origin{Kind: origin, ActionID: a.GetID()},
			Subject:      sub,
			NoDifficulty: true,
			Display:      skilltest.DisplayAfterRoll,
			Public:       skilltest.PublicByDefault(sub, nil),
			Producer:     producer,
			State:        skilltest.StateAwaiting,
		})
		points := 0
		if i == plan.chargeIndex {
			points = plan.chargePoints
		}
		s.prepareChainCheck(c.Tests[i], points)
		if plan.against[i] != uuid.Nil {
			s.aimCheckAt(c.Tests[i], plan.against[i])
		}
	}
	for _, st := range plan.steps {
		step := skilltest.Step{Kind: st.Kind}
		if st.Kind == skilltest.StepTest {
			step.TestID = ids[st.Test]
		}
		c.Steps = append(c.Steps, step)
	}
	c.Declare()
	return c
}

// carrySeatedChain leva os testes da corrente da reação sentada (os que o mestre acrescentou)
// para a corrente c da reação que o alvo declarou (nil = ele não mandou testes; ela nasce com o
// passo da reação). É uma mudança de dono, nunca uma cópia: os mesmos testes, com os dados que
// já caíram, agora com a origem na reação nova, entram depois dos testes do jogador e antes do
// passo da reação. A declaração do dono (c.Declared) não muda. Se a corrente da sentada já tinha
// acontecido, a nova a herda (o instante, a Guarda e a marca de quebra), como a reação declarada
// herda a abertura da sentada (Turn.ReplaceSeated), e a sala é avisada para dar os leitores.
func (s *MatchSession) carrySeatedChain(seatedID uuid.UUID, r *action.Action, c *skilltest.Chain) *skilltest.Chain {
	sc := s.chains[seatedID]
	if sc == nil || len(sc.Tests) == 0 {
		return c
	}
	if c == nil {
		c = &skilltest.Chain{
			ActionID: r.GetID(), ActorID: r.GetActorID(), Origin: skilltest.OriginReaction,
			Steps: []skilltest.Step{{Kind: skilltest.StepReaction}},
		}
	}
	var steps []skilltest.Step
	for _, st := range sc.Steps {
		if st.Kind == skilltest.StepTest && sc.Test(st.TestID) != nil {
			steps = append(steps, st)
		}
	}
	at := slices.IndexFunc(c.Steps, func(st skilltest.Step) bool { return st.Kind == skilltest.StepReaction })
	if at < 0 {
		at = len(c.Steps)
	}
	c.Steps = slices.Insert(c.Steps, at, steps...)
	for _, t := range sc.Tests {
		t.Origin.ActionID = r.GetID()
		c.Tests = append(c.Tests, t)
	}
	sc.Tests = nil
	if sc.HappenedAt != nil && c.HappenedAt == nil {
		c.HappenedAt = sc.HappenedAt
		c.GuardEffectID, sc.GuardEffectID = sc.GuardEffectID, nil
		c.OwnEffects = sc.OwnEffects
		c.WasBroken = sc.WasBroken
		c.MoveSkippedAtHappen = sc.MoveSkippedAtHappen
		s.addChainHappening(ChainHappening{Chains: []uuid.UUID{r.GetID()}})
	}
	return c
}

// storeChain guarda a corrente viva, na ordem de chegada. nil não faz nada.
func (s *MatchSession) storeChain(c *skilltest.Chain) { s.storeChainAt(c, len(s.chainOrder)) }

// chainIndex é o lugar da corrente da ação na ordem de chegada; -1 sem corrente.
func (s *MatchSession) chainIndex(id uuid.UUID) int { return slices.Index(s.chainOrder, id) }

// storeChainAt guarda a corrente na posição idx da ordem de chegada (devolvida ao lugar de antes
// pelo desfazer de status).
func (s *MatchSession) storeChainAt(c *skilltest.Chain, idx int) {
	if c == nil {
		return
	}
	if s.chains == nil {
		s.chains = map[uuid.UUID]*skilltest.Chain{}
	}
	if _, exists := s.chains[c.ActionID]; !exists {
		s.chainOrder = slices.Insert(s.chainOrder, min(max(idx, 0), len(s.chainOrder)), c.ActionID)
	}
	s.chains[c.ActionID] = c
}

// dropChain esquece a corrente de uma ação que saiu sem fechamento (via dropEdits).
func (s *MatchSession) dropChain(id uuid.UUID) {
	if _, ok := s.chains[id]; !ok {
		return
	}
	delete(s.chains, id)
	s.chainOrder = slices.DeleteFunc(s.chainOrder, func(x uuid.UUID) bool { return x == id })
}

// Enquanto a ação ou reação espera a abertura, o dono ainda recebe o que declarou,
// mesmo se o mestre já tirou todos os testes. Essa declaração não entra no cálculo.
func declarationOnly(c *skilltest.Chain) bool {
	return c != nil && c.Declared != nil && c.HappenedAt == nil && len(c.Tests) == 0
}

// Chain devolve a corrente da ação ou reação, inclusive quando só resta a declaração do dono.
// O ponteiro é o da sessão.
func (s *MatchSession) Chain(actionID uuid.UUID) *skilltest.Chain { return s.chains[actionID] }

// LiveChain omite a corrente que só preserva a declaração original do dono.
func (s *MatchSession) LiveChain(id uuid.UUID) *skilltest.Chain {
	c := s.chains[id]
	if declarationOnly(c) {
		return nil
	}
	return c
}

// Chains devolve as correntes vivas (fila e turno aberto, mais as do turno fechado até a sala
// gravá-las: ForgetClosedChains), em ordem de chegada. Omite as que só guardam a declaração.
func (s *MatchSession) Chains() []*skilltest.Chain {
	out := make([]*skilltest.Chain, 0, len(s.chainOrder))
	for _, id := range s.chainOrder {
		if c := s.LiveChain(id); c != nil {
			out = append(out, c)
		}
	}
	return out
}

// ForgetClosedChains apaga as correntes de um turno fechado (a ação e as reações dele), depois
// de a sala montar a gravação. O fechamento em si não apaga: a sala as lê para gravar.
// Usa o próprio turno porque o round ativo já pode ser o seguinte.
func (s *MatchSession) ForgetClosedChains(t *turn.Turn) {
	s.dropChain(t.ActionRef().GetID())
	for _, r := range t.GetReactions() {
		s.dropChain(r.GetID())
	}
}

// liveAction acha uma ação na fila ou no turno aberto. A resolução final
// recebe o turno diretamente, mesmo quando ele já tem hora de fechamento.
func (s *MatchSession) liveAction(id uuid.UUID) *action.Action {
	if a := s.queuedAction(id); a != nil {
		return a
	}
	t := s.openTurn()
	if t == nil {
		return nil
	}
	if a := t.ActionRef(); a.GetID() == id {
		return a
	}
	return t.ReactionRef(id)
}

// walkChain anda a corrente da ação e deixa o que ela fez (a Guarda aberta posta ou tirada, a
// finta que passou) para a sala recolher (TakeChainHappening). Os comandos que devolvem
// ChainHappening usam walkChainByID.
func (s *MatchSession) walkChain(actionID uuid.UUID) {
	s.addChainHappening(s.walkChainByID(actionID))
}

// walkChainByID anda a corrente da ação (viva, ou só a Guarda dela se a ação já saiu) e devolve o
// que ela fez. Nada aqui rola dado: o Walk só deriva (um viés que cresceu tira só os que faltam).
func (s *MatchSession) walkChainByID(actionID uuid.UUID) ChainHappening {
	if a := s.liveAction(actionID); a != nil {
		return s.walkChainOn(actionID, a)
	}
	if c := s.chains[actionID]; c != nil {
		return ChainHappening{Writes: s.syncChainGuard(c, s.now().Truncate(time.Microsecond))}
	}
	return ChainHappening{}
}

// walkChainOn anda a corrente e escreve o resultado no ChainEffect da ação. Depois de a corrente
// acontecer acompanha também a CD dos testes contra a finta e a Guarda aberta.
func (s *MatchSession) walkChainOn(id uuid.UUID, a *action.Action) ChainHappening {
	c := s.chains[id]
	if c == nil {
		return ChainHappening{}
	}
	now := s.now().Truncate(time.Microsecond)
	// Escreve nos testes e na ação: só chamado sob a trava de escrita da sala.
	res := c.Walk(func(t *skilltest.Check, bonus int) service.RollOutcome {
		contest := !a.StrikeSuspended && c.HappenedAt != nil && t.Hold != nil && !t.AgainstSettled && t.NoDifficulty
		if contest {
			s.opposeEscape(t)
		}
		if t.Hold != nil && t.Hold.Unavailable {
			return service.RollOutcome{}
		}
		var out service.RollOutcome
		effects := s.effectsBefore(c, t.CharacterID)
		status := service.StatusRollOf(effects, t.Subject.StatusTest())
		if t.ChargePoints > 0 {
			out = s.deriveCharge(t, bonus, status)
		} else {
			out = s.deriveSkillTestReading(t, false, bonus, status)
		}
		if contest {
			s.recordEscape(t, out)
		}
		t.AutoFailKinds = nil
		if out.AutoFailed {
			t.AutoFailKinds = statuseffect.RollEffectOf(effects, t.Subject.StatusTest()).AutoFailKinds
		}
		return out
	}, now)
	a.Chain = action.ChainEffect{
		Tests: a.Chain.Tests, Bonus: res.FinalBonus, Skipped: res.FinalSkipped,
		MoveSkipped: res.MoveSkipped, InteractSkipped: res.InteractSkipped,
		PreviewOpenGuard: c.Origin == skilltest.OriginReaction && c.HappenedAt == nil && res.FinalSkipped && c.BodyBreak(),
	}
	syncStrikeSpeed(a, c)
	h := ChainHappening{Feints: s.refreshFeintChecks(c, a)}
	// Enquanto o golpe está suspenso, uma causa anterior pode sair (por
	// exemplo a Carga retirada), mas uma nova só vale quando ele voltar.
	if !a.StrikeSuspended || c.WasBroken {
		h.Writes = s.syncChainGuard(c, now)
	}
	return h
}

// effectsBefore são os status do personagem sem os que a própria corrente causou. Uma
// consequência não volta para mudar o teste que a causou; o que o mestre ou outra ação puser
// continua entrando.
func (s *MatchSession) effectsBefore(c *skilltest.Chain, charID uuid.UUID) []statuseffect.Effect {
	es := s.statusEffects[charID]
	own := func(e statuseffect.Effect) bool { return slices.Contains(c.OwnEffects, e.ID) }
	if !slices.ContainsFunc(es, own) {
		return es
	}
	return slices.DeleteFunc(slices.Clone(es), own)
}

// walkTurnChains anda as correntes da ação e das reações do turno, antes de resolvê-lo
// (ResolveTurn, sob a trava de escrita; nunca a leitura).
func (s *MatchSession) walkTurnChains(t *turn.Turn) {
	if len(s.chains) == 0 && len(s.strikes) == 0 {
		return
	}
	act := t.ActionRef()
	s.addChainHappening(s.walkChainOn(act.GetID(), act))
	s.reconcileStrikes(t)
	for _, r := range t.GetReactions() {
		if r.ReactToID == act.GetID() {
			s.addChainHappening(s.walkChainOn(r.GetID(), t.ReactionRef(r.GetID())))
		}
	}
	s.syncCounterDefenses(t)
}
