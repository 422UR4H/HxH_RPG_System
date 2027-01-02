package game

import (
	"encoding/json"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// Os comandos do mestre sobre a corrente de testes (spec fase 2, §5.5): editar e tirar a
// qualquer momento, acrescentar e reordenar só no turno aberto. Cada um muda a sessão sob o
// r.mu (caso de uso, sem I/O) e o que a mudança causou passa por applyChainHappeningLocked, o
// único caminho que anuncia uma corrente (status da Guarda, leitores, action_chain_updated).

const forbiddenChainSentence = "Só o mestre mexe na corrente."

func (r *Room) refuseChain(client *Client, err error) {
	client.SendMessage(NewErrorMessage(skillTestErrorCode(err),
		errorTextOr(err, "Não foi possível mexer na corrente.")))
}

// chainEditOf lê os campos de edição comuns ao edit_chain_test e ao add_chain_test.
func chainEditOf(
	diff *SkillTestDifficultyPayload, bias, mod *int, display *string, public *bool,
) (matchsession.ChainTestEdit, error) {
	e := matchsession.ChainTestEdit{Bias: bias, Modifier: mod, Public: public}
	var err error
	if e.Difficulty, err = difficultyOf(diff); err != nil {
		return e, err
	}
	if display != nil {
		d := skilltest.DisplayMode(*display)
		e.Display = &d
	}
	return e, nil
}

func (r *Room) handleEditChainTest(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", forbiddenChainSentence))
		return
	}
	var p EditChainTestPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.TestID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi a edição do teste da corrente."))
		return
	}
	e, err := chainEditOf(p.Difficulty, p.Bias, p.Modifier, p.DisplayMode, p.Public)
	if err != nil {
		r.refuseChain(client, err)
		return
	}
	if p.Subject != nil {
		sub, err := subjectOf(*p.Subject)
		if err != nil {
			r.refuseChain(client, err)
			return
		}
		e.Subject = &sub
	}
	e.ChargePoints = p.ChargePoints
	if p.Breaks != nil {
		b := matchsession.BreaksMark(*p.Breaks)
		e.Breaks = &b
	}
	r.runChainCommand(client, nil, func(s *matchsession.MatchSession) (appmatch.ChainChange, error) {
		return r.deps.ChainTestsUC.Edit(s, r.masterUUID, client.userUUID, p.TestID, e)
	})
}

func (r *Room) handleRemoveChainTest(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", forbiddenChainSentence))
		return
	}
	var p RemoveChainTestPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.TestID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para tirar o teste da corrente."))
		return
	}
	r.runChainCommand(client, nil, func(s *matchsession.MatchSession) (appmatch.ChainChange, error) {
		return r.deps.ChainTestsUC.Remove(s, r.masterUUID, client.userUUID, p.TestID)
	})
}

func (r *Room) handleAddChainTest(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", forbiddenChainSentence))
		return
	}
	var p AddChainTestPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.ActionID == uuid.Nil || p.Position == nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para acrescentar o teste à corrente."))
		return
	}
	subject, err := subjectOf(p.Subject)
	if err != nil {
		r.refuseChain(client, err)
		return
	}
	e, err := chainEditOf(p.Difficulty, p.Bias, p.Modifier, p.DisplayMode, p.Public)
	if err != nil {
		r.refuseChain(client, err)
		return
	}
	e.ChargePoints = p.ChargePoints
	if p.Against != nil {
		e.Against = *p.Against
	}
	position := *p.Position
	var check elapsedCheck
	if e.Against != uuid.Nil {
		check = func(s *matchsession.MatchSession, _ time.Time) error {
			return s.ValidateChainTestAddition(p.ActionID, subject, position, e)
		}
	}
	r.runChainCommand(client, check, func(s *matchsession.MatchSession) (appmatch.ChainChange, error) {
		return r.deps.ChainTestsUC.Add(s, r.masterUUID, client.userUUID, p.ActionID, subject, position, e)
	})
}

func (r *Room) handleReorderChain(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", forbiddenChainSentence))
		return
	}
	var p ReorderChainPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.ActionID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para reordenar a corrente."))
		return
	}
	order := make([]skilltest.Step, 0, len(p.Order))
	for _, st := range p.Order {
		step := skilltest.Step{Kind: skilltest.StepKind(st.Kind)}
		switch step.Kind {
		case skilltest.StepTest:
			if st.TestID == nil || *st.TestID == uuid.Nil {
				client.SendMessage(NewErrorMessage("invalid_payload", "Um passo de teste precisa dizer qual é o teste."))
				return
			}
			step.TestID = *st.TestID
		case skilltest.StepMove, skilltest.StepAttack, skilltest.StepInteract, skilltest.StepReaction:
		default:
			client.SendMessage(NewErrorMessage("invalid_payload", "Esse passo da corrente não existe."))
			return
		}
		order = append(order, step)
	}
	r.runChainCommand(client, nil, func(s *matchsession.MatchSession) (appmatch.ChainChange, error) {
		return r.deps.ChainTestsUC.Reorder(s, r.masterUUID, client.userUUID, p.ActionID, order)
	})
}

// runChainCommand roda o comando sob r.mu (a sessão não tem trava própria) e aplica o que a
// mudança causou pelo caminho único (applyChainHappeningLocked): a Guarda aberta, os leitores
// (só o teste novo ganha leitores; os de antes ficam, ViewersFixed) e o action_chain_updated de
// cada destinatário. Uma ação só de teste negada vai a cancelled_actions como um cancelamento do
// mestre. Com turno aberto o mestre recebe a resolução refeita (o resolvedor lê o ChainEffect).
// Sem a trava: grava o cancelamento, avisa o cancelamento, depois a corrente e os status.
func (r *Room) runChainCommand(
	client *Client, check elapsedCheck, op func(*matchsession.MatchSession) (appmatch.ChainChange, error),
) {
	if r.deps.ChainTestsUC == nil {
		client.SendMessage(NewErrorMessage("game_error", "Os testes não estão disponíveis nesta partida."))
		return
	}
	r.mu.Lock()
	session := r.session
	if session == nil {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	}
	paid, err := r.chargeBeforeChangeLocked(session, check)
	if err != nil {
		r.mu.Unlock()
		r.refuseChain(client, err)
		return
	}
	// Quem lia cada corrente antes da mudança também é avisado (o teste tirado some da tela dele).
	prev := r.chainReadersLocked()
	change, err := op(session)
	if err != nil {
		r.mu.Unlock()
		r.finishElapsed(session, paid)
		r.refuseChain(client, err)
		return
	}
	h := change.Happening
	var actionID uuid.UUID
	if change.Chain != nil {
		actionID = change.Chain.ActionID
		h.Chains = append(h.Chains, actionID)
	}

	var cancelWrites []*cancelledWrite
	var deniedID, deniedOwner uuid.UUID
	if change.Denied != nil {
		// Como o cancelar do mestre: sai da fila, vai a cancelled_actions (turno aberto: retido
		// para o fechamento; fora de turno: gravado antes do aviso).
		r.clearClockMergeLocked() // um cancelamento fecha a janela de fusão do relógio
		if w := r.holdDeniedActionLocked(change.Denied, client.userUUID); w != nil {
			cancelWrites = append(cancelWrites, w)
		}
		deniedID = change.Denied.GetID()
		deniedOwner = session.GetCharToPlayer()[change.Denied.GetActorID().String()]
	}

	news := r.applyChainHappeningReadersLocked(h, nil, prev)
	news = news.merge(r.drainChainHappeningLocked())
	// A corrente que saiu inteira da sessão ainda é avisada: ao mestre, vazia, e a quem a lia, na
	// forma "sumiu" (tests: [] e steps: []).
	if change.Denied == nil && change.Chain != nil && session.Chain(actionID) == nil {
		news.deliveries = append(news.deliveries, r.chainDeliveryLocked(change.Chain, prev[actionID], true)...)
	}

	// A ação que continua na fila pode ter mudado a conta (tirar um teste): o mestre a recebe
	// re-descrita. Com turno aberto a resolução é refeita (o resolvedor lê o ChainEffect).
	var requeued uuid.UUID
	var res *domainservice.TurnResolution
	var resAge uint64
	var turnID uuid.UUID
	if change.Denied == nil && change.Chain != nil {
		if a, inOpen := r.chainActionLocked(actionID); a != nil && inOpen {
			res = session.ResolveOpenTurn()
			resAge = r.stampResolutionLocked()
			turnID = session.CurrentTurnID()
			if a.Feint != nil {
				requeued = session.OpenFeintSuccessor()
			}
		} else if a != nil {
			requeued = a.GetID()
		}
	}
	// Notificar o dono da ação negada: o ator, se tem jogador que não é o mestre.
	var ownerClient *Client
	if deniedOwner != uuid.Nil && deniedOwner != r.masterUUID {
		ownerClient = r.clients[deniedOwner]
	}
	r.mu.Unlock()
	paid.beforeChains(&news)
	r.finishElapsed(session, paid)

	// Fora de turno o cancelamento é gravado antes de avisar, como o cancel_action.
	for _, w := range cancelWrites {
		r.writeCancelledAction(w)
	}
	if deniedID != uuid.Nil {
		msg := NewServerMessage(MsgTypeActionCancelled, ActionCancelledPayload{ActionID: deniedID, Denied: true})
		r.sendToMaster(msg)
		if ownerClient != nil {
			ownerClient.SendMessage(msg)
		}
		r.broadcastBars(session)
	}
	r.announceChainNews(news)
	if requeued != uuid.Nil {
		r.announceQueued(requeued)
		r.broadcastBars(session)
	}
	r.publishResolution(turnID, res, resAge)
}
