package game_test

import (
	"context"
	"encoding/json"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	matchDomain "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	fogentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	scene "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	pkgAuth "github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// fakeBoardStore is the board repository the e2e tests share between rooms. Handing the SAME
// store to a second room is how a test simulates a server restart: memory goes, the store
// stays (spec §4.3, B14; see combatFixture.seedBoard and TestE2E_TheLobbyReloadsTheBoardOnMasterReconnect).
type fakeBoardStore struct {
	mu     sync.Mutex
	boards map[uuid.UUID]*matchboard.Board
	// saves counts every call to Save (added by T3), so a test can assert the board WAS or
	// WAS NOT persisted without a second test double.
	saves int
	// loads counts every call to Load: a room loads the board once at birth (and in the lobby on
	// every master connect), so a new load after the match started is a NEW room.
	loads int
	// holdNext, when set, makes the NEXT Save block (before writing anything) until the
	// channel is closed, after closing heldSave to say it is waiting. One-shot: the Save that
	// takes it clears it. Lets a test keep a save in flight while something else races it.
	holdNext chan struct{}
	heldSave chan struct{}
}

// holdNextSave arms holdNext and returns (entered, release): entered closes once the next Save
// is blocked; closing release lets it finish.
func (s *fakeBoardStore) holdNextSave() (entered <-chan struct{}, release chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holdNext = make(chan struct{})
	s.heldSave = make(chan struct{})
	return s.heldSave, s.holdNext
}

// remove deletes the match's row, the way a detach followed by no attach leaves the match with
// nothing for LoadMatchBoardUC to return.
func (s *fakeBoardStore) remove(matchUUID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.boards, matchUUID)
}

func (s *fakeBoardStore) Load(_ context.Context, matchUUID uuid.UUID) (*matchboard.Board, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loads++
	b, ok := s.boards[matchUUID]
	if !ok {
		return nil, nil
	}
	cp := *b
	cp.Pieces = append([]mapentity.Piece(nil), b.Pieces...)
	cp.Walls = append([]mapentity.WallSegment(nil), b.Walls...)
	return &cp, nil
}

// seed puts a board directly into the store, bypassing Save — for a test to set up state the
// server will read back on register, the same way a real match_boards row would already exist
// before the room comes up.
func (s *fakeBoardStore) seed(matchUUID uuid.UUID, b *matchboard.Board) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.boards == nil {
		s.boards = map[uuid.UUID]*matchboard.Board{}
	}
	s.boards[matchUUID] = b
}

// Save stores a COPY of the board (so a caller's later mutation of its own Pieces/Walls
// slices cannot reach back into the store) and counts the call — matchboarduc.SaveMatchBoardUC
// writes the row first, so this is also what a real Repository.Save satisfies for
// matchboarduc.ISaveBoardRepository.
func (s *fakeBoardStore) Save(_ context.Context, b *matchboard.Board) error {
	s.mu.Lock()
	hold, held := s.holdNext, s.heldSave
	s.holdNext, s.heldSave = nil, nil
	s.mu.Unlock()
	if hold != nil {
		close(held)
		<-hold
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.boards == nil {
		s.boards = map[uuid.UUID]*matchboard.Board{}
	}
	cp := *b
	cp.Pieces = append([]mapentity.Piece(nil), b.Pieces...)
	cp.Walls = append([]mapentity.WallSegment(nil), b.Walls...)
	s.boards[b.MatchUUID] = &cp
	s.saves++
	return nil
}

// saveCount returns how many times Save was called, for a test to assert the board WAS (or
// WAS NOT) persisted.
func (s *fakeBoardStore) saveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves
}

// awaitSaves espera, até d, que Save tenha rodado ao menos n vezes. O relay de uma peça sai
// antes da gravação (handlePieceRemoved/piece_moved relayam e depois persistem, no mesmo read
// pump): quem espera o relay ainda pode ler a contagem antes da gravação. A conferência exata
// (nem mais, nem menos) continua com quem chama.
func (s *fakeBoardStore) awaitSaves(n int, d time.Duration) {
	deadline := time.Now().Add(d)
	for s.saveCount() < n && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
}

// loadCount returns how many times Load was called.
func (s *fakeBoardStore) loadCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loads
}

func newFakeBoardStore() *fakeBoardStore {
	return &fakeBoardStore{boards: map[uuid.UUID]*matchboard.Board{}}
}

// fakeMemoryStore is the player-memory repository the e2e tests share between rooms — the
// same sharing shape as fakeBoardStore, and for the same reason: a second Room built over the
// SAME store is how a test simulates a server restart (spec §4.3, B3; see combatFixture.restart).
type fakeMemoryStore struct {
	mu    sync.Mutex
	byKey map[string]fogentity.PlayerMemory // keyed by matchID|mapID|playerID
}

func memoryKey(matchID, mapID, playerID uuid.UUID) string {
	return matchID.String() + "|" + mapID.String() + "|" + playerID.String()
}

func (s *fakeMemoryStore) Upsert(_ context.Context, m fogentity.PlayerMemory) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byKey == nil {
		s.byKey = map[string]fogentity.PlayerMemory{}
	}
	cp := m
	cp.Seen = maps.Clone(m.Seen)
	s.byKey[memoryKey(m.MatchID, m.MapID, m.PlayerID)] = cp
	return nil
}

func (s *fakeMemoryStore) FindByMatchMap(_ context.Context, matchID, mapID uuid.UUID) ([]fogentity.PlayerMemory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []fogentity.PlayerMemory{}
	prefix := matchID.String() + "|" + mapID.String() + "|"
	for k, m := range s.byKey {
		if strings.HasPrefix(k, prefix) {
			cp := m
			cp.Seen = maps.Clone(m.Seen)
			out = append(out, cp)
		}
	}
	return out, nil
}

func (s *fakeMemoryStore) DeleteByMatch(_ context.Context, matchID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := matchID.String() + "|"
	for k := range s.byKey {
		if strings.HasPrefix(k, prefix) {
			delete(s.byKey, k)
		}
	}
	return nil
}

func newFakeMemoryStore() *fakeMemoryStore {
	return &fakeMemoryStore{byKey: map[string]fogentity.PlayerMemory{}}
}

// fakeSheetOwnership answers GetCharacterSheetRelationshipUUIDs for RoomDeps.SheetOwnership —
// the lobby's server-side piece ownership check (spec §4.3, "Quem move o quê", B14): the
// lobby has no charToPlayer, so handlePieceMoved reads a sheet's own PlayerUUID instead. An
// unmapped sheet UUID answers with the zero RelationshipUUIDs (no player, no master) rather
// than an error — no test needs a distinguishable not-found case today, and a zero PlayerUUID
// already fails the ownership check the same way a real not-found would.
type fakeSheetOwnership struct {
	mu     sync.Mutex
	byUUID map[uuid.UUID]csEntity.RelationshipUUIDs
	// blockFor/entered/release back armBlock — uuid.Nil means no block is armed. See armBlock.
	blockFor uuid.UUID
	entered  chan struct{}
	release  chan struct{}
}

func newFakeSheetOwnership() *fakeSheetOwnership {
	return &fakeSheetOwnership{byUUID: map[uuid.UUID]csEntity.RelationshipUUIDs{}}
}

// setPlayer records that sheetUUID belongs to playerUUID — the only relationship the lobby
// check reads (MasterUUID/CampaignUUID are AddMatchNPCUC's concern, not this one's).
func (s *fakeSheetOwnership) setPlayer(sheetUUID, playerUUID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pid := playerUUID
	s.byUUID[sheetUUID] = csEntity.RelationshipUUIDs{PlayerUUID: &pid}
}

// armBlock makes the NEXT GetCharacterSheetRelationshipUUIDs call for sheetUUID block until
// the returned release func is called — simulating that ownership read still being "in
// flight", unlocked, while something else concurrently mutates the board (regression test for
// review round 1, Important 1: the TOCTOU between handlePieceMoved's unlocked ownership check
// and its write). The returned channel closes once the blocked call has actually started
// waiting, so a caller can synchronize on the block being live instead of racing a sleep
// against it.
func (s *fakeSheetOwnership) armBlock(sheetUUID uuid.UUID) (entered <-chan struct{}, release func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blockFor = sheetUUID
	s.entered = make(chan struct{})
	s.release = make(chan struct{})
	enteredCh, releaseCh := s.entered, s.release
	return enteredCh, func() { close(releaseCh) }
}

func (s *fakeSheetOwnership) GetCharacterSheetRelationshipUUIDs(
	_ context.Context, id uuid.UUID,
) (csEntity.RelationshipUUIDs, error) {
	s.mu.Lock()
	blockFor, entered, release := s.blockFor, s.entered, s.release
	s.mu.Unlock()
	if blockFor != uuid.Nil && id == blockFor {
		close(entered)
		<-release
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byUUID[id], nil
}

type mockMatchRepo struct {
	masterUUID uuid.UUID
	err        error
}

func (m *mockMatchRepo) GetMatchMaster(_ context.Context, _ uuid.UUID) (uuid.UUID, error) {
	return m.masterUUID, m.err
}

func (m *mockMatchRepo) IsStarted(_ context.Context, _ uuid.UUID) (bool, error) {
	return false, nil
}

type mockEnrollmentChecker struct {
	enrolled bool
	err      error
}

func (m *mockEnrollmentChecker) IsPlayerEnrolledInMatch(_ context.Context, _, _ uuid.UUID) (bool, error) {
	return m.enrolled, m.err
}

type mockStartMatchUC struct {
	err error
}

func (m *mockStartMatchUC) Start(_ context.Context, _, _ uuid.UUID) error {
	return m.err
}

type mockKickPlayerUC struct {
	err error
}

func (m *mockKickPlayerUC) Kick(_ context.Context, _, _, _ uuid.UUID) error {
	return m.err
}

type mockInitSessionUCHandler struct{}

func (m *mockInitSessionUCHandler) Init(_ context.Context, _ uuid.UUID) (*matchsession.MatchSession, error) {
	return matchsession.NewMatchSession(uuid.New(), nil, nil), nil
}

type mockOpenNextActionUCHandler struct{}

func (m *mockOpenNextActionUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID) (*appmatch.OpenNextActionResult, error) {
	return nil, nil
}

type mockPullActionUCHandler struct{}

func (m *mockPullActionUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID, _ uuid.UUID) (*appmatch.PullActionResult, error) {
	return nil, nil
}

type mockEnqueueActionUCHandler struct{}

func (m *mockEnqueueActionUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _ uuid.UUID, _ *action.Action, _ *matchsession.ChainSpec) error {
	return nil
}

type mockAttachReactionUCHandler struct{}

func (m *mockAttachReactionUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _ uuid.UUID, _ *action.Action, _ *matchsession.ChainSpec) (*appmatch.AttachReactionResult, error) {
	return nil, nil
}

type mockOpenReactionUCHandler struct{}

func (m *mockOpenReactionUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID) (*appmatch.OpenReactionResult, error) {
	return nil, nil
}

type mockCloseTurnUCHandler struct{}

func (m *mockCloseTurnUCHandler) Execute(
	_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID, _ bool,
) (*appmatch.CloseTurnResult, error) {
	return nil, nil
}

type mockChangeSceneUCHandler struct{}

func (m *mockChangeSceneUCHandler) Simulate(_ *matchsession.MatchSession, _, _ uuid.UUID, _ matchsession.SceneClose) (*matchsession.ChargePlan, error) {
	return nil, nil
}

func (m *mockChangeSceneUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID, _ enum.SceneCategory, _ string, _ matchsession.SceneClose, _ *matchsession.ChargePlan) (*scene.Scene, *roundentity.Round, *clock.Pause, *matchsession.ChargeResult, error) {
	return scene.NewScene(enum.Roleplay, ""), roundentity.NewRound(enum.Free), nil, nil, nil
}

// mockRoundRepoHandler is a no-op round repository, except it records every closed turn
// ID PersistTurnClose was called with — tests that need to assert a turn actually reached
// persistence (rather than just that Execute returned no error) read persistedTurnIDs()
// instead of adding a second test double. It also records d.Overrides per turn, keyed by
// turn ID: the override end-to-end test (TestE2E_OverrideReachesPersistTurnClose) needs to
// see what room.go's drain-under-lock actually handed to PersistTurnClose, not just that a
// turn ID arrived.
type mockRoundRepoHandler struct {
	mu             sync.Mutex
	persistedTurns []uuid.UUID
	overrides      map[uuid.UUID][]matchDomain.OverriddenValue
	ensuredRounds  []uuid.UUID
	ensuredScenes  []uuid.UUID
	// closedScenes records every CloseSceneAndRound call as a {scene, round} pair — what
	// change_scene writes back.
	closedScenes [][2]uuid.UUID
	sceneCloses  []sceneCloseCall
	// turnRounds maps each persisted turn to the round PersistTurnClose was told it closed in.
	turnRounds map[uuid.UUID]uuid.UUID
	// handed keeps every *Scene/*Round pointer the room handed EnsureSceneAndRound and
	// PersistTurnClose, so a test can prove the gateway got a copy and not the session's live
	// objects (F4: the gateway reads them after r.mu is released).
	handed []any
	// masterActions keeps, per persisted turn, the master actions PersistTurnClose was handed
	// to write in the turn's own transaction — what the master did inside that open turn.
	masterActions map[uuid.UUID][]masteraction.Record
	// boards keeps, per persisted turn, the board PersistTurnClose was handed to write in the
	// turn's own transaction (nil entry = no board handed).
	boards map[uuid.UUID]*matchboard.Board
	// boardStore/memoryStore, when set, receive the board and memories of every SUCCESSFUL
	// PersistTurnClose — what the real gateway writes in the turn's transaction — so a test
	// reading the store (or a restart loading from it) sees what a close persisted.
	boardStore  *fakeBoardStore
	memoryStore *fakeMemoryStore
	// sheetRows, when set, receives the status bars of every SUCCESSFUL PersistTurnClose — the
	// character_sheets rows the real gateway updates in the turn's transaction — so a restart
	// rebuilding its sheets from it sees the HP a close persisted, and a failed close none.
	sheetRows *recordingStatusWriter
	// failPersist, when set, makes PersistTurnClose fail and write NOTHING — a rolled-back
	// transaction.
	failPersist error
	// closes keeps every SUCCESSFUL PersistTurnClose's data, in order — what FindMatchHistory
	// hands back, the way the real gateway reads back what the close wrote.
	closes []appmatch.TurnCloseData
	// roundCloses keeps every SUCCESSFUL PersistRoundClose — round ends written with the round
	// born after them (or being written) in one transaction.
	roundCloses []roundCloseCall
	// failRoundClose, when set, makes PersistRoundClose fail and write nothing.
	failRoundClose error
	// failEnsure, when set, makes EnsureSceneAndRound fail and write nothing; failedEnsures
	// counts the calls it refused. failCloseScene does the same for CloseSceneAndRound.
	failEnsure     error
	failedEnsures  int
	failCloseScene error
}

// setFailEnsure makes every later EnsureSceneAndRound fail with err (nil restores success).
func (m *mockRoundRepoHandler) setFailEnsure(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failEnsure = err
}

// failedEnsureCount returns how many EnsureSceneAndRound calls failEnsure refused.
func (m *mockRoundRepoHandler) failedEnsureCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.failedEnsures
}

// setFailCloseScene makes every later CloseSceneAndRound fail with err (nil restores success).
func (m *mockRoundRepoHandler) setFailCloseScene(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failCloseScene = err
}

// roundCloseCall is one PersistRoundClose: the round ends it wrote closed, then the scene and the
// round written after them. closed is the last end — the round that ended in that command.
type roundCloseCall struct {
	ends   []appmatch.RoundEnd
	scene  *scene.Scene
	closed *roundentity.Round
	next   *roundentity.Round
	clock  *clock.Snapshot
	writes appmatch.RoundCloseWrites
}

// setFailRoundClose makes every later PersistRoundClose fail with err (nil restores success).
func (m *mockRoundRepoHandler) setFailRoundClose(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failRoundClose = err
}

// boardFor returns the board PersistTurnClose received for one closed turn.
func (m *mockRoundRepoHandler) boardFor(turnID uuid.UUID) (*matchboard.Board, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.boards[turnID]
	return b, ok && b != nil
}

// setFailPersist makes every later PersistTurnClose fail with err (nil restores success).
func (m *mockRoundRepoHandler) setFailPersist(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failPersist = err
}

// masterActionsFor returns the master actions PersistTurnClose received for one closed turn.
func (m *mockRoundRepoHandler) masterActionsFor(turnID uuid.UUID) []masteraction.Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]masteraction.Record(nil), m.masterActions[turnID]...)
}

// allMasterActions returns every master action PersistTurnClose received, whatever its turn.
func (m *mockRoundRepoHandler) allMasterActions() []masteraction.Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []masteraction.Record
	for _, recs := range m.masterActions {
		all = append(all, recs...)
	}
	return all
}

// handedPointers returns every *Scene/*Round the room handed this repository.
func (m *mockRoundRepoHandler) handedPointers() []any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]any(nil), m.handed...)
}

// roundOfPersistedTurn returns the round PersistTurnClose wrote turnID under.
func (m *mockRoundRepoHandler) roundOfPersistedTurn(turnID uuid.UUID) (uuid.UUID, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rd, ok := m.turnRounds[turnID]
	return rd, ok
}

func (m *mockRoundRepoHandler) PersistTurnClose(ctx context.Context, d appmatch.TurnCloseData) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failPersist != nil {
		return m.failPersist
	}
	if m.boards == nil {
		m.boards = map[uuid.UUID]*matchboard.Board{}
	}
	m.boards[d.Turn.GetID()] = d.Board
	if d.Board != nil && m.boardStore != nil {
		if err := m.boardStore.Save(ctx, d.Board); err != nil {
			return err
		}
	}
	if m.sheetRows != nil {
		for _, sb := range d.StatusBars {
			if err := m.sheetRows.UpdateStatusBars(ctx, sb.CharacterID.String(), sb.Health, sb.Stamina, sb.Aura); err != nil {
				return err
			}
		}
	}
	if m.memoryStore != nil {
		for _, mem := range d.Memories {
			if err := m.memoryStore.Upsert(ctx, mem); err != nil {
				return err
			}
		}
	}
	m.persistedTurns = append(m.persistedTurns, d.Turn.GetID())
	if m.overrides == nil {
		m.overrides = map[uuid.UUID][]matchDomain.OverriddenValue{}
	}
	m.overrides[d.Turn.GetID()] = d.Overrides
	if m.masterActions == nil {
		m.masterActions = map[uuid.UUID][]masteraction.Record{}
	}
	m.masterActions[d.Turn.GetID()] = append([]masteraction.Record(nil), d.MasterActions...)
	if m.turnRounds == nil {
		m.turnRounds = map[uuid.UUID]uuid.UUID{}
	}
	m.turnRounds[d.Turn.GetID()] = d.Round.GetID()
	m.handed = append(m.handed, d.Scene, d.Round)
	for _, e := range d.UnwrittenRoundEnds {
		m.handed = append(m.handed, e.Scene, e.Round)
	}
	if d.NextRound != nil {
		m.handed = append(m.handed, d.NextRound)
	}
	m.closes = append(m.closes, d)
	return nil
}

// closeData returns the data of every successful PersistTurnClose, in order.
func (m *mockRoundRepoHandler) closeData() []appmatch.TurnCloseData {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]appmatch.TurnCloseData(nil), m.closes...)
}

// persistedTurnIDs returns a snapshot of every turn ID PersistTurnClose was called with.
func (m *mockRoundRepoHandler) persistedTurnIDs() []uuid.UUID {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]uuid.UUID(nil), m.persistedTurns...)
}

// overridesFor returns the Overrides PersistTurnClose received for one closed turn.
func (m *mockRoundRepoHandler) overridesFor(turnID uuid.UUID) []matchDomain.OverriddenValue {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.overrides[turnID]
}
func (m *mockRoundRepoHandler) FindActiveSession(_ context.Context, _ uuid.UUID) (*matchsession.ActiveSessionData, error) {
	return nil, nil
}
func (m *mockRoundRepoHandler) CloseSceneAndRound(_ context.Context, _ uuid.UUID, end appmatch.RoundEnd, clk *clock.Snapshot, w appmatch.RoundCloseWrites) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failCloseScene != nil {
		return m.failCloseScene
	}
	m.closedScenes = append(m.closedScenes, [2]uuid.UUID{end.Scene.GetID(), end.Round.GetID()})
	m.sceneCloses = append(m.sceneCloses, sceneCloseCall{end: end, clock: clk, writes: w})
	m.handed = append(m.handed, end.Scene, end.Round)
	return nil
}

// sceneCloseCall is one successful CloseSceneAndRound: the closed pair and the clock written with it.
type sceneCloseCall struct {
	end    appmatch.RoundEnd
	clock  *clock.Snapshot
	writes appmatch.RoundCloseWrites
}

// sceneCloseCalls returns a snapshot of every successful CloseSceneAndRound.
func (m *mockRoundRepoHandler) sceneCloseCalls() []sceneCloseCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sceneCloseCall(nil), m.sceneCloses...)
}

// closedScenePairs returns a snapshot of every {scene, round} CloseSceneAndRound was called with.
func (m *mockRoundRepoHandler) closedScenePairs() [][2]uuid.UUID {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][2]uuid.UUID(nil), m.closedScenes...)
}

// EnsureSceneAndRound is a no-op that records the scene and round it was asked to ensure —
// what the room calls when a scene or round is born, and before writing a master action or an
// event (spec §4.5, §4.8).
func (m *mockRoundRepoHandler) EnsureSceneAndRound(_ context.Context, _ uuid.UUID, sc *scene.Scene, rd *roundentity.Round) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failEnsure != nil {
		m.failedEnsures++
		return m.failEnsure
	}
	m.ensuredRounds = append(m.ensuredRounds, rd.GetID())
	m.ensuredScenes = append(m.ensuredScenes, sc.GetID())
	m.handed = append(m.handed, sc, rd)
	return nil
}

// PersistRoundClose records round ends and the round written after them, written together.
func (m *mockRoundRepoHandler) PersistRoundClose(
	_ context.Context, _ uuid.UUID, ends []appmatch.RoundEnd, sc *scene.Scene, next *roundentity.Round, clk *clock.Snapshot,
	w appmatch.RoundCloseWrites,
) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failRoundClose != nil {
		return m.failRoundClose
	}
	call := roundCloseCall{ends: append([]appmatch.RoundEnd(nil), ends...), scene: sc, next: next, clock: clk, writes: w}
	if len(ends) > 0 {
		call.closed = ends[len(ends)-1].Round
	}
	m.roundCloses = append(m.roundCloses, call)
	for _, e := range ends {
		m.handed = append(m.handed, e.Scene, e.Round)
	}
	m.handed = append(m.handed, sc, next)
	return nil
}

// roundCloseCalls returns a snapshot of every PersistRoundClose call.
func (m *mockRoundRepoHandler) roundCloseCalls() []roundCloseCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]roundCloseCall(nil), m.roundCloses...)
}

// ensuredSceneIDs returns a snapshot of every scene ID EnsureSceneAndRound was called with.
func (m *mockRoundRepoHandler) ensuredSceneIDs() []uuid.UUID {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]uuid.UUID(nil), m.ensuredScenes...)
}

// ensuredRoundIDs returns a snapshot of every round ID EnsureSceneAndRound was called with.
func (m *mockRoundRepoHandler) ensuredRoundIDs() []uuid.UUID {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]uuid.UUID(nil), m.ensuredRounds...)
}

// FindMatchHistory reads back what the successful closes persisted, as the real gateway
// does: the turn, its action and reactions, the settled resolution and the views recorded live
// (MoveViews, LandingViews). Scenes and rounds in the order their first turn closed.
func (m *mockRoundRepoHandler) FindMatchHistory(_ context.Context, _ uuid.UUID) ([]appmatch.HistoryScene, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	scenes := []appmatch.HistoryScene{}
	for _, d := range m.closes {
		si := -1
		for i := range scenes {
			if scenes[i].UUID == d.Scene.GetID() {
				si = i
			}
		}
		if si < 0 {
			scenes = append(scenes, appmatch.HistoryScene{UUID: d.Scene.GetID()})
			si = len(scenes) - 1
		}
		sc := &scenes[si]
		ri := -1
		for i := range sc.Rounds {
			if sc.Rounds[i].UUID == d.Round.GetID() {
				ri = i
			}
		}
		if ri < 0 {
			sc.Rounds = append(sc.Rounds, appmatch.HistoryRound{UUID: d.Round.GetID(), Mode: string(d.Round.GetMode())})
			ri = len(sc.Rounds) - 1
		}
		opened := make(map[uuid.UUID]time.Time)
		for _, id := range d.Turn.OpenedReactionIDs() {
			if at, ok := d.Turn.ReactionOpenedAt(id); ok {
				opened[id] = at
			}
		}
		sc.Rounds[ri].Turns = append(sc.Rounds[ri].Turns, appmatch.HistoryTurn{
			UUID: d.Turn.GetID(), CreatedAt: d.Turn.GetOpenedAt(), FinishedAt: *d.Turn.GetFinishedAt(),
			ActionHiddenFrom: d.ActionHiddenFrom, ReactionHiddenFrom: d.ReactionHiddenFrom, ReactionOpenedAt: opened,
			Action: *d.Action, Reactions: d.Turn.GetReactions(), Resolution: d.Resolution,
			MoveViews: d.MoveViews, LandingViews: d.LandingViews,
		})
	}
	return scenes, nil
}

type mockEnqueueMasterActionUCHandler struct{}

func (m *mockEnqueueMasterActionUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID, _ *action.MasterAction) error {
	return nil
}

type mockChangeRoundModeUCHandler struct{}

func (m *mockChangeRoundModeUCHandler) Execute(_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID, _ enum.RoundMode) (*clock.Pause, error) {
	return nil, nil
}

type mockEditActionUCHandler struct{}

func (m *mockEditActionUCHandler) Execute(
	_ context.Context, _ *matchsession.MatchSession, _, _ uuid.UUID, _ *action.MasterAction,
	_ *appmatch.EscapeLandingEdit,
) (*appmatch.EditActionResult, error) {
	// Non-nil: a test that actually exercises edit_action through a room built with this mock
	// must fail on an assertion, not panic on a nil-pointer dereference of the result.
	return &appmatch.EditActionResult{Resolution: &service.TurnResolution{}, TurnID: uuid.New()}, nil
}

func setupTestServer(masterUUID uuid.UUID, enrolled bool) (*httptest.Server, *game.Hub) {
	hub := game.NewHub()
	go hub.Run()

	matchRepo := &mockMatchRepo{masterUUID: masterUUID}
	enrollmentRepo := &mockEnrollmentChecker{enrolled: enrolled}
	startUC := &mockStartMatchUC{}
	kickUC := &mockKickPlayerUC{}
	handler := game.NewHandler(
		hub, matchRepo, enrollmentRepo,
		game.RoomDeps{
			StartMatchUC:          startUC,
			KickPlayerUC:          kickUC,
			InitSessionUC:         &mockInitSessionUCHandler{},
			OpenNextActionUC:      &mockOpenNextActionUCHandler{},
			PullActionUC:          &mockPullActionUCHandler{},
			EnqueueActionUC:       &mockEnqueueActionUCHandler{},
			AttachReactionUC:      &mockAttachReactionUCHandler{},
			OpenReactionUC:        &mockOpenReactionUCHandler{},
			CloseTurnUC:           &mockCloseTurnUCHandler{},
			ChangeSceneUC:         &mockChangeSceneUCHandler{},
			RoundRepo:             &mockRoundRepoHandler{},
			EnqueueMasterActionUC: &mockEnqueueMasterActionUCHandler{},
			ChangeRoundModeUC:     &mockChangeRoundModeUCHandler{},
			EditActionUC:          &mockEditActionUCHandler{},
		},
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", handler.HandleWebSocket)

	server := httptest.NewServer(mux)
	return server, hub
}

func connectWS(t *testing.T, serverURL string, userUUID uuid.UUID, matchUUID uuid.UUID) *websocket.Conn {
	t.Helper()

	token, err := pkgAuth.GenerateToken(userUUID)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(serverURL, "http") +
		"/ws?token=" + token +
		"&match_uuid=" + matchUUID.String() +
		"&nickname=testplayer"

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		if resp != nil {
			t.Fatalf("websocket dial failed with status %d: %v", resp.StatusCode, err)
		}
		t.Fatalf("websocket dial failed: %v", err)
	}
	return conn
}

func readMessage(t *testing.T, conn *websocket.Conn) game.Message {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("failed to read message: %v", err)
	}
	var msg game.Message
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("failed to unmarshal message: %v", err)
	}
	return msg
}

func TestHandlerRejectsNoToken(t *testing.T) {
	masterUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	matchUUID := uuid.New()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") +
		"/ws?match_uuid=" + matchUUID.String()

	_, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatal("expected connection to fail without token")
	}
	if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
}

func TestHandlerRejectsNoMatchUUID(t *testing.T) {
	masterUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	token, _ := pkgAuth.GenerateToken(masterUUID)
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws?token=" + token

	_, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatal("expected connection to fail without match_uuid")
	}
	if resp != nil && resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestHandlerRejectsUnenrolledPlayer(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, false)
	defer server.Close()
	defer hub.Stop()

	matchUUID := uuid.New()
	token, _ := pkgAuth.GenerateToken(playerUUID)
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") +
		"/ws?token=" + token +
		"&match_uuid=" + matchUUID.String()

	_, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatal("expected connection to fail for unenrolled player")
	}
	if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403, got %d", resp.StatusCode)
	}
}

func TestMasterCanConnect(t *testing.T) {
	masterUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, false)
	defer server.Close()
	defer hub.Stop()

	conn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer conn.Close() //nolint:errcheck

	msg := readMessage(t, conn)
	if msg.Type != game.MsgTypeRoomState {
		t.Errorf("expected room_state message, got %s", msg.Type)
	}

	var roomState game.RoomStatePayload
	if err := json.Unmarshal(msg.Payload, &roomState); err != nil {
		t.Fatalf("failed to unmarshal room state: %v", err)
	}
	if roomState.State != "lobby" {
		t.Errorf("expected lobby state, got %s", roomState.State)
	}
}

func TestPlayerCanConnect(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	// master must open the lobby first
	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	conn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer conn.Close() //nolint:errcheck

	msg := readMessage(t, conn)
	if msg.Type != game.MsgTypeRoomState {
		t.Errorf("expected room_state, got %s", msg.Type)
	}
}

func TestChatFlow(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close()       //nolint:errcheck
	_ = readMessage(t, playerConn) // room_state

	_ = readMessage(t, masterConn) // master_joined

	chatMsg := game.Message{
		Type:    game.MsgTypeChat,
		Payload: json.RawMessage(`{"message":"hello master!"}`),
	}
	data, _ := json.Marshal(chatMsg)
	if err := playerConn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("failed to send chat: %v", err)
	}

	received := readMessage(t, masterConn)
	if received.Type != game.MsgTypeChatMessage {
		t.Errorf("expected chat_message, got %s", received.Type)
	}
	if received.SenderID != playerUUID {
		t.Errorf("expected sender %s, got %s", playerUUID, received.SenderID)
	}
}

func TestStartMatchFlow(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close()       //nolint:errcheck
	_ = readMessage(t, playerConn) // room_state
	_ = readMessage(t, masterConn) // master_joined

	startMsg := game.Message{
		Type:    game.MsgTypeStartMatch,
		Payload: json.RawMessage(`{}`),
	}
	data, _ := json.Marshal(startMsg)
	if err := masterConn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("failed to send start_match: %v", err)
	}

	received := readMessage(t, playerConn)
	if received.Type != game.MsgTypeMatchStarted {
		t.Errorf("expected match_started, got %s", received.Type)
	}

	masterReceived := readMessage(t, masterConn)
	if masterReceived.Type != game.MsgTypeMatchStarted {
		t.Errorf("expected master to get match_started, got %s", masterReceived.Type)
	}
}

func TestPlayerCannotStartMatch(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close()       //nolint:errcheck
	_ = readMessage(t, playerConn) // room_state
	_ = readMessage(t, masterConn) // master_joined

	startMsg := game.Message{
		Type:    game.MsgTypeStartMatch,
		Payload: json.RawMessage(`{}`),
	}
	data, _ := json.Marshal(startMsg)
	if err := playerConn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("failed to send start_match: %v", err)
	}

	received := readMessage(t, playerConn)
	if received.Type != game.MsgTypeError {
		t.Errorf("expected error, got %s", received.Type)
	}
}

func TestKickPlayerFlow(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close()       //nolint:errcheck
	_ = readMessage(t, playerConn) // room_state
	_ = readMessage(t, masterConn) // master_joined

	kickMsg := game.Message{
		Type:    game.MsgTypeKickPlayer,
		Payload: json.RawMessage(`{"playerUuid":"` + playerUUID.String() + `"}`),
	}
	data, _ := json.Marshal(kickMsg)
	if err := masterConn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("failed to send kick_player: %v", err)
	}

	playerReceived := readMessage(t, playerConn)
	if playerReceived.Type != game.MsgTypePlayerKicked {
		t.Errorf("expected player_kicked, got %s", playerReceived.Type)
	}
	// Só depois do player_kicked a conexão do expulso fecha, com o quadro de fechamento sem
	// código de sempre (1005 do lado de quem lê).
	_ = playerConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := playerConn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNoStatusReceived) {
		t.Errorf("expected the kicked player's connection to close after player_kicked, got %v", err)
	}

	masterReceived := readMessage(t, masterConn)
	if masterReceived.Type != game.MsgTypePlayerKicked {
		t.Errorf("expected master to get player_kicked, got %s", masterReceived.Type)
	}
}

func TestPlayerCannotKick(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close()       //nolint:errcheck
	_ = readMessage(t, playerConn) // room_state
	_ = readMessage(t, masterConn) // master_joined

	kickMsg := game.Message{
		Type:    game.MsgTypeKickPlayer,
		Payload: json.RawMessage(`{"playerUuid":"` + masterUUID.String() + `"}`),
	}
	data, _ := json.Marshal(kickMsg)
	if err := playerConn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("failed to send kick_player: %v", err)
	}

	received := readMessage(t, playerConn)
	if received.Type != game.MsgTypeError {
		t.Errorf("expected error, got %s", received.Type)
	}
}

func TestPlayerGetsLobbyNotOpenWhenNoRoom(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	// player connects without master having opened the lobby first
	conn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer conn.Close() //nolint:errcheck

	msg := readMessage(t, conn)
	if msg.Type != game.MsgTypeLobbyNotOpen {
		t.Errorf("expected lobby_not_open, got %s", msg.Type)
	}
}

func TestLobbyNotOpenTextFrameArrivesBeforeCloseFrame(t *testing.T) {
	// Regression: conn.Close() was called immediately after the close frame,
	// which could send a TCP RST before the browser processed the text frame.
	// The goroutine drain in handler.go ensures the text frame is delivered first.
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	conn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer conn.Close() //nolint:errcheck

	// The FIRST thing received must be the lobby_not_open text frame,
	// not a close frame (which would be delivered as an error from ReadMessage).
	conn.SetReadDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck
	msgType, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("expected lobby_not_open text frame first, got read error: %v", err)
	}
	if msgType != websocket.TextMessage {
		t.Errorf("expected text frame first, got frame type %d", msgType)
	}
	var msg game.Message
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("failed to unmarshal first message: %v", err)
	}
	if msg.Type != game.MsgTypeLobbyNotOpen {
		t.Errorf("expected lobby_not_open in text frame, got %s", msg.Type)
	}
}

func TestPlayerCanConnectAfterMasterOpensLobby(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	// master opens lobby first
	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	// now player can connect
	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close() //nolint:errcheck

	msg := readMessage(t, playerConn)
	if msg.Type != game.MsgTypeRoomState {
		t.Errorf("expected room_state, got %s", msg.Type)
	}
}

func TestMasterReceivesLobbyClosed(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close()       //nolint:errcheck
	_ = readMessage(t, playerConn) // room_state
	_ = readMessage(t, masterConn) // master_joined

	cancelMsg := game.Message{
		Type:    game.MsgTypeCancelLobby,
		Payload: json.RawMessage(`{}`),
	}
	data, _ := json.Marshal(cancelMsg)
	if err := masterConn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("failed to send cancel_lobby: %v", err)
	}

	received := readMessage(t, playerConn)
	if received.Type != game.MsgTypeLobbyClosed {
		t.Errorf("expected lobby_closed for player, got %s", received.Type)
	}

	masterReceived := readMessage(t, masterConn)
	if masterReceived.Type != game.MsgTypeLobbyClosed {
		t.Errorf("expected master to get lobby_closed, got %s", masterReceived.Type)
	}
}

func TestPlayerCannotCancelLobby(t *testing.T) {
	masterUUID := uuid.New()
	playerUUID := uuid.New()
	matchUUID := uuid.New()
	server, hub := setupTestServer(masterUUID, true)
	defer server.Close()
	defer hub.Stop()

	masterConn := connectWS(t, server.URL, masterUUID, matchUUID)
	defer masterConn.Close()       //nolint:errcheck
	_ = readMessage(t, masterConn) // room_state

	time.Sleep(50 * time.Millisecond)

	playerConn := connectWS(t, server.URL, playerUUID, matchUUID)
	defer playerConn.Close()       //nolint:errcheck
	_ = readMessage(t, playerConn) // room_state
	_ = readMessage(t, masterConn) // master_joined

	cancelMsg := game.Message{
		Type:    game.MsgTypeCancelLobby,
		Payload: json.RawMessage(`{}`),
	}
	data, _ := json.Marshal(cancelMsg)
	if err := playerConn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("failed to send cancel_lobby: %v", err)
	}

	received := readMessage(t, playerConn)
	if received.Type != game.MsgTypeError {
		t.Errorf("expected error, got %s", received.Type)
	}
}

// TestE2E_CloseTurn drives close_turn over a real socket: a non-master is refused, the master
// gets the server-computed refusal naming the one reaction a player sent and that was never
// opened — not the defaults the engine seated for the other targets, which nobody is waiting
// to narrate — and the same master resending with confirm:true actually closes the turn.
//
// Reuses reaction_chain_e2e_test.go's areaFixture — the same real Room, real use cases and
// wsConn helpers the reaction-chain tests already exercise close_turn's neighbours with.
func TestE2E_CloseTurn(t *testing.T) {
	faces := []int{
		6, 4, // Attack.Hit: 6,4 (→10)
		7, 3, // Sword damage: D10=7, D4=3 → raw 7+3+2=12
		5, 5, // A's dodge: 5,5
	}
	f := newAreaFixture(t, faces)
	defer f.server.Close()

	sword := "Sword"
	f.attacker.send(t, game.MsgTypeEnqueueAction, game.ActionPayload{
		ActorID:  f.attackerID,
		TargetID: []uuid.UUID{f.a, f.b},
		Attack: &game.AttackPayload{
			Weapon: &sword,
			Hit:    game.RollCheckPayload{SkillName: "Accuracy"},
			Damage: game.RollCheckPayload{},
		},
	})
	if !f.attacker.msgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the attack was never acknowledged as enqueued")
	}
	f.master.send(t, game.MsgTypeOpenNextAction, struct{}{})
	_, actionID := f.awaitTurnOpened(t)

	// A attaches a reaction and the master never opens it — exactly the scenario close_turn's
	// refusal exists for. B never answers: the default seated for them does not hold the close.
	reactionID := f.attachReaction(t, f.pA, game.ActionPayload{
		ActorID: f.a, ReactToID: actionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
	})

	t.Run("a non-master gets forbidden", func(t *testing.T) {
		f.pA.send(t, game.MsgTypeCloseTurn, game.CloseTurnPayload{})
		if !f.pA.msgs.await(game.MsgTypeError, 2*time.Second) {
			t.Fatal("the non-master never got an error back")
		}
	})

	t.Run("the master gets close_turn_refused naming the pending reaction", func(t *testing.T) {
		before := f.master.msgs.count(game.MsgTypeCloseTurnRefused)
		f.master.send(t, game.MsgTypeCloseTurn, game.CloseTurnPayload{})
		if !awaitCount(f.master.msgs, game.MsgTypeCloseTurnRefused, before+1, 2*time.Second) {
			t.Fatal("the master never got close_turn_refused")
		}
		msgs := f.master.msgs.snapshotMessages()
		var refused *game.CloseTurnRefusedPayload
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Type != game.MsgTypeCloseTurnRefused {
				continue
			}
			var p game.CloseTurnRefusedPayload
			if err := json.Unmarshal(msgs[i].Payload, &p); err != nil {
				t.Fatalf("unmarshal close_turn_refused: %v", err)
			}
			refused = &p
			break
		}
		if refused == nil {
			t.Fatal("no close_turn_refused message found")
		}
		if len(refused.PendingReactions) != 1 || refused.PendingReactions[0].ReactionID != reactionID {
			t.Fatalf("PendingReactions = %+v, want exactly [%v]", refused.PendingReactions, reactionID)
		}
	})

	t.Run("resending with confirm:true closes it", func(t *testing.T) {
		f.master.send(t, game.MsgTypeCloseTurn, game.CloseTurnPayload{Confirm: true})
		if !f.master.msgs.await(game.MsgTypeTurnClosed, 2*time.Second) {
			t.Fatal("the master never got turn_closed")
		}
	})
}

// TestActionQueuedReachesOnlyTheMaster closes the hole pull_action left open since it was
// written: the master has to learn an action's ID from somewhere before it can send it back.
// This proves both halves — the master gets a usable ID, and a player never sees the message
// at all, because the queue is secret.
func TestActionQueuedReachesOnlyTheMaster(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	masterMsgs := newCollector(master)
	playerMsgs := newCollector(player)

	f.enqueueAttack(t, player)

	if !masterMsgs.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("the master was never told an action was queued")
	}
	var p game.ActionQueuedPayload
	for _, m := range masterMsgs.snapshotMessages() {
		if m.Type == game.MsgTypeActionQueued {
			if err := json.Unmarshal(m.Payload, &p); err != nil {
				t.Fatalf("unmarshal action_queued: %v", err)
			}
		}
	}
	if p.ActionID == uuid.Nil {
		t.Fatal("action_queued carried no action ID — pull_action stays unreachable")
	}
	if p.ActorID != f.attackerID {
		t.Fatalf("ActorID = %v, want the attacking character %v", p.ActorID, f.attackerID)
	}
	if n := playerMsgs.count(game.MsgTypeActionQueued); n != 0 {
		t.Fatalf("a player received %d action_queued; the queue is secret", n)
	}

	// And the ID is usable: pull_action with it opens that exact turn.
	sendWS(t, master, "pull_action", map[string]any{"actionId": p.ActionID})
	if !masterMsgs.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("pull_action with the advertised ID opened nothing")
	}
}
