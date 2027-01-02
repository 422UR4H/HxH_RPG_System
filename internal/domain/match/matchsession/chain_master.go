package matchsession

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// O que o mestre faz com a corrente de testes (spec fase 2, §5.5): editar e remover a qualquer
// momento, acrescentar e reordenar só no turno aberto. Toda mudança valida tudo antes de mudar ou
// rolar qualquer coisa e anda a corrente depois (walkChain). Tudo roda sob o r.mu de quem chama.

// BreaksMark é a marca "derruba" do mestre num teste da corrente.
type BreaksMark string

const (
	BreaksAuto BreaksMark = "auto" // a regra: faltar 10 ou mais derruba
	BreaksYes  BreaksMark = "yes"
	BreaksNo   BreaksMark = "no"
)

// ChainTestEdit é o que o mestre muda num teste da corrente; campo nil = não dito.
type ChainTestEdit struct {
	ChargePoints   *int
	Subject        *skilltest.Subject
	Difficulty     *skilltest.Difficulty // Value ou Dice (os dados da CD rolam uma vez, agora)
	Bias, Modifier *int
	Display        *skilltest.DisplayMode // afterRoll | hidden | secret (explicit é recusado)
	Public         *bool
	Breaks         *BreaksMark
	// Against é o efeito de status contra o qual o teste é (E12); só o AddChainTest o lê
	// (uuid.Nil = contra nenhum). A edição não muda o against: tira-se o teste e acrescenta-se
	// outro.
	Against uuid.UUID
}

const feintCheckRefusal = "No teste contra a finta, só a perícia, o viés e o modificador mudam."

// findChainTest acha um teste da corrente (ou o do alvo contra a finta) pelo id.
func (s *MatchSession) findChainTest(id uuid.UUID) (c *skilltest.Chain, ck *skilltest.Check, feint bool) {
	for _, c := range s.chains {
		if ck := c.Test(id); ck != nil {
			return c, ck, false
		}
		for _, f := range c.FeintChecks {
			if f.ID == id {
				return c, f, true
			}
		}
	}
	return nil, nil, false
}

// validChainTestEdit confere a edição inteira, sem mudar nada. feint: o teste contra a finta só
// aceita assunto, viés e modificador (a CD é a finta).
func validChainTestEdit(e ChainTestEdit, feint bool) error {
	if feint && (e.Difficulty != nil || e.Display != nil || e.Public != nil || e.Breaks != nil) {
		return skillTestInvalid(feintCheckRefusal)
	}
	if e.Subject != nil {
		if err := validSkillTestSubject(*e.Subject); err != nil {
			return err
		}
	}
	if e.Difficulty != nil {
		if err := validSkillTestDifficulty(e.Difficulty); err != nil {
			return err
		}
	}
	if e.Display != nil {
		switch *e.Display {
		case skilltest.DisplayAfterRoll, skilltest.DisplayHidden, skilltest.DisplaySecret:
		case skilltest.DisplayExplicit:
			return skillTestInvalid("O teste da corrente não mostra a CD antes da rolagem.")
		default:
			return skillTestInvalid("Esse modo de mostrar o teste não existe.")
		}
	}
	if e.Breaks != nil {
		switch *e.Breaks {
		case BreaksAuto, BreaksYes, BreaksNo:
		default:
			return skillTestInvalid("Essa marca de queda não existe.")
		}
	}
	return nil
}

// applyChainTestEdit escreve a edição já validada. Trocar assunto ou viés não re-rola: os dados
// ficam em Attempts e a leitura tira só os que faltam. A CD de dados rola uma vez, aqui.
func (s *MatchSession) applyChainTestEdit(ck *skilltest.Check, e ChainTestEdit) {
	if e.Subject != nil {
		if *e.Subject != ck.Subject {
			ck.PastSubjects = append(ck.PastSubjects, ck.Subject)
		}
		ck.Subject = *e.Subject
	}
	if e.Difficulty != nil {
		ck.Difficulty = s.rollSkillTestDifficulty(*e.Difficulty)
		ck.NoDifficulty = false
	}
	if e.Bias != nil {
		ck.Condition.Bias = *e.Bias
	}
	if e.Modifier != nil {
		ck.Condition.Modifier = *e.Modifier
	}
	if e.Display != nil {
		ck.Display = *e.Display
	}
	if e.Public != nil {
		ck.Public = *e.Public
	}
	if e.Breaks != nil {
		switch *e.Breaks {
		case BreaksYes:
			ck.BreaksOverride = new(bool)
			*ck.BreaksOverride = true
		case BreaksNo:
			ck.BreaksOverride = new(bool)
		default:
			ck.BreaksOverride = nil
		}
	}
}

// EditChainTest muda um teste da corrente (ou o do alvo contra a finta) a qualquer momento: na
// fila, no turno aberto ou depois de a corrente acontecer.
func (s *MatchSession) EditChainTest(testID uuid.UUID, e ChainTestEdit) (*skilltest.Chain, ChainHappening, error) {
	c, ck, feint := s.findChainTest(testID)
	if ck == nil {
		return nil, ChainHappening{}, ErrChainTestNotFound
	}
	if err := validChainTestEdit(e, feint); err != nil {
		return nil, ChainHappening{}, err
	}
	if e.ChargePoints != nil || (ck.ChargePoints > 0 && (e.Difficulty != nil || e.Breaks != nil || (e.Subject != nil && e.Subject.Skill != enum.Charge))) {
		return nil, ChainHappening{}, skillTestInvalid(chargeFixed)
	}
	if err := s.validAgainstEdit(ck, e); err != nil {
		return nil, ChainHappening{}, err
	}
	known := s.perceivedFeint[ck.CharacterID]
	s.applyChainTestEdit(ck, e)
	if feint {
		// O teste contra a finta não está nos passos: o Walk não o lê. Relê-se aqui, passivo
		// (Visão passiva), com os mesmos dados. Quem passa a passar entra em Feints.
		var h ChainHappening
		if ck.State == skilltest.StateRolled {
			s.readFeintCheck(s.liveAction(c.ActionID), ck)
			if !known && ck.Passed() {
				h.Feints = []uuid.UUID{ck.ID}
			}
		}
		return c, h, nil
	}
	return c, s.walkChainByID(c.ActionID), nil
}

// settleChainCount põe a corrente e o efeito dela na ação em ordem depois de um teste sair. A
// corrente anda primeiro: se ela já tinha acontecido e deixou de quebrar, a Guarda aberta que
// pôs sai antes de a corrente, agora sem teste nenhum (nem de finta, nem Guarda posta por ela),
// ir embora. Na fila a barra de ação ainda não foi cobrada, então Chain.Tests acompanha; no
// turno aberto ela já foi, e a conta fica como está (reação: a barra vem do tipo, e Tests só
// acompanha).
func (s *MatchSession) settleChainCount(c *skilltest.Chain, a *action.Action) ChainHappening {
	var h ChainHappening
	if a == nil {
		h = s.walkChainByID(c.ActionID)
		if len(c.Tests) == 0 && len(c.FeintChecks) == 0 && c.GuardEffectID == nil {
			s.dropChain(c.ActionID)
		}
		return h
	}
	queued := s.queuedAction(a.GetID()) != nil
	if queued || a.ReactToID != uuid.Nil {
		a.Chain.Tests = len(c.Tests)
	}
	h = s.walkChainOn(c.ActionID, a)
	if len(c.Tests) == 0 && len(c.FeintChecks) == 0 && c.GuardEffectID == nil {
		if !declarationOnly(c) {
			s.dropChain(c.ActionID)
		}
		a.Chain = action.ChainEffect{Tests: a.Chain.Tests, Feint: a.Chain.Feint}
	}
	if queued {
		s.deriveSpeeds(a, a.SystemBias)
	}
	return h
}

// RemoveChainTest tira um teste da corrente a qualquer momento. denied != nil quando era o único
// teste de uma ação só de teste NA FILA: a ação saiu da fila (nada volta, §17.5; negar não
// marca troca) e volta aqui para a sala gravá-la como negada. Num turno aberto a ação fica (já
// aconteceu). A corrente devolvida é a de antes de sair da sessão (a sala a anuncia); o teste
// contra a finta não sai.
func (s *MatchSession) RemoveChainTest(testID uuid.UUID) (*skilltest.Chain, *action.Action, ChainHappening, error) {
	c, ck, feint := s.findChainTest(testID)
	if ck == nil || feint {
		return nil, nil, ChainHappening{}, ErrChainTestNotFound
	}
	a := s.liveAction(c.ActionID)
	var denied *action.Action
	if a != nil && s.queuedAction(a.GetID()) != nil && len(c.Tests) == 1 && a.Feint == nil &&
		len(c.Steps) == 1 && c.Steps[0].Kind == skilltest.StepTest {
		denied = a
	}
	if a != nil {
		s.parkChainDice(a, ck)
	}
	// Remover de vez é diferente de guardar a Carga ao voltar a repelir.
	if strike := s.strikes[c.ActionID]; strike != nil && strike.charge == ck {
		strike.charge = nil
	}
	c.Tests = slices.DeleteFunc(c.Tests, func(t *skilltest.Check) bool { return t.ID == testID })
	c.Steps = slices.DeleteFunc(c.Steps, func(st skilltest.Step) bool {
		return st.Kind == skilltest.StepTest && st.TestID == testID
	})
	if denied != nil {
		// Como o cancelar do jogador: sai da fila, as edições do mestre vão com ela, nada volta.
		s.dropFromQueue(denied)
		return c, denied, ChainHappening{}, nil
	}
	return c, nil, s.settleChainCount(c, a), nil
}

// openChainAction acha a ação ou reação do turno aberto; fora dele, ErrChainNotOpen.
func (s *MatchSession) openChainAction(actionID uuid.UUID) (*action.Action, error) {
	t := s.openTurn()
	if t == nil {
		return nil, ErrChainNotOpen
	}
	if a := t.ActionRef(); a.GetID() == actionID {
		return a, nil
	}
	if r := t.ReactionRef(actionID); r != nil {
		return r, nil
	}
	if s.queuedAction(actionID) != nil {
		return nil, ErrChainNotOpen
	}
	return nil, ErrActionNotOnTurn
}

// defaultChainSteps é a corrente de uma ação ou reação sem testes: só os passos que ela já tem.
func defaultChainSteps(a *action.Action) []skilltest.Step {
	if a.ReactToID != uuid.Nil {
		return []skilltest.Step{{Kind: skilltest.StepReaction}}
	}
	var steps []skilltest.Step
	if a.Move != nil {
		steps = append(steps, skilltest.Step{Kind: skilltest.StepMove})
	}
	if a.Attack != nil {
		steps = append(steps, skilltest.Step{Kind: skilltest.StepAttack})
	}
	if a.Interact != nil {
		steps = append(steps, skilltest.Step{Kind: skilltest.StepInteract})
	}
	return steps
}

// ValidateChainTestAddition faz as mesmas conferências de AddChainTest
// antes do acerto do relógio. O passo provisório não precisa de um ID.
func (s *MatchSession) ValidateChainTestAddition(actionID uuid.UUID, subject skilltest.Subject, position int, e ChainTestEdit) error {
	_, _, _, err := s.planChainTestAddition(actionID, subject, position, e, uuid.Nil)
	return err
}

func (s *MatchSession) planChainTestAddition(
	actionID uuid.UUID, subject skilltest.Subject, position int, e ChainTestEdit, id uuid.UUID,
) (*action.Action, []skilltest.Step, int, error) {
	a, err := s.openChainAction(actionID)
	if err != nil {
		return nil, nil, 0, err
	}
	if a.Feint != nil {
		return nil, nil, 0, chainInvalid(feintOnly)
	}
	if a.Stealth || a.Search != "" {
		return nil, nil, 0, chainInvalid("Essa tentativa não aceita outros testes.")
	}
	if a.ReleaseEffectID != nil {
		return nil, nil, 0, chainInvalid(releaseOnly)
	}
	e.Subject = &subject
	if err := validChainTestEdit(e, false); err != nil {
		return nil, nil, 0, err
	}
	if e.Against != uuid.Nil {
		// O mestre vê todos os efeitos. A disputa ainda exige uma ação válida.
		effect, err := s.againstEffect(e.Against, a.GetActorID(), a.ReactToID != uuid.Nil, nil)
		if err != nil {
			return nil, nil, 0, err
		}
		if held(effect) && !s.openTurn().CanAttemptEscape() {
			return nil, nil, 0, chainInvalid(escapeCost)
		}
		probe := &skilltest.Check{}
		s.aimCheckAt(probe, e.Against)
		if err := s.validAgainstEdit(probe, e); err != nil {
			return nil, nil, 0, err
		}
	}
	c := s.chains[actionID]
	steps := defaultChainSteps(a)
	tests := 0
	if c != nil {
		steps, tests = c.Steps, len(c.Tests)
	}
	if b := s.strikes[actionID]; b != nil && b.charge != nil && (c == nil || c.Test(b.charge.ID) == nil) {
		tests++ // Carga reservada para a volta do contra-ataque.
	}
	if tests >= maxChainTests {
		return nil, nil, 0, chainInvalid("Uma corrente aceita até 10 testes.")
	}
	last := len(steps) // reação: o passo final fica depois do teste
	if a.ReactToID != uuid.Nil {
		last--
	}
	if position < 0 || position > last {
		return nil, nil, 0, chainInvalid("A ordem da corrente não bate com a ação.")
	}

	points := 0
	if e.ChargePoints != nil {
		if err := s.validateCharge(a, subject, e.Against, *e.ChargePoints); err != nil {
			return nil, nil, 0, err
		}
		if e.Difficulty != nil || e.Breaks != nil {
			return nil, nil, 0, skillTestInvalid(chargeFixed)
		}
		points = *e.ChargePoints
	}
	next := slices.Insert(slices.Clone(steps), position, skilltest.Step{Kind: skilltest.StepTest, TestID: id})
	if err := validateChargeOrder(next, func(testID uuid.UUID) bool {
		if testID == id {
			return points > 0
		}
		return c != nil && c.Test(testID).ChargePoints > 0
	}); err != nil {
		return nil, nil, 0, err
	}
	return a, next, points, nil
}

// AddChainTest acrescenta um teste à corrente da ação ou reação, só no turno aberto. position é o
// índice em Steps onde ele entra (reação: entre os testes, antes do passo reaction). Sem corrente,
// ela nasce com a ordem padrão. O sistema rola agora (Producer system); ChainTestEdit.Subject é
// ignorado (o assunto vem em subject).
func (s *MatchSession) AddChainTest(
	actionID uuid.UUID, subject skilltest.Subject, position int, e ChainTestEdit,
) (*skilltest.Chain, *skilltest.Check, ChainHappening, error) {
	id := uuid.New()
	a, next, points, err := s.planChainTestAddition(actionID, subject, position, e, id)
	if err != nil {
		return nil, nil, ChainHappening{}, err
	}
	c := s.chains[actionID]
	origin := skilltest.OriginAction
	if a.ReactToID != uuid.Nil {
		origin = skilltest.OriginReaction
	}
	if c == nil {
		c = &skilltest.Chain{ActionID: a.GetID(), ActorID: a.GetActorID(), Origin: origin}
		// A corrente da reação fechada ou suspensa espera a abertura ou a retomada.
		if t := s.openTurn(); a == t.ActionRef() || (t.IsOpened(a.GetID()) && !a.StrikeSuspended) {
			now := s.now().Truncate(time.Microsecond)
			c.HappenedAt = &now
		}
	}
	ck := &skilltest.Check{
		ID: id, CharacterID: a.GetActorID(),
		Origin:       skilltest.Origin{Kind: origin, ActionID: a.GetID()},
		Subject:      subject,
		NoDifficulty: true,
		Display:      skilltest.DisplayAfterRoll,
		Public:       skilltest.PublicByDefault(subject, nil),
		Producer:     skilltest.ProducerSystem,
		State:        skilltest.StateAwaiting,
	}
	if dice, ok := s.takeChainDice(a, subject); ok {
		ck.Attempts = dice // o mesmo teste de volta: os mesmos dados
	}
	s.prepareChainCheck(ck, points)
	e.Subject = nil
	s.applyChainTestEdit(ck, e)
	if e.Against != uuid.Nil {
		s.aimCheckAt(ck, e.Against)
	}
	c.Tests = append(c.Tests, ck)
	c.Steps = next
	s.storeChain(c)
	if a.ReactToID != uuid.Nil {
		a.Chain.Tests = len(c.Tests)
	}
	h := s.walkChainOn(actionID, a)
	// Mesmo na corrente já acontecida, a suspensão adia o teste novo.
	if !a.StrikeSuspended {
		h.add(s.settleAgainstTests(c, s.now().Truncate(time.Microsecond)))
	}
	return c, ck, h, nil
}

// stepKey identifica um passo para comparar ordens (cada passo uma vez).
func stepKey(st skilltest.Step) string {
	if st.Kind == skilltest.StepTest {
		return "test:" + st.TestID.String()
	}
	return string(st.Kind)
}

// ReorderChain muda a ordem dos passos, só no turno aberto. Ação: order traz todos os passos
// atuais, cada um uma vez. Reação: só os testes (o passo reaction fica por último, sempre).
func (s *MatchSession) ReorderChain(actionID uuid.UUID, order []skilltest.Step) (*skilltest.Chain, ChainHappening, error) {
	a, err := s.openChainAction(actionID)
	if err != nil {
		return nil, ChainHappening{}, err
	}
	c := s.chains[actionID]
	if c == nil || declarationOnly(c) {
		return nil, ChainHappening{}, chainInvalid("A ordem da corrente não bate com a ação.")
	}
	next := slices.Clone(order)
	current := slices.Clone(c.Steps)
	if a.ReactToID != uuid.Nil {
		// A reação não tem ordem própria: os testes vêm antes dela.
		if slices.ContainsFunc(next, func(st skilltest.Step) bool { return st.Kind != skilltest.StepTest }) {
			return nil, ChainHappening{}, chainInvalid("A ordem da corrente não bate com a ação.")
		}
		current = current[:len(current)-1]
	}
	keys := func(steps []skilltest.Step) []string {
		out := make([]string, len(steps))
		for i, st := range steps {
			out[i] = stepKey(st)
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(keys(next), keys(current)) {
		return nil, ChainHappening{}, chainInvalid("A ordem da corrente não bate com a ação.")
	}
	if a.ReactToID != uuid.Nil {
		next = append(next, skilltest.Step{Kind: skilltest.StepReaction})
	}
	if err := validateChargeOrder(next, func(id uuid.UUID) bool { return c.Test(id).ChargePoints > 0 }); err != nil {
		return nil, ChainHappening{}, err
	}
	c.Steps = next
	return c, s.walkChainOn(actionID, a), nil
}
