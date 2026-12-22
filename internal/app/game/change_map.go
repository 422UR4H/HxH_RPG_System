package game

import (
	"context"
	"encoding/json"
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

// Called only by StartMatch, never by registration or rehydration.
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
func (r *Room) handleChangeMap(c *Client, raw json.RawMessage) {
	fail := func(code, msg string) {
		c.SendMessage(NewServerMessage(MsgTypeError, ErrorPayload{SentType: MsgTypeChangeMap, Code: code, Message: msg}))
	}
	if !r.IsMaster(c.userUUID) {
		fail("forbidden", ErrNotMaster.Error())
		return
	}
	var p ChangeMapPayload
	if json.Unmarshal(raw, &p) != nil || p.MapUUID == uuid.Nil || p.ExpectedRevision == nil {
		fail("invalid_payload", "Confira o mapa escolhido.")
		return
	}
	change := matchsession.MapChange{BriefInitialDescription: p.BriefInitialDescription, SceneClose: matchsession.SceneClose{BriefFinalDescription: p.BriefFinalDescription, ConfirmLongSkip: p.ConfirmLongSkip}}
	if p.Category != "" {
		category, err := enum.SceneCategoryFrom(p.Category)
		if err != nil {
			fail("invalid_payload", gameErrorText(err))
			return
		}
		change.Category = &category
	}
	if p.StoryAt != nil {
		at, err := clock.ParseStory(*p.StoryAt)
		if err != nil {
			fail("invalid_payload", "Hora da história inválida.")
			return
		}
		change.StoryAt = &at
	}
	r.clockPersistMu.Lock()
	defer r.clockPersistMu.Unlock()
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	s, rev, current, failed := r.session, r.mapRevision, r.mapUUID, r.boardLoadFailed
	replaced := r.clients[c.userUUID] != nil && r.clients[c.userUUID] != c
	r.mu.RUnlock()
	if r.isMatchEnded() {
		fail("match_already_ended", matchsession.ErrMatchEnded.Error())
		return
	}
	if s == nil || r.GetState() != RoomStatePlaying {
		fail("match_not_started", "A partida ainda não começou.")
		return
	}
	if replaced || rev != *p.ExpectedRevision {
		fail("stale_map", "O mapa mudou. Confira o destino.")
		return
	}
	if current == p.MapUUID {
		fail("invalid_map", "Escolha outro mapa.")
		return
	}
	if failed || r.deps.MapDestination == nil || r.deps.MapWriter == nil {
		fail("game_error", "Não foi possível trocar o mapa agora.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dest, name, err := r.deps.MapDestination.Destination(ctx, r.matchUUID, p.MapUUID)
	if err != nil || dest == nil || dest.MatchUUID != r.matchUUID || dest.MapUUID != p.MapUUID {
		fail("invalid_map", "O mapa escolhido não está disponível nesta campanha.")
		return
	}
	var memories []fog.PlayerMemory
	if r.deps.MemoryLoader != nil {
		memories, err = r.deps.MemoryLoader.FindByMatchMap(ctx, r.matchUUID, p.MapUUID)
		if err != nil {
			fail("game_error", "Não foi possível recuperar a exploração do mapa.")
			return
		}
	}
	r.mu.Lock()
	now := r.now()
	plan, err := s.PlanMapChange(change, now)
	if err != nil {
		r.mu.Unlock()
		fail(clockErrorCode(err), gameErrorText(err))
		return
	}
	origin, mems := r.boardSnapshotLocked()
	data := appmatch.MapChangeData{Plan: plan, Origin: origin, Destination: dest, Memories: mems, ExpectedRevision: rev, Events: mapEvents(r.matchUUID, p.MapUUID, name, now, plan), UnwrittenRoundEnds: r.unwrittenRoundEndsLocked()}
	r.mu.Unlock()
	if err := r.deps.MapWriter.PersistMapChange(ctx, data); err != nil {
		log.Printf("persist map change %s: %v", r.matchUUID, err)
		fail("game_error", "Não foi possível salvar a troca de mapa.")
		return
	}
	r.mu.Lock()
	before := r.queuedSnapshotLocked(s)
	s.ApplyMapChange(plan)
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
	requeued := r.requeuedByLedgerLocked(s, before, nil)
	r.mu.Unlock()
	r.dispatchPerPlayer(r.buildMapFullState)
	if plan.OldScene != nil {
		msg := NewServerMessage(MsgTypeSceneChanged, SceneChangedPayload{SceneID: plan.Scene.GetID(), Category: string(plan.Scene.GetCategory()), BriefInitialDescription: plan.Scene.BriefInitialDescription})
		r.dispatchPerPlayer(func(uuid.UUID, bool) *Message { return &msg })
	}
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
	r.broadcastBars(s)
}
