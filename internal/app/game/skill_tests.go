package game

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"sort"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Testes de perícia e de atributo na sala (spec 2026-12-08, fase 1). O mestre pede um lote
// (request_skill_test), o dono de cada personagem rola o seu (roll_skill_test), o mestre decide a
// troca pedida (decide_skill_test_swap) e conclui o lote (conclude_skill_test_batch), e cada um recebe
// o skill_test_batch_updated que pode ver: o mestre, o lote inteiro; o jogador, só os testes de
// que é leitor (D3), cortados pelo modo de mostrar (skilltest.ViewFor). O que a falha causa
// (status, HP, o Morto) assenta pelo mesmo caminho de uma mudança de status do sistema
// (settleStatusChangeLocked + announceStatusChange), e a gravação segue a regra da casa: fora de
// turno, na hora, numa transação só com os status e as barras (flushSkillTests); com turno
// aberto, com o fechamento (turnWrites.skillTests → TurnCloseData.SkillTests).

// errSkillTestPayload marca o que o fio trouxe malformado num pedido ou numa rolagem: vira
// invalid_payload.
var errSkillTestPayload = errtext.Sentence("Não entendi o pedido de teste.")

func skillTestPayloadErr(msg string) error {
	return errtext.Wrap(errSkillTestPayload, msg)
}

// skillTestErrorCode traduz os erros dos comandos de teste para o código do fio. Os erros dos
// status da falha guardam os códigos dos comandos de status, antes dos códigos de teste.
func skillTestErrorCode(err error) string {
	switch {
	case errors.Is(err, errStatusPayload), errors.Is(err, errSkillTestPayload):
		return "invalid_payload"
	case errors.Is(err, statuseffect.ErrUnknownKind),
		errors.Is(err, statuseffect.ErrInvalidParams),
		errors.Is(err, statuseffect.ErrInvalidAudience):
		return "status_effect_invalid"
	case errors.Is(err, appmatch.ErrNotMatchMaster), errors.Is(err, matchsession.ErrSkillTestNotYours):
		return "forbidden"
	case errors.Is(err, matchsession.ErrMatchEnded):
		return "match_already_ended"
	case errors.Is(err, matchsession.ErrCharSheetNotFound):
		return "unknown_character"
	case errors.Is(err, matchsession.ErrSkillTestInvalid),
		errors.Is(err, matchsession.ErrChainInvalid),
		errors.Is(err, matchsession.ErrChainNotOpen),
		errors.Is(err, skilltest.ErrInvalidSubject),
		errors.Is(err, skilltest.ErrInvalidDisplayMode):
		return "skill_test_invalid"
	case errors.Is(err, matchsession.ErrSkillTestNotFound),
		errors.Is(err, matchsession.ErrChainTestNotFound),
		errors.Is(err, matchsession.ErrActionNotOnTurn):
		return "skill_test_not_found"
	case errors.Is(err, matchsession.ErrSkillTestAlreadyRolled),
		errors.Is(err, matchsession.ErrSkillTestConcluded),
		errors.Is(err, matchsession.ErrSkillTestNoSwap):
		return "skill_test_state"
	default:
		return "game_error"
	}
}

func (r *Room) refuseSkillTest(client *Client, err error) {
	client.SendMessage(NewErrorMessage(skillTestErrorCode(err),
		errorTextOr(err, "Não foi possível fazer isso com o teste.")))
}

// ─── fio → domínio ──────────────────────────────────────────────────────────

func subjectOf(p SkillTestSubjectPayload) (skilltest.Subject, error) {
	return skilltest.ParseSubject(p.Skill, p.Attribute, p.Face)
}

func diceOf(sides []int) []enum.DieSides {
	out := make([]enum.DieSides, 0, len(sides))
	for _, s := range sides {
		out = append(out, enum.DieSides(s))
	}
	return out
}

// difficultyOf lê a CD: number OU dados. nil = não dita. Rolled nunca vem do fio.
func difficultyOf(p *SkillTestDifficultyPayload) (*skilltest.Difficulty, error) {
	if p == nil {
		return nil, nil
	}
	switch {
	case p.Value != nil && len(p.Dice) > 0:
		return nil, skillTestPayloadErr("Escolha a CD por número ou por dados, não os dois.")
	case p.Value != nil:
		return &skilltest.Difficulty{Value: *p.Value}, nil
	case len(p.Dice) > 0:
		return &skilltest.Difficulty{Dice: diceOf(p.Dice)}, nil
	}
	return nil, skillTestPayloadErr("Escolha a CD do teste.")
}

// failureOf lê o que a falha causa. Cada status passa pelo mesmo parse do apply_status_effect.
func failureOf(p *SkillTestFailurePayload) (*skilltest.Failure, error) {
	if p == nil {
		return nil, nil
	}
	f := &skilltest.Failure{}
	for _, s := range p.Statuses {
		d, err := draftOf(ApplyStatusEffectPayload{
			Kind: s.Kind, Sense: s.Sense, Aptitude: s.Aptitude, Params: s.Params,
			Alias: &s.Alias, Visibility: s.Visibility, BringAlong: s.BringAlong,
		})
		if err != nil {
			return nil, err
		}
		f.Statuses = append(f.Statuses, d)
	}
	if p.Damage != nil {
		if p.Damage.Value == nil && len(p.Damage.Dice) == 0 {
			return nil, skillTestPayloadErr("Escolha o dano da falha.")
		}
		d := &skilltest.Damage{
			Dice: diceOf(p.Damage.Dice), Defendable: p.Damage.Defendable,
		}
		if len(p.Damage.Dice) == 0 {
			d.Dice = nil
		}
		if p.Damage.Value != nil {
			d.Fixed = *p.Damage.Value
		}
		f.Damage = d
	}
	return f, nil
}

func skillTestSpecOf(
	diff *SkillTestDifficultyPayload, bias, mod *int, failure *SkillTestFailurePayload,
) (matchsession.SkillTestSpec, error) {
	sp := matchsession.SkillTestSpec{Bias: bias, Modifier: mod}
	var err error
	if sp.Difficulty, err = difficultyOf(diff); err != nil {
		return sp, err
	}
	if sp.Failure, err = failureOf(failure); err != nil {
		return sp, err
	}
	return sp, nil
}

func skillTestRequestOf(p RequestSkillTestPayload) (matchsession.SkillTestRequest, error) {
	req := matchsession.SkillTestRequest{
		Display: skilltest.DisplayMode(p.DisplayMode), Public: p.Public, Passive: p.Passive,
	}
	var err error
	if req.Subject, err = subjectOf(p.Subject); err != nil {
		return req, err
	}
	if req.Shared, err = skillTestSpecOf(p.Difficulty, p.Bias, p.Modifier, p.Failure); err != nil {
		return req, err
	}
	for _, c := range p.Characters {
		o, err := skillTestSpecOf(c.Difficulty, c.Bias, c.Modifier, c.Failure)
		if err != nil {
			return req, err
		}
		req.Characters = append(req.Characters, matchsession.SkillTestCharacter{CharacterID: c.CharacterID, Override: o})
	}
	return req, nil
}

// ─── os braços ──────────────────────────────────────────────────────────────

func (r *Room) handleRequestSkillTest(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre pode pedir um teste."))
		return
	}
	var p RequestSkillTestPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido de teste."))
		return
	}
	req, err := skillTestRequestOf(p)
	if err != nil {
		r.refuseSkillTest(client, err)
		return
	}
	r.runSkillTestChange(client, func(s *matchsession.MatchSession, now time.Time) (appmatch.SkillTestChange, error) {
		change, err := r.deps.SkillTestsUC.Request(s, r.masterUUID, client.userUUID, req, now)
		if err != nil {
			return change, err
		}
		// Quem lê cada teste nasce com o pedido (D3), no mesmo instante e na mesma seção crítica,
		// depois da consequência do próprio pedido (a dos testes que o sistema já resolveu).
		r.grantSkillTestViewersLocked(s, &change, now)
		return change, nil
	}, skillTestRun{check: func(s *matchsession.MatchSession, now time.Time) error {
		return appmatch.ValidateSkillTestRequest(s, r.masterUUID, req, now)
	}})
}

func (r *Room) handleRollSkillTest(client *Client, raw json.RawMessage) {
	var p RollSkillTestPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.TestID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi a rolagem do teste."))
		return
	}
	var swapTo *skilltest.Subject
	if p.SwapTo != nil {
		sub, err := subjectOf(*p.SwapTo)
		if err != nil {
			r.refuseSkillTest(client, err)
			return
		}
		swapTo = &sub
	}
	r.runSkillTestChange(client, func(s *matchsession.MatchSession, now time.Time) (appmatch.SkillTestChange, error) {
		return r.deps.SkillTestsUC.Roll(s, client.userUUID, p.TestID, swapTo, now)
	}, skillTestRun{rollID: p.TestID, check: func(s *matchsession.MatchSession, _ time.Time) error {
		_, _, err := s.PendingSkillTest(client.userUUID, p.TestID, swapTo)
		return err
	}})
}

// handleDecideSkillTestSwap é a decisão do mestre sobre a troca pedida. O teste resolve aqui: o
// dono (e quem mais lê o teste) só agora vê o resultado; o resto do lote segue como estava.
func (r *Room) handleDecideSkillTestSwap(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre decide a troca."))
		return
	}
	var p DecideSkillTestSwapPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.TestID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi a decisão da troca."))
		return
	}
	d := matchsession.SwapDecision{Kind: p.Decision, Bias: p.Bias}
	// O assunto só vale (e só é exigido, pela sessão) no replace.
	if p.Decision == matchsession.SwapReplace && p.Subject != nil {
		sub, err := subjectOf(*p.Subject)
		if err != nil {
			r.refuseSkillTest(client, err)
			return
		}
		d.Subject = &sub
	}
	diff, err := difficultyOf(p.Difficulty)
	if err != nil {
		r.refuseSkillTest(client, err)
		return
	}
	d.Difficulty = diff
	r.runSkillTestChange(client, func(s *matchsession.MatchSession, now time.Time) (appmatch.SkillTestChange, error) {
		return r.deps.SkillTestsUC.DecideSwap(s, r.masterUUID, client.userUUID, p.TestID, d, now)
	}, skillTestRun{onlyCheck: p.TestID, check: func(s *matchsession.MatchSession, _ time.Time) error {
		_, _, err := s.PendingSkillTestSwap(p.TestID, d)
		return err
	}})
}

// handleConcludeSkillTestBatch conclui o lote (rolando ou não por quem falta) e guarda a escolha
// como a preferência do mestre. O lote concluído sai da memória na mesma seção crítica: o
// retrato dele já está nas gravações pendentes, e o match_full_state só lista os abertos.
func (r *Room) handleConcludeSkillTestBatch(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre conclui o lote."))
		return
	}
	var p ConcludeSkillTestBatchPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.BatchID == uuid.Nil || p.RollMissing == nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi a conclusão do lote."))
		return
	}
	rollMissing := *p.RollMissing
	ok := r.runSkillTestChange(client, func(s *matchsession.MatchSession, now time.Time) (appmatch.SkillTestChange, error) {
		return r.deps.SkillTestsUC.Conclude(s, r.masterUUID, client.userUUID, p.BatchID, rollMissing, now)
	}, skillTestRun{check: func(s *matchsession.MatchSession, _ time.Time) error {
		_, err := s.OpenSkillTestBatch(p.BatchID)
		return err
	}, afterLocked: func(s *matchsession.MatchSession) {
		s.ForgetConcludedSkillTests()
		r.skillTestRollMissing = &rollMissing
	}})
	if !ok || r.deps.UserPrefRepo == nil {
		return
	}
	if err := r.deps.UserPrefRepo.SetSkillTestRollMissing(context.Background(), client.userUUID, rollMissing); err != nil {
		log.Printf("preferência \"rolar por quem falta\" do mestre %s NÃO gravada (partida %s); vale só nesta sala: %v",
			client.userUUID, r.matchUUID, err)
	}
}

// loadSkillTestPreference lê a preferência do mestre uma vez por sala (a conclusão a mantém
// atualizada depois). Sem repositório ou com erro de leitura vale true (o erro vai ao log).
// O chamador NÃO segura r.mu: a leitura é I/O.
func (r *Room) loadSkillTestPreference(masterUUID uuid.UUID) {
	r.mu.RLock()
	loaded := r.skillTestRollMissing != nil
	r.mu.RUnlock()
	if loaded {
		return
	}
	v := true
	if r.deps.UserPrefRepo != nil {
		got, err := r.deps.UserPrefRepo.SkillTestRollMissing(context.Background(), masterUUID)
		if err != nil {
			log.Printf("preferência \"rolar por quem falta\" do mestre %s não lida (partida %s); vale o padrão: %v",
				masterUUID, r.matchUUID, err)
		} else {
			v = got
		}
	}
	r.mu.Lock()
	if r.skillTestRollMissing == nil {
		r.skillTestRollMissing = &v
	}
	r.mu.Unlock()
}

// skillTestsForFullStateLocked põe no match_full_state os lotes abertos como o destinatário os
// vê (a projeção do skill_test_batch_updated) e, só para o mestre, a preferência e a tabela do
// "Público" por padrão. O chamador segura r.mu.
func (r *Room) skillTestsForFullStateLocked(p *MatchFullStatePayload, playerID uuid.UUID, isMaster bool) {
	p.SkillTestBatches = []any{}
	if r.session == nil {
		return
	}
	for _, b := range r.session.SkillTestBatches() {
		if isMaster {
			p.SkillTestBatches = append(p.SkillTestBatches, skilltestwire.MasterBatchOf(b))
			continue
		}
		if view, ok := r.playerSkillTestBatchLocked(b, playerID); ok {
			p.SkillTestBatches = append(p.SkillTestBatches, view)
		}
	}
	if !isMaster {
		return
	}
	pref := true
	if r.skillTestRollMissing != nil {
		pref = *r.skillTestRollMissing
	}
	p.SkillTestRollMissing = &pref
	priv := skilltest.PrivateByDefault()
	out := &SkillTestPrivateByDefaultPayload{
		Skills:     make([]string, 0, len(priv.Skills)),
		Attributes: make([]string, 0, len(priv.Attributes)),
		TactFaces:  make([]string, 0, len(priv.TactFaces)),
	}
	for _, sk := range priv.Skills {
		out.Skills = append(out.Skills, string(sk))
	}
	for _, a := range priv.Attributes {
		out.Attributes = append(out.Attributes, string(a))
	}
	for _, f := range priv.TactFaces {
		out.TactFaces = append(out.TactFaces, string(f))
	}
	p.SkillTestPrivateByDefault = out
}

// runSkillTestChange roda o comando sob r.mu (a sessão não tem trava própria), assenta o que a
// falha causou como uma mudança de status do sistema (sem desfazer no turno), segura a gravação
// do lote e monta o skill_test_batch_updated de cada destinatário. Sem a trava: grava (fora de
// turno, antes de avisar), manda o lote (o mestre primeiro) e só então o que os status mandam.
func (r *Room) runSkillTestChange(
	client *Client, op func(*matchsession.MatchSession, time.Time) (appmatch.SkillTestChange, error),
	opts skillTestRun,
) bool {
	if r.deps.SkillTestsUC == nil {
		client.SendMessage(NewErrorMessage("game_error", "Os testes não estão disponíveis nesta partida."))
		return false
	}
	r.mu.Lock()
	if observe := r.deps.observeSkillTestChange; observe != nil {
		done := observe()
		defer done()
	}
	// Fora de turno, a nova gravação pode incluir um resultado de A
	// no retrato do lote ou o dano de A na Vida da mesma ficha. Antes
	// de rolar, deixe o fechamento reunir o teste e as consequências.
	for {
		ready := r.closingSkillTestLocked(opts.rollID)
		if ready == nil {
			break
		}
		r.mu.Unlock()
		<-ready
		r.mu.Lock()
	}
	// Confira o fim antes de gastar dados, inclusive na troca.
	if r.ending {
		r.mu.Unlock()
		r.persistMu.Lock()
		// Uma nova tentativa de fim pode ter passado à frente. Retome
		// r.mu antes de soltar persistMu para decidir pela situação atual.
		r.mu.Lock()
		r.persistMu.Unlock()
		if r.endedMsg != nil {
			r.mu.Unlock()
			return false
		}
	}
	session := r.session
	if session == nil {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return false
	}
	paid, err := r.chargeBeforeChangeLocked(session, opts.check)
	if err != nil {
		r.mu.Unlock()
		r.refuseSkillTest(client, err)
		return false
	}
	// O retrato de antes, ANTES do caso de uso: a falha pode aplicar um Escondido.
	before := r.statusBeforeLocked(session, nil)
	change, err := op(session, before.instant.at)
	if err != nil {
		r.mu.Unlock()
		r.finishElapsed(session, paid)
		r.refuseSkillTest(client, err)
		return false
	}
	settled := r.settleStatusChangeLocked(session, before, change.Status, statusUndo{allowed: false})
	// O atordoamento da falha (E10): leitores fixados agora, no teste vivo e no retrato, antes de
	// o retrato ir para a gravação (o teste mora no lote, Consequence.Stun).
	stunTests := r.fixSkillTestStunViewersLocked(session, &change.Batch, change.Status.Writes)
	// A gravação de fora de turno é uma só (flushSkillTests): lote, status e barras.
	flush := settled.flushNow
	settled.flushNow = false
	if r.holdSkillTestWriteLocked(change.Batch) {
		// Sem o gravador avulso de status, ainda há uma transação de lote
		// ou um fechamento que pode levar as consequências.
		if r.deps.StatusEffectRepo == nil && len(change.Status.Writes) > 0 {
			r.appendPendingEffectsLocked(change.Status.Writes)
		}
		flush = true
	}
	deliveries := r.skillTestDeliveriesLocked(&change.Batch, opts.onlyCheck)
	if opts.afterLocked != nil {
		opts.afterLocked(session)
	}
	// O status da falha pode quebrar a corrente do turno aberto: a Guarda é deste turno.
	chains := r.drainChainHappeningLocked()
	r.mu.Unlock()
	r.persistElapsed(session, paid)

	if flush {
		r.flushSkillTests()
	}
	for _, d := range deliveries {
		d.client.SendMessage(d.msg)
	}
	// A cobrança projeta a lista de status já com os efeitos da falha.
	// O lote chega primeiro e a primeira projeção entrega as consequências.
	if len(paid.news) > 0 {
		paid.news[0].batchStatus = &settled
		r.announceElapsedIfActive(session, paid)
	} else {
		if paid.pause != nil {
			r.announceElapsedIfActive(session, paid)
		}
		r.announceStatusChange(settled)
	}
	// Depois do skill_test_batch_updated e da lista nova de status: o teste do atordoamento.
	r.sendAutomaticTests(stunTests, uuid.Nil)
	r.announceChainNews(chains)
	return true
}

// fixSkillTestStunViewersLocked fixa os leitores dos testes do atordoamento (Consequence.Stun) que
// o comando acabou de rolar — pelo Atordoado resultante, achado nas gravações da mudança — no
// teste vivo da sessão e copia para o retrato do lote. Devolve os testes do retrato, para o
// automatic_tests. O chamador segura r.mu (escrita).
func (r *Room) fixSkillTestStunViewersLocked(
	session *matchsession.MatchSession, snap *skilltest.Batch, writes []statuseffect.Write,
) []*skilltest.Check {
	var live *skilltest.Batch
	for _, b := range session.SkillTestBatches() {
		if b.ID == snap.ID {
			live = b
			break
		}
	}
	effects := make(map[uuid.UUID]statuseffect.Effect, len(writes))
	for _, w := range writes {
		effects[w.Effect.ID] = w.Effect
	}
	now := r.now().Truncate(time.Microsecond)
	var out []*skilltest.Check
	for i, c := range snap.Checks {
		if c.Consequence == nil || c.Consequence.Stun == nil || c.Consequence.Stun.ViewersFixed {
			continue
		}
		var src *skilltest.Check
		if live != nil && i < len(live.Checks) && live.Checks[i].ID == c.ID &&
			live.Checks[i].Consequence != nil && live.Checks[i].Consequence.Stun != nil {
			src = live.Checks[i].Consequence.Stun
		}
		if src == nil {
			src = c.Consequence.Stun
		}
		r.fixAutomaticViewersLocked(src, effects, now)
		c.Consequence.Stun.Viewers = slices.Clone(src.Viewers)
		c.Consequence.Stun.ViewersFixed = true
		out = append(out, c.Consequence.Stun)
	}
	return out
}

// skillTestRun ajusta o runSkillTestChange de um comando.
type skillTestRun struct {
	check elapsedCheck
	// Só a rolagem pode concorrer com o fechamento. Os comandos do mestre
	// já passam por masterTurnMu.
	rollID uuid.UUID
	// onlyCheck, se não Nil, limita os jogadores que recebem o lote aos leitores desse teste (a
	// decisão de troca muda só ele; o mestre recebe sempre).
	onlyCheck uuid.UUID
	// afterLocked roda na mesma seção crítica, depois que o retrato do lote já está nas
	// gravações pendentes da sala.
	afterLocked func(*matchsession.MatchSession)
}

// grantSkillTestViewersLocked dá a cada teste do lote novo os seus leitores (D3, testViewersLocked —
// a mesma regra da corrente), com GrantedAt = now: modo secreto, ninguém; "Público" desligado, só o dono (um PC; o NPC não tem jogador);
// ligado, o dono e cada jogador da sessão (conectado ou não) que enxerga o personagem agora. O
// mestre nunca é linha. Faz parte da criação: a Version não sobe. O retrato devolvido é refeito
// com os leitores. Os leitores são tomados DEPOIS da consequência do próprio pedido (o caso de uso
// já aplicou a falha dos testes resolvidos nele): se essa falha põe um Escondido, "quem enxerga
// naquele instante" já é o de depois dela. O chamador segura r.mu (escrita).
func (r *Room) grantSkillTestViewersLocked(s *matchsession.MatchSession, change *appmatch.SkillTestChange, now time.Time) {
	var live *skilltest.Batch
	for _, b := range s.SkillTestBatches() {
		if b.ID == change.Batch.ID {
			live = b
			break
		}
	}
	if live == nil || live.Display == skilltest.DisplaySecret {
		return
	}
	players := r.sortedPlayersLocked()
	for _, c := range live.Checks {
		// A mesma regra por teste da corrente (testViewersLocked).
		c.Viewers = r.testViewersLocked(c.CharacterID, live.Display, live.Public, players, now)
	}
	change.Batch = live.Clone()
}

// ─── projeção ───────────────────────────────────────────────────────────────

type skillTestDelivery struct {
	client *Client
	msg    Message
}

// skillTestDeliveriesLocked monta o skill_test_batch_updated de cada conectado que recebe o
// lote: o mestre primeiro, depois cada leitor de algum teste, na ordem em que aparecem. Quem não
// lê teste nenhum não recebe nada. O chamador segura r.mu.
//
// onlyCheck, se não Nil, restringe os jogadores aos leitores desse teste.
func (r *Room) skillTestDeliveriesLocked(b *skilltest.Batch, onlyCheck uuid.UUID) []skillTestDelivery {
	var out []skillTestDelivery
	if c, ok := r.clients[r.masterUUID]; ok {
		out = append(out, skillTestDelivery{c, NewServerMessage(MsgTypeSkillTestBatchUpdated,
			SkillTestBatchUpdatedPayload{Batch: skilltestwire.MasterBatchOf(b)})})
	}
	seen := map[uuid.UUID]bool{}
	for _, chk := range b.Checks {
		if onlyCheck != uuid.Nil && chk.ID != onlyCheck {
			continue
		}
		for _, v := range chk.Viewers {
			pid := v.PlayerID
			if seen[pid] || pid == r.masterUUID {
				continue
			}
			seen[pid] = true
			c, ok := r.clients[pid]
			if !ok {
				continue
			}
			view, ok := r.playerSkillTestBatchLocked(b, pid)
			if !ok {
				continue
			}
			out = append(out, skillTestDelivery{c, NewServerMessage(MsgTypeSkillTestBatchUpdated,
				SkillTestBatchUpdatedPayload{Batch: view})})
		}
	}
	return out
}

// playerSkillTestBatchLocked é o lote como pid o vê: só os testes de que ele é leitor, cada um
// por skilltest.ViewFor. false = nenhum teste (não se manda nada). O chamador segura r.mu.
func (r *Room) playerSkillTestBatchLocked(b *skilltest.Batch, pid uuid.UUID) (PlayerSkillTestBatchPayload, bool) {
	out := skilltestwire.PlayerBatchHeader(b)
	owners := map[string]uuid.UUID{}
	if r.session != nil {
		owners = r.session.GetCharToPlayer()
	}
	for _, c := range b.Checks {
		if !slices.ContainsFunc(c.Viewers, func(v skilltest.Viewer) bool { return v.PlayerID == pid }) {
			continue
		}
		v, ok := skilltest.ViewFor(c, b.Display, owners[c.CharacterID.String()] == pid)
		if !ok {
			continue
		}
		var kinds []string
		if v.AutoFailed {
			kinds = r.visibleKindsLocked(c.CharacterID, pid, v.AutoFailKinds)
		}
		out.Tests = append(out.Tests, skilltestwire.PlayerTestOf(v, kinds))
	}
	return out, len(out.Tests) > 0
}

// visibleKindsLocked filtra kinds pelos efeitos do personagem que pid vê (statuseffect.Listed,
// a mesma regra da projeção dos status). Nunca nil: vazio = um status que ele não conhece (L8).
// O chamador segura r.mu.
func (r *Room) visibleKindsLocked(charID, pid uuid.UUID, kinds []statuseffect.Kind) []string {
	out := []string{}
	if r.session == nil {
		return out
	}
	subject, pcPublic := r.statusSubjectLocked(charID)
	viewer := statuseffect.Viewer{UserID: pid}
	effects := r.session.StatusEffectsOf(charID)
	for _, k := range kinds {
		for _, e := range effects {
			if e.Kind == k && statuseffect.Listed(e, viewer, subject, pcPublic) {
				out = append(out, string(k))
				break
			}
		}
	}
	return out
}

// ─── gravação ───────────────────────────────────────────────────────────────

// keepNewestSkillTest guarda b em m, a não ser que m já tenha um retrato mais novo do lote (D4).
func keepNewestSkillTest(m map[uuid.UUID]skilltest.Batch, b skilltest.Batch) map[uuid.UUID]skilltest.Batch {
	if m == nil {
		m = map[uuid.UUID]skilltest.Batch{}
	}
	if cur, ok := m[b.ID]; ok && cur.Version > b.Version {
		return m
	}
	m[b.ID] = b
	return m
}

// orderedSkillTests é m em ordem estável (criação, depois id).
func orderedSkillTests(m map[uuid.UUID]skilltest.Batch) []skilltest.Batch {
	if len(m) == 0 {
		return nil
	}
	out := make([]skilltest.Batch, 0, len(m))
	for _, b := range m {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	return out
}

// closingSkillTestLocked só faz esperar uma rolagem fora de turno que
// depende de um fechamento. Se B já abriu, a rolagem vai com B e pode seguir.
// O chamador segura r.mu para escrita e refaz a consulta após esperar.
func (r *Room) closingSkillTestLocked(testID uuid.UUID) <-chan struct{} {
	if testID == uuid.Nil || len(r.pendingTurns) == 0 || r.session == nil || r.openTurnIDLocked() != uuid.Nil {
		return nil
	}
	for _, b := range r.session.SkillTestBatches() {
		check := b.Check(testID)
		if check == nil {
			continue
		}
		for _, w := range r.pendingTurns {
			if !w.affectsSkillTest(b.ID, check.CharacterID) {
				continue
			}
			if w.skillTestsTaken == nil {
				w.skillTestsTaken = make(chan struct{})
			}
			return w.skillTestsTaken
		}
	}
	return nil
}

func (w *turnWrites) affectsSkillTest(batchID, characterID uuid.UUID) bool {
	if _, ok := w.skillTests[batchID]; ok {
		return true
	}
	for _, b := range w.skillTests {
		for _, c := range b.Checks {
			if c.CharacterID == characterID && c.Consequence != nil {
				return true
			}
		}
	}
	return false
}

// holdSkillTestWriteLocked guarda o retrato do lote pela regra da casa e diz se ele deve ser
// gravado já: turno aberto → turnWrites.skillTests (com o fechamento); fora de turno →
// unwrittenSkillTests, e o chamador, sem r.mu, chama flushSkillTests. Nos dois
// mapas fica o retrato de maior Version. O chamador segura r.mu (escrita).
func (r *Room) holdSkillTestWriteLocked(b skilltest.Batch) (flushNow bool) {
	if turnID := r.openTurnIDLocked(); turnID != uuid.Nil {
		w := r.turnWritesLocked(turnID)
		w.skillTests = keepNewestSkillTest(w.skillTests, b)
		return false
	}
	r.unwrittenSkillTests = keepNewestSkillTest(r.unwrittenSkillTests, b)
	return true
}

// flushSkillTests tenta gravar fora de turno. O chamador não segura nenhuma trava.
func (r *Room) flushSkillTests() {
	r.clockPersistMu.Lock()
	defer r.clockPersistMu.Unlock()
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.flushSkillTestsLocked()
}

// flushSkillTestsLocked grava os lotes, efeitos, barras e cobranças numa só
// transação. Sem gravador para o conjunto ou em caso de falha, tudo fica
// pendente. O chamador segura clockPersistMu → persistMu, sem r.mu.
func (r *Room) flushSkillTestsLocked() {
	// O fim da partida espera por persistMu. O preparo das linhas de cena
	// e round e a gravação do teste compartilham um único prazo.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if !r.chargeRoundRowsReadyContext(ctx) {
		return
	}
	r.mu.RLock()
	var rewind *clock.Snapshot
	if len(r.unwrittenAutomatic.Refunded) > 0 {
		// Só o retrato do relógio pode baixar a marca. Depois da espera,
		// copie-o junto da devolução, sem antecipar as escritas do turno.
		if r.deps.ClockRepo == nil || r.session == nil || r.chargeNeedsRoundRowsLocked() {
			r.mu.RUnlock()
			return
		}
		// Se o mesmo comando fechou turno e round, a marca já inclui
		// o segundo que só o fechamento pode gravar. Ele leva tudo.
		for _, turn := range r.pendingTurns {
			if !turn.chargeAuto.Empty() {
				r.mu.RUnlock()
				return
			}
		}
		snap := r.clockSnapshotForWriteLocked(r.session)
		rewind = &snap
	} else if r.deps.SkillTestRepo == nil {
		r.mu.RUnlock()
		return
	}
	w, sheets := r.pendingWritesLocked(true)
	r.mu.RUnlock()
	if len(w.SkillTests) == 0 && len(w.StatusEffects) == 0 && len(w.StatusBars) == 0 && w.Automatic.Empty() {
		return
	}
	var err error
	if rewind != nil {
		err = r.deps.ClockRepo.Save(ctx, r.matchUUID, *rewind, nil, w)
	} else {
		err = r.deps.SkillTestRepo.Write(ctx, w.SkillTests, w.StatusEffects, w.StatusBars, w.Automatic)
	}
	if err != nil {
		log.Printf("gravação de testes de perícia FALHOU na partida %s — %d lote(s), %d gravação(ões) de status e o HP "+
			"de %d ficha(s) continuam pendentes e vão na próxima gravação ou no próximo fechamento de turno: %v",
			r.matchUUID, len(w.SkillTests), len(w.StatusEffects), len(w.StatusBars), err)
		return
	}
	r.mu.Lock()
	r.forgetRoundCloseWritesLocked(w, sheets)
	r.mu.Unlock()
}

// skillTestsToWriteLocked é o que um fechamento de turno grava dos lotes: os pendentes de uma
// gravação anterior e os do turno, o retrato mais novo de cada um. O chamador segura persistMu e
// r.mu (escrita).
func (r *Room) skillTestsToWriteLocked(inTurn map[uuid.UUID]skilltest.Batch) []skilltest.Batch {
	var all map[uuid.UUID]skilltest.Batch
	for _, b := range r.unwrittenSkillTests {
		all = keepNewestSkillTest(all, b)
	}
	for _, b := range inTurn {
		all = keepNewestSkillTest(all, b)
	}
	return orderedSkillTests(all)
}

// keepSkillTestsUnwrittenLocked devolve aos pendentes os lotes de um fechamento que falhou (o de
// maior Version vence). O chamador segura persistMu e r.mu (escrita).
func (r *Room) keepSkillTestsUnwrittenLocked(inTurn map[uuid.UUID]skilltest.Batch) {
	for _, b := range inTurn {
		r.unwrittenSkillTests = keepNewestSkillTest(r.unwrittenSkillTests, b)
	}
}

// forgetSkillTestsWrittenLocked descarta as versões já cobertas pela gravação.
// Uma mudança posterior fica pendente. O chamador segura persistMu e r.mu (escrita).
func (r *Room) forgetSkillTestsWrittenLocked(written []skilltest.Batch) {
	for _, b := range written {
		if cur, ok := r.unwrittenSkillTests[b.ID]; ok && cur.Version <= b.Version {
			delete(r.unwrittenSkillTests, b.ID)
		}
	}
}

// chargeRoundRowsReady garante, antes de um flush que leva a cobrança pendente, as linhas de cena
// e round que as canceladas dela referenciam (N-2; a guarda que o writeCancelledAction tinha). As
// canceladas apontam o round que fechou (closedIn): se ele não é linha, o fim dele está em
// unwrittenRoundEnds, e ensureSceneAndRoundRows o grava junto do par ativo. false = a gravação
// falhou e tudo fica pendente (a FK barraria o flush inteiro). Os gravadores de round, de turno e
// o end_match já garantem os rounds antes da cobrança.
//
// O chamador segura persistMu e NÃO segura r.mu.
func (r *Room) chargeRoundRowsReady() bool {
	return r.chargeRoundRowsReadyContext(context.Background())
}

// O chamador segura r.mu. A mesma condição vale antes de preparar as
// linhas e na cópia da cobrança para o relógio.
func (r *Room) chargeNeedsRoundRowsLocked() bool {
	return len(r.unwrittenAutomatic.CancelledActions) > 0 && r.session != nil &&
		(len(r.unwrittenRoundEnds) > 0 || !r.session.IsRoundPersisted())
}

func (r *Room) chargeRoundRowsReadyContext(ctx context.Context) bool {
	r.mu.RLock()
	sess := r.session
	need := r.chargeNeedsRoundRowsLocked()
	var sc *sceneentity.Scene
	var rd *roundentity.Round
	if need {
		sc, rd = snapshotSceneAndRound(sess.GetActiveScene(), sess.GetActiveRound())
	}
	r.mu.RUnlock()
	if !need {
		return true
	}
	if !r.ensureSceneAndRoundRowsContext(ctx, sess, sc, rd, "charge flush") {
		log.Printf("gravação da cobrança ADIADA na partida %s: cena/round das canceladas não gravados; tudo continua pendente",
			r.matchUUID)
		return false
	}
	return true
}
