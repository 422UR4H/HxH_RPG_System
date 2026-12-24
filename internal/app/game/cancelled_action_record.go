package game

import (
	"context"
	"log"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// cancelledWrite is a cancelled action to be written now, outside the lock: the record and what
// writing it needs (the scene/round snapshot it references, and whether those are rows yet).
// nil from holdCancelledActionLocked means there is nothing to write now.
type cancelledWrite struct {
	rec       cancelledaction.Record
	sess      *matchsession.MatchSession
	sc        *sceneentity.Scene
	rd        *roundentity.Round
	persisted bool
}

// holdCancelledActionLocked builds the record of an action just cancelled (spec 2026-10-10
// §8.1 P6) in the SAME critical section as the CancelActionUC.Execute that removed it — the
// scene, round and open turn it names are those of the instant of the cancellation, the way
// recordMasterAction snapshots its own.
//
// WHEN it becomes a row follows the master actions' rule (P7):
//
//   - a turn open: held for that turn (turnWrites) and written by PersistTurnClose, in the
//     turn's own transaction; nil is returned — nothing to write now. A restart mid-turn loses
//     it with the turn, on purpose;
//   - no turn open: returned, for writeCancelledAction to write once the lock is released.
//
// by is the user who cancelled; cause, o status que a tirou da fila (nil num cancel_action —
// statusCauseLocked monta a de um status). The caller MUST hold r.mu for writing, and r.session
// must not be nil.
func (r *Room) holdCancelledActionLocked(act *action.Action, by uuid.UUID, cause *cancelledaction.BlockedBy) *cancelledWrite {
	return r.holdCancelledActionInLocked(act, by, cause, false, r.openTurnIDLocked(), nil)
}

// holdDeniedActionLocked é holdCancelledActionLocked para a ação só de teste que o mestre negou
// (tirou o único teste dela da fila): mesmo registro e mesma regra de gravação, com denied e sem
// causa de status. Mesmas exigências de trava.
func (r *Room) holdDeniedActionLocked(act *action.Action, by uuid.UUID) *cancelledWrite {
	return r.holdCancelledActionInLocked(act, by, nil, true, r.openTurnIDLocked(), nil)
}

// holdCancelledActionInLocked é holdCancelledActionLocked com o turno (uuid.Nil = nenhum) e o
// round (nil = o ativo) ditos por quem chama: a morte no fechamento cancela no turno que FECHOU,
// e o registro vai na transação dele (recordDeathsLocked).
func (r *Room) holdCancelledActionInLocked(
	act *action.Action, by uuid.UUID, cause *cancelledaction.BlockedBy, denied bool, turnID uuid.UUID, round *roundentity.Round,
) *cancelledWrite {
	sess := r.session
	rd := sess.GetActiveRound()
	if round != nil {
		rd = round
	}
	// Copies: the write below runs after the unlock, and the live pair is the session's.
	sc, rd := snapshotSceneAndRound(sess.GetActiveScene(), rd)
	if sc == nil || rd == nil {
		// Nothing for the row to reference; a combat session always has both.
		log.Printf("cancel_action: no active scene/round in match %s — cancelled action %s NOT recorded", r.matchUUID, act.GetID())
		return nil
	}
	rec := cancelledaction.Record{
		UUID: act.GetID(), MatchUUID: r.matchUUID, SceneUUID: sc.GetID(), RoundUUID: rd.GetID(),
		ActorUUID: act.GetActorID(), CancelledBy: by, Action: *act,
		CancelledAt: time.Now().UTC(), Blocked: cause, Denied: denied,
	}
	if turnID != uuid.Nil {
		rec.TurnUUID = &turnID
		w := r.turnWritesLocked(turnID)
		w.cancelledActions = append(w.cancelledActions, rec)
		return nil
	}
	return &cancelledWrite{rec: rec, sess: sess, sc: sc, rd: rd, persisted: sess.IsRoundPersisted()}
}

// writeCancelledAction writes what holdCancelledActionLocked returned — the no-turn path of
// recordMasterAction, unchanged: the scene/round rows are ensured first if the session says they
// are not rows yet, then the insert. nil w is a no-op, and so is a room with no
// CancelledActionRepo (it gates only this path; a held record is PersistTurnClose's). A failure
// is logged saying what was lost and swallowed — the persistClosedTurn policy.
//
// The caller must NOT hold r.mu.
func (r *Room) writeCancelledAction(w *cancelledWrite) {
	if w == nil || r.deps.CancelledActionRepo == nil {
		return
	}
	if !w.persisted && !r.ensureSceneAndRoundRows(w.sess, w.sc, w.rd, "cancel_action") {
		log.Printf("cancel_action FAILED — scene/round of match %s not written, cancelled action %s NOT recorded", r.matchUUID, w.rec.UUID)
		return
	}
	if err := r.deps.CancelledActionRepo.Insert(context.Background(), w.rec); err != nil {
		log.Printf("cancel_action FAILED — cancelled action %s of match %s was NOT recorded: %v", w.rec.UUID, r.matchUUID, err)
	}
}

// holdCancelledActionsLocked é holdCancelledActionLocked para cada action de uma cascata (spec
// 2026-11-06 D5/D6), em ordem: devolve o que gravar agora (sem turno aberto) e os ids, na ordem
// em que os action_cancelled saem. causes, quando não nil, é a causa de cada action, na mesma
// ordem (o status que a derrubou); nil = cancel_action, sem causa. Mesmas regras: r.mu travado
// para escrita, r.session não nil.
func (r *Room) holdCancelledActionsLocked(
	acts []*action.Action, by uuid.UUID, causes []*cancelledaction.BlockedBy,
) ([]*cancelledWrite, []uuid.UUID) {
	var writes []*cancelledWrite
	ids := make([]uuid.UUID, 0, len(acts))
	if len(acts) > 0 {
		// Um cancelamento é um evento entre dois ajustes do relógio: fecha a janela de fusão.
		r.clearClockMergeLocked()
	}
	for i, a := range acts {
		var cause *cancelledaction.BlockedBy
		if causes != nil {
			cause = causes[i]
		}
		if w := r.holdCancelledActionLocked(a, by, cause); w != nil {
			writes = append(writes, w)
		}
		ids = append(ids, a.GetID())
	}
	return writes, ids
}

// announceCancelled manda um action_cancelled por action, em ordem, ao mestre e a quem a ação
// pertence pelo pedido (client) — uma cópia só quando client é o mestre. Fora do lock.
func (r *Room) announceCancelled(client *Client, ids []uuid.UUID) {
	for _, id := range ids {
		msg := NewServerMessage(MsgTypeActionCancelled, ActionCancelledPayload{ActionID: id})
		r.sendToMaster(msg)
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(msg)
		}
	}
}

// O fim da batalha tira apenas as fintas. O mestre que comandou a
// transição consta no histórico, sem atribuir troca ou status ao dono.
func (r *Room) battleFeintNoticesLocked(drops []*action.Action) []cancelledNotice {
	var notices []cancelledNotice
	for _, a := range drops {
		notices = append(notices, cancelledNotice{id: a.GetID(), owner: r.session.GetCharToPlayer()[a.GetActorID().String()]})
	}
	return notices
}

func (r *Room) announceBattleFeints(notices []cancelledNotice) {
	for _, n := range notices {
		msg := NewServerMessage(MsgTypeActionCancelled, ActionCancelledPayload{ActionID: n.id})
		r.dispatchPerPlayer(func(id uuid.UUID, master bool) *Message {
			if master || id == n.owner {
				return &msg
			}
			return nil
		})
	}
}
