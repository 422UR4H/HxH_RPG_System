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

// Os testes de perícia e de atributo que o mestre pede (spec 2026-12-08, fase 1). A sessão guarda
// os lotes na memória, rola os dados e deriva o total; o que a falha causa (status, dano) é do
// caso de uso, que chama DamageFromSkillTest e DeathBySystem. Tudo aqui roda sob o r.mu de quem
// chama, e `now` já chega truncado em µs.

// Limites do pedido.
const (
	skillTestMaxDifficulty = 999
	skillTestMaxDice       = 20
)

// skillTestDice são os dados aceitos na CD e no dano da falha.
var skillTestDice = []enum.DieSides{enum.D4, enum.D6, enum.D8, enum.D10, enum.D12, enum.D20}

// SkillTestSpec é o que o pedido diz sobre os testes: a CD, o viés, o modificador e o que a
// falha causa. O mesmo formato vale para o lote (Shared) e para o ajuste de um personagem
// (Override); campo nil = não dito.
type SkillTestSpec struct {
	Difficulty     *skilltest.Difficulty // Value OU Dice (a sessão rola Dice uma vez)
	Bias, Modifier *int
	Failure        *skilltest.Failure // Damage.Dice é rolado uma vez aqui
}

// SkillTestCharacter é um personagem do pedido, com o ajuste dele. Cada campo do Override que
// vem dito troca o campo do lote, inteiro (CD, viés, modificador e falha cada um por si).
type SkillTestCharacter struct {
	CharacterID uuid.UUID
	Override    SkillTestSpec
}

// SkillTestRequest é o pedido do mestre. O fio o monta; o caso de uso valida o mestre.
type SkillTestRequest struct {
	Subject skilltest.Subject
	Display skilltest.DisplayMode // vazio = skilltest.DisplayAfterRoll
	// Public nil = skilltest.PublicByDefault(Subject, todos os tipos de status das falhas).
	Public     *bool
	Passive    bool
	Shared     SkillTestSpec
	Characters []SkillTestCharacter
}

// SwapDecision é a decisão do mestre sobre uma troca de perícia pedida pelo jogador.
type SwapDecision struct {
	Kind       string                // "accept" | "deny" | "replace"
	Subject    *skilltest.Subject    // só em replace
	Difficulty *skilltest.Difficulty // opcional, em accept e replace
	Bias       *int                  // opcional, em accept e replace
}

// Os valores de SwapDecision.Kind.
const (
	SwapAccept  = "accept"
	SwapDeny    = "deny"
	SwapReplace = "replace"
)

func skillTestInvalid(msg string) error { return errtext.Wrap(ErrSkillTestInvalid, msg) }

// validSkillTestDice confere uma lista de dados da CD ou do dano.
func validSkillTestDice(dice []enum.DieSides) error {
	if len(dice) < 1 || len(dice) > skillTestMaxDice {
		return skillTestInvalid("Escolha entre 1 e 20 dados.")
	}
	for _, d := range dice {
		if !slices.Contains(skillTestDice, d) {
			return skillTestInvalid("Esse dado não existe.")
		}
	}
	return nil
}

func validSkillTestDifficulty(d *skilltest.Difficulty) error {
	if len(d.Dice) > 0 {
		return validSkillTestDice(d.Dice)
	}
	if d.Value < 0 || d.Value > skillTestMaxDifficulty {
		return skillTestInvalid("A CD precisa ficar entre 0 e 999.")
	}
	return nil
}

// validSkillTestFailure confere o dano e cada status da falha. Cada status passa pelo mesmo
// Apply que o aplicará, sobre um conjunto vazio e descartando o resultado: a recusa vem no
// envio, não no clique. O erro de status sobe como está.
func validSkillTestFailure(f *skilltest.Failure, now time.Time) error {
	if f == nil {
		return nil
	}
	if f.Damage != nil {
		if f.Damage.Fixed < 0 {
			return skillTestInvalid("O dano precisa ser 0 ou mais.")
		}
		if len(f.Damage.Dice) > 0 {
			if err := validSkillTestDice(f.Damage.Dice); err != nil {
				return err
			}
		}
	}
	for _, d := range f.Statuses {
		if d.Kind == statuseffect.KindDead {
			return skillTestInvalid("O Morto entra só pela regra.")
		}
		// A CD em dados só rola quando a falha vale; aqui basta uma resolução qualquer para o
		// Normalize conferir o resto (d é cópia: o pedido segue sem CD resolvida).
		params, err := d.Params.ForValidation()
		if err != nil {
			return err
		}
		d.Params = params
		if _, _, _, err := statuseffect.Apply(nil, uuid.Nil, d, uuid.New, now); err != nil {
			return err
		}
	}
	return nil
}

// validSkillTestSubject: exatamente uma perícia ou um atributo que existe; a face só no Tato.
func validSkillTestSubject(sub skilltest.Subject) error {
	if _, err := skilltest.ParseSubject(string(sub.Skill), string(sub.Attribute), string(sub.Face)); err != nil {
		return skillTestInvalid("Escolha a perícia ou o atributo.")
	}
	return nil
}

func validSkillTestSpec(sp SkillTestSpec, now time.Time) error {
	if sp.Difficulty != nil {
		if err := validSkillTestDifficulty(sp.Difficulty); err != nil {
			return err
		}
	}
	return validSkillTestFailure(sp.Failure, now)
}

// rollSkillTestDifficulty devolve a CD pronta: a rolada ganha as faces e o valor (a soma), a
// digitada fica como veio. Os dados caem uma vez, aqui.
func (s *MatchSession) rollSkillTestDifficulty(d skilltest.Difficulty) skilltest.Difficulty {
	if len(d.Dice) == 0 {
		return d
	}
	d.Dice = slices.Clone(d.Dice)
	d.Rolled = service.RollCalculator{}.RollDice(d.Dice, s.rollSource)
	d.Value = 0
	for _, r := range d.Rolled {
		d.Value += r
	}
	return d
}

// rollSkillTestFailure devolve a falha com o dano já rolado (os status seguem como vieram: o
// lote os clona depois).
func (s *MatchSession) rollSkillTestFailure(f skilltest.Failure) skilltest.Failure {
	if f.Damage == nil {
		return f
	}
	d := *f.Damage
	d.Dice = slices.Clone(d.Dice)
	d.Rolled = nil
	if len(d.Dice) > 0 {
		d.Rolled = service.RollCalculator{}.RollDice(d.Dice, s.rollSource)
	}
	f.Damage = &d
	return f
}

// skillTestPlan é o que um personagem do pedido vale depois de juntar o lote e o ajuste dele.
type skillTestPlan struct {
	difficulty skilltest.Difficulty
	bias, mod  int
	failure    skilltest.Failure
}

// ValidateSkillTestRequest confere o pedido antes da cobrança do tempo
// real. O modo já normalizado serve à criação do lote. Não consome dados.
func (s *MatchSession) ValidateSkillTestRequest(req SkillTestRequest, now time.Time) (skilltest.DisplayMode, error) {
	if s.ended {
		return "", ErrMatchEnded
	}
	display, err := skilltest.ParseDisplayMode(string(req.Display))
	if err != nil {
		return "", err
	}
	if err := validSkillTestSubject(req.Subject); err != nil {
		return "", err
	}
	if len(req.Characters) == 0 {
		return "", skillTestInvalid("Escolha ao menos um personagem.")
	}
	seen := make(map[uuid.UUID]bool, len(req.Characters))
	for _, c := range req.Characters {
		if seen[c.CharacterID] {
			return "", skillTestInvalid("Um personagem foi escolhido duas vezes.")
		}
		seen[c.CharacterID] = true
		if sheet, ok := s.charSheets[c.CharacterID]; !ok || sheet == nil {
			return "", ErrCharSheetNotFound
		}
	}
	if err := validSkillTestSpec(req.Shared, now); err != nil {
		return "", err
	}
	for _, c := range req.Characters {
		if err := validSkillTestSpec(c.Override, now); err != nil {
			return "", err
		}
		if c.Override.Difficulty == nil && req.Shared.Difficulty == nil {
			return "", skillTestInvalid("Escolha a CD do teste.")
		}
	}
	return display, nil
}

// RequestSkillTests cria o lote e resolve na hora o que não espera clique: o NPC (rola pelo
// sistema), o teste passivo (lê a base, sem dados) e a falha automática (total 0, sem dados).
// Os demais ficam aguardando. Devolve o lote e os testes resolvidos neste comando.
//
// Tudo é validado antes de mudar ou rolar qualquer coisa: um pedido recusado não deixa lote e não
// gasta um dado da fonte. Os dados caem em duas levas, em ordem estável: primeiro os do pedido
// (CD e dano do lote, depois os dos ajustes, personagem a personagem), depois os dos testes
// resolvidos na hora.
func (s *MatchSession) RequestSkillTests(
	masterUUID uuid.UUID, req SkillTestRequest, now time.Time,
) (*skilltest.Batch, []*skilltest.Check, error) {
	display, err := s.ValidateSkillTestRequest(req, now)
	if err != nil {
		return nil, nil, err
	}

	// Primeira leva de dados: o que o pedido pede. O do lote cai uma vez e vale para todos que
	// não o trocaram; um ajuste com dados próprios tira os seus.
	var sharedDiff *skilltest.Difficulty
	if req.Shared.Difficulty != nil {
		d := s.rollSkillTestDifficulty(*req.Shared.Difficulty)
		sharedDiff = &d
	}
	var sharedFailure skilltest.Failure
	if req.Shared.Failure != nil {
		sharedFailure = s.rollSkillTestFailure(*req.Shared.Failure)
	}
	plans := make([]skillTestPlan, len(req.Characters))
	var failureKinds []statuseffect.Kind
	for i, c := range req.Characters {
		p := skillTestPlan{failure: sharedFailure}
		if sharedDiff != nil {
			p.difficulty = *sharedDiff
		}
		if req.Shared.Bias != nil {
			p.bias = *req.Shared.Bias
		}
		if req.Shared.Modifier != nil {
			p.mod = *req.Shared.Modifier
		}
		o := c.Override
		if o.Difficulty != nil {
			p.difficulty = s.rollSkillTestDifficulty(*o.Difficulty)
		}
		if o.Bias != nil {
			p.bias = *o.Bias
		}
		if o.Modifier != nil {
			p.mod = *o.Modifier
		}
		if o.Failure != nil {
			p.failure = s.rollSkillTestFailure(*o.Failure)
		}
		plans[i] = p
		for _, d := range p.failure.Statuses {
			failureKinds = append(failureKinds, d.Kind)
		}
	}

	public := skilltest.PublicByDefault(req.Subject, failureKinds)
	if req.Public != nil {
		public = *req.Public
	}
	b := &skilltest.Batch{
		ID: uuid.New(), MatchID: s.matchUUID, MasterID: masterUUID,
		Display: display, Public: public, Passive: req.Passive,
		CreatedAt: now, Version: 1,
	}
	if s.activeScene != nil {
		b.SceneID = s.activeScene.GetID()
	}
	if s.activeRound != nil {
		b.RoundID = s.activeRound.GetID()
	}
	if t := s.openTurn(); t != nil {
		id := t.GetID()
		b.TurnID = &id
	}
	for i, c := range req.Characters {
		b.Checks = append(b.Checks, &skilltest.Check{
			ID: uuid.New(), CharacterID: c.CharacterID,
			Origin:     skilltest.Origin{Kind: skilltest.OriginRequest, BatchID: b.ID},
			Subject:    req.Subject,
			Difficulty: plans[i].difficulty,
			Condition:  action.RollCondition{Bias: plans[i].bias, Modifier: plans[i].mod},
			Failure:    plans[i].failure,
			State:      skilltest.StateAwaiting,
		})
	}
	// Os testes compartilham fatias (os dados rolados, os status): a cópia profunda do lote os
	// separa, e o que fica guardado é dono de si.
	owned := b.Clone()
	b = &owned

	// Segunda leva: o que resolve sem clique. No modo secreto o jogador não recebe o teste (nem o
	// testId), então não há mão que clique: o sistema rola o PJ no pedido, como o NPC (spec §16,
	// "Rolagem secreta é do sistema"). Sem isso o teste ficaria aguardando e, ao concluir sem "rolar por quem
	// falta", o PJ levaria a falha inteira sem ter como rolar.
	var resolved []*skilltest.Check
	for _, c := range b.Checks {
		if s.isNPCCharacter(c.CharacterID) || b.Passive || b.Display == skilltest.DisplaySecret ||
			s.skillTestReading(c).AutoFail {
			s.resolveSkillTest(b, c, skilltest.ProducerSystem, now)
			resolved = append(resolved, c)
		}
	}
	s.skillTests[b.ID] = b
	s.skillTestOrder = append(s.skillTestOrder, b.ID)
	return b, resolved, nil
}

// PendingSkillTest confere a autorização e o estado antes de a sala
// acertar o tempo real. Não gasta dados nem altera o lote.
func (s *MatchSession) PendingSkillTest(playerUUID, testID uuid.UUID, swapTo *skilltest.Subject) (*skilltest.Batch, *skilltest.Check, error) {
	if s.ended {
		return nil, nil, ErrMatchEnded
	}
	b, c := s.findSkillTest(testID)
	switch {
	case c == nil:
		return nil, nil, ErrSkillTestNotFound
	case b.Concluded():
		return nil, nil, ErrSkillTestConcluded
	case s.charToPlayer[c.CharacterID.String()] != playerUUID:
		return nil, nil, ErrSkillTestNotYours
	case c.State != skilltest.StateAwaiting:
		return nil, nil, ErrSkillTestAlreadyRolled
	}
	if swapTo != nil {
		if err := validSkillTestSubject(*swapTo); err != nil {
			return nil, nil, err
		}
	}
	if sheet, ok := s.charSheets[c.CharacterID]; !ok || sheet == nil {
		return nil, nil, ErrCharSheetNotFound
	}
	return b, c, nil
}

// RollSkillTest é o dono do personagem rolando o teste que aguarda. Com swapTo, em vez de
// resolver os dados caem e o teste fica pedindo a troca de perícia ou de atributo (o mestre
// decide em DecideSkillTestSwap): nem o jogador vê o total antes disso. Rolou uma vez, nunca de
// novo: um segundo clique é recusado sem mexer nos dados.
func (s *MatchSession) RollSkillTest(
	playerUUID, testID uuid.UUID, swapTo *skilltest.Subject, now time.Time,
) (*skilltest.Batch, *skilltest.Check, error) {
	b, c, err := s.PendingSkillTest(playerUUID, testID, swapTo)
	if err != nil {
		return nil, nil, err
	}
	if swapTo == nil {
		s.resolveSkillTest(b, c, skilltest.ProducerPlayer, now)
	} else {
		// Os dados caem para a perícia de agora; o total não é guardado, e a troca, se aceita,
		// lê estes mesmos dados.
		s.deriveSkillTest(c, false)
		sub := *swapTo
		c.SwapTo = &sub
		c.State = skilltest.StateSwapRequested
		c.Producer = skilltest.ProducerPlayer
	}
	b.Version++
	return b, c, nil
}

// PendingSkillTestSwap confere a troca pendente e a decisão do mestre
// sem alterar a leitura do teste nem rolar uma eventual CD.
func (s *MatchSession) PendingSkillTestSwap(testID uuid.UUID, d SwapDecision) (*skilltest.Batch, *skilltest.Check, error) {
	if s.ended {
		return nil, nil, ErrMatchEnded
	}
	b, c := s.findSkillTest(testID)
	switch {
	case c == nil:
		return nil, nil, ErrSkillTestNotFound
	case b.Concluded():
		return nil, nil, ErrSkillTestConcluded
	case c.State != skilltest.StateSwapRequested:
		return nil, nil, ErrSkillTestNoSwap
	}
	switch d.Kind {
	case SwapAccept, SwapDeny:
	case SwapReplace:
		if d.Subject == nil {
			return nil, nil, skillTestInvalid("Escolha a perícia ou o atributo.")
		}
		if err := validSkillTestSubject(*d.Subject); err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, skillTestInvalid("Essa decisão não existe.")
	}
	if d.Kind != SwapDeny && d.Difficulty != nil {
		if err := validSkillTestDifficulty(d.Difficulty); err != nil {
			return nil, nil, err
		}
	}
	if sheet, ok := s.charSheets[c.CharacterID]; !ok || sheet == nil {
		return nil, nil, ErrCharSheetNotFound
	}
	return b, c, nil
}

// DecideSkillTestSwap é a decisão do mestre sobre a troca pedida: aceitar lê a perícia pedida,
// negar lê a original, trocar lê uma terceira. Em qualquer caso os dados são os que já caíram.
// Aceitar e trocar podem trazer uma CD nova (digitada, ou dados que rolam uma vez) e um viés,
// que substituem os do teste. O teste resolve aqui e volta como resolvido.
func (s *MatchSession) DecideSkillTestSwap(
	testID uuid.UUID, d SwapDecision, now time.Time,
) (*skilltest.Batch, *skilltest.Check, error) {
	b, c, err := s.PendingSkillTestSwap(testID, d)
	if err != nil {
		return nil, nil, err
	}

	switch d.Kind {
	case SwapAccept:
		if c.SwapTo != nil {
			c.Subject = *c.SwapTo
		}
	case SwapReplace:
		c.Subject = *d.Subject
	}
	if d.Kind != SwapDeny {
		if d.Difficulty != nil {
			c.Difficulty = s.rollSkillTestDifficulty(*d.Difficulty)
		}
		if d.Bias != nil {
			c.Condition.Bias = *d.Bias
		}
	}
	s.resolveSkillTest(b, c, c.Producer, now)
	b.Version++
	return b, c, nil
}

// OpenSkillTestBatch localiza o lote que o mestre pode concluir.
func (s *MatchSession) OpenSkillTestBatch(batchID uuid.UUID) (*skilltest.Batch, error) {
	if s.ended {
		return nil, ErrMatchEnded
	}
	b := s.skillTests[batchID]
	switch {
	case b == nil:
		return nil, ErrSkillTestNotFound
	case b.Concluded():
		return nil, ErrSkillTestConcluded
	}
	return b, nil
}

// ConcludeSkillTestBatch fecha o lote. Quem aguarda rola pelo sistema (rollMissing) ou fica "não
// rolou"; uma troca pendente conta como negada nos dois casos; um personagem cuja ficha saiu da
// sessão fica "não rolou", sem rolar e sem erro. Devolve os testes que resolveram neste comando,
// os "não rolou" também (o caso de uso só aplica a consequência aos que rolaram).
func (s *MatchSession) ConcludeSkillTestBatch(
	batchID uuid.UUID, rollMissing bool, now time.Time,
) (*skilltest.Batch, []*skilltest.Check, error) {
	b, err := s.OpenSkillTestBatch(batchID)
	if err != nil {
		return nil, nil, err
	}
	var resolved []*skilltest.Check
	for _, c := range b.Checks {
		if c.Resolved() {
			continue
		}
		switch sheet := s.charSheets[c.CharacterID]; {
		case sheet == nil:
			s.leaveSkillTestUnrolled(c, now)
		case c.State == skilltest.StateSwapRequested:
			s.resolveSkillTest(b, c, c.Producer, now)
		case rollMissing:
			s.resolveSkillTest(b, c, skilltest.ProducerSystem, now)
		default:
			s.leaveSkillTestUnrolled(c, now)
		}
		resolved = append(resolved, c)
	}
	at, roll := now, rollMissing
	b.ConcludedAt, b.RollMissing = &at, &roll
	b.Version++
	return b, resolved, nil
}

// SkillTestBatches são os lotes abertos (não concluídos), na ordem de criação.
func (s *MatchSession) SkillTestBatches() []*skilltest.Batch {
	var out []*skilltest.Batch
	for _, id := range s.skillTestOrder {
		if b := s.skillTests[id]; b != nil && !b.Concluded() {
			out = append(out, b)
		}
	}
	return out
}

// LoadSkillTestBatches devolve à memória os lotes gravados (a sessão que renasce), na ordem
// dada.
func (s *MatchSession) LoadSkillTestBatches(bs []*skilltest.Batch) {
	for _, b := range bs {
		if b == nil {
			continue
		}
		if _, ok := s.skillTests[b.ID]; !ok {
			s.skillTestOrder = append(s.skillTestOrder, b.ID)
		}
		s.skillTests[b.ID] = b
	}
}

// ForgetConcludedSkillTests tira da memória os lotes concluídos, depois de gravados.
func (s *MatchSession) ForgetConcludedSkillTests() {
	s.skillTestOrder = slices.DeleteFunc(s.skillTestOrder, func(id uuid.UUID) bool {
		if b := s.skillTests[id]; b != nil && !b.Concluded() {
			return false
		}
		delete(s.skillTests, id)
		return true
	})
}

// findSkillTest acha o teste e o lote dele em qualquer lote da sessão.
func (s *MatchSession) findSkillTest(testID uuid.UUID) (*skilltest.Batch, *skilltest.Check) {
	for _, b := range s.skillTests {
		if c := b.Check(testID); c != nil {
			return b, c
		}
	}
	return nil, nil
}

// isNPCCharacter diz se o personagem é do mestre: o dono dele na mesa não é um jogador.
func (s *MatchSession) isNPCCharacter(charID uuid.UUID) bool {
	owner, ok := s.charToPlayer[charID.String()]
	return ok && s.participants[owner] == nil
}

// skillTestReading é a leitura dos status de quem testa para o teste, como o resolvedor a lê.
func (s *MatchSession) skillTestReading(c *skilltest.Check) service.StatusRoll {
	return service.StatusRollOf(s.statusEffects[c.CharacterID], c.Subject.StatusTest())
}

// deriveSkillTest deriva o total do teste com os dados que ele tem. Um teste que ainda não os
// tem — ou um viés que pede mais — tira só os que faltam, uma vez (deriveCheck); os dados ficam
// no teste (c.Attempts). Reaproveita o deriveCheck emprestando-lhe um RollCheck com eles.
func (s *MatchSession) deriveSkillTest(c *skilltest.Check, passive bool) service.RollOutcome {
	return s.deriveSkillTestReading(c, passive, 0, s.skillTestReading(c))
}

// deriveSkillTestReading é o deriveSkillTest com a leitura dos status dada: o teste automático da
// cobrança lê os efeitos da simulação, não os da sessão (charge.go), e o da corrente deixa de
// fora os que ela mesma causou (effectsBefore). bonus é a margem da corrente (RollInput.Bonus),
// que soma ao modificador sem mexer na condição do teste.
func (s *MatchSession) deriveSkillTestReading(c *skilltest.Check, passive bool, bonus int, status service.StatusRoll) service.RollOutcome {
	var value int
	if sheet := s.charSheets[c.CharacterID]; sheet != nil {
		if c.Subject.Skill != "" {
			value = skillValueOn(sheet, c.Subject.Skill)
		} else if v, err := sheet.GetValueForTestOfAttribute(c.Subject.Attribute); err == nil {
			value = v
		}
	}
	rc := action.RollCheck{Attempts: c.Attempts}
	out := s.deriveCheck(&rc, service.RollInput{
		SkillName:  c.Subject.Name(),
		SkillValue: value,
		Passive:    passive,
		Condition:  &c.Condition,
		Status:     status,
		Bonus:      bonus,
	})
	c.Attempts = rc.Attempts
	return out
}

// resolveSkillTest dá o desfecho ao teste: deriva o total (rolando só o que falta) e o marca como
// rolado. producer vazio mantém o que o teste já tem.
func (s *MatchSession) resolveSkillTest(
	b *skilltest.Batch, c *skilltest.Check, producer skilltest.Producer, now time.Time,
) {
	out := s.deriveSkillTest(c, b.Passive)
	c.Outcome = &out
	c.State = skilltest.StateRolled
	if producer != "" {
		c.Producer = producer
	}
	if out.AutoFailed {
		c.AutoFailKinds = statuseffect.RollEffectOf(s.statusEffects[c.CharacterID], c.Subject.StatusTest()).AutoFailKinds
	}
	at := now
	c.ResolvedAt = &at
}

// leaveSkillTestUnrolled fecha o teste sem rolar: não há dados, total, nem consequência, e
// ninguém o produziu (um pedido de troca pendente deixa o Producer do jogador, que cai aqui).
func (s *MatchSession) leaveSkillTestUnrolled(c *skilltest.Check, now time.Time) {
	c.State = skilltest.StateNotRolled
	c.Producer = ""
	at := now
	c.ResolvedAt = &at
}

// DamageFromSkillTest aplica o dano da falha (D7). Só o total positivo da Defesa reduz o dano,
// até zerá-lo. A defesa é lida como a defesa padrão da reação
// (Defesa + a base; a Guarda aberta obriga a rolar, e os dados caem aqui, uma vez), e um
// golpe que não se defende (defendable false) ou um status que tirou a defesa padrão levam o
// bruto inteiro. O HP desce pelo mesmo caminho do dano do turno; a morte (DeathBySystem) é de quem
// chama. O *DamagedCharacter é nil quando nada foi aplicado.
func (s *MatchSession) DamageFromSkillTest(
	charID uuid.UUID, raw int, defendable bool,
) (skilltest.DamageResult, *DamagedCharacter, error) {
	sheet, ok := s.charSheets[charID]
	if !ok || sheet == nil {
		return skilltest.DamageResult{}, nil, ErrCharSheetNotFound
	}
	res := skilltest.DamageResult{Raw: raw}
	if _, noDefense := passivesGone(s.StatusSummaryOf(charID)); defendable && !noDefense {
		rc := action.RollCheck{}
		out := s.deriveCheck(&rc, service.RollInput{
			SkillName:  enum.Defense.String(),
			SkillValue: skillValueOn(sheet, enum.Defense),
			Passive:    true,
			Status: service.StatusRollOf(s.statusEffects[charID], statuseffect.Test{
				Skill: enum.Defense, Domains: []statuseffect.Domain{statuseffect.DomainDefense},
				Reaction: statuseffect.ReactionDefense,
			}),
		})
		res.Defense, res.DefenseRoll = max(0, out.Total), &out
	}
	res.Final = max(0, raw-res.Defense)
	if bar, ok := sheet.GetAllStatusBar()[enum.Health]; ok && bar != nil {
		res.NewHP = bar.GetCurrent()
	}
	dc, applied := s.applyDamage(service.CharacterResult{TargetID: charID, EffectiveDamage: res.Final})
	if !applied {
		return res, nil, nil
	}
	res.NewHP = dc.NewHP
	return res, &dc, nil
}
