package game

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"log"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/statuswire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// errStatusPayload marca o que o fio trouxe malformado (enum desconhecido, ids vazios ou
// repetidos, modo de visibilidade inválido): vira invalid_payload. O tipo desconhecido não
// passa por aqui — é status_effect_invalid, como o domínio o diz.
var errStatusPayload = errtext.Sentence("Não entendi o pedido do efeito.")

// errStatusActionID recusa uma âncora (actionId) que não é a action do turno aberto nem uma
// reação dela — ou qualquer âncora sem turno aberto. É status_effect_invalid.
var errStatusActionID = errtext.Wrap(statuseffect.ErrInvalidParams,
	"Escolha a ação do turno aberto ou uma reação dela.")

// statusPayloadErr é uma recusa de payload com a frase que o mestre lê.
func statusPayloadErr(msg string) error {
	return errtext.Wrap(errStatusPayload, msg)
}

// statusEffectErrorCode traduz os erros dos três comandos para o código do fio.
func statusEffectErrorCode(err error) string {
	switch {
	case errors.Is(err, errStatusPayload):
		return "invalid_payload"
	case errors.Is(err, statuseffect.ErrUnknownKind),
		errors.Is(err, statuseffect.ErrInvalidParams),
		errors.Is(err, statuseffect.ErrInvalidAudience):
		return "status_effect_invalid"
	case errors.Is(err, statuseffect.ErrAlreadyApplied):
		return "status_effect_exists"
	case errors.Is(err, statuseffect.ErrNotFound):
		return "status_effect_not_found"
	case errors.Is(err, matchsession.ErrCharSheetNotFound):
		return "unknown_character"
	case errors.Is(err, appmatch.ErrNotMatchMaster):
		return "forbidden"
	case errors.Is(err, matchsession.ErrMatchEnded):
		return "match_already_ended"
	default:
		return "game_error"
	}
}

// statusEffectErrorText é a frase que o mestre lê para um erro dos comandos de status: a do
// próprio erro (todos os sentinelas que chegam aqui já são frases) ou, para o que não se conhece,
// uma genérica de status, com o motivo real no log.
func statusEffectErrorText(err error) string {
	return errorTextOr(err, "Não foi possível fazer essa mudança de status.")
}

// ─── fio → domínio ──────────────────────────────────────────────────────────

func paramsInputOf(p StatusEffectParamsPayload) (statuseffect.ParamsInput, error) {
	// by e difficultyDisplayMode passam crus: o domínio os confere (status_effect_invalid).
	in := statuseffect.ParamsInput{
		Points: p.Points, Intensity: p.Intensity, Penalty: p.Penalty,
		Cold:         statuswire.ColdIn(p.Cold),
		Disadvantage: p.Disadvantage, Conduct: p.Conduct, Irresistible: p.Irresistible,
		ControllerID: p.ControllerID, RestrainedBy: statuseffect.Restraint(p.By), HolderID: p.HolderID,
		DisplayMode: statuseffect.DifficultyDisplay(p.DifficultyDisplayMode),
	}
	// A saída do sentido e do Debilitado passa crua (o domínio confere); a reserva é só saída.
	in.Exit = statuseffect.Exit(p.Exit)
	in.RecoveryTest = statuswire.RecoveryTestIn(p.RecoveryTest)
	levels, ok := statuswire.InjuryLevelsIn(p.InjuryLevels)
	if !ok {
		return in, errtext.Wrap(statuseffect.ErrInvalidParams, "Só as partes marcadas têm níveis.")
	}
	in.InjuryLevels = levels
	// A CD chega como o mestre a mandou; quem rola é a sessão (rolled na entrada é ignorado).
	if dc := p.Difficulty; dc != nil {
		in.Difficulty = &statuseffect.DifficultyInput{Value: dc.Value, Dice: append([]int(nil), dc.Dice...)}
	}
	for _, s := range p.Domains {
		d, err := statuseffect.ParseDomain(s)
		if err != nil {
			return in, statusPayloadErr("Uma das ações bloqueadas não existe.")
		}
		in.Domains = append(in.Domains, d)
	}
	if p.Injuries != nil {
		in.Injuries = make(map[statuseffect.Domain]statuseffect.InjuryLevel, len(p.Injuries))
		for ds, ls := range p.Injuries {
			d, err := statuseffect.ParseDomain(ds)
			if err != nil {
				return in, statusPayloadErr("Uma das lesões fala de uma ação que não existe.")
			}
			l, err := statuseffect.ParseInjuryLevel(ls)
			if err != nil {
				return in, statusPayloadErr("A gravidade de uma lesão não existe.")
			}
			in.Injuries[d] = l
		}
	}
	if p.Level != "" {
		l, err := statuseffect.ParseSenseLevel(p.Level)
		if err != nil {
			return in, statusPayloadErr("A gravidade do sentido não existe.")
		}
		in.Level = l
	}
	for _, s := range p.Faces {
		f, err := statuseffect.ParseTouchFace(s)
		if err != nil {
			return in, statusPayloadErr("Uma das faces do Tato não existe.")
		}
		in.Faces = append(in.Faces, f)
	}
	return in, nil
}

// audienceOf traduz a visibilidade do fio: "default" = nil (padrão do tipo).
func audienceOf(v StatusEffectVisibilityPayload) (*statuseffect.Audience, error) {
	if v.Mode != "players" && len(v.PlayerIDs) > 0 {
		return nil, statusPayloadErr("Para escolher jogadores, marque a opção de jogadores específicos.")
	}
	switch v.Mode {
	case "default":
		return nil, nil
	case "public":
		return &statuseffect.Audience{Everyone: true}, nil
	case "owner":
		return &statuseffect.Audience{Owner: true}, nil
	case "players":
		return &statuseffect.Audience{Players: append([]uuid.UUID{}, v.PlayerIDs...)}, nil
	}
	return nil, statusPayloadErr("Essa forma de visibilidade não existe.")
}

func draftOf(p ApplyStatusEffectPayload) (statuseffect.Draft, error) {
	var d statuseffect.Draft
	k, err := statuseffect.ParseKind(p.Kind)
	if err != nil {
		return d, err
	}
	d.Kind = k
	if p.Alias != nil {
		d.Alias = *p.Alias
	}
	if p.Sense != "" {
		if d.Sense, err = statuseffect.ParseSense(p.Sense); err != nil {
			return d, statusPayloadErr("Esse sentido não existe.")
		}
	}
	if p.Aptitude != "" {
		if d.Aptitude, err = statuseffect.ParseAptitude(p.Aptitude); err != nil {
			return d, statusPayloadErr("Essa aptidão não existe.")
		}
	}
	if d.Params, err = paramsInputOf(p.Params); err != nil {
		return d, err
	}
	if p.Visibility != nil {
		if d.Audience, err = audienceOf(*p.Visibility); err != nil {
			return d, err
		}
	}
	if len(p.BringAlong) > 0 {
		d.BringAlong = make(map[statuseffect.Kind]bool, len(p.BringAlong))
		for ks, v := range p.BringAlong {
			k, err := statuseffect.ParseKind(ks)
			if err != nil {
				return d, err
			}
			d.BringAlong[k] = v
		}
	}
	return d, nil
}

func checkCharacterIDs(ids []uuid.UUID) error {
	if len(ids) == 0 {
		return statusPayloadErr("Escolha ao menos um personagem.")
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			return statusPayloadErr("Um dos personagens escolhidos não é válido.")
		}
		if _, dup := seen[id]; dup {
			return statusPayloadErr("Um personagem foi escolhido duas vezes.")
		}
		seen[id] = struct{}{}
	}
	return nil
}

func patchOf(p EditStatusEffectPayload) (statuseffect.Patch, error) {
	patch := statuseffect.Patch{Alias: p.Alias}
	if p.Params != nil {
		in, err := paramsInputOf(*p.Params)
		if err != nil {
			return patch, err
		}
		patch.Params = &in
	}
	if p.Visibility != nil {
		a, err := audienceOf(*p.Visibility)
		if err != nil {
			return patch, err
		}
		patch.SetAudience, patch.Audience = true, a
	}
	return patch, nil
}

// ─── os três braços ─────────────────────────────────────────────────────────

func (r *Room) refuseStatusEffect(client *Client, err error) {
	var exists *appmatch.StatusEffectExistsError
	if errors.As(err, &exists) {
		client.SendMessage(NewServerMessage(MsgTypeError, ErrorPayload{
			Code:         statusEffectErrorCode(err),
			Message:      statusEffectErrorText(err),
			CharacterIDs: exists.CharacterIDs,
		}))
		return
	}
	client.SendMessage(NewErrorMessage(statusEffectErrorCode(err), statusEffectErrorText(err)))
}

func (r *Room) handleApplyStatusEffect(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre pode fazer isso."))
		return
	}
	var p ApplyStatusEffectPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para aplicar o efeito."))
		return
	}
	if err := checkCharacterIDs(p.CharacterIDs); err != nil {
		r.refuseStatusEffect(client, err)
		return
	}
	draft, err := draftOf(p)
	if err != nil {
		r.refuseStatusEffect(client, err)
		return
	}
	in := appmatch.ApplyStatusEffectInput{
		CharacterIDs: p.CharacterIDs, Draft: draft,
		SetAlias: p.Alias != nil, SetAudience: p.Visibility != nil,
	}
	ready := func(s *matchsession.MatchSession) bool {
		for _, id := range in.CharacterIDs {
			if _, err := s.GetCharSheet(id); err != nil {
				return false
			}
		}
		if draft.Params.Difficulty != nil {
			return draft.Params.Difficulty.Validate() == nil
		}
		_, err := statuseffect.Normalize(draft.Kind, draft.Sense, draft.Aptitude, draft.Params)
		return err == nil && draft.Kind != statuseffect.KindDead
	}
	r.runStatusEffectChange(client, p.ActionID, ready, statusUndo{allowed: true}, func(s *matchsession.MatchSession, now time.Time) (appmatch.StatusEffectChange, error) {
		return r.deps.StatusEffectsUC.Apply(s, r.masterUUID, client.userUUID, in, now)
	})
}

func (r *Room) handleEditStatusEffect(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre pode fazer isso."))
		return
	}
	var p EditStatusEffectPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.StatusEffectID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para editar o efeito."))
		return
	}
	patch, err := patchOf(p)
	if err != nil {
		r.refuseStatusEffect(client, err)
		return
	}
	ready := func(s *matchsession.MatchSession) bool {
		e, ok := s.FindStatusEffect(p.StatusEffectID)
		if !ok || patch.Params == nil {
			return ok
		}
		if patch.Params.Difficulty != nil {
			return patch.Params.Difficulty.Validate() == nil
		}
		_, err := statuseffect.NormalizeEdit(e.Kind, e.Sense, e.Aptitude, *patch.Params)
		return err == nil
	}
	// A edição para intensidade 0 (E15) é uma remoção com o desconto, nunca o desfazer de uma
	// aplicação do mesmo turno: o mestre editou, não tirou.
	r.runStatusEffectChange(client, p.ActionID, ready, statusUndo{allowed: false}, func(s *matchsession.MatchSession, now time.Time) (appmatch.StatusEffectChange, error) {
		if patch.SetAudience {
			if e, ok := s.FindStatusEffect(p.StatusEffectID); ok && e.Kind == statuseffect.KindHidden {
				if _, active := s.CurrentStealth(e.CharacterID); active {
					return appmatch.StatusEffectChange{}, statusPayloadErr("Escolha os leitores na tentativa de Furtividade vigente.")
				}
			}
		}
		return r.deps.StatusEffectsUC.Edit(s, r.masterUUID, client.userUUID, p.StatusEffectID, patch, now)
	})
}

// handleRemoveStatusEffect remove um efeito. Com restoreCancelledActions, um efeito aplicado no
// próprio turno aberto é desfeito e o que ele tirou volta, revalidado (D3, giveBackLocked): as
// ações da fila que ele cancelou e as reações não abertas que ele trocou no turno; fora dessa
// janela a flag é ignorada — não há o que devolver.
//
// O inverso de aplicar um status no turno aberto é o desfazer com restoreCancelledActions
// (undoInTurnAppliesLocked + giveBackLocked, que chama RestoreCancelledByStatus e
// RestoreSwappedReactions). Um futuro ctrl+Z deve chamar este caminho, nunca escrever a sua
// própria reversão: a reversão revalida contra o estado de agora, sob r.mu, e recusa com motivo o
// que não cabe mais. Cobre: as gravações pendentes do efeito, as ações canceladas (lugar, edições,
// velocidades; o registro de cancelada some) e as reações trocadas (a mesma reação, as âncoras de
// volta; a barra que ela cobrou volta a ser coerente). Não cobre: a janela de fusão do relógio
// fechada pelo cancelamento (clearClockMergeLocked, inofensivo), o que a revalidação recusa (fica
// como o status deixou, a barra de uma reação recusada continua cobrada) e nada depois do
// fechamento.
func (r *Room) handleRemoveStatusEffect(client *Client, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre pode fazer isso."))
		return
	}
	var p RemoveStatusEffectPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.StatusEffectID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para remover o efeito."))
		return
	}
	ready := func(s *matchsession.MatchSession) bool {
		cur, ok := s.FindStatusEffect(p.StatusEffectID)
		return ok && (p.HP == nil || cur.Kind == statuseffect.KindDead)
	}
	r.runStatusEffectChange(client, p.ActionID, ready, statusUndo{allowed: true, restore: p.RestoreCancelledActions}, func(s *matchsession.MatchSession, _ time.Time) (appmatch.StatusEffectChange, error) {
		return r.deps.StatusEffectsUC.Remove(s, r.masterUUID, client.userUUID, p.StatusEffectID, p.HP)
	})
}

// runStatusEffectChange roda o caso de uso sob r.mu (a sessão não tem trava própria), carimba
// o evento de histórico de cada gravação (stampStatusEventsLocked), segura as gravações e, já
// sem a trava, manda a cada um a lista nova que ele vê. actionID (opcional) é a âncora do
// evento: precisa ser a action do turno aberto ou uma reação dela. restore é o
// restoreCancelledActions da remoção (giveBackLocked); false para aplicar e editar.
//
// O que vem depois do caso de uso (settleStatusChangeLocked + announceStatusChange) é o mesmo
// de uma mudança do sistema sem cliente (o fim da batalha, endBattleStatusEffectsLocked).
func (r *Room) runStatusEffectChange(
	client *Client, actionID *uuid.UUID, ready func(*matchsession.MatchSession) bool, undo statusUndo,
	op func(*matchsession.MatchSession, time.Time) (appmatch.StatusEffectChange, error),
) {
	if r.deps.StatusEffectsUC == nil {
		client.SendMessage(NewErrorMessage("game_error", "Os efeitos de status não estão disponíveis nesta partida."))
		return
	}
	r.mu.Lock()
	session := r.session
	if session == nil {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	}
	if actionID != nil && !session.IsOpenTurnAction(*actionID) {
		r.mu.Unlock()
		r.refuseStatusEffect(client, errStatusActionID)
		return
	}
	// Confira alvo e parâmetros sem rolar dados. A recusa continua a
	// cargo do caso de uso, inclusive quando a cobrança muda o efeito.
	var paid elapsedCharge
	if clk, real := session.Clock(), r.now(); clk.Running() && clk.Now(real).After(clk.ChargedThrough()) && ready(session) {
		paid = r.chargeElapsedLocked(session, real)
	}
	before := r.statusBeforeLocked(session, actionID)
	change, err := op(session, before.instant.at)
	if err != nil {
		// Uma falha pode já ter relido uma corrente: o que ela fez sai mesmo assim.
		chains := r.drainChainHappeningLocked()
		r.mu.Unlock()
		r.finishElapsed(session, paid)
		r.refuseStatusEffect(client, err)
		r.announceChainNews(chains)
		return
	}
	if len(change.Writes) == 0 && len(change.HP) == 0 && !change.HiddenChanged {
		// Nada mudou (um lote de aplicar em que todo efeito já existia): a sala fica calada.
		chains := r.drainChainHappeningLocked()
		r.mu.Unlock()
		r.finishElapsed(session, paid)
		r.announceChainNews(chains)
		return
	}
	settled := r.settleStatusChangeLocked(session, before, change, undo)
	// O status relê as correntes do personagem (rederiveForStatus): a Guarda aberta que uma
	// corrente acontecida põe ou tira, os leitores e o action_chain_updated, na mesma seção
	// crítica, anunciados depois da própria mudança.
	chains := r.drainChainHappeningLocked()
	r.mu.Unlock()
	r.finishElapsed(session, paid)
	r.announceStatusChange(settled)
	r.announceChainNews(chains)
}

// statusBefore é o retrato de logo antes de uma mudança de status, tirado sob r.mu antes de a
// sessão mudar.
type statusBefore struct {
	// pieces: quem vê cada peça. Um Escondido que entra, sai ou troca de lista tira ou devolve
	// peças (decisão do dono 6).
	pieces map[uuid.UUID]map[string]bool
	// instant: a hora, a âncora e, por jogador da sessão (conectado ou não), quem enxergava cada
	// personagem e para quem ele estava Escondido — o que o histórico carimba.
	instant statusInstant
	// queued: a fila que o mestre recebeu antes da mudança; a re-derivação dos status
	// (rederiveForStatus) pode mudar velocidades e anotações das ações na fila.
	queued map[uuid.UUID][]byte
}

// statusBeforeLocked tira o retrato de antes. O retrato é barato (peças × jogadores
// conectados) e precisa ser tirado antes da mudança. O chamador segura r.mu (escrita) e
// session não é nil.
func (r *Room) statusBeforeLocked(session *matchsession.MatchSession, actionID *uuid.UUID) statusBefore {
	return statusBefore{
		pieces: r.pieceSightLocked(),
		instant: statusInstant{
			at: r.now().Truncate(time.Microsecond), actionID: actionID,
			sight: r.sessionSightLocked(), hidden: r.sessionHiddenFromLocked(),
		},
		queued: r.queuedSnapshotLocked(session),
	}
}

// statusUndo diz se uma remoção pode desfazer um efeito aplicado no mesmo turno aberto. O
// mestre pode (allowed; restore é o restoreCancelledActions dele); o sistema nunca: uma saída
// do sistema é só uma remoção, gravada depois da aplicação, e nada volta.
type statusUndo struct {
	allowed, restore bool
}

// settledStatus é o que a seção crítica de uma mudança de status deixou para anunciar sem a
// trava (announceStatusChange).
type settledStatus struct {
	session      *matchsession.MatchSession
	change       appmatch.StatusEffectChange
	before       map[uuid.UUID]map[string]bool
	after        map[uuid.UUID]map[string]bool
	hpChanged    []matchsession.DamagedCharacter
	flushNow     bool
	cancelWrites []*cancelledWrite
	cancelled    []cancelledNotice
	back         givenBack
	followed     []uuid.UUID
	requeued     []ActionQueuedPayload
	turnID       uuid.UUID
	res          *domainservice.TurnResolution
	resAge       uint64
}

// settleStatusChangeLocked faz, na mesma seção crítica da mudança já aplicada na sessão, tudo o
// que vem depois dela: o desfazer no turno (só com undo.allowed), o carimbo dos eventos, as
// gravações seguras (holdStatusEffectWritesLocked), o que o conjunto novo recusa ou refaz, a
// fila re-derivada e a resolução do turno aberto. O chamador segura r.mu (escrita) e session
// não é nil.
func (r *Room) settleStatusChangeLocked(
	session *matchsession.MatchSession, before statusBefore, change appmatch.StatusEffectChange, undo statusUndo,
) settledStatus {
	// Remover desfaz a aplicação do mesmo turno enquanto nenhuma cobrança tiver gravado o efeito.
	var removed []statuseffect.Effect
	var undone map[uuid.UUID]bool
	if undo.allowed {
		removed = removedEffects(change.Writes)
		change.Writes, undone = r.undoInTurnAppliesLocked(change.Writes)
	}
	r.stampStatusEventsLocked(change.Writes, before.instant)
	// O HP que a mudança moveu (a volta do Morto) é gravado como o de um fechamento falho: fica
	// em unwrittenSheets e vai com a próxima gravação — fora de turno, o flushStatusEffects
	// logo abaixo, na mesma transação das gravações de status; dentro de um turno, o fechamento.
	out := settledStatus{session: session, before: before.pieces, hpChanged: change.HP}
	if r.openTurnIDLocked() != uuid.Nil {
		// Dentro de um turno, o HP vai com o fechamento dele (turnSheets: o relógio não o leva).
		r.markTurnSheetsUnwrittenLocked(out.hpChanged)
	} else {
		r.markSheetsUnwrittenLocked(out.hpChanged)
	}
	if change.HiddenChanged {
		out.after = r.pieceSightLocked()
		// Quem percebe cada NPC mudou: os cards de NPC seguem, antes de qualquer peça ou lista
		// que a mudança manda (announceStatusChange, depois da trava).
		r.refreshNPCCardsLocked()
	}
	out.flushNow = r.holdStatusEffectWritesLocked(change.Writes)
	// O conjunto novo vale já para o que está pendente (decisão 8): na mesma seção crítica.
	var turnTouched bool
	out.cancelWrites, out.cancelled, turnTouched = r.dropRefusedByStatusLocked(session, change.Characters, changedEffects(change.Writes))
	// O desfazer pedido devolve, na mesma seção crítica, o que o efeito desfeito cancelou (D3);
	// a remoção já saiu da sessão, então ele não recusa mais nada.
	if undo.allowed {
		out.back = r.giveBackLocked(removed, undone, undo.restore)
	}
	if len(out.back.actions) > 0 || len(out.back.reactions) > 0 {
		turnTouched = true
	}
	// Um HP novo muda a prévia do turno aberto (quem morre com o golpe).
	if len(out.hpChanged) > 0 && r.openTurnIDLocked() != uuid.Nil {
		turnTouched = true
	}
	// Uma reação refeita pelo status leva junto as âncoras presas a ela.
	out.followed = r.followAnchorsLocked()
	// O mesmo caminho de uma velocidade editada (edit_action): a ação da fila que a mudança
	// re-derivou volta ao mestre num action_queued, montado nesta seção crítica.
	out.requeued = r.requeuedLocked(session, change.Characters, before.queued)
	out.turnID = session.CurrentTurnID()
	if turnTouched {
		out.res = session.ResolveOpenTurn()
		out.resAge = r.stampResolutionLocked()
		// A resolução recalcula as correntes das reações com os status de agora.
		for i := range out.back.reactions {
			n := &out.back.reactions[i]
			n.masterChain = r.masterChainDeliveryLocked(n.master.ReactionID)
		}
	}
	out.change = change
	return out
}

// announceStatusChange grava (fora de turno) e anuncia o que settleStatusChangeLocked deixou.
// O chamador NÃO segura nenhuma trava.
func (r *Room) announceStatusChange(s settledStatus) {
	// Grava antes de avisar, como as master actions: o aviso é a barreira de quem espera a
	// gravação.
	if s.flushNow {
		r.flushStatusEffects()
	}
	// Depois da tentativa de gravação, como o dano do fechamento: o mestre e o dono.
	r.broadcastHpChanges(s.hpChanged)
	for _, w := range s.cancelWrites {
		r.writeCancelledAction(w)
	}
	if len(s.cancelled) > 0 {
		r.announceStatusCancelled(s.cancelled)
	}
	r.announceRestored(s.back)
	// A fila pode ter mudado de ordem: o mestre recebe a ação re-descrita, e a mesa, as barras.
	r.announceRequeued(s.requeued)
	if len(s.cancelled) > 0 || len(s.back.actions) > 0 || len(s.requeued) > 0 {
		r.broadcastBars(s.session)
	}
	// Uma reação do turno aberto pode ter sido refeita: o mestre recebe a resolução nova.
	r.publishResolution(s.turnID, s.res, s.resAge)
	if s.change.HiddenChanged {
		// A peça primeiro (piece_removed/piece_moved), depois as barras e os status de quem a
		// ganhou ou perdeu — a ordem que a névoa já segue quando uma peça anda.
		r.relayHiddenChange(s.before, s.after)
		// A peça que o mestre observa vê como o dono dela: um Escondido que muda muda a vista.
		r.pushMasterPieceView()
		r.syncSight()
	}
	// Sem Escondido, a visão não mudou: só os personagens tocados. Com ele, o syncSight acima
	// já cobriu quem ainda tem efeitos; este cobre o que acabou de ficar sem nenhum.
	r.syncStatusViews(append(append([]uuid.UUID(nil), s.change.Characters...), s.followed...))
}

// endBattleStatusEffectsLocked tira toda Guarda aberta da mesa no fim da batalha (spec §10,
// decisão do dono 2026-11-27), pelo mesmo caminho de uma remoção do mestre, sem âncora e sem
// desfazer (statusUndo zero). O round só passa de disputado a livre entre turnos. A aplicação
// no turno anterior foi para o fechamento dele e a saída é gravada antes do anúncio.
// Se não há o que tirar, devolve false. O chamador segura r.mu (escrita) com session não nil
// e anuncia com announceStatusChange depois de soltar a trava.
func (r *Room) endBattleStatusEffectsLocked(session *matchsession.MatchSession) (settledStatus, bool) {
	before := r.statusBeforeLocked(session, nil)
	chars, writes := session.EndBattleStatusEffects()
	if len(writes) == 0 {
		return settledStatus{}, false
	}
	change := appmatch.StatusEffectChange{Characters: chars, Writes: writes}
	return r.settleStatusChangeLocked(session, before, change, statusUndo{}), true
}

// queuedSnapshotLocked é o action_queued de cada ação da fila, serializado, como o mestre o
// teria agora. O chamador segura r.mu.
func (r *Room) queuedSnapshotLocked(session *matchsession.MatchSession) map[uuid.UUID][]byte {
	out := make(map[uuid.UUID][]byte)
	for _, a := range session.PendingActions() {
		if b, err := json.Marshal(r.newActionQueuedPayloadLocked(session, a)); err == nil {
			out[a.GetID()] = b
		}
	}
	return out
}

// requeuedLocked devolve o action_queued novo de cada ação da fila dos personagens tocados que
// já estava na fila antes da mudança e cuja descrição mudou (velocidade derivada, skills[],
// anotações de status). A cancelada não está mais na fila, a aberta saiu dela e a devolvida vai
// em action_restored: nenhuma delas entra aqui. Serve à mudança de status e às mecânicas do
// fluxo disputado (requeuedByLedgerLocked). O chamador segura r.mu (escrita).
func (r *Room) requeuedLocked(
	session *matchsession.MatchSession, chars []uuid.UUID, before map[uuid.UUID][]byte,
) []ActionQueuedPayload {
	var out []ActionQueuedPayload
	for _, a := range session.PendingActions() {
		if !slices.Contains(chars, a.GetActorID()) {
			continue
		}
		old, ok := before[a.GetID()]
		if !ok {
			continue
		}
		p := r.newActionQueuedPayloadLocked(session, a)
		if b, err := json.Marshal(p); err == nil && bytes.Equal(b, old) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// requeuedByLedgerLocked é o requeuedLocked das mecânicas do fluxo disputado (o bônus do
// repelir, a penalidade do aparar, a reserva da esquiva fechada): elas nascem no fechamento do
// turno, são gastas quando o dono age e caem no fim do round disputado, da batalha ou da cena, e
// em cada um desses momentos a sessão re-deriva as ações do dono na fila. Os personagens tocados
// são os que o comando já entregou (transitioned: TurnTransition.LedgerChanged) mais os que ficaram
// no acumulador da sessão (TakeLedgerChanged) — que é sempre esvaziado aqui, mesmo depois de um
// comando que falhou: o retrato before é de antes do comando, então o que mudou nele ainda
// aparece na comparação, e um conjunto deixado para o próximo comando chegaria com o retrato
// já mudado e não mandaria nada. Atenção: os comandos de hoje chamam este helper antes de olhar o
// erro, mas anunciam depois dele e voltam cedo num erro — um comando futuro que anote o ledger e
// depois falhe perderia a re-descrição ao mestre (o conjunto já foi esvaziado aqui). before é o
// queuedSnapshotLocked tirado antes do comando, na mesma seção crítica. O chamador segura r.mu
// (escrita) e session não é nil.
func (r *Room) requeuedByLedgerLocked(
	session *matchsession.MatchSession, before map[uuid.UUID][]byte, transitioned []uuid.UUID,
) []ActionQueuedPayload {
	chars := append(append([]uuid.UUID(nil), transitioned...), session.TakeLedgerChanged()...)
	if len(chars) == 0 {
		return nil
	}
	return r.requeuedLocked(session, chars, before)
}

// announceRequeued manda ao mestre, e só a ele, cada ação da fila re-descrita (action_queued).
// O jogador nunca vê a fila. As barras vão depois, por conta do chamador. Sem trava.
func (r *Room) announceRequeued(requeued []ActionQueuedPayload) {
	ids := make([]uuid.UUID, len(requeued))
	for i, q := range requeued {
		ids[i] = q.ActionID
	}
	r.announceQueued(ids...)
}

// announceQueued manda ao mestre o action_queued de cada ação que ainda está na fila, como ela
// está agora. Descrita e enfileirada sob a mesma trava: quem cancelou ou editou a ação nesse
// meio-tempo já avisou o mestre, e a descrição de antes a traria de volta ou desfaria a edição.
func (r *Room) announceQueued(ids ...uuid.UUID) {
	if len(ids) == 0 {
		return
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, id := range ids {
		r.sendQueuedLocked(id)
	}
}

// sendQueuedLocked é o announceQueued de uma ação, com r.mu já segura (leitura basta).
func (r *Room) sendQueuedLocked(id uuid.UUID) {
	master := r.clients[r.masterUUID]
	if master == nil || r.session == nil {
		return
	}
	for _, a := range r.session.PendingActions() {
		if a.GetID() == id {
			master.SendMessage(NewServerMessage(MsgTypeActionQueued, r.newActionQueuedPayloadLocked(r.session, a)))
			return
		}
	}
}

// statusInstant é o instante de uma mudança de status, como o histórico o carimba: a hora, a
// âncora pedida e o retrato de antes da mudança (sight: personagem → jogador → enxergava;
// hidden: personagem → jogador → efeito Escondido que o escondia dele).
type statusInstant struct {
	at       time.Time
	actionID *uuid.UUID
	sight    map[uuid.UUID]map[uuid.UUID]bool
	hidden   map[uuid.UUID]map[uuid.UUID]uuid.UUID
	// turnID e round, quando dados, são o turno e o round do evento no lugar do turno aberto e do
	// round ativo: a morte é do turno que FECHOU (recordDeathsLocked), e o round dele pode já
	// ter dado lugar ao sucessor no mesmo comando.
	turnID *uuid.UUID
	round  *roundentity.Round
	// keepActionID: a âncora de cada evento é a que ele já traz (o teste da corrente contra um
	// status, E12: a ação ou reação dona do teste), não actionID.
	keepActionID bool
	// noTurn: o evento não é de turno nenhum, nem do aberto — a cobrança de um comando de relógio
	// (causas clock e realTime) e a devolução de um recuo: não fazem parte do turno, que pode nunca
	// virar linha. Levam só o round (e a linha do livro).
	noTurn bool
}

// stampStatusEventsLocked completa o evento que o caso de uso pôs em cada gravação (só a
// mudança) com o que só a sala sabe: partida, cena, round, turno aberto, âncora, a lista de
// quem vê já resolvida, quem enxergava o personagem logo antes OU logo depois (mais o dono;
// o mestre nunca) e para quem ele estava Escondido. Sem cena ou round ativos o evento é
// descartado (não há onde pendurá-lo) e a gravação do efeito segue sem ele.
//
// O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) stampStatusEventsLocked(writes []statuseffect.Write, in statusInstant) {
	sc, rd := r.session.GetActiveScene(), r.session.GetActiveRound()
	if in.round != nil {
		rd = in.round
	}
	var turnID *uuid.UUID
	if in.turnID != nil {
		turnID = in.turnID
	} else if in.noTurn {
		// sem turno
	} else if id := r.openTurnIDLocked(); id != uuid.Nil {
		turnID = &id
	}
	owners := r.session.GetCharToPlayer()
	for i := range writes {
		ev := writes[i].Event
		if ev == nil {
			continue
		}
		e := writes[i].Effect
		if sc == nil || rd == nil {
			log.Printf("evento de status do efeito %s (%s) na partida %s fica fora do histórico: "+
				"a sessão não tem cena ou round ativos", e.ID, ev.Change, r.matchUUID)
			writes[i].Event = nil
			continue
		}
		charID := e.CharacterID
		owner := owners[charID.String()]
		subject, pcPublic := r.statusSubjectLocked(charID)
		ev.ID = uuid.New()
		ev.MatchID, ev.SceneID, ev.RoundID = r.session.GetMatchUUID(), sc.GetID(), rd.GetID()
		ev.TurnID = cloneUUIDPtr(turnID)
		if !in.keepActionID {
			ev.ActionID = cloneUUIDPtr(in.actionID)
		}
		ev.Listing = statuseffect.ResolveListing(r.session.PerceivedEffect(e), subject, pcPublic)
		ev.Views = r.sessionPlayerViewsLocked(owner, func(pid uuid.UUID) (masteraction.View, bool) {
			return masteraction.ViewFull, in.sight[charID][pid] || r.seesCharacterLocked(pid, charID)
		})
		if owner != r.masterUUID && owner != uuid.Nil {
			ev.Views[owner] = masteraction.ViewFull
		}
		ev.HiddenFrom = r.statusHiddenFromLocked(charID, owner, ev.Views, in.hidden[charID])
		ev.HolderViewers, ev.HolderHiddenBy = r.referenceReadersLocked(e.Params.HolderID)
		ev.ControllerViewers, ev.ControllerHiddenBy = r.referenceReadersLocked(e.Params.ControllerID)
		ev.HappenedAt = in.at
	}
}

// referenceReadersLocked fixa a percepção de quem segura ou controla, inclusive
// em mudanças manuais. A névoa não corta a referência, só o Escondido.
func (r *Room) referenceReadersLocked(id *uuid.UUID) ([]uuid.UUID, *uuid.UUID) {
	if id == nil {
		return nil, nil
	}
	readers := []uuid.UUID{}
	for _, pid := range r.sortedPlayersLocked() {
		if !r.hiddenFromLocked(pid, *id) {
			readers = append(readers, pid)
		}
	}
	if h, ok := r.hiddenRecordLocked(*id); ok {
		return readers, &h.Effect
	}
	return readers, nil
}

// statusHiddenFromLocked é o HiddenFrom de um evento: os jogadores da sessão (nunca o mestre
// nem o dono) que não estão em views e para quem o personagem estava Escondido logo depois da
// mudança — ou, se não mais, logo antes (a remoção do Escondido). nil quando ninguém.
//
// O chamador segura r.mu (leitura basta) e r.session não é nil.
func (r *Room) statusHiddenFromLocked(
	charID, owner uuid.UUID, views map[uuid.UUID]masteraction.View, before map[uuid.UUID]uuid.UUID,
) map[uuid.UUID]uuid.UUID {
	after := r.hiddenFromMapLocked(charID)
	var out map[uuid.UUID]uuid.UUID
	for _, pid := range r.session.PlayerIDs() {
		if pid == r.masterUUID || pid == owner {
			continue
		}
		if _, saw := views[pid]; saw {
			continue
		}
		hid, ok := after[pid]
		if !ok {
			hid, ok = before[pid]
		}
		if !ok {
			continue
		}
		if out == nil {
			out = make(map[uuid.UUID]uuid.UUID)
		}
		out[pid] = hid
	}
	return out
}

func cloneUUIDPtr(p *uuid.UUID) *uuid.UUID {
	if p == nil {
		return nil
	}
	id := *p
	return &id
}

// holdStatusEffectWritesLocked guarda as gravações de uma mudança e diz se elas devem ser
// escritas já (regra da casa: o que acontece dentro de um turno aberto só dura com o fechamento
// dele, spec §10).
//
//   - Turno aberto: vão para turnWrites.statusEffects e o persistClosedTurn as leva no
//     PersistTurnClose, na transação do turno — com ou sem StatusEffectRepo.
//   - Sem repositório de status, o lote guarda as próprias consequências.
//   - Fora de turno: entram no fim de unwrittenStatusEffects (atrás do que uma gravação
//     anterior não gravou) e o chamador, já sem r.mu, chama flushStatusEffects.
//
// O chamador segura r.mu (escrita).
func (r *Room) holdStatusEffectWritesLocked(ops []statuseffect.Write) (flushNow bool) {
	if len(ops) == 0 {
		return false
	}
	if turnID := r.openTurnIDLocked(); turnID != uuid.Nil {
		w := r.turnWritesLocked(turnID)
		w.statusEffects = append(w.statusEffects, ops...)
		return false
	}
	if r.deps.StatusEffectRepo == nil {
		return false
	}
	r.appendPendingEffectsLocked(ops)
	return true
}

// appendPendingEffectsLocked preserva a ordem entre o fechamento e as mudanças
// posteriores. O chamador segura r.mu para escrita.
func (r *Room) appendPendingEffectsLocked(ops []statuseffect.Write) {
	// Um turno que já fechou e ainda espera o banco é gravado depois destas: o que ele tem do
	// mesmo efeito é mais velho e deixa só o evento.
	r.preserveTurnEventsLocked(ops)
	r.unwrittenStatusEffects = append(r.unwrittenStatusEffects, ops...)
}

// flushStatusEffects grava, fora de turno, tudo o que está em unwrittenStatusEffects, numa
// chamada só e em ordem, com as barras das fichas de unwrittenSheets na mesma transação.
// persistMu é segurado da cópia até o descarte, o mesmo que o persistClosedTurn faz com a sua:
// os dois nunca correm juntos, e cada um descarta exatamente o prefixo que copiou (o que chegou
// depois da cópia fica para a próxima gravação). Uma falha é registrada no log e as gravações e
// as fichas continuam pendentes juntas: vão na próxima gravação fora de turno ou no próximo
// fechamento de turno (unwritten.go).
//
// O chamador NÃO segura nenhuma trava.
func (r *Room) flushStatusEffects() {
	if r.deps.StatusEffectRepo == nil {
		return
	}
	r.clockPersistMu.Lock()
	defer r.clockPersistMu.Unlock()
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	// Decidir sob a mesma trava da cópia. Uma rolagem pode ter chegado
	// enquanto o gravador de status esperava a transação anterior.
	if len(r.unwrittenSkillTests) > 0 || !r.unwrittenAutomatic.Empty() {
		r.mu.RUnlock()
		r.flushSkillTestsLocked()
		return
	}
	w, sheets := r.pendingWritesLocked(true)
	r.mu.RUnlock()
	pending, bars := w.StatusEffects, w.StatusBars
	if len(pending) == 0 && len(bars) == 0 {
		return
	}
	if err := r.deps.StatusEffectRepo.Write(context.Background(), pending, bars); err != nil {
		log.Printf("gravação de efeitos de status FALHOU na partida %s — %d gravação(ões) e as barras de %d ficha(s) "+
			"continuam pendentes e vão na próxima gravação ou no próximo fechamento de turno: %v",
			r.matchUUID, len(pending), len(bars), err)
		return
	}
	r.mu.Lock()
	r.forgetRoundCloseWritesLocked(w, sheets)
	r.mu.Unlock()
}

// dropWrittenStatusEffectsLocked descarta as n primeiras gravações pendentes, que uma gravação
// acabou de levar. O chamador segura persistMu e r.mu (escrita).
func (r *Room) dropWrittenStatusEffectsLocked(n int) {
	rest := r.unwrittenStatusEffects[n:]
	if len(rest) == 0 {
		r.unwrittenStatusEffects = nil
		return
	}
	r.unwrittenStatusEffects = append([]statuseffect.Write(nil), rest...)
}

// keepFailedTurnStatusEffectsLocked guarda as gravações de um turno cujo fechamento falhou,
// logo depois das n pendentes que aquele fechamento copiou e antes de qualquer uma que tenha
// chegado depois da cópia: a ordem em que aconteceram. O chamador segura persistMu e r.mu
// (escrita).
func (r *Room) keepFailedTurnStatusEffectsLocked(n int, inTurn []statuseffect.Write) {
	if len(inTurn) == 0 {
		return
	}
	out := make([]statuseffect.Write, 0, len(r.unwrittenStatusEffects)+len(inTurn))
	out = append(out, r.unwrittenStatusEffects[:n]...)
	out = append(out, inTurn...)
	out = append(out, r.unwrittenStatusEffects[n:]...)
	r.unwrittenStatusEffects = out
}

// ─── projeção ───────────────────────────────────────────────────────────────

// projectStatusEffectsLocked é a lista de efeitos de charID que pid vê. O mestre vê tudo, com
// a lista de quem vê; os demais, só o que a lista (ou o padrão do tipo) lhes dá, e só enquanto
// enxergam o personagem (seesCharacterLocked — o dono sempre enxerga o seu). known=false: este
// jogador não vê o personagem agora — não se manda nada nem se guarda nada (decisão do dono 4:
// ele fica com o último estado que viu).
//
// O chamador segura r.mu (leitura basta).
func (r *Room) projectStatusEffectsLocked(charID uuid.UUID, pid uuid.UUID, isMaster bool) (list []StatusEffectPayload, known bool) {
	session := r.session
	if session == nil {
		return nil, false
	}
	if !isMaster && !r.seesCharacterLocked(pid, charID) {
		return nil, false
	}
	subject, pcPublic := r.statusSubjectLocked(charID)
	viewer := statuseffect.Viewer{UserID: pid, IsMaster: isMaster}
	list = []StatusEffectPayload{}
	for _, e := range session.StatusEffectsOf(charID) {
		e = session.PerceivedEffect(e)
		if !statuseffect.Listed(e, viewer, subject, pcPublic) {
			continue
		}
		w := statuswire.From(e)
		// O jogador que não percebe o controlador só sabe que está sendo controlado (decisão
		// do dono 2026-12-06): o controllerId de um Escondido para ele não sai, nem o holderId
		// do Preso; a CD do Preso segue o modo de mostrar. Quando o Escondido muda, o syncSight
		// reprojeta todo personagem com efeitos e a lista nova sai.
		if !isMaster {
			listing := statuseffect.ResolveListing(e, subject, pcPublic)
			w.OnlyYou = len(listing.Players) == 1 && listing.Players[0] == pid
			statuswire.ForPlayer(&w, func(id uuid.UUID) bool { return r.hiddenFromLocked(pid, id) })
		}
		if isMaster {
			w.TurnActionID = r.pendingAnchorLocked(e.ID)
			w.CancelledActionIDs, w.SwappedReactionIDs = r.cancelledActionIDsLocked(e.ID)
			vis := statuswire.VisibilityOf(e.Audience)
			// Público = está na lista de um jogador qualquer, que não é o dono (a visão à parte).
			public := statuseffect.Listed(e, statuseffect.Viewer{UserID: uuid.Nil}, subject, pcPublic)
			w.Visibility, w.Public = &vis, &public
			w.ReleaseSuggested = r.releaseReasonsLocked(e)
		}
		list = append(list, w)
	}
	return list, true
}

// statusSubjectLocked é o personagem como statuseffect.Listed o lê (dono, se é NPC) e a regra
// da partida que abre os escondidos de um PC. Uma conta só, para a projeção e para o
// Escondido (hiddenFromLocked) nunca divergirem sobre quem está na lista. O chamador segura
// r.mu (leitura basta) e r.session não é nil.
func (r *Room) statusSubjectLocked(charID uuid.UUID) (statuseffect.Subject, bool) {
	owner := r.session.GetCharToPlayer()[charID.String()]
	return statuseffect.Subject{OwnerID: owner, IsNPC: owner == r.masterUUID},
		r.session.GetRules().PlayerStatusEffectsPublic
}

// ─── envio ──────────────────────────────────────────────────────────────────

// emptyStatusList é como uma lista vazia sai no fio; um personagem sem entrada no cache vale
// por ela (o jogador nunca recebeu nada dele, então não há o que apagar).
var emptyStatusList = []byte("[]")

// syncStatusViews manda, a cada conectado (o mestre incluído), a lista nova de cada personagem
// em chars — só quando ela difere da última que ele recebeu (statusViews) e só se ele vê o
// personagem. Um status_effects_updated por (destinatário, personagem) que mudou. O chamador
// NÃO segura r.mu: dispatchPerPlayer a toma, e a projeção de cada um a toma de novo.
//
// O ponto único do aviso "Soltar" (releaseSuggested): a lista de chars ganha os presos que algum
// deles segura (withHeldLocked), porque a projeção do mestre de um preso muda quando quem segura
// muda de status. O movimento de peça chega pelo syncSight, que já reprojeta todo personagem com
// efeitos (o preso incluído).
func (r *Room) syncStatusViews(chars []uuid.UUID) {
	r.mu.RLock()
	chars = r.withHeldLocked(chars)
	r.mu.RUnlock()
	for _, charID := range chars {
		r.dispatchPerPlayer(func(pid uuid.UUID, isMaster bool) *Message {
			r.mu.Lock()
			defer r.mu.Unlock()
			list, known := r.projectStatusEffectsLocked(charID, pid, isMaster)
			if !known {
				return nil
			}
			data, _ := json.Marshal(list)
			prev := r.statusViews[pid][charID]
			if prev == nil {
				prev = emptyStatusList
			}
			if bytes.Equal(prev, data) {
				return nil
			}
			r.noteStatusViewLocked(pid, charID, data)
			msg := NewServerMessage(MsgTypeStatusEffectsUpdated, StatusEffectsUpdatedPayload{
				CharacterID: charID, StatusEffects: list,
			})
			return &msg
		})
	}
}

// withHeldLocked devolve chars mais os personagens presos (Preso por personagem) por algum
// deles, sem repetir, na ordem: chars primeiro. O chamador segura r.mu (leitura basta).
func (r *Room) withHeldLocked(chars []uuid.UUID) []uuid.UUID {
	if r.session == nil || len(chars) == 0 {
		return chars
	}
	seen := make(map[uuid.UUID]bool, len(chars))
	for _, c := range chars {
		seen[c] = true
	}
	out := chars
	for _, held := range r.session.CharactersWithStatusEffects() {
		if seen[held] {
			continue
		}
		for _, e := range r.session.StatusEffectsOf(held) {
			h := e.Params.HolderID
			if e.Kind == statuseffect.KindRestrained && e.Params.RestrainedBy == statuseffect.RestraintCharacter &&
				h != nil && seen[*h] {
				if len(out) == len(chars) {
					out = append([]uuid.UUID(nil), chars...)
				}
				out = append(out, held)
				seen[held] = true
				break
			}
		}
	}
	return out
}

// Os motivos do aviso "Soltar", na ordem do contrato (§8).
const (
	releaseStunned   = "stunned"
	releaseProne     = "prone"
	releaseDead      = "dead"
	releaseMovedAway = "movedAway"
)

// releaseReasonsLocked é o releaseSuggested de e (só a projeção do mestre o põe): num Preso por
// personagem, o que aconteceu com quem segura que sugere soltar o preso — Atordoado ou
// Inconsciente → "stunned"; Caído → "prone"; Morto → "dead" (cada um pelo que ele tem: o Morto
// da regra não traz o Inconsciente); a peça dele fora das casas vizinhas da peça do preso →
// "movedAway" (sem tabuleiro, ou sem peça de um dos dois, nunca). nil quando nada. O sistema
// nunca solta sozinho: o mestre decide. O chamador segura r.mu (leitura basta).
func (r *Room) releaseReasonsLocked(e statuseffect.Effect) []string {
	if e.Kind != statuseffect.KindRestrained || e.Params.RestrainedBy != statuseffect.RestraintCharacter ||
		e.Params.HolderID == nil || r.session == nil {
		return nil
	}
	holder := *e.Params.HolderID
	var stunned, prone, dead bool
	for _, h := range r.session.StatusEffectsOf(holder) {
		switch h.Kind {
		case statuseffect.KindStunned, statuseffect.KindUnconscious:
			stunned = true
		case statuseffect.KindProne:
			prone = true
		case statuseffect.KindDead:
			dead = true
		}
	}
	var out []string
	if stunned {
		out = append(out, releaseStunned)
	}
	if prone {
		out = append(out, releaseProne)
	}
	if dead {
		out = append(out, releaseDead)
	}
	if r.movedAwayLocked(holder, e.CharacterID) {
		out = append(out, releaseMovedAway)
	}
	return out
}

// movedAwayLocked diz se a peça de holder não está na mesma casa nem numa casa vizinha da peça
// de held (mapservice.SlotDistance, a vizinhança do front). Sem tabuleiro ou sem peça de um dos
// dois: false. O chamador segura r.mu (leitura basta) e r.session não é nil.
func (r *Room) movedAwayLocked(holder, held uuid.UUID) bool {
	if !r.hasBoardLocked() {
		return false
	}
	hp, ok := r.pieces[r.pieceOfLocked(holder.String())]
	if !ok {
		return false
	}
	tp, ok := r.pieces[r.pieceOfLocked(held.String())]
	if !ok {
		return false
	}
	a1, b1 := slotToAB(hp.Slot)
	a2, b2 := slotToAB(tp.Slot)
	return mapservice.SlotDistance(a1, b1, a2, b2, r.session.GetGrid()) > 1
}

// noteStatusViewLocked registra a lista que pid acabou de receber de charID. O chamador segura
// r.mu (escrita).
func (r *Room) noteStatusViewLocked(pid, charID uuid.UUID, data []byte) {
	if r.statusViews == nil {
		r.statusViews = make(map[uuid.UUID]map[uuid.UUID][]byte)
	}
	views := r.statusViews[pid]
	if views == nil {
		views = make(map[uuid.UUID][]byte)
		r.statusViews[pid] = views
	}
	views[charID] = data
}

// statusEffectsForLocked monta o match_full_state.statusEffects de pid: cada personagem com
// efeitos que ele vê agora e que tem algo visível para ele. Devolve também o cache exato do
// que vai (statusViews[pid] é trocado por ele). O chamador segura r.mu (leitura basta).
func (r *Room) statusEffectsForLocked(pid uuid.UUID, isMaster bool) (map[uuid.UUID][]StatusEffectPayload, map[uuid.UUID][]byte) {
	views := make(map[uuid.UUID][]byte)
	if r.session == nil {
		return nil, views
	}
	var out map[uuid.UUID][]StatusEffectPayload
	for _, charID := range r.session.CharactersWithStatusEffects() {
		list, known := r.projectStatusEffectsLocked(charID, pid, isMaster)
		if !known || len(list) == 0 {
			continue
		}
		if out == nil {
			out = make(map[uuid.UUID][]StatusEffectPayload)
		}
		out[charID] = list
		views[charID], _ = json.Marshal(list)
	}
	return out, views
}

// ─── bloqueios (decisões 8 e 9) ─────────────────────────────────────────────

// actionErrorCode traduz o erro de enqueue_action/attach_reaction: a recusa de um status vira
// blocked_by_status; uma corrente de testes inválida, skill_test_invalid; o resto continua
// game_error.
func actionErrorCode(err error) string {
	switch {
	case errors.Is(err, matchsession.ErrBlockedByStatus):
		return "blocked_by_status"
	case errors.Is(err, matchsession.ErrChainInvalid), errors.Is(err, skilltest.ErrInvalidSubject):
		// O mesmo código da fase 1 para um teste malformado.
		return "skill_test_invalid"
	}
	return "game_error"
}

// actionErrorMessageLocked é o texto do erro de enqueue_action/attach_reaction para quem
// mandou. Uma recusa por status nomeia só os tipos que o remetente pode ver — o mestre, todos;
// um jogador, os da lista dele pela mesma regra da projeção (statuseffect.Listed); nenhum
// visível vira "Você não pode <o que> devido a um status desconhecido." (§9). O remetente é
// sempre o dono do personagem ou o mestre (a sessão confere a posse antes), e o dono sempre
// enxerga o seu, então a visão não entra.
// O chamador segura r.mu (leitura basta).
func (r *Room) actionErrorMessageLocked(err error, sender uuid.UUID) string {
	var be *matchsession.StatusBlockError
	if !errors.As(err, &be) || r.session == nil {
		return gameErrorText(err)
	}
	isMaster := sender == r.masterUUID
	subject, pcPublic := r.statusSubjectLocked(be.CharacterID)
	viewer := statuseffect.Viewer{UserID: sender, IsMaster: isMaster}
	effects := r.session.StatusEffectsOf(be.CharacterID)
	var visible []statuseffect.Kind
	for _, k := range be.Kinds {
		for _, e := range effects {
			if e.Kind == k && statuseffect.Listed(e, viewer, subject, pcPublic) {
				visible = append(visible, k)
				break
			}
		}
	}
	return be.Message(visible)
}

// statusNotesFor são as anotações dos status que valem para a action: um aviso de domínio só
// quando ela usa o domínio; uma conduta, sempre. nil quando não há nenhuma.
func statusNotesFor(sum statuseffect.Summary, a *action.Action) []StatusNotePayload {
	used := map[statuseffect.Domain]bool{}
	for _, d := range matchsession.ActionDomains(a) {
		used[d] = true
	}
	var out []StatusNotePayload
	for _, n := range sum.Notes {
		if n.Domain != "" && !used[n.Domain] {
			continue
		}
		out = append(out, StatusNotePayload{
			Kind: string(n.Kind), Domain: string(n.Domain), Conduct: n.Conduct, Irresistible: n.Irresistible,
		})
	}
	return out
}

// dropRefusedByStatusLocked aplica a mudança de status ao que os personagens têm pendente
// (decisão 8), na mesma seção crítica do caso de uso: cada action que o conjunto novo recusa sai
// da fila e é registrada como cancelada pelo mestre, pelo mesmo caminho do cancel_action (com
// turno aberto, retida para o fechamento dele). Com turno aberto, o que saiu também vai para o
// registro do desfazer (turnWrites.statusCancels) de cada efeito do personagem que esta mudança
// aplicou ou editou (changed), e as reações não abertas que ela trocou no turno também:
// atribuir a mais de um é seguro, porque a devolução revalida.
// Devolve o que gravar já, os avisos a mandar e se alguma reação do turno aberto pode ter mudado.
// O chamador segura r.mu (escrita).
func (r *Room) dropRefusedByStatusLocked(
	session *matchsession.MatchSession, chars []uuid.UUID, changed map[uuid.UUID][]uuid.UUID,
) (writes []*cancelledWrite, cancelled []cancelledNotice, turnTouched bool) {
	owners := session.GetCharToPlayer()
	turnID := r.openTurnIDLocked()
	for _, charID := range chars {
		turnTouched = turnTouched || session.TakesPartInOpenTurn(charID)
		drops, swapped := session.DropRefusedByStatusWithReactions(charID)
		if turnID != uuid.Nil && len(swapped) > 0 {
			w := r.turnWritesLocked(turnID)
			for _, effectID := range changed[charID] {
				w.noteReactionSwap(effectID, charID, swapped)
			}
		}
		if len(drops) == 0 {
			continue
		}
		if turnID != uuid.Nil {
			w := r.turnWritesLocked(turnID)
			for _, effectID := range changed[charID] {
				w.noteStatusCancel(effectID, charID, drops)
			}
		}
		// A causa é montada antes de segurar o registro: o aviso e a linha gravada levam a mesma.
		owner := owners[charID.String()]
		causes := make([]*cancelledaction.BlockedBy, len(drops))
		for i, d := range drops {
			causes[i] = r.statusCauseLocked(charID, owner, d.Kinds)
		}
		ws, ids := r.holdCancelledActionsLocked(matchsession.DroppedActions(drops), r.masterUUID, causes)
		writes = append(writes, ws...)
		for i, id := range ids {
			// causes[i] nunca é nil: statusCauseLocked sempre devolve uma causa.
			cancelled = append(cancelled, cancelledNotice{id: id, owner: owner, cause: *causes[i]})
		}
	}
	return writes, cancelled, turnTouched
}

// removedEffects são os efeitos que writes remove, em ordem, como estavam antes da remoção.
func removedEffects(writes []statuseffect.Write) []statuseffect.Effect {
	var out []statuseffect.Effect
	for _, op := range writes {
		if op.Delete {
			out = append(out, op.Effect)
		}
	}
	return out
}

// changedEffects são, por personagem, os efeitos que writes aplica ou edita.
func changedEffects(writes []statuseffect.Write) map[uuid.UUID][]uuid.UUID {
	var out map[uuid.UUID][]uuid.UUID
	for _, op := range writes {
		if op.Delete {
			continue
		}
		if out == nil {
			out = map[uuid.UUID][]uuid.UUID{}
		}
		out[op.Effect.CharacterID] = append(out[op.Effect.CharacterID], op.Effect.ID)
	}
	return out
}

// cancelledNotice é um action_cancelled a mandar: a action, o dono do personagem dela e a causa
// — os tipos de status que a derrubaram (All: o mestre; Owner: os que o dono vê), a mesma que o
// registro grava (statusCauseLocked).
type cancelledNotice struct {
	id, owner uuid.UUID
	cause     cancelledaction.BlockedBy
}

// statusCauseLocked é a causa de um cancelamento por status, cortada por leitor no instante: All
// são todos os kinds (o mestre); Owner, os que o dono vê agora, filtrando pela lista de quem vê
// (statuseffect.Listed) com os efeitos de agora do personagem — vazio para o mestre-dono (NPC) e
// sem dono. É a regra única do aviso ao vivo e do registro gravado; nunca devolve nil (um
// cancelamento por status sempre tem causa, mesmo sem tipos). O chamador segura r.mu.
func (r *Room) statusCauseLocked(charID, owner uuid.UUID, kinds []statuseffect.Kind) *cancelledaction.BlockedBy {
	c := &cancelledaction.BlockedBy{}
	if len(kinds) == 0 {
		return c
	}
	subject, pcPublic := r.statusSubjectLocked(charID)
	viewer := statuseffect.Viewer{UserID: owner}
	for _, k := range kinds {
		c.All = append(c.All, string(k))
		if owner == r.masterUUID || owner == uuid.Nil {
			continue
		}
		// Casa pelo tipo: dois efeitos do mesmo tipo só existem entre variantes de sense/weakened,
		// que nunca bloqueiam.
		for _, e := range r.session.StatusEffectsOf(charID) {
			if e.Kind == k && statuseffect.Listed(e, viewer, subject, pcPublic) {
				c.Owner = append(c.Owner, string(k))
				break
			}
		}
	}
	return c
}

// announceStatusCancelled manda o action_cancelled de cada action que um status tirou da fila:
// ao mestre e ao dono dela — a mesma mensagem do cancel_action, que a manda ao mestre e a quem
// pediu (aqui quem pediu é o mestre, e quem precisa saber é o dono). Fora do lock.
func (r *Room) announceStatusCancelled(notices []cancelledNotice) {
	for _, n := range notices {
		r.sendToMaster(NewServerMessage(MsgTypeActionCancelled,
			ActionCancelledPayload{ActionID: n.id, BlockedBy: n.cause.All, ByStatus: true}))
		if n.owner == r.masterUUID || n.owner == uuid.Nil {
			continue
		}
		// ByStatus vai mesmo com Owner vazio: o dono sabe que foi um status, não qual.
		msg := NewServerMessage(MsgTypeActionCancelled,
			ActionCancelledPayload{ActionID: n.id, BlockedBy: n.cause.Owner, ByStatus: true})
		r.mu.RLock()
		c, ok := r.clients[n.owner]
		r.mu.RUnlock()
		if ok {
			c.SendMessage(msg)
		}
	}
}

// announceRestored anuncia o que um desfazer devolveu. Cada ação de volta à fila: action_restored
// ao mestre (actionwire.Full) e ao dono (o corte do ownQueue), e o action_queued do mestre, como
// no enqueue — depois do action_restored, para que o cliente, que já a pôs no lugar
// (beforeActionId), só a redescreva. Não usa action_enqueued: ele é o ack de um envio do
// cliente, casado pela ordem dos envios, e um ack que ninguém pediu cairia no envio errado.
// Cada reação de volta ao turno: reaction_restored ao mestre e, quando o efeito desfeito era
// visível a ele, ao dono — não reaction_attached, que o cliente casa com o envio pendente do
// mesmo personagem. Se houver corrente, o mestre recebe a prévia depois de action_queued
// ou reaction_restored. Cada recusa vai só ao mestre, como error restore_refused. Fora do lock.
func (r *Room) announceRestored(back givenBack) {
	for _, n := range back.actions {
		r.announceRestoredAction(n)
	}
	for _, n := range back.reactions {
		r.sendToMaster(NewServerMessage(MsgTypeReactionRestored, n.master))
		if d := n.masterChain; d != nil {
			d.client.SendMessage(d.msg)
		}
		if n.ownerMsg == nil {
			continue
		}
		r.mu.RLock()
		c, ok := r.clients[n.owner]
		r.mu.RUnlock()
		if ok {
			c.SendMessage(NewServerMessage(MsgTypeReactionRestored, *n.ownerMsg))
		}
	}
	for _, f := range back.refusals {
		r.sendToMaster(NewErrorMessage("restore_refused", "A ação não voltou: "+f.Reason+"."))
	}
	for _, f := range back.reactionRefusals {
		r.sendToMaster(NewErrorMessage("restore_refused", "A reação não voltou: "+f.Reason+"."))
	}
}

// announceRestoredAction é a parte de announceRestored de uma ação, enfileirada sob a trava: a que
// outro comando já tirou da fila de novo não volta à tela de ninguém.
func (r *Room) announceRestoredAction(n restoredNotice) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.session == nil || !r.session.IsQueued(n.queued.ActionID) {
		return
	}
	if master := r.clients[r.masterUUID]; master != nil {
		master.SendMessage(NewServerMessage(MsgTypeActionRestored, n.master))
		r.sendQueuedLocked(n.queued.ActionID)
		// O cancelamento também tirou da tela a decisão privada do mestre.
		if policy := r.session.HiddenAttackPolicy(n.queued.ActionID); policy != "" {
			master.SendMessage(NewServerMessage(MsgTypeHiddenAttackPolicyUpdated, HiddenAttackPolicyPayload{
				ActionID: n.queued.ActionID, Policy: policy,
			}))
		}
	}
	if d := n.masterChain; d != nil {
		d.client.SendMessage(d.msg)
	}
	if owner := r.clients[n.owner]; owner != nil && n.ownerMsg != nil {
		owner.SendMessage(NewServerMessage(MsgTypeActionRestored, *n.ownerMsg))
	}
}

// ─── morte no fechamento ────────────────────────────────────────────────────

// closedDeaths é o que os três fechamentos anunciam de uma morte, depois do HP: os personagens
// que morreram (a lista nova de status, pela névoa) e as ações da fila que o Morto cancelou.
type closedDeaths struct {
	chars     []uuid.UUID
	cancelled []cancelledNotice
	// tests são os testes do atordoamento do golpe (cause hit) do turno turnID: os fechamentos os
	// mandam (announceTurnCloseTests) depois da lista nova de status e das notícias das correntes
	// do fechamento (a Vida e as canceladas de um tratar), antes do turn_closed (M-1).
	tests  []*skilltest.Check
	turnID uuid.UUID
}

// turnCloseStatus é o que um fechamento de turno aplicou de status: o Morto e o Atordoado pelo
// dano (E10), o Preso do agarrão, as ações que saíram da fila e os testes do atordoamento.
type turnCloseStatus struct {
	deaths, stuns, restraints             []statuseffect.Write
	deathDrops, stunDrops, restraintDrops []matchsession.StatusDrop
	stunTests                             []*skilltest.Check
}

// recordTurnCloseLocked registra Morto, Atordoado e Preso aplicados no fechamento
// pelo mesmo caminho (recordDeathsLocked: carimbados no turno que fechou, gravados na transação
// dele, a fila do personagem registrada como cancelada) e os testes do atordoamento, com os
// leitores fixados pelo Atordoado resultante (recordHitTestsLocked). O chamador segura r.mu
// (escrita) e r.session não é nil.
func (r *Room) recordTurnCloseLocked(closed *turnentity.Turn, closedIn *roundentity.Round, st turnCloseStatus) closedDeaths {
	out := r.recordDeathsLocked(closed, closedIn,
		slices.Concat(st.deaths, st.stuns, st.restraints),
		slices.Concat(st.deathDrops, st.stunDrops, st.restraintDrops))
	if closed != nil {
		// Os mortos do golpe, antes de qualquer cobrança do mesmo comando (publishResolution).
		dead := map[uuid.UUID]bool{}
		for _, w := range st.deaths {
			dead[w.Effect.CharacterID] = true
		}
		r.hitDeaths = map[uuid.UUID]map[uuid.UUID]bool{closed.GetID(): dead}
	}
	if closed != nil && len(st.stunTests) > 0 {
		r.recordHitTestsLocked(closed, st.stunTests, st.stuns)
		out.tests, out.turnID = st.stunTests, closed.GetID()
	}
	return out
}

// recordDeathsLocked registra os Mortos que o fechamento de closed aplicou (TurnTransition.
// Deaths): carimba cada evento como runStatusEffectChange carimba os seus — causa = a action do
// turno fechado, retrato de visão e Escondido da sala neste instante —, mas no turno que fechou
// (e no round dele, closedIn quando o mesmo comando acabou o round), e guarda as gravações nos
// turnWrites DESSE turno, que o persistClosedTurn leva no PersistTurnClose: o Morto entra na
// transação do turno que o causou. As ações da fila que o Morto tirou (drops, já fora da fila na
// sessão) são registradas como canceladas pelo mestre — a regra da fase 1 para todo status —
// também no turno fechado. Chamado na mesma seção crítica do Execute do fechamento, antes do
// persistClosedTurn; nada a fazer sem morte.
//
// O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) recordDeathsLocked(
	closed *turnentity.Turn, closedIn *roundentity.Round,
	deaths []statuseffect.Write, drops []matchsession.StatusDrop,
) closedDeaths {
	if closed == nil || (len(deaths) == 0 && len(drops) == 0) {
		return closedDeaths{}
	}
	turnID := closed.GetID()
	act := closed.GetAction()
	actionID := act.GetID()
	instant := statusInstant{
		at: r.now().Truncate(time.Microsecond), actionID: &actionID,
		sight: r.sessionSightLocked(), hidden: r.sessionHiddenFromLocked(),
		turnID: &turnID, round: closedIn,
	}
	writes := append([]statuseffect.Write(nil), deaths...)
	r.stampStatusEventsLocked(writes, instant)
	w := r.turnWritesLocked(turnID)
	w.deaths = append(w.deaths, writes...)

	var out closedDeaths
	for _, op := range writes {
		out.chars = append(out.chars, op.Effect.CharacterID)
	}
	owners := r.session.GetCharToPlayer()
	acts := matchsession.DroppedActions(drops)
	if len(acts) > 0 {
		// Um cancelamento fecha a janela de fusão do relógio, como em holdCancelledActionsLocked.
		r.clearClockMergeLocked()
	}
	for i, a := range acts {
		owner := owners[a.GetActorID().String()]
		cause := r.statusCauseLocked(a.GetActorID(), owner, drops[i].Kinds)
		// Com o turno dito, o registro fica retido para ele: nada a gravar agora.
		r.holdCancelledActionInLocked(a, r.masterUUID, cause, false, turnID, closedIn)
		// cause nunca é nil: statusCauseLocked sempre devolve uma causa.
		out.cancelled = append(out.cancelled, cancelledNotice{id: a.GetID(), owner: owner, cause: *cause})
	}
	return out
}

// announceDeaths anuncia o que recordDeathsLocked registrou, já gravado: o action_cancelled de
// cada ação que o Morto tirou da fila e a lista nova de status de cada morto, a quem vê o
// personagem (syncStatusViews; quem não vê recebe quando a peça entrar na visão). Os três
// fechamentos o chamam depois do broadcastHpChanges e antes do broadcastTurnClosed: o HP que
// matou, a morte, o fim do turno. Fora do lock.
func (r *Room) announceDeaths(d closedDeaths) {
	if len(d.cancelled) > 0 {
		r.announceStatusCancelled(d.cancelled)
	}
	if len(d.chars) > 0 {
		r.syncStatusViews(d.chars)
	}
}

// announceTurnCloseTests manda os testes do atordoamento do golpe de um fechamento, depois de
// announceDeaths e de announceChainNews: Vida → canceladas → status → automatic_tests →
// turn_closed (contrato). Fora do lock.
func (r *Room) announceTurnCloseTests(d closedDeaths) {
	r.sendAutomaticTests(d.tests, d.turnID)
}
