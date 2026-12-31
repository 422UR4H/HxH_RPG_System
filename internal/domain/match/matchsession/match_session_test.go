package matchsession_test

import (
	"errors"
	"slices"
	"testing"

	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// fakePieceSource is a test double for matchsession.PiecePositionSource.
type fakePieceSource struct {
	positions map[uuid.UUID][]service.Point2D
}

func (f *fakePieceSource) PlayerPiecePositions(playerID uuid.UUID) []service.Point2D {
	return f.positions[playerID]
}

func (f *fakePieceSource) setPosition(playerID uuid.UUID, pts ...service.Point2D) {
	if f.positions == nil {
		f.positions = make(map[uuid.UUID][]service.Point2D)
	}
	f.positions[playerID] = pts
}

func TestNewMatchSession(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()

	participant := makeParticipant(matchUUID, &playerUUID)
	sheet := &csSheet.CharacterSheet{}
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{participant.Sheet.UUID: sheet}

	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})

	if s == nil {
		t.Fatal("expected non-nil MatchSession")
	}
	if s.GetActiveRound() == nil {
		t.Error("expected non-nil activeRound on new session")
	}
	if s.GetActiveRound().GetMode() != enum.Free {
		t.Error("expected initial round mode to be Free")
	}
}

func TestMatchSession_GetCharSheet(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	sheetUUID := participant.Sheet.UUID
	sheet := &csSheet.CharacterSheet{}
	// Keyed by sheet UUID: the combat entity is the character, not the player.
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{sheetUUID: sheet}
	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})

	t.Run("returns the sheet for a known character", func(t *testing.T) {
		got, err := s.GetCharSheet(sheetUUID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != sheet {
			t.Error("expected the same sheet pointer")
		}
	})

	t.Run("the player UUID is no longer a valid key", func(t *testing.T) {
		if _, err := s.GetCharSheet(playerUUID); !errors.Is(err, matchsession.ErrCharSheetNotFound) {
			t.Errorf("expected ErrCharSheetNotFound, got %v", err)
		}
	})

	t.Run("returns ErrCharSheetNotFound for an unknown character", func(t *testing.T) {
		if _, err := s.GetCharSheet(uuid.New()); !errors.Is(err, matchsession.ErrCharSheetNotFound) {
			t.Errorf("expected ErrCharSheetNotFound, got %v", err)
		}
	})
}

func TestNewMatchSession_HoldsNPCs(t *testing.T) {
	matchUUID := uuid.New()
	// An NPC: PlayerUUID nil, MasterUUID set. It used to be dropped silently.
	npc := makeParticipant(matchUUID, nil)
	masterUUID := uuid.New()
	npc.Sheet.MasterUUID = &masterUUID
	npcSheetUUID := npc.Sheet.UUID

	npcSheet := &csSheet.CharacterSheet{}
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{npcSheetUUID: npcSheet}

	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{npc})

	t.Run("the NPC sheet is reachable by sheet UUID", func(t *testing.T) {
		got, err := s.GetCharSheet(npcSheetUUID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != npcSheet {
			t.Error("expected the NPC sheet pointer")
		}
	})

	t.Run("the NPC has a CharacterStatus", func(t *testing.T) {
		st, err := s.GetCharacterStatus(npcSheetUUID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if st == nil {
			t.Fatal("expected a non-nil status")
		}
		if st.Stance != match.StanceNone {
			t.Errorf("expected StanceNone, got %q", st.Stance)
		}
	})

	t.Run("the NPC is authorized to its master, not to a player", func(t *testing.T) {
		// Authorization is per player, and an NPC has no player — its master answers for
		// it instead, so charToPlayer maps the NPC's sheet to the master. Fog memory stays
		// strictly per player, though: PlayerIDs staying empty is what proves the master
		// never landed in pMap and never picked up LOS or PlayerMemory for it.
		if got := len(s.PlayerIDs()); got != 0 {
			t.Errorf("expected no player IDs, got %d", got)
		}
		c2p := s.GetCharToPlayer()
		if len(c2p) != 1 {
			t.Fatalf("expected exactly one charToPlayer entry, got %d", len(c2p))
		}
		if got := c2p[npcSheetUUID.String()]; got != masterUUID {
			t.Errorf("expected the NPC to map to its master %v, got %v", masterUUID, got)
		}
	})
}

func TestMatchSession_GetCharacterStatus(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{participant})

	t.Run("every participant gets a status", func(t *testing.T) {
		if _, err := s.GetCharacterStatus(participant.Sheet.UUID); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("returns ErrCharacterStatusNotFound for an unknown character", func(t *testing.T) {
		if _, err := s.GetCharacterStatus(uuid.New()); !errors.Is(err, matchsession.ErrCharacterStatusNotFound) {
			t.Errorf("expected ErrCharacterStatusNotFound, got %v", err)
		}
	})

	t.Run("the status is mutable through the session", func(t *testing.T) {
		st, _ := s.GetCharacterStatus(participant.Sheet.UUID)
		st.ActionBar.RecordSpeed(20)

		again, _ := s.GetCharacterStatus(participant.Sheet.UUID)
		if len(again.ActionBar.Speeds) != 1 {
			t.Error("expected the session to hand back the same status pointer")
		}
	})
}

func TestMatchSession_CategorizeTarget(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{participant})

	t.Run("a piece CharacterID is a character", func(t *testing.T) {
		// Action.TargetID carries the piece's CharacterID, which is the sheet UUID.
		got := s.CategorizeTarget(participant.Sheet.UUID)
		if got != service.TargetKindCharacter {
			t.Errorf("expected TargetKindCharacter, got %q", got)
		}
	})

	t.Run("a wall ID is a wall segment", func(t *testing.T) {
		wallID := uuid.New()
		s.SyncMapState([]mapentity.WallSegment{{ID: wallID.String()}}, mapentity.GridShape{})

		if got := s.CategorizeTarget(wallID); got != service.TargetKindWallSegment {
			t.Errorf("expected TargetKindWallSegment, got %q", got)
		}
	})

	t.Run("anything else is unknown", func(t *testing.T) {
		if got := s.CategorizeTarget(uuid.New()); got != service.TargetKindUnknown {
			t.Errorf("expected TargetKindUnknown, got %q", got)
		}
	})
}

// ── helpers ──────────────────────────────────────────────────────────────────

func makeParticipant(matchUUID uuid.UUID, playerUUID *uuid.UUID) *match.Participant {
	return &match.Participant{
		UUID:      uuid.New(),
		MatchUUID: matchUUID,
		Sheet: csEntity.Summary{
			UUID:       uuid.New(),
			PlayerUUID: playerUUID,
		},
	}
}

// makeNPCParticipant builds a master-owned character: PlayerUUID nil, MasterUUID set. It
// never enters participants/pMap — only charToPlayer, pointing at the master.
func makeNPCParticipant(matchUUID uuid.UUID, masterUUID *uuid.UUID) *match.Participant {
	return &match.Participant{
		UUID:      uuid.New(),
		MatchUUID: matchUUID,
		Sheet: csEntity.Summary{
			UUID:       uuid.New(),
			MasterUUID: masterUUID,
		},
	}
}

// mustOpen opens the next action and hands back the turn it opened.
func mustOpen(t *testing.T, s *matchsession.MatchSession) *turn.Turn {
	t.Helper()
	tr, err := s.OpenNextAction()
	if err != nil {
		t.Fatalf("OpenNextAction: %v", err)
	}
	return tr.Opened
}

func mustCloseOpenTurn(t *testing.T, s *matchsession.MatchSession) {
	t.Helper()
	if _, err := s.CloseOpenTurn(); err != nil {
		t.Fatal(err)
	}
}

func assertModeRefusedWithOpenTurn(t *testing.T, s *matchsession.MatchSession, mode enum.RoundMode) {
	t.Helper()
	before, turnID := s.GetActiveRound().GetMode(), s.CurrentTurnID()
	if pause, err := s.SetRoundMode(mode); !errors.Is(err, matchsession.ErrModeChangeWithOpenTurn) || pause != nil {
		t.Fatalf("mode %s with an open turn: pause %v, err %v, want refusal", mode, pause, err)
	}
	if s.GetActiveRound().GetMode() != before || !s.GetActiveRound().HasOpenTurn() || s.CurrentTurnID() != turnID {
		t.Fatal("refusal changed the round or turn")
	}
}

func enqueueAttack(t *testing.T, s *matchsession.MatchSession, playerUUID, charID uuid.UUID) *action.Action {
	t.Helper()
	a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, &action.Attack{}, nil, nil, nil, nil)
	if err := s.EnqueueAction(playerUUID, a); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}
	return a
}

func mustOpenNext(t *testing.T, s *matchsession.MatchSession) *matchsession.TurnTransition {
	t.Helper()
	tr, err := s.OpenNextAction()
	if err != nil {
		t.Fatalf("OpenNextAction: %v", err)
	}
	return tr
}

// closeRoundWhenNoActionCanPay drives the round the way production does: open until the session
// reports there is nothing left that can pay, and only THEN close.
//
// Calling CloseRound directly after an open would fail with ErrRoundHasOpenTurn — the turn
// under the baton is closed by the open that finds nothing, not by the round close.
func closeRoundWhenNoActionCanPay(t *testing.T, s *matchsession.MatchSession) {
	t.Helper()
	for i := 0; i < 20; i++ {
		tr, err := s.OpenNextAction()
		if err != nil {
			t.Fatalf("OpenNextAction: %v", err)
		}
		if tr.NoActionCanPay {
			if _, err := s.CloseRound(); err != nil {
				t.Fatalf("CloseRound: %v", err)
			}
			return
		}
	}
	t.Fatal("the round never reached a point where no action can pay — the gate is letting through more than it should")
}

func makeAction(actorID uuid.UUID) *action.Action {
	return action.NewAction(actorID, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
}

// sessionWithParticipants builds a session and returns it together with the sheet UUID of
// each player's character, in the order the players were given. The tests need the sheet
// UUIDs because that is what an action's actorID carries.
func sessionWithParticipants(playerUUIDs ...uuid.UUID) (*matchsession.MatchSession, []uuid.UUID) {
	matchUUID := uuid.New()
	participants := make([]*match.Participant, len(playerUUIDs))
	charIDs := make([]uuid.UUID, len(playerUUIDs))
	for i, id := range playerUUIDs {
		pID := id
		participants[i] = makeParticipant(matchUUID, &pID)
		charIDs[i] = participants[i].Sheet.UUID
	}
	return matchsession.NewMatchSession(matchUUID, nil, participants), charIDs
}

func makeActionWithSpeed(actorID uuid.UUID, speed int) *action.Action {
	return action.NewAction(actorID, nil, uuid.Nil, nil, action.ActionSpeed{RollCheck: action.RollCheck{Result: speed}}, nil, nil, nil, nil, nil, nil, nil)
}

func TestMatchSession_EnqueueAction(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	charID := participant.Sheet.UUID
	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{participant})

	t.Run("enqueues an action whose actor is the player's character", func(t *testing.T) {
		// The combat entity is the character: actorID is the sheet UUID, the same ID the
		// board piece carries and the same ID a TargetID carries.
		a := makeAction(charID)
		if err := s.EnqueueAction(playerUUID, a); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("returns ErrParticipantNotFound for an unknown player", func(t *testing.T) {
		a := makeAction(charID)
		err := s.EnqueueAction(uuid.New(), a)
		if !errors.Is(err, matchsession.ErrParticipantNotFound) {
			t.Errorf("expected ErrParticipantNotFound, got %v", err)
		}
	})

	t.Run("a player cannot act through a character they do not own", func(t *testing.T) {
		a := makeAction(uuid.New()) // some other character
		err := s.EnqueueAction(playerUUID, a)
		if !errors.Is(err, matchsession.ErrActionActorMismatch) {
			t.Errorf("expected ErrActionActorMismatch, got %v", err)
		}
	})

	t.Run("the player UUID is no longer a valid actor", func(t *testing.T) {
		// It used to be exactly this, and it is what left the resolver unable to find the
		// actor's sheet.
		a := makeAction(playerUUID)
		err := s.EnqueueAction(playerUUID, a)
		if !errors.Is(err, matchsession.ErrActionActorMismatch) {
			t.Errorf("expected ErrActionActorMismatch, got %v", err)
		}
	})
}

func TestMatchSession_CancelAction(t *testing.T) {
	pendingIDs := func(s *matchsession.MatchSession) []uuid.UUID {
		var ids []uuid.UUID
		for _, a := range s.PendingActions() {
			ids = append(ids, a.GetID())
		}
		return ids
	}

	t.Run("a player cancels their own queued action", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		a := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if _, err := s.CancelAction(playerA, a.GetID()); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if slices.Contains(pendingIDs(s), a.GetID()) {
			t.Error("the cancelled action is still pending")
		}
	})

	t.Run("the master cancels the action of their NPC", func(t *testing.T) {
		matchUUID := uuid.New()
		masterUUID := uuid.New()
		npc := makeNPCParticipant(matchUUID, &masterUUID)
		s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{npc})
		a := makeAction(npc.Sheet.UUID)
		if err := s.EnqueueAction(masterUUID, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if _, err := s.CancelAction(masterUUID, a.GetID()); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(s.PendingActions()) != 0 {
			t.Error("the NPC action is still pending")
		}
	})

	t.Run("another player's action is refused and stays queued", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		a := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		_, err := s.CancelAction(playerB, a.GetID())
		if !errors.Is(err, matchsession.ErrActionActorMismatch) {
			t.Fatalf("err = %v, want ErrActionActorMismatch", err)
		}
		if !slices.Contains(pendingIDs(s), a.GetID()) {
			t.Error("a refused cancel removed the action")
		}
	})

	t.Run("a non-participant is refused", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		a := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		_, err := s.CancelAction(uuid.New(), a.GetID())
		if !errors.Is(err, matchsession.ErrParticipantNotFound) {
			t.Fatalf("err = %v, want ErrParticipantNotFound", err)
		}
		if len(s.PendingActions()) != 1 {
			t.Error("a refused cancel removed the action")
		}
	})

	t.Run("an unknown id answers ErrActionNotFound", func(t *testing.T) {
		playerA := uuid.New()
		s, _ := sessionWithParticipants(playerA)
		_, err := s.CancelAction(playerA, uuid.New())
		if !errors.Is(err, service.ErrActionNotFound) {
			t.Fatalf("err = %v, want ErrActionNotFound", err)
		}
	})

	t.Run("an action that already opened cannot be cancelled", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		a := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		mustOpen(t, s)
		_, err := s.CancelAction(playerA, a.GetID())
		if !errors.Is(err, service.ErrActionNotFound) {
			t.Fatalf("err = %v, want ErrActionNotFound", err)
		}
	})

	t.Run("cancelling twice: the second is ErrActionNotFound", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		a := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if _, err := s.CancelAction(playerA, a.GetID()); err != nil {
			t.Fatalf("first cancel: %v", err)
		}
		_, err := s.CancelAction(playerA, a.GetID())
		if !errors.Is(err, service.ErrActionNotFound) {
			t.Fatalf("second cancel err = %v, want ErrActionNotFound", err)
		}
	})
}

// raceSessionWithSheets is a Race session whose characters carry real sheets, so deriveSpeeds
// runs and stores SystemBias — sessionWithParticipants has none, and there the derivation is a
// no-op that would leave every bias at 0 whatever the engine decided.
func raceSessionWithSheets(t *testing.T, mode enum.RoundMode, playerUUIDs ...uuid.UUID) (*matchsession.MatchSession, []uuid.UUID) {
	t.Helper()
	matchUUID := uuid.New()
	participants := make([]*match.Participant, len(playerUUIDs))
	charIDs := make([]uuid.UUID, len(playerUUIDs))
	sheets := make(map[uuid.UUID]*csSheet.CharacterSheet, len(playerUUIDs))
	for i, id := range playerUUIDs {
		pID := id
		participants[i] = makeParticipant(matchUUID, &pID)
		charIDs[i] = participants[i].Sheet.UUID
		sheets[charIDs[i]] = buildPlainSheet(t)
	}
	s := matchsession.NewMatchSession(matchUUID, sheets, participants)
	s.GetActiveRound().SetMode(mode)
	return s, charIDs
}

func dashAction(actor uuid.UUID) *action.Action {
	return action.NewAction(actor, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, &action.Move{Category: enum.Dash, Position: [3]int{2, 2, 0}}, nil, nil, nil, nil, nil)
}

// A cancel is a swap: until the round ends, what the character does next derives its speeds
// with Disadvantage (spec 2026-10-10 §8). Only the speeds — hit, dodge, defense and damage
// are never read through the bias.
func TestMatchSession_CancelAction_MarksSwapDisadvantage(t *testing.T) {
	t.Run("declaring after a cancel in Race derives with Disadvantage, move speed included", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA)
		first := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, first); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if first.SystemBias != 0 {
			t.Fatalf("SystemBias before any cancel = %d, want 0", first.SystemBias)
		}
		if _, err := s.CancelAction(playerA, first.GetID()); err != nil {
			t.Fatalf("cancel: %v", err)
		}
		next := dashAction(chars[0])
		if err := s.EnqueueAction(playerA, next); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if next.SystemBias != -1 {
			t.Errorf("SystemBias after a cancel = %d, want -1", next.SystemBias)
		}
		if next.Move.Speed == nil || next.Move.Speed.Attempts.IsEmpty() {
			t.Error("the move speed must have been derived (and rolled) too")
		}
	})

	t.Run("the cancel returns the removed action", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA)
		a := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		got, err := s.CancelAction(playerA, a.GetID())
		if err != nil {
			t.Fatalf("cancel: %v", err)
		}
		// Sem nada empilhado, a cascata é só a própria action (D5, 2026-11-06).
		if len(got) != 1 || got[0].GetID() != a.GetID() {
			t.Errorf("returned %v, want only the cancelled action %v", got, a.GetID())
		}
	})

	t.Run("a refused cancel returns no action and marks nobody", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA, playerB)
		a := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if got, err := s.CancelAction(playerB, a.GetID()); err == nil || got != nil {
			t.Fatalf("cancel by the wrong player = (%v, %v), want (nil, error)", got, err)
		}
		next := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, next); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if next.SystemBias != 0 {
			t.Errorf("SystemBias after a refused cancel = %d, want 0", next.SystemBias)
		}
	})

	t.Run("Free marks nobody: speed is passive there", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Free, playerA)
		first := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, first); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if _, err := s.CancelAction(playerA, first.GetID()); err != nil {
			t.Fatalf("cancel: %v", err)
		}
		// The master turns Race on after the fact; the Free cancel must not come back.
		if _, err := s.SetRoundMode(enum.Race); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		next := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, next); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if next.SystemBias != 0 {
			t.Errorf("SystemBias = %d, want 0 — a Free cancel marks no one", next.SystemBias)
		}
	})

	t.Run("a Free regime ignores the mark, and Race brings it back within the same round", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA)
		first := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, first); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if _, err := s.CancelAction(playerA, first.GetID()); err != nil {
			t.Fatalf("cancel: %v", err)
		}
		// SetRoundMode keeps the round id, so the mark is still this round's. Dash's moveSpeed
		// is rolled in any regime — the gate has to be the regime, not the speed being passive.
		if _, err := s.SetRoundMode(enum.Free); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		inFree := dashAction(chars[0])
		if err := s.EnqueueAction(playerA, inFree); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if inFree.SystemBias != 0 {
			t.Errorf("Dash in Free: SystemBias = %d, want 0 — the mark only biases in Race", inFree.SystemBias)
		}
		if _, err := s.SetRoundMode(enum.Race); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		backInRace := dashAction(chars[0])
		if err := s.EnqueueAction(playerA, backInRace); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if backInRace.SystemBias != -1 {
			t.Errorf("Dash back in Race: SystemBias = %d, want -1 — the mark is still this round's", backInRace.SystemBias)
		}
	})

	t.Run("the mark ends with the round", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA)
		first := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, first); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if _, err := s.CancelAction(playerA, first.GetID()); err != nil {
			t.Fatalf("cancel: %v", err)
		}
		if _, err := s.CloseRound(); err != nil {
			t.Fatalf("CloseRound: %v", err)
		}
		next := makeAction(chars[0])
		if err := s.EnqueueAction(playerA, next); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if next.SystemBias != 0 {
			t.Errorf("SystemBias in the next round = %d, want 0", next.SystemBias)
		}
	})

	t.Run("other actions already queued and other characters are untouched", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA, playerB)
		kept, doomed := makeAction(chars[0]), makeAction(chars[0])
		for _, a := range []*action.Action{kept, doomed} {
			if err := s.EnqueueAction(playerA, a); err != nil {
				t.Fatalf("enqueue: %v", err)
			}
		}
		if _, err := s.CancelAction(playerA, doomed.GetID()); err != nil {
			t.Fatalf("cancel: %v", err)
		}
		if kept.SystemBias != 0 {
			t.Errorf("an action already queued was re-derived: SystemBias = %d, want 0", kept.SystemBias)
		}
		other := makeAction(chars[1])
		if err := s.EnqueueAction(playerB, other); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if other.SystemBias != 0 {
			t.Errorf("another character was marked: SystemBias = %d, want 0", other.SystemBias)
		}
	})
}

func TestMatchSession_CancelAction_MarksReactions(t *testing.T) {
	// playerA opens a turn targeting B's character; B (who may have cancelled something) reacts.
	openAttack := func(t *testing.T, s *matchsession.MatchSession, playerA uuid.UUID, chars []uuid.UUID) uuid.UUID {
		t.Helper()
		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1]}
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		act := mustOpen(t, s).GetAction()
		return act.GetID()
	}
	setup := func(t *testing.T) (*matchsession.MatchSession, []uuid.UUID, uuid.UUID, uuid.UUID) {
		t.Helper()
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA, playerB)
		return s, chars, playerB, openAttack(t, s, playerA, chars)
	}
	cancelOne := func(t *testing.T, s *matchsession.MatchSession, player, char uuid.UUID) {
		t.Helper()
		c := makeAction(char)
		if err := s.EnqueueAction(player, c); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		if _, err := s.CancelAction(player, c.GetID()); err != nil {
			t.Fatalf("cancel: %v", err)
		}
	}

	t.Run("a repel with nothing queued, after a cancel, derives with Disadvantage", func(t *testing.T) {
		s, chars, playerB, targetID := setup(t)
		cancelOne(t, s, playerB, chars[1])
		r := makeReactionTo(chars[1], targetID)
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if len(r.ConsumedActionIDs) != 0 {
			t.Fatalf("nothing was queued, yet consumed %v", r.ConsumedActionIDs)
		}
		if r.SystemBias != -1 {
			t.Errorf("SystemBias = %d, want -1", r.SystemBias)
		}
	})

	t.Run("an escape in Free ignores the mark", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := raceSessionWithSheets(t, enum.Race, playerA, playerB)
		cancelOne(t, s, playerB, chars[1])
		setMode(t, s, enum.Free)
		targetID := openAttack(t, s, playerA, chars)
		r := makeReactionTo(chars[1], targetID)
		r.ReactionKind = action.ReactEscape
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if r.SystemBias != 0 {
			t.Errorf("SystemBias = %d, want 0 — FinalSpeed decides an escape in Free too, but the mark is Race-only", r.SystemBias)
		}
	})

	t.Run("a repel without a cancel keeps no bias", func(t *testing.T) {
		s, chars, playerB, targetID := setup(t)
		r := makeReactionTo(chars[1], targetID)
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if r.SystemBias != 0 {
			t.Errorf("SystemBias = %d, want 0", r.SystemBias)
		}
	})

	t.Run("mark and consumption together are one Disadvantage, not two", func(t *testing.T) {
		s, chars, playerB, targetID := setup(t)
		cancelOne(t, s, playerB, chars[1])
		if err := s.EnqueueAction(playerB, makeAction(chars[1])); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		r := makeReactionTo(chars[1], targetID)
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if len(r.ConsumedActionIDs) != 1 {
			t.Fatalf("ConsumedActionIDs = %v, want the queued action", r.ConsumedActionIDs)
		}
		if r.SystemBias != -1 {
			t.Errorf("SystemBias = %d, want -1 (never -2)", r.SystemBias)
		}
	})

	t.Run("free reactions stay free even for a marked character", func(t *testing.T) {
		for _, kind := range []action.ReactionKind{action.ReactDodge, action.ReactClosedDodge, action.ReactNothing} {
			s, chars, playerB, targetID := setup(t)
			cancelOne(t, s, playerB, chars[1])
			r := makeReactionTo(chars[1], targetID)
			r.ReactionKind = kind
			if _, err := s.AttachReaction(playerB, r); err != nil {
				t.Fatalf("AttachReaction(%s): %v", kind, err)
			}
			if r.SystemBias != 0 {
				t.Errorf("%s: SystemBias = %d, want 0 — free reactions roll no speed", kind, r.SystemBias)
			}
		}
	})
}

func TestMatchSession_OpenNextAction(t *testing.T) {
	t.Run("opens Turn from highest-priority action in queue", func(t *testing.T) {
		playerA := uuid.New()
		playerB := uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)

		aHigh := makeActionWithSpeed(chars[0], 10)
		aLow := makeActionWithSpeed(chars[1], 3)
		s.EnqueueAction(playerA, aHigh) //nolint:errcheck
		s.EnqueueAction(playerB, aLow)  //nolint:errcheck

		tr, err := s.OpenNextAction()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tr.Closed != nil {
			t.Error("expected nil closed turn on first OpenNextAction")
		}
		if tr.Opened == nil {
			t.Fatal("expected non-nil opened turn")
		}
		if tr.Opened.GetAction().Speed.Result != 10 {
			t.Errorf("expected speed 10, got %d", tr.Opened.GetAction().Speed.Result)
		}
	})

	t.Run("closes previous open turn before opening next", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		s.EnqueueAction(playerA, makeActionWithSpeed(chars[0], 10)) //nolint:errcheck
		s.EnqueueAction(playerB, makeActionWithSpeed(chars[1], 5))  //nolint:errcheck

		tr1, _ := s.OpenNextAction()
		first := tr1.Opened
		tr2, err := s.OpenNextAction()
		closed := tr2.Closed
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if closed == nil {
			t.Fatal("expected closed turn to be non-nil on second call")
		}
		if closed != first {
			t.Error("expected closed turn to be the first opened turn")
		}
		if first.GetFinishedAt() == nil {
			t.Error("expected first turn to be closed")
		}
	})

	t.Run("returns service.ErrQueueEmpty when queue is empty", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		_, err := s.OpenNextAction()
		if !errors.Is(err, service.ErrQueueEmpty) {
			t.Errorf("expected ErrQueueEmpty, got %v", err)
		}
	})
}

func makeReactionTo(actorID, targetActionID uuid.UUID) *action.Action {
	return action.NewAction(actorID, nil, targetActionID, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
}

func TestMatchSession_AttachReaction(t *testing.T) {
	t.Run("attaches reaction to current turn and returns resolution", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1]} // playerB's character must be a target to react
		s.EnqueueAction(playerA, a)        //nolint:errcheck
		opened := mustOpen(t, s)
		act := opened.GetAction()
		actionID := act.GetID()

		reaction := makeReactionTo(chars[1], actionID)
		res, err := s.AttachReaction(playerB, reaction)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res == nil {
			t.Fatal("expected non-nil TurnResolution")
		}
		if len(opened.GetReactions()) != 1 {
			t.Errorf("expected 1 reaction, got %d", len(opened.GetReactions()))
		}
	})

	t.Run("returns ErrReactionNotCompatible for wrong target", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		a := makeActionWithSpeed(chars[0], 5)
		a.TargetID = []uuid.UUID{chars[0]} // must be a target to clear the new reactor check
		s.EnqueueAction(playerA, a)        //nolint:errcheck
		s.OpenNextAction()                 //nolint:errcheck

		reaction := makeReactionTo(chars[0], uuid.New()) // wrong target action ID
		_, err := s.AttachReaction(playerA, reaction)
		if !errors.Is(err, service.ErrReactionNotCompatible) {
			t.Errorf("expected ErrReactionNotCompatible, got %v", err)
		}
	})

	t.Run("refuses a reaction sent through someone else's character", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1]}
		s.EnqueueAction(playerA, a) //nolint:errcheck
		opened := mustOpen(t, s)
		act := opened.GetAction()

		// playerA drives chars[0]; chars[1] is not theirs to answer with.
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactDodge
		if _, err := s.AttachReaction(playerA, r); err == nil {
			t.Fatal("a player must not react through a character that is not theirs")
		}
	})

	t.Run("refuses a reaction from someone the action never targeted", func(t *testing.T) {
		playerA, playerB, playerC := uuid.New(), uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB, playerC)
		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1]} // C is a bystander
		s.EnqueueAction(playerA, a)        //nolint:errcheck
		opened := mustOpen(t, s)
		act := opened.GetAction()

		r := makeReactionTo(chars[2], act.GetID())
		r.ReactionKind = action.ReactDodge
		if _, err := s.AttachReaction(playerC, r); err == nil {
			t.Fatal("a bystander must not be able to react")
		}
	})

	t.Run("accepts a reaction from a target, through their own character", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1]}
		s.EnqueueAction(playerA, a) //nolint:errcheck
		opened := mustOpen(t, s)
		act := opened.GetAction()

		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactDodge
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("a target reacting through their own character: %v", err)
		}
	})

	// close_turn (Phase 5) makes "the previous turn is closed and nothing is open" a state the
	// master can sit in deliberately, unlike before when a turn only ever closed INSIDE
	// OpenNextAction/PullAction, which opened the next turn in the same critical section. Round
	// .CurrentTurn() returns the last turn regardless of finishedAt, so a stale reaction can
	// still reach it — and must be refused before anything is charged, exactly as OpenReaction
	// already refuses it (see ErrTurnAlreadyClosed there).
	t.Run("refuses a reaction attached after the turn already closed, charging nothing", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		// Race mode: chargeReactionBars and consumePendingFor only have anything to prove in
		// Race — Free never charges reaction bars at all, so the assertions below would pass
		// vacuously regardless of the guard.
		s.GetActiveRound().SetMode(enum.Race)

		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1]}
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("EnqueueAction(attacker): %v", err)
		}
		opened := mustOpen(t, s)
		act := opened.GetAction()

		// playerB's own queued action — what a paid reaction would consume from the queue.
		pending := makeActionWithSpeed(chars[1], 3)
		if err := s.EnqueueAction(playerB, pending); err != nil {
			t.Fatalf("EnqueueAction(victim pending): %v", err)
		}

		if _, err := s.CloseOpenTurn(); err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}

		balanceBefore, speedsBefore := s.BarState(chars[1], action.BarAction)
		pendingBefore := len(s.PendingActions())

		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactDodge
		_, err := s.AttachReaction(playerB, r)
		if !errors.Is(err, matchsession.ErrTurnAlreadyClosed) {
			t.Fatalf("err = %v, want ErrTurnAlreadyClosed", err)
		}

		balanceAfter, speedsAfter := s.BarState(chars[1], action.BarAction)
		if balanceAfter != balanceBefore || !slices.Equal(speedsAfter, speedsBefore) {
			t.Fatalf("attaching to a closed turn moved the reactor's bar: %v/%v -> %v/%v",
				balanceBefore, speedsBefore, balanceAfter, speedsAfter)
		}
		if got := len(s.PendingActions()); got != pendingBefore {
			t.Fatalf("attaching to a closed turn consumed the reactor's queued action: %d -> %d",
				pendingBefore, got)
		}
	})

	t.Run("a second reaction by the same character is refused, charging nothing", func(t *testing.T) {
		playerA, playerB, playerC := uuid.New(), uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB, playerC)
		if _, err := s.SetRoundMode(enum.Race); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1], chars[2]}
		if err := s.EnqueueAction(playerA, a); err != nil {
			t.Fatalf("EnqueueAction: %v", err)
		}
		opened := mustOpen(t, s)
		act := opened.GetAction()

		first := makeReactionTo(chars[1], act.GetID())
		first.ReactionKind = action.ReactDodge
		if _, err := s.AttachReaction(playerB, first); err != nil {
			t.Fatalf("first attach: %v", err)
		}
		// Something the second one could consume, if it were (wrongly) let through.
		queued := makeActionWithSpeed(chars[1], 30)
		if err := s.EnqueueAction(playerB, queued); err != nil {
			t.Fatalf("EnqueueAction(queued): %v", err)
		}
		pendingBefore := len(s.PendingActions())
		actionBalanceBefore, actionSpeedsBefore := s.BarState(chars[1], action.BarAction)
		moveBalanceBefore, moveSpeedsBefore := s.BarState(chars[1], action.BarMove)

		second := makeReactionTo(chars[1], act.GetID())
		second.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, second); !errors.Is(err, matchsession.ErrReactorAlreadyReacted) {
			t.Fatalf("second attach: err = %v, want ErrReactorAlreadyReacted", err)
		}
		if got := len(s.PendingActions()); got != pendingBefore {
			t.Fatalf("the refused attach consumed from the queue: %d -> %d", pendingBefore, got)
		}
		if got := len(opened.GetReactions()); got != 1 {
			t.Fatalf("the turn holds %d reactions, want 1", got)
		}
		// A regression that charged before the check would move the action bar (repel).
		actionBalanceAfter, actionSpeedsAfter := s.BarState(chars[1], action.BarAction)
		if actionBalanceAfter != actionBalanceBefore || !slices.Equal(actionSpeedsAfter, actionSpeedsBefore) {
			t.Fatalf("the refused attach moved the action bar: %v/%v -> %v/%v",
				actionBalanceBefore, actionSpeedsBefore, actionBalanceAfter, actionSpeedsAfter)
		}
		moveBalanceAfter, moveSpeedsAfter := s.BarState(chars[1], action.BarMove)
		if moveBalanceAfter != moveBalanceBefore || !slices.Equal(moveSpeedsAfter, moveSpeedsBefore) {
			t.Fatalf("the refused attach moved the move bar: %v/%v -> %v/%v",
				moveBalanceBefore, moveSpeedsBefore, moveBalanceAfter, moveSpeedsAfter)
		}

		// Positive control: the refusal is per character, another target still reacts.
		other := makeReactionTo(chars[2], act.GetID())
		other.ReactionKind = action.ReactDodge
		if _, err := s.AttachReaction(playerC, other); err != nil {
			t.Fatalf("a different targeted character was refused: %v", err)
		}
		if got := len(opened.GetReactions()); got != 2 {
			t.Fatalf("the turn holds %d reactions, want 2", got)
		}
	})
}

func TestMatchSession_CloseOpenTurn(t *testing.T) {
	t.Run("closes current open turn", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		s.EnqueueAction(playerA, makeActionWithSpeed(chars[0], 5)) //nolint:errcheck
		opened := mustOpen(t, s)

		tr, err := s.CloseOpenTurn()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tr.Closed == nil {
			t.Fatal("expected non-nil closed turn")
		}
		if tr.Closed != opened {
			t.Error("expected closed turn to be the opened turn")
		}
		if tr.Closed.GetFinishedAt() == nil {
			t.Error("expected finishedAt to be set")
		}
	})

	t.Run("returns ErrNoOpenTurn when no turn is open", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		_, err := s.CloseOpenTurn()
		if !errors.Is(err, matchsession.ErrNoOpenTurn) {
			t.Errorf("expected ErrNoOpenTurn, got %v", err)
		}
	})
}

func TestMatchSession_CloseRound(t *testing.T) {
	t.Run("closes round and starts a new one with same mode", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		s.EnqueueAction(playerA, makeActionWithSpeed(chars[0], 5)) //nolint:errcheck
		s.OpenNextAction()                                         //nolint:errcheck
		s.CloseOpenTurn()                                          //nolint:errcheck

		closedRound, err := s.CloseRound()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if closedRound == nil {
			t.Fatal("expected non-nil closed round")
		}
		if closedRound.GetFinishedAt() == nil {
			t.Error("expected finishedAt to be set on closed round")
		}
		if s.GetActiveRound() == closedRound {
			t.Error("expected activeRound to be a new round after CloseRound")
		}
		if s.GetActiveRound().GetMode() != enum.Free {
			t.Error("expected new round to preserve the previous round mode")
		}
	})

	t.Run("returns ErrRoundHasOpenTurn when a turn is still open", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		s.EnqueueAction(playerA, makeActionWithSpeed(chars[0], 5)) //nolint:errcheck
		s.OpenNextAction()                                         //nolint:errcheck
		// turn is still open — no CloseOpenTurn called

		_, err := s.CloseRound()
		if !errors.Is(err, matchsession.ErrRoundHasOpenTurn) {
			t.Errorf("expected ErrRoundHasOpenTurn, got %v", err)
		}
	})
}

func TestMatchSession_PullAction(t *testing.T) {
	t.Run("opens Turn for specific action UUID", func(t *testing.T) {
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		aTarget := makeActionWithSpeed(chars[0], 3)
		aOther := makeActionWithSpeed(chars[1], 10)
		s.EnqueueAction(playerA, aTarget) //nolint:errcheck
		s.EnqueueAction(playerB, aOther)  //nolint:errcheck
		targetID := aTarget.GetID()

		tr, err := s.PullAction(targetID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got := tr.Opened.GetAction()
		if got.GetID() != targetID {
			t.Errorf("expected action %v, got %v", targetID, got.GetID())
		}
	})

	t.Run("returns service.ErrActionNotFound for unknown UUID", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		_, err := s.PullAction(uuid.New())
		if !errors.Is(err, service.ErrActionNotFound) {
			t.Errorf("expected ErrActionNotFound, got %v", err)
		}
	})
}

func TestMatchSession_GetMatchUUID(t *testing.T) {
	id := uuid.New()
	s := matchsession.NewMatchSession(id, nil, nil)
	if s.GetMatchUUID() != id {
		t.Errorf("expected %v, got %v", id, s.GetMatchUUID())
	}
}

func TestMatchSession_GetActiveScene(t *testing.T) {
	s := matchsession.NewMatchSession(uuid.New(), nil, nil)
	if s.GetActiveScene() == nil {
		t.Fatal("expected non-nil active scene")
	}
	if s.GetActiveScene().GetCategory() != enum.Roleplay {
		t.Errorf("expected initial scene category Roleplay, got %v", s.GetActiveScene().GetCategory())
	}
}

func TestMatchSession_ChangeScene(t *testing.T) {
	t.Run("changes scene and resets round when no open turn", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		originalScene := s.GetActiveScene()
		originalRound := s.GetActiveRound()

		oldScene, oldRound, _, err := s.ChangeScene(enum.Battle, "Arena fight", matchsession.SceneClose{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if oldScene != originalScene {
			t.Error("expected returned old scene to be the original")
		}
		if oldRound != originalRound {
			t.Error("expected returned old round to be the original")
		}
		if oldScene.GetFinishedAt() == nil {
			t.Error("expected old scene to be closed")
		}
		if oldRound.GetFinishedAt() == nil {
			t.Error("expected old round to be closed")
		}
		if s.GetActiveScene() == originalScene {
			t.Error("expected new active scene after ChangeScene")
		}
		if s.GetActiveScene().GetCategory() != enum.Battle {
			t.Errorf("expected new scene category Battle, got %v", s.GetActiveScene().GetCategory())
		}
		if s.GetActiveRound() == originalRound {
			t.Error("expected new active round after ChangeScene")
		}
	})

	t.Run("returns ErrRoundHasOpenTurn when turn is open", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		s.EnqueueAction(playerA, makeActionWithSpeed(chars[0], 5)) //nolint:errcheck
		s.OpenNextAction()                                         //nolint:errcheck

		_, _, _, err := s.ChangeScene(enum.Battle, "desc", matchsession.SceneClose{})
		if !errors.Is(err, matchsession.ErrRoundHasOpenTurn) {
			t.Errorf("expected ErrRoundHasOpenTurn, got %v", err)
		}
	})
}

func TestMatchSession_EnqueueMasterAction(t *testing.T) {
	t.Run("enqueues master action on current open turn", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		s.EnqueueAction(playerA, makeActionWithSpeed(chars[0], 5)) //nolint:errcheck
		opened := mustOpen(t, s)

		ma := action.NewMasterAction()
		if err := s.EnqueueMasterAction(ma); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(opened.GetMasterActions()) != 1 {
			t.Errorf("expected 1 master action on turn, got %d", len(opened.GetMasterActions()))
		}
		if ma.GetHappenedAt().IsZero() {
			t.Error("expected happenedAt to be set by EnqueueMasterAction")
		}
	})

	t.Run("returns ErrNoActiveTurn when no open turn", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		ma := action.NewMasterAction()
		err := s.EnqueueMasterAction(ma)
		if !errors.Is(err, matchsession.ErrNoActiveTurn) {
			t.Errorf("expected ErrNoActiveTurn, got %v", err)
		}
	})
}

func TestMatchSession_PersistenceFlags(t *testing.T) {
	t.Run("new session has flags false", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		if s.IsRoundPersisted() {
			t.Error("expected roundPersisted false on new session")
		}
		if s.IsScenePersisted() {
			t.Error("expected scenePersisted false on new session")
		}
	})

	t.Run("MarkRoundPersisted sets both flags", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		s.MarkRoundPersisted()
		if !s.IsRoundPersisted() {
			t.Error("expected roundPersisted true after MarkRoundPersisted")
		}
		if !s.IsScenePersisted() {
			t.Error("expected scenePersisted true after MarkRoundPersisted")
		}
	})

	t.Run("NewMatchSessionWithState has flags true", func(t *testing.T) {
		sc := scene.NewScene(enum.Battle, "Arena")
		r := round.NewRound(enum.Free)
		s := matchsession.NewMatchSessionWithState(uuid.New(), nil, nil, sc, r)
		if !s.IsRoundPersisted() {
			t.Error("expected roundPersisted true from WithState ctor")
		}
		if !s.IsScenePersisted() {
			t.Error("expected scenePersisted true from WithState ctor")
		}
		if s.GetActiveScene() != sc {
			t.Error("expected same scene pointer")
		}
		if s.GetActiveRound() != r {
			t.Error("expected same round pointer")
		}
	})

	t.Run("ChangeScene resets flags to false", func(t *testing.T) {
		sc := scene.NewScene(enum.Battle, "Arena")
		r := round.NewRound(enum.Free)
		s := matchsession.NewMatchSessionWithState(uuid.New(), nil, nil, sc, r)
		_, _, _, err := s.ChangeScene(enum.Roleplay, "Town", matchsession.SceneClose{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.IsRoundPersisted() {
			t.Error("expected roundPersisted false after ChangeScene")
		}
		if s.IsScenePersisted() {
			t.Error("expected scenePersisted false after ChangeScene")
		}
	})
}

func TestSession_RecomputeVisibility_RecordsSeenWallsInMemory(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	sheetUUID := uuid.New()

	participant := &match.Participant{
		UUID:      uuid.New(),
		MatchUUID: matchUUID,
		Sheet: csEntity.Summary{
			UUID:       sheetUUID,
			PlayerUUID: &playerUUID,
		},
	}
	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{participant})

	squareGrid := mapentity.GridShape{
		Kind:      mapentity.GridKindSquare,
		Cols:      20,
		Rows:      20,
		CellSize:  64,
		SkewRatio: 1,
	}
	wall := mapentity.WallSegment{
		ID: "w1", P1: [2]float64{100, 0}, P2: [2]float64{100, 100},
		WallType: mapentity.WallTypeWall, Material: mapentity.WallMaterialStone,
		Sense: mapentity.SenseSight, HP: 100, MaxHP: 100,
	}
	s.SyncMapState([]mapentity.WallSegment{wall}, squareGrid)
	s.SyncPlayerMemories(nil, fog.FogModeExplored)

	src := &fakePieceSource{}
	src.setPosition(playerUUID, service.Point2D{X: 50, Y: 50})
	s.SetPieceSource(src)

	polys, err := s.RecomputeVisibility(playerUUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(polys) == 0 {
		t.Fatal("expected non-empty visibility polygons")
	}

	memory, ok := s.GetPlayerMemory(playerUUID)
	if !ok || !memory.Has(fog.FeatureWall, "w1") {
		t.Fatal("expected the wall in line of sight to be recorded in the player's memory")
	}

	// Second recompute from the same spot must not panic or duplicate the entry.
	if _, err := s.RecomputeVisibility(playerUUID); err != nil {
		t.Fatal(err)
	}
	memory, _ = s.GetPlayerMemory(playerUUID)
	if len(memory.Seen) != 1 {
		t.Fatalf("re-recompute from same position should not duplicate memory entries, got %d", len(memory.Seen))
	}
}

// fixedSource makes every die land on the same face, so a test can name exact numbers.
type fixedSource struct{ face int }

func (f fixedSource) RollDie(_ enum.DieSides) int { return f.face }

func TestMatchSession_GetRules(t *testing.T) {
	s := matchsession.NewMatchSession(uuid.New(), nil, nil)
	rules := s.GetRules()

	if rules.DiceSet != match.DiceSet2D10 {
		t.Errorf("DiceSet = %q, want 2d10", rules.DiceSet)
	}
	if rules.LadderStep != 10 {
		t.Errorf("LadderStep = %d, want 10", rules.LadderStep)
	}
	if rules.PassiveValue() != 11 {
		t.Errorf("PassiveValue() = %d, want 11", rules.PassiveValue())
	}
}

func TestMatchSession_EnqueueAction_RollsTheDiceOnce(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	charID := participant.Sheet.UUID
	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{participant})
	// Race mode, so actionSpeed is a real test and not the Free round's passive value —
	// this test is about dice falling, not about which mode derives what.
	s.GetActiveRound().SetMode(enum.Race)
	s.SetRollSource(fixedSource{face: 7})

	sword := enum.Sword
	atk := &action.Attack{
		Weapon: &sword,
		Hit:    action.RollCheck{SkillName: enum.Accuracy.String()},
	}
	a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, atk, nil, nil, nil, nil)

	if err := s.EnqueueAction(playerUUID, a); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	t.Run("the hit dice fell, from the match dice set", func(t *testing.T) {
		if len(a.Attack.Hit.Attempts.Primary) != 2 {
			t.Fatalf("hit Primary = %v, want 2 dice", a.Attack.Hit.Attempts.Primary)
		}
		if a.Attack.Hit.Attempts.Primary[0] != 7 {
			t.Errorf("hit die = %d, want 7 from the scripted source", a.Attack.Hit.Attempts.Primary[0])
		}
		if len(a.Attack.Hit.Attempts.Extra) != 0 {
			t.Error("os extras só caem quando um viés os pede, nunca na chegada")
		}
	})

	t.Run("the damage dice fell, from the weapon's own set", func(t *testing.T) {
		// A Sword is D10 + D4 — two dice, not the match's 2 D10 by coincidence but by the
		// weapon's own definition.
		if len(a.Attack.Damage.Attempts.Primary) != 2 {
			t.Errorf("damage Primary = %v, want the sword's 2 dice", a.Attack.Damage.Attempts.Primary)
		}
		if len(a.Attack.Damage.Attempts.Extra) != 0 {
			t.Error("damage has no advantage, so there is no extra die")
		}
	})

	t.Run("the action speed dice fell", func(t *testing.T) {
		if a.Speed.Attempts.IsEmpty() {
			t.Error("expected the actionSpeed dice to fall on arrival too")
		}
	})
}

func TestMatchSession_EnqueueAction_NeverRerolls(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{participant})
	s.SetRollSource(fixedSource{face: 3})

	a := action.NewAction(participant.Sheet.UUID, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, &action.Attack{Hit: action.RollCheck{}}, nil, nil, nil, nil)
	// Dice that already fell — the master edited, the action came back around, whatever.
	a.Attack.Hit.Attempts = action.RollAttempts{Primary: []int{10, 10}, Extra: []int{1, 1}}

	if err := s.EnqueueAction(playerUUID, a); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Attack.Hit.Attempts.Primary[0] != 10 {
		t.Error("dice that already fell must never be rolled again")
	}
}

// fixedTopFaceSource lands every die on its top face.
type fixedTopFaceSource struct{}

func (fixedTopFaceSource) RollDie(sides enum.DieSides) int { return sides.GetSides() }

func buildPlainSheet(t *testing.T) *csSheet.CharacterSheet {
	t.Helper()
	playerUUID := uuid.New()
	cs, err := csSheet.NewCharacterSheetFactory().Build(
		&playerUUID, nil, nil,
		csSheet.CharacterProfile{NickName: "Test", FullName: "Test Subject"},
		nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("factory.Build error: %v", err)
	}
	return cs
}

func currentHP(t *testing.T, cs *csSheet.CharacterSheet) int {
	t.Helper()
	bar, ok := cs.GetAllStatusBar()[enum.Health]
	if !ok {
		t.Fatal("the sheet has no health bar")
	}
	return bar.GetCurrent()
}

func TestRaceNextBlowSkipsDestroyedDoor(t *testing.T) {
	a, b, id := uuid.New(), uuid.New(), uuid.New()
	s, actors := raceSessionWithSheets(t, enum.Race, a, b)
	s.SetRollSource(fixedTopFaceSource{})
	door := mapentity.WallSegment{ID: id.String(), WallType: mapentity.WallTypeDoor, HP: 1, MaxHP: 1}
	s.SyncMapState([]mapentity.WallSegment{door}, mapentity.GridShape{})
	if err := s.EnqueueAction(a, attackBy(actors[0], id)); err != nil {
		t.Fatal(err)
	}
	mustOpen(t, s)
	if w, _ := s.GetWall(door.ID); w.HP != 1 {
		t.Fatal("preview applied damage before closing")
	}
	if err := s.EnqueueAction(b, attackBy(actors[1], id)); err != nil {
		t.Fatal(err)
	}
	tr, err := s.OpenNextAction()
	if err != nil || tr.OpenedResolution == nil {
		t.Fatalf("second attack did not open: %v", err)
	}
	if w, _ := s.GetWall(door.ID); !w.Destroyed || w.HP != 0 {
		t.Errorf("first blow did not destroy the door: %+v", w)
	}
	if got := tr.OpenedResolution.WallResults; len(got) != 0 {
		t.Errorf("second blow hit rubble: %+v", got)
	}
}

func TestMatchSession_DamageIsAppliedOnlyOnTurnClose(t *testing.T) {
	matchUUID := uuid.New()
	playerA, playerB := uuid.New(), uuid.New()
	pA := makeParticipant(matchUUID, &playerA)
	pB := makeParticipant(matchUUID, &playerB)
	attacker, victim := pA.Sheet.UUID, pB.Sheet.UUID

	sheets := map[uuid.UUID]*csSheet.CharacterSheet{
		attacker: buildPlainSheet(t),
		victim:   buildPlainSheet(t),
	}
	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{pA, pB})
	// Every die lands on its top face, so the hit clears the passive dodge of 11 for sure.
	s.SetRollSource(fixedTopFaceSource{})

	sword := enum.Sword
	atk := &action.Attack{Weapon: &sword, Hit: action.RollCheck{SkillName: enum.Accuracy.String()}}
	a := action.NewAction(attacker, []uuid.UUID{victim}, uuid.Nil, nil,
		action.ActionSpeed{RollCheck: action.RollCheck{Result: 10}},
		nil, nil, atk, nil, nil, nil, nil)

	if err := s.EnqueueAction(playerA, a); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}
	hpBefore := currentHP(t, sheets[victim])

	// Opening the turn resolves it as a dry run.
	tr, err := s.OpenNextAction()
	if err != nil {
		t.Fatalf("OpenNextAction: %v", err)
	}

	t.Run("the master sees the projection before anything is applied", func(t *testing.T) {
		if tr.OpenedResolution == nil || len(tr.OpenedResolution.CharacterResults) != 1 {
			t.Fatalf("expected one character result, got %+v", tr.OpenedResolution)
		}
		if tr.OpenedResolution.CharacterResults[0].EffectiveDamage <= 0 {
			t.Fatal("expected projected damage from a maximum-roll attack")
		}
		if got := currentHP(t, sheets[victim]); got != hpBefore {
			t.Errorf("HP = %d, want %d — a projection must not touch the sheet", got, hpBefore)
		}
	})

	projected := tr.OpenedResolution.CharacterResults[0].EffectiveDamage

	t.Run("closing the turn applies it exactly once", func(t *testing.T) {
		// Enqueue a second action so there is something to open, which closes the first.
		a2 := action.NewAction(attacker, nil, uuid.Nil, nil,
			action.ActionSpeed{RollCheck: action.RollCheck{Result: 1}},
			nil, nil, nil, nil, nil, nil, nil)
		if err := s.EnqueueAction(playerA, a2); err != nil {
			t.Fatalf("EnqueueAction: %v", err)
		}
		tr2, err := s.OpenNextAction()
		if err != nil {
			t.Fatalf("OpenNextAction: %v", err)
		}
		if tr2.Closed == nil {
			t.Fatal("expected the first turn to close")
		}
		if len(tr2.Damaged) != 1 {
			t.Fatalf("expected 1 damaged character, got %d", len(tr2.Damaged))
		}
		if tr2.Damaged[0].CharacterID != victim {
			t.Errorf("damaged = %v, want %v", tr2.Damaged[0].CharacterID, victim)
		}
		if -tr2.Damaged[0].Delta != projected {
			t.Errorf("applied %d, projected %d — they must agree", -tr2.Damaged[0].Delta, projected)
		}
		if got := currentHP(t, sheets[victim]); got != hpBefore-projected {
			t.Errorf("HP = %d, want %d", got, hpBefore-projected)
		}
	})
}

func TestMatchSession_EnqueueAction_DerivesTheSpeed(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	charID := participant.Sheet.UUID
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{charID: buildPlainSheet(t)}

	t.Run("a Race actionSpeed rolls Legerity plus the dice", func(t *testing.T) {
		s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})
		s.GetActiveRound().SetMode(enum.Race)
		s.SetRollSource(fixedSource{face: 6})

		a := action.NewAction(charID, nil, uuid.Nil, nil,
			action.ActionSpeed{RollCheck: action.RollCheck{SkillName: enum.Legerity.String()}},
			nil, nil, &action.Attack{}, nil, nil, nil, nil)
		if err := s.EnqueueAction(playerUUID, a); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Two D10 at 6 each, plus the sheet's Legerity.
		want := 12 + skillValue(t, sheets[charID], enum.Legerity)
		if a.Speed.Result != want {
			t.Errorf("Speed.Result = %d, want %d", a.Speed.Result, want)
		}
		if bars := a.Bars(); len(bars) != 1 || bars[0] != action.BarAction {
			t.Errorf("Bars() = %v, want just the action bar", bars)
		}
	})

	t.Run("a Free actionSpeed takes the passive value and rolls nothing", func(t *testing.T) {
		s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})
		// A new session starts in Free.
		s.SetRollSource(fixedSource{face: 10})

		a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, &action.Attack{}, nil, nil, nil, nil)
		if err := s.EnqueueAction(playerUUID, a); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := 11 + skillValue(t, sheets[charID], enum.Legerity)
		if a.Speed.Result != want {
			t.Errorf("Speed.Result = %d, want the passive %d — rolling has zero expected gain", a.Speed.Result, want)
		}
	})

	t.Run("a Dash rolls Accelerate into the move bar", func(t *testing.T) {
		s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})
		s.GetActiveRound().SetMode(enum.Race)
		s.SetRollSource(fixedSource{face: 4})

		a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
			nil,
			&action.Move{Category: enum.Dash, Speed: &action.RollCheck{SkillName: enum.Accelerate.String()}},
			nil, nil, nil, nil, nil)
		if err := s.EnqueueAction(playerUUID, a); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := 8 + skillValue(t, sheets[charID], enum.Accelerate)
		if a.Move.FinalSpeed != want {
			t.Errorf("Move.FinalSpeed = %d, want %d", a.Move.FinalSpeed, want)
		}
		if a.SpeedOn(action.BarMove) != want {
			t.Errorf("SpeedOn(move) = %d, want %d", a.SpeedOn(action.BarMove), want)
		}
		if bars := a.Bars(); len(bars) != 1 || bars[0] != action.BarMove {
			t.Errorf("Bars() = %v, want just the move bar", bars)
		}
	})

	t.Run("a Shift takes the passive value of Brake and consumes no dice", func(t *testing.T) {
		s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})
		s.GetActiveRound().SetMode(enum.Race)
		src := &countingSource{face: 9}
		s.SetRollSource(src)

		a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
			nil,
			&action.Move{Category: enum.Shift, Speed: &action.RollCheck{SkillName: enum.Brake.String()}},
			nil, nil, nil, nil, nil)
		if err := s.EnqueueAction(playerUUID, a); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := 11 + skillValue(t, sheets[charID], enum.Brake)
		if a.Move.FinalSpeed != want {
			t.Errorf("Move.FinalSpeed = %d, want the passive %d", a.Move.FinalSpeed, want)
		}
		if !a.Move.Speed.Attempts.IsEmpty() {
			t.Error("a Shift rolls nothing: a phantom roll here silently drains a scripted source and shifts every number downstream")
		}
	})
}

func TestMatchSession_EnqueueAction_CombinedActionKeepsBothSpeeds(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	charID := participant.Sheet.UUID
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{charID: buildPlainSheet(t)}

	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})
	s.GetActiveRound().SetMode(enum.Race)
	s.SetRollSource(fixedSource{face: 5})

	sword := enum.Sword
	a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil,
		&action.Move{Category: enum.Dash, Position: [3]int{2, 2, 0}},
		&action.Attack{Weapon: &sword, Hit: action.RollCheck{SkillName: enum.Accuracy.String()}},
		nil, nil, nil, nil)
	if err := s.EnqueueAction(playerUUID, a); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	t.Run("it stays ONE action in the queue", func(t *testing.T) {
		if pending := s.PendingActions(); len(pending) != 1 {
			t.Fatalf("queued %d actions, want 1 — an investida is a single action with the movement inside it", len(pending))
		}
	})

	t.Run("it charges both bars", func(t *testing.T) {
		bars := a.Bars()
		if len(bars) != 2 {
			t.Fatalf("Bars() = %v, want both", bars)
		}
	})

	t.Run("both speeds are derived and both survive on the action", func(t *testing.T) {
		wantAction := 10 + skillValue(t, sheets[charID], enum.Legerity)
		wantMove := 10 + skillValue(t, sheets[charID], enum.Accelerate)
		if a.SpeedOn(action.BarAction) != wantAction {
			t.Errorf("actionSpeed = %d, want %d", a.SpeedOn(action.BarAction), wantAction)
		}
		if a.SpeedOn(action.BarMove) != wantMove {
			t.Errorf("moveSpeed = %d, want %d", a.SpeedOn(action.BarMove), wantMove)
		}
	})
}

// skillValue reads a skill off a sheet the same way the engine does, so a test never hard
// codes a number the factory owns.
func skillValue(t *testing.T, cs *csSheet.CharacterSheet, name enum.SkillName) int {
	t.Helper()
	v, err := cs.GetValueForTestOfSkill(name)
	if err != nil {
		t.Fatalf("GetValueForTestOfSkill(%s): %v", name, err)
	}
	return v
}

// countingSource is a scripted source that also reports how many dice it handed out, so a
// test can prove a passive check rolled nothing.
type countingSource struct {
	face  int
	rolls int
}

func (c *countingSource) RollDie(_ enum.DieSides) int {
	c.rolls++
	return c.face
}

// scriptedFaces hands out faces in order and repeats the last one once the script runs out.
type scriptedFaces struct {
	faces []int
	i     int
}

func (s *scriptedFaces) RollDie(_ enum.DieSides) int {
	if len(s.faces) == 0 {
		return 1
	}
	if s.i >= len(s.faces) {
		return s.faces[len(s.faces)-1]
	}
	f := s.faces[s.i]
	s.i++
	return f
}

func TestMatchSession_OpenNextAction_UsesTheBarEconomy(t *testing.T) {
	matchUUID := uuid.New()
	p1UUID, p2UUID := uuid.New(), uuid.New()
	p1 := makeParticipant(matchUUID, &p1UUID)
	p2 := makeParticipant(matchUUID, &p2UUID)
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{
		p1.Sheet.UUID: buildPlainSheet(t),
		p2.Sheet.UUID: buildPlainSheet(t),
	}
	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{p1, p2})
	s.GetActiveRound().SetMode(enum.Race)

	// Two D10 per action, scripted: p1 gets 4+4 = 8, p2 gets 9+9 = 18.
	s.SetRollSource(&scriptedFaces{faces: []int{4, 4, 4, 4, 9, 9, 9, 9}})

	enqueue := func(pl uuid.UUID, charID uuid.UUID) {
		t.Helper()
		a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, &action.Attack{}, nil, nil, nil, nil)
		if err := s.EnqueueAction(pl, a); err != nil {
			t.Fatalf("EnqueueAction: %v", err)
		}
	}
	enqueue(p1UUID, p1.Sheet.UUID)
	enqueue(p2UUID, p2.Sheet.UUID)

	tr, err := s.OpenNextAction()
	if err != nil {
		t.Fatalf("OpenNextAction: %v", err)
	}

	t.Run("the faster character opens first, not whoever was inserted first", func(t *testing.T) {
		openedAction := tr.Opened.GetAction()
		if openedAction.GetActorID() != p2.Sheet.UUID {
			t.Error("p2 rolled higher and must open first — the queue finally has a priority")
		}
	})

	t.Run("the action bar priced at the slowest pending speed", func(t *testing.T) {
		price, frozen := s.GetActiveRound().Price(action.BarAction)
		if !frozen {
			t.Fatal("opening the first action must freeze the price")
		}
		want := 8 + skillValue(t, sheets[p1.Sheet.UUID], enum.Legerity)
		if price != want {
			t.Errorf("price = %d, want p1's speed %d", price, want)
		}
	})

	t.Run("the opened action was recorded as having acted", func(t *testing.T) {
		_, acted := s.BarState(p2.Sheet.UUID, action.BarAction)
		if len(acted) != 1 {
			t.Fatalf("acted = %v, want exactly the one speed that opened", acted)
		}
		_, p1Acted := s.BarState(p1.Sheet.UUID, action.BarAction)
		if len(p1Acted) != 0 {
			t.Error("a pending action must not be recorded as acted")
		}
	})
}

func TestMatchSession_OpenNextAction_ReportsThatNoActionCanPay(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	charID := participant.Sheet.UUID
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{charID: buildPlainSheet(t)}
	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})
	s.GetActiveRound().SetMode(enum.Race)
	s.SetRollSource(fixedSource{face: 5})

	a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, &action.Attack{}, nil, nil, nil, nil)
	if err := s.EnqueueAction(playerUUID, a); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}
	if _, err := s.OpenNextAction(); err != nil {
		t.Fatalf("first open: %v", err)
	}

	tr, err := s.OpenNextAction()

	t.Run("no action that can pay is a report, not an error", func(t *testing.T) {
		if err != nil {
			t.Errorf("err = %v, want nil: a Race round where no action can pay is a normal outcome", err)
		}
		if !tr.NoActionCanPay {
			t.Error("nothing pending passes its gate, so no action can pay")
		}
		if tr.Opened != nil {
			t.Error("nothing opened")
		}
	})

	t.Run("the turn under the baton still closed and still applied", func(t *testing.T) {
		if tr.Closed == nil {
			t.Error("the open turn must close on the way out, exactly as it does on a normal open")
		}
	})
}

func TestMatchSession_FreeRoundStillReportsAnEmptyQueue(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{participant})

	_, err := s.OpenNextAction()
	if !errors.Is(err, service.ErrQueueEmpty) {
		t.Errorf("err = %v, want ErrQueueEmpty: Free has no economy, so an empty queue is still an error", err)
	}
}

// TestMatchSession_OpenNextAction_RecordsBothBarsForACombinedAction is the regression the
// product owner's "one action, two bars, opened once" correction needs: recordActed loops
// a.Bars() so a combined move+attack action charges BOTH bars the moment it opens, not just
// one. A silent regression to charging a single bar would make every round average involving
// a charge/investida wrong, with nothing else in the suite to catch it.
func TestMatchSession_OpenNextAction_RecordsBothBarsForACombinedAction(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	participant := makeParticipant(matchUUID, &playerUUID)
	charID := participant.Sheet.UUID
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{charID: buildPlainSheet(t)}
	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{participant})
	s.GetActiveRound().SetMode(enum.Race)

	// actionSpeed (Legerity) draws faces[0:2], moveSpeed (Accelerate, Dash) draws faces[2:4] —
	// Roll rola só o conjunto; extras caem apenas quando um viés os pede, e aqui não há viés. The
	// attack's Hit check is pre-filled below so it draws nothing, and no Weapon means no
	// damage roll either: these 4 faces are spent on exactly the two speed checks.
	s.SetRollSource(&scriptedFaces{faces: []int{3, 3, 6, 6}})

	a := action.NewAction(charID, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil,
		&action.Move{Category: enum.Dash, Position: [3]int{2, 2, 0}},
		&action.Attack{Hit: action.RollCheck{Attempts: action.RollAttempts{Primary: []int{1, 1}}}},
		nil, nil, nil, nil)
	if err := s.EnqueueAction(playerUUID, a); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}

	wantAction := 6 + skillValue(t, sheets[charID], enum.Legerity)  // actionSpeed: 3+3
	wantMove := 12 + skillValue(t, sheets[charID], enum.Accelerate) // moveSpeed: 6+6
	if a.SpeedOn(action.BarAction) != wantAction {
		t.Fatalf("actionSpeed = %d, want %d", a.SpeedOn(action.BarAction), wantAction)
	}
	if a.SpeedOn(action.BarMove) != wantMove {
		t.Fatalf("moveSpeed = %d, want %d", a.SpeedOn(action.BarMove), wantMove)
	}

	mustOpenNext(t, s)

	t.Run("the action bar recorded exactly the action speed", func(t *testing.T) {
		_, acted := s.BarState(charID, action.BarAction)
		if len(acted) != 1 {
			t.Fatalf("action bar acted = %v, want exactly one speed", acted)
		}
		if acted[0] != wantAction {
			t.Errorf("action bar recorded %d, want %d", acted[0], wantAction)
		}
	})

	t.Run("the move bar recorded exactly the move speed", func(t *testing.T) {
		_, acted := s.BarState(charID, action.BarMove)
		if len(acted) != 1 {
			t.Fatalf("move bar acted = %v, want exactly one speed", acted)
		}
		if acted[0] != wantMove {
			t.Errorf("move bar recorded %d, want %d", acted[0], wantMove)
		}
	})

	t.Run("the two bars recorded different speeds, not the same number twice", func(t *testing.T) {
		_, actionActed := s.BarState(charID, action.BarAction)
		_, moveActed := s.BarState(charID, action.BarMove)
		if len(actionActed) == 1 && len(moveActed) == 1 && actionActed[0] == moveActed[0] {
			t.Errorf("both bars recorded %d — recordActed may be charging one bar twice instead of both", actionActed[0])
		}
	})
}

func TestMatchSession_CloseRound_SettlesTheBars(t *testing.T) {
	matchUUID := uuid.New()
	p1UUID, p2UUID := uuid.New(), uuid.New()
	p1 := makeParticipant(matchUUID, &p1UUID)
	p2 := makeParticipant(matchUUID, &p2UUID)
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{
		p1.Sheet.UUID: buildPlainSheet(t),
		p2.Sheet.UUID: buildPlainSheet(t),
	}

	newRacingSession := func(faces []int) *matchsession.MatchSession {
		s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{p1, p2})
		s.GetActiveRound().SetMode(enum.Race)
		s.SetRollSource(&scriptedFaces{faces: faces})
		return s
	}

	t.Run("a character who acted once carries the leftover", func(t *testing.T) {
		// p1 rolls 4+4 = 8, p2 rolls 7+7 = 14. Legerity is 0 on a factory sheet, so those
		// ARE the speeds. Price = 8. p2 keeps 14 − 8 = 6, under the ceiling of 8; p1 keeps 0.
		s := newRacingSession([]int{4, 4, 4, 4, 7, 7, 7, 7})
		enqueueAttack(t, s, p1UUID, p1.Sheet.UUID)
		enqueueAttack(t, s, p2UUID, p2.Sheet.UUID)

		closeRoundWhenNoActionCanPay(t, s)

		carry, acted := s.BarState(p2.Sheet.UUID, action.BarAction)
		if carry != 6 {
			t.Errorf("p2 carry = %v, want 6", carry)
		}
		if len(acted) != 0 {
			t.Error("the round's speed history must be cleared; the balance is what crosses over")
		}
		if p1Carry, _ := s.BarState(p1.Sheet.UUID, action.BarAction); p1Carry != 0 {
			t.Errorf("p1 carry = %v, want 0 — the slowest of the round starts the next one from zero", p1Carry)
		}
	})

	t.Run("the carry is capped at the round price", func(t *testing.T) {
		// Com velocidades 4 e 16, a menor alcança o piso. A sobra de 12 fica limitada a 4.
		s := newRacingSession([]int{2, 2, 2, 2, 8, 8, 8, 8})
		enqueueAttack(t, s, p1UUID, p1.Sheet.UUID)
		enqueueAttack(t, s, p2UUID, p2.Sheet.UUID)

		closeRoundWhenNoActionCanPay(t, s)

		if carry, _ := s.BarState(p2.Sheet.UUID, action.BarAction); carry != 4 {
			t.Errorf("carry = %v, want the ceiling 4 — standing time may not compound", carry)
		}
	})

	t.Run("a critical speed filters out a slow declaration without erasing its credit", func(t *testing.T) {
		// O crítico de 10 + 10 vale 40. A velocidade 4 fica abaixo do piso 10.
		s := newRacingSession([]int{2, 2, 2, 2, 10, 10, 10, 10})
		slow := enqueueAttack(t, s, p1UUID, p1.Sheet.UUID)
		fast := enqueueAttack(t, s, p2UUID, p2.Sheet.UUID)
		if got := s.BarsView(true).Provisional[action.BarAction]; got != 40 || fast.Speed.Result != 40 {
			t.Fatalf("price %d, speed %d, want 40 for both", got, fast.Speed.Result)
		}
		closeRoundWhenNoActionCanPay(t, s)
		if carry, _ := s.BarState(p1.Sheet.UUID, action.BarAction); carry != 4 || !s.IsQueued(slow.GetID()) {
			t.Errorf("slow action must wait with 4 credit, got %v", carry)
		}
		if carry, _ := s.BarState(p2.Sheet.UUID, action.BarAction); carry != 0 {
			t.Errorf("critical actor carry = %v, want 0", carry)
		}
	})

	t.Run("a character who sent nothing carries at most the passive speed", func(t *testing.T) {
		// A passiva de 11 só limita o crédito. O único declarante define o preço de 12.
		s := newRacingSession([]int{6, 6, 6, 6})
		enqueueAttack(t, s, p1UUID, p1.Sheet.UUID)

		closeRoundWhenNoActionCanPay(t, s)

		if carry, _ := s.BarState(p2.Sheet.UUID, action.BarAction); carry != 11 {
			t.Errorf("p2 carry = %v, want the passive speed 11", carry)
		}
		if carry, _ := s.BarState(p1.Sheet.UUID, action.BarAction); carry != 0 {
			t.Errorf("p1 carry = %v, want 0", carry)
		}
	})

	t.Run("a character who sent nothing can still carry the full price", func(t *testing.T) {
		s := newRacingSession([]int{5, 5, 5, 5})
		enqueueAttack(t, s, p1UUID, p1.Sheet.UUID)
		closeRoundWhenNoActionCanPay(t, s)
		if carry, _ := s.BarState(p2.Sheet.UUID, action.BarAction); carry != 10 {
			t.Errorf("p2 carry = %v, want the price 10 below the passive speed 11", carry)
		}
	})

	t.Run("a bar that never priced is left exactly as it was", func(t *testing.T) {
		s := newRacingSession([]int{6, 6, 6, 6})
		enqueueAttack(t, s, p1UUID, p1.Sheet.UUID)

		closeRoundWhenNoActionCanPay(t, s)

		if carry, _ := s.BarState(p1.Sheet.UUID, action.BarMove); carry != 0 {
			t.Errorf("move carry = %v, want 0 — nobody moved, so no round happened on that bar", carry)
		}
	})

	t.Run("an action that never reached the price keeps its full roll for the next round", func(t *testing.T) {
		// p1 acts at 7+7 = 14, pricing the bar at 14. Only THEN does p2 send an action worth
		// 1+1 = 2, which cannot pay and sits the round out.
		s := newRacingSession([]int{7, 7, 7, 7})
		enqueueAttack(t, s, p1UUID, p1.Sheet.UUID)
		mustOpenNext(t, s)

		s.SetRollSource(&scriptedFaces{faces: []int{1, 1, 1, 1}})
		enqueueAttack(t, s, p2UUID, p2.Sheet.UUID)

		pending := s.PendingActions()
		if len(pending) != 1 {
			t.Fatalf("pending = %d, want 1", len(pending))
		}
		speedBefore := pending[0].SpeedOn(action.BarAction)

		closeRoundWhenNoActionCanPay(t, s)

		after := s.PendingActions()
		if len(after) != 1 {
			t.Fatalf("pending after close = %d, want the action still queued", len(after))
		}
		if after[0].SpeedOn(action.BarAction) != speedBefore {
			t.Errorf("speed = %d, want %d unchanged: it pays nothing and goes to the next round whole",
				after[0].SpeedOn(action.BarAction), speedBefore)
		}
		if carry, _ := s.BarState(p2.Sheet.UUID, action.BarAction); carry < 0 {
			t.Errorf("carry = %v — sitting the round out must never put the bar in debt", carry)
		}
	})
}

// TestMatchSession_FreeRoundLeavesNoResidueForRace pins the promise ChangeRoundModeUC and
// combat-engine.md § "Race é alcançável" both make: switching a live round into Race starts
// the economy from that moment, and "nobody has acted" as far as the bars are concerned.
//
// It used to be false. PullAction is the one way an action opens in Free, and it recorded the
// speed into ResourceBar.Speeds unconditionally — while nothing freezes in Free and
// settleBars skips any bar that never priced. The number was therefore never charged and never
// reset. On the switch to Race it read as "this character already acted", so IsEligible took
// its second-action branch — Balance(0, [20], 20) = 0, which is not >= 20 — and the character's
// FIRST Race action was denied. Nothing pending could pay, so the round reported that no action
// can pay and closed with nothing opened.
func TestMatchSession_FreeRoundLeavesNoResidueForRace(t *testing.T) {
	playerA := uuid.New()
	s, chars := sessionWithParticipants(playerA)

	// A session starts in Free. The master opens the action by naming it — pull_action is the
	// only way an action opens in a Free round through the scheduler-less path.
	first := makeActionWithSpeed(chars[0], 20)
	if err := s.EnqueueAction(playerA, first); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}
	if _, err := s.PullAction(first.GetID()); err != nil {
		t.Fatalf("PullAction: %v", err)
	}

	if _, acted := s.BarState(chars[0], action.BarAction); len(acted) != 0 {
		t.Errorf("acted = %v after a Free round, want empty — Free prices nothing, so nothing it opens can be charged or settled", acted)
	}

	// The master turns the disputed regime on, mid-round.
	mustCloseOpenTurn(t, s)
	if _, err := s.SetRoundMode(enum.Race); err != nil {
		t.Fatalf("SetRoundMode: %v", err)
	}

	second := makeActionWithSpeed(chars[0], 20)
	if err := s.EnqueueAction(playerA, second); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}

	tr, err := s.OpenNextAction()
	if err != nil {
		t.Fatalf("OpenNextAction: %v", err)
	}
	if tr.NoActionCanPay {
		t.Fatal("the round reported that no action can pay before its first Race action ever opened")
	}
	if tr.Opened == nil {
		t.Fatal("expected the first Race action to open")
	}
	if got := tr.Opened.GetAction(); got.GetID() != second.GetID() {
		t.Errorf("opened action = %v, want %v", got.GetID(), second.GetID())
	}
}

func TestMatchSession_ModifiersExpireOnClose(t *testing.T) {
	t.Run("a duel modifier survives other characters' turns and is spent by its owner's own act", func(t *testing.T) {
		// A vida das mecânicas do fluxo disputado não é o relógio da partida (dono, 2026-12-19):
		// o fechamento do turno de outro personagem não as toca; a primeira ação do dono que usa
		// velocidade de ação as gasta quando abre. Detalhe em duel_modifiers_test.go.
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)

		status, err := s.GetCharacterStatus(chars[0])
		if err != nil {
			t.Fatalf("GetCharacterStatus: %v", err)
		}
		status.Ledger.Add(match.Modifier{
			Amount: 5, Applies: match.DimActionSpeed, Source: match.SourceSystem,
			Against: match.ScopeAnyone(), ExpiresAt: match.LifetimeNextOwnAct, Reason: "duel modifier",
		})

		// Dois turnos de B abrem e fecham: o bônus de A fica intacto.
		s.EnqueueAction(playerB, makeActionWithSpeed(chars[1], 10)) //nolint:errcheck
		mustOpen(t, s)
		s.EnqueueAction(playerB, makeActionWithSpeed(chars[1], 9)) //nolint:errcheck
		mustOpen(t, s)                                             // opening the next turn closes the first
		if got := status.Ledger.TotalAmount(match.DimActionSpeed, nil); got != 5 {
			t.Fatalf("after B's turns = %d, want 5 — another character's turn does not touch it", got)
		}

		// A própria ação de A abre: agora ele é gasto.
		s.EnqueueAction(playerA, makeActionWithSpeed(chars[0], 8)) //nolint:errcheck
		mustOpen(t, s)
		if got := status.Ledger.TotalAmount(match.DimActionSpeed, nil); got != 0 {
			t.Fatalf("after A's action opened = %d, want 0 — the owner's own act spends it", got)
		}
	})

	t.Run("a round-scoped modifier dies when the round closes", func(t *testing.T) {
		playerA := uuid.New()
		s, chars := sessionWithParticipants(playerA)
		status, err := s.GetCharacterStatus(chars[0])
		if err != nil {
			t.Fatalf("GetCharacterStatus: %v", err)
		}
		status.Ledger.Add(match.Modifier{
			Amount: 3, Applies: match.DimActionSpeed, Against: match.ScopeAnyone(),
			ExpiresAt: match.LifetimeEndOfRound, Reason: "round penalty",
		})

		// closeRoundWhenNoActionCanPay only terminates in a Race round; sessionWithParticipants starts
		// in Free with an empty queue, so it can't be used here. There is no open turn and
		// nothing pending, so CloseRound succeeds directly — and it is the exact call whose
		// expiry behaviour this subtest exists to prove.
		if _, err := s.CloseRound(); err != nil {
			t.Fatalf("CloseRound: %v", err)
		}

		if got := status.Ledger.TotalAmount(match.DimActionSpeed, nil); got != 0 {
			t.Fatalf("after the round closed = %d, want 0", got)
		}
	})
}

func TestMatchSession_ReactionCost(t *testing.T) {
	setup := func(t *testing.T) (*matchsession.MatchSession, []uuid.UUID, uuid.UUID, uuid.UUID, *action.Action) {
		t.Helper()
		playerA, playerB := uuid.New(), uuid.New()
		s, chars := sessionWithParticipants(playerA, playerB)
		if _, err := s.SetRoundMode(enum.Race); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		a := makeActionWithSpeed(chars[0], 10)
		a.TargetID = []uuid.UUID{chars[1]}
		s.EnqueueAction(playerA, a) //nolint:errcheck
		opened := mustOpen(t, s)
		act := opened.GetAction()
		return s, chars, playerA, playerB, &act
	}

	t.Run("a repel debits the action bar at attach, not at open", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		_, speeds := s.BarState(chars[1], action.BarAction)
		if len(speeds) != 1 {
			t.Fatalf("action-bar speeds = %v, want exactly one — the repel charged on arrival", speeds)
		}
		_, moveSpeeds := s.BarState(chars[1], action.BarMove)
		if len(moveSpeeds) != 0 {
			t.Fatalf("move-bar speeds = %v, want none — a repel spends the action, not the feet", moveSpeeds)
		}
	})

	// Before this fix, rollActionDice had no Repel branch at all: a repel's Attempts stayed
	// empty forever, Derive totalled skill + 0, and it landed on RungFailure every single
	// time — the one rung that ALSO gives up the passives. The hardest, most rewarding
	// reaction in the catalogue was silently the worst possible choice, always, and no test
	// in the suite caught it because every existing repel test attaches a reaction with no
	// Repel component at all (bypassing the WS mapper's own validation, which is correct for
	// those tests — they are about bar accounting, not about the roll).
	t.Run("a repel rolls its own dice on attach, the same as Defense and Dodge", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		s.SetRollSource(fixedSource{face: 10})
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactRepel
		r.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: enum.Repel.String()}}

		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if r.Repel.Attempts.IsEmpty() {
			t.Fatal("a repel must roll its own dice on arrival — its Attempts must not stay empty")
		}
	})

	t.Run("a repel that actually rolls can clear the ladder", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		// O repelir rolado passa por pelo menos 10 e ainda é um sucesso comum.
		s.SetRollSource(fixedSource{face: 10})
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactRepel
		r.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: enum.Repel.String()}}

		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}

		// ResolveReaction is not wired into MatchSession yet (Task 10's job) — this proves
		// the outcome a player would notice by feeding the reaction's now-real dice into the
		// same pure function Task 9 built and tested in isolation.
		out := service.ResolveReaction(service.ReactionInput{
			Kind:       action.ReactRepel,
			Reaction:   r,
			Target:     buildPlainSheet(t),
			AttackerID: uuid.New(),
			HitTotal:   10,
			Rules:      s.GetRules(),
		})
		if out.Ladder.Rung != service.RungSuccess || out.Ladder.Margin < 10 {
			t.Fatalf("rung = %q, want success by at least 10",
				out.Ladder.Rung)
		}
		if !out.Avoided || !out.StopsAttack {
			t.Fatal("a cleared repel must avoid the blow and stop it dead")
		}
	})

	t.Run("a closed dodge charges nothing", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactClosedDodge
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if _, speeds := s.BarState(chars[1], action.BarAction); len(speeds) != 0 {
			t.Fatalf("action-bar speeds = %v, want none — the closed dodge pays for itself", speeds)
		}
	})

	t.Run("a reaction is never refused for lack of balance", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		status, err := s.GetCharacterStatus(chars[1])
		if err != nil {
			t.Fatalf("GetCharacterStatus: %v", err)
		}
		status.ActionBar.Balance = -100 // deep in debt

		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("a reaction must never be denied for lack of balance: %v", err)
		}
	})

	t.Run("an active reaction consumes the pending action and rolls at disadvantage", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		pending := makeActionWithSpeed(chars[1], 30)
		s.EnqueueAction(playerB, pending) //nolint:errcheck

		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		for _, p := range s.PendingActions() {
			if p.GetID() == pending.GetID() {
				t.Fatal("reacting actively consumes the action that was in the queue")
			}
		}
	})

	t.Run("with nothing pending the reaction simply becomes the action", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if len(s.PendingActions()) != 0 {
			t.Fatal("there was nothing to consume")
		}
	})

	t.Run("a charged reaction names the action it consumed", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		pending := makeActionWithSpeed(chars[1], 30)
		if err := s.EnqueueAction(playerB, pending); err != nil {
			t.Fatalf("EnqueueAction: %v", err)
		}
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if len(r.ConsumedActionIDs) != 1 || r.ConsumedActionIDs[0] != pending.GetID() {
			t.Fatalf("ConsumedActionIDs = %v, want [%v]", r.ConsumedActionIDs, pending.GetID())
		}
		// The copy the turn holds says the same: the persistence and the history read it there.
		reacts := s.GetActiveRound().CurrentTurn().GetReactions()
		if len(reacts) != 1 || len(reacts[0].ConsumedActionIDs) != 1 {
			t.Fatalf("the turn's copy of the reaction lost ConsumedActionIDs: %+v", reacts)
		}
	})

	t.Run("a free reaction consumes nothing and names nothing", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		s.EnqueueAction(playerB, makeActionWithSpeed(chars[1], 30)) //nolint:errcheck
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactDodge
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if r.ConsumedActionIDs != nil {
			t.Fatalf("a free reaction consumed %v", r.ConsumedActionIDs)
		}
	})

	// A two-bar reaction must consume its one combined pending action exactly once.
	//
	// consumePendingFor loops bar by bar and asks the scheduler for the best pending action on
	// EACH bar via a fresh s.scheduleInput() per bar. The guarantee this pins is that
	// scheduleInput() hands out an ALIAS to s.activeQueue, not a copy: the combined action
	// leaves on the first bar's scan, so the second bar's scan — reading the same live queue —
	// no longer finds it and extracts nothing. A copy would risk the second scan scoring
	// against pre-extraction state, misidentifying what is left to take.
	t.Run("a two-bar reaction consumes its one combined pending action exactly once", func(t *testing.T) {
		s, chars, _, playerB, act := setup(t)
		// setup's session carries no character sheets, so EnqueueAction's own derivation is a
		// no-op (deriveSpeeds returns immediately without one) — the action-bar speed below is
		// pinned explicitly, at the same value as "second", rather than left to derive from
		// dice. That is deliberate: it forces a genuine tie on the action-bar key, and
		// BestPendingFor requires a STRICT >, so the tie goes to whichever was inserted first —
		// combined. That makes "combined is the one consumed" deterministic instead of
		// depending on whichever of the two happens to score higher.

		// The combined action: Move and Attack both filled, charging both bars as ONE action
		// (see action.Action.Bars).
		combined := action.NewAction(chars[1], nil, uuid.Nil, nil,
			action.ActionSpeed{RollCheck: action.RollCheck{Result: 5}},
			nil, &action.Move{Category: enum.Dash}, &action.Attack{}, nil, nil, nil, nil)
		if err := s.EnqueueAction(playerB, combined); err != nil {
			t.Fatalf("EnqueueAction (combined): %v", err)
		}

		// A second, separate pending action for the same character, on the action bar only —
		// so it is never a candidate on the reaction's move-bar scan (Bars() never returns
		// BarMove for an action with no Move) — and queued before the reaction. It is the
		// regression detector: if consumption ever ran twice — the combined action's ID
		// extracted once for real and once more on stale information — nothing here would
		// prove it, since a second extract-by-an-already-gone-ID is a no-op. What WOULD prove
		// a stale scan is this action vanishing too.
		second := makeActionWithSpeed(chars[1], 5)
		if err := s.EnqueueAction(playerB, second); err != nil {
			t.Fatalf("EnqueueAction (second): %v", err)
		}

		// An escape charges both bars and, in production, always carries a Move — Task 5
		// refuses a move-less one at the WS boundary. The domain layer itself does not
		// re-enforce that, but a reaction built the way one actually arrives does carry it.
		r := makeReactionTo(chars[1], act.GetID())
		r.ReactionKind = action.ReactEscape
		r.Move = &action.Move{Category: enum.Dash}
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}

		pending := s.PendingActions()
		if len(pending) != 1 || pending[0].GetID() != second.GetID() {
			t.Fatalf("pending = %v, want exactly [second] — the combined action leaves once and nothing else is touched", pending)
		}

		_, actionSpeeds := s.BarState(chars[1], action.BarAction)
		if len(actionSpeeds) != 1 {
			t.Fatalf("action-bar speeds = %v, want exactly one — the escape's own speed, recorded once", actionSpeeds)
		}
		_, moveSpeeds := s.BarState(chars[1], action.BarMove)
		if len(moveSpeeds) != 1 {
			t.Fatalf("move-bar speeds = %v, want exactly one — the escape's own speed, recorded once", moveSpeeds)
		}
		if len(r.ConsumedActionIDs) != 1 || r.ConsumedActionIDs[0] != combined.GetID() {
			t.Fatalf("ConsumedActionIDs = %v, want [%v] — the combined action, once", r.ConsumedActionIDs, combined.GetID())
		}
	})

	// AttachReaction used to consume the queue and charge the bars BEFORE roundOrch.
	// AttachReaction checked that the reaction's ReactToID still names the current turn's
	// action — reachable whenever the master opens the next turn while a target is still
	// composing. A stale ReactToID must be refused with nothing spent: the check has to run
	// before anything is consumed, derived or charged, not after.
	t.Run("a stale ReactToID leaves the queue and both bars untouched", func(t *testing.T) {
		s, chars, _, playerB, _ := setup(t)
		pending := makeActionWithSpeed(chars[1], 30)
		if err := s.EnqueueAction(playerB, pending); err != nil {
			t.Fatalf("EnqueueAction: %v", err)
		}

		r := makeReactionTo(chars[1], uuid.New()) // stale: matches no current action
		r.ReactionKind = action.ReactRepel
		if _, err := s.AttachReaction(playerB, r); !errors.Is(err, service.ErrReactionNotCompatible) {
			t.Fatalf("expected ErrReactionNotCompatible, got %v", err)
		}

		found := false
		for _, p := range s.PendingActions() {
			if p.GetID() == pending.GetID() {
				found = true
			}
		}
		if !found {
			t.Fatal("a refused reaction must not consume the queued action")
		}
		if _, speeds := s.BarState(chars[1], action.BarAction); len(speeds) != 0 {
			t.Fatalf("action-bar speeds = %v, want none — a refused reaction must not charge", speeds)
		}
		if _, speeds := s.BarState(chars[1], action.BarMove); len(speeds) != 0 {
			t.Fatalf("move-bar speeds = %v, want none — a refused reaction must not charge", speeds)
		}
	})
}

// TestMatchSession_RepelBonusAppliesAgainstTheReadOpponent é o teste que liga a escrita à leitura
// do bônus do repelir: resolveRepel guarda o saldo positivo ScopeOnly(atacante) no ledger
// do alvo (escrita, reaction_collision.go), e deriveSpeeds é o único leitor de um ledger
// DimActionSpeed em produção (leitura, match_session.go). Antes de os alvos chegarem ao
// deriveSpeeds, o ledger era lido contra ninguém (hoje Scope.AppliesToAny com um conjunto vazio),
// o que responde não para scopeOnly em toda leitura: o bônus não contava contra ninguém, nunca — o
// maior prêmio do catálogo não fazia nada. Isto prova que os dois caminhos concordam: o bônus conta
// contra o oponente exato contra quem foi ganho, e contra mais ninguém. As duas ações de X esperam
// na fila sem abrir, então nenhuma gasta o bônus (ele só é gasto quando a ação abre).
func TestMatchSession_RepelBonusAppliesAgainstTheReadOpponent(t *testing.T) {
	matchUUID := uuid.New()
	playerA, playerX, playerC := uuid.New(), uuid.New(), uuid.New()
	pA := makeParticipant(matchUUID, &playerA)
	pX := makeParticipant(matchUUID, &playerX)
	pC := makeParticipant(matchUUID, &playerC)
	charA, charX, charC := pA.Sheet.UUID, pX.Sheet.UUID, pC.Sheet.UUID

	sheets := map[uuid.UUID]*csSheet.CharacterSheet{
		charA: buildPlainSheet(t),
		charX: buildPlainSheet(t),
		charC: buildPlainSheet(t),
	}
	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{pA, pX, pC})

	if _, err := s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	s.SetRollSource(fixedSource{face: 6})
	accA := skillValue(t, sheets[charA], enum.Accuracy)
	repX := skillValue(t, sheets[charX], enum.Repel)
	legX := skillValue(t, sheets[charX], enum.Legerity)

	// Velocidades iguais a 12. Acerto 5 e repelir 19 deixam saldo de 14.
	atk := &action.Attack{
		Hit:    action.RollCheck{SkillName: enum.Accuracy.String(), Attempts: action.RollAttempts{Primary: []int{3, 2}}},
		Damage: action.RollCheck{Attempts: action.RollAttempts{Primary: []int{1, 1}}},
	}
	a := action.NewAction(charA, []uuid.UUID{charX}, uuid.Nil, nil,
		action.ActionSpeed{},
		nil, nil, atk, nil, nil, nil, nil)
	if err := s.EnqueueAction(playerA, a); err != nil {
		t.Fatalf("EnqueueAction (attack): %v", err)
	}
	opened := mustOpen(t, s)
	openedAction := opened.GetAction()
	actionID := openedAction.GetID()

	hitTotal := 5 + accA
	repelTotal := 19 + repX // 10+9: sem crítico, para o total ser só a soma
	margin := repelTotal - hitTotal
	r := action.NewAction(charX, nil, actionID, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	r.ReactionKind = action.ReactRepel
	r.Repel = &action.Repel{RollCheck: action.RollCheck{
		SkillName: enum.Repel.String(),
		Attempts:  action.RollAttempts{Primary: []int{10, 9}},
	}}
	if _, err := s.AttachReaction(playerX, r); err != nil {
		t.Fatalf("AttachReaction: %v", err)
	}
	if _, _, err := s.OpenReaction(r.GetID()); err != nil {
		t.Fatalf("OpenReaction: %v", err)
	}

	// Fecha o turno 1: applyResolution escreve o bônus no ledger de X, onde ele fica até o
	// próximo ato do próprio X que usa velocidade de ação (LifetimeNextOwnAct).
	if _, err := s.CloseOpenTurn(); err != nil {
		t.Fatalf("CloseOpenTurn: %v", err)
	}

	against := func(targetID uuid.UUID) int {
		t.Helper()
		// Um ataque de mãos nuas, como o repelir: só um golpe com o que repeliu carrega o bônus.
		bare := &action.Attack{Hit: action.RollCheck{SkillName: enum.Accuracy.String()}}
		act := action.NewAction(charX, []uuid.UUID{targetID}, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, bare, nil, nil, nil, nil)
		if err := s.EnqueueAction(playerX, act); err != nil {
			t.Fatalf("EnqueueAction: %v", err)
		}
		return act.Speed.Result
	}

	base := 12 + legX // 6+6, sem bônus
	speedAgainstThirdParty := against(charC)
	speedAgainstOpponent := against(charA)

	if speedAgainstThirdParty != base {
		t.Errorf("actionSpeed against a third character = %d, want %d — the bonus is scoped to the opponent it was earned against, not anyone",
			speedAgainstThirdParty, base)
	}
	if want := base + margin; speedAgainstOpponent != want {
		t.Errorf("actionSpeed against the read opponent = %d, want %d — the banked repel bonus must count",
			speedAgainstOpponent, want)
	}
}

// attackFixture is a session holding one attacker, one victim and one enqueued attack against
// the victim. Every die lands on its top face (fixedTopFaceSource), so the hit always clears
// the passive dodge and the damage numbers are exact instead of lucky.
type attackFixture struct {
	session *matchsession.MatchSession
	victim  *csSheet.CharacterSheet
}

// victimHealth reads the victim's current HP straight off the sheet the session holds.
func (f *attackFixture) victimHealth() int {
	bar, ok := f.victim.GetAllStatusBar()[enum.Health]
	if !ok {
		panic("victim sheet has no health bar")
	}
	return bar.GetCurrent()
}

func newAttackFixture(t *testing.T) *attackFixture {
	t.Helper()
	matchUUID := uuid.New()
	playerA, playerB := uuid.New(), uuid.New()
	pA := makeParticipant(matchUUID, &playerA)
	pB := makeParticipant(matchUUID, &playerB)
	attacker, victim := pA.Sheet.UUID, pB.Sheet.UUID

	victimSheet := buildPlainSheet(t)
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{
		attacker: buildPlainSheet(t),
		victim:   victimSheet,
	}
	s := matchsession.NewMatchSession(matchUUID, sheets, []*match.Participant{pA, pB})
	s.SetRollSource(fixedTopFaceSource{})

	sword := enum.Sword
	atk := &action.Attack{Weapon: &sword, Hit: action.RollCheck{SkillName: enum.Accuracy.String()}}
	a := action.NewAction(attacker, []uuid.UUID{victim}, uuid.Nil, nil,
		action.ActionSpeed{RollCheck: action.RollCheck{Result: 10}},
		nil, nil, atk, nil, nil, nil, nil)

	if err := s.EnqueueAction(playerA, a); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}
	return &attackFixture{session: s, victim: victimSheet}
}

func TestCloseOpenTurnAppliesDamage(t *testing.T) {
	t.Run("an explicit close applies the damage the implicit one would have", func(t *testing.T) {
		f := newAttackFixture(t) // existing helper: attacker, victim, one enqueued attack
		before := f.victimHealth()

		if _, err := f.session.OpenNextAction(); err != nil {
			t.Fatalf("OpenNextAction: %v", err)
		}
		if f.victimHealth() != before {
			t.Fatalf("HP moved while the turn was open: %d → %d", before, f.victimHealth())
		}

		tr, err := f.session.CloseOpenTurn()
		if err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		if tr.Closed == nil {
			t.Fatal("CloseOpenTurn returned no closed turn")
		}
		if tr.ClosedResolution == nil {
			t.Fatal("CloseOpenTurn returned no settled resolution — it skipped closeOpenTurn")
		}
		if len(tr.Damaged) == 0 {
			t.Fatal("CloseOpenTurn applied no damage — it skipped closeOpenTurn")
		}
		if f.victimHealth() >= before {
			t.Fatalf("HP did not move on close: %d → %d", before, f.victimHealth())
		}
	})

	t.Run("closing with no open turn is an error, not a silent no-op", func(t *testing.T) {
		f := newAttackFixture(t)
		if _, err := f.session.CloseOpenTurn(); !errors.Is(err, matchsession.ErrNoOpenTurn) {
			t.Fatalf("CloseOpenTurn with nothing open = %v, want ErrNoOpenTurn", err)
		}
	})
}

// TestMatchSession_EnqueueAction_MasterPlaysNPC covers the master-through-NPC path added to
// indexParticipants/EnqueueAction. The NPC only ever enters charToPlayer, pointing at its
// master, and never participants/pMap — so ownership via charToPlayer has to be checked
// BEFORE the participants gate, or the master is rejected before that check is ever reached.
func TestMatchSession_EnqueueAction_MasterPlaysNPC(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	masterUUID := uuid.New()

	player := makeParticipant(matchUUID, &playerUUID)
	npc := makeNPCParticipant(matchUUID, &masterUUID)
	playerCharID := player.Sheet.UUID
	npcCharID := npc.Sheet.UUID

	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{player, npc})

	t.Run("master acts through the NPC", func(t *testing.T) {
		a := makeAction(npcCharID)
		if err := s.EnqueueAction(masterUUID, a); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		found := false
		for _, pending := range s.PendingActions() {
			if pending == a {
				found = true
				break
			}
		}
		if !found {
			t.Error("expected the master's action to be in PendingActions")
		}
	})

	t.Run("a player cannot act through the NPC", func(t *testing.T) {
		a := makeAction(npcCharID)
		err := s.EnqueueAction(playerUUID, a)
		if !errors.Is(err, matchsession.ErrActionActorMismatch) {
			t.Errorf("expected ErrActionActorMismatch, got %v", err)
		}
	})

	t.Run("the master cannot act through a player's character", func(t *testing.T) {
		a := makeAction(playerCharID)
		err := s.EnqueueAction(masterUUID, a)
		if !errors.Is(err, matchsession.ErrParticipantNotFound) {
			t.Errorf("expected ErrParticipantNotFound, got %v", err)
		}
	})

	t.Run("an outsider still gets ErrParticipantNotFound", func(t *testing.T) {
		a := makeAction(playerCharID)
		err := s.EnqueueAction(uuid.New(), a)
		if !errors.Is(err, matchsession.ErrParticipantNotFound) {
			t.Errorf("expected ErrParticipantNotFound, got %v", err)
		}
	})

	t.Run("an insider asking for someone else's character still gets ErrActionActorMismatch", func(t *testing.T) {
		a := makeAction(uuid.New()) // some other character
		err := s.EnqueueAction(playerUUID, a)
		if !errors.Is(err, matchsession.ErrActionActorMismatch) {
			t.Errorf("expected ErrActionActorMismatch, got %v", err)
		}
	})

	t.Run("the NPC stays out of pMap: PlayerIDs does not include the master", func(t *testing.T) {
		for _, id := range s.PlayerIDs() {
			if id == masterUUID {
				t.Error("expected PlayerIDs to not contain the master's UUID — the NPC must stay out of pMap")
			}
		}
	})
}

// TestMatchSession_AttachReaction_MasterReactsThroughNPC puts an NPC in the reactor's seat.
// AttachReaction reads the same charToPlayer bridge EnqueueAction does, so the master
// answering an attack aimed at its own NPC has to be accepted — and the NPC must stay
// unanswerable by anyone else, even a player who is otherwise in the match.
func TestMatchSession_AttachReaction_MasterReactsThroughNPC(t *testing.T) {
	matchUUID := uuid.New()
	playerUUID := uuid.New()
	masterUUID := uuid.New()

	player := makeParticipant(matchUUID, &playerUUID)
	npc := makeNPCParticipant(matchUUID, &masterUUID)
	playerCharID := player.Sheet.UUID
	npcCharID := npc.Sheet.UUID

	s := matchsession.NewMatchSession(matchUUID, nil, []*match.Participant{player, npc})

	a := makeActionWithSpeed(playerCharID, 10)
	a.TargetID = []uuid.UUID{npcCharID} // the NPC must be targeted to be allowed to answer
	s.EnqueueAction(playerUUID, a)      //nolint:errcheck
	opened := mustOpen(t, s)
	act := opened.GetAction()

	t.Run("a player cannot react through the NPC", func(t *testing.T) {
		r := makeReactionTo(npcCharID, act.GetID())
		r.ReactionKind = action.ReactDodge
		if _, err := s.AttachReaction(playerUUID, r); !errors.Is(err, matchsession.ErrReactionActorMismatch) {
			t.Errorf("expected ErrReactionActorMismatch, got %v", err)
		}
	})

	t.Run("the master reacts through its NPC", func(t *testing.T) {
		r := makeReactionTo(npcCharID, act.GetID())
		r.ReactionKind = action.ReactDodge
		res, err := s.AttachReaction(masterUUID, r)
		if err != nil {
			t.Fatalf("the master answering for its own NPC: %v", err)
		}
		if res == nil {
			t.Fatal("expected non-nil TurnResolution")
		}
		if len(opened.GetReactions()) != 1 {
			t.Errorf("expected 1 reaction, got %d", len(opened.GetReactions()))
		}
	})
}

// TestMatchSession_AddNPC covers the in-memory half of putting a master-controlled character
// into a LIVE session — the live equivalent of what indexParticipants does for an NPC row at
// construction (see TestNewMatchSession_HoldsNPCs). Task 1 of the live-NPC slice; the use case
// and the WS verb that call this under the room's write lock are separate tasks.
func TestMatchSession_AddNPC(t *testing.T) {
	t.Run("puts the NPC in the session, mapped to its master, outside PlayerIDs", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		npcSheetUUID := uuid.New()
		masterUUID := uuid.New()
		npcSheet := buildPlainSheet(t)

		if err := s.AddNPC(npcSheetUUID, npcSheet, masterUUID); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		got, err := s.GetCharSheet(npcSheetUUID)
		if err != nil {
			t.Fatalf("GetCharSheet: %v", err)
		}
		if got != npcSheet {
			t.Error("expected the same sheet pointer")
		}
		if _, err := s.GetCharacterStatus(npcSheetUUID); err != nil {
			t.Fatalf("GetCharacterStatus: %v", err)
		}
		if !slices.Contains(s.CharacterIDs(), npcSheetUUID) {
			t.Error("expected CharacterIDs to contain the NPC")
		}
		if got := s.GetCharToPlayer()[npcSheetUUID.String()]; got != masterUUID {
			t.Errorf("expected charToPlayer[%s] = %s, got %s", npcSheetUUID, masterUUID, got)
		}
		if slices.Contains(s.PlayerIDs(), masterUUID) {
			t.Error("expected PlayerIDs to not contain the master — the NPC has no player")
		}
	})

	t.Run("a character already in the session cannot be added again", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		npcSheetUUID := uuid.New()
		masterUUID := uuid.New()
		if err := s.AddNPC(npcSheetUUID, buildPlainSheet(t), masterUUID); err != nil {
			t.Fatalf("unexpected error on first AddNPC: %v", err)
		}
		originalStatus, err := s.GetCharacterStatus(npcSheetUUID)
		if err != nil {
			t.Fatalf("GetCharacterStatus: %v", err)
		}

		err = s.AddNPC(npcSheetUUID, buildPlainSheet(t), uuid.New())
		if !errors.Is(err, matchsession.ErrCharacterAlreadyInSession) {
			t.Errorf("expected ErrCharacterAlreadyInSession, got %v", err)
		}

		// Nothing was reset: the original status is the SAME pointer, not a fresh one.
		again, err := s.GetCharacterStatus(npcSheetUUID)
		if err != nil {
			t.Fatalf("GetCharacterStatus after rejected re-add: %v", err)
		}
		if again != originalStatus {
			t.Error("expected the original CharacterStatus pointer to survive a rejected re-add")
		}
	})

	t.Run("charToPlayer is copy-on-write: an earlier snapshot never sees the new entry", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		before := s.GetCharToPlayer()
		beforeLen := len(before)

		npcSheetUUID := uuid.New()
		if err := s.AddNPC(npcSheetUUID, buildPlainSheet(t), uuid.New()); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(before) != beforeLen {
			t.Errorf("expected the earlier snapshot's len to stay %d, got %d — charToPlayer was mutated in place",
				beforeLen, len(before))
		}
		if _, ok := before[npcSheetUUID.String()]; ok {
			t.Error("expected the earlier snapshot to not contain the new entry — charToPlayer was mutated in place")
		}
	})

	t.Run("invalid input is rejected and writes nothing", func(t *testing.T) {
		validSheetUUID := uuid.New()
		validMaster := uuid.New()
		validSheet := buildPlainSheet(t)

		cases := []struct {
			name       string
			sheetUUID  uuid.UUID
			sheet      *csSheet.CharacterSheet
			masterUUID uuid.UUID
		}{
			{"Nil sheetUUID", uuid.Nil, validSheet, validMaster},
			{"nil sheet", validSheetUUID, nil, validMaster},
			{"Nil masterUUID", validSheetUUID, validSheet, uuid.Nil},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				s := matchsession.NewMatchSession(uuid.New(), nil, nil)
				before := s.GetCharToPlayer()
				beforeLen := len(before)

				err := s.AddNPC(c.sheetUUID, c.sheet, c.masterUUID)
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				if len(s.CharacterIDs()) != 0 {
					t.Error("expected nothing written to statuses")
				}
				if len(s.GetCharToPlayer()) != beforeLen {
					t.Error("expected nothing written to charToPlayer")
				}
			})
		}
	})

	t.Run("a live NPC can enqueue an action through its master", func(t *testing.T) {
		s := matchsession.NewMatchSession(uuid.New(), nil, nil)
		npcSheetUUID := uuid.New()
		masterUUID := uuid.New()
		if err := s.AddNPC(npcSheetUUID, buildPlainSheet(t), masterUUID); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		a := makeAction(npcSheetUUID)
		if err := s.EnqueueAction(masterUUID, a); err != nil {
			t.Fatalf("EnqueueAction through a live NPC: %v", err)
		}
		found := false
		for _, pending := range s.PendingActions() {
			if pending == a {
				found = true
				break
			}
		}
		if !found {
			t.Error("expected the master's action to be in PendingActions")
		}
	})
}

func TestPullMissingActionKeepsOpenTurn(t *testing.T) {
	f := newDeathFixture(t)
	a := mustEnqueue(t, f.session, f.playerB, moveBy(f.b))
	if _, err := f.session.CancelAction(f.playerB, a.GetID()); err != nil {
		t.Fatal(err)
	}
	hp := f.healthBar(t).GetCurrent()
	tr, err := f.session.PullAction(a.GetID())
	if !errors.Is(err, service.ErrActionNotFound) || tr.Closed != nil || f.session.CurrentTurnID() != f.turn.GetID() || f.healthBar(t).GetCurrent() != hp {
		t.Fatalf("stale pull applied the turn: %v", err)
	}
	if f.close(t).Closed != f.turn || f.healthBar(t).GetCurrent() != hp-f.damage {
		t.Fatal("explicit close did not settle exactly once")
	}
}

func TestPullSucceedsWhenTheBlowKillsTheQueuedActor(t *testing.T) {
	f := newDeathFixture(t)
	a := mustEnqueue(t, f.session, f.playerB, moveBy(f.b))
	f.setHP(t, f.healthBar(t).GetMin())
	tr, err := f.session.PullAction(a.GetID())
	if err != nil || tr.Closed != f.turn || tr.Opened != nil || len(tr.DeathDrops) != 1 || f.session.IsQueued(a.GetID()) {
		t.Fatalf("expected only a close and cancellation, got %v, %v", tr, err)
	}
}
