package game

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"sort"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/statuswire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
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
		errors.Is(err, skilltest.ErrInvalidSubject),
		errors.Is(err, skilltest.ErrInvalidDisplayMode):
		return "skill_test_invalid"
	case errors.Is(err, matchsession.ErrSkillTestNotFound):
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
			Alias: s.Alias, Visibility: s.Visibility,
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
			Dice: diceOf(p.Damage.Dice), Defendable: p.Damage.Defendable, HalfOnSuccess: p.Damage.HalfOnSuccess,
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
		// Quem lê cada teste nasce com o pedido (D3), no mesmo instante e na mesma seção crítica.
		r.grantSkillTestViewersLocked(s, &change, now)
		return change, nil
	}, skillTestRun{})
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
	}, skillTestRun{})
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
	}, skillTestRun{onlyCheck: p.TestID})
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
	}, skillTestRun{afterLocked: func(s *matchsession.MatchSession) {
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
			p.SkillTestBatches = append(p.SkillTestBatches, masterSkillTestBatchOf(b))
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
	session := r.session
	if session == nil {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return false
	}
	// O retrato de antes, ANTES do caso de uso: a falha pode aplicar um Escondido.
	before := r.statusBeforeLocked(session, nil)
	change, err := op(session, before.instant.at)
	if err != nil {
		r.mu.Unlock()
		r.refuseSkillTest(client, err)
		return false
	}
	settled := r.settleStatusChangeLocked(session, before, change.Status, statusUndo{allowed: false})
	// A gravação de fora de turno é uma só (flushSkillTests): lote, status e barras.
	flush := settled.flushNow
	settled.flushNow = false
	if r.holdSkillTestWriteLocked(change.Batch) {
		flush = true
	}
	deliveries := r.skillTestDeliveriesLocked(&change.Batch, opts.onlyCheck)
	if opts.afterLocked != nil {
		opts.afterLocked(session)
	}
	r.mu.Unlock()

	if flush {
		r.flushSkillTests()
	}
	for _, d := range deliveries {
		d.client.SendMessage(d.msg)
	}
	r.announceStatusChange(settled)
	return true
}

// skillTestRun ajusta o runSkillTestChange de um comando.
type skillTestRun struct {
	// onlyCheck, se não Nil, limita os jogadores que recebem o lote aos leitores desse teste (a
	// decisão de troca muda só ele; o mestre recebe sempre).
	onlyCheck uuid.UUID
	// afterLocked roda na mesma seção crítica, depois que o retrato do lote já está nas
	// gravações pendentes da sala.
	afterLocked func(*matchsession.MatchSession)
}

// grantSkillTestViewersLocked dá a cada teste do lote novo os seus leitores (D3), com GrantedAt =
// now: modo secreto, ninguém; "Público" desligado, só o dono (um PC; o NPC não tem jogador);
// ligado, o dono e cada jogador da sessão (conectado ou não) que enxerga o personagem agora. O
// mestre nunca é linha. Faz parte da criação: a Version não sobe. O retrato devolvido é refeito
// com os leitores. O chamador segura r.mu (escrita).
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
	players := s.PlayerIDs()
	sort.Slice(players, func(i, j int) bool { return players[i].String() < players[j].String() })
	owners := s.GetCharToPlayer()
	for _, c := range live.Checks {
		owner := owners[c.CharacterID.String()]
		var vs []skilltest.Viewer
		if owner != uuid.Nil && owner != r.masterUUID {
			vs = append(vs, skilltest.Viewer{PlayerID: owner, GrantedAt: now})
		}
		if live.Public {
			for _, pid := range players {
				if pid == r.masterUUID || pid == owner {
					continue
				}
				if r.seesCharacterLocked(pid, c.CharacterID) {
					vs = append(vs, skilltest.Viewer{PlayerID: pid, GrantedAt: now})
				}
			}
		}
		c.Viewers = vs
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
			SkillTestBatchUpdatedPayload{Batch: masterSkillTestBatchOf(b)})})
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
	out := PlayerSkillTestBatchPayload{
		ID: b.ID, DisplayMode: string(b.Display), CreatedAt: b.CreatedAt, ConcludedAt: b.ConcludedAt,
		Tests: []PlayerSkillTestPayload{},
	}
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
		t := PlayerSkillTestPayload{
			ID: v.ID, CharacterID: v.CharacterID, Subject: subjectPayloadOf(v.Subject),
			State: string(v.State), Producer: string(v.Producer),
			Difficulty: v.Difficulty, Total: v.Total, Dice: v.Dice,
			Critical: v.Critical, CriticalFailure: v.CriticalFailure, AutoFailed: v.AutoFailed,
			Passed: v.Passed, Margin: v.Margin,
		}
		if v.SwapTo != nil {
			s := subjectPayloadOf(*v.SwapTo)
			t.SwapTo = &s
		}
		if v.AutoFailed {
			kinds := r.visibleKindsLocked(c.CharacterID, pid, v.AutoFailKinds)
			t.AutoFailedBy = &kinds
		}
		out.Tests = append(out.Tests, t)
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

func subjectPayloadOf(s skilltest.Subject) SkillTestSubjectPayload {
	return SkillTestSubjectPayload{Skill: string(s.Skill), Attribute: string(s.Attribute), Face: string(s.Face)}
}

func sidesOf(dice []enum.DieSides) []int {
	if len(dice) == 0 {
		return nil
	}
	out := make([]int, 0, len(dice))
	for _, d := range dice {
		out = append(out, int(d))
	}
	return out
}

func outcomePayloadOf(o *service.RollOutcome) *SkillTestOutcomePayload {
	if o == nil {
		return nil
	}
	dice := append([]int{}, o.Dice...)
	return &SkillTestOutcomePayload{
		SkillValue: o.SkillValue, Dice: dice, Rolled: append([]int(nil), o.Rolled...), DiceTotal: o.DiceTotal,
		Bias: o.Bias, Modifier: o.Modifier, Passive: o.Passive, Total: o.Total,
		Critical: o.IsCritical, CriticalFailure: o.IsCriticalFailure, AutoFailed: o.AutoFailed,
	}
}

// draftPayloadOf é um status da falha de volta no formato do pedido (o inverso do draftOf).
func draftPayloadOf(d statuseffect.Draft) SkillTestFailureStatusPayload {
	p := SkillTestFailureStatusPayload{
		Kind: string(d.Kind), Sense: string(d.Sense), Aptitude: string(d.Aptitude), Alias: d.Alias,
	}
	in := d.Params
	p.Params = StatusEffectParamsPayload{
		Level: string(in.Level), Points: in.Points, HPPerRound: in.HPPerRound, Penalty: in.Penalty,
		Disadvantage: in.Disadvantage, Conduct: in.Conduct, Irresistible: in.Irresistible,
		ControllerID: in.ControllerID,
	}
	for _, dm := range in.Domains {
		p.Params.Domains = append(p.Params.Domains, string(dm))
	}
	if len(in.Injuries) > 0 {
		p.Params.Injuries = make(map[string]string, len(in.Injuries))
		for dm, l := range in.Injuries {
			p.Params.Injuries[string(dm)] = string(l)
		}
	}
	for _, f := range in.Faces {
		p.Params.Faces = append(p.Params.Faces, string(f))
	}
	if d.Audience != nil {
		v := statuswire.VisibilityOf(d.Audience)
		p.Visibility = &v
	}
	return p
}

// masterSkillTestBatchOf é o lote inteiro, como o mestre o vê.
func masterSkillTestBatchOf(b *skilltest.Batch) MasterSkillTestBatchPayload {
	out := MasterSkillTestBatchPayload{
		ID: b.ID, DisplayMode: string(b.Display), Public: b.Public, Passive: b.Passive,
		CreatedAt: b.CreatedAt, ConcludedAt: b.ConcludedAt, RollMissing: b.RollMissing,
		Tests: make([]MasterSkillTestPayload, 0, len(b.Checks)),
	}
	for _, c := range b.Checks {
		t := MasterSkillTestPayload{
			ID: c.ID, CharacterID: c.CharacterID, Subject: subjectPayloadOf(c.Subject),
			State: string(c.State), Producer: string(c.Producer),
			Difficulty: SkillTestDifficultyView{
				Value: c.Difficulty.Value, Dice: sidesOf(c.Difficulty.Dice),
				Rolled: append([]int(nil), c.Difficulty.Rolled...),
			},
			Bias: c.Condition.Bias, Modifier: c.Condition.Modifier,
			Outcome: outcomePayloadOf(c.Outcome), ResolvedAt: c.ResolvedAt,
		}
		if len(c.Failure.Statuses) > 0 || c.Failure.Damage != nil {
			fv := &SkillTestFailureView{}
			for _, d := range c.Failure.Statuses {
				fv.Statuses = append(fv.Statuses, draftPayloadOf(d))
			}
			if dm := c.Failure.Damage; dm != nil {
				fv.Damage = &SkillTestDamageView{
					Value: dm.Fixed, Dice: sidesOf(dm.Dice), Rolled: append([]int(nil), dm.Rolled...),
					Defendable: dm.Defendable, HalfOnSuccess: dm.HalfOnSuccess,
				}
			}
			t.Failure = fv
		}
		if c.SwapTo != nil {
			s := subjectPayloadOf(*c.SwapTo)
			t.SwapTo = &s
		}
		if c.Resolved() {
			passed := c.Passed()
			t.Passed = &passed
			if m, ok := c.Margin(); ok {
				t.Margin = &m
			}
		}
		if c.Outcome != nil && c.Outcome.AutoFailed {
			kinds := make([]string, 0, len(c.AutoFailKinds))
			for _, k := range c.AutoFailKinds {
				kinds = append(kinds, string(k))
			}
			t.AutoFailedBy = &kinds
		}
		if cons := c.Consequence; cons != nil {
			cp := &SkillTestConsequencePayload{Applied: append([]uuid.UUID(nil), cons.Applied...), Died: cons.Died}
			for _, k := range cons.Skipped {
				cp.Skipped = append(cp.Skipped, string(k))
			}
			if d := cons.Damage; d != nil {
				cp.Damage = &SkillTestDamageResultView{
					Raw: d.Raw, Defense: d.Defense, Final: d.Final, NewHP: d.NewHP,
					DefenseRoll: outcomePayloadOf(d.DefenseRoll),
				}
			}
			t.Consequence = cp
		}
		out.Tests = append(out.Tests, t)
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

// holdSkillTestWriteLocked guarda o retrato do lote pela regra da casa e diz se ele deve ser
// gravado já: turno aberto → turnWrites.skillTests (com o fechamento); fora de turno, com
// repositório → unwrittenSkillTests, e o chamador, sem r.mu, chama flushSkillTests. Nos dois
// mapas fica o retrato de maior Version. O chamador segura r.mu (escrita).
func (r *Room) holdSkillTestWriteLocked(b skilltest.Batch) (flushNow bool) {
	if turnID := r.openTurnIDLocked(); turnID != uuid.Nil {
		w := r.turnWritesLocked(turnID)
		w.skillTests = keepNewestSkillTest(w.skillTests, b)
		return false
	}
	if r.deps.SkillTestRepo == nil {
		return false
	}
	r.unwrittenSkillTests = keepNewestSkillTest(r.unwrittenSkillTests, b)
	return true
}

// flushSkillTests grava, fora de turno e numa chamada só (uma transação), os lotes pendentes, os
// efeitos de status pendentes e as barras das fichas de unwrittenSheets. persistMu é segurado da
// cópia ao descarte, como no flushStatusEffects: descarta o prefixo de status copiado, as fichas
// copiadas e cada lote copiado que ainda está pendente com a mesma Version (um mais novo que
// chegou depois fica). Uma falha vai para o log e tudo continua pendente. Sem SkillTestRepo, cai
// no flushStatusEffects.
//
// O chamador NÃO segura nenhuma trava.
func (r *Room) flushSkillTests() {
	if r.deps.SkillTestRepo == nil {
		r.flushStatusEffects()
		return
	}
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.Lock()
	batches := orderedSkillTests(r.unwrittenSkillTests)
	pending := append([]statuseffect.Write(nil), r.unwrittenStatusEffects...)
	sheets := make(map[uuid.UUID]*csSheet.CharacterSheet, len(r.unwrittenSheets))
	for id, sh := range r.unwrittenSheets {
		sheets[id] = sh
	}
	bars := statusBarsLocked(sheets)
	r.mu.Unlock()
	if len(batches) == 0 && len(pending) == 0 && len(bars) == 0 {
		return
	}
	if err := r.deps.SkillTestRepo.Write(context.Background(), batches, pending, bars); err != nil {
		log.Printf("gravação de testes de perícia FALHOU na partida %s — %d lote(s), %d gravação(ões) de status e o HP "+
			"de %d ficha(s) continuam pendentes e vão na próxima gravação ou no próximo fechamento de turno: %v",
			r.matchUUID, len(batches), len(pending), len(bars), err)
		return
	}
	r.mu.Lock()
	r.dropWrittenStatusEffectsLocked(len(pending))
	r.forgetSheetsWrittenLocked(sheets)
	r.forgetSkillTestsWrittenLocked(batches)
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

// forgetSkillTestsWrittenLocked tira dos pendentes cada lote gravado, só se o pendente ainda é o
// mesmo retrato (mesma Version). O chamador segura persistMu e r.mu (escrita).
func (r *Room) forgetSkillTestsWrittenLocked(written []skilltest.Batch) {
	for _, b := range written {
		if cur, ok := r.unwrittenSkillTests[b.ID]; ok && cur.Version == b.Version {
			delete(r.unwrittenSkillTests, b.ID)
		}
	}
}
