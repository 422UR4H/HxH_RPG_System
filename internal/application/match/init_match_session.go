package match

import (
	"bytes"
	"context"
	"errors"
	"log"
	"slices"
	"time"

	charactersheet "github.com/422UR4H/HxH_RPG_System/internal/application/character_sheet"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	matchEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type IInitMatchSession interface {
	Init(ctx context.Context, matchUUID uuid.UUID) (*matchsession.MatchSession, error)
}

// IBoardReader reads the match board a session is born on top of (spec §4.3, B11): Init
// scans its pieces for an NPC that has not been rostered yet. Satisfied by
// matchboarduc.LoadMatchBoardUC. nil in NewInitMatchSessionUC restores today's behaviour
// untouched — every test written before B11 leaves it unset.
type IBoardReader interface {
	// Load returns the match's board, or (nil, nil) when the match has no map attached.
	Load(ctx context.Context, matchUUID uuid.UUID) (*matchboard.Board, error)
}

// INPCEnroller enrolls a map piece's character onto the match roster as an NPC — the same
// AddMatchNPCUC.Add the REST POST /npcs and the WS add_npc verb already call. Narrowed
// locally, rather than reusing IAddMatchNPC, because Init only ever calls Add.
type INPCEnroller interface {
	Add(ctx context.Context, input *AddMatchNPCInput) (*matchEntity.Participant, error)
}

// ISkillTestLoader lê os lotes de testes de perícia ainda abertos da partida (pgskilltest).
type ISkillTestLoader interface {
	LoadOpen(ctx context.Context, matchUUID uuid.UUID) ([]skilltest.Batch, error)
}

type IPerceptionRulesReader interface {
	LoadPerceptionRules(context.Context, uuid.UUID) (skilltest.PerceptionRules, error)
}

type IVitalViewersReader interface {
	LoadVitalViewers(context.Context, uuid.UUID) (matchsession.VitalViewers, error)
}

func (uc *InitMatchSessionUC) WithVitalViewers(r IVitalViewersReader) *InitMatchSessionUC {
	uc.vitalViewers = r
	return uc
}

type InitMatchSessionUC struct {
	perception   IPerceptionRulesReader
	vitalViewers IVitalViewersReader
	matchRepo    IRepository
	sheetLoader  ICharSheetLoader
	roundRepo    IRoundRepository
	board        IBoardReader
	npcs         INPCEnroller
	clocks       IClockRepository
	effects      IStatusEffectReader
	skillTests   ISkillTestLoader
	ticks        IStatusTickRepository
}

// NewInitMatchSessionUC wires the session loader. board and npcs are optional — nil for
// either (or both) keeps the pre-B11 behaviour: no board is read and no piece is enrolled.
// clocks é opcional: nil deixa o relógio provisório da sessão (testes e fiação antiga).
func NewInitMatchSessionUC(
	matchRepo IRepository, sheetLoader ICharSheetLoader, roundRepo IRoundRepository,
	board IBoardReader, npcs INPCEnroller, clocks IClockRepository,
) *InitMatchSessionUC {
	return &InitMatchSessionUC{
		matchRepo: matchRepo, sheetLoader: sheetLoader, roundRepo: roundRepo, board: board, npcs: npcs,
		clocks: clocks,
	}
}

// WithStatusEffects liga a leitura dos efeitos de status (nil: a sessão nasce sem nenhum).
// Devolve o próprio UC para encadear; o construtor tem muitos chamadores e não muda.
func (uc *InitMatchSessionUC) WithStatusEffects(r IStatusEffectReader) *InitMatchSessionUC {
	uc.effects = r
	return uc
}

// WithPerceptionRules recupera as escolhas por partida inclusive na retomada.
func (uc *InitMatchSessionUC) WithPerceptionRules(reader IPerceptionRulesReader) *InitMatchSessionUC {
	uc.perception = reader
	return uc
}

// WithSkillTests liga a leitura dos lotes de testes abertos (nil: a sessão nasce sem nenhum).
// Devolve o próprio UC para encadear, como WithStatusEffects.
func (uc *InitMatchSessionUC) WithSkillTests(r ISkillTestLoader) *InitMatchSessionUC {
	uc.skillTests = r
	return uc
}

// WithStatusTicks liga a leitura do livro de cobranças dos status (nil: o livro nasce vazio e
// um salto do relógio para trás não acha o que devolver). Devolve o próprio UC para encadear.
func (uc *InitMatchSessionUC) WithStatusTicks(r IStatusTickRepository) *InitMatchSessionUC {
	uc.ticks = r
	return uc
}

// adoptCharges põe no livro em memória da sessão as cobranças não devolvidas depois do limite do
// relógio (as que um salto para trás ainda pode devolver). Uma falha de leitura só loga, como os
// lotes: a partida segue, e o livro volta na próxima vez que a sessão nascer.
func (uc *InitMatchSessionUC) adoptCharges(ctx context.Context, matchUUID uuid.UUID, session *matchsession.MatchSession) {
	if uc.ticks == nil || session.Clock() == nil {
		return
	}
	limit, _ := session.Clock().Limit()
	cs, err := uc.ticks.ListAfter(ctx, matchUUID, limit)
	if err != nil {
		log.Printf("init match session %s: livro de cobranças dos status NÃO carregado (a partida segue sem ele): %v", matchUUID, err)
		return
	}
	session.LoadCharges(cs)
}

func (uc *InitMatchSessionUC) Init(ctx context.Context, matchUUID uuid.UUID) (*matchsession.MatchSession, error) {
	participants, err := uc.matchRepo.ListParticipantsByMatchUUID(ctx, matchUUID)
	if err != nil {
		return nil, err
	}

	if uc.board != nil && uc.npcs != nil {
		// A board error (reading the master, loading the board) is logged and swallowed: the
		// match's own session must be born regardless — B11 is a convenience enrollment, not
		// a precondition of the match existing (spec §4.3, "B11").
		if enrolled := uc.enrollBoardNPCs(ctx, matchUUID, participants); enrolled != nil {
			participants = enrolled
		}
	}

	charSheets := make(map[uuid.UUID]*csSheet.CharacterSheet, len(participants))
	for _, p := range participants {
		// No PlayerUUID guard: an NPC has PlayerUUID nil and MasterUUID set, and the
		// master plays it. The sheet loader is keyed by sheet UUID either way.
		//
		// ⚠️ The loader's second return is wasCorrected — whether hydrating the sheet had to
		// repair it — NOT whether it was found. This used to read `if found { ... }`, which
		// silently dropped every intact sheet and kept only the repaired ones, leaving the
		// session with an empty charSheets map. Nothing read that map until the character
		// collision arrived, which is why it went unnoticed. A missing sheet comes back as
		// an error, not as a false.
		sheet, _, err := uc.sheetLoader.GetCharacterSheetByUUID(ctx, p.Sheet.UUID.String())
		if err != nil {
			if errors.Is(err, charactersheet.ErrCharacterSheetNotFound) {
				// One roster entry without a sheet must not take the whole match down.
				log.Printf("init match session %s: no sheet for participant %s, skipping", matchUUID, p.Sheet.UUID)
				continue
			}
			return nil, err
		}
		charSheets[p.Sheet.UUID] = sheet
	}

	storyClock, err := uc.loadOrCreateClock(ctx, matchUUID)
	if err != nil {
		return nil, err
	}

	// Mesma política do relógio: falha ao ler os efeitos derruba a criação da sessão, porque uma
	// sessão sem os efeitos deixaria o mestre agir como se eles não existissem.
	effects, deathRemovals, err := uc.loadStatusEffects(ctx, matchUUID, participants)
	if err != nil {
		return nil, err
	}

	var viewers matchsession.VitalViewers
	if uc.vitalViewers != nil {
		viewers, err = uc.vitalViewers.LoadVitalViewers(ctx, matchUUID)
		if err != nil {
			return nil, err
		}
	}

	data, err := uc.roundRepo.FindActiveSession(ctx, matchUUID)
	if err != nil {
		return nil, err
	}
	var session *matchsession.MatchSession
	if data != nil {
		sc := sceneentity.ReconstructScene(data.SceneID, enum.SceneCategory(data.Category), data.BriefInitDesc, data.SceneCreatedAt)
		r := roundentity.ReconstructRound(data.RoundID, enum.RoundMode(data.Mode), data.RoundCreatedAt, data.RoundCounted, data.RoundDrained)
		r.RestoreTurnCount(data.RoundTurns)
		if data.SceneStoryStartedAt != nil {
			sc.SetStoryStartedAt(*data.SceneStoryStartedAt)
		}
		session = matchsession.NewMatchSessionWithState(matchUUID, charSheets, participants, sc, r)
		session.LoadTiedHolds(data.TiedHolds)
	} else {
		session = matchsession.NewMatchSession(matchUUID, charSheets, participants)
	}
	if uc.perception != nil {
		rules, err := uc.perception.LoadPerceptionRules(ctx, matchUUID)
		if err != nil {
			return nil, err
		}
		// Uma ficha ausente já foi ignorada ao carregar os participantes.
		for id := range rules.Senses {
			if charSheets[id] == nil {
				delete(rules.Senses, id)
			}
		}
		if err := session.SetPerceptionRules(rules); err != nil {
			return nil, err
		}
	}
	session.LoadVitalViewers(viewers)
	adoptClock(session, storyClock)
	adoptStatusEffects(session, effects)
	session.LoadDeathRemovals(deathRemovals)
	if loader, ok := uc.skillTests.(interface {
		CurrentObservations(context.Context, uuid.UUID) ([]skilltest.Observation, error)
	}); ok {
		current, err := loader.CurrentObservations(ctx, matchUUID)
		if err != nil {
			return nil, err
		}
		for _, o := range current {
			session.RememberObservation(o)
		}
	}
	uc.adoptSkillTests(ctx, matchUUID, session)
	uc.adoptCharges(ctx, matchUUID, session)
	return session, nil
}

// adoptSkillTests devolve à sessão os lotes gravados ainda abertos, com os dados já caídos. Ao
// contrário dos efeitos, uma falha de leitura não impede a partida: só loga (os lotes voltam
// na próxima vez que a sessão nascer).
func (uc *InitMatchSessionUC) adoptSkillTests(ctx context.Context, matchUUID uuid.UUID, session *matchsession.MatchSession) {
	if uc.skillTests == nil {
		return
	}
	open, err := uc.skillTests.LoadOpen(ctx, matchUUID)
	if err != nil {
		log.Printf("init match session %s: lotes de testes abertos NÃO carregados (a partida segue sem eles): %v", matchUUID, err)
		return
	}
	bs := make([]*skilltest.Batch, 0, len(open))
	for i := range open {
		bs = append(bs, &open[i])
	}
	session.LoadSkillTestBatches(bs)
}

// loadStatusEffects lê os efeitos atuais das fichas e as remoções de Morto desta partida.
// Um NPC pode ter trazido o Morto de outra partida.
func (uc *InitMatchSessionUC) loadStatusEffects(
	ctx context.Context, matchUUID uuid.UUID, participants []*matchEntity.Participant,
) (map[uuid.UUID][]statuseffect.Effect, []uuid.UUID, error) {
	if uc.effects == nil {
		return nil, nil, nil
	}
	ids := make([]uuid.UUID, 0, len(participants))
	for _, p := range participants {
		if p.Sheet.UUID != uuid.Nil {
			ids = append(ids, p.Sheet.UUID)
		}
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	effects, err := uc.effects.ListBySheets(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	removed, err := uc.effects.ListDeathRemovals(ctx, matchUUID, ids)
	if err != nil {
		return nil, nil, err
	}
	return effects, removed, nil
}

func adoptStatusEffects(session *matchsession.MatchSession, effects map[uuid.UUID][]statuseffect.Effect) {
	if effects != nil {
		session.SetStatusEffects(effects)
	}
}

// adoptClock instala o relógio carregado (nil: fica o provisório) e, se ele já tem horário,
// carimba o início da cena ativa que ainda não tem — a primeira cena da partida, ou uma
// reidratada de antes do relógio. Uma cena reidratada já é linha: o upsert com COALESCE da
// próxima gravação do par preenche o story_started_at dela.
func adoptClock(session *matchsession.MatchSession, c *clock.Clock) {
	if c == nil {
		return
	}
	session.SetClock(c)
	session.StampSceneStartIfUnset()
}

// loadOrCreateClock devolve o relógio da história da partida, ou nil quando não há
// repositório de relógio (a sessão fica com o relógio provisório).
//
// Sem linha: nasce do início configurado na partida (data + horário) ou, sem horário, não
// definido; o checkpoint é gravado já. Linha rodando (a sala caiu com o relógio correndo):
// pausa em StoryAt, o último checkpoint — o tempo parado não conta (spec §3.4). Nenhum evento
// é gravado: a linha de match_events exige cena/round, que uma sala renascida pode ainda
// não ter escrito; só log.
func (uc *InitMatchSessionUC) loadOrCreateClock(ctx context.Context, matchUUID uuid.UUID) (*clock.Clock, error) {
	if uc.clocks == nil {
		return nil, nil
	}
	row, err := uc.clocks.Load(ctx, matchUUID)
	if err != nil {
		return nil, err
	}

	if row == nil {
		mt, err := uc.matchRepo.GetMatch(ctx, matchUUID)
		if err != nil {
			return nil, err
		}
		c := clock.NewUnset()
		if mt.StoryStartTime != nil {
			d := mt.StoryStartAt.UTC()
			midnight := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
			c = clock.NewAt(midnight.Add(*mt.StoryStartTime))
		}
		if err := uc.clocks.Save(ctx, matchUUID, c.Snapshot(time.Now()), nil, RoundCloseWrites{}); err != nil {
			return nil, err
		}
		return c, nil
	}

	c := clock.Reconstruct(*row)
	if row.Running && row.RunningSince != nil {
		// Pausar no instante do checkpoint dá exatamente StoryAt, sem o tempo parado.
		if p := c.Pause(clock.PauseRestart, *row.RunningSince); p != nil {
			if err := uc.clocks.Save(ctx, matchUUID, c.Snapshot(time.Now()), nil, RoundCloseWrites{}); err != nil {
				return nil, err
			}
			log.Printf("clock of match %s was running at restart: paused at %s", matchUUID, p.To.Format(clock.WireLayout))
		}
	}
	return c, nil
}

// enrollBoardNPCs is B11 (spec §4.3): every piece on the match's board whose character is
// not yet a participant is enrolled as an NPC through the same AddMatchNPCUC.Add the REST
// POST /npcs and the WS add_npc verb already use. It runs before the session is built — on
// start_match (T3 already persists the lobby's board first, so this reads what is actually
// on screen) and on rehydration alike — and fixes up matches that already exist without
// touching the database by hand.
//
// Returns the refreshed participant list (with any newly enrolled NPC in it) once at least
// one board existed to scan, or nil when there was nothing to refresh (no board attached, or
// every board/master read failed) — the caller keeps its own list in that case.
//
// Never returns an error: every failure along this path is logged and swallowed, because the
// match's own session must be born whether or not its board could be scanned.
func (uc *InitMatchSessionUC) enrollBoardNPCs(
	ctx context.Context, matchUUID uuid.UUID, participants []*matchEntity.Participant,
) []*matchEntity.Participant {
	mt, err := uc.matchRepo.GetMatch(ctx, matchUUID)
	if err != nil {
		log.Printf("init match session %s: enroll board NPCs: get match: %v", matchUUID, err)
		return nil
	}

	board, err := uc.board.Load(ctx, matchUUID)
	if err != nil {
		log.Printf("init match session %s: enroll board NPCs: load board: %v", matchUUID, err)
		return nil
	}
	if board == nil {
		// No map attached at all — nothing to enroll, exactly like before B11.
		return nil
	}

	alreadyIn := make(map[uuid.UUID]bool, len(participants))
	for _, p := range participants {
		alreadyIn[p.Sheet.UUID] = true
	}

	for _, piece := range board.Pieces {
		charUUID, err := uuid.Parse(piece.CharacterID)
		if err != nil {
			// Not every piece necessarily carries a character (or one that parses) —
			// nothing to enroll here.
			continue
		}
		if alreadyIn[charUUID] {
			continue
		}

		_, err = uc.npcs.Add(ctx, &AddMatchNPCInput{
			RequesterUUID: mt.MasterUUID,
			MatchUUID:     matchUUID,
			SheetUUID:     charUUID,
		})
		if err != nil && !errors.Is(err, ErrNPCAlreadyInMatch) {
			// ErrSheetNotNPC: a player's character with a piece that was never enrolled —
			// not this Init's job to fix (review focus: it must stay OUT of the session).
			// ErrCharacterSheetNotFound / ErrSheetNotOwnedByMaster: the piece points at a
			// sheet that no longer qualifies. None of these abort the match being born.
			log.Printf("init match session %s: enroll board NPC %s: %v", matchUUID, charUUID, err)
		}
		// ErrNPCAlreadyInMatch means every guard already passed before the INSERT that
		// reported the duplicate — the roster already has it, and the re-fetch below
		// picks it up.
	}

	refreshed, err := uc.matchRepo.ListParticipantsByMatchUUID(ctx, matchUUID)
	if err != nil {
		log.Printf("init match session %s: enroll board NPCs: re-list participants: %v", matchUUID, err)
		return nil
	}
	return refreshed
}

var _ IInitMatchSession = (*InitMatchSessionUC)(nil)
