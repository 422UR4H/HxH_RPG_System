package game_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	matchboarduc "github.com/422UR4H/HxH_RPG_System/internal/application/matchboard"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// This file is the end-to-end guarantee for the first real collision: an attack sent over
// a real WebSocket, against a real Room, resolved by the real use cases, producing damage
// on the target's sheet.
//
// It drives the same sequence a browser would:
//
//	player  → enqueue_action  (attack, targeting another character)
//	master  → open_next_action  (opens the turn; the master receives the projection)
//	master  → open_next_action  (closes it; the damage is applied and persisted)
//
// and asserts the four things the phase owes:
//
//  1. the master sees the projected damage BEFORE anything is applied;
//  2. the player receives no resolution_updated while the turn is open — the calculation is
//     the master's alone until it settles (Phase 5 then projects it to the table);
//  3. the target's HP does not move while the turn is open;
//  4. it moves by exactly the projected amount once the turn closes, and the same number
//     is written through to the sheet gateway.
//
// The dice are scripted, so the numbers are exact instead of lucky.

// ─── mocks ──────────────────────────────────────────────────────────────────

// combatSessionUC hands the handler one prepared session, so the test owns the sheets.
type combatSessionUC struct{ session *matchsession.MatchSession }

func (m *combatSessionUC) Init(_ context.Context, _ uuid.UUID) (*matchsession.MatchSession, error) {
	return m.session, nil
}

// recordingStatusWriter stands in for the character_sheets rows. Nothing writes it but
// mockRoundRepoHandler.PersistTurnClose, from TurnCloseData.StatusBars — the HP of a close is
// written in the turn's own transaction (owner decision, 2026-10-02), so a failed close writes
// nothing here. restart reads it back (applyHealthTo) the way a real restart reads the rows.
type recordingStatusWriter struct {
	mu         sync.Mutex
	sheetUUIDs []string
	healthCurr []int
}

func (w *recordingStatusWriter) UpdateStatusBars(
	_ context.Context, sheetUUID string, health, _, _ status.IStatusBarReader,
) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sheetUUIDs = append(w.sheetUUIDs, sheetUUID)
	w.healthCurr = append(w.healthCurr, health.GetCurrent())
	return nil
}

// topFaceSource lands every die on its top face, so the attack always clears the passive
// dodge and the numbers in the assertions are exact.
type topFaceSource struct{}

func (topFaceSource) RollDie(sides enum.DieSides) int { return sides.GetSides() }

// scriptedFaces hands out faces in order and NEVER repeats: once the script runs out, it records an
// overrun instead of silently replaying the last face.
//
// A silent repeat is a trap. An earlier version of this file's racing-round test scripted only
// 8 faces assuming a single 2D10 check per action, but MatchSession.rollActionDice rolls every
// check the action carries at enqueue time — Speed, Hit, and the weapon's damage dice — so an
// attack consumes far more than 4 faces. The test still passed: the victim's asserted speed of
// 16 came entirely from the fallback repeating the script's last face (which happened to equal
// the intended one), not from the script itself. A repeat can never be told apart from a
// genuine match by the test that relies on it. Failing loudly instead means every asserted
// number is provably scripted.
//
// Deliberately a different type from matchsession_test's same-named helper (which does repeat
// the last face, and other tests in that package rely on it) — a different package, so it is
// not importable from here anyway.
type scriptedFaces struct {
	faces   []int
	i       int
	overran bool // set once a roll asks for a face beyond what was scripted
}

func (s *scriptedFaces) RollDie(_ enum.DieSides) int {
	if s.i >= len(s.faces) {
		s.overran = true
		return -1 // an impossible face: anything that accidentally depends on it fails loudly
	}
	f := s.faces[s.i]
	s.i++
	return f
}

// ─── fixture ────────────────────────────────────────────────────────────────

type combatFixture struct {
	server     *httptest.Server
	hub        *game.Hub // the live room is hub.GetRoom(matchUUID) (inRoomLock)
	matchUUID  uuid.UUID
	masterUUID uuid.UUID
	playerUUID uuid.UUID
	attackerID uuid.UUID // sheet UUID of the attacking character
	victimID   uuid.UUID // sheet UUID of the target
	victim     *csSheet.CharacterSheet
	writer     *recordingStatusWriter
	session    *matchsession.MatchSession
	roundRepo  *mockRoundRepoHandler
	boards     *fakeBoardStore
	memories   *fakeMemoryStore
	// bystanderUUID/bystanderID are uuid.Nil unless withBystander was passed. See it there.
	bystanderUUID uuid.UUID
	bystanderID   uuid.UUID
	// victimOnBoard is set by withVictimPiece. See it there.
	victimOnBoard bool
	// noMasterActionRepo is set by withoutMasterActionRepo. See it there.
	noMasterActionRepo bool
	// addLiveNPC is nil unless withAddLiveNPC was passed. See it there.
	addLiveNPC game.IAddLiveNPC
	// lobby is set by inLobby. See it there.
	lobby bool
	// npcID is the sheet ID of the master's NPC seated by withNPCTarget; uuid.Nil without it.
	npcID uuid.UUID
	// sheets backs RoomDeps.SheetOwnership (spec §4.3, "Quem move o quê", B14): the lobby's
	// server-side check for a player's piece_moved reads a sheet's PlayerUUID from here,
	// since the lobby has no charToPlayer. Populated below with the attacker/victim/bystander
	// mapping newCombatFixture already knows, so every existing test gets a working default
	// instead of the fail-closed "no capability" nil every other RoomDeps field tolerates.
	sheets *fakeSheetOwnership
	// masterActions backs RoomDeps.MasterActionRepo (spec §4.8, T5): every accepted
	// enqueue_master_action lands here as a masteraction.Record. restart hands the SAME store to
	// the second room, the way master_actions rows would survive a real restart.
	masterActions *fakeMasterActionStore
	// events backs RoomDeps.EventRepo (spec §4.5, T13): every roundModeChanged the room
	// records lands here. Like masterActions, restart hands the SAME store to the second room.
	events *fakeEventStore
	// cancelled backs RoomDeps.CancelledActionRepo (spec 2026-10-10 §8.1 P7): every action
	// cancelled with no turn open lands here at once; one cancelled inside a turn reaches
	// PersistTurnClose instead (roundRepo.closeData).
	cancelled *fakeCancelledActionStore
	// depsHook ajusta as RoomDeps no fim de roomDeps (withRoomDeps); nil sem a opção.
	depsHook func(*game.RoomDeps)
}

// withRoomDeps acrescenta dependências à sala (o relógio da história, por exemplo) sem mudar
// a mesa que os demais testes usam.
func withRoomDeps(hook func(*game.RoomDeps)) combatOpt {
	return func(f *combatFixture) {
		// Encadeia: dois withRoomDeps (o relógio e o de status, por exemplo) valem os dois.
		prev := f.depsHook
		if prev == nil {
			f.depsHook = hook
			return
		}
		f.depsHook = func(d *game.RoomDeps) { prev(d); hook(d) }
	}
}

// combatOpt tweaks the fixture before the session is built. Without one, newCombatFixture
// builds exactly the two-character table every other test in this file already relies on.
type combatOpt func(*combatFixture)

// withBystander seats a THIRD player at the table, with a character of their own.
//
// A fog gate cannot be proved with two people: the master sees everything and the mover owns
// the piece, so both are entitled to the news no matter what the gate does. The bystander is
// the only recipient whose line of sight actually decides, which is why the leak test needs
// one.
func withBystander(f *combatFixture) {
	f.bystanderUUID = uuid.New()
	f.bystanderID = uuid.New()
}

// withVictimPiece puts the TARGET on the board too.
//
// Only the escape tests need it: an escape displaces the character who is being attacked, so
// without a piece for the victim there is nothing on the board for the reaction to move and
// the test would pass through applyMove's "no piece, no error" branch without proving
// anything. It is an opt rather than the default so the tests already written against a board
// holding exactly the mover (and, with withBystander, the blind one) keep the board they
// were written for.
func withVictimPiece(f *combatFixture) { f.victimOnBoard = true }

// withoutMasterActionRepo leaves RoomDeps.MasterActionRepo nil: the room cannot insert a
// master action on its own, but the ones held for a turn still go through PersistTurnClose.
func withoutMasterActionRepo(f *combatFixture) { f.noMasterActionRepo = true }

// withAddLiveNPC hands the room the add_npc use case. Only the add_npc tests need one; every
// other test runs with nil, which is fine because none of them sends add_npc.
func withAddLiveNPC(uc game.IAddLiveNPC) combatOpt {
	return func(f *combatFixture) { f.addLiveNPC = uc }
}

// withNPCTarget seats an NPC owned by the MASTER in the session, with its sheet ID on f.npcID.
//
// The way an NPC lives at a real table is session.AddNPC: the sheet joins the combat and
// charToPlayer maps it to the master, which is what lets the master act and react through it
// (a player's sheet stays denied to him). Tests that need a target the master — not a player —
// answers for (a reaction attached through an NPC) take this option and aim at f.npcID. It is
// re-seated by restart, since a restart builds a fresh session.
func withNPCTarget(f *combatFixture) { f.npcID = uuid.New() }

// seatNPC puts the withNPCTarget NPC into a freshly built session; a no-op without the option.
func (f *combatFixture) seatNPC(t *testing.T, session *matchsession.MatchSession) {
	t.Helper()
	if f.npcID == uuid.Nil {
		return
	}
	// Robusto como a vítima: o golpe crítico do fixture não o mata (newSturdyCombatSheet).
	if err := session.AddNPC(f.npcID, newSturdyCombatSheet(t), f.masterUUID); err != nil {
		t.Fatalf("seat the NPC target: %v", err)
	}
}

// inLobby reports the match as NOT started, so the master's connection opens a room with no
// session — the lobby. The prepared session is still built but never handed to the room.
func inLobby(f *combatFixture) { f.lobby = true }

// setRollSource replaces the session's dice for one test. The session pointer is the
// fixture's own, and nothing is in flight when a test calls this.
func (f *combatFixture) setRollSource(src service.RollSource) { f.session.SetRollSource(src) }

// newSheetsAndParticipants builds the sheets map and participants slice a fresh
// *matchsession.MatchSession needs, over this fixture's attacker/victim/(bystander)
// IDENTITIES — the character and player UUIDs, which are fixed for the fixture's whole
// lifetime. The SHEET OBJECTS and participant records themselves are built fresh on every
// call, never reused: this is what newCombatFixture and restart share, so a restart's fresh
// session genuinely starts over (fresh status bars, fresh in-memory queue/round/scene — see
// restart's own doc) instead of dragging the old session's objects along by accident. Both
// characters belong to the same player (f.playerUUID), which is enough here: authorization
// is per player and the tests only need one client to send actions through either.
//
// Also updates f.victim as a side effect, to the fresh sheet this call just built — a caller
// that reads f.victim (victimHP, for instance) after a restart must see the sheet the NEW
// session actually holds, not a stale pointer into the old one. f.sheets (the fake
// SheetOwnership store) is NOT touched here: it is keyed by IDENTITY — character and player
// UUIDs — which a restart does not change, so newCombatFixture builds it exactly once.
func (f *combatFixture) newSheetsAndParticipants(t *testing.T) (
	map[uuid.UUID]*csSheet.CharacterSheet, []*match.Participant,
) {
	t.Helper()
	f.victim = newSturdyCombatSheet(t)
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{
		f.attackerID: newCombatSheet(t),
		f.victimID:   f.victim,
	}
	participants := []*match.Participant{
		{
			UUID: uuid.New(), MatchUUID: f.matchUUID,
			Sheet: csEntity.Summary{UUID: f.attackerID, PlayerUUID: &f.playerUUID},
		},
		{
			UUID: uuid.New(), MatchUUID: f.matchUUID,
			Sheet: csEntity.Summary{UUID: f.victimID, PlayerUUID: &f.playerUUID},
		},
	}
	if f.bystanderUUID != uuid.Nil {
		sheets[f.bystanderID] = newCombatSheet(t)
		participants = append(participants, &match.Participant{
			UUID: uuid.New(), MatchUUID: f.matchUUID,
			Sheet: csEntity.Summary{UUID: f.bystanderID, PlayerUUID: &f.bystanderUUID},
		})
	}
	return sheets, participants
}

func newCombatFixture(t *testing.T, opts ...combatOpt) *combatFixture {
	t.Helper()

	f := &combatFixture{
		matchUUID:  uuid.New(),
		masterUUID: uuid.New(),
		playerUUID: uuid.New(),
		attackerID: uuid.New(),
		victimID:   uuid.New(),
		writer:     &recordingStatusWriter{},
		boards:     newFakeBoardStore(),
		memories:   newFakeMemoryStore(),

		masterActions: &fakeMasterActionStore{},
		events:        &fakeEventStore{},
		cancelled:     &fakeCancelledActionStore{},
	}
	for _, opt := range opts {
		opt(f)
	}

	sheets, participants := f.newSheetsAndParticipants(t)

	// The lobby's server-side piece ownership check (spec §4.3, B14) reads this instead of
	// charToPlayer — same mapping the participants above already carry. Built ONCE here, not
	// by newSheetsAndParticipants: it is keyed by character/player IDENTITY, which a restart
	// does not change, unlike the sheets/participants a restart DOES rebuild fresh (see
	// restart's own doc).
	f.sheets = newFakeSheetOwnership()
	f.sheets.setPlayer(f.attackerID, f.playerUUID)
	f.sheets.setPlayer(f.victimID, f.playerUUID)
	if f.bystanderUUID != uuid.Nil {
		f.sheets.setPlayer(f.bystanderID, f.bystanderUUID)
	}

	session := matchsession.NewMatchSession(f.matchUUID, sheets, participants)
	session.SetRollSource(topFaceSource{})
	f.seatNPC(t, session)
	f.session = session

	hub := game.NewHub()
	go hub.Run()
	f.hub = hub

	// The close writes the board in the turn's own transaction: the mock hands it to the SAME
	// stores the room loads from, so a restart sees what a close persisted.
	roundRepo := &mockRoundRepoHandler{boardStore: f.boards, memoryStore: f.memories, sheetRows: f.writer}
	f.roundRepo = roundRepo
	handler := game.NewHandler(
		hub,
		&fogMatchRepo{masterUUID: f.masterUUID, started: !f.lobby},
		&mockEnrollmentChecker{enrolled: true},
		f.roomDeps(session, roundRepo),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", handler.HandleWebSocket)
	f.server = httptest.NewServer(mux)
	t.Cleanup(func() {
		f.server.Close()
		hub.Stop()
	})
	return f
}

// roomDeps builds the RoomDeps a room over this fixture's table needs. It is a method,
// shared by newCombatFixture and restart, so the two can never drift apart on which use
// cases are real and which are mocks — restart's whole POINT is standing up a room that is
// otherwise identical, just over a fresh Hub/Handler.
func (f *combatFixture) roomDeps(session *matchsession.MatchSession, roundRepo *mockRoundRepoHandler) game.RoomDeps {
	deps := game.RoomDeps{
		StartMatchUC:  &mockStartMatchUC{},
		KickPlayerUC:  &mockKickPlayerUC{},
		InitSessionUC: &combatSessionUC{session: session},
		// The real use cases: this is what makes the test end-to-end rather than a mock
		// round-trip. closeRound is real too — TestE2E_ARoundWhereNoActionCanPayClosesItself needs
		// the round to actually close when no action in the queue can still pay its price, not just
		// report it.
		OpenNextActionUC: appmatch.NewOpenNextActionUC(appmatch.NewCloseRoundUC()),
		PullActionUC:     appmatch.NewPullActionUC(appmatch.NewCloseRoundUC()),
		EnqueueActionUC:  appmatch.NewEnqueueActionUC(),
		CancelActionUC:   appmatch.NewCancelActionUC(),
		AttachReactionUC: appmatch.NewAttachReactionUC(),
		OpenReactionUC:   appmatch.NewOpenReactionUC(),
		CloseTurnUC:      appmatch.NewCloseTurnUC(),
		// The real UC: the scene assertions in match_full_state need the session's ACTIVE scene
		// to actually change, and the mock returns a fresh scene without touching the session.
		ChangeSceneUC:         appmatch.NewChangeSceneUC(),
		RoundRepo:             roundRepo,
		EnqueueMasterActionUC: &mockEnqueueMasterActionUCHandler{},
		// The real UC: the bar economy in TestE2E_ARoundWhereNoActionCanPayClosesItself only
		// exists in Race mode, and the mock never actually flips the session's round mode.
		ChangeRoundModeUC: appmatch.NewChangeRoundModeUC(),
		EditActionUC:      appmatch.NewEditActionUC(),
		// nil unless withAddLiveNPC was passed: no test before add_npc sends it.
		AddLiveNPCUC: f.addLiveNPC,
		LoadBoardUC:  f.boards,
		// T3: the board and every player's fog memory persist per match (spec §4.3, B3). Both
		// point at the fixture's own fakes, which restart hands to the SECOND room unchanged —
		// that is what makes a restart lose only in-memory state, never what was saved.
		SaveBoardUC:  matchboarduc.NewSaveMatchBoardUC(f.boards, f.memories),
		MemoryLoader: f.memories,
		// T4: the lobby's server-side piece ownership check (spec §4.3, B14).
		SheetOwnership: f.sheets,
		// T5: every accepted master action is recorded (spec §4.8).
		MasterActionRepo: f.masterActions,
		// T13: the round's regime changes are recorded (spec §4.5).
		EventRepo: f.events,
		// Every cancelled action is recorded (spec 2026-10-10 §8.1 P6–P7).
		CancelledActionRepo: f.cancelled,
	}
	if f.noMasterActionRepo {
		deps.MasterActionRepo = nil
	}
	if f.depsHook != nil {
		f.depsHook(&deps)
	}
	return deps
}

// restart simulates the game server restarting (spec §5): it closes the fixture's current
// server and stands up a brand-new Hub/Handler/Room pair over the SAME fakeBoardStore,
// fakeMemoryStore and fakeMasterActionStore — the durable "database" a restart must survive —
// but over a GENUINELY FRESH *matchsession.MatchSession, built by newSheetsAndParticipants the
// same way newCombatFixture's own session was. f.session (and f.victim, which
// newSheetsAndParticipants also refreshes) are reassigned to point at it.
//
// This is deliberate, and used to not be so: an earlier version of this helper handed the new
// room's combatSessionUC the SAME session pointer as before, on the theory that only the
// Room's own in-memory state (pieces/walls maps, boardLoaded, connected clients) needed
// forgetting. That was wrong on two counts a real restart does not share: (1) a real restart's
// InitMatchSessionUC builds MatchSession from what is actually persisted — sheets and
// participants from the DB, board/fog separately via LoadBoardUC/MemoryLoader — and nothing
// else survives a process restart in memory; (2) TestE2E_ARestartMidTurnLosesTheTurnAndTheMove
// asserted that in its own NAME without actually proving it: reusing the session pointer meant
// the "lost" open turn was still sitting right there in session.GetActiveRound(), just never
// checked. B12 (design spec §4.2) needed the queue axis specifically (a queue survives a
// pointer reuse that a real restart would never survive) and is what surfaced this; T12/T13
// need the fix for their own reasons. See TestE2E_ARestartMidTurnLosesTheTurnAndTheMove
// (board_persist_e2e_test.go) for the openTurn assertion this now makes true.
//
// f.server is replaced; callers reconnect with f.connect (or connectWS directly) exactly as
// they would against the original server.
func (f *combatFixture) restart(t *testing.T) {
	t.Helper()
	f.server.Close()

	sheets, participants := f.newSheetsAndParticipants(t)
	// A real restart's InitMatchSessionUC reads each sheet from its character_sheets row: the HP
	// a persisted close wrote there is the HP the new session starts with.
	f.writer.applyHealthTo(t, sheets)
	session := matchsession.NewMatchSession(f.matchUUID, sheets, participants)
	session.SetRollSource(topFaceSource{})
	f.seatNPC(t, session)
	f.session = session

	hub := game.NewHub()
	go hub.Run()
	f.hub = hub

	// The close writes the board in the turn's own transaction: the mock hands it to the SAME
	// stores the room loads from, so a restart sees what a close persisted.
	roundRepo := &mockRoundRepoHandler{boardStore: f.boards, memoryStore: f.memories, sheetRows: f.writer}
	f.roundRepo = roundRepo
	handler := game.NewHandler(
		hub,
		&fogMatchRepo{masterUUID: f.masterUUID, started: !f.lobby},
		&mockEnrollmentChecker{enrolled: true},
		f.roomDeps(session, roundRepo),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", handler.HandleWebSocket)
	f.server = httptest.NewServer(mux)
	t.Cleanup(func() {
		f.server.Close()
		hub.Stop()
	})
}

// connect dials the master first and then the player. The order matters: the room refuses
// a player with lobby_not_open until the master has opened it, which is also the path that
// rehydrates the session for an already-started match.
func (f *combatFixture) connect(t *testing.T) (master, player *websocket.Conn) {
	t.Helper()
	master = connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	readMessage(t, master) // room_state — confirms the client is registered in the room
	player = connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	readMessage(t, player) // room_state
	return master, player
}

// enqueueAttack sends a plain sword attack from the fixture's attacker against its victim,
// over the given connection. It is the shape most combat e2e tests send inline; extracted
// here so a test that only cares about what happens after the enqueue does not have to
// spell it out again.
func (f *combatFixture) enqueueAttack(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	f.enqueueAttackFrom(t, conn, f.attackerID)
}

// enqueueAttackFrom is enqueueAttack with the ACTOR spelled out, for the tests that need two
// different characters — driven by two different players — to have something in the queue at
// the same time.
func (f *combatFixture) enqueueAttackFrom(t *testing.T, conn *websocket.Conn, actorID uuid.UUID) {
	t.Helper()
	f.enqueueAttackAt(t, conn, actorID, f.victimID)
}

// enqueueAttackAt is enqueueAttackFrom with the TARGET spelled out too (an NPC, say).
func (f *combatFixture) enqueueAttackAt(t *testing.T, conn *websocket.Conn, actorID, targetID uuid.UUID) {
	t.Helper()
	sendWS(t, conn, "enqueue_action", map[string]any{
		"actorId":  actorID.String(),
		"targetId": []string{targetID.String()},
		"speed":    map[string]any{"bar": 0, "rollCheck": map[string]any{"skillName": enum.Legerity.String()}},
		"attack": map[string]any{
			"weapon": "Sword",
			"hit":    map[string]any{"skillName": enum.Accuracy.String()},
			"damage": map[string]any{"skillName": enum.Force.String()},
		},
	})
}

func newCombatSheet(t *testing.T) *csSheet.CharacterSheet {
	t.Helper()
	playerUUID := uuid.New()
	cs, err := csSheet.NewCharacterSheetFactory().Build(
		&playerUUID, nil, nil,
		csSheet.CharacterProfile{NickName: "Combatant", FullName: "Combat Test Subject"},
		nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("factory.Build error: %v", err)
	}
	return cs
}

// newSturdyCombatSheet é o newCombatSheet com o máximo negativo do HP um pouco maior (Vitality
// treinada; o HP cheio continua o mesmo): com os dados no topo, o golpe do fixture é crítico e
// deixa a vítima em -12, um além do mínimo da ficha nua (-10) — e o Morto entra no fechamento
// (fase 2 dos efeitos de status). Os testes que não falam de morte batem uma vez e seguem com a
// vítima viva; os de morte põem o HP no mínimo de propósito.
func newSturdyCombatSheet(t *testing.T) *csSheet.CharacterSheet {
	t.Helper()
	cs := newCombatSheet(t)
	if err := cs.IncreaseExpForSkill(experience.NewUpgradeCascade(200), enum.Vitality); err != nil {
		t.Fatalf("IncreaseExpForSkill(Vitality): %v", err)
	}
	return cs
}

// victimHP reads the live sheet. The room mutates that same sheet from its own goroutine,
// so callers must only read it when no message is in flight — before anything is sent, and
// after the writer has confirmed the close persisted.
func (f *combatFixture) victimHP(t *testing.T) int {
	t.Helper()
	bar, ok := f.victim.GetAllStatusBar()[enum.Health]
	if !ok {
		t.Fatal("the victim's sheet has no health bar")
	}
	return bar.GetCurrent()
}

// awaitPersisted waits for a close's PersistTurnClose to have written a sheet, which comes after
// the room goroutine's last mutation of the sheet on the closing path — after it, the sheet is
// safe to read.
func (w *recordingStatusWriter) awaitPersisted(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		w.mu.Lock()
		n := len(w.sheetUUIDs)
		w.mu.Unlock()
		if n > 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// applyHealthTo sets each sheet's current HP to the last value written for it — what a sheet
// read back from its row holds. A sheet never written keeps the HP it was built with.
func (w *recordingStatusWriter) applyHealthTo(t *testing.T, sheets map[uuid.UUID]*csSheet.CharacterSheet) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, id := range w.sheetUUIDs {
		sh := sheets[uuid.MustParse(id)]
		if sh == nil {
			continue
		}
		if err := sh.GetAllStatusBar()[enum.Health].SetCurrent(w.healthCurr[i]); err != nil {
			t.Fatalf("restore HP %d on %s: %v", w.healthCurr[i], id, err)
		}
	}
}

func (w *recordingStatusWriter) snapshot() ([]string, []int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.sheetUUIDs...), append([]int(nil), w.healthCurr...)
}

func sendWS(t *testing.T, conn *websocket.Conn, msgType string, payload any) {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %s payload: %v", msgType, err)
	}
	raw, err := json.Marshal(map[string]any{
		"type": msgType, "payload": json.RawMessage(data),
	})
	if err != nil {
		t.Fatalf("marshal %s message: %v", msgType, err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, raw); err != nil {
		t.Fatalf("send %s: %v", msgType, err)
	}
}

// collector drains a connection in the background into a slice.
//
// A blocking read that times out is fatal for a gorilla connection — the socket cannot be
// read again afterwards. Asserting "this client never received X" by waiting for a timeout
// would therefore break the very connection the rest of the test still needs, so the
// player's traffic is collected as it arrives instead.
type collector struct {
	mu   sync.Mutex
	msgs []game.Message
	// readErr é o erro que encerrou a leitura (o fechamento da conexão, com o código).
	readErr error
}

func newCollector(conn *websocket.Conn) *collector {
	c := &collector{}
	go func() {
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				c.mu.Lock()
				c.readErr = err
				c.mu.Unlock()
				return
			}
			var msg game.Message
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			c.mu.Lock()
			c.msgs = append(c.msgs, msg)
			c.mu.Unlock()
		}
	}()
	return c
}

// await waits for a message of the given type to have arrived.
func (c *collector) await(want game.MessageType, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if c.count(want) > 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (c *collector) count(want game.MessageType) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, m := range c.msgs {
		if m.Type == want {
			n++
		}
	}
	return n
}

// snapshotMessages returns a copy of what the collector has gathered so far, so a caller can
// pull a specific message's payload out after an await has already confirmed it arrived.
func (c *collector) snapshotMessages() []game.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]game.Message(nil), c.msgs...)
}

// awaitResolution reads until a resolution_updated arrives or the deadline passes.
func awaitResolution(t *testing.T, conn *websocket.Conn, d time.Duration) *game.ResolutionUpdatedPayload {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, data, err := conn.ReadMessage()
		if err != nil {
			return nil
		}
		var msg game.Message
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.Type != game.MsgTypeResolutionUpdate {
			continue
		}
		var p game.ResolutionUpdatedPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			t.Fatalf("unmarshal resolution_updated: %v", err)
		}
		return &p
	}
	return nil
}

// ─── the test ───────────────────────────────────────────────────────────────

func TestE2E_AttackAgainstACharacterProducesDamage(t *testing.T) {
	f := newCombatFixture(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	playerMsgs := newCollector(player)

	hpBefore := f.victimHP(t)
	if hpBefore <= 0 {
		t.Fatalf("the victim starts at %d HP — the fixture is wrong", hpBefore)
	}

	// The player sends an attack, exactly as a bottom sheet would.
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId":  f.attackerID.String(),
		"targetId": []string{f.victimID.String()},
		"speed":    map[string]any{"bar": 0, "rollCheck": map[string]any{"skillName": enum.Legerity.String()}},
		"attack": map[string]any{
			"weapon": "Sword",
			"hit":    map[string]any{"skillName": enum.Accuracy.String()},
			"damage": map[string]any{"skillName": enum.Force.String()},
		},
	})

	if !playerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the action was never acknowledged as enqueued")
	}

	// The master opens it. That is when the projection reaches them.
	sendWS(t, master, "open_next_action", map[string]any{})

	opened := awaitResolution(t, master, 3*time.Second)
	if opened == nil {
		t.Fatal("the master never received a resolution_updated for the opened turn")
	}

	var projected int

	t.Run("the master sees real dice and a projection", func(t *testing.T) {
		if len(opened.Action.DiceRolled) != 2 {
			t.Errorf("DiceRolled = %v, want the two individual 2D10 dice", opened.Action.DiceRolled)
		}
		if !opened.Action.IsCritical {
			t.Error("every die landed on its top face, so this must read as a critical")
		}
		// O crítico dobra o total do teste (MatchRules.CriticalTotal): (10 + 10 + 0) × 2.
		if *opened.Action.Total != 40 {
			t.Errorf("Total = %d, want 40 ((10 + 10, skills at 0) doubled by the critical)", *opened.Action.Total)
		}
		if opened.Action.Margin == nil {
			t.Fatal("the margin must be derived once the dodge gives the attack a CD")
		}
		// The passive reflex dodge is Reflex(0) + 11.
		if *opened.Action.Margin != 40-11 {
			t.Errorf("Margin = %d, want %d", *opened.Action.Margin, 40-11)
		}
		if len(opened.Targets) != 1 {
			t.Fatalf("Targets = %+v, want one entry", opened.Targets)
		}
		tgt := opened.Targets[0]
		if tgt.TargetID != f.victimID {
			t.Errorf("TargetID = %v, want %v", tgt.TargetID, f.victimID)
		}
		if tgt.Avoided {
			t.Error("a total of 40 must beat the passive dodge of 11")
		}
		// A defesa passiva (11) enfrenta a CD um degrau abaixo do acerto: 40 − 10 = 30.
		if tgt.Defended {
			t.Error("the critical's 40 puts the defense CD at 30, beyond the passive defense of 11")
		}
		// A Sword is D10 + D4 with a flat 2: 10 + 4 + 2 = 16. An armed attack against a
		// bare-handed defense is not reduced while damage types do not exist.
		if tgt.RawDamage != 16 {
			t.Errorf("RawDamage = %d, want 16 (10 + 4 dice + 2 flat)", tgt.RawDamage)
		}
		// O acerto crítico dobra o dano final (MatchRules.CriticalDamage): 16 × 2.
		if tgt.ProjectedDamage != 32 {
			t.Errorf("ProjectedDamage = %d, want 32 (16 doubled by the critical hit)", tgt.ProjectedDamage)
		}
		projected = tgt.ProjectedDamage
	})

	t.Run("the projection does not touch the sheet", func(t *testing.T) {
		// The gateway is the safe probe here: reading the live sheet from this goroutine
		// would race the room's, and a dry run that had written would have gone through
		// the gateway.
		if persisted, _ := f.writer.snapshot(); len(persisted) != 0 {
			t.Errorf("nothing should have been persisted yet, got %v", persisted)
		}
	})

	t.Run("the player is told the turn opened but not what it computed", func(t *testing.T) {
		// The mechanics of an action are public when it opens; the calculation is the
		// master's until the turn closes.
		if !playerMsgs.await(game.MsgTypeTurnOpened, 2*time.Second) {
			t.Error("the player should have been told the turn opened")
		}
		if n := playerMsgs.count(game.MsgTypeResolutionUpdate); n != 0 {
			t.Errorf("the player received %d resolution_updated messages, want 0", n)
		}
	})

	t.Run("closing the turn applies and persists the damage", func(t *testing.T) {
		// close_turn (Phase 5) closes the currently open turn directly, without touching the
		// scheduler's queue. An earlier version of this subtest enqueued a second action and
		// relied on open_next_action's implicit close-then-reopen instead; reopening from an
		// empty queue is a separate, pre-existing race in RoundOrchestrator.NextAction
		// (unrelated to resolution visibility) that intermittently made Execute return an
		// error and swallow the already-closed turn's resolution before anyone — master
		// included — ever saw it. close_turn sidesteps that path entirely and is the more
		// direct way to assert what this subtest is actually about.
		sendWS(t, master, "close_turn", map[string]any{"confirm": true})

		if !f.writer.awaitPersisted(3 * time.Second) {
			t.Fatal("the closing turn never persisted the damage")
		}
		// Safe to read the sheet now: persisting is the room goroutine's last act on this
		// path.
		if got := f.victimHP(t); got != hpBefore-projected {
			t.Errorf("HP = %d, want %d (%d - %d)", got, hpBefore-projected, hpBefore, projected)
		}
		persisted, healths := f.writer.snapshot()
		if len(persisted) != 1 {
			t.Fatalf("expected exactly one sheet persisted, got %v", persisted)
		}
		if persisted[0] != f.victimID.String() {
			t.Errorf("persisted %s, want the victim %s", persisted[0], f.victimID)
		}
		if healths[0] != hpBefore-projected {
			t.Errorf("persisted HP = %d, want %d", healths[0], hpBefore-projected)
		}
		// Phase 5: resolution_updated is projected to the table once a turn SETTLES — this
		// replaces the old "the player receives nothing, ever" assertion, which encoded the
		// pre-Phase-5 master-only rule. The player here owns both the attacker and the victim
		// (see newCombatFixture), so they are entitled to the unredacted settled resolution,
		// same as the master's.
		if !playerMsgs.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
			t.Fatal("the player never received the settled resolution once the turn closed")
		}
		if n := playerMsgs.count(game.MsgTypeResolutionUpdate); n != 1 {
			t.Errorf("the player received %d resolution_updated messages, want exactly 1 (the settled one for the closed turn)", n)
		}
		var settled *game.ResolutionUpdatedPayload
		for _, m := range playerMsgs.snapshotMessages() {
			if m.Type != game.MsgTypeResolutionUpdate {
				continue
			}
			var p game.ResolutionUpdatedPayload
			if err := json.Unmarshal(m.Payload, &p); err != nil {
				t.Fatalf("unmarshal resolution_updated: %v", err)
			}
			if p.TurnID == opened.TurnID {
				settled = &p
				break
			}
		}
		if settled == nil {
			t.Fatal("no resolution_updated for the closed turn arrived on the player's connection")
		}
		if !settled.IsSettled {
			t.Error("the resolution the player received after close must be settled")
		}
		if len(settled.Targets) != 1 || settled.Targets[0].ProjectedDamage != projected {
			t.Errorf("player's settled targets = %+v, want one entry with ProjectedDamage %d", settled.Targets, projected)
		}
	})
}

// A payload without actorId cannot be attributed to a character, so it is refused at the
// boundary instead of resolving against a sheet nobody owns.
func TestE2E_AttackWithoutActorIDIsRefused(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	sendWS(t, player, "enqueue_action", map[string]any{
		"targetId": []string{f.victimID.String()},
		"attack": map[string]any{
			"hit":    map[string]any{"skillName": enum.Accuracy.String()},
			"damage": map[string]any{"skillName": enum.Force.String()},
		},
	})

	if code := awaitErrorCode(t, player, 2*time.Second); code != "invalid_action" {
		t.Errorf("error code = %q, want invalid_action", code)
	}
}

// An unknown skill name is a client bug and must come back as a WS error, not become a
// silent zero deep inside the resolver.
func TestE2E_AttackWithUnknownSkillIsRefused(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId":  f.attackerID.String(),
		"targetId": []string{f.victimID.String()},
		"attack": map[string]any{
			"hit":    map[string]any{"skillName": "Kamehameha"},
			"damage": map[string]any{"skillName": enum.Force.String()},
		},
	})

	if code := awaitErrorCode(t, player, 2*time.Second); code != "invalid_action" {
		t.Errorf("error code = %q, want invalid_action", code)
	}
}

// A player cannot act through a character they do not own.
func TestE2E_ActingThroughAnotherPlayersCharacterIsRefused(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId":  uuid.New().String(), // a character nobody in this match owns
		"targetId": []string{f.victimID.String()},
	})

	if code := awaitErrorCode(t, player, 2*time.Second); code != "game_error" {
		t.Errorf("error code = %q, want game_error", code)
	}
}

// TestE2E_ARoundWhereNoActionCanPayClosesItself proves the second done-criterion: the round ends on
// its own when nothing pending can still pay, and the whole table is told.
func TestE2E_ARoundWhereNoActionCanPayClosesItself(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	masterMsgs := newCollector(master)
	// Started at connect time, before anything is sent — otherwise the round_closed
	// broadcast can arrive before this test ever asks for it and be missed entirely.
	playerMsgs := newCollector(player)

	// Race, so the economy is on at all.
	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{
		Mode: string(enum.Race),
	})
	if !masterMsgs.await(game.MsgTypeRoundModeChanged, 2*time.Second) {
		t.Fatal("the regime switch was never announced")
	}

	// One action, from the attacker. topFaceSource gives 10+10 = 20 on every check, so the
	// price is 20 and the single action pays for itself exactly.
	sendWS(t, player, string(game.MsgTypeEnqueueAction), game.ActionPayload{
		ActorID:  f.attackerID,
		TargetID: []uuid.UUID{f.victimID},
		Attack:   &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}},
	})
	// Wait for the enqueue to land before opening — enqueue_action (player) and
	// open_next_action (master) travel on different connections with no ordering guarantee
	// between them, so opening too early would find an empty queue.
	if !playerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the action was never acknowledged as enqueued")
	}

	// First open consumes it; the second finds nothing that can pay.
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !masterMsgs.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("the first action never opened")
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})

	if !masterMsgs.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round ended and nobody was told")
	}

	t.Run("the payload names the regime that just ended", func(t *testing.T) {
		payload := awaitRoundClosed(t, masterMsgs)
		if payload.RoundMode != string(enum.Race) {
			t.Errorf("roundMode = %q, want %q", payload.RoundMode, enum.Race)
		}
	})

	t.Run("the players hear it too — the round is table state, not master state", func(t *testing.T) {
		if !playerMsgs.await(game.MsgTypeRoundClosed, 2*time.Second) {
			t.Error("the player should have heard round_closed too — it is table state, not master state")
		}
	})
}

// TestE2E_ReopeningAnEmptyQueueStillSettlesTheClosedTurn is Task 4b's delivery-level guarantee:
// a closed turn must never be dropped because the next one could not open.
//
// The fixture is Free mode (the default — no economy, no NoActionCanPay branch), with exactly
// one queued action. The first open_next_action opens it as turn 1. The second finds an empty
// queue: MatchSession.OpenNextAction closes turn 1 (applying its damage) BEFORE it can fail to
// find a next action, so by the time Execute returns an error, turn 1 is already closed. This
// is deterministic, not a race — see the "closing the turn applies and persists the damage"
// subtest above, whose workaround exists precisely because this path used to swallow the
// closed turn's resolution.
func TestE2E_ReopeningAnEmptyQueueStillSettlesTheClosedTurn(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	masterMsgs := newCollector(master)
	playerMsgs := newCollector(player)

	hpBefore := f.victimHP(t)

	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId":  f.attackerID.String(),
		"targetId": []string{f.victimID.String()},
		"speed":    map[string]any{"bar": 0, "rollCheck": map[string]any{"skillName": enum.Legerity.String()}},
		"attack": map[string]any{
			"weapon": "Sword",
			"hit":    map[string]any{"skillName": enum.Accuracy.String()},
			"damage": map[string]any{"skillName": enum.Force.String()},
		},
	})
	if !playerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the action was never acknowledged as enqueued")
	}

	// Opens the only queued action as turn 1.
	sendWS(t, master, "open_next_action", map[string]any{})
	if !masterMsgs.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("the first action never opened")
	}
	var turn1ID uuid.UUID
	for _, m := range masterMsgs.snapshotMessages() {
		if m.Type != game.MsgTypeTurnOpened {
			continue
		}
		var p game.TurnOpenedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal turn_opened: %v", err)
		}
		turn1ID = p.TurnID
	}
	if turn1ID == uuid.Nil {
		t.Fatal("no turn_opened payload carried a turn id")
	}

	// The queue is now empty. Reopening must still close turn 1 and report the failure to
	// open a next one — this is Task 4b's bug, reproduced over the real WS handler.
	sendWS(t, master, "open_next_action", map[string]any{})

	if !masterMsgs.await(game.MsgTypeError, 2*time.Second) {
		t.Fatal("the master was never told the reopen failed")
	}

	t.Run("the closed turn's settled resolution still reaches the table", func(t *testing.T) {
		findSettled := func(c *collector) *game.ResolutionUpdatedPayload {
			for _, m := range c.snapshotMessages() {
				if m.Type != game.MsgTypeResolutionUpdate {
					continue
				}
				var p game.ResolutionUpdatedPayload
				if err := json.Unmarshal(m.Payload, &p); err != nil {
					t.Fatalf("unmarshal resolution_updated: %v", err)
				}
				if p.TurnID == turn1ID && p.IsSettled {
					return &p
				}
			}
			return nil
		}
		if !masterMsgs.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
			t.Fatal("the master never received any resolution_updated for the failed reopen")
		}
		if findSettled(masterMsgs) == nil {
			t.Error("the master never received the settled resolution_updated for the closed turn")
		}
		// The player owns both the attacker and the victim (see newCombatFixture), so they are
		// entitled to the unredacted settled resolution too, same as in the sibling subtest
		// above.
		if !playerMsgs.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
			t.Fatal("the player never received any resolution_updated for the closed turn")
		}
		if findSettled(playerMsgs) == nil {
			t.Error("the player never received the settled resolution_updated for the closed turn")
		}
	})

	t.Run("the closed turn was still persisted through PersistTurnClose", func(t *testing.T) {
		found := false
		for _, id := range f.roundRepo.persistedTurnIDs() {
			if id == turn1ID {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("persisted turn ids = %v, want %v among them", f.roundRepo.persistedTurnIDs(), turn1ID)
		}
	})

	t.Run("the damage was still applied and persisted to the sheet", func(t *testing.T) {
		if !f.writer.awaitPersisted(3 * time.Second) {
			t.Fatal("the closed turn's damage never persisted")
		}
		if got := f.victimHP(t); got >= hpBefore {
			t.Errorf("HP = %d, want less than %d (%d) — the hit that closed turn 1 must still land",
				got, hpBefore, hpBefore)
		}
	})
}

// TestE2E_ARacingRoundRunsOnTheBars drives a whole Race round over real WebSockets: two
// characters enqueue, the master opens, the order comes out of the bars rather than out of
// insertion, and the balances that cross into the next round are the ones the rules say.
//
// The dice are scripted, so the numbers are exact instead of lucky.
func TestE2E_ARacingRoundRunsOnTheBars(t *testing.T) {
	f := newCombatFixture(t)
	// Legerity is 0 on a factory sheet, so actionSpeed IS the dice total. Both enqueued actions
	// below carry Attack{Hit: Accuracy} with no Weapon (unarmed → Fist, 3 damage dice), and
	// rollActionDice rolls EVERY check an action carries, once, at enqueue time — not just
	// Speed. Each action therefore consumes, in this order: Speed (o conjunto 2D10 — Roll não
	// rola extras; eles só caem quando um viés os pede), Hit (same 2-face shape), then
	// Damage (Fist's 3 dice). 7 faces per action, 14 total, attacker enqueued before victim:
	//
	//	attacker Speed   faces[ 0: 2] = 3,3   → 3+3 = 6   (asserted: the frozen price)
	//	attacker Hit     faces[ 2: 4] = 5,5   → unasserted
	//	attacker Damage  faces[ 4: 7] = 2,2,2 → unasserted
	//	victim   Speed   faces[ 7: 9] = 8,8   → 8+8 = 16  (asserted: leads the bar)
	//	victim   Hit     faces[ 9:11] = 5,5   → unasserted
	//	victim   Damage  faces[11:14] = 2,2,2 → unasserted
	//
	// scriptedFaces fails loudly on any roll past face 14 instead of repeating one, so both
	// asserted numbers are provably driven by the script, not a coincidence of a fallback.
	src := &scriptedFaces{faces: []int{
		3, 3, // attacker speed  (asserted: 6)
		5, 5, // attacker hit    (unasserted)
		2, 2, 2, // attacker damage    (unasserted)
		8, 8, // victim speed    (asserted: 16)
		5, 5, // victim hit      (unasserted)
		2, 2, 2, // victim damage      (unasserted)
	}}
	f.setRollSource(src)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := newCollector(master)
	playerMsgs := newCollector(player)

	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{
		Mode: string(enum.Race),
	})
	if !masterMsgs.await(game.MsgTypeRoundModeChanged, 2*time.Second) {
		t.Fatal("the regime switch was never announced")
	}

	// bars_updated goes to the master after EVERY mutation (regime switch, each enqueue, each
	// open), so by the time the regime-switch ack landed there is already one in flight. Plain
	// `collector.await` only checks "has at least one arrived, ever" — it would trivially
	// re-pass on that first, stale one instead of waiting for the fresh one each step below
	// actually depends on. awaitCount pins a specific, growing count instead, which is what
	// makes each wait mean "the event this step caused", not "some event of this type, at some
	// point". The PLAYER only gets one when their view changes (spec 2026-11-04 D1) — here,
	// at each open and at the round's close, never at the switch or an enqueue.
	if !awaitCount(masterMsgs, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("bars_updated never followed the regime switch")
	}

	// enqueue_action (player) and open_next_action (master) travel on independent connections
	// with no ordering guarantee between them — awaiting the enqueue's own ack count (not a
	// bare await, for the same staleness reason as above) is the real happens-before edge.
	enqueue := func(actor uuid.UUID, wantAcks, wantBars int) {
		t.Helper()
		sendWS(t, player, string(game.MsgTypeEnqueueAction), game.ActionPayload{
			ActorID: actor,
			Attack:  &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}},
		})
		if !awaitCount(playerMsgs, game.MsgTypeActionEnqueued, wantAcks, 2*time.Second) {
			t.Fatalf("actor %v: enqueue ack #%d never arrived", actor, wantAcks)
		}
		if !awaitCount(masterMsgs, game.MsgTypeBarsUpdated, wantBars, 2*time.Second) {
			t.Fatalf("actor %v: the master's bars_updated #%d never followed the enqueue", actor, wantBars)
		}
	}
	enqueue(f.attackerID, 1, 2) // 6
	enqueue(f.victimID, 2, 3)   // 16

	// All of this round's dice already fell — rollActionDice runs entirely at enqueue time,
	// never on open — so this is the earliest point an overrun could have happened, and the
	// only thing that can rescue an under-scripted face list from becoming a silent 16-by-luck
	// again.
	if src.overran {
		t.Fatal("the scripted dice ran out — a roll consumed more faces than this test accounted for")
	}

	t.Run("bars_updated announces the order to the master before anything opens", func(t *testing.T) {
		// The order is the master's (spec D1) — a player's copy carries `order: []`.
		bars := lastBarsUpdated(t, masterMsgs)
		if len(bars.Order) != 2 {
			t.Fatalf("order = %d slots, want 2", len(bars.Order))
		}
		if bars.Order[0].ActorID != f.victimID {
			t.Error("the character who rolled 16 leads the general bar, not the one inserted first")
		}
	})

	t.Run("the master opens, and the faster character goes first", func(t *testing.T) {
		sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
		if !awaitCount(masterMsgs, game.MsgTypeTurnOpened, 1, 2*time.Second) {
			t.Fatal("nothing opened")
		}
		// Pins the bars_updated this open produced before "the price froze" reads it —
		// that subtest sends nothing itself, so it depends entirely on this wait.
		if !awaitCount(playerMsgs, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
			t.Fatal("the player's bars_updated never followed the first open")
		}
		opened := lastTurnOpened(t, masterMsgs)
		if opened.ActorID != f.victimID {
			t.Errorf("actor = %v, want the faster character %v", opened.ActorID, f.victimID)
		}
	})

	t.Run("the price froze at the slowest pending speed", func(t *testing.T) {
		bars := lastBarsUpdated(t, playerMsgs)
		if got := bars.Prices[string(action.BarAction)]; got != 6 {
			t.Errorf("price = %d, want the slowest pending speed, 6", got)
		}
	})

	t.Run("the second open takes the slower character", func(t *testing.T) {
		sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
		// count 2, not a bare await: turn_opened already fired once for the first open, so a
		// bare await would trivially re-pass on that stale message before the second one lands.
		if !awaitCount(masterMsgs, game.MsgTypeTurnOpened, 2, 2*time.Second) {
			t.Fatal("the second action never opened")
		}
		opened := lastTurnOpened(t, masterMsgs)
		if opened.ActorID != f.attackerID {
			t.Errorf("actor = %v, want %v", opened.ActorID, f.attackerID)
		}
	})

	t.Run("the third open finds nothing that can pay, and the round closes itself", func(t *testing.T) {
		sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
		if !masterMsgs.await(game.MsgTypeRoundClosed, 2*time.Second) {
			t.Fatal("the round ended and nobody was told")
		}
	})

	t.Run("the carry crossed over, ceiling applied", func(t *testing.T) {
		// The closing bars_updated (broadcastBars runs unconditionally on every
		// open_next_action, before it decides whether a turn or the round closed) and
		// round_closed are two independent sends; nothing pins their relative arrival order at
		// this connection. Waiting for the player's 3rd bars_updated (one per open, one for the
		// close) directly — count pinning again — is what guarantees the carry-over numbers
		// below are the post-close ones.
		if !awaitCount(playerMsgs, game.MsgTypeBarsUpdated, 3, 2*time.Second) {
			t.Fatal("bars_updated never followed the round closing")
		}
		bars := lastBarsUpdated(t, playerMsgs)
		byChar := map[uuid.UUID]game.CharacterBarsPayload{}
		for _, c := range bars.Characters {
			byChar[c.CharacterID] = c
		}
		// The fast one kept 16 − 6 = 10, clipped to the ceiling of 6.
		if got := byChar[f.victimID].ActionBalance; got != 6 {
			t.Errorf("fast balance = %v, want 6 — a leftover of 10 is clipped to the round price", got)
		}
		// The slowest of the round starts the next one from zero.
		if got := byChar[f.attackerID].ActionBalance; got != 0 {
			t.Errorf("slow balance = %v, want 0", got)
		}
		if len(byChar[f.attackerID].ActionSpeeds) != 0 {
			t.Error("the round's speed history is cleared; only the balance crosses over")
		}
	})
}

// TestE2E_PlayerBarsShowOnlyWhatTheMasterOpened pins spec D1 over real WebSockets: pending
// actions and every unopened die are the master's secret. The player's bars_updated — and the
// bars in their match_full_state after a reconnect — carry only what the master has opened;
// the master's carry the whole live view.
//
// Same scripted dice as TestE2E_ARacingRoundRunsOnTheBars: the attacker rolls 6, the victim 16.
func TestE2E_PlayerBarsShowOnlyWhatTheMasterOpened(t *testing.T) {
	f := newCombatFixture(t)
	src := &scriptedFaces{faces: []int{
		3, 3, // attacker speed: 6
		5, 5, // attacker hit
		2, 2, 2, // attacker damage
		8, 8, // victim speed: 16
		5, 5, // victim hit
		2, 2, 2, // victim damage
	}}
	f.setRollSource(src)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	masterMsgs := newCollector(master)
	playerMsgs := newCollector(player)
	// O registro do jogador termina depois do room_state: sem esperar o match_full_state dele, o
	// broadcastBars do change_round_mode o encontra sem entrada no cache e lhe manda barras.
	awaitHandedTheTable(t, "the player", playerMsgs)

	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{
		Mode: string(enum.Race),
	})
	// The master gets every snapshot; wait on a growing count (see awaitCount) so a stale copy
	// never stands in for a fresh one.
	awaitMaster := func(n int, what string) {
		t.Helper()
		if !awaitCount(masterMsgs, game.MsgTypeBarsUpdated, n, 2*time.Second) {
			t.Fatalf("the master's bars_updated #%d never followed %s", n, what)
		}
	}
	awaitMaster(1, "the regime switch")
	for i, actor := range []uuid.UUID{f.attackerID, f.victimID} {
		sendWS(t, player, string(game.MsgTypeEnqueueAction), game.ActionPayload{
			ActorID: actor,
			Attack:  &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}},
		})
		awaitMaster(i+2, "an enqueue")
	}
	if src.overran {
		t.Fatal("the scripted dice ran out — a roll consumed more faces than this test accounted for")
	}

	t.Run("the player hears nothing of the enqueues — not even a bars_updated", func(t *testing.T) {
		// Neither the switch nor an enqueue changes anything a player may see, and a fresh
		// snapshot with nothing new in it would still tell them that something secret
		// happened. Nothing reaches the player to serve as a barrier, so this waits out a
		// quiet window after the master's copy of the last snapshot.
		time.Sleep(150 * time.Millisecond)
		if n := playerMsgs.count(game.MsgTypeBarsUpdated); n != 0 {
			t.Errorf("the player received %d bars_updated, want 0; last: %s", n, lastBarsRaw(t, playerMsgs))
		}
	})

	t.Run("the master's bars carry the queued speeds and the provisional price", func(t *testing.T) {
		bars := lastBarsUpdated(t, masterMsgs)
		if got := bars.ProvisionalPrices[string(action.BarAction)]; got != 6 {
			t.Errorf("provisionalPrices.action = %d, want 6 (the slowest pending speed)", got)
		}
		byChar := barsByChar(bars)
		if got := byChar[f.attackerID].PendingActionSpeeds; len(got) != 1 || got[0] != 6 {
			t.Errorf("attacker pendingActionSpeeds = %v, want [6]", got)
		}
		if got := byChar[f.victimID].PendingActionSpeeds; len(got) != 1 || got[0] != 16 {
			t.Errorf("victim pendingActionSpeeds = %v, want [16]", got)
		}
		if len(bars.Order) != 2 {
			t.Errorf("order = %d slots, want 2", len(bars.Order))
		}
	})

	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	awaitMaster(4, "the open")
	if !awaitCount(playerMsgs, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("the player's bars_updated never followed the open")
	}

	t.Run("once the master opens, the player sees the price and the opened speed only", func(t *testing.T) {
		if n := playerMsgs.count(game.MsgTypeBarsUpdated); n != 1 {
			t.Errorf("the player received %d bars_updated for one open, want 1", n)
		}
		assertPlayerBarsView(t, string(lastBarsRaw(t, playerMsgs)))
		bars := lastBarsUpdated(t, playerMsgs)
		if got := bars.Prices[string(action.BarAction)]; got != 6 {
			t.Errorf("prices.action = %d, want the frozen 6", got)
		}
		byChar := barsByChar(bars)
		if got := byChar[f.victimID].ActionSpeeds; len(got) != 1 || got[0] != 16 {
			t.Errorf("victim actionSpeeds = %v, want the opened [16]", got)
		}
		if got := byChar[f.attackerID].ActionSpeeds; len(got) != 0 {
			t.Errorf("attacker actionSpeeds = %v, want none — their action is still queued", got)
		}
	})

	t.Run("the master still sees the attacker pending", func(t *testing.T) {
		byChar := barsByChar(lastBarsUpdated(t, masterMsgs))
		if got := byChar[f.attackerID].PendingActionSpeeds; len(got) != 1 || got[0] != 6 {
			t.Errorf("attacker pendingActionSpeeds = %v, want [6]", got)
		}
	})

	t.Run("a reconnecting player's match_full_state carries the player view", func(t *testing.T) {
		player.Close() //nolint:errcheck
		late := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
		defer late.Close()   //nolint:errcheck
		readMessage(t, late) // room_state
		lateMsgs := collectFrom(late)
		if !lateMsgs.await(game.MsgTypeMatchFullState, 2*time.Second) {
			t.Fatal("the reconnecting player never received match_full_state")
		}
		var full struct {
			Bars json.RawMessage `json:"bars"`
		}
		if err := json.Unmarshal(
			findMessage(t, lateMsgs.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &full,
		); err != nil {
			t.Fatalf("unmarshal match_full_state: %v", err)
		}
		assertPlayerBarsView(t, string(full.Bars))
		var bars game.BarsUpdatedPayload
		if err := json.Unmarshal(full.Bars, &bars); err != nil {
			t.Fatalf("unmarshal match_full_state.bars: %v", err)
		}
		byChar := barsByChar(bars)
		if got := byChar[f.victimID].ActionSpeeds; len(got) != 1 || got[0] != 16 {
			t.Errorf("victim actionSpeeds = %v, want the opened [16]", got)
		}
		if got := byChar[f.attackerID].ActionSpeeds; len(got) != 0 {
			t.Errorf("attacker actionSpeeds = %v, want none — their action is still queued", got)
		}
	})
}

// TestE2E_ReactionBarsReachEachRecipientAsTheyMaySeeThem pins the two bars_updated a reaction
// sends: attach_reaction changes the master's bars only (the repel's speed is charged,
// secretly — the players hear nothing of it) and open_reaction the players' (the speed turns
// public).
func TestE2E_ReactionBarsReachEachRecipientAsTheyMaySeeThem(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	awaitHandedTheTable(t, "the player", pc)

	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{
		Mode: string(enum.Race),
	})
	if !mc.await(game.MsgTypeRoundModeChanged, 2*time.Second) {
		t.Fatal("the regime switch was never announced")
	}
	actionID := f.openAttackOn(t, player, master, mc)
	// The open's own bars_updated is the baseline: what follows must come from the reaction.
	// The master's 3rd (switch, enqueue, open); the player's 1st (only the open changed what
	// a player may see).
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 3, 2*time.Second) ||
		!awaitCount(pc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("bars_updated never followed the open")
	}
	seq := lastBarsUpdated(t, mc).Seq

	sword := "Sword"
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: f.victimID, ReactToID: actionID, ReactionKind: "repel",
		Repel: &game.RepelPayload{Weapon: &sword},
	})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatalf("the reactor never got reaction_attached; got %v", messageTypes(pc.snapshotMessages()))
	}
	reactionID := lastReactionAttached(t, pc).ReactionID

	t.Run("attach: the master's bars carry the reaction's speed, the player hears nothing", func(t *testing.T) {
		if !awaitBarsAfter(t, mc, seq, 2*time.Second) {
			t.Fatal("no bars_updated reached the master after the attach")
		}
		if got := barsByChar(lastBarsUpdated(t, mc))[f.victimID].ActionSpeeds; len(got) != 1 {
			t.Errorf("master: victim actionSpeeds = %v, want the repel's one speed", got)
		}
		// Quiet window after the master's copy: nothing reaches the player to be a barrier.
		time.Sleep(150 * time.Millisecond)
		if n := pc.count(game.MsgTypeBarsUpdated); n != 1 {
			t.Errorf("the player has %d bars_updated, want still 1 — the attach changed nothing "+
				"a player may see", n)
		}
		if got := barsByChar(lastBarsUpdated(t, pc))[f.victimID].ActionSpeeds; len(got) != 0 {
			t.Errorf("player: victim actionSpeeds = %v, want none — the reaction is not open yet", got)
		}
	})
	seq = lastBarsUpdated(t, pc).Seq

	t.Run("open: the player's bars now carry it", func(t *testing.T) {
		sendWS(t, master, string(game.MsgTypeOpenReaction), game.OpenReactionPayload{ReactionID: reactionID})
		if !awaitBarsAfter(t, pc, seq, 2*time.Second) {
			t.Fatal("no bars_updated followed the open_reaction")
		}
		if got := barsByChar(lastBarsUpdated(t, pc))[f.victimID].ActionSpeeds; len(got) != 1 {
			t.Errorf("player: victim actionSpeeds = %v, want the opened repel's one speed", got)
		}
	})
}

// TestE2E_StartMatchHandsThePlayersTheirBars pins the snapshot start_match sends. The players
// at the lobby table hold no bars yet; this is where they get the base view, so that the
// enqueues that follow — which change nothing a player may see — can reach the master alone.
func TestE2E_StartMatchHandsThePlayersTheirBars(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	f.seedBoard(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	if !mc.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the lobby board")
	}
	// O room_state só diz que o jogador entrou em r.clients; o resto do registro dele
	// (map_full_state, match_full_state, player_joined) corre no Run e pode cair dentro do
	// start_match. O player_joined do mestre é o último passo desse registro.
	awaitSeated(t, mc, 1)

	sendWS(t, master, string(game.MsgTypeStartMatch), map[string]any{})
	if !pc.await(game.MsgTypeMatchStarted, 2*time.Second) {
		t.Fatalf("the player never got match_started; got: %v", messageTypes(pc.snapshotMessages()))
	}
	if !awaitCount(pc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatalf("the player got no bars_updated with the start; got: %v", messageTypes(pc.snapshotMessages()))
	}
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("the master got no bars_updated with the start")
	}
	assertPlayerBarsView(t, string(lastBarsRaw(t, pc)))

	f.enqueueAttack(t, player)
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 2, 2*time.Second) {
		t.Fatal("the master's bars_updated never followed the enqueue")
	}
	time.Sleep(150 * time.Millisecond) // quiet window: nothing reaches the player to be a barrier
	if n := pc.count(game.MsgTypeBarsUpdated); n != 1 {
		t.Errorf("the player has %d bars_updated, want still 1 — the enqueue changed nothing a "+
			"player may see", n)
	}
}

// connectBystander connects the withBystander player and returns their collector. They own
// no character the test acts with, so every bars_updated they get is one the table caused.
func (f *combatFixture) connectBystander(t *testing.T) *collector {
	t.Helper()
	bystander := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	t.Cleanup(func() { bystander.Close() }) //nolint:errcheck
	readMessage(t, bystander)               // room_state
	bc := collectFrom(bystander)
	awaitHandedTheTable(t, "the bystander", bc)
	return bc
}

// awaitHandedTheTable espera o match_full_state de quem acabou de conectar numa partida. O
// room_state só confirma a entrada em r.clients; o Run continua o registro depois dele
// (map_full_state, match_full_state — que anota as barras que o jogador já tem — e
// player_joined), e um comando da mesa que corre antes disso acha o jogador sem barras anotadas
// e lhe manda um bars_updated que o teste não esperava.
func awaitHandedTheTable(t *testing.T, who string, c *collector) {
	t.Helper()
	if !c.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatalf("%s was never handed the table (match_full_state)", who)
	}
}

// awaitSeated espera o player_joined do mestre por n jogadores: o último passo do registro de
// cada um (vale também no lobby, onde não há match_full_state).
func awaitSeated(t *testing.T, mc *collector, n int) {
	t.Helper()
	if !awaitCount(mc, game.MsgTypePlayerJoined, n, 2*time.Second) {
		t.Fatalf("the master saw %d player_joined, want %d — a register never finished", mc.count(game.MsgTypePlayerJoined), n)
	}
}

// assertNoPlayerBarsAtEnqueue sends one more enqueue and fails if the bystander's count of
// bars_updated moves from want: an enqueue changes nothing a player may see (spec D1), so it
// must not be what carries the players' copy of an earlier change.
func (f *combatFixture) assertNoPlayerBarsAtEnqueue(
	t *testing.T, player *websocket.Conn, mc, bc *collector, masterBars, want int,
) {
	t.Helper()
	f.enqueueAttackFrom(t, player, f.victimID)
	if !awaitCount(mc, game.MsgTypeBarsUpdated, masterBars+1, 2*time.Second) {
		t.Fatal("the master's bars_updated never followed the enqueue")
	}
	time.Sleep(150 * time.Millisecond) // quiet window: nothing reaches the player to be a barrier
	if n := bc.count(game.MsgTypeBarsUpdated); n != want {
		t.Errorf("the bystander has %d bars_updated, want still %d — the enqueue changed nothing "+
			"a player may see; last: %s", n, want, lastBarsRaw(t, bc))
	}
}

// TestE2E_ChangeSceneHandsThePlayersTheNewRoundsBars pins the bars_updated a scene change
// sends. The new round has no price and no turn, so the players' view changed right there —
// and if they are not told then, the next secret send by anyone carries their copy, telling
// them that something secret happened (spec 2026-11-04 D1).
func TestE2E_ChangeSceneHandsThePlayersTheNewRoundsBars(t *testing.T) {
	f := newCombatFixture(t, withBystander)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	bc := f.connectBystander(t)
	mc := collectFrom(master)

	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{
		Mode: string(enum.Race),
	})
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("bars_updated never followed the regime switch")
	}
	f.openAttackOn(t, player, master, mc)
	if !awaitCount(bc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("the bystander's bars_updated never followed the open")
	}
	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	// Switch, enqueue, open, close.
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 4, 2*time.Second) {
		t.Fatal("the master's bars_updated never followed the close")
	}
	time.Sleep(150 * time.Millisecond) // let whatever the close sent the players land
	before := bc.count(game.MsgTypeBarsUpdated)
	if got := lastBarsUpdated(t, bc).Prices[string(action.BarAction)]; got == 0 {
		t.Fatal("precondition: the bystander should hold the old round's frozen action price")
	}

	sendWS(t, master, string(game.MsgTypeChangeScene), game.ChangeScenePayload{
		Category: string(enum.Battle), BriefInitialDescription: "Ponte",
	})
	if !mc.await(game.MsgTypeSceneChanged, 2*time.Second) {
		t.Fatal("the scene change was never announced")
	}
	if !awaitCount(bc, game.MsgTypeBarsUpdated, before+1, 2*time.Second) {
		t.Fatal("the bystander got no bars_updated with the scene change")
	}
	assertPlayerBarsView(t, string(lastBarsRaw(t, bc)))
	bars := lastBarsUpdated(t, bc)
	if len(bars.Prices) != 0 || bars.RoundTurns != 0 {
		t.Errorf("prices = %v, roundTurns = %d; want the new round's: no price, no turn",
			bars.Prices, bars.RoundTurns)
	}

	f.assertNoPlayerBarsAtEnqueue(t, player, mc, bc, mc.count(game.MsgTypeBarsUpdated), before+1)
}

// TestE2E_AFailedPullFreezesNoPrice pins what a failed pull_action leaks. A stale id opens
// nothing, so no price freezes (spec 2026-11-04 D7): the players' view does not change and
// they get no bars_updated, and any bars they do see carry no price.
func TestE2E_AFailedPullFreezesNoPrice(t *testing.T) {
	f := newCombatFixture(t, withBystander)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	bc := f.connectBystander(t)
	mc := collectFrom(master)

	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{
		Mode: string(enum.Race),
	})
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
		t.Fatal("bars_updated never followed the regime switch")
	}
	f.enqueueAttack(t, player)
	if !awaitCount(mc, game.MsgTypeBarsUpdated, 2, 2*time.Second) {
		t.Fatal("the master's bars_updated never followed the enqueue")
	}
	time.Sleep(150 * time.Millisecond) // quiet window: the switch and the enqueue send players nothing
	if n := bc.count(game.MsgTypeBarsUpdated); n != 0 {
		t.Fatalf("precondition: the bystander has %d bars_updated before the pull, want 0", n)
	}

	sendWS(t, master, string(game.MsgTypePullAction), game.PullActionPayload{ActionID: uuid.New()})
	if !mc.await(game.MsgTypeError, 2*time.Second) {
		t.Fatal("pulling an action that does not exist was not refused")
	}
	time.Sleep(150 * time.Millisecond)
	if n := bc.count(game.MsgTypeBarsUpdated); n != 0 {
		t.Errorf("the bystander got %d bars_updated after a failed pull, want 0 — nothing changed for them", n)
	}
	if n := bc.count(game.MsgTypeBarsUpdated); n > 0 {
		if got := lastBarsUpdated(t, bc).Prices; len(got) != 0 {
			t.Errorf("the bystander sees prices %v after a failed pull, want none", got)
		}
	}
}

// assertPlayerBarsView fails if a bars payload, as JSON, carries anything of the master's
// view: a provisional price, a pending or deferred speed, or a non-empty order.
func assertPlayerBarsView(t *testing.T, raw string) {
	t.Helper()
	for _, secret := range []string{
		`"provisionalPrices"`, `"pendingActionSpeeds"`, `"pendingMoveSpeeds"`,
		`"deferredActionSpeeds"`, `"deferredMoveSpeeds"`,
	} {
		if strings.Contains(raw, secret) {
			t.Errorf("the player's bars carry %s: %s", secret, raw)
		}
	}
	if !strings.Contains(raw, `"order":[]`) {
		t.Errorf("the player's order must be an empty array: %s", raw)
	}
}

// lastBarsRaw is lastBarsUpdated without the decode: the raw JSON, for asserting which keys
// are on the wire at all.
func lastBarsRaw(t *testing.T, c *collector) json.RawMessage {
	t.Helper()
	msgs := c.snapshotMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type == game.MsgTypeBarsUpdated {
			return msgs[i].Payload
		}
	}
	t.Fatal("no bars_updated in the collected messages")
	return nil
}

// barsByChar indexes a bars payload's rows by character.
func barsByChar(p game.BarsUpdatedPayload) map[uuid.UUID]game.CharacterBarsPayload {
	out := make(map[uuid.UUID]game.CharacterBarsPayload, len(p.Characters))
	for _, c := range p.Characters {
		out[c.CharacterID] = c
	}
	return out
}

// awaitRoundClosed pulls the round_closed payload out of what the collector already has.
func awaitRoundClosed(t *testing.T, c *collector) game.RoundClosedPayload {
	t.Helper()
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeRoundClosed {
			continue
		}
		var p game.RoundClosedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal round_closed: %v", err)
		}
		return p
	}
	t.Fatal("no round_closed in the collected messages")
	return game.RoundClosedPayload{}
}

// awaitCount waits until a collector has gathered at least n messages of the given type.
//
// Plain `collector.await` only checks "has at least one arrived, ever" — once a message of
// that type has already been seen earlier in a test (bars_updated fires after every enqueue
// and every open; turn_opened after every open that doesn't close the round), that check is
// satisfied by the STALE one and returns immediately, racing whatever produced the fresh one.
// Waiting for a specific, growing count is what actually pins a fresh occurrence in place.
func awaitCount(c *collector, want game.MessageType, n int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if c.count(want) >= n {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// lastBarsUpdated pulls the most recent bars_updated payload out of what the collector has
// gathered so far — the bars are re-broadcast after every enqueue and every open, so callers
// want the latest snapshot, not the first one.
func lastBarsUpdated(t *testing.T, c *collector) game.BarsUpdatedPayload {
	t.Helper()
	msgs := c.snapshotMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type != game.MsgTypeBarsUpdated {
			continue
		}
		var p game.BarsUpdatedPayload
		if err := json.Unmarshal(msgs[i].Payload, &p); err != nil {
			t.Fatalf("unmarshal bars_updated: %v", err)
		}
		return p
	}
	t.Fatal("no bars_updated in the collected messages")
	return game.BarsUpdatedPayload{}
}

// lastTurnOpened pulls the most recent turn_opened payload out of what the collector has
// gathered so far.
func lastTurnOpened(t *testing.T, c *collector) game.TurnOpenedPayload {
	t.Helper()
	msgs := c.snapshotMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type != game.MsgTypeTurnOpened {
			continue
		}
		var p game.TurnOpenedPayload
		if err := json.Unmarshal(msgs[i].Payload, &p); err != nil {
			t.Fatalf("unmarshal turn_opened: %v", err)
		}
		return p
	}
	t.Fatal("no turn_opened in the collected messages")
	return game.TurnOpenedPayload{}
}

func awaitErrorCode(t *testing.T, conn *websocket.Conn, d time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, data, err := conn.ReadMessage()
		if err != nil {
			return ""
		}
		var msg game.Message
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.Type != game.MsgTypeError {
			continue
		}
		var p game.ErrorPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			t.Fatalf("unmarshal error payload: %v", err)
		}
		return p.Code
	}
	return ""
}

// O ack do jogador tem que nomear a MESMA ação que o mestre viu entrar na fila. Um actionId
// qualquer, não-zero, passaria num teste que só checasse "não é zero" — e um ID que não casa
// com o do mestre é pior que nenhum, porque pull_action falharia sem explicação.
func TestEnqueueActionAckNamesTheSameActionTheMasterSaw(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	masterMsgs := newCollector(master)
	playerMsgs := newCollector(player)

	f.enqueueAttack(t, player)

	if !playerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the player was never acknowledged for their own enqueue")
	}
	if !masterMsgs.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("the master never saw the action land in the queue")
	}

	var ack game.ActionEnqueuedPayload
	for _, m := range playerMsgs.snapshotMessages() {
		if m.Type == game.MsgTypeActionEnqueued {
			if err := json.Unmarshal(m.Payload, &ack); err != nil {
				t.Fatalf("unmarshal action_enqueued: %v", err)
			}
			break
		}
	}

	var queued game.ActionQueuedPayload
	for _, m := range masterMsgs.snapshotMessages() {
		if m.Type == game.MsgTypeActionQueued {
			if err := json.Unmarshal(m.Payload, &queued); err != nil {
				t.Fatalf("unmarshal action_queued: %v", err)
			}
			break
		}
	}

	if ack.ActionID == uuid.Nil {
		t.Fatal("action_enqueued came back with a zero actionId; the player cannot address their own action")
	}
	if ack.ActionID != queued.ActionID {
		t.Fatalf("ack names %s but the master saw %s enter the queue", ack.ActionID, queued.ActionID)
	}
}

// latestBarsSeq returns the highest Seq among the bars_updated messages a collector has
// gathered so far. This is the test's proxy for "what seq had the table already seen before
// the late connection" — the number match_full_state's Bars.Seq must reproduce EXACTLY, not
// a fresh one, or a reconnecting client's guard against out-of-order snapshots would reset.
func latestBarsSeq(t *testing.T, msgs []game.Message) uint64 {
	t.Helper()
	var seq uint64
	found := false
	for _, m := range msgs {
		if m.Type != game.MsgTypeBarsUpdated {
			continue
		}
		var p game.BarsUpdatedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal bars_updated: %v", err)
		}
		if !found || p.Seq > seq {
			seq = p.Seq
			found = true
		}
	}
	if !found {
		t.Fatal("no bars_updated observed before the late connections — the test setup is wrong")
	}
	return seq
}

// findMessage returns the first message of the given type, or fails the test — every caller
// here already confirmed one arrived via collector.await, so a miss means the payload could
// not be found where await said it would be, not that it never came.
func findMessage(t *testing.T, msgs []game.Message, want game.MessageType) game.Message {
	t.Helper()
	for _, m := range msgs {
		if m.Type == want {
			return m
		}
	}
	t.Fatalf("no %s message found in %d collected messages", want, len(msgs))
	return game.Message{}
}

// Quem entra no meio — ou reconecta, e o hook do front reconecta até cinco vezes sozinho —
// fica sem barras, sem regime, sem cena, sem turno aberto e sem reações pendentes, até alguma
// coisa mudar por acaso. match_full_state fecha esse buraco no register arm de Run().
func TestMatchFullStateOnConnectCarriesTheCombatState(t *testing.T) {
	f := newCombatFixture(t)

	// The master stays connected for the whole test — it is the one who opens the turn, and
	// keeping it up means the room never goes empty (an empty room closes itself in Run(),
	// which would also reset r.barsSeq on the next connect — a false positive for the seq
	// assertion below).
	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master.Close()   //nolint:errcheck
	readMessage(t, master) // room_state
	masterMsgs := newCollector(master)

	// A first player connection sends the attack, then drops — the room stays alive because
	// the master is still there.
	setupPlayer := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	readMessage(t, setupPlayer) // room_state
	setupPlayerMsgs := newCollector(setupPlayer)

	f.enqueueAttack(t, setupPlayer)
	if !setupPlayerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the action was never acknowledged as enqueued")
	}
	setupPlayer.Close() //nolint:errcheck

	// The master opens it — this is what leaves a turn open for the late connections below.
	sendWS(t, master, "open_next_action", map[string]any{})
	if !masterMsgs.await(game.MsgTypeResolutionUpdate, 3*time.Second) {
		t.Fatal("the master never received the projection for the opened turn")
	}
	if !masterMsgs.await(game.MsgTypeBarsUpdated, 2*time.Second) {
		t.Fatal("no bars_updated observed before the late connections — nothing to compare seq against")
	}
	// The CURRENT seq, as the table already knew it, captured BEFORE either late connection —
	// this is the ground truth the Bars.Seq assertions below are checked against.
	wantSeq := latestBarsSeq(t, masterMsgs.snapshotMessages())

	// The player reconnects mid-turn — a genuine late joiner on this connection, exactly the
	// "reconnects up to five times on its own" case the front's hook produces.
	latePlayer := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer latePlayer.Close() //nolint:errcheck
	latePlayerMsgs := newCollector(latePlayer)
	if !latePlayerMsgs.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the late player never received match_full_state")
	}

	// The master reconnects too — closing and redialing the same connection while the turn is
	// still open. latePlayer is already registered at this point, so the room does not empty
	// out when the original master connection drops.
	master.Close() //nolint:errcheck
	lateMaster := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer lateMaster.Close() //nolint:errcheck
	lateMasterMsgs := newCollector(lateMaster)
	if !lateMasterMsgs.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the reconnecting master never received match_full_state")
	}

	var p, m game.MatchFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, latePlayerMsgs.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &p,
	); err != nil {
		t.Fatalf("unmarshal the late player's match_full_state: %v", err)
	}
	if err := json.Unmarshal(
		findMessage(t, lateMasterMsgs.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &m,
	); err != nil {
		t.Fatalf("unmarshal the reconnecting master's match_full_state: %v", err)
	}

	if p.OpenTurn == nil || p.OpenTurn.TurnID == uuid.Nil {
		t.Fatal("the late player did not learn that a turn is open")
	}
	if p.RoundMode == "" {
		t.Fatal("the late player did not learn the round regime")
	}
	// Eixo do TEMPO: o turno está aberto, logo o cálculo é do mestre.
	if p.Resolution != nil {
		t.Fatal("an open turn's resolution reached a player; that calculation is the master's")
	}
	if m.Resolution == nil {
		t.Fatal("the master reconnected into an open turn and lost the calculation")
	}
	// O seq atravessa a reconexão: se viesse um seq novo, a guarda do cliente zeraria e o
	// próximo bars_updated atrasado seria aplicado por cima de um estado mais novo.
	if p.Bars.Seq != wantSeq {
		t.Fatalf("match_full_state stamped seq %d for the player, want the current %d", p.Bars.Seq, wantSeq)
	}
	if m.Bars.Seq != wantSeq {
		t.Fatalf("match_full_state stamped seq %d for the master, want the current %d", m.Bars.Seq, wantSeq)
	}
}

// O Room só fecha quando o ÚLTIMO cliente sai. Se o mestre cai e os jogadores ficam, a fila
// segue inteira na memória — e action_queued, que dispara no instante do enfileiramento, nunca
// se repete. Reconectado, o mestre recebia barras, cena, regime, turno e resolução, e nenhum
// actionId: pull_action ficava morto para tudo que já estava na fila.
//
// Não é perda de dado; é cegueira de UM cliente sobre dado que está lá.
func TestMatchFullStateCarriesTheQueueToTheMasterOnly(t *testing.T) {
	f := newCombatFixture(t, withBystander)

	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	readMessage(t, master) // room_state
	masterMsgs := collectFrom(master)

	// Two players, one action each. They stay connected for the whole test: the room only
	// closes when the LAST client leaves, and their staying is exactly the situation that
	// keeps the queue alive across the master's absence.
	player := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	readMessage(t, player) // room_state
	f.enqueueAttack(t, player)

	other := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer other.Close()   //nolint:errcheck
	readMessage(t, other) // room_state
	f.enqueueAttackFrom(t, other, f.bystanderID)

	if !awaitCount(masterMsgs, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatalf("the master did not see both actions enter the queue; it received: %v",
			messageTypes(masterMsgs.snapshotMessages()))
	}
	// The IDs as the master learned them LIVE — the ground truth the snapshot must reproduce
	// exactly. A snapshot that invented fresh IDs would still look plausible in isolation.
	live := map[uuid.UUID]uuid.UUID{} // actionId → actorId
	for _, m := range masterMsgs.snapshotMessages() {
		if m.Type != game.MsgTypeActionQueued {
			continue
		}
		var q game.ActionQueuedPayload
		if err := json.Unmarshal(m.Payload, &q); err != nil {
			t.Fatalf("unmarshal action_queued: %v", err)
		}
		live[q.ActionID] = q.ActorID
	}
	if len(live) != 2 {
		t.Fatalf("expected two distinct queued action IDs, got %d: %v", len(live), live)
	}

	// The master drops and comes back — nothing is opened, so this is the plain "nothing
	// opened yet, two things waiting" state, the one round.HasOpenTurn() is false in.
	master.Close() //nolint:errcheck
	lateMaster := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer lateMaster.Close() //nolint:errcheck
	lateMasterMsgs := collectFrom(lateMaster)
	if !lateMasterMsgs.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the reconnecting master never received match_full_state")
	}

	var m game.MatchFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, lateMasterMsgs.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &m,
	); err != nil {
		t.Fatalf("unmarshal the reconnecting master's match_full_state: %v", err)
	}
	if len(m.Queue) != 2 {
		t.Fatalf("the reconnecting master got %d queued actions, want the 2 still pending: %+v",
			len(m.Queue), m.Queue)
	}
	for _, q := range m.Queue {
		actorID, ok := live[q.ActionID]
		if !ok {
			t.Fatalf("match_full_state named actionId %s, which the master never saw in an "+
				"action_queued — pull_action would be sent an ID the queue does not hold", q.ActionID)
		}
		if q.ActorID != actorID {
			t.Fatalf("actionId %s came back with actorId %s, want %s", q.ActionID, q.ActorID, actorID)
		}
		if len(q.Bars) == 0 {
			t.Fatalf("actionId %s came back charging no bar; action_queued always names at least one",
				q.ActionID)
		}
	}

	// The master's bars carry the projected order of what is waiting — the order is theirs.
	if len(m.Bars.Order) != 2 {
		t.Fatalf("the reconnecting master's bars carry %d order slots, want the 2 pending: %+v",
			len(m.Bars.Order), m.Bars.Order)
	}

	// And the other half: a PLAYER reconnecting into the same queue learns nothing about it.
	// The queue is secret, and so is its projected order (spec 2026-11-04 D1): Bars.Order is
	// empty for a player.
	player.Close() //nolint:errcheck
	latePlayer := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer latePlayer.Close() //nolint:errcheck
	latePlayerMsgs := collectFrom(latePlayer)
	if !latePlayerMsgs.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the late player never received match_full_state")
	}
	var p game.MatchFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, latePlayerMsgs.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &p,
	); err != nil {
		t.Fatalf("unmarshal the late player's match_full_state: %v", err)
	}
	if len(p.Queue) != 0 {
		t.Fatalf("a player was handed %d pending actions: %+v — the queue is secret, and this "+
			"one reads the table's intentions straight off the wire", len(p.Queue), p.Queue)
	}
	if len(p.Bars.Order) != 0 {
		t.Fatalf("a player was handed the projected order %+v — pending actions are the master's "+
			"secret", p.Bars.Order)
	}
	// The bars themselves still reached them, so the assertions above are about secrecy and
	// not about an empty payload.
	if len(p.Bars.Characters) == 0 {
		t.Fatal("the late player got no bars either: the snapshot is empty, so the secrecy " +
			"assertions above prove nothing")
	}
}

// This is the regression buildMatchFullState's round.HasOpenTurn() guard exists to prevent.
//
// round.CurrentTurn() returns the round's LAST turn regardless of whether it already closed —
// a round sits with its last turn closed for the whole window between close_turn and the next
// open_next_action. A late connection during that window must NOT be told a turn is open, and
// the master must not be handed a Resolution for it either: that closed turn's settled
// resolution was already broadcast to the table via resolution_updated when it closed, and
// match_full_state does not owe it again.
//
// A naive `if t := round.CurrentTurn(); t != nil` (rather than HasOpenTurn()) would pass every
// other assertion in this file — the sibling test above always reconnects while a turn is
// still open — so this scenario needs its own connection, made specifically in the closed
// window, to be caught at all.
func TestMatchFullStateOmitsOpenTurnBetweenCloseAndNextOpen(t *testing.T) {
	f := newCombatFixture(t)

	// The master stays connected for the whole test, same reasoning as the sibling test: an
	// empty room closes itself in Run(), which would reset r.barsSeq on the next connect.
	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master.Close()   //nolint:errcheck
	readMessage(t, master) // room_state
	masterMsgs := newCollector(master)

	setupPlayer := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	readMessage(t, setupPlayer) // room_state
	setupPlayerMsgs := newCollector(setupPlayer)

	f.enqueueAttack(t, setupPlayer)
	if !setupPlayerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the action was never acknowledged as enqueued")
	}
	setupPlayer.Close() //nolint:errcheck

	sendWS(t, master, "open_next_action", map[string]any{})
	if !masterMsgs.await(game.MsgTypeResolutionUpdate, 3*time.Second) {
		t.Fatal("the master never received the projection for the opened turn")
	}

	// Close it — and deliberately do NOT open a next one. Nothing else is queued, so the round
	// itself stays open; only its last turn is closed. This is the exact window the fix
	// protects.
	sendWS(t, master, "close_turn", map[string]any{"confirm": true})
	if !f.writer.awaitPersisted(3 * time.Second) {
		t.Fatal("the turn never closed and persisted")
	}

	// A late connection now, with the round sitting on "last turn closed, nothing open yet".
	late := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer late.Close() //nolint:errcheck
	lateMsgs := newCollector(late)
	if !lateMsgs.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the late connection never received match_full_state")
	}

	var got game.MatchFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, lateMsgs.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &got,
	); err != nil {
		t.Fatalf("unmarshal match_full_state: %v", err)
	}

	if got.OpenTurn != nil {
		t.Fatalf("OpenTurn = %+v, want nil — the round's last turn already closed", got.OpenTurn)
	}
	if got.Resolution != nil {
		t.Fatal("Resolution present for a round with no open turn — the closed turn's " +
			"resolution was already broadcast to the table when it settled")
	}
}

// ─── o movimento aplicado ao tabuleiro ──────────────────────────────────────
//
// Até aqui uma ação de mover acontecia e a peça não saía do lugar: o motor resolvia a
// velocidade e checava a parede, mas nada aplicava o resultado ao tabuleiro — e o fog nunca
// recalculava, porque do ponto de vista do servidor nada tinha se movido.

// moveBoardGrid is the board the two move tests share: 30x30 square cells of 64px, so cell
// (c,r) centres on ((c+0.5)*64, (r+0.5)*64).
var moveBoardGrid = mapentity.GridShape{
	Kind: mapentity.GridKindSquare, Cols: 30, Rows: 30, CellSize: 64, SkewRatio: 1,
}

// moveBoardWall runs the full height of the board at x=640, splitting it in two halves that
// cannot see each other. It is what makes the bystander genuinely blind to the move instead
// of merely forgotten by the room.
var moveBoardWall = mapentity.WallSegment{
	ID: "divider", P1: [2]float64{640, 0}, P2: [2]float64{640, 1920},
	WallType: mapentity.WallTypeWall, Material: mapentity.WallMaterialStone,
	Sense: mapentity.SenseSight, HP: 100, MaxHP: 100,
}

const (
	attackerPieceID  = "piece-attacker"
	bystanderPieceID = "piece-bystander"
	victimPieceID    = "piece-victim"
	// victimElevation is the target's virtual height, non-zero for the same reason
	// attackerElevation is: an escape must not flatten the token it displaces either.
	victimElevation = 1.5
	// attackerElevation is the mover's virtual height in metres, non-zero so that a
	// horizontal move that flattened it would be caught instead of looking like a no-op.
	attackerElevation = 2.5
)

// seedBoard puts the board directly into the fixture's fakeBoardStore, exactly as a match's
// saved match_boards row would already exist before the room comes up (spec §4.3, B14). It
// replaces the old syncBoard, which sent map_state_sync from the master — the server now
// loads the board itself, on the master's register, so seeding has to happen BEFORE connect.
//
// The attacker starts at (4,4) → (288,288), west of the wall. The bystander, when the fixture
// has one, sits at (20,4) → (1312,288), east of it: nothing west of x=640 is in their line of
// sight, which is the whole point of them.
func (f *combatFixture) seedBoard(t *testing.T) {
	t.Helper()
	f.seedBoardWith(t, moveBoardWall)
}

// seedBoardWith is seedBoard over other walls — the same pieces, a different line of sight.
// seedBoard's divider is what makes the bystander blind; a test that needs them to SEE passes
// none.
func (f *combatFixture) seedBoardWith(t *testing.T, walls ...mapentity.WallSegment) {
	t.Helper()
	pieces := []mapentity.Piece{{
		ID:          attackerPieceID,
		CharacterID: f.attackerID.String(),
		// The mover starts ELEVATED on purpose. Z is a virtual height in metres and
		// Move.Position[2] is a grid index; a horizontal step must not flatten the piece.
		Coord:   mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: 4, Row: 4}, Z: attackerElevation},
		Visible: true,
	}}
	if f.victimOnBoard {
		pieces = append(pieces, mapentity.Piece{
			ID:          victimPieceID,
			CharacterID: f.victimID.String(),
			Coord:       mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: 6, Row: 6}, Z: victimElevation},
			Visible:     true,
		})
	}
	if f.bystanderUUID != uuid.Nil {
		pieces = append(pieces, mapentity.Piece{
			ID:          bystanderPieceID,
			CharacterID: f.bystanderID.String(),
			Coord:       mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: 20, Row: 4}},
			Visible:     true,
		})
	}
	f.boards.seed(f.matchUUID, &matchboard.Board{
		MatchUUID: f.matchUUID,
		MapUUID:   uuid.New(),
		Grid:      moveBoardGrid,
		Pieces:    pieces,
		Walls:     walls,
	})
}

// enqueueDash sends a Dash from the fixture's attacker over the given connection.
//
// Dash is one of the only two categories the mapper accepts (the other is Shift), and neither
// rolls against a DC — which is precisely the branch that displaces the piece on opening.
func (f *combatFixture) enqueueDash(t *testing.T, conn *websocket.Conn, from, to [3]int) {
	t.Helper()
	sendWS(t, conn, "enqueue_action", map[string]any{
		"actorId": f.attackerID.String(),
		"move": map[string]any{
			"category": string(enum.Dash),
			"from":     from,
			"position": to,
		},
	})
}

// collectFrom starts a collector after clearing the read deadline readMessage left behind.
//
// A collector whose connection still carries that 2s deadline stops reading two seconds after
// the handshake. In a test that proves a NEGATIVE — "this player was never told" — that would
// turn "nobody was told" into "we stopped listening", and the test would pass for the wrong
// reason.
func collectFrom(conn *websocket.Conn) *collector {
	_ = conn.SetReadDeadline(time.Time{})
	return newCollector(conn)
}

// messageTypes lists what a collector gathered, for a failure message. The raw payloads are
// json.RawMessage, which %v prints as thousands of byte values — unreadable in a test log.
func messageTypes(msgs []game.Message) []game.MessageType {
	out := make([]game.MessageType, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Type)
	}
	return out
}

// indexOfMessage returns the arrival position of the first message of that type, or -1.
// The collector appends in arrival order, so comparing indices compares arrival order.
func indexOfMessage(msgs []game.Message, want game.MessageType) int {
	for i, m := range msgs {
		if m.Type == want {
			return i
		}
	}
	return -1
}

// Na ABERTURA, não no fechamento: o dano espera o fechamento porque pode ser editado; a
// posição não pode, porque as reactions seguintes dependem de onde a peça está — e a mesa não
// pode ver o turno abrir com a peça ainda no slot velho.
func TestE2E_OpeningAMoveActionMovesThePieceBeforeTurnOpened(t *testing.T) {
	f := newCombatFixture(t)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board — the fixture never started")
	}

	f.enqueueDash(t, player, [3]int{4, 4, 0}, [3]int{6, 4, 0})
	if !playerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the dash was never enqueued")
	}

	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})

	if !masterMsgs.await(game.MsgTypePieceMoved, 2*time.Second) {
		t.Fatal("no piece_moved: the resolved move was never applied to the board")
	}
	if !masterMsgs.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("no turn_opened: the action never opened, so this test measured nothing")
	}

	msgs := masterMsgs.snapshotMessages()
	moved := findMessage(t, msgs, game.MsgTypePieceMoved)

	var mp game.PieceMovedPayload
	if err := json.Unmarshal(moved.Payload, &mp); err != nil {
		t.Fatalf("unmarshal piece_moved: %v", err)
	}
	if mp.PieceID != attackerPieceID {
		t.Fatalf("piece_moved carried pieceId %q, want %q — the engine moved the wrong piece",
			mp.PieceID, attackerPieceID)
	}
	if mp.Slot.Col == nil || mp.Slot.Row == nil {
		t.Fatalf("piece_moved carried no square slot: %+v", mp.Slot)
	}
	if *mp.Slot.Col != 6 || *mp.Slot.Row != 4 {
		t.Fatalf("piece landed on (%d,%d), want (6,4)", *mp.Slot.Col, *mp.Slot.Row)
	}
	if mp.Slot.Kind != "square" {
		t.Fatalf("slot kind = %q, want the piece's own kind %q", mp.Slot.Kind, "square")
	}
	// A horizontal step must not drop an elevated piece to the ground. The front draws the
	// position that arrives without recomputing it, so writing Move.Position[2] into Z here
	// would visibly flatten the token on screen.
	if mp.Z != attackerElevation {
		t.Fatalf("piece_moved carried z=%v, want the elevation it already had (%v): a "+
			"sideways move must not change the piece's height", mp.Z, attackerElevation)
	}
	// The server is the author of this one: no browser predicted it.
	if moved.SenderID != uuid.Nil {
		t.Fatalf("piece_moved senderId = %s, want the zero UUID of a server message", moved.SenderID)
	}

	opened := findMessage(t, msgs, game.MsgTypeTurnOpened)

	// The assertion that actually bites. Both envelopes are stamped when they are BUILT, and
	// both are built by the SAME goroutine — the master connection's ReadPump, which runs
	// handleClientMessage's open_next_action arm from end to end. Comparing the stamps
	// therefore compares the order the server decided, independent of any lane.
	//
	// Before B2 (design spec §4.2), arrival order alone could NOT do this job: turn_opened
	// travelled through r.broadcast (a 256-slot buffered channel drained by Room.Run) while
	// piece_moved went straight into each client's queue, so a server that applied the move
	// late would still, most of the time, have its piece_moved overtake the broadcast on the
	// way out — this Timestamp check is what caught that regression when it was injected.
	// Since B2, turn_opened is ALSO on the direct per-client lane (dispatchPerPlayer), sent by
	// this same goroutine right after applyOpenedMove, so the arrival-order check just below
	// is now an equally reliable second witness — kept anyway, because it is lane-independent
	// and would still catch a regression that somehow kept the RIGHT arrival order while
	// building the two envelopes out of sequence.
	// Strict: !moved.Before(opened) also passes on a TIE, which is exactly what a same-instant
	// clock read (or a bug that stamps both at construction time) would produce — a tie proves
	// nothing about which one was actually built first. moved.Timestamp.Before(opened.Timestamp)
	// demands moved strictly precede opened.
	if !moved.Timestamp.Before(opened.Timestamp) {
		t.Fatalf("piece_moved was built at %s, NOT strictly before turn_opened at %s: the move "+
			"was applied after (or at the same instant as) the turn opened, so the table saw "+
			"the turn open with the piece still in the old slot", moved.Timestamp, opened.Timestamp)
	}

	// And the table's own experience: same client, same queue, piece_moved first.
	movedAt := indexOfMessage(msgs, game.MsgTypePieceMoved)
	openedAt := indexOfMessage(msgs, game.MsgTypeTurnOpened)
	if movedAt > openedAt {
		t.Fatalf("turn_opened (index %d) arrived before piece_moved (index %d); the table saw "+
			"the turn open with the piece still in the old slot", openedAt, movedAt)
	}
}

// O que de fato prova a projeção: quem não enxerga nem a origem nem o destino não é avisado.
//
// Sem esse teste, o anterior prova só que UMA mensagem foi emitida — não que o gate de fog
// decide quem a recebe.
func TestE2E_OpeningAMoveActionDoesNotLeakToWhoCannotSeeIt(t *testing.T) {
	f := newCombatFixture(t, withBystander)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	blind := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer blind.Close()   //nolint:errcheck
	readMessage(t, blind) // room_state

	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)
	blindMsgs := collectFrom(blind)

	if !blindMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the bystander never got a board — they are not really at the table")
	}

	// The premise of the whole test: the bystander sees their own piece and NOT the mover's.
	// If the wall ever stops splitting the board, this fails here instead of quietly turning
	// the assertion below into a tautology.
	var board game.MapFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, blindMsgs.snapshotMessages(), game.MsgTypeMapFullState).Payload, &board,
	); err != nil {
		t.Fatalf("unmarshal map_full_state: %v", err)
	}
	sees := map[string]bool{}
	for _, p := range board.Pieces {
		sees[p.PieceID] = true
	}
	if !sees[bystanderPieceID] {
		t.Fatal("the bystander cannot even see their own piece — their line of sight is empty, " +
			"so this test would prove nothing about the fog gate")
	}
	if sees[attackerPieceID] {
		t.Fatal("the bystander can see the mover's piece: the wall is not splitting the board " +
			"and there is nothing blind about this player")
	}

	f.enqueueDash(t, player, [3]int{4, 4, 0}, [3]int{6, 4, 0})
	if !playerMsgs.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the dash was never enqueued")
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})

	// The move really happened — otherwise "the bystander heard nothing" is trivially true.
	if !masterMsgs.await(game.MsgTypePieceMoved, 2*time.Second) {
		t.Fatal("no piece_moved reached the master: nothing moved, so the gate was never exercised")
	}
	// turn_opened is the barrier, not a sleep: the room dispatches piece_moved before it, on
	// the same goroutine, so anything the bystander was entitled to is already in their queue
	// by the time turn_opened lands.
	if !blindMsgs.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("the bystander received nothing at all — this connection is dead, not gated")
	}

	if n := blindMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("a player who sees neither end of the move was told about it %d time(s); "+
			"they received: %v", n, messageTypes(blindMsgs.snapshotMessages()))
	}
	// piece_removed is the other half of the pair: it is for whoever could see the ORIGIN and
	// no longer can. The bystander could see neither end, so they get that one no more than
	// the other.
	if n := blindMsgs.count(game.MsgTypePieceRemoved); n != 0 {
		t.Fatalf("the bystander was told the piece left a slot they never saw it in (%d time(s))", n)
	}
}

// ─── o caminho cliente→servidor do mesmo helper ─────────────────────────────
//
// Os dois testes acima rodam com origin == uuid.Nil e portanto NUNCA entram nas linhas que a
// extração mudou: o "pule o remetente" e o envelope NewClientMessage. Quem entra nelas é o
// piece_moved que um cliente manda — e `case MsgTypePieceMoved` não tem gate de mestre nem de
// fase, então esse caminho está vivo no meio do combate, não só no lobby.

// awaitAtLeast waits until at least n messages of that type have arrived.
//
// The move tests need counts, not presence: every client already holds one map_full_state from
// the board sync, so "the owner was refreshed" is the SECOND one, not the first.
func awaitAtLeast(c *collector, want game.MessageType, n int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if c.count(want) >= n {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// sendPieceMoved drags a piece from a client, the way a browser does when someone moves a
// token with the mouse.
func sendPieceMoved(t *testing.T, conn *websocket.Conn, pieceID, characterID string, col, row int) {
	t.Helper()
	sendWS(t, conn, string(game.MsgTypePieceMoved), map[string]any{
		"pieceId":     pieceID,
		"characterId": characterID,
		"slot":        map[string]any{"kind": "square", "col": col, "row": row},
	})
}

// O jogador arrasta a própria peça, no LOBBY: o mestre é avisado, o remetente não recebe eco
// (o browser dele já desenhou), e o envelope leva o UUID dele.
//
// B14 (spec §4.3, "Quem move o quê", T4) tornou `piece_moved` lobby-only, então este teste
// agora conecta com `inLobby`. A metade que este teste tinha sobre o SEGUNDO map_full_state
// (recompute de linha de visão do dono) foi removida, não adaptada: sem sessão viva não há
// `charToPlayer`, fog, nem recompute — relayPieceMove nem entra no ramo que os produzia, então
// a asserção não tinha mais o que provar. A cobertura "aplica e não ecoa" que sobra aqui é a
// mesma que TestLobbyPieceMoved_PlayerMovesOwnExistingPiece (lobby_board_e2e_test.go) já cobre
// pelo caminho novo — este teste ficou como o regressivo mais antigo do mesmo comportamento.
func TestE2E_APlayerDraggingTheirOwnPieceIsNotEchoedBackToThemselves(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board — the fixture never started")
	}

	sendPieceMoved(t, player, attackerPieceID, f.attackerID.String(), 6, 4)

	if !masterMsgs.await(game.MsgTypePieceMoved, 2*time.Second) {
		t.Fatal("the master was never told the player moved a piece")
	}
	moved := findMessage(t, masterMsgs.snapshotMessages(), game.MsgTypePieceMoved)
	if moved.SenderID != f.playerUUID {
		t.Fatalf("piece_moved senderId = %s, want the mover's own UUID %s — a relayed client "+
			"move is not a server message", moved.SenderID, f.playerUUID)
	}

	// The lobby has no fog and no session, so there is nothing to recompute — the ordering
	// barrier the old (mid-match) version of this test used instead is the master's own
	// piece_moved above, already awaited.
	if n := playerMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("the mover was echoed their own move back %d time(s); they received: %v",
			n, messageTypes(playerMsgs.snapshotMessages()))
	}
}

// Os campos de cena do match_full_state eram a única parte do payload sem teste — e vinham com
// um SEGUNDO conjunto de nomes (sceneId/sceneCategory/sceneBriefDescription) para os mesmos
// três valores que scene_changed já publicava como sceneId/category/briefInitialDescription.
// Agora é a mesma struct, e este teste é o que prova que as duas mensagens contam a mesma
// história — campo a campo, não só "tem alguma cena".
func TestMatchFullStateCarriesTheSceneInTheSameShapeAsSceneChanged(t *testing.T) {
	f := newCombatFixture(t)

	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master.Close()   //nolint:errcheck
	readMessage(t, master) // room_state
	masterMsgs := collectFrom(master)

	// A scene that is NOT the session's default (Roleplay with an empty brief): asserting
	// against the default would pass just as well on a payload that carried nothing at all.
	sendWS(t, master, string(game.MsgTypeChangeScene), map[string]any{
		"category":                string(enum.Battle),
		"briefInitialDescription": "Arena",
	})
	if !masterMsgs.await(game.MsgTypeSceneChanged, 2*time.Second) {
		t.Fatal("the scene never changed — there is no non-default scene to assert on")
	}
	var changed game.SceneChangedPayload
	if err := json.Unmarshal(
		findMessage(t, masterMsgs.snapshotMessages(), game.MsgTypeSceneChanged).Payload, &changed,
	); err != nil {
		t.Fatalf("unmarshal scene_changed: %v", err)
	}

	// A player connecting now is exactly the case the message exists for: they were not at the
	// table when the scene changed and no scene_changed will ever be replayed for them.
	late := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer late.Close()   //nolint:errcheck
	readMessage(t, late) // room_state
	lateMsgs := collectFrom(late)
	if !lateMsgs.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the late player never received match_full_state")
	}

	var got game.MatchFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, lateMsgs.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &got,
	); err != nil {
		t.Fatalf("unmarshal match_full_state: %v", err)
	}
	if got.Scene == nil {
		t.Fatal("the late player learned nothing about the scene they just walked into")
	}
	if got.Scene.SceneID != changed.SceneID {
		t.Fatalf("match_full_state names scene %s, scene_changed announced %s",
			got.Scene.SceneID, changed.SceneID)
	}
	if got.Scene.Category != changed.Category {
		t.Fatalf("category = %q, scene_changed said %q", got.Scene.Category, changed.Category)
	}
	if got.Scene.BriefInitialDescription != changed.BriefInitialDescription {
		t.Fatalf("briefInitialDescription = %q, scene_changed said %q",
			got.Scene.BriefInitialDescription, changed.BriefInitialDescription)
	}
	// The literal values too: matching scene_changed would be satisfied by two payloads that
	// are both wrong in the same way.
	if got.Scene.Category != string(enum.Battle) || got.Scene.BriefInitialDescription != "Arena" {
		t.Fatalf("the scene that reached the late player is %+v, want Battle/\"Arena\"", *got.Scene)
	}
	// roundMode travels in the same snapshot and had no assertion of its own here: changing
	// the scene opens a fresh round, which is Free.
	if got.RoundMode != string(enum.Free) {
		t.Fatalf("roundMode = %q, want the new round's regime %q", got.RoundMode, string(enum.Free))
	}
}

// change_scene used to cast the wire string straight into enum.SceneCategory and store it as
// it came — "Battle" would silently produce a scene whose category matched neither "battle"
// nor "roleplay". These three tests are the validation's proof: a valid category still works,
// an unknown one is refused, and it is refused for the RIGHT reason — invalid_action from
// SceneCategoryFrom, not some other check that happened to fire first.

// A recognized category (lowercase, matching the enum) still changes the scene.
func TestE2E_ChangeSceneAcceptsAKnownCategory(t *testing.T) {
	f := newCombatFixture(t)
	// Master only — these three tests never touch a player connection. f.connect(t) also
	// registers a player, and that registration (Room.Run() building the player's own
	// match_full_state) can still be in flight on the room's single goroutine when this
	// master message lands: change_scene's handler releases r.mu before calling the use
	// case that mutates the session, so a concurrent register-time read of session state
	// races the write under -race. Connecting only the master sidesteps the window instead
	// of relying on timing — the same shape TestMatchFullStateCarriesTheSceneInTheSameShapeAsSceneChanged
	// already uses.
	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master.Close()   //nolint:errcheck
	readMessage(t, master) // room_state
	masterMsgs := collectFrom(master)

	sendWS(t, master, string(game.MsgTypeChangeScene), map[string]any{
		"category":                string(enum.Roleplay),
		"briefInitialDescription": "Taverna",
	})
	if !masterMsgs.await(game.MsgTypeSceneChanged, 2*time.Second) {
		t.Fatal("a valid category did not produce scene_changed")
	}
	var changed game.SceneChangedPayload
	if err := json.Unmarshal(
		findMessage(t, masterMsgs.snapshotMessages(), game.MsgTypeSceneChanged).Payload, &changed,
	); err != nil {
		t.Fatalf("unmarshal scene_changed: %v", err)
	}
	if changed.Category != string(enum.Roleplay) {
		t.Fatalf("category = %q, want %q", changed.Category, string(enum.Roleplay))
	}
}

// An unrecognized category ("Battle", capitalized, is the exact mistake that shipped in this
// contract's own earlier examples) is refused instead of silently becoming a scene stuck with
// a category matching neither valid value.
func TestE2E_ChangeSceneRejectsAnUnknownCategory(t *testing.T) {
	f := newCombatFixture(t)
	// Master only — see TestE2E_ChangeSceneAcceptsAKnownCategory's comment: a player
	// connection here is unused and its in-flight registration can race change_scene's
	// session mutation under -race.
	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master.Close()   //nolint:errcheck
	readMessage(t, master) // room_state
	// ONE reader on this connection: awaitErrorCode does its own conn.ReadMessage() loop, and
	// gorilla/websocket allows only one concurrent reader per connection. Pairing it with a
	// collector here (as the sibling "known category" test does) raced two goroutines reading
	// the same conn — go test -race catches it. Everything below reads through the collector
	// instead, the same pattern the neighboring tests that only use awaitErrorCode follow (no
	// collector attached to the connection they read raw).
	masterMsgs := collectFrom(master)

	sendWS(t, master, string(game.MsgTypeChangeScene), map[string]any{
		"category":                "Battle",
		"briefInitialDescription": "Arena",
	})

	if !masterMsgs.await(game.MsgTypeError, 2*time.Second) {
		t.Fatal("no error arrived for the unknown category")
	}
	var errPayload game.ErrorPayload
	if err := json.Unmarshal(
		findMessage(t, masterMsgs.snapshotMessages(), game.MsgTypeError).Payload, &errPayload,
	); err != nil {
		t.Fatalf("unmarshal error payload: %v", err)
	}
	if errPayload.Code != "invalid_action" {
		t.Fatalf("error code = %q, want invalid_action", errPayload.Code)
	}
	// The refusal must be for the category, not a side effect: no scene_changed went out for
	// the bad payload, and the session's active scene must still be whatever it was seeded
	// with — never one carrying "Battle" as its category.
	if masterMsgs.count(game.MsgTypeSceneChanged) != 0 {
		t.Fatal("scene_changed fired despite the unknown category — the scene changed anyway")
	}
	if scene := f.session.GetActiveScene(); scene != nil && string(scene.GetCategory()) == "Battle" {
		t.Fatalf("the session's active scene carries the rejected category %q", scene.GetCategory())
	}
}

// The refusal above has to be for the RIGHT reason. A category-only mistake on an otherwise
// well-formed payload, sent by the master on a live session, must not be masked by forbidden,
// invalid_payload or match_not_started firing first — this pins the error MESSAGE, not just
// the code, to SceneCategoryFrom's own wording.
func TestE2E_ChangeSceneRejectsAnUnknownCategoryForTheRightReason(t *testing.T) {
	f := newCombatFixture(t)
	// Master only — see TestE2E_ChangeSceneAcceptsAKnownCategory's comment: a player
	// connection here is unused and its in-flight registration can race change_scene's
	// session mutation under -race.
	master := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master.Close()   //nolint:errcheck
	readMessage(t, master) // room_state

	sendWS(t, master, string(game.MsgTypeChangeScene), map[string]any{
		"category":                "Battle",
		"briefInitialDescription": "Arena",
	})

	deadline := time.Now().Add(2 * time.Second)
	var got game.ErrorPayload
	found := false
	for time.Now().Before(deadline) {
		_ = master.SetReadDeadline(deadline)
		_, data, err := master.ReadMessage()
		if err != nil {
			break
		}
		var msg game.Message
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.Type != game.MsgTypeError {
			continue
		}
		if err := json.Unmarshal(msg.Payload, &got); err != nil {
			t.Fatalf("unmarshal error payload: %v", err)
		}
		found = true
		break
	}
	if !found {
		t.Fatal("no error arrived for the unknown category")
	}
	if got.Code != "invalid_action" {
		t.Fatalf("error code = %q, want invalid_action (got forbidden/invalid_payload/"+
			"match_not_started would mean the wrong check fired first)", got.Code)
	}
	if got.Message != "Valor inválido para categoria de cena." {
		t.Fatalf("error message = %q, want the Portuguese sentence for an unknown category", got.Message)
	}
}

// ─── o movimento de uma reação de escape ────────────────────────────────────
//
// Os helpers abaixo montam um escape pelo caminho real do fio. As regras de quando e para onde
// a peça de um escape anda (B13: nenhum escape desloca na abertura; no fechamento, passou →
// destino, falhou → onde o mestre escolheu, ou fica) e os testes delas moram em
// escape_e2e_test.go.

// openAttackOn has the attacker hit the victim and the master open that turn, and returns the
// open action's ID — what a reaction's reactToId must point at.
//
// The wire has no field carrying the action's own ID (it is a different UUID from the turn's
// on purpose), so it is read straight off the fixture's own session — the same move
// combatFixture.victimHP and areaFixture.awaitTurnOpened make, safe in this quiet window with
// nothing else in flight.
func (f *combatFixture) openAttackOn(t *testing.T, player *websocket.Conn, master *websocket.Conn, masterMsgs *collector) uuid.UUID {
	t.Helper()
	f.enqueueAttack(t, player)
	if !masterMsgs.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("the attack never reached the queue")
	}
	resolved := masterMsgs.count(game.MsgTypeResolutionUpdate)
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !masterMsgs.await(game.MsgTypeTurnOpened, 3*time.Second) {
		t.Fatal("the attack never opened: there is no turn for a reaction to attach to")
	}
	// A resolução da abertura também é esperada: chegando depois, ela seria lida por
	// attachEscape como a "nova" — e a reação pendente do alvo nela é a padrão sentada na
	// abertura, que o escape substitui (o id some e a edição seguinte falha).
	if !awaitCount(masterMsgs, game.MsgTypeResolutionUpdate, resolved+1, 3*time.Second) {
		t.Fatal("the open's resolution_updated never arrived")
	}
	turn := f.session.GetActiveRound().CurrentTurn()
	if turn == nil {
		t.Fatal("no current turn on the session right after turn_opened")
	}
	act := turn.GetAction()
	return act.GetID()
}

// attachEscape answers the open attack with an escape of the given KIND: the movement that
// kind demands, plus the Dodge — an escape forces the dodge BY displacing, so both are
// required at the boundary — plus whatever extra skill entries the kind needs.
//
// It returns the reaction's own ID, read off the master's resolution_updated, which is where
// an attached-but-not-yet-opened reaction's ID lives on the wire. That is the only way a real
// client learns it, and open_reaction needs it back.
func (f *combatFixture) attachEscape(
	t *testing.T, conn *websocket.Conn, masterMsgs *collector, reactToID uuid.UUID,
	kind string, category enum.MoveCategory, skills []game.ActionSkillPayload, from, to [3]int,
) uuid.UUID {
	t.Helper()
	before := masterMsgs.count(game.MsgTypeResolutionUpdate)
	sendWS(t, conn, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID:      f.victimID,
		ReactToID:    reactToID,
		ReactionKind: kind,
		Skills:       skills,
		Dodge:        &game.DodgePayload{},
		Move: &game.MovePayload{
			Category: string(category),
			From:     from,
			Position: to,
		},
	})
	if !awaitCount(masterMsgs, game.MsgTypeResolutionUpdate, before+1, 2*time.Second) {
		t.Fatalf("attach_reaction: the master never got a fresh resolution_updated; it received: %v",
			messageTypes(masterMsgs.snapshotMessages()))
	}
	msgs := masterMsgs.snapshotMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type != game.MsgTypeResolutionUpdate {
			continue
		}
		var resolved game.ResolutionUpdatedPayload
		if err := json.Unmarshal(msgs[i].Payload, &resolved); err != nil {
			t.Fatalf("unmarshal resolution_updated: %v", err)
		}
		for _, pr := range resolved.PendingReactions {
			if pr.ActorID == f.victimID {
				return pr.ReactionID
			}
		}
		break
	}
	t.Fatal("no pending reaction for the victim in the master's resolution_updated")
	return uuid.Nil
}

// attachClosedEscape is the closed escape: a Shift, whose Brake is read passively rather than
// rolled. The Evasion entry is what the closed variants require on top of the Dodge. Like
// every escape it moves nothing when it opens — it can fail, and the close decides (B13).
func (f *combatFixture) attachClosedEscape(
	t *testing.T, conn *websocket.Conn, masterMsgs *collector, reactToID uuid.UUID, from, to [3]int,
) uuid.UUID {
	t.Helper()
	return f.attachEscape(t, conn, masterMsgs, reactToID, "closedEscape", enum.Shift,
		[]game.ActionSkillPayload{{SkillName: enum.Evasion.String()}}, from, to)
}

// attachDashEscape is the standard escape: a Dash, which rolls Accelerate. Nothing moves when
// it opens — the close decides.
func (f *combatFixture) attachDashEscape(
	t *testing.T, conn *websocket.Conn, masterMsgs *collector, reactToID uuid.UUID, from, to [3]int,
) uuid.UUID {
	t.Helper()
	return f.attachEscape(t, conn, masterMsgs, reactToID, "escape", enum.Dash, nil, from, to)
}

// ─── a esquiva livre não desloca, mesmo carregando um Move ─────────────────
//
// PROBE POSITIVE (found by review, before this file's fix): a reaction sent as
// `reactionKind: "dodge"` with a Dash `Move` attached was accepted by buildAction — nothing
// there checked WHICH kinds are allowed to displace, only whether a kind that requires a
// component has it — and on open_reaction the piece walked 3 squares although the dodge
// (ReactDodge.Bars() == nil) is free. Same for closedDodge and nothing. This is the exact
// scenario the probe used, kept here as a permanent regression test.
func TestE2E_AttachingAFreeDodgeWithAMoveIsRefusedAndNeverDisplaces(t *testing.T) {
	f := newCombatFixture(t, withVictimPiece)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board")
	}
	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board")
	}

	actionID := f.openAttackOn(t, player, master, masterMsgs)

	// The exact shape the probe sent: a free dodge carrying a Move, over the real WS boundary
	// attach_reaction goes through (the mapper), not a hand-built domain Action.
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID:      f.victimID,
		ReactToID:    actionID,
		ReactionKind: "dodge",
		Dodge:        &game.DodgePayload{RollCheck: &game.RollCheckPayload{SkillName: enum.Reflex.String()}},
		Move: &game.MovePayload{
			Category: string(enum.Dash),
			From:     [3]int{6, 6, 0},
			Position: [3]int{8, 6, 0},
		},
	})

	if !playerMsgs.await(game.MsgTypeError, 2*time.Second) {
		t.Fatalf("attach_reaction with a dodge carrying a Move was never refused; the player "+
			"received: %v", messageTypes(playerMsgs.snapshotMessages()))
	}
	errMsg := findMessage(t, playerMsgs.snapshotMessages(), game.MsgTypeError)
	var errPayload game.ErrorPayload
	if err := json.Unmarshal(errMsg.Payload, &errPayload); err != nil {
		t.Fatalf("unmarshal error payload: %v", err)
	}
	if errPayload.Code != "invalid_action" {
		t.Fatalf("error code = %q, want invalid_action (forbidden/invalid_payload/game_error "+
			"would mean the wrong check fired first)", errPayload.Code)
	}
	if !strings.Contains(errPayload.Message, "Essa reação não leva movimento.") {
		t.Fatalf("refused for the wrong reason: %q", errPayload.Message)
	}

	// The reaction was never attached — there is nothing to open_reaction and nothing that
	// should ever have moved the piece.
	if n := masterMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("the piece moved %d time(s) although the dodge carrying a Move was refused", n)
	}
	if n := masterMsgs.count(game.MsgTypeResolutionUpdate); n != 1 {
		// Exactly one: the attack's own open. A resolution_updated for the refused attach would
		// mean it was attached after all.
		t.Fatalf("resolution_updated fired %d time(s); a refused attach must not re-resolve the turn", n)
	}
}

// ─── o gate de open_reaction como segunda linha de defesa ──────────────────
//
// O mapper agora recusa um Move numa reação que não desloca — mas o gate em open_reaction
// (checar ReactionKind.Displaces() além de Move != nil) é a rede de segurança para QUALQUER
// outro jeito de uma reação carregando Move chegar ao turno aberto: um bug futuro no mapper,
// uma outra fronteira que constrói o domínio direto. Para provar que esse gate é real e não
// decorativo, este teste ataca a sessão diretamente — passando por trás do mapper de propósito
// — com uma reação `dodge` carregando um Move, exatamente como um mapper com a regressão do
// achado 1 reintroduzida deixaria passar. Reverter o gate em open_reaction para `Move != nil`
// (achado 1, primeira metade) faz este teste falhar.
func TestE2E_OpenReactionGateStopsAMoveOnANonDisplacingReactionEvenIfAttachedDirectly(t *testing.T) {
	f := newCombatFixture(t, withVictimPiece)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never got the board")
	}
	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never got the board")
	}

	actionID := f.openAttackOn(t, player, master, masterMsgs)

	// Built straight against the domain, bypassing buildAction entirely — the only way to put
	// a Move on a non-displacing reaction now that the mapper refuses it at the door.
	reaction := action.NewAction(
		f.victimID, nil, actionID,
		nil, action.ActionSpeed{RollCheck: action.RollCheck{SkillName: enum.Legerity.String()}},
		nil,
		&action.Move{
			Category: enum.Dash,
			From:     &[3]int{6, 6, 0},
			Position: [3]int{8, 6, 0},
			Speed:    &action.RollCheck{SkillName: enum.Accelerate.String()},
		},
		nil, nil, &action.Dodge{}, nil, nil,
	)
	reaction.ReactionKind = action.ReactDodge
	reactionID := reaction.GetID()

	// Nothing else touches the session between openAttackOn's last round-trip and here, the
	// same quiet-window guarantee openAttackOn's own doc comment relies on.
	if _, err := f.session.AttachReaction(f.playerUUID, reaction); err != nil {
		t.Fatalf("AttachReaction: %v (a free dodge must attach cleanly at the domain layer — "+
			"the mapper is the ONLY thing that is supposed to refuse this shape)", err)
	}

	sendWS(t, master, string(game.MsgTypeOpenReaction), game.OpenReactionPayload{ReactionID: reactionID})

	if !masterMsgs.await(game.MsgTypeReactionOpened, 2*time.Second) {
		t.Fatal("the reaction never opened")
	}
	if n := masterMsgs.count(game.MsgTypePieceMoved); n != 0 {
		t.Fatalf("a free dodge displaced the piece %d time(s) on open_reaction — ReactionKind."+
			"Displaces() was not consulted", n)
	}
}

// ─── B14: o servidor carrega o tabuleiro (spec §4.3, "Quem carrega") ───────

// The core guarantee this task exists for: with no map_state_sync sent at all, both the
// master and the player receive the board the room loaded on its own — from the fixture's
// fakeBoardStore, standing in for match_boards — the moment the master registers.
func TestE2E_TheRoomLoadsTheBoardWhenTheMasterConnects(t *testing.T) {
	f := newCombatFixture(t)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never received a board — the room should have loaded it on its own")
	}
	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never received a board")
	}

	var masterFull game.MapFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, masterMsgs.snapshotMessages(), game.MsgTypeMapFullState).Payload, &masterFull,
	); err != nil {
		t.Fatalf("unmarshal map_full_state: %v", err)
	}
	masterSeesAttacker := false
	for _, p := range masterFull.Pieces {
		if p.CharacterID == f.attackerID.String() {
			masterSeesAttacker = true
		}
	}
	if !masterSeesAttacker {
		t.Fatalf("the master's board does not carry the seeded attacker piece: %+v", masterFull.Pieces)
	}

	// The player is fogged — the piece is theirs, so their line of sight should already be
	// centred on it, proving the loaded board reached the session's fog machinery too, not
	// just r.pieces.
	var playerFull game.MapFullStatePayload
	if err := json.Unmarshal(
		findMessage(t, playerMsgs.snapshotMessages(), game.MsgTypeMapFullState).Payload, &playerFull,
	); err != nil {
		t.Fatalf("unmarshal map_full_state: %v", err)
	}
	if len(playerFull.VisiblePolygons) == 0 {
		t.Fatal("the player's board carries no visible_polygons — the loaded board never reached the fog")
	}
}

// map_state_sync is obsolete since B14: it writes nothing at all. The master's own answer
// still reflects the SEEDED board (never the payload's own empty pieces:[]), and the player —
// who never sent it and is not the recipient — gets nothing new.
func TestE2E_MapStateSyncNoLongerWritesTheBoard(t *testing.T) {
	f := newCombatFixture(t)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)

	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never received the initial board")
	}
	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never received the initial board")
	}
	playerBoardsBefore := playerMsgs.count(game.MsgTypeMapFullState)

	empty := []game.PieceMovedPayload{}
	sendWS(t, master, "map_state_sync", game.MapStateSyncPayload{Pieces: &empty})

	if !awaitCount(masterMsgs, game.MsgTypeMapFullState, 2, 2*time.Second) {
		t.Fatal("the master never got an answer to map_state_sync")
	}
	msgs := masterMsgs.snapshotMessages()
	var last *game.Message
	for i := range msgs {
		if msgs[i].Type == game.MsgTypeMapFullState {
			last = &msgs[i]
		}
	}
	var full game.MapFullStatePayload
	if err := json.Unmarshal(last.Payload, &full); err != nil {
		t.Fatalf("unmarshal map_full_state: %v", err)
	}
	stillHasAttacker := false
	for _, p := range full.Pieces {
		if p.CharacterID == f.attackerID.String() {
			stillHasAttacker = true
		}
	}
	if !stillHasAttacker {
		t.Fatalf("map_state_sync's pieces:[] emptied the master's own answer — it must write "+
			"nothing at all (spec §4.3, B14): %+v", full.Pieces)
	}

	// The ordering barrier: an unknown message type is answered synchronously from the same
	// read loop map_state_sync just ran on, so by the time it comes back map_state_sync's own
	// arm — which never broadcasts to anyone else in the first place — has long finished.
	sendWS(t, master, "barrier", map[string]any{})
	if !masterMsgs.await(game.MsgTypeError, 2*time.Second) {
		t.Fatal("the barrier never came back")
	}
	if n := playerMsgs.count(game.MsgTypeMapFullState); n != playerBoardsBefore {
		t.Fatalf("the player received %d new map_full_state after the master's map_state_sync; "+
			"the answer must go only to the sender", n-playerBoardsBefore)
	}
}

// While still a lobby, the room reloads the board on EVERY master connect (spec §4.3, "Quem
// carrega") — not just at birth. The player stays online throughout so the Room itself never
// closes; only the master's own connection cycles, which is the register this reloads on.
func TestE2E_TheLobbyReloadsTheBoardOnMasterReconnect(t *testing.T) {
	f := newCombatFixture(t, inLobby)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)
	playerMsgs := collectFrom(player)
	if !masterMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the master never received the initial board")
	}
	if !playerMsgs.await(game.MsgTypeMapFullState, 2*time.Second) {
		t.Fatal("the player never received the initial board")
	}
	playerBoardsBefore := playerMsgs.count(game.MsgTypeMapFullState)

	// The store's content changes between the master's two connections — standing in for an
	// edit that landed while the master was away (another session, or REST). The wall gets a
	// NEW id rather than reusing moveBoardWall's "divider" from the initial seedBoard, so
	// finding it below actually proves the walls were reloaded — not just that a wall with
	// the same id happened to still be there.
	const reloadedPieceID = "piece-reloaded"
	const reloadedWallID = "wall-reloaded"
	reloadedWall := moveBoardWall
	reloadedWall.ID = reloadedWallID
	f.boards.seed(f.matchUUID, &matchboard.Board{
		MatchUUID: f.matchUUID,
		MapUUID:   uuid.New(),
		Grid:      moveBoardGrid,
		Pieces: []mapentity.Piece{{
			ID: reloadedPieceID, CharacterID: f.attackerID.String(),
			Coord:   mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: 10, Row: 10}},
			Visible: true,
		}},
		Walls: []mapentity.WallSegment{reloadedWall},
	})

	if err := master.Close(); err != nil {
		t.Fatalf("close master: %v", err)
	}
	master2 := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer master2.Close() //nolint:errcheck

	full := awaitMapFullState(t, master2, 3*time.Second)
	if full == nil {
		t.Fatal("the reconnected master never received a map_full_state")
	}
	hasReloadedPiece := false
	for _, p := range full.Pieces {
		if p.PieceID == reloadedPieceID {
			hasReloadedPiece = true
		}
	}
	if !hasReloadedPiece {
		t.Fatalf("the reconnected master's board does not carry the reloaded piece %q: %+v",
			reloadedPieceID, full.Pieces)
	}
	if n := len(full.Pieces); n != 1 {
		t.Fatalf("the reconnected master's board has %d piece(s), want exactly the reloaded one: %+v",
			n, full.Pieces)
	}
	hasReloadedWall := false
	for _, w := range full.Walls {
		if w.ID == reloadedWallID {
			hasReloadedWall = true
		}
	}
	if !hasReloadedWall {
		t.Fatalf("the reconnected master's board does not carry the reloaded wall %q: %+v",
			reloadedWallID, full.Walls)
	}

	// The player never disconnected — they were already at the table when the master's
	// reconnect reloaded the board. The old map_state_sync arm re-pushed to everyone after a
	// seed; this reload must do the same, or an already-connected player is stuck on the
	// board from before the reload until they themselves reconnect.
	if !awaitCount(playerMsgs, game.MsgTypeMapFullState, playerBoardsBefore+1, 2*time.Second) {
		t.Fatalf("the already-connected player never received a refreshed map_full_state "+
			"after the master's reconnect reloaded the board; they received: %v",
			messageTypes(playerMsgs.snapshotMessages()))
	}
	msgs := playerMsgs.snapshotMessages()
	var lastPlayerFull *game.Message
	for i := range msgs {
		if msgs[i].Type == game.MsgTypeMapFullState {
			lastPlayerFull = &msgs[i]
		}
	}
	var playerFull game.MapFullStatePayload
	if err := json.Unmarshal(lastPlayerFull.Payload, &playerFull); err != nil {
		t.Fatalf("unmarshal map_full_state: %v", err)
	}
	playerHasReloadedPiece := false
	for _, p := range playerFull.Pieces {
		if p.PieceID == reloadedPieceID {
			playerHasReloadedPiece = true
		}
	}
	if !playerHasReloadedPiece {
		t.Fatalf("the already-connected player's refreshed board does not carry the reloaded "+
			"piece %q: %+v", reloadedPieceID, playerFull.Pieces)
	}
	// Walls are not asserted on the player's own payload here: the master's check above is
	// what proves the walls were reloaded (a player's are the same walls, masked).
}

// The last defense (spec §4.3, "Última defesa"): interacting with, or revealing, a wall the
// server does not know answers unknown_wall to the master instead of the silence a missing
// wall used to get.
func TestE2E_RevealingAnUnknownWallAnswersAnError(t *testing.T) {
	f := newCombatFixture(t)
	f.seedBoard(t)

	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	masterMsgs := collectFrom(master)

	unknownWall := uuid.New()

	sendWS(t, master, "enqueue_master_action", map[string]any{
		"targetIds": []string{unknownWall.String()},
		"interact":  map[string]any{"kind": "reveal"},
	})
	if !masterMsgs.await(game.MsgTypeError, 2*time.Second) {
		t.Fatal("revealing an unknown wall was not refused")
	}

	sendWS(t, master, "enqueue_master_action", map[string]any{
		"targetIds": []string{unknownWall.String()},
		"interact":  map[string]any{"kind": "open"},
	})
	if !awaitCount(masterMsgs, game.MsgTypeError, 2, 2*time.Second) {
		t.Fatal("interacting with an unknown wall was not refused")
	}

	codes := errorCodes(t, masterMsgs)
	if len(codes) != 2 || codes[0] != "unknown_wall" || codes[1] != "unknown_wall" {
		t.Fatalf("error codes = %v, want [unknown_wall unknown_wall]", codes)
	}
}
