package game

import (
	"context"
	"encoding/json"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"log"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	"github.com/google/uuid"
)

// snapshotSceneAndRound copies what the round repository writes of a scene and a round — ids,
// category, brief, regime, created/finished — into fresh objects. Every write of the pair runs
// after r.mu is released, and the live *Scene/*Round belong to the session, which the next
// message mutates under that lock (a regime switch, a round ending because no action can still pay): handing
// them to the gateway would have it read them unguarded. The caller MUST hold r.mu (read or
// write); either argument may be nil, and its copy is then nil too.
func snapshotSceneAndRound(sc *sceneentity.Scene, rd *roundentity.Round) (*sceneentity.Scene, *roundentity.Round) {
	var scCopy *sceneentity.Scene
	if sc != nil {
		scCopy = sceneentity.ReconstructScene(sc.GetID(), sc.GetCategory(), sc.BriefInitialDescription, sc.GetCreatedAt())
		if f := sc.GetFinishedAt(); f != nil {
			scCopy.Close(*f)
		}
		scCopy.BriefFinalDescription = sc.BriefFinalDescription
		if t := sc.GetStoryStartedAt(); t != nil {
			scCopy.SetStoryStartedAt(*t)
		}
		if t := sc.GetStoryFinishedAt(); t != nil {
			scCopy.SetStoryFinishedAt(*t)
		}
	}
	var rdCopy *roundentity.Round
	if rd != nil {
		rdCopy = roundentity.ReconstructRound(rd.GetID(), rd.GetMode(), rd.GetCreatedAt(), rd.IsCounted(), rd.IsDrained())
		if f := rd.GetFinishedAt(); f != nil {
			rdCopy.Close(*f)
		}
	}
	return scCopy, rdCopy
}

// ensureSceneAndRoundRows writes sc and rd as rows (idempotent) and, only if they are still the
// session's active pair, tells the session they are rows — the same flag a persisted turn close
// sets, and the one change_scene and a round's close read to decide whether there is a row to
// close. A change_scene or a round close in between already reset the flag for the NEW pair,
// which is not a row yet, so it is left alone then.
//
// why names the moment, for the log. A failure is logged saying what was lost and swallowed —
// the persistClosedTurn policy — and reported as false so a caller writing something that
// references the pair (a master action, an event) can skip that write instead of failing on
// the FK. sc and rd are snapshots (snapshotSceneAndRound), never the session's live objects —
// which is also why "still the active pair" compares ids, not pointers. The caller must NOT
// hold r.mu.
//
// While a round end is still unwritten (unwritten.go), rd may be the round born after it: then
// the pair goes through PersistRoundClose with those ends, in one transaction, instead of
// EnsureSceneAndRound alone — rd is never written open next to a predecessor still open on disk.
func (r *Room) ensureSceneAndRoundRows(
	sess *matchsession.MatchSession, sc *sceneentity.Scene, rd *roundentity.Round, why string,
) bool {
	return r.ensureSceneAndRoundRowsContext(context.Background(), sess, sc, rd, why)
}

func (r *Room) ensureSceneAndRoundRowsContext(
	ctx context.Context, sess *matchsession.MatchSession, sc *sceneentity.Scene, rd *roundentity.Round, why string,
) bool {
	if sc == nil || rd == nil {
		return false
	}
	if r.deps.RoundRepo == nil {
		log.Printf("%s: no round repository — scene %s / round %s of match %s NOT written", why, sc.GetID(), rd.GetID(), r.matchUUID)
		return false
	}
	r.mu.RLock()
	ends := r.unwrittenRoundEndsLocked()
	// O relógio é copiado aqui, junto dos fins de round não gravados; a cópia de sc/rd feita
	// pelo chamador é de outra seção crítica, mas nada move o relógio entre as duas sem que
	// o mestre mande outra mensagem, que passa pelo mesmo laço de leitura que esta gravação.
	snap := r.clockSnapshotForWriteLocked(sess)
	clk := &snap
	if !r.unwrittenAutomatic.Empty() {
		// M-1: com uma cobrança pendente o retrato leva a marca dela, e esta gravação não leva o
		// livro (nem todo chamador segura persistMu para descartá-lo): o relógio fica para o
		// gravador que levar a cobrança. A marca nunca vai à frente do livro.
		clk = nil
	}
	r.mu.RUnlock()
	var err error
	if len(ends) == 0 {
		err = r.deps.RoundRepo.EnsureSceneAndRound(ctx, r.matchUUID, sc, rd)
	} else {
		err = r.deps.RoundRepo.PersistRoundClose(ctx, r.matchUUID, ends, sc, rd, clk, appmatch.RoundCloseWrites{})
	}
	if err != nil {
		log.Printf("%s FAILED — scene %s / round %s of match %s NOT written, nor the %d round end(s) still waiting: %v",
			why, sc.GetID(), rd.GetID(), r.matchUUID, len(ends), err)
		return false
	}
	r.mu.Lock()
	r.forgetRoundEndsWrittenLocked(ends)
	markRoundPersistedIfActiveLocked(sess, rd.GetID())
	r.mu.Unlock()
	return true
}

// ensureActiveSceneAndRound makes the session's ACTIVE scene and round rows the moment they are
// born (B15, spec §4.5): start_match and rehydration (the pair the session starts on) and
// change_scene (the new pair). The round born when another ends is not written here: it goes
// with its predecessor's end, in one transaction (persistClosedTurn's, or writeRoundClose's) —
// written alone, next to a predecessor still open on disk, it would be a second open round in
// the scene. A scene the table spent talking and a round that closed with no turn in it happened
// all the same — before B15 they only became rows when their first turn closed, and so were
// missing from the history.
//
// A pair the session already knows to be rows (rehydrated from them, or ensured already) is
// not written again. The pair is read under r.mu; the write is not — the caller must NOT hold
// r.mu.
func (r *Room) ensureActiveSceneAndRound(ctx context.Context, why string) {
	r.mu.RLock()
	sess := r.session
	if sess == nil {
		r.mu.RUnlock()
		return
	}
	sc, rd := snapshotSceneAndRound(sess.GetActiveScene(), sess.GetActiveRound())
	persisted := sess.IsRoundPersisted()
	r.mu.RUnlock()
	if persisted {
		return
	}
	r.ensureSceneAndRoundRowsContext(ctx, sess, sc, rd, why)
}

// persistRoundClose writes a round that ended with no turn closing in the same command (an
// open_next_action with nothing open and no action that can still pay its price): its end and
// the round CloseRound installed in its place, in one transaction of their own. closed is the
// round the use case returned; the scene and the successor are read here, under r.mu. The caller
// must NOT hold r.mu.
func (r *Room) persistRoundClose(sess *matchsession.MatchSession, closed *roundentity.Round) {
	// persistMu da cópia ao descarte: a transação leva os efeitos pendentes (a cobrança do round),
	// e cada gravador descarta exatamente o prefixo que copiou (flushStatusEffects).
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	sc, closedCopy := snapshotSceneAndRound(sess.GetActiveScene(), closed)
	_, next := snapshotSceneAndRound(nil, sess.GetActiveRound())
	snap := r.clockSnapshotForWriteLocked(sess) // mesma seção crítica das demais cópias
	r.mu.RUnlock()
	r.writeRoundClose(sess, sc, closedCopy, next, snap, "round_closed")
}

// writeRoundClose writes a round's end and its successor's birth together
// (RoundRepo.PersistRoundClose) — with any earlier round end still unwritten — and, on success,
// tells the session the successor is a row, if it is still the active round. Never one write
// without the other: a successor born open next to a predecessor still open on disk is two open
// rounds in one scene. sc, closed and next are snapshots (snapshotSceneAndRound). why names the
// moment, for the log; a failure is logged saying what was lost and swallowed — the
// persistClosedTurn policy — and the end is remembered (unwritten.go), so the successor's next
// write carries it. The caller must NOT hold r.mu.
func (r *Room) writeRoundClose(
	sess *matchsession.MatchSession, sc *sceneentity.Scene, closed, next *roundentity.Round,
	snap clock.Snapshot, why string,
) {
	if sc == nil || closed == nil || next == nil {
		return
	}
	if r.deps.RoundRepo == nil {
		log.Printf("%s: no round repository — the end of round %s and the birth of round %s (match %s) NOT written",
			why, closed.GetID(), next.GetID(), r.matchUUID)
		return
	}
	end := appmatch.RoundEnd{Scene: sc, Round: closed}
	r.mu.RLock()
	ends := append(r.unwrittenRoundEndsLocked(), end)
	// A cobrança do round (e o que uma gravação anterior deixou pendente: efeitos, fichas, livro e
	// testes automáticos) vai na mesma transação do fim do round — um comando, uma transação.
	w, sheets := r.pendingRoundCloseWritesLocked()
	r.mu.RUnlock()
	if err := r.deps.RoundRepo.PersistRoundClose(context.Background(), r.matchUUID, ends, sc, next, &snap, w); err != nil {
		log.Printf("%s FAILED — the end of round %s and the birth of round %s (scene %s, match %s) were NOT written "+
			"(kept for the next write of round %s): %v",
			why, closed.GetID(), next.GetID(), sc.GetID(), r.matchUUID, next.GetID(), err)
		r.mu.Lock()
		r.markRoundEndUnwrittenLocked(end)
		r.mu.Unlock()
		return
	}
	r.mu.Lock()
	r.forgetRoundEndsWrittenLocked(ends)
	r.forgetRoundCloseWritesLocked(w, sheets)
	markRoundPersistedIfActiveLocked(sess, next.GetID())
	r.mu.Unlock()
}

// recordRoundModeChanged writes the round's regime change to match_events (B15, spec §4.5) —
// the regime a round passed through is history, and the round row only keeps the last one.
//
// sc/rd are snapshots of the pair the change was applied to, taken under the lock that applied
// it, after the switch (snapshotSceneAndRound). The pair
// is ensured first, unconditionally: besides making sure the event's FKs exist, it is what
// refreshes the round row's mode (EnsureSceneAndRound updates it on conflict). A switch to the
// regime the round was already in changed nothing and records nothing.
//
// A failure is logged saying what was lost and swallowed. The caller must NOT hold r.mu.
func (r *Room) recordRoundModeChanged(
	sess *matchsession.MatchSession, sc *sceneentity.Scene, rd *roundentity.Round, from, to enum.RoundMode,
) {
	if !r.ensureSceneAndRoundRows(sess, sc, rd, "change_round_mode") {
		return
	}
	if from == to || r.deps.EventRepo == nil {
		return
	}
	payload, err := json.Marshal(map[string]string{"from": string(from), "to": string(to)})
	if err != nil {
		log.Printf("change_round_mode FAILED — event payload could not be marshaled, the %s -> %s change of round %s (match %s) was NOT recorded: %v",
			from, to, rd.GetID(), r.matchUUID, err)
		return
	}
	ev := matchevent.Event{
		UUID: uuid.New(), MatchUUID: r.matchUUID, SceneUUID: sc.GetID(), RoundUUID: rd.GetID(),
		Kind: matchevent.KindRoundModeChanged, Payload: payload, CreatedAt: time.Now().UTC(),
	}
	if err := r.deps.EventRepo.Insert(context.Background(), ev); err != nil {
		log.Printf("change_round_mode FAILED — the %s -> %s change of round %s (match %s) was NOT recorded: %v",
			from, to, rd.GetID(), r.matchUUID, err)
	}
}
