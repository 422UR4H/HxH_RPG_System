package game

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	"github.com/google/uuid"
)

type MapDestination interface {
	MapState(context.Context, uuid.UUID) (int64, []uuid.UUID, error)
	Destination(context.Context, uuid.UUID, uuid.UUID) (*matchboard.Board, string, error)
}

type ChangeMapPayload struct {
	MapUUID          uuid.UUID `json:"mapUuid"`
	ExpectedRevision *int64    `json:"expectedRevision"`
	ChangeScenePayload
}

func arrival(match, scene, round, id uuid.UUID, name string, at time.Time, story *time.Time) matchevent.Event {
	data := map[string]any{"mapUuid": id, "name": name}
	if story != nil {
		data["storyAt"] = clock.FormatStory(*story)
	}
	payload, _ := json.Marshal(data)
	return matchevent.Event{UUID: uuid.New(), MatchUUID: match, SceneUUID: scene, RoundUUID: round, Kind: matchevent.KindMapEntered, CreatedAt: at.UTC(), Payload: payload}
}

// O início inclui a retomada pendente pelo mestre. Recriar a sala não repete essa chegada.
func (r *Room) recordInitialMap(ctx context.Context, id uuid.UUID) {
	if id == uuid.Nil || r.deps.EventRepo == nil || r.deps.MapDestination == nil {
		return
	}
	_, name, err := r.deps.MapDestination.Destination(ctx, r.matchUUID, id)
	if err == nil {
		r.mu.RLock()
		s := r.session
		now := r.now()
		event := arrival(r.matchUUID, s.GetActiveScene().GetID(), s.GetActiveRound().GetID(), id, name, now, s.ClockSnapshot(now).StoryAt)
		r.mu.RUnlock()
		err = r.deps.EventRepo.Insert(ctx, event)
	}
	if err != nil {
		log.Printf("initial map history %s: %v", r.matchUUID, err)
	}
}

func mapEvents(match, id uuid.UUID, name string, now time.Time, p *matchsession.MapChangePlan) []matchevent.Event {
	entry := arrival(match, p.Scene.GetID(), p.Round.GetID(), id, name, now, p.Clock.StoryAt)
	var events []matchevent.Event
	if p.Pause != nil {
		ev := pauseEvent(p.Pause)
		e := entry
		e.UUID, e.Kind = ev.uuid, ev.kind
		e.Payload, _ = json.Marshal(ev.payload)
		if p.OldScene != nil {
			e.SceneUUID, e.RoundUUID = p.OldScene.GetID(), p.OldRound.GetID()
		}
		events = append(events, e)
	}
	if to := p.Clock.StoryAt; p.OldScene == nil && to != nil && !to.Equal(p.From) {
		e := entry
		e.UUID, e.Kind = uuid.New(), matchevent.KindClockAdjusted
		e.Payload, _ = json.Marshal(map[string]any{"from": clock.FormatStory(p.From), "to": clock.FormatStory(*to), "deltaSeconds": int64(to.Sub(p.From) / time.Second)})
		events = append(events, e)
	}
	// The history merges scenes and events by timestamp. Do not let random
	// event UUIDs or a scene created during planning reorder the arrival.
	if p.Scene.GetCreatedAt().After(entry.CreatedAt) {
		entry.CreatedAt = p.Scene.GetCreatedAt().UTC()
	}
	if p.Round.GetCreatedAt().After(entry.CreatedAt) {
		entry.CreatedAt = p.Round.GetCreatedAt().UTC()
	}
	entry.CreatedAt = entry.CreatedAt.Add(time.Duration(len(events)) * time.Microsecond)
	return append(events, entry)
}

// transitionMu is exclusive until all per-recipient projections have been sent.
// No database call holds r.mu. The clock checkpoint follows the same lock order as end_match.
//
// A cobrança dos status (fase 3 dos testes, PR 2): a troca que move o relógio cobra o trecho como
// o change_scene. Perda de Vida ou morte por frio pede prévia (clock_jump_preview). Reenviar
// com confirmPreview aplica a mesma simulação. A prévia sai depois das travas de gravação, que o
// deliverClockOutcome toma de novo para gravar a pausa do tempo real.
func (r *Room) handleChangeMap(c *Client, raw json.RawMessage) {
	if s, hold := r.changeMap(c, raw); hold != nil {
		r.deliverClockOutcome(c, s, clockOutcome{hold: hold})
	}
}

// changeMap faz a troca; devolve a espera (a prévia) quando a cobrança precisa do mestre.
func (r *Room) changeMap(c *Client, raw json.RawMessage) (*matchsession.MatchSession, *clockHold) {
	fail := func(code, msg string) {
		c.SendMessage(NewServerMessage(MsgTypeError, ErrorPayload{SentType: MsgTypeChangeMap, Code: code, Message: msg}))
	}
	if !r.IsMaster(c.userUUID) {
		fail("forbidden", ErrNotMaster.Error())
		return nil, nil
	}
	var p ChangeMapPayload
	if json.Unmarshal(raw, &p) != nil || p.MapUUID == uuid.Nil || p.ExpectedRevision == nil {
		fail("invalid_payload", "Confira o mapa escolhido.")
		return nil, nil
	}
	change := matchsession.MapChange{BriefInitialDescription: p.BriefInitialDescription, SceneClose: matchsession.SceneClose{BriefFinalDescription: p.BriefFinalDescription, ConfirmLongSkip: p.ConfirmLongSkip}}
	if p.Category != "" {
		category, err := enum.SceneCategoryFrom(p.Category)
		if err != nil {
			fail("invalid_payload", gameErrorText(err))
			return nil, nil
		}
		change.Category = &category
	}
	if p.StoryAt != nil {
		at, err := clock.ParseStory(*p.StoryAt)
		if err != nil {
			fail("invalid_payload", "Hora da história inválida.")
			return nil, nil
		}
		change.StoryAt = &at
	}
	r.retryBoardSight()
	r.clockPersistMu.Lock()
	defer r.clockPersistMu.Unlock()
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	s, rev, current, failed := r.session, r.mapRevision, r.mapUUID, r.boardLoadFailed
	sightPending := len(r.unwrittenObservations) != 0 || r.hiddenWritePendingLocked()
	replaced := r.clients[c.userUUID] != nil && r.clients[c.userUUID] != c
	r.mu.RUnlock()
	if r.isMatchEnded() {
		fail("match_already_ended", matchsession.ErrMatchEnded.Error())
		return nil, nil
	}
	if s == nil || r.GetState() != RoomStatePlaying {
		fail("match_not_started", "A partida ainda não começou.")
		return nil, nil
	}
	if replaced || rev != *p.ExpectedRevision {
		fail("stale_map", "O mapa mudou. Confira o destino.")
		return nil, nil
	}
	if current == p.MapUUID {
		fail("invalid_map", "Escolha outro mapa.")
		return nil, nil
	}
	if sightPending {
		fail("game_error", "Não foi possível salvar quem vê as peças. Tente trocar o mapa novamente.")
		return nil, nil
	}
	if failed || r.deps.MapDestination == nil || r.deps.MapWriter == nil {
		fail("game_error", "Não foi possível trocar o mapa agora.")
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dest, name, err := r.deps.MapDestination.Destination(ctx, r.matchUUID, p.MapUUID)
	if err != nil || dest == nil || dest.MatchUUID != r.matchUUID || dest.MapUUID != p.MapUUID {
		fail("invalid_map", "O mapa escolhido não está disponível nesta campanha.")
		return nil, nil
	}
	var memories []fog.PlayerMemory
	if r.deps.MemoryLoader != nil {
		memories, err = r.deps.MemoryLoader.FindByMatchMap(ctx, r.matchUUID, p.MapUUID)
		if err != nil {
			fail("game_error", "Não foi possível recuperar a exploração do mapa.")
			return nil, nil
		}
	}
	r.mu.Lock()
	if p.ConfirmPreview != nil && (r.clockPreview == nil || r.clockPreview.id != *p.ConfirmPreview) {
		r.mu.Unlock()
		fail("invalid_payload", previewGoneText)
		return nil, nil
	}
	now := r.now()
	var paid elapsedCharge
	if p.ConfirmPreview == nil {
		paid = r.chargeBeforeTransitionLocked(s, change, now)
		if paid.pause != nil {
			// transitionMu exclui comandos e o tick até terminar a troca.
			// Grave o aviso antes de calcular a troca a partir da pausa.
			r.mu.Unlock()
			if r.deps.ClockRepo != nil {
				r.persistClockLocked(s, pauseEvent(paid.pause), "real time dying")
			}
			r.announceElapsed(s, paid)
			paid = elapsedCharge{}
			r.mu.Lock()
		}
	}
	kind := mapPreviewKind(p.MapUUID)
	charge, hold, err := r.mapChargeLocked(s, change, kind, p.ConfirmPreview, now)
	if err == nil && hold != nil {
		hold.elapsed = paid
		r.mu.Unlock()
		return s, hold
	}
	// A fila de antes da cobrança e da troca: as duas re-derivam ações (a cobrança, de quem ela
	// tocou; a troca de cena, as mecânicas do fluxo disputado).
	before := r.queuedSnapshotLocked(s)
	var plan *matchsession.MapChangePlan
	var res *matchsession.ChargeResult
	if err == nil {
		plan, res, err = s.PlanMapChangeWithCharge(change, charge, now)
	}
	if err != nil {
		r.mu.Unlock()
		if errors.Is(err, matchsession.ErrChargePlanStale) {
			fail(previewStale, gameErrorText(err))
		} else {
			fail(clockErrorCode(err), gameErrorText(err))
		}
		return nil, nil
	}
	if p.ConfirmPreview != nil {
		r.clockPreview = nil
	}
	// A cobrança é do round ativo antes da troca (com cena nova, o que fecha).
	news := r.recordChargeLocked(res, s.GetActiveRound(), nil, nil)
	// Uma cobrança pendente (esta e o que uma gravação anterior deixou) vai inteira na transação
	// da troca, como no persistClock: a marca do retrato nunca fica à frente do livro.
	var charged appmatch.RoundCloseWrites
	var chargedSheets map[uuid.UUID]*pendingSheet
	carry := !r.unwrittenAutomatic.Empty()
	if carry {
		charged, chargedSheets = r.pendingClockChargeWritesLocked()
	}
	// Com cena nova as fintas sairão ao instalar o plano. Grave-as na
	// mesma transação sem mudar a fila se a troca falhar.
	if plan.OldScene != nil {
		for _, a := range s.PendingActions() {
			if a.Feint != nil {
				if w := r.holdCancelledActionInLocked(a, r.masterUUID, nil, false, uuid.Nil, plan.OldRound); w != nil {
					charged.Automatic.MatchID = r.matchUUID
					charged.Automatic.CancelledActions = append(charged.Automatic.CancelledActions, w.rec)
				}
			}
		}
	}
	origin, mems := r.boardSnapshotLocked()
	data := appmatch.MapChangeData{Plan: plan, Origin: origin, Destination: dest, Memories: mems, ExpectedRevision: rev, Events: mapEvents(r.matchUUID, p.MapUUID, name, now, plan), UnwrittenRoundEnds: r.unwrittenRoundEndsLocked(), Charge: charged}
	r.mu.Unlock()
	if err := r.deps.MapWriter.PersistMapChange(ctx, data); err != nil {
		log.Printf("persist map change %s (a status charge stays applied and pending for the next write): %v", r.matchUUID, err)
		// A troca não acontece, mas a cobrança já está na sessão (e pendente): a mesa a recebe.
		r.mu.Lock()
		requeued := r.requeuedByLedgerLocked(s, before, chargedCharacters(res))
		r.mu.Unlock()
		r.announceElapsed(s, paid)
		r.announceCharge(news)
		r.announceRequeued(requeued)
		fail("game_error", "Não foi possível salvar a troca de mapa.")
		return nil, nil
	}
	r.mu.Lock()
	if carry {
		r.forgetRoundCloseWritesLocked(charged, chargedSheets)
	}
	s.ApplyMapChange(plan)
	feints := r.battleFeintNoticesLocked(s.TakeBattleFeints())
	r.dyingWarning, r.deathAllowedAt = nil, nil
	s.MarkRoundPersisted()
	r.forgetRoundEndsWrittenLocked(data.UnwrittenRoundEnds)
	r.clearClockMergeLocked()
	r.clockWriteGen.Add(1)
	r.mapRevision++
	r.masterViewPieceID = ""
	r.installBoardLocked(dest, memories)
	r.rebaseMovesLocked()
	r.refreshNPCCardsLocked()
	chars := s.CharacterIDs()
	requeued := r.requeuedByLedgerLocked(s, before, chargedCharacters(res))
	r.mu.Unlock()
	r.announceBattleFeints(feints)
	r.dispatchPerPlayer(r.buildMapFullState)
	if plan.OldScene != nil {
		msg := NewServerMessage(MsgTypeSceneChanged, SceneChangedPayload{SceneID: plan.Scene.GetID(), Category: string(plan.Scene.GetCategory()), BriefInitialDescription: plan.Scene.BriefInitialDescription})
		r.dispatchPerPlayer(func(uuid.UUID, bool) *Message { return &msg })
	}
	// A cobrança já foi gravada com a troca: antes do relógio, como no change_scene.
	r.announceElapsed(s, paid)
	r.announceCharge(news)
	var pause, advance []byte
	if plan.Pause != nil {
		pause = r.clockChangedData(s, pauseChange(plan.Pause))
	}
	if to := plan.Clock.StoryAt; to != nil && (plan.OldScene != nil || !to.Equal(plan.From)) {
		kind := "set"
		if plan.OldScene != nil {
			kind = "scene"
		}
		advance = r.clockChangedData(s, ClockChangePayload{Kind: kind, From: storyPtr(plan.From), To: storyPtr(*to), DeltaSeconds: int64(to.Sub(plan.From) / time.Second)})
	}
	if pause != nil || advance != nil {
		r.broadcastInOrder(pause, advance)
	}
	r.announceRequeued(requeued)
	r.sendPendingMoves()
	r.syncStatusViews(chars)
	r.syncVitalSight()
	r.broadcastBars(s)
	return nil, nil
}

// mapPreviewKind é o comando da prévia de uma troca de mapa: preso ao destino, para uma
// confirmação com outro mapa sair velha.
func mapPreviewKind(id uuid.UUID) string { return "map:" + id.String() }

// mapChargeLocked decide a cobrança da troca de mapa (uma cobrança clock até a hora em que a troca
// deixa o relógio). A confirmação usa a prévia guardada. Se a simulação prevê perda de Vida ou
// morte por frio, pede a prévia (hold). plan nil sem hold e sem erro = nada a cobrar. O chamador segura
// r.mu (escrita) e já conferiu que confirm é a prévia de agora.
func (r *Room) mapChargeLocked(
	s *matchsession.MatchSession, change matchsession.MapChange, kind string, confirm *uuid.UUID, now time.Time,
) (*matchsession.ChargePlan, *clockHold, error) {
	if confirm != nil {
		if r.clockPreview.kind != kind {
			return nil, nil, matchsession.ErrChargePlanStale
		}
		return r.clockPreview.plan, nil, nil
	}
	plan, err := s.SimulateMapChange(change, now)
	if err != nil {
		return nil, nil, err
	}
	if plan.NeedsPreview() {
		return nil, r.previewLocked(s, kind, plan.To, plan, now), nil
	}
	return plan, nil, nil
}
