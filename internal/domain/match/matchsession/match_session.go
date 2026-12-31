package matchsession

import (
	"log"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/item"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// PiecePositionSource yields the current LOCAL positions of a player's pieces.
// Implemented by room.go (which owns the live piece payloads), keeping the session
// decoupled from delivery types.
type PiecePositionSource interface {
	PlayerPiecePositions(playerID uuid.UUID) []service.Point2D
}

type MatchSession struct {
	// anchorMoves são as reações que saíram do turno aberto desde a última vez que a sala as
	// leu (TakeAnchorMoves), com o que ficou no lugar de cada uma.
	anchorMoves []AnchorMove
	matchUUID   uuid.UUID
	// mapUUID is the map the session's board belongs to — set by Room via SetMapUUID once it
	// knows it (StartMatch/RehydrateSession/loadBoard, from Board.MapUUID). It exists so a
	// PlayerMemory created for the first time (memoryFor) is stamped with the REAL map instead
	// of uuid.Nil — see memoryFor's own doc comment for the persistence bug that left as a TODO
	// until this field was threaded through (spec §4.3, B3).
	mapUUID     uuid.UUID
	activeScene *scene.Scene
	activeRound *round.Round
	activeQueue action.PriorityQueue
	// ended: EndMatchAt já rodou; uma segunda chamada é recusada.
	ended bool
	// charSheets and statuses are keyed by sheetUUID — the same ID the board pieces
	// carry as CharacterID. The combat entity is the character, not the player: the
	// master drives several characters at once, and NPCs have no player at all.
	charSheets map[uuid.UUID]*csSheet.CharacterSheet
	statuses   map[uuid.UUID]*match.CharacterStatus
	// participants stays keyed by playerUUID: authorization is a per-player question.
	// charToPlayer is the bridge between the two axes, and what the fog of war reads.
	participants   map[uuid.UUID]*match.Participant
	roundOrch      service.RoundOrchestrator
	scheduler      service.RoundScheduler
	turnResolver   service.TurnResolver
	scenePersisted bool
	roundPersisted bool
	walls          map[string]mapentity.WallSegment // keyed by wall ID; nil until SyncMapState
	grid           mapentity.GridShape              // full grid shape; CellSize 0 until SyncMapState
	fogMode        fog.FogMode
	memories       map[uuid.UUID]*fog.PlayerMemory
	visCache       map[uuid.UUID][]service.VisibilityPolygon
	charToPlayer   map[string]uuid.UUID
	pieceSource    PiecePositionSource
	strikeReach    StrikeReach
	strikes        map[uuid.UUID]*reactionStrike

	interactionsAtOpen []service.WallResult

	// A decisão e a surpresa pertencem ao golpe, inclusive se for um contra-ataque.
	surprises            map[surpriseKey]surpriseState
	openAmbush           *openingAmbush
	closedAttacks        map[uuid.UUID]closedAttack
	perceptionPath       PerceptionPath
	hiddenAttackPolicies map[uuid.UUID]string
	// rules is the per-match configuration. The embedded defaults are used until the REST
	// surface for the master to choose them exists — that is a slice of its own.
	rules           match.MatchRules
	perceptionRules skilltest.PerceptionRules
	observations    map[uuid.UUID]skilltest.Observation
	// weapons is the static weapon catalogue, the source of the damage dice.
	weapons *item.WeaponsManager
	// rollSource is where the dice come from. nil means production. Tests set it so a
	// phase whose done-criteria name exact numbers never depends on luck.
	rollSource service.RollSource
	// removedSkillDice parks the dice of skills the master took off an action, keyed by action
	// then skill name, so putting one back is not a free re-roll. It lives for as long as the
	// session does; a turn's entries are drained into the audit when it closes.
	removedSkillDice map[uuid.UUID]map[string]action.RollAttempts
	// removedChainDice é o removedSkillDice dos testes da corrente (chain_dice.go).
	removedChainDice map[chainDiceKey][]parkedDice
	// overrides is what the master's edits displaced, keyed by action then field. In memory
	// while the turn is open — the master edits and unedits freely — and drained into the
	// close transaction by TakeOverridesFor. A revert deletes its entry rather than adding
	// a second one.
	overrides map[uuid.UUID]map[string]match.OverriddenValue
	// swapMarks records who cancelled an action in a Race round: character -> the id of that
	// round. Cancelling is swapping (reacoes.md), so until the round ends whatever the character
	// declares, and any non-free reaction, derives its speeds with the swap Disadvantage. The
	// round id is the whole expiry — the next round has another id, so no reset hook exists.
	// In memory only: a restart is a fresh round anyway.
	swapMarks map[uuid.UUID]uuid.UUID
	// clock é o relógio da história da partida. Mexido sempre sob o r.mu de quem chama.
	clock *clock.Clock
	// now é a fonte do tempo real do relógio; time.Now em produção, injetável nos testes.
	now func() time.Time
	// statusEffects são os efeitos de status por ficha (a mesma chave de charSheets), em ordem.
	// Mexido sempre sob o r.mu de quem chama; ver status_effects.go.
	statusEffects map[uuid.UUID][]statuseffect.Effect
	vitalViewers  VitalViewers
	// everDead guarda quem teve o Morto em algum momento desta partida (ao carregar ou ao morrer):
	// no fim, quem estava aqui e não o tem mais teve a morte desfeita (ver DeadMarks).
	everDead map[uuid.UUID]bool
	// arrivals é a ordem de chegada de cada ação na fila (nextArrival cresce a cada
	// EnqueueAction). A fila já guarda as ações nessa ordem — Insert só acrescenta e a saída
	// preserva o resto —, e é ela que desempata a fila; o número existe para que uma ação que um
	// status tirou e o desfazer devolveu (RestoreCancelledByStatus) volte ao MESMO lugar, empates
	// incluídos. Só as ações na fila precisam de entrada; as outras são podadas (noteArrival).
	arrivals    map[uuid.UUID]uint64
	nextArrival uint64
	// skillTests são os lotes de testes de perícia que o mestre pediu, por id (skill_tests.go).
	// Mexido sempre sob o r.mu de quem chama.
	skillTests map[uuid.UUID]*skilltest.Batch
	// skillTestOrder é a ordem de criação dos lotes em skillTests (o mapa não a guarda).
	skillTestOrder []uuid.UUID
	// chains são as correntes de testes das ações e reações vivas, por id da ação (chain.go);
	// chainOrder guarda a ordem de chegada. O Walk escreve nos testes e na ação: só roda sob a
	// trava de escrita (ResolveTurn e os comandos que mudam o que a corrente lê), nunca na
	// leitura (PeekTurnResolution).
	tiedHolds  map[turn.HoldTie]bool
	chains     map[uuid.UUID]*skilltest.Chain
	chainOrder []uuid.UUID
	// chainPending é o que as correntes fizeram num caminho que não devolve ChainHappening (uma
	// mudança de status, ResolveTurn, o desfazer, OpenReaction); a sala o recolhe
	// (TakeChainHappening).
	chainPending      ChainHappening
	feintEdges        map[uuid.UUID]feintReading // somente leituras fechadas
	feintPreview      *feintReading
	feintBars         *feintBars
	feintPrices       feintPrices
	feintHistory      feintHistory
	publicLedgers     map[uuid.UUID]*match.ModifierLedger // só onde as duas esperas gastaram ajustes diferentes
	feintSequences    map[uuid.UUID]*feintSequence
	feintNext         map[uuid.UUID]*feintBinding // por finta pendente
	unboundFeint      map[uuid.UUID]*feintBinding // por ator, inclusive no desfazer de status
	feintGuards       map[uuid.UUID]uuid.UUID     // só para o confronto em curso
	battleEpoch       uint64
	suspendedFeints   map[uuid.UUID]*suspendedFeint
	battleFeints      []*action.Action
	perceivedFeint    map[uuid.UUID]bool             // fichas que reconheceram a finta deste turno, inclusive NPCs
	parkedFeintChecks map[uuid.UUID]*skilltest.Check // alvos anteriores da finta no turno aberto
	// statusVersion conta as mudanças de efeito de status e de Vida (charge.go): uma prévia da
	// cobrança guarda a versão em que foi simulada e a confirmação a recusa se ela mudou.
	statusVersion uint64
	// charges é o livro de cobranças em memória (as linhas depois do limite do relógio), na
	// ordem em que aconteceram; ver charge.go.
	charges []statustick.Charge
	// spent é o que cada ato gastou das mecânicas do fluxo disputado, pelo id da ação ou da
	// reação (duel_modifiers.go): as velocidades dele e a resolução do turno continuam lendo isso,
	// e não o ledger vivo. Vive só enquanto o turno do ato está aberto — closeOpenTurn o esvazia
	// depois da resolução final, então nenhuma ação na fila tem entrada aqui.
	spent map[uuid.UUID]*match.ModifierLedger
	// ledgerChanged acumula quem teve o ledger mudado desde a última entrega (TakeLedgerChanged).
	ledgerChanged []uuid.UUID
	// ledgerEpoch conta, por personagem, as mudanças nas mecânicas do fluxo disputado
	// (noteLedgerChanged). A ação que um status tira da fila guarda o valor da saída
	// (StatusDrop.ledgerEpoch): se ele mudou até o desfazer, a velocidade de antes da saída
	// carrega um bônus que pode já ter sido gasto, e a ação volta re-derivada.
	ledgerEpoch map[uuid.UUID]uint64
}

// defaultStoryStart é o horário da história com que as sessões nascem nos construtores.
// Em produção quem decide é o InitMatchSessionUC, que chama SetClock (possivelmente com um
// relógio não definido); o valor fixo aqui só mantém válidos os testes de sessão que não
// se importam com o relógio.
var defaultStoryStart = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

func NewMatchSession(
	matchUUID uuid.UUID,
	charSheets map[uuid.UUID]*csSheet.CharacterSheet,
	participants []*match.Participant,
) *MatchSession {
	pMap, charToPlayer, statuses := indexParticipants(participants)
	return &MatchSession{
		matchUUID:    matchUUID,
		activeScene:  scene.NewScene(enum.Roleplay, ""),
		activeRound:  round.NewRound(enum.Free),
		activeQueue:  action.NewActionPriorityQueue(nil),
		charSheets:   charSheets,
		statuses:     statuses,
		participants: pMap,
		roundOrch:    service.RoundOrchestrator{},
		scheduler:    service.RoundScheduler{},
		rules:        match.NewDefaultMatchRules(),

		perceptionRules: skilltest.DefaultPerceptionRules(),

		weapons:       item.NewWeaponsManagerFactory().Build(),
		turnResolver:  service.TurnResolver{},
		charToPlayer:  charToPlayer,
		memories:      make(map[uuid.UUID]*fog.PlayerMemory),
		visCache:      make(map[uuid.UUID][]service.VisibilityPolygon),
		swapMarks:     make(map[uuid.UUID]uuid.UUID),
		clock:         clock.NewAt(defaultStoryStart),
		now:           time.Now,
		statusEffects: make(map[uuid.UUID][]statuseffect.Effect),
		everDead:      make(map[uuid.UUID]bool),
		skillTests:    make(map[uuid.UUID]*skilltest.Batch),
	}
}

func NewMatchSessionWithState(
	matchUUID uuid.UUID,
	charSheets map[uuid.UUID]*csSheet.CharacterSheet,
	participants []*match.Participant,
	activeScene *scene.Scene,
	activeRound *round.Round,
) *MatchSession {
	pMap, charToPlayer, statuses := indexParticipants(participants)
	return &MatchSession{
		matchUUID:    matchUUID,
		activeScene:  activeScene,
		activeRound:  activeRound,
		activeQueue:  action.NewActionPriorityQueue(nil),
		charSheets:   charSheets,
		statuses:     statuses,
		participants: pMap,
		roundOrch:    service.RoundOrchestrator{},
		scheduler:    service.RoundScheduler{},
		rules:        match.NewDefaultMatchRules(),

		perceptionRules: skilltest.DefaultPerceptionRules(),

		weapons:        item.NewWeaponsManagerFactory().Build(),
		turnResolver:   service.TurnResolver{},
		scenePersisted: true,
		roundPersisted: true,
		charToPlayer:   charToPlayer,
		memories:       make(map[uuid.UUID]*fog.PlayerMemory),
		visCache:       make(map[uuid.UUID][]service.VisibilityPolygon),
		swapMarks:      make(map[uuid.UUID]uuid.UUID),
		clock:          clock.NewAt(defaultStoryStart),
		now:            time.Now,
		statusEffects:  make(map[uuid.UUID][]statuseffect.Effect),
		everDead:       make(map[uuid.UUID]bool),
		skillTests:     make(map[uuid.UUID]*skilltest.Batch),
	}
}

// indexParticipants splits the roster along its two axes: every character gets a
// combat status (NPCs included), and only player-owned characters get a fog bridge.
// NPCs get an authorization entry pointing at their master instead of a player.
func indexParticipants(participants []*match.Participant) (
	map[uuid.UUID]*match.Participant,
	map[string]uuid.UUID,
	map[uuid.UUID]*match.CharacterStatus,
) {
	pMap := make(map[uuid.UUID]*match.Participant, len(participants))
	charToPlayer := make(map[string]uuid.UUID)
	statuses := make(map[uuid.UUID]*match.CharacterStatus, len(participants))

	for _, p := range participants {
		if p.Sheet.UUID != uuid.Nil {
			statuses[p.Sheet.UUID] = match.NewCharacterStatus()
		}
		if p.Sheet.PlayerUUID == nil {
			// NPC: no player to authorize and no per-player fog memory, but the master
			// plays it — charToPlayer is what EnqueueAction and AttachReaction check.
			if p.Sheet.MasterUUID != nil && p.Sheet.UUID != uuid.Nil {
				// Trusting MasterUUID as the actor is safe because the only writer of the NPC
				// roster, AddMatchNPCUC, admits a sheet only when its master_uuid resolves to the
				// match's own master (see the note on its campaign arm). Nobody outside the match
				// can land here, so this never hands the table to someone nobody enrolled.
				charToPlayer[p.Sheet.UUID.String()] = *p.Sheet.MasterUUID
			}
			continue
		}
		pMap[*p.Sheet.PlayerUUID] = p
		if p.Sheet.UUID != uuid.Nil {
			charToPlayer[p.Sheet.UUID.String()] = *p.Sheet.PlayerUUID
		}
	}
	return pMap, charToPlayer, statuses
}

// Clock devolve o relógio da história (nunca nil).
func (s *MatchSession) Clock() *clock.Clock { return s.clock }

// StampSceneStartIfUnset carimba na cena ativa o horário da história em que ela começa, quando
// o relógio está definido e a cena ainda não tem início. A primeira cena da partida nasce antes
// de o relógio ter horário (só ChangeScene carimba as seguintes): é carimbada quando o relógio
// fica definido — na criação da sessão ou no set_clock_start. Devolve true se carimbou.
func (s *MatchSession) StampSceneStartIfUnset() bool {
	if !s.clock.IsSet() || s.activeScene == nil || s.activeScene.GetStoryStartedAt() != nil {
		return false
	}
	s.activeScene.SetStoryStartedAt(s.clock.Now(s.now()))
	return true
}

// SetClock troca o relógio (usado na criação da sessão, com o que veio do banco).
func (s *MatchSession) SetClock(c *clock.Clock) { s.clock = c }

// SetNowFunc injeta a fonte de tempo real (testes).
func (s *MatchSession) SetNowFunc(f func() time.Time) { s.now = f }

// ClockSnapshot é o checkpoint do relógio em `real`, para gravar no banco.
func (s *MatchSession) ClockSnapshot(real time.Time) clock.Snapshot { return s.clock.Snapshot(real) }

// ClockSnapshotNow é o checkpoint do relógio no instante da fonte de tempo da sessão (a mesma
// que move o relógio), para quem grava não misturar duas fontes de tempo.
func (s *MatchSession) ClockSnapshotNow() clock.Snapshot { return s.clock.Snapshot(s.now()) }

// stampOpened registra no turno recém-aberto o horário da história, conta o round se ele
// está em Race e sobe o limite do relógio até esse horário.
func (s *MatchSession) stampOpened(t *turn.Turn) {
	real := s.now()
	t.SetOpenedAt(real.Truncate(time.Microsecond))
	t.SetStoryAt(s.clock.Now(real))
	if s.activeRound.GetMode() == enum.Race {
		s.activeRound.MarkCounted()
	}
	s.clock.RaiseLimit(clock.LimitTurn, real)
}

// SetMapUUID tells the session which map its board belongs to. Room calls it in StartMatch,
// RehydrateSession and loadBoard, right after SyncMapState — BEFORE any RecomputeVisibility
// that could lazily create a PlayerMemory (memoryFor), so that memory is stamped with the
// real map from the moment it exists rather than uuid.Nil and drifting later.
func (s *MatchSession) SetMapUUID(mapUUID uuid.UUID) { s.mapUUID = mapUUID }

func (s *MatchSession) GetMatchUUID() uuid.UUID      { return s.matchUUID }
func (s *MatchSession) GetActiveRound() *round.Round { return s.activeRound }
func (s *MatchSession) GetActiveScene() *scene.Scene { return s.activeScene }
func (s *MatchSession) IsRoundPersisted() bool       { return s.roundPersisted }
func (s *MatchSession) IsScenePersisted() bool       { return s.scenePersisted }

func (s *MatchSession) GetRules() match.MatchRules { return s.rules }

// SetRollSource replaces the dice source. Production never calls it; tests do.
func (s *MatchSession) SetRollSource(src service.RollSource) { s.rollSource = src }

func (s *MatchSession) MarkRoundPersisted() {
	s.scenePersisted = true
	s.roundPersisted = true
}

// briefFinalMax é o limite (em runas) do resumo final de uma cena ou da partida.
const briefFinalMax = 255

// SceneClose é o que o mestre informa ao fechar a cena: resumo final opcional e, opcionalmente,
// o horário da história em que ela termina.
type SceneClose struct {
	BriefFinalDescription *string
	StoryAt               *time.Time
	ConfirmLongSkip       bool
}

// MatchEnd é o resultado de EndMatchAt: a cena e o round fechados e a pausa do relógio.
type MatchEnd struct {
	Scene   *scene.Scene
	Round   *round.Round
	Pause   *clock.Pause
	StoryAt time.Time
}

// activeRoundExtra é o segundo que o round ativo vai somar ao fechar (1 round = 1 s), se contado.
func (s *MatchSession) activeRoundExtra() time.Duration {
	if s.activeRound.IsCounted() {
		return time.Second
	}
	return 0
}

// SceneCloseMinimum é o menor horário em que a cena (ou a partida) pode terminar agora.
func (s *MatchSession) SceneCloseMinimum() time.Time {
	return s.clock.Minimum(s.activeRoundExtra(), s.now())
}

// NormalizeBriefFinal é o tratamento do resumo final (apara, vazio vira nil, máx. 255 runas).
func NormalizeBriefFinal(in *string) (*string, error) { return normalizeBriefFinal(in) }

// normalizeBriefFinal apara o resumo; vazio vira nil; acima de 255 runas é erro.
func normalizeBriefFinal(in *string) (*string, error) {
	if in == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*in)
	if utf8.RuneCountInString(v) > briefFinalMax {
		return nil, ErrBriefFinalTooLong
	}
	if v == "" {
		return nil, nil
	}
	return &v, nil
}

// checkClose valida o fechamento (cena ou partida) sem mutar nada. `storyAt` nil só vale para
// a troca de cena em roleplay.
func (s *MatchSession) checkClose(storyAt *time.Time, confirmLong bool, real time.Time) error {
	if !s.clock.IsSet() {
		return clock.ErrNotSet
	}
	if s.activeRound.HasOpenTurn() {
		return ErrRoundHasOpenTurn
	}
	if storyAt == nil {
		return nil
	}
	// a base do pulo longo é o relógio antes do comando, sem o segundo automático do round
	return s.clock.CheckMove(*storyAt, s.clock.Minimum(s.activeRoundExtra(), real), confirmLong, real)
}

// closeRoundAndClock pausa o relógio, soma o segundo do round contado, fecha round e cena e
// leva o relógio a storyAt (quando informado). Só roda depois de checkClose.
func (s *MatchSession) closeRoundAndClock(reason clock.PauseReason, storyAt *time.Time, real, closedAt time.Time) *clock.Pause {
	pause := s.moveClockToClose(s.clock, reason, storyAt, real)
	s.activeRound.SetDrained(s.activeQueue.IsEmpty())
	s.activeRound.Close(closedAt)
	s.activeScene.Close(closedAt)
	return pause
}

// moveClockToClose é o que o fechamento faz com o relógio c: pausa, soma o segundo do round
// contado e vai a storyAt (quando informado). Roda no relógio da sessão ou numa cópia dele
// (PlanEndMatch). Só depois de checkClose.
func (s *MatchSession) moveClockToClose(c *clock.Clock, reason clock.PauseReason, storyAt *time.Time, real time.Time) *clock.Pause {
	pause := c.Pause(reason, real)
	if s.activeRound.IsCounted() {
		c.AddRoundSecond(real)
	}
	if storyAt != nil {
		if to := clockNorm(*storyAt); !to.Equal(c.Now(real)) {
			// já validado: o destino respeita o mínimo e o pulo foi confirmado
			_, _ = c.Set(to, true, real)
		}
	}
	return pause
}

func clockNorm(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }

// ChangeScene fecha a cena e o round ativos (o relógio da história pausa, soma o segundo do
// round contado e, se o mestre informou, vai ao horário de fim da cena) e abre os novos.
// Valida tudo antes de mutar: uma recusa deixa a sessão como estava.
//
// Não cobra os status nem move a marca "cobrado até": é o caminho de antes da cobrança. A sala
// usa SimulateSceneChange + ChangeSceneWithCharge (ChangeSceneUC); este não tem chamador de
// produção e não deve ganhar um (o trecho da cena ficaria para a próxima cobrança).
func (s *MatchSession) ChangeScene(
	category enum.SceneCategory, briefDesc string, sc SceneClose,
) (*scene.Scene, *round.Round, *clock.Pause, error) {
	p, err := s.planSceneChange(category, briefDesc, sc, clock.PauseScene, s.now(), time.Now())
	if err != nil {
		return nil, nil, nil, err
	}
	oldScene, oldRound := s.activeScene, s.activeRound
	s.ApplyMapChange(p)
	return oldScene, oldRound, p.Pause, nil
}

// SimulateSceneChange simula, sem mutar, a cobrança da troca de cena: UMA cobrança clock do trecho
// todo (o segundo do round contado e o salto até storyAt), até a hora em que a cena terminaria.
// nil = nada a cobrar. As recusas são as do ChangeScene.
func (s *MatchSession) SimulateSceneChange(sc SceneClose) (*ChargePlan, error) {
	real := s.now()
	// A categoria da cena nova não pesa na cobrança; o plano é descartado.
	p, err := s.planSceneChange(enum.Roleplay, "", sc, clock.PauseScene, real, real)
	if err != nil {
		return nil, err
	}
	return s.simulatePlanCharge(p), nil
}

// ChangeSceneWithCharge é o ChangeScene que aplica junto a cobrança simulada por
// SimulateSceneChange (os mesmos dados), antes de fechar o round (a linha leva o id dele).
// ErrChargePlanStale, sem mutar nada, quando o plano ficou velho, é de outro destino, ou é nil
// mas havia o que cobrar. O *ChargeResult é nil sem nada cobrado.
func (s *MatchSession) ChangeSceneWithCharge(
	category enum.SceneCategory, briefDesc string, sc SceneClose, plan *ChargePlan,
) (*scene.Scene, *round.Round, *clock.Pause, *ChargeResult, error) {
	real := s.now()
	// O plano da troca vem antes da cobrança: é nele que o round antigo lê "drained" (como no
	// CloseRoundWithCharge, a fila que a morte da cobrança esvazia não faz o round fechar como
	// drained) e é ele que valida tudo antes de qualquer mutação.
	p, err := s.planSceneChange(category, briefDesc, sc, clock.PauseScene, real, time.Now())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	res, err := s.applyPlanCharge(p, plan, real)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	oldScene, oldRound := s.activeScene, s.activeRound
	s.ApplyMapChange(p)
	return oldScene, oldRound, p.Pause, res, nil
}

// simulatePlanCharge simula, sem mutar, UMA cobrança clock até a hora em que a troca p deixa o
// relógio. nil = nada a cobrar (inclusive sem hora definida).
func (s *MatchSession) simulatePlanCharge(p *MapChangePlan) *ChargePlan {
	if p.Clock.StoryAt == nil {
		return nil
	}
	return s.SimulateCharge(*p.Clock.StoryAt, ChargeClock, false)
}

// applyPlanCharge aplica a cobrança plan, conferida contra a troca p (de planSceneChange ou
// PlanMapChange, feita antes dela), e leva a marca "cobrado até" que ela subiu para o retrato do
// relógio de p: ApplyMapChange troca o relógio da sessão por esse retrato, e a marca de antes da
// cobrança cobraria o mesmo trecho de novo. ErrChargePlanStale, sem mutar nada, quando plan ficou
// velho, é de outro destino, ou é nil mas havia o que cobrar.
func (s *MatchSession) applyPlanCharge(p *MapChangePlan, plan *ChargePlan, real time.Time) (*ChargeResult, error) {
	if err := s.checkPlanCharge(p, plan); err != nil {
		return nil, err
	}
	res, err := s.ApplyCharge(plan, real.Truncate(time.Microsecond))
	if err != nil {
		// Conferido em checkPlanCharge, sob a mesma trava: velho aqui é um defeito.
		return nil, err
	}
	if p.Clock.ChargedThrough != nil {
		mark := s.clock.ChargedThrough()
		p.Clock.ChargedThrough = &mark
	}
	return res, nil
}

// checkPlanCharge confere que plan é a cobrança da troca p (até a hora em que ela deixa o
// relógio), ainda válida; nil só vale quando não há o que cobrar.
func (s *MatchSession) checkPlanCharge(p *MapChangePlan, plan *ChargePlan) error {
	if p.Clock.StoryAt == nil {
		if plan != nil {
			return ErrChargePlanStale
		}
		return nil
	}
	end := clockNorm(*p.Clock.StoryAt)
	if plan == nil {
		if s.clock.IsSet() && end.After(s.clock.ChargedThrough()) {
			return ErrChargePlanStale
		}
		return nil
	}
	if plan.Cause != ChargeClock || plan.StoppedBeforeDeath != nil || !plan.To.Equal(end) || s.planStale(plan) {
		return ErrChargePlanStale
	}
	return nil
}

// IsEnded diz se a partida já foi encerrada nesta sessão.
func (s *MatchSession) IsEnded() bool { return s.ended }

func (s *MatchSession) checkEnd(storyAt time.Time, confirmLong bool, real time.Time) error {
	if s.ended {
		return ErrMatchEnded
	}
	// relógio não definido: checkClose recusa (depois da cena de batalha)
	if s.activeScene.GetCategory() == enum.Battle {
		return ErrMatchInBattle
	}
	return s.checkClose(&storyAt, confirmLong, real)
}

// EndMatchPlan é o que EndMatchAt fará no mesmo instante real, calculado sem mutar a sessão: a
// sala grava o fim antes de aplicá-lo (spec 2026-11-08 §5, Ruling R2).
type EndMatchPlan struct {
	// Pause é a pausa do relógio (motivo end); nil quando o tempo real não corria.
	Pause *clock.Pause
	// Clock é o relógio parado no instante final; StoryAt, esse instante.
	Clock   clock.Snapshot
	StoryAt time.Time
	// Drained: o round ativo fecha com a fila vazia. ClosedAt: o finished_at de round e cena.
	Drained  bool
	ClosedAt time.Time
}

// PlanEndMatch valida o fim como EndMatchAt e devolve o que ele fará em `real`, sem mutar nada.
func (s *MatchSession) PlanEndMatch(storyAt time.Time, confirmLong bool, real time.Time) (*EndMatchPlan, error) {
	if err := s.checkEnd(storyAt, confirmLong, real); err != nil {
		return nil, err
	}
	c := *s.clock // cópia: o plano não toca o relógio da sessão
	pause := s.moveClockToClose(&c, clock.PauseEnd, &storyAt, real)
	c.RaiseLimit(clock.LimitScene, real)
	return &EndMatchPlan{
		Pause: pause, Clock: c.Snapshot(real), StoryAt: c.Now(real),
		Drained: s.activeQueue.IsEmpty(), ClosedAt: real,
	}, nil
}

// EndMatchAt encerra a partida na memória no instante real `real`: pausa o relógio (motivo end),
// soma o segundo do round contado, leva o relógio a storyAt, fecha round e cena (finished_at =
// real) e descarta a fila. Não persiste nada.
func (s *MatchSession) EndMatchAt(storyAt time.Time, confirmLong bool, real time.Time) (*MatchEnd, error) {
	if err := s.checkEnd(storyAt, confirmLong, real); err != nil {
		return nil, err
	}
	pause := s.closeRoundAndClock(clock.PauseEnd, &storyAt, real, real)
	s.clock.RaiseLimit(clock.LimitScene, real)
	s.activeScene.SetStoryFinishedAt(s.clock.Now(real))
	s.activeQueue = action.NewActionPriorityQueue(nil)
	// A partida acabou: o fluxo disputado para (item 2c). A fila já foi descartada, então não há
	// ação a re-derivar nem a descrever de novo.
	s.dropDuelModifiers(false)
	s.ended = true
	return &MatchEnd{
		Scene: s.activeScene, Round: s.activeRound, Pause: pause,
		StoryAt: s.clock.Now(real),
	}, nil
}

// SetRoundMode só aceita pedidos entre turnos, sob a trava de escrita da sala.
// Uma troca efetiva muda a seleção das próximas ações, pausa o relógio e sobe o limite.
func (s *MatchSession) SetRoundMode(mode enum.RoundMode) (*clock.Pause, error) {
	if s.activeRound.HasOpenTurn() {
		return nil, ErrModeChangeWithOpenTurn
	}
	if !s.clock.IsSet() {
		return nil, clock.ErrNotSet
	}
	if s.activeRound.GetMode() == mode {
		return nil, nil
	}
	if s.activeRound.GetMode() == enum.Race && mode == enum.Free {
		// A batalha acabou: o fluxo disputado para (item 2c), e a sobra das recuperações (E4), que
		// mora no mesmo ledger, se perde com ele. Antes de trocar o regime, para a
		// re-derivação das ações na fila ler os dados que já caíram, não o valor passivo do livre.
		s.dropDuelModifiers(true)
		// A trava do empate também acaba, e não volta se outra batalha começar no mesmo round.
		clear(s.tiedHolds)
	}
	real := s.now()
	pause := s.clock.Pause(clock.PauseRoundMode, real)
	s.clock.RaiseLimit(clock.LimitRoundMode, real)
	s.roundOrch.SetMode(s.activeRound, mode)
	return pause, nil
}

func (s *MatchSession) EnqueueMasterAction(ma *action.MasterAction) error {
	t := s.activeRound.CurrentTurn()
	if t == nil || t.GetFinishedAt() != nil {
		return ErrNoActiveTurn
	}
	ma.SetHappenedAt(time.Now())
	t.AddMasterAction(*ma)
	return nil
}

// CurrentTurnID reads the open turn's ID, or uuid.Nil when there is none. Read by the
// delivery layer (which used to keep its own copy of this exact walk) and by ApplyMasterAction.
func (s *MatchSession) CurrentTurnID() uuid.UUID {
	if s.activeRound == nil {
		return uuid.Nil
	}
	t := s.activeRound.CurrentTurn()
	if t == nil {
		return uuid.Nil
	}
	return t.GetID()
}

// ApplyMasterAction lands the master's edit ON the action and recomputes.
//
// There is no parallel version to merge on read: the edited action IS the action, which is
// the shape the code already had — RollCondition lives in RollContext, inside RollCheck,
// inside Action. The price of that model is that the original is destroyed in the live
// object, which is exactly why the override capture exists (see CaptureOverride).
//
// Uma edição de condição nunca rola de novo o que caiu: uma vantagem tardia muda QUAIS dados
// do monte são mantidos, nunca o que caiu. Um viés que pede dados que ainda não existem (o
// extra de um nível novo, ou o conjunto de um passivo) os tira uma vez, quando o teste é lido
// com o viés inteiro: nas velocidades (deriveSpeeds → deriveCheck) e na resolução do turno
// (ResolveTurn → TurnResolution.DiceShort).
//
// It never touches the economy either. Charged bars, recorded Speeds and the order already
// played stay as they are — bars_updated has been on the wire since before the edit, and
// redoing the price would reorder what has already been played.
//
// The target is an action of the open turn — its own, or one of its reactions — or an action
// still waiting in the QUEUE (owner decision, 2026-10-12). A queued action is edited in place
// the same way, and it carries the edit into its turn: the captures stay keyed by its ID until
// that turn closes (TakeOverridesFor), and a speed edit moves it in the queue, because the
// scheduler reads the speed at selection time (RoundScheduler; the queue is not a heap). Its
// owner sees none of it: the owner's queue travels at actionwire.Declaration, which carries no
// number and no condition. A queued action that leaves without opening — cancelled, consumed by
// a reaction — takes the edits with it (discardEdits). On a queued action the result is nil:
// there is no turn to resolve.
func (s *MatchSession) ApplyMasterAction(
	ma *action.MasterAction, masterUUID uuid.UUID,
) (*service.TurnResolution, error) {
	target, t, err := s.editTarget(ma.ActionID)
	if err != nil {
		return nil, err
	}
	// t == nil is a queued action. Its targets and skills are not editable yet: both reach its
	// owner before the turn closes — the Declaration cut of ownQueue carries the target list
	// and the skill names, and turn_opened carries the action at the Opened level — so an edit
	// there would show. Lifting it means projecting the DECLARATION (the captures' originals)
	// on those two surfaces instead of the live action; the edit itself already works
	// (applySkillEdit, the TargetID write below, and seatDefaultReactions when the turn opens).
	if t == nil && (ma.TargetID != nil || ma.Skills != nil) {
		return nil, ErrQueuedEditUnsupported
	}
	grab := target.Attack != nil && target.Attack.Grab != ""
	if ma.VetoRestraint != nil || ma.HitSkill != nil {
		if !grab || t == nil || target != t.ActionRef() {
			return nil, errtext.Sentence("Essa edição exige um agarrão no turno aberto.")
		}
		if ma.HitSkill != nil {
			if _, err := enum.SkillNameFrom(*ma.HitSkill); err != nil {
				return nil, err
			}
		}
	}
	if s.strikes[target.GetID()] != nil && ma.TargetID != nil {
		return nil, errtext.Sentence("Esse golpe só pode responder ao autor da ação.")
	}
	if (target.Stealth || target.Search != "") && (ma.TargetID != nil || ma.Skills != nil) {
		return nil, chainInvalid("Essa tentativa não aceita alvos ou outros testes.")
	}
	if target.ReleaseEffectID != nil && (ma.TargetID != nil || ma.Skills != nil) {
		return nil, chainInvalid(releaseOnly)
	}
	if target.Feint != nil {
		if ma.TargetID != nil {
			if err := s.validateFeintTarget(target.GetActorID(), ma.TargetID); err != nil {
				return nil, err
			}
		}
		if len(ma.Skills) > 0 {
			return nil, errtext.Sentence(feintOnly)
		}
	}
	if grab && ma.TargetID != nil {
		if err := s.validateGrabTarget(target.GetActorID(), ma.TargetID); err != nil {
			return nil, err
		}
	}
	// Validate every condition edit BEFORE mutating TargetID, Skills or any condition. A
	// mid-loop resolveRollCheck failure used to return nil, err after TargetID/Skills had
	// already mutated (and, for an earlier condition in the same list, already captured an
	// override) — reporting pure failure to a master who had, in fact, partly edited the
	// action. See combat-engine.md and resolveRollCheck's own doc: "answering silently leaves
	// them believing they changed it" — this is that rule with the sign flipped.
	//
	// shadow is a shallow copy carrying the post-Skills-edit skill NAME set (ma.Skills, when
	// present) instead of target's pre-edit Skills, so a SkillName condition combined with a
	// Skills edit in the same request validates against what Skills will actually be — not
	// what it used to be. A validação e a edição usam a mesma lista, já com
	// a Evasão obrigatória nas reações fechadas.
	// Attack/Dodge/Defense/etc. are shared pointers, untouched by the copy, read-only here.
	// Validation may create shadow.DefaultDefense (resolveRollCheck); that lands on the copy
	// only, never on target.
	shadow := *target
	if ma.Skills != nil {
		shadow.Skills = target.ReactionKind.WithRequiredSkills(ma.Skills)
	}
	for _, edit := range ma.Conditions {
		if edit.Field == action.FieldDamage && edit.Condition.Bias != 0 {
			return nil, ErrDamageHasNoAdvantage
		}
		if _, err := resolveRollCheck(&shadow, edit); err != nil {
			return nil, err
		}
	}

	// Só depois de validar a edição inteira. Um alvo novo decide a surpresa
	// antes da defesa e da releitura das oportunidades de contra-ataque.
	if ma.TargetID != nil && t != nil && target == t.ActionRef() {
		if err := s.includeAmbushTargets(target.GetID(), ma.TargetID); err != nil {
			return nil, err
		}
	}
	if ma.HitSkill != nil {
		s.captureOverride(target.GetID(), "hit.skillName", match.OriginSystem, masterUUID, target.Attack.Hit.SkillName, *ma.HitSkill)
		target.Attack.Hit.SkillName = *ma.HitSkill
	}
	if ma.VetoRestraint != nil {
		s.captureOverride(target.GetID(), "vetoRestraint", match.OriginSystem, masterUUID, target.Attack.VetoRestraint, *ma.VetoRestraint)
		target.Attack.VetoRestraint = *ma.VetoRestraint
	}
	if ma.TargetID != nil {
		s.captureOverride(target.GetID(), "targetIds", match.OriginPlayer, masterUUID,
			target.TargetID, ma.TargetID)
		target.TargetID = append([]uuid.UUID(nil), ma.TargetID...)
		// The turn's own action names who collides: a character it now names gets the default
		// reaction, one it stopped naming loses the seated one.
		if t != nil && target == t.ActionRef() {
			if target.Feint != nil {
				s.retargetFeint(target)
			}
			s.seatDefaultReactions(t)
		}
	}
	if ma.Skills != nil {
		s.applySkillEdit(target, shadow.Skills, masterUUID)
	}
	for _, edit := range ma.Conditions {
		rc, err := resolveRollCheck(target, edit)
		if err != nil {
			// Unreachable: the shadow pass above already proved every edit resolves once
			// Skills lands for real. If this ever fires, resolveRollCheck and the shadow
			// projection have drifted apart — fail loudly rather than apply half the edit.
			return nil, err
		}
		// current is nil, not a typed nil *RollCondition, whenever the test carries no
		// condition yet — a typed nil boxed into the any parameter would compare unequal to a
		// literal nil, which is exactly the shape the first-edit test pins.
		var current any
		if rc.Context.Condition != nil {
			current = *rc.Context.Condition
		}
		cond := edit.Condition
		// A zeroed condition IS "no condition". The wire cannot send nil — the closest a client
		// can say is {bias: 0, modifier: 0, description: ""} — and the original a first edit
		// captures is nil (the player sends no condition). Without this, cancelling an edit by
		// editing back would compare RollCondition{} to nil, keep the capture, and write a row
		// at the close claiming the master changed a test they had put back. incoming stays an
		// UNTYPED nil for the same reason current does above.
		var incoming any
		if cond != (action.RollCondition{}) {
			incoming = cond
		}
		// Velocidade e Finta editam o mesmo teste. A captura acompanha a
		// velocidade inclusive quando um repelir consome a finta da fila.
		if edit.Field == action.FieldFeint {
			edit.Field = action.FieldSpeed
		}
		s.captureOverride(target.GetID(), conditionFieldKey(edit), match.OriginPlayer, masterUUID,
			current, incoming)
		if incoming == nil {
			rc.Context.Condition = nil
			// A zeroed default defense is "the master did not edit": drop the carrier
			// resolveRollCheck created, or the close would store JSON where NULL belongs —
			// unless a bias already rolled dice into it, which have to survive a re-bias.
			// No agarrão os dados ficam no turno e a Defesa precisa continuar
			// editável até nas reações que abrem mão da defesa padrão.
			crush := t != nil && t.ActionRef().Attack != nil && t.ActionRef().Attack.Grab != ""
			if rc == target.DefaultDefense && rc.Attempts.IsEmpty() && !crush {
				target.DefaultDefense = nil
			}
		} else {
			// Nenhum dado cai aqui: a edição só conhece o viés do mestre, e a leitura soma
			// sistema, ledger e status. Quem lê com o viés inteiro tira o que falta, uma vez —
			// deriveSpeeds (logo abaixo) para speed e moveSpeed, e a resolução do turno
			// (ResolveTurn, no fim) para os testes que ela lê. Um teste que ninguém lê não
			// ganha dado, e uma ação na fila ganha os seus quando o turno dela abre.
			rc.Context.Condition = &cond
		}
	}
	// Re-derive the speeds so a condition on speed or moveSpeed reads through. target.SystemBias,
	// never a literal 0: the disadvantage of an action→reaction conversion was decided once, at
	// attach, and deriveSpeeds stored it on the action for exactly this moment — passing 0 here
	// would silently erase a reaction's swap-disadvantage the instant the master edited any
	// OTHER condition on it (see Action.SystemBias).
	s.deriveSpeeds(target, target.SystemBias)
	s.deriveSkills(target)
	if t == nil {
		return nil, nil
	}
	ma.SetHappenedAt(time.Now())
	t.AddMasterAction(*ma)
	return s.ResolveTurn(t), nil
}

// editTarget finds what an edit_action names: an action of the open turn (the zero UUID is the
// turn's own action), or — by its ID, with or without a turn open — an action waiting in the
// queue, in which case the turn returned is nil.
func (s *MatchSession) editTarget(id uuid.UUID) (*action.Action, *turn.Turn, error) {
	if id != uuid.Nil {
		if a := s.queuedAction(id); a != nil {
			return a, nil, nil
		}
	}
	t := s.activeRound.CurrentTurn()
	if t == nil || t.GetFinishedAt() != nil {
		return nil, nil, ErrNoActiveTurn
	}
	a, err := s.actionOnTurn(t, id)
	if err != nil {
		return nil, nil, err
	}
	return a, t, nil
}

// queuedAction is the live pointer of a queued action, nil when the queue does not hold it.
func (s *MatchSession) queuedAction(id uuid.UUID) *action.Action {
	for _, a := range s.activeQueue.All() {
		if a.GetID() == id {
			return a
		}
	}
	return nil
}

// IsQueued reports whether an action is still waiting in the queue.
func (s *MatchSession) IsQueued(id uuid.UUID) bool { return s.queuedAction(id) != nil }

// discardEdits undoes everything the master displaced on an action that leaves without reaching
// a close — a queued action cancelled or consumed by a reaction: "the edits go with it" (owner
// decision, 2026-10-12). Each capture holds the original of the field it displaced, so writing
// the originals back leaves the action as its owner declared it, which is what a cancelled
// action is recorded as. The dice a bias made fall stay — they were never the edit.
func (s *MatchSession) discardEdits(a *action.Action) {
	for _, ov := range s.overrides[a.GetID()] {
		restoreOriginal(a, ov)
	}
	s.dropEdits(a.GetID())
}

// restoreOriginal writes one capture's original back onto the action. The field keys are the
// ones captureOverride is called with: conditionFieldKey's "<field>.condition" and
// "skill:<name>.condition", "targetIds", "skills" ("damageSkill" only as an ignored legacy row).
func restoreOriginal(a *action.Action, ov match.OverriddenValue) {
	switch ov.Field {
	case "damageSkill":
		// Linha antiga da troca da perícia do dano (já removida): a Força sempre mede o dano,
		// então não há o que devolver. Ignorada de propósito, para não quebrar o desfazer.
		return
	case "targetIds":
		ids, _ := ov.Original.([]uuid.UUID)
		a.TargetID = append([]uuid.UUID(nil), ids...)
		return
	case "skills":
		skills, _ := ov.Original.([]action.Skill)
		a.Skills = skills
		return
	}
	key, ok := strings.CutSuffix(ov.Field, ".condition")
	if !ok {
		return
	}
	edit := action.ConditionEdit{Field: action.ConditionField(key)}
	if name, isSkill := strings.CutPrefix(key, "skill:"); isSkill {
		edit = action.ConditionEdit{SkillName: name}
	}
	rc, err := resolveRollCheck(a, edit)
	if err != nil {
		return
	}
	if c, ok := ov.Original.(action.RollCondition); ok {
		rc.Context.Condition = &c
	} else {
		rc.Context.Condition = nil
	}
}

// SetEscapeLanding records where the master decided an escape's piece lands IF the escape
// fails, and recomputes. nil clears the choice: a failed escape goes back to staying put.
//
// It can be chosen at any moment while the turn is open, for an escape that is failing now or
// not — the escape can start or stop clearing its test as the master opens other reactions or
// edits a reading. The resolver copies it into the resolution only while the escape FAILS
// (see service.EscapeResult.Landing); an escape that passes goes to its own slot whatever is
// stored here (front-combat-phases.md §6A.5, B13).
//
// This is the same edit surface as ApplyMasterAction and it returns the recomputed resolution
// the same way. The position is a grid cell, like Move.Position.
func (s *MatchSession) SetEscapeLanding(reactionID uuid.UUID, pos *[3]int) (*service.TurnResolution, error) {
	if err := s.CheckEscapeLanding(reactionID, pos); err != nil {
		return nil, err
	}
	t := s.activeRound.CurrentTurn()
	if pos == nil {
		t.ClearEscapeLanding(reactionID)
	} else {
		t.SetEscapeLanding(reactionID, *pos)
	}
	return s.ResolveTurn(t), nil
}

// CheckEscapeLanding is SetEscapeLanding's validation alone, mutating nothing. It exists for
// the edit that carries a condition edit AND a landing: every part of it has to be validated
// before any part lands, or a refused landing would leave the master holding a condition edit
// they were told had failed (the rule ApplyMasterAction already follows for its own parts).
func (s *MatchSession) CheckEscapeLanding(reactionID uuid.UUID, pos *[3]int) error {
	if s.activeRound == nil {
		return ErrNoActiveTurn
	}
	t := s.activeRound.CurrentTurn()
	if t == nil || t.GetFinishedAt() != nil {
		return ErrNoActiveTurn
	}
	r := t.ReactionRef(reactionID)
	if r == nil {
		// The zero UUID is "the turn's own action" everywhere else on edit_action; an action
		// is never an escape.
		if reactionID == uuid.Nil || reactionID == t.ActionRef().GetID() {
			return ErrNotAnEscape
		}
		return ErrActionNotOnTurn
	}
	if !r.ReactionKind.Displaces() {
		return ErrNotAnEscape
	}
	if pos != nil && !cellInGrid(s.grid, *pos) {
		return ErrLandingOutOfGrid
	}
	return nil
}

// cellInGrid reports whether a grid position is a cell of this board. A grid with no
// dimensions yet (nothing synced) has nothing to check against and accepts anything.
//
// Hex positions travel axial (q, r) — see slotKeepingKind in the game package — while the
// grid's Cols/Rows count odd-r OFFSET cells, so the column is q + floor(r/2). It is the same
// bridge the front's isSlotInBounds walks; r is already bounded to be non-negative when the
// division runs, so Go's truncation is the floor.
func cellInGrid(g mapentity.GridShape, pos [3]int) bool {
	if g.Cols <= 0 || g.Rows <= 0 {
		return true
	}
	col, row := pos[0], pos[1]
	if row < 0 || row >= g.Rows {
		return false
	}
	if g.Kind == mapentity.GridKindHex {
		col += row / 2
	}
	return col >= 0 && col < g.Cols
}

// actionOnTurn finds the turn's action or one of its reactions by ID. The zero UUID means the
// turn's own action, which is what a client editing "the action" sends.
func (s *MatchSession) actionOnTurn(t *turn.Turn, id uuid.UUID) (*action.Action, error) {
	a := t.ActionRef()
	if id == uuid.Nil || id == a.GetID() {
		return a, nil
	}
	if r := t.ReactionRef(id); r != nil {
		return r, nil
	}
	return nil, ErrActionNotOnTurn
}

// resolveRollCheck maps an edit's path to the RollCheck it names. A path that names nothing
// present is an error rather than a silent no-op: the master pressed a control describing a
// test they believe exists, and answering silently leaves them believing they changed it.
func resolveRollCheck(a *action.Action, e action.ConditionEdit) (*action.RollCheck, error) {
	if e.SkillName != "" {
		if e.Field != "" {
			return nil, ErrAmbiguousConditionEdit
		}
		for i := range a.Skills {
			if a.Skills[i].SkillName == e.SkillName {
				return &a.Skills[i].RollCheck, nil
			}
		}
		return nil, ErrConditionTargetMissing
	}
	switch e.Field {
	case action.FieldSpeed:
		// A pure move has no actionSpeed to edit; its speed is the moveSpeed.
		if !a.ChargesActionBar() {
			return nil, ErrConditionTargetMissing
		}
		return &a.Speed.RollCheck, nil
	case action.FieldFeint:
		if a.Feint == nil {
			return nil, ErrConditionTargetMissing
		}
		return &a.Speed.RollCheck, nil
	case action.FieldHit:
		if a.Attack == nil {
			return nil, ErrConditionTargetMissing
		}
		return &a.Attack.Hit, nil
	case action.FieldDamage:
		if a.Feint != nil || a.Attack == nil || a.Attack.Grab != "" {
			return nil, ErrConditionTargetMissing
		}
		return &a.Attack.Damage, nil
	case action.FieldDodge:
		if a.Dodge == nil {
			return nil, ErrConditionTargetMissing
		}
		return &a.Dodge.RollCheck, nil
	case action.FieldDefense:
		// Nas reações que conservam a defesa padrão, "defense" edita a
		// DefaultDefense, criada na primeira edição. Uma reação que caiu na
		// corrente (Chain.Skipped) também a usa se ainda puder defender.
		// A Guarda aberta exige rolagem. Uma queda de percepção, por si só,
		// mantém a Defesa passiva.
		// A marca "derruba" do mestre vira Skipped depois da edição. Desfazer
		// precisa encontrar o mesmo portador, por isso a edição usa a
		// DefaultDefense enquanto houver corrente ou o portador já existir.
		// No agarrão o portador também serve à Defesa do corpo, até em "Não fazer nada".
		if a.ReactionKind != "" && (a.ReactionKind.KeepsDefault() || a.DefaultDefense != nil ||
			((a.Chain.Skipped || a.Chain.Tests > 0) && a.ReactionKind != action.ReactNothing)) {
			if a.DefaultDefense == nil {
				a.DefaultDefense = &action.RollCheck{SkillName: enum.Defense.String()}
			}
			return a.DefaultDefense, nil
		}
		if a.Defense == nil {
			return nil, ErrConditionTargetMissing
		}
		return &a.Defense.RollCheck, nil
	case action.FieldRepel:
		if a.Repel == nil {
			return nil, ErrConditionTargetMissing
		}
		return &a.Repel.RollCheck, nil
	case action.FieldMoveSpeed:
		if !a.HasRealMove() || a.Move.Speed == nil {
			return nil, ErrConditionTargetMissing
		}
		return a.Move.Speed, nil
	default:
		return nil, ErrConditionTargetMissing
	}
}

// conditionFieldKey names the audit field a condition edit displaces on. A skill entry is
// named by its skill ("skill:<name>.condition"), never by its position — the master edits by
// meaning, not by index. A fixed check is named by its ConditionField ("hit.condition").
func conditionFieldKey(e action.ConditionEdit) string {
	if e.SkillName != "" {
		return "skill:" + e.SkillName + ".condition"
	}
	return string(e.Field) + ".condition"
}

// applySkillEdit replaces the action's skill list, and it is where the two asymmetric rules of
// combat-engine.md § A edição do mestre live.
//
// ADDING rolls new dice. That is not a re-roll and does not break "the master never re-rolls a
// player's die": it is the FIRST roll of a test that did not exist a moment ago.
//
// REMOVING keeps the dice. They go into removedSkillDice, keyed by action and skill name, and
// a later re-add reads them back. Without that, taking a skill out and putting it back would
// be a free re-roll — the master would only have to dislike a number to be given another one.
//
// Cada entrada ganha o total derivado (deriveSkills: dados, valor, condição do mestre e
// status) antes da captura, para que "tirar e pôr de volta exatamente" compare igual ao
// original capturado. A Evasão faz parte do resultado das reações fechadas.
func (s *MatchSession) applySkillEdit(a *action.Action, want []action.Skill, masterUUID uuid.UUID) {
	if s.removedSkillDice == nil {
		s.removedSkillDice = map[uuid.UUID]map[string]action.RollAttempts{}
	}
	memory := s.removedSkillDice[a.GetID()]
	if memory == nil {
		memory = map[string]action.RollAttempts{}
		s.removedSkillDice[a.GetID()] = memory
	}

	held := make(map[string]action.RollCheck, len(a.Skills))
	for _, prev := range a.Skills {
		// A resolução e a edição de condições leem a primeira ocorrência.
		if _, exists := held[prev.SkillName]; !exists {
			held[prev.SkillName] = prev.RollCheck
		}
	}

	next := make([]action.Skill, 0, len(want))
	for _, sk := range want {
		// A lista muda as perícias. Só uma edição da condição muda o ajuste
		// de uma perícia que continua na reação, inclusive a Evasão.
		if prev, ok := held[sk.SkillName]; ok {
			sk.Attempts, sk.Context.Condition = prev.Attempts, prev.Context.Condition
		} else if !memory[sk.SkillName].IsEmpty() {
			sk.Attempts = memory[sk.SkillName] // put back: same dice as before
			delete(memory, sk.SkillName)
		}
		if sk.RollCheck.SkillName == "" {
			sk.RollCheck.SkillName = sk.SkillName
		}
		next = append(next, sk)
	}
	// Whatever left the list parks its dice, so a re-add is not a re-roll.
	for name, prev := range held {
		stillThere := false
		for _, sk := range next {
			if sk.SkillName == name {
				stillThere = true
				break
			}
		}
		if !stillThere && !prev.Attempts.IsEmpty() {
			memory[name] = prev.Attempts
		}
	}
	// As entradas genuinamente novas tiram os dados agora (a PRIMEIRA rolagem de um teste que
	// não existia); toda a lista ganha o total. Antes da captura: o original capturado tem total,
	// e o next também precisa ter para que a edição de volta compare igual.
	calc := service.RollCalculator{}
	for i := range next {
		if next[i].Attempts.IsEmpty() {
			next[i].Attempts = calc.Roll(s.rules, s.rollSource)
		}
	}
	s.deriveSkillList(a.GetActorID(), next)
	// Captured BEFORE the write, against next — the reconciled list, dice and all — not the
	// raw want the master sent. That is what lets "strip, then put back exactly" compare equal
	// to the captured original and erase the row: a re-add reads the SAME dice back from
	// memory, so incoming here is byte-for-byte what was there before the strip.
	s.captureOverride(a.GetID(), "skills", match.OriginPlayer, masterUUID, a.Skills, next)
	a.Skills = next
}

// captureOverride records the value about to be displaced, once per field, and erases the
// record when an edit puts the original back.
//
// current is what is there right now; incoming is what the master is about to write. Both
// are compared with valuesEqual (reflect.DeepEqual, refined) because the shapes are
// heterogeneous by design (an int, a slice of skills, a set of UUIDs) — the alternative is a
// comparison function per field, which is three places to forget to update.
func (s *MatchSession) captureOverride(
	actionID uuid.UUID, field string, origin match.OverrideOrigin,
	masterUUID uuid.UUID, current, incoming any,
) {
	if s.overrides == nil {
		s.overrides = map[uuid.UUID]map[string]match.OverriddenValue{}
	}
	byField := s.overrides[actionID]
	if byField == nil {
		byField = map[string]match.OverriddenValue{}
		s.overrides[actionID] = byField
	}
	if existing, ok := byField[field]; ok {
		// Back to where it started: nothing was displaced after all. This is what makes a
		// cancel verb unnecessary — cancelling IS editing back.
		if valuesEqual(existing.Original, incoming) {
			delete(byField, field)
		}
		return // one row per field; the intermediate values are neither the player's nor the system's
	}
	if valuesEqual(current, incoming) {
		return // an edit that changes nothing displaces nothing
	}
	byField[field] = match.OverriddenValue{
		ActionID: actionID, Field: field, Origin: origin,
		MasterUUID: masterUUID, At: time.Now(), Original: current,
	}
}

// valuesEqual is reflect.DeepEqual with one refinement: two zero-length slices compare equal
// regardless of nil-ness. DeepEqual's own documented rule is that a nil slice and a non-nil,
// empty slice are UNEQUAL — but "no skills" and "no targets" are the same game state whether
// the field was never touched (nil) or the master explicitly cleared it ({"skills": []} over
// the wire unmarshals to a non-nil, empty *[]ActionSkillPayload, by design — see
// buildEditAction). Without this refinement, clearing an already-empty/nil list would read as
// "changed" and capture a phantom row for an edit that displaced nothing, contradicting the
// very comment this check exists under.
func valuesEqual(a, b any) bool {
	if isEmptySlice(a) && isEmptySlice(b) {
		return true
	}
	return reflect.DeepEqual(a, b)
}

// isEmptySlice reports whether v holds a slice of length 0 — nil or not. A bare literal nil
// (v == nil, no type at all — e.g. an unset RollCondition) is not a slice and answers false,
// so this never reaches past non-slice fields like a flat modifier or a condition.
func isEmptySlice(v any) bool {
	if v == nil {
		return false
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Slice && rv.Len() == 0
}

// turnActions is every action a turn owns: its own, plus each attached reaction. Both can be
// edited, so both can have captures.
func turnActions(t *turn.Turn) []action.Action {
	return append([]action.Action{t.GetAction()}, t.GetReactions()...)
}

// overridesOn são as capturas de a que descrevem um teste que ela tem agora. O golpe que troca
// de forma (repelir ↔ contra-ataque) guarda as edições da outra forma para a volta, e elas não
// são registro de nada enquanto ela não volta. a é uma cópia: resolveRollCheck pode criar o
// portador da Defesa padrão. As perícias ficam, porque tirar uma editada é parte do registro.
func (s *MatchSession) overridesOn(a action.Action) []match.OverriddenValue {
	var out []match.OverriddenValue
	for field, ov := range s.overrides[a.GetID()] {
		key, isCondition := strings.CutSuffix(field, ".condition")
		// A velocidade paga pelo golpe continua valendo depois que ele cai na reação padrão.
		paidSpeed := key == string(action.FieldSpeed) && a.PaidStrike()
		if isCondition && !paidSpeed && !strings.HasPrefix(key, "skill:") {
			if _, err := resolveRollCheck(&a, action.ConditionEdit{Field: action.ConditionField(key)}); err != nil {
				continue
			}
		}
		out = append(out, ov)
	}
	return out
}

// PeekOverridesFor reads the captures belonging to one turn without draining them — for
// tests, and for a master view of what they have displaced so far.
func (s *MatchSession) PeekOverridesFor(t *turn.Turn) []match.OverriddenValue {
	if t == nil {
		return nil
	}
	var out []match.OverriddenValue
	for _, a := range turnActions(t) {
		out = append(out, s.overridesOn(a)...)
	}
	return out
}

// TakeOverridesFor drains the captures belonging to one turn's action and reactions, for the
// close transaction.
//
// Draining, not copying: they are written exactly once, and a turn that has closed cannot be
// edited again. Leaving them behind would mean a later turn's close re-inserting them — which
// the unique constraint would swallow silently, so the bug would only ever show up as rows
// that never appeared.
//
// The removed-skill dice parked for those actions go with them: their only remaining purpose
// was to survive a re-add, and there is nothing left to re-add to.
func (s *MatchSession) TakeOverridesFor(t *turn.Turn) []match.OverriddenValue {
	if t == nil {
		return nil
	}
	var out []match.OverriddenValue
	for _, a := range turnActions(t) {
		id := a.GetID()
		out = append(out, s.overridesOn(a)...)
		delete(s.overrides, id)
		delete(s.removedSkillDice, id)
		// Os dados de uma defesa ficam sob o id do golpe a que responde,
		// inclusive quando esse golpe é um contra-ataque.
		s.forgetChainDice(id)
	}
	// Stable order, so a failing integration test names the same row twice in a row.
	sort.Slice(out, func(i, j int) bool {
		if out[i].ActionID != out[j].ActionID {
			return out[i].ActionID.String() < out[j].ActionID.String()
		}
		return out[i].Field < out[j].Field
	})
	return out
}

// GetCharSheet returns a character's sheet. charID is the sheet UUID — the same ID the
// board pieces carry as CharacterID — not the player UUID.
func (s *MatchSession) GetCharSheet(charID uuid.UUID) (*csSheet.CharacterSheet, error) {
	sheet, ok := s.charSheets[charID]
	if !ok {
		return nil, ErrCharSheetNotFound
	}
	return sheet, nil
}

// AddNPC puts a master-controlled character into a LIVE session — the in-memory half of what
// indexParticipants already does for one NPC row at construction (see its NPC branch). It is
// meant to be called from the WS "add NPC" verb (a later task), which is expected to hold
// r.mu for writing before calling this — the same discipline every other session mutator
// already assumes; AddNPC takes no lock of its own.
//
// The NPC never enters s.participants. That map is keyed by playerUUID and exists to answer
// "is this a genuine participant" for a per-PLAYER authorization check; an NPC has no player,
// so it was never eligible for it at construction either (indexParticipants skips pMap for
// exactly this reason). Leaving it out here keeps PlayerIDs() — and therefore per-player fog
// memory — strictly about players, live NPCs included.
//
// charToPlayer is replaced wholesale (a fresh map holding every existing entry plus the new
// one), never mutated in place. Two room.go readers — publishResolution and
// buildMapFullState/PlayerPiecePositions — call GetCharToPlayer() while holding r.mu.RLock(),
// then keep reading the returned map AFTER releasing that lock. The caller of AddNPC holds
// r.mu for WRITING while this runs, so a reader that already grabbed the map before the write
// started may still be walking it concurrently. Mutating that live map would be a data race —
// Go maps are not safe for concurrent read/write, and the failure mode is a runtime panic, not
// a stale read. Swapping s.charToPlayer to a brand-new map sidesteps that: whoever already
// holds the old reference keeps reading a map nobody writes to again, and only a caller that
// invokes GetCharToPlayer() again after this returns sees the new entry.
func (s *MatchSession) AddNPC(sheetUUID uuid.UUID, sheet *csSheet.CharacterSheet, masterUUID uuid.UUID) error {
	if sheetUUID == uuid.Nil || sheet == nil || masterUUID == uuid.Nil {
		return ErrInvalidNPC
	}
	// statuses, not charSheets: statuses is what every other "does this character already
	// exist" check in this file reads (CharacterIDs, BarState, recordActed, ...), and it is
	// keyed exactly like charSheets — one entry per combat participant, NPCs included.
	if _, exists := s.statuses[sheetUUID]; exists {
		return ErrCharacterAlreadyInSession
	}

	if s.charSheets == nil {
		s.charSheets = make(map[uuid.UUID]*csSheet.CharacterSheet)
	}
	if s.statuses == nil {
		s.statuses = make(map[uuid.UUID]*match.CharacterStatus)
	}
	s.charSheets[sheetUUID] = sheet
	s.statuses[sheetUUID] = match.NewCharacterStatus()

	next := make(map[string]uuid.UUID, len(s.charToPlayer)+1)
	for k, v := range s.charToPlayer {
		next[k] = v
	}
	next[sheetUUID.String()] = masterUUID
	s.charToPlayer = next

	return nil
}

// GetCharacterStatus returns a character's live combat state. The pointer is the
// session's own, so mutating it is a write to session state: callers must hold room.mu
// for writing, not just RLock, even though this method only reads the map.
func (s *MatchSession) GetCharacterStatus(charID uuid.UUID) (*match.CharacterStatus, error) {
	status, ok := s.statuses[charID]
	if !ok {
		return nil, ErrCharacterStatusNotFound
	}
	return status, nil
}

// TurnTransition is what one act of the master's baton produces: the turn that closed, the
// turn that opened, the resolution of each, and whatever the closing actually applied.
//
// It is a struct rather than several return values because the two operations that produce
// it — open the next action, pull one out of order — are the same shape, and opening a
// reaction will join the list.
type TurnTransition struct {
	Closed           *turn.Turn
	Opened           *turn.Turn
	ClosedResolution *service.TurnResolution
	OpenedResolution *service.TurnResolution
	// Damaged is what the close actually wrote to a sheet. Empty on the first transition of
	// a round, when nothing closed.
	Damaged []DamagedCharacter
	// Deaths são as aplicações do Morto que este fechamento fez: uma por personagem que o dano
	// aplicado deixou abaixo do mínimo do HP e que ainda não estava morto (death.go). O evento de
	// cada uma (ChangeApplied) sai só com a mudança; a sala o carimba e o grava com o turno.
	Deaths []statuseffect.Write
	// OpenedChain é o que a corrente da ação aberta fez ao acontecer (chain_happen.go): a Guarda
	// aberta posta, a corrente a anunciar e os testes contra a finta que passaram. Se
	// OpenedChain.Chains traz a ação, a peça dela não anda quando Chain.MoveSkipped.
	OpenedChain ChainHappening
	// ClosedChains é o mesmo para as reações do turno que fechou e que ninguém abriu: a corrente
	// delas acontece no fechamento, antes da resolução final.
	ClosedChains ChainHappening
	// DeathDrops são as ações da fila que os mortos deste fechamento tinham e que o Morto tirou,
	// em ordem — a sala as grava como canceladas pelo mestre, como as de qualquer status.
	DeathDrops []StatusDrop
	// Stuns são as gravações do Atordoado que o atordoamento depois do dano deste fechamento pôs
	// (ChangeApplied) ou somou num existente (ChangeEdited), uma por alvo vivo que falhou. Como as
	// do Morto, a sala carimba o evento e grava com o turno.
	Stuns []statuseffect.Write
	// StunTests são os testes automáticos de Tenacidade contra o dano final deste fechamento, um
	// por alvo vivo com dano final > 0, passou ou não (Origin = a ação do golpe, Cause "hit",
	// Against = o Atordoado criado ou somado, nil quando passou). Sem leitores: a sala os fixa.
	StunTests []*skilltest.Check
	// StunDrops são as ações da fila que o Atordoado tirou (o mesmo caminho de qualquer status);
	// a sala as grava como canceladas pelo mestre, como as DeathDrops.
	StunDrops []StatusDrop
	// Restraints e RestraintDrops registram o Preso do agarrão e o que ele tirou da fila.
	Restraints     []statuseffect.Write
	RestraintDrops []StatusDrop
	// NoActionCanPay reports that no action in the queue can still pay its price — none passes
	// the gate that applies to it — which is what ends a Race round. It is not an error: the
	// actions still queued keep the roll they already made and belong to the next round. The
	// caller closes the round. (Not "exhaustion": that word is reserved for the real mechanic.)
	NoActionCanPay bool
	// LedgerChanged são os personagens cujas mecânicas do fluxo disputado (o bônus do repelir, a
	// penalidade do aparar, a reserva da esquiva fechada) nasceram, foram gastas ou caíram neste
	// comando, sem repetição: a sala descreve de novo as ações deles na fila, cuja velocidade
	// mudou (TakeLedgerChanged).
	LedgerChanged []uuid.UUID
}

// DamagedCharacter is one applied HP change. The caller persists it — the session holds
// the live sheet, the gateway holds the row. Delta is the natural sign: NewHP minus the HP
// before, so negative when the character lost HP.
type DamagedCharacter struct {
	CharacterID uuid.UUID
	Sheet       *csSheet.CharacterSheet
	Delta       int
	NewHP       int
}

// BarState implements service.BarStateSource: the carry that crossed into this round, and the
// speeds that have already acted on that bar. An unknown character reads as an empty bar
// rather than failing the whole scheduling pass.
func (s *MatchSession) BarState(charID uuid.UUID, bar action.Bar) (float64, []int) {
	status, ok := s.statuses[charID]
	if !ok {
		return 0, nil
	}
	b := status.BarFor(bar)
	return b.Balance, b.Speeds
}

// OrderAdjustment recupera a parte das velocidades já abertas que só entra na ordem.
func (s *MatchSession) OrderAdjustment(id uuid.UUID, bar action.Bar) int {
	if status := s.statuses[id]; status != nil {
		return status.BarFor(bar).OrderAdjustment
	}
	return 0
}

// PublicBarState protege a passiva de quem não declarou e as velocidades
// das reações até a abertura delas ou o fechamento do turno. A economia usa BarState.
func (s *MatchSession) PublicBarState(charID uuid.UUID, bar action.Bar) (float64, []int) {
	status, ok := s.statuses[charID]
	if !ok {
		return 0, nil
	}
	b := status.BarFor(bar)
	return b.PublicBalance(), b.PublicSpeeds()
}

// RoundPrices returns the frozen price of each bar that has priced this round. Read by the
// delivery layer to publish the general bar.
// RoundTurnCount is how many turns opened in the active round.
func (s *MatchSession) RoundTurnCount() int {
	return s.activeRound.TurnCount()
}

func (s *MatchSession) RoundPrices() map[action.Bar]int {
	out := map[action.Bar]int{}
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		if p, frozen := s.activeRound.Price(bar); frozen {
			out[bar] = p
		}
	}
	return out
}

// CharacterIDs returns every character the session holds combat state for, NPCs included.
func (s *MatchSession) CharacterIDs() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(s.statuses))
	for id := range s.statuses {
		out = append(out, id)
	}
	return out
}

// scheduleInput assembles what one scheduling decision reads.
func (s *MatchSession) scheduleInput() service.ScheduleInput {
	return service.ScheduleInput{Queue: &s.activeQueue, Round: s.activeRound, Bars: s,
		Unstarted: s.activeRound.GetMode() == enum.Race && s.activeRound.TurnCount() == 0,
		Feints:    s.scheduleFeints(), NewProjection: s.newQueueProjection}
}

func (s *MatchSession) OpenNextAction() (*TurnTransition, error) {
	tr, err := s.openNextAction()
	if err == nil {
		// Só o comando que deu certo entrega o conjunto; o que falha o deixa para o próximo.
		tr.LedgerChanged = s.TakeLedgerChanged()
	}
	return tr, err
}

func (s *MatchSession) openNextAction() (*TurnTransition, error) {
	// Sem relógio definido nada abre: recusa antes de qualquer mutação.
	if !s.clock.IsSet() {
		return &TurnTransition{}, clock.ErrNotSet
	}
	// O turno aberto fecha ANTES de escolher: o que o fechamento aplica muda a fila — o bônus do
	// repelir que nasce nele já pesa na velocidade da ação que espera (closeOpenTurn re-deriva), e
	// a ação de quem morreu já saiu. Escolher antes deixaria o bônus para depois da escolha.
	tr := s.closeOpenTurn()

	if s.activeRound.GetMode() != enum.Race {
		// Free has no price, no average and no carry-over; the rolled speed is the order and
		// nothing gates. An empty queue is still an error there, as it always was.
		opened, err := s.roundOrch.NextAction(s.activeRound, &s.activeQueue)
		if err != nil {
			return tr, err
		}
		s.stampOpened(opened)
		s.spendOwnAct(opened.ActionRef())
		s.seatDefaultReactions(opened)
		tr.Opened = opened
		tr.OpenedChain = s.happenOpenedAction(opened.ActionRef())
		tr.OpenedResolution = s.resolveOpening(opened)
		return tr, nil
	}

	// O preço em que cada barra VAI congelar é medido agora, depois de o turno aberto fechar e
	// antes de qualquer ação sair da fila, para a que vai abrir ainda contar no mínimo. Ele só
	// CONGELA quando uma ação abre de fato (spec 2026-11-04 D7): um comando que falha antes não
	// pode vazar preço. O portão é medido contra ele por in.Provisional, que escolhe exatamente
	// como se já estivesse congelado.
	in := s.scheduleInput()
	prov := s.scheduler.ProvisionalPrices(in)
	in.Provisional = prov
	next := s.scheduler.SelectNext(in)
	if next == nil {
		// No action in the queue can still pay its price. The round is over — the caller closes it.
		// If turns already opened in it, the round is closing with a price: bars that priced
		// only through this last look must still settle. With no turn opened there is no public
		// price to leak, so nothing freezes.
		if s.activeRound.TurnCount() > 0 {
			s.captureFeintBars(nil)
			s.scheduler.FreezeAt(s.activeRound, prov)
		}
		tr.NoActionCanPay = true
		return tr, nil
	}

	// PullAction is reused deliberately: once the scheduler has chosen, "open the next one"
	// and "pull this one out of order" are the same operation. The master's explicit
	// pull_action stays ungated on purpose — anticipating an action is their prerogative.
	priority, _ := s.scheduler.Priority(in, next)
	opened, err := s.roundOrch.PullAction(s.activeRound, &s.activeQueue, next.GetID())
	if err != nil {
		return tr, err
	}
	s.captureFeintBars(opened.ActionRef())
	s.scheduler.FreezeAt(s.activeRound, prov)
	s.openFeintLink(opened.ActionRef(), priority)
	s.recordActed(next)
	s.stampOpened(opened)
	s.spendOwnAct(opened.ActionRef())
	s.seatDefaultReactions(opened)
	tr.Opened = opened
	tr.OpenedChain = s.happenOpenedAction(opened.ActionRef())
	tr.OpenedResolution = s.resolveOpening(opened)
	return tr, nil
}

// recordActed appends an action's speed to EVERY bar it was paid from, at the moment it opens.
//
// Every bar, because a combined action charges both: an investida costs a movement and a blow,
// and both averages move because of it.
//
// On OPEN, never on enqueue: ResourceBar.Speeds means "the speeds that acted", and that is
// what makes an action which never reached the price roll over to the next round untouched.
//
// And only in Race, because Race is the only regime with an economy. Free freezes no price
// (ProvisionalPrices is nil, so nothing freezes) and settleBars skips every bar that never
// priced, so a speed recorded under Free would be charged by nothing and reset by nothing. It
// would survive the moment the master switches the round to Race and make BarEconomy.IsEligible
// read the character as having already acted, denying their FIRST action of the disputed round.
// Keeping the gate here rather than at the call site closes it for both callers at once:
// OpenNextAction only reaches this in Race already, PullAction is ungated by design.
func (s *MatchSession) recordActed(a *action.Action) {
	if s.activeRound.GetMode() != enum.Race {
		return
	}
	status, ok := s.statuses[a.GetActorID()]
	if !ok {
		return
	}
	for _, bar := range a.Bars() {
		status.BarFor(bar).RecordPayment(a.SpeedOn(bar), a.BarSpeed(bar), uuid.Nil)
	}
}

func (s *MatchSession) PullAction(id uuid.UUID) (*TurnTransition, error) {
	tr, err := s.pullAction(id)
	if err == nil {
		// Só o comando que deu certo entrega o conjunto; o que falha o deixa para o próximo.
		tr.LedgerChanged = s.TakeLedgerChanged()
	}
	return tr, err
}

func (s *MatchSession) pullAction(id uuid.UUID) (*TurnTransition, error) {
	if !s.clock.IsSet() {
		return &TurnTransition{}, clock.ErrNotSet
	}
	// Um movimento empilhado num pendente é recusado antes de qualquer coisa (D4): nenhum turno
	// fecha e nenhum preço congela. Puxar fora de ordem é prerrogativa do mestre; puxar o segundo
	// movimento antes do primeiro não é fora de ordem, é impossível.
	if link := s.scheduleFeints()[id]; link.PendingOrigin != uuid.Nil {
		return &TurnTransition{}, errtext.Sentence("Abra primeiro a finta que antecede esta ação.")
	}
	a := s.queuedAction(id)
	if a == nil {
		return &TurnTransition{}, service.ErrActionNotFound
	}
	if a.IsBlockedIn(s.activeQueue.All()) {
		return &TurnTransition{}, ErrStackedOnPending
	}
	// Fecha antes de medir o preço, pela mesma razão do OpenNextAction: o que o fechamento aplica
	// (o bônus que nasce, a ação de quem morreu) muda a fila. O preço provisório continua medido
	// antes de a puxada sair da fila, para ela contar no mínimo.
	tr := s.closeOpenTurn()
	// A ação era válida. Se o próprio fechamento a cancelou, só há o turno
	// fechado e suas consequências para anunciar. A rodada continua.
	a = s.queuedAction(id)
	if a == nil {
		return tr, nil
	}
	in := s.scheduleInput()
	prov := s.scheduler.ProvisionalPrices(in)
	in.Provisional = prov
	priority, _ := s.scheduler.Priority(in, a)
	opened, err := s.roundOrch.PullAction(s.activeRound, &s.activeQueue, id)
	if err != nil {
		return tr, err
	}
	s.captureFeintBars(opened.ActionRef())
	s.scheduler.FreezeAt(s.activeRound, prov)
	s.openFeintLink(opened.ActionRef(), priority)
	s.recordActed(opened.ActionRef())
	s.stampOpened(opened)
	s.spendOwnAct(opened.ActionRef())
	s.seatDefaultReactions(opened)
	tr.Opened = opened
	tr.OpenedChain = s.happenOpenedAction(opened.ActionRef())
	tr.OpenedResolution = s.resolveOpening(opened)
	return tr, nil
}

// seatDefaultReactions gives every character the turn's attack names the default reaction —
// reflex dodge, then the default defense — until they answer with one of their own (owner
// decision, 2026-10-12). The passives used to be what the engine applied when nothing was
// there; now they are a real reaction, so the master edits them like any other and the history
// records them like any other.
//
// It is a sync, not a one-shot: it runs when the turn opens and again whenever the master edits
// the targets. A character the attack names and that has no reaction yet is seated; a SEATED
// reaction whose character the attack no longer names leaves, with the master's edits on it. A
// reaction a player sent is never touched here.
//
// No die falls: a default reaction reads its tests at the dice set's base value, and rolls only
// if a bias on one is read (ResolveTurn → DiceShort). Only an attack
// collides with its targets, so an action without one seats nothing.
//
// O que senta segue os status do alvo (seatedReactionFor): sem poder reagir, ou sem as duas
// passivas, um nothing; sem uma delas, a padrão marcada sem ela.
func (s *MatchSession) seatDefaultReactions(t *turn.Turn) {
	if t == nil || t.GetFinishedAt() != nil {
		return
	}
	a := t.GetAction()
	named := make(map[uuid.UUID]bool, len(a.TargetID))
	if a.Attack != nil {
		for _, id := range a.TargetID {
			if s.CategorizeTarget(id) == service.TargetKindCharacter {
				named[id] = true
			}
		}
	}
	for _, r := range t.GetReactions() {
		if r.ReactToID == a.GetID() && t.IsSeated(r.GetID()) && !named[r.GetActorID()] {
			// O alvo pode voltar: os testes que o mestre pôs na reação saem com os dados guardados.
			s.parkChainTests(&r)
			t.Unseat(r.GetID())
			s.dropEdits(r.GetID())
			s.noteAnchorMove(t.GetID(), r.GetID(), a.GetID())
		}
	}
	answered := make(map[uuid.UUID]bool, len(named))
	for _, r := range t.GetReactions() {
		if r.ReactToID == a.GetID() {
			answered[r.GetActorID()] = true
		}
	}
	for _, id := range a.TargetID {
		if !named[id] || answered[id] {
			continue
		}
		answered[id] = true
		t.Seat(s.seatedReactionFor(id, a.GetID()))
	}
}

// newDefaultReaction is the shape of a default reaction: a dodge read on Reflex and nothing
// else — the default defense needs no component (it stands behind the dodge, and its carrier
// for the master's condition, Action.DefaultDefense, is created on the first edit).
func newDefaultReaction(actorID, reactToID uuid.UUID) *action.Action {
	r := action.NewAction(
		actorID, nil, reactToID, nil, action.ActionSpeed{},
		nil, nil, nil, nil,
		&action.Dodge{RollCheck: action.RollCheck{SkillName: enum.Reflex.String()}},
		nil, nil,
	)
	r.ReactionKind = action.ReactDefault
	return r
}

// dropEdits forgets everything the master displaced on one action — the captures and the dice
// a removed skill parked — for an action that leaves without ever reaching a close: a seated
// reaction replaced or unseated, a queued action cancelled or consumed (discardEdits).
//
// A corrente de testes da ação segue o mesmo caminho: sai da sessão junto (dropChain). Todo
// caminho que tira ação da fila ou reação do turno sem fechamento passa por aqui — cancelar,
// consumir, status/morte (consumeFromQueue→discardEdits), reação trocada, sentada tirada e
// desentada (ReplaceSeated, Unseat, DropUnopened). A saída por status guarda a corrente no retrato
// (StatusDrop, ReactionDrop) e o desfazer a devolve com os mesmos dados.
func (s *MatchSession) dropEdits(id uuid.UUID) {
	delete(s.hiddenAttackPolicies, id)
	delete(s.overrides, id)
	delete(s.removedSkillDice, id)
	s.forgetChainDice(id)
	s.dropChain(id)
}

// closeOpenTurn ends the turn currently under the baton, resolves it one last time and
// applies what that resolution says. Both ways of opening the next turn go through it, so
// the damage lands in exactly one place.
func (s *MatchSession) closeOpenTurn() *TurnTransition {
	tr := &TurnTransition{}
	if !s.activeRound.HasOpenTurn() {
		return tr
	}
	// Only the open turn's reactions can still be secret, and the turn closing makes them public.
	for _, status := range s.statuses {
		status.BarFor(action.BarAction).RevealAll()
		status.BarFor(action.BarMove).RevealAll()
	}
	// O tabuleiro pode ter mudado depois da última previsão. Os testes
	// ainda não abertos só podem ter efeitos se o golpe continuar ativo.
	s.walkTurnChains(s.activeRound.CurrentTurn())
	tr.Closed = s.roundOrch.CloseTurn(s.activeRound, time.Now())
	s.clock.RaiseLimit(clock.LimitTurn, s.now())
	// A corrente da reação que ninguém abriu acontece agora, antes da resolução final.
	tr.ClosedChains = s.happenClosingChains(tr.Closed)
	tr.ClosedResolution = s.ResolveTurn(tr.Closed)
	s.interactionsAtOpen = nil
	s.dropIdleDefenses(tr.Closed)
	s.strikes = nil
	s.surprises = nil
	s.openAmbush = nil
	s.closeHiddenAttacks(tr.Closed)
	s.settleFeint()
	var earned []uuid.UUID
	tr.Damaged, earned = s.applyResolution(tr.ClosedResolution)
	// O que os atos do turno gastaram já foi lido pela resolução final: nenhum ato aberto sobra.
	s.spent = nil
	// O Morto entra antes de o próximo turno abrir: a fila já não tem a ação do morto, e a
	// reação sentada para ele num ataque novo é um nothing.
	now := s.now().Truncate(time.Microsecond)
	// O turno já fechou: nenhuma reação a trocar.
	tr.Deaths, tr.DeathDrops, _ = s.applyDeaths(tr.Damaged, now)
	// O atordoamento depois do dano (E10), depois do Morto: quem morreu no golpe não fica Atordoado.
	tr.Stuns, tr.StunTests, tr.StunDrops = s.applyStuns(tr.Closed, tr.ClosedResolution, now)
	tr.Restraints, tr.RestraintDrops = s.applyGrab(tr.Closed.ActionRef().GetActorID(), tr.ClosedResolution, now)
	// O que era só deste turno morre com ele. Vem DEPOIS do applyResolution, para um modificador
	// que devia contar neste turno ter contado, e ANTES da re-derivação abaixo, para nenhuma
	// velocidade da fila levar uma entrada que já morreu.
	s.advanceLedgers()
	// O que nasceu neste fechamento já pesa nas ações que esperam na fila: a escolha seguinte
	// (OpenNextAction/PullAction fecham antes de escolher) lê a velocidade com o bônus.
	for _, id := range earned {
		s.noteLedgerChanged(id)
		s.rederiveQueuedSpeeds(id)
	}
	return tr
}

// advanceLedgers tira, do ledger de cada personagem, o que era só do turno que acabou de fechar
// (LifetimeEndOfTurn). As mecânicas do fluxo disputado não são do relógio da partida: o turno de
// outro personagem não as toca (duel_modifiers.go).
func (s *MatchSession) advanceLedgers() {
	for _, status := range s.statuses {
		status.AdvanceTurn()
	}
}

// A sala aplica a interação uma vez, na abertura. Guardamos só o que ela fez
// (inclusive as tentativas sem efeito). O dano continua sujeito às edições do mestre.
func (s *MatchSession) resolveOpening(t *turn.Turn) *service.TurnResolution {
	res := s.ResolveTurn(t)
	if t.ActionRef().Interact != nil {
		s.interactionsAtOpen = make([]service.WallResult, 0, len(res.WallResults))
		for _, wr := range res.WallResults {
			if wr.Kind == service.WallResultKindInteract {
				s.interactionsAtOpen = append(s.interactionsAtOpen, wr)
			}
		}
	}
	return res
}

// ResolveTurn computes the resolution snapshot for t. It never touches a sheet.
// The master reads it as a projection, over and over, as reactions land.
//
// A única coisa que ele escreve são dados: um teste que a resolução leu com menos dados do
// que o viés pede (TurnResolution.DiceShort) ganha os que faltam, uma vez, e o turno é
// resolvido de novo (drawShortDice, dice.go). Os dados ficam nas ações do turno, então
// resolver de novo sem nada mudar não tira nenhum.
func (s *MatchSession) ResolveTurn(t *turn.Turn) *service.TurnResolution {
	if t == nil {
		return nil
	}
	// As correntes andam antes de o turno ser lido: o efeito delas na ação é o que o resolvedor lê.
	s.walkTurnChains(t)
	res := s.resolveOnce(t)
	// A esquiva pode liberar a Defesa do alvo, que libera a Defesa do atacante
	// e por fim a Tenacidade. Cada teste recebe todos os dados de uma vez.
	drawn := make(map[service.DiceRef]bool)
	for len(res.DiceShort) > 0 {
		for _, ds := range res.DiceShort {
			if drawn[ds.Ref] {
				log.Printf("matchsession: turno %s voltou a pedir dados para o mesmo teste: %+v", t.GetID(), ds)
				return res
			}
			drawn[ds.Ref] = true
		}
		s.drawShortDice(t, res.DiceShort)
		res = s.resolveOnce(t)
	}
	return res
}

// PeekTurnResolution é a resolução de t para quem só lê (sob r.mu.RLock): uma passada pura,
// que nunca tira dado e não anda as correntes de testes (só ResolveTurn e os comandos que mudam o
// que elas leem o fazem: a corrente lida aqui é a da última escrita). Quem muda um viés resolve sob a trava de escrita (ResolveTurn), então
// aqui não deve faltar nada; se faltar, é um defeito do chamador que mudou o turno sem
// resolvê-lo — vai ao log, e a leitura sai com os dados que existem.
func (s *MatchSession) PeekTurnResolution(t *turn.Turn) *service.TurnResolution {
	if t == nil {
		return nil
	}
	res := s.resolveOnce(t)
	if len(res.DiceShort) > 0 {
		log.Printf("matchsession: leitura do turno %s sem dados que ninguém tirou (faltou resolver sob a trava de escrita): %+v", t.GetID(), res.DiceShort)
	}
	return res
}

// resolveOnce é uma passada pura do resolvedor sobre t.
func (s *MatchSession) resolveOnce(t *turn.Turn) *service.TurnResolution {
	return s.turnResolver.Resolve(service.ResolveInput{
		FreeRound: s.activeRound.GetMode() == enum.Free,
		Turn:      t,
		Sheets:    s.charSheets,
		Statuses:  s.statuses,
		// O que cada reação enviada gastou: ela continua lendo isso (a reserva da esquiva
		// fechada que uma fuga gastou ainda pesa na esquiva dela). Lido, nunca escrito.
		ActLedgers:         s.spent,
		Targets:            s,
		InteractionsAtOpen: s.interactionsAtOpen,
		Rules:              s.rules,
		Weapons:            s.weapons,
		// Lido, nunca escrito: a resolução roda sob a trava da sala (ResolveTurn na de escrita,
		// PeekTurnResolution na de leitura), e quem muda um efeito segura a de escrita.
		Effects:        s.statusEffects,
		DefenseEffects: s.defenseEffects,
	})
}

// applyResolution writes a resolution's effective damage to the target sheets, once, and — in
// the same place, for the same reason — writes what each target's reaction earned into their
// own ledger.
//
// This is the moment the dry run stops being a dry run. Everything before it recalculated
// freely — every master edit, every colliding reaction — precisely because nothing had been
// applied. A payout written on every recomputation would multiply the same reserve or bonus
// each time the master edited a reaction; writing it here, once, is what the damage already
// relied on. Called only from the turn-closing path.
//
// earned são os personagens que ganharam alguma coisa no ledger, sem repetição. Cada ganho é
// anotado com quantos turnos o round já tinha (AddEarned): o fechamento do round só o cobra se
// houve turno depois.
func (s *MatchSession) applyResolution(res *service.TurnResolution) (out []DamagedCharacter, earned []uuid.UUID) {
	if res == nil {
		return nil, nil
	}
	// A próxima ação pode abrir neste mesmo comando. Ela já encontra a parede
	// danificada ou destruída. A interação, por sua vez, caiu na abertura.
	for _, wr := range res.WallResults {
		if wr.Kind == service.WallResultKindAttack && wr.Failure == "" {
			s.UpdateWall(wr.UpdatedWall)
		}
	}
	// Um único desconto por ficha, na ordem em que ela sofreu o primeiro dano.
	damage := make(map[uuid.UUID]int)
	var order []uuid.UUID
	add := func(id uuid.UUID, n int) {
		if n <= 0 {
			return
		}
		if _, seen := damage[id]; !seen {
			order = append(order, id)
		}
		damage[id] += n
	}
	settle := func(cr service.CharacterResult) {
		add(cr.TargetID, cr.EffectiveDamage)
		// Payouts is read straight off the CharacterResult, by its own TargetID — Task 10's
		// first cut kept a second, resolution-level list of the same data (TurnResolution.
		// Payouts / CharacterPayout), which was exactly flatMap(CharacterResults, .Payouts):
		// two lists that could disagree the moment someone edited one and not the other.
		// Removed; this is the only place a payout is written, same as the damage above.
		status, ok := s.statuses[cr.TargetID]
		if !ok || status == nil {
			return
		}
		for _, m := range cr.Payouts {
			status.Ledger.AddEarned(m, s.activeRound.TurnCount())
			s.feintHistory.record(waitChange{actor: cr.TargetID, earned: &m, turns: s.activeRound.TurnCount()})
			if visible := s.publicLedgers[cr.TargetID]; visible != nil {
				visible.AddEarned(m, s.activeRound.TurnCount())
			}
		}
		if len(cr.Payouts) > 0 && !slices.Contains(earned, cr.TargetID) {
			earned = append(earned, cr.TargetID)
		}
	}
	for _, cr := range res.CharacterResults {
		settle(cr)
	}
	if ret := res.Return; ret != nil {
		add(ret.ActorID, ret.Final)
	}
	for _, counter := range res.Counterattacks {
		settle(counter.Result)
		if ret := counter.Return; ret != nil {
			add(ret.ActorID, ret.Final)
		}
	}
	for _, id := range order {
		if dc, ok := s.applyDamage(service.CharacterResult{TargetID: id, EffectiveDamage: damage[id]}); ok {
			out = append(out, dc)
		}
	}
	return out, earned
}

// applyDamage writes one CharacterResult's effective damage to its target sheet. ok is false
// when there is nothing to apply — no damage, no sheet, or no health bar — so the caller does
// not have to repeat that guard.
func (s *MatchSession) applyDamage(cr service.CharacterResult) (DamagedCharacter, bool) {
	if cr.EffectiveDamage <= 0 {
		return DamagedCharacter{}, false
	}
	sheet, ok := s.charSheets[cr.TargetID]
	if !ok || sheet == nil {
		return DamagedCharacter{}, false
	}
	bar, ok := sheet.GetAllStatusBar()[enum.Health]
	if !ok {
		return DamagedCharacter{}, false
	}
	newHP := bar.DecreaseAt(cr.EffectiveDamage)
	s.statusVersion++
	return DamagedCharacter{
		CharacterID: cr.TargetID,
		Sheet:       sheet,
		Delta:       -cr.EffectiveDamage,
		NewHP:       newHP,
	}, true
}

// AttachReaction validates that the caller may answer this attack, then attaches the reaction
// to the open turn and re-resolves it.
//
// Two axes, exactly as EnqueueAction: authorization is a per-PLAYER question and combat is a
// per-CHARACTER one, bridged by charToPlayer. On top of that, a reaction has a third
// constraint an action does not — only someone the attack is AIMED AT may answer it.
func (s *MatchSession) AttachReaction(playerUUID uuid.UUID, r *action.Action) (*service.TurnResolution, error) {
	res, _, err := s.AttachReactionWithCancels(playerUUID, r)
	return res, err
}

// AttachReactionWithCancels é AttachReaction respondendo também os movimentos que a reação
// cancelou em cascata (spec 2026-11-06 D6): os empilhados sobre o que ela consumiu, quando ela não
// vai para onde aquele movimento ia. Em ordem de cadeia; vazio quando nada caiu. A Room grava cada
// um como um cancelamento pedido e manda um action_cancelled por action.
func (s *MatchSession) AttachReactionWithCancels(playerUUID uuid.UUID, r *action.Action) (*service.TurnResolution, []*action.Action, error) {
	return s.AttachReactionWithChain(playerUUID, r, nil)
}

// AttachReactionWithChain é AttachReactionWithCancels com a corrente de testes que o jogador
// mandou junto (chain.go): os testes vêm antes da reação. spec nil = sem corrente.
func (s *MatchSession) AttachReactionWithChain(playerUUID uuid.UUID, r *action.Action, spec *ChainSpec) (*service.TurnResolution, []*action.Action, error) {
	owner, ok := s.charToPlayer[r.GetActorID().String()]
	if !ok || owner != playerUUID {
		return nil, nil, ErrReactionActorMismatch
	}
	if r.Stealth || r.Search != "" {
		return nil, nil, skillTestInvalid("A tentativa deve entrar pela fila.")
	}
	t := s.activeRound.CurrentTurn()
	if t == nil {
		return nil, nil, service.ErrNoCurrentTurn
	}
	// Round.CurrentTurn() returns the LAST turn regardless of finishedAt — before Phase 5's
	// close_turn, a turn only ever closed INSIDE OpenNextAction/PullAction, which opened the
	// next turn in the same critical section, so a stale reaction was always caught by the
	// ReactToID mismatch below instead. close_turn makes "the previous turn is closed and
	// nothing is open" a state the master sits in on purpose, so that mismatch is no longer
	// guaranteed — this has to be its own check, and it has to run before anything is charged,
	// exactly as OpenReaction already refuses it.
	if t.GetFinishedAt() != nil {
		return nil, nil, ErrTurnAlreadyClosed
	}
	// Validar o pai antes de consultar a fila ou rolar qualquer dado.
	parent := service.ReactionParent(t, r)
	if parent == nil || !s.activeParent(t, r.ReactToID) {
		return nil, nil, service.ErrReactionNotCompatible
	}
	act := *parent
	// O alvo da finta de movimento só faz a leitura. Permitir uma
	// reação aqui revelaria o blefe até a quem não o percebeu.
	if (act.Feint != nil && act.Attack == nil) || !slices.Contains(act.TargetID, r.GetActorID()) {
		return nil, nil, ErrReactorNotTargeted
	}
	if err := s.surpriseRefusal(r, spec); err != nil {
		return nil, nil, err
	}
	if r.Feint != nil {
		return nil, nil, errtext.Sentence("A finta só pode ser declarada como ação.")
	}
	if r.ReleaseEffectID != nil {
		return nil, nil, chainInvalid(releaseOnly)
	}
	if r.Attack != nil && r.Attack.Grab != "" {
		return nil, nil, errtext.Sentence("Agarrar exige uma ação.")
	}
	grab := act.Attack != nil && act.Attack.Grab != ""
	if grab && r.ReactionKind != action.ReactNothing && !r.ReactionKind.IsPassive() {
		if r.GrabResistance != enum.Force.String() && r.GrabResistance != enum.Sneak.String() {
			return nil, nil, errtext.Sentence("Escolha Forçar ou Deslizar para resistir ao agarrão.")
		}
	} else if r.GrabResistance != "" {
		return nil, nil, errtext.Sentence("Só uma reação ativa a um agarrão permite escolher a resistência.")
	}
	// One reaction per character per action, refused before a die falls or a bar is charged —
	// the same "validate before mutating" rule as the checks above. A second one was accepted,
	// charged and then silently skipped by the chain (buildChainOrder counts a character once).
	//
	// The default reaction the engine seated for this character is NOT an answer: it is what
	// stands until they give one, and what they send replaces it.
	seated := t.SeatedForParent(r.GetActorID(), r.ReactToID)
	var seatedID uuid.UUID
	if seated != nil {
		seatedID = seated.GetID()
	}
	for _, existing := range t.GetReactions() {
		if existing.GetActorID() != r.GetActorID() || existing.GetID() == seatedID {
			continue
		}
		if r.ReactionKind.Displaces() && existing.ReactionKind.Displaces() && existing.ReactToID != r.ReactToID {
			return nil, nil, errtext.Sentence("Só é possível escapar uma vez por turno.")
		}
		if existing.ReactToID == r.ReactToID {
			return nil, nil, ErrReactorAlreadyReacted
		}
	}
	// Os status do reator, pela mesma regra de validar antes de mutar: nada é cobrado nem
	// consumido de uma reação que eles proíbem. As passivas que sobram ficam marcadas nela.
	if err := s.StatusRefusal(r); err != nil {
		return nil, nil, err
	}
	if err := s.validateStrike(&act, r); err != nil {
		return nil, nil, err
	}
	// A corrente é validada com o resto, antes de qualquer dado cair ou barra ser cobrada.
	inherited := 0
	if c := s.chains[seatedID]; c != nil {
		inherited = len(c.Tests)
	}
	// Selecionar uma vez, antes de rolar. A Carga compatível também ocupa
	// uma vaga enquanto fica guardada no repelir.
	pending := s.pendingFor(r)
	reserved := inherited
	if isStrikeReaction(r) && len(pending) > 0 && pending[0].Chain.ChargePoints > 0 &&
		matchesStrike(pending[0], act.GetActorID(), strikeWeapon(r)) {
		reserved++
	}
	plan, err := s.planChain(r, spec, reserved)
	if err != nil {
		return nil, nil, err
	}
	s.applyStatusPassives(r)
	r.Chain.Tests = plan.testCount() + inherited
	chain := s.buildChain(r, plan)
	// Answering exactly what was seated is the same reading: it keeps the dice that may already
	// have fallen for it and the master's edits on it — nothing is rolled again.
	if seated != nil && r.ReactionKind == seated.ReactionKind {
		s.inheritSeated(seated, r)
	} else if seated != nil && (grab || r.ReactionKind.KeepsDefault()) {
		// Uma esquiva, uma esquiva fechada ou uma fuga defensiva mantêm a defesa padrão: os
		// dados dela que já caíram e a condição do mestre vão junto, senão cairiam de novo.
		s.inheritSeatedDefaultDefense(seated, r)
	}

	// A Defesa contra o esmagamento independe do tipo de reação. Manter o
	// portador permite ao mestre editá-la mesmo depois da troca da sentada.
	if grab && !r.ReactionKind.KeepsDefault() && r.DefaultDefense == nil {
		r.DefaultDefense = &action.RollCheck{SkillName: enum.Defense.String()}
	}

	s.keepFeintGuard(r.GetActorID(), act.GetActorID())
	s.prepareStrike(&act, r, pending)
	s.rollActionDice(r)
	// skills[] ganha o total em toda reação, livre ou não: é um teste declarado, não uma
	// velocidade.
	s.deriveSkills(r)

	// A free reaction derives no speed, records nothing and consumes nothing. That IS the
	// discount: done in the exact instant, without opening the guard, it gives the action back.
	var cancelled []*action.Action
	if !r.ReactionKind.IsFree() {
		swapped := len(pending) > 0 && !keepsQueuedIntent(r, pending, act.GetActorID())
		r.ConsumedActionIDs, cancelled = s.consumePendingFor(r, pending)
		// Trocar o que ia fazer custa uma Desvantagem — um nível: o motor tira um dado a mais
		// (deriveCheck, em deriveSpeeds) e mantém o pior par do monte. É um MODO de ler os
		// dados, nunca um Amount.
		// Sem nada na fila não houve troca, então não há penalidade.
		// Ter cancelado antes neste round também é troca; as duas são uma Desvantagem só,
		// nunca duas. Fazer mais cedo o que a fila já dizia NÃO é troca (keepsQueuedIntent:
		// fugir para onde o movimento da fila ia, repelir quem o ataque da fila mirava).
		systemBias := 0
		if swapped || s.swapBias(r.GetActorID()) < 0 || r.SystemBias < 0 {
			systemBias = -1
		}
		s.deriveSpeeds(r, systemBias)
		// A resposta herda a abertura da reação padrão. Nesse caso,
		// a velocidade já é pública no instante da cobrança.
		if t.IsOpened(seatedID) {
			s.recordActed(r)
		} else {
			s.chargeReactionBars(r)
		}
	}
	if err := s.roundOrch.AttachReaction(s.activeRound, r); err != nil {
		return nil, nil, err
	}
	// A reação enviada é o ato do personagem, já com a velocidade lida: o ledger decide o que ela
	// usa (e continua lendo), o que deixa como está (conta como "agiu") e o que perde
	// (ModifierLedger.Act). A padrão sentada pelo sistema nunca passa por aqui; a declarada pelo
	// jogador passa. Só depois de o anexo dar certo: uma recusa aqui não pode levar o bônus junto.
	s.reactDuringFeint(r)
	s.spendOwnAct(r)
	if seatedID != uuid.Nil {
		// Os testes que o mestre pôs na sentada seguem para a reação declarada, como os dados e
		// as edições (inheritSeated); a sentada sai sem eles logo abaixo (dropEdits).
		chain = s.carrySeatedChain(seatedID, r, chain)
	}
	s.storeChain(chain)
	if seatedID != uuid.Nil {
		t.ReplaceSeated(seatedID, r.GetID())
		s.noteAnchorMove(t.GetID(), seatedID, r.GetID())
		// Inherited edits were moved to r already; anything left under the seated ID was the
		// master's edit on a reading the target just replaced with one of their own.
		s.dropEdits(seatedID)
		if chain != nil && t.IsOpened(r.GetID()) {
			s.resumeChain(t.ReactionRef(r.GetID()), chain)
		}
	}
	return s.ResolveTurn(s.activeRound.CurrentTurn()), cancelled, nil
}

// inheritSeated moves what a seated default reaction already holds onto the default reaction
// its target just declared: the dodge's dice and condition, the default defense's carrier, and
// the master's captures, re-keyed to the new reaction. The declared one replaces the seated one
// on the turn (Turn.ReplaceSeated), so this is a move, never a copy.
func (s *MatchSession) inheritSeated(seated, r *action.Action) {
	if seated.Dodge != nil {
		if r.Dodge == nil {
			r.Dodge = &action.Dodge{}
		}
		r.Dodge.RollCheck = seated.Dodge.RollCheck
	}
	r.DefaultDefense = seated.DefaultDefense
	if byField, ok := s.overrides[seated.GetID()]; ok {
		moved := make(map[string]match.OverriddenValue, len(byField))
		for field, ov := range byField {
			ov.ActionID = r.GetID()
			moved[field] = ov
		}
		s.overrides[r.GetID()] = moved
		delete(s.overrides, seated.GetID())
	}
}

// inheritSeatedDefaultDefense move só a defesa padrão da reação sentada (dados e condição do
// mestre, com a captura "defense.condition" dele) para uma reação de outro tipo que a mantém
// (KeepsDefault). A esquiva sentada não vai: o tipo novo declara o próprio teste de esquiva.
func (s *MatchSession) inheritSeatedDefaultDefense(seated, r *action.Action) {
	if seated.DefaultDefense != nil {
		r.DefaultDefense = seated.DefaultDefense
	}
	s.inheritConditionOverride(seated, r, action.FieldDefense)
}

// inheritStrikeSpeed copia o teste de velocidade. O total será calculado para a arma,
// o oponente, os status e as barras da reação, sem somar de novo o bônus da fila.
func (s *MatchSession) inheritStrikeSpeed(queued, r *action.Action) {
	rc := queued.Speed.RollCheck
	r.Speed.RollCheck = action.RollCheck{
		SkillName: rc.SkillName,
		Attempts: action.RollAttempts{
			Primary: slices.Clone(rc.Attempts.Primary),
			Extra:   slices.Clone(rc.Attempts.Extra),
		},
	}
	if rc.Context.Condition != nil {
		cond := *rc.Context.Condition
		r.Speed.Context.Condition = &cond
	}
	r.SystemBias = queued.SystemBias
	s.inheritConditionOverride(queued, r, action.FieldSpeed)
}

// A captura acompanha a condição até o fechamento. A original ainda é
// necessária para restaurar a ação consumida quando ela sair da fila.
func (s *MatchSession) inheritConditionOverride(from, r *action.Action, name action.ConditionField) {
	field := conditionFieldKey(action.ConditionEdit{Field: name})
	ov, ok := s.overrides[from.GetID()][field]
	if !ok {
		return
	}
	ov.ActionID = r.GetID()
	if s.overrides[r.GetID()] == nil {
		s.overrides[r.GetID()] = map[string]match.OverriddenValue{}
	}
	s.overrides[r.GetID()][field] = ov
}

// pendingFor escolhe sem consumir, pela ordem das barras da reação.
// Uma ação combinada ocupa duas barras, mas entra só uma vez na seleção.
//
// Movimentos empilhados (spec 2026-11-06 D6; a reação gasta um só movimento da pilha):
//
//  1. primeiro, em cada barra que a reação cobra, o melhor pendente DESBLOQUEADO (a cabeça da
//     cadeia, não o empilhado mais rápido);
//  2. só então, nas barras que ficaram vazias, o fallback — qualquer pendente na barra —, que
//     nunca pega o que está empilhado (direta ou transitivamente) num consumido por esta mesma
//     reação: esses seguem só a regra abaixo. Um bloqueado cujo anterior NÃO foi consumido por ela
//     continua valendo (um repelir sobre um combinado empilhado num movimento puro o consome).
func (s *MatchSession) pendingFor(r *action.Action) []*action.Action {
	return s.pendingForBars(r.GetActorID(), r.ReactionKind.Bars())
}

func (s *MatchSession) pendingForBars(actor uuid.UUID, bars []action.Bar) []*action.Action {
	if len(bars) == 0 {
		return nil
	}
	in := s.scheduleInput()
	picks := make([]*action.Action, len(bars))
	chosen := map[uuid.UUID]bool{}
	// downstream: o que está empilhado num já escolhido — fora do fallback (regra 2).
	downstream := map[uuid.UUID]bool{}
	choose := func(i int, a *action.Action) {
		picks[i] = a
		chosen[a.GetID()] = true
		for _, d := range s.stackedAfter(a) {
			downstream[d.GetID()] = true
		}
	}
	skipChosen := func(a *action.Action) bool { return chosen[a.GetID()] }
	for i, bar := range bars {
		if a := s.scheduler.BestPendingWhere(in, actor, bar, true, skipChosen); a != nil {
			choose(i, a)
		}
	}
	skipChain := func(a *action.Action) bool { return chosen[a.GetID()] || downstream[a.GetID()] }
	for i, bar := range bars {
		if picks[i] != nil {
			continue
		}
		if a := s.scheduler.BestPendingWhere(in, actor, bar, false, skipChain); a != nil {
			choose(i, a)
		}
	}

	return slices.DeleteFunc(picks, func(a *action.Action) bool { return a == nil })
}

// consumePendingFor retira a seleção sem escolher de novo. Se a reação chega
// ao mesmo destino, preserva os empilhados. Senão cancela a cascata uma vez,
// sem levar sobreviventes nem outra ação consumida pela mesma reação.
func (s *MatchSession) consumePendingFor(r *action.Action, picks []*action.Action) ([]uuid.UUID, []*action.Action) {
	var ids []uuid.UUID
	var cancelled []*action.Action
	spared := map[uuid.UUID]bool{}
	for _, victim := range picks {
		stacked := slices.DeleteFunc(s.stackedAfter(victim), func(a *action.Action) bool {
			return spared[a.GetID()] || slices.Contains(picks, a)
		})
		s.consumeFromQueue(victim)
		ids = append(ids, victim.GetID())
		if len(stacked) == 0 {
			continue
		}
		if r.HasRealMove() && victim.HasRealMove() && samePlace(r.Move.Position, victim.Move.Position) {
			stacked[0].Move.StackedOn = victim.Move.StackedOn
			for _, a := range stacked {
				spared[a.GetID()] = true
			}
			continue
		}
		for _, a := range stacked {
			s.dropFromQueue(a)
		}
		cancelled = append(cancelled, stacked...)
	}
	return ids, cancelled
}

// samePlace compara dois destinos por (col, row) — z nunca é lido pelo servidor.
func samePlace(a, b [3]int) bool { return a[0] == b[0] && a[1] == b[1] }

// keepsQueuedIntent reports whether a charged reaction is what its character had already queued,
// only sooner — in which case consuming the queued action is not a swap and costs no
// Disadvantage. The master can still put one on, as on any roll. Two cases today, one per kind
// of intent a reaction can carry:
//
//   - an escape (any of the three) to exactly where the queued move was going — sameMoveAsQueued
//     (owner decision, 2026-10-11);
//   - a repel against the character who is attacking, when the queued action was an attack on
//     that same character — sameBlowAsQueued (owner decision, 2026-10-13).
//
// It is the policy the swap rule asks; each case stays a small, explicit predicate, deliberately
// simple, to be enriched on its own (partial overlap, combined actions, a destination on the way).
func keepsQueuedIntent(r *action.Action, consumed []*action.Action, attackerID uuid.UUID) bool {
	switch {
	case r.ReactionKind.Displaces():
		return sameMoveAsQueued(r, consumed)
	case isStrikeReaction(r):
		if len(consumed) != 1 || !matchesStrike(consumed[0], attackerID, strikeWeapon(r)) {
			return false
		}
		// Repelir ainda troca a intenção de quem ia primeiro se mover
		// ou mirar vários alvos. O contra-ataque aproveita só o golpe.
		return r.ReactionKind == action.ReactCounterattack || sameBlowAsQueued(consumed, attackerID)
	default:
		return false
	}
}

// sameBlowAsQueued: the character had queued an attack on the very character now attacking
// them, and repels that attack instead — the blow they meant to throw, thrown as the answer. It
// still consumes the queued attack (the repel IS that blow now), but it is not a swap.
//
// Deliberately simple, like sameMoveAsQueued: every consumed action must be a pure attack (no
// move, no interaction) whose only target is the attacker. An area attack that also named
// someone else, or an attack that was going to move first, is a different plan — that is a swap.
func sameBlowAsQueued(consumed []*action.Action, attackerID uuid.UUID) bool {
	for _, c := range consumed {
		if c.Attack == nil || c.Move != nil || c.Interact != nil {
			return false
		}
		if len(c.TargetID) != 1 || c.TargetID[0] != attackerID {
			return false
		}
	}
	return true
}

// sameMoveAsQueued: the reaction is a flight to exactly where the character was already going.
// It still consumes the queued move (the flight IS that move now), but it is not a swap — the
// character did what they had declared, only sooner — so it costs no Disadvantage (owner
// decision, 2026-10-11).
//
// Deliberately simple: every consumed action must be a pure move (no attack, no interaction)
// whose destination is the reaction's own, compared by (col, row) — z is never read by the
// server. This rule WILL be enriched (partial overlap, a combined move+attack, a destination
// that merely lies on the way); keepsQueuedIntent is where the cases meet.
func sameMoveAsQueued(r *action.Action, consumed []*action.Action) bool {
	if r.Move == nil {
		return false
	}
	for _, c := range consumed {
		if !c.HasRealMove() || c.Attack != nil || c.Interact != nil {
			return false
		}
		if !samePlace(c.Move.Position, r.Move.Position) {
			return false
		}
	}
	return true
}

// chargeReactionBars debits the reaction's own speed on every bar its kind charges.
//
// At ATTACH, not at open, and the difference matters: an action records on open because one
// that never reaches the price rolls into the next round untouched, so Speeds has to mean "acted
// for real". A reaction has nowhere to roll to — it lives inside the turn it answered — and
// opening it is a narration event. Narration must not move a number. The consequence lines up
// with Phase 5: a reaction attached and never opened has already paid, which is exactly what
// the close-turn dialogue assumes when it says such a reaction "enters the calculation but
// loses its moment to narrate".
//
// Race-only, for the same reason recordActed is: settleBars skips a bar that never priced, so a
// speed recorded under Free would be charged by nothing and reset by nothing — and would then
// make IsEligible read the character as having already acted the moment the master switches to
// Race, denying them their first action of the disputed round.
func (s *MatchSession) chargeReactionBars(r *action.Action) {
	if s.activeRound.GetMode() != enum.Race {
		return
	}
	status, ok := s.statuses[r.GetActorID()]
	if !ok {
		return
	}
	for _, bar := range r.ReactionKind.Bars() {
		status.BarFor(bar).RecordPayment(r.SpeedOn(bar), r.BarSpeed(bar), r.GetID())
	}
}

// OpenReaction passes the microphone to one reaction on the open turn and re-resolves it.
//
// Opening is table conduct — "now it is this person's turn to narrate". The recomputation is
// the side effect, and it recomputes rather than re-rolling: every die fell at attach.
//
// It does NOT charge anything. The bars were debited when the reaction arrived (see
// chargeReactionBars) precisely so that narrating cannot move a number.
// It also hands back the reaction it just opened. An escape DISPLACES — the delivery layer has
// to walk the reaction's Move onto the board the same way it walks the opened action's — and
// nothing else on the wire or in the session names the reaction that was opened: the caller
// only knows the ID it asked for, and looking it up a second time would be a second lookup
// free to drift from the one that actually opened it. The pointer aliases the turn's own
// reaction, so a caller that outlives the lock must copy what it needs, not keep it.
//
// A corrente da reação acontece ao abrir (OpenReactionWithChain). Este caminho a deixa para a
// sala recolher depois (TakeChainHappening): quem quer o que ela fez na mão usa o outro.
func (s *MatchSession) OpenReaction(reactionID uuid.UUID) (*action.Action, *service.TurnResolution, error) {
	r, res, h, err := s.OpenReactionWithChain(reactionID)
	if err == nil {
		s.addChainHappening(h)
	}
	return r, res, err
}

// OpenReactionWithChain é OpenReaction que devolve também o que a corrente da reação fez ao
// acontecer: a Guarda aberta posta, a corrente a anunciar e os testes contra a finta que
// passaram. Só a primeira abertura faz a corrente acontecer.
func (s *MatchSession) OpenReactionWithChain(reactionID uuid.UUID) (*action.Action, *service.TurnResolution, ChainHappening, error) {
	t := s.activeRound.CurrentTurn()
	if t == nil {
		return nil, nil, ChainHappening{}, service.ErrNoCurrentTurn
	}
	if t.GetFinishedAt() != nil {
		return nil, nil, ChainHappening{}, ErrTurnAlreadyClosed
	}
	// Reconciliar antes de marcar a abertura. A corrente que abre agora
	// deve devolver seus efeitos ao chamador, sem passar pela retomada.
	if r := t.ReactionRef(reactionID); r == nil || !t.CanOpenReaction(r) || s.surprises[surpriseKey{r.ReactToID, r.GetActorID()}] == surprisePending || !s.activeParent(t, r.ReactToID) {
		return nil, nil, ChainHappening{}, ErrReactionNotFound
	}
	s.reconcileStrikes(t)
	if !t.OpenReactionAt(reactionID, s.now().Truncate(time.Microsecond)) {
		return nil, nil, ChainHappening{}, ErrReactionNotFound
	}
	if r := t.ReactionRef(reactionID); r != nil {
		s.noteStrikeOpening(t.ActionRef(), r)
		if status, ok := s.statuses[r.GetActorID()]; ok {
			status.BarFor(action.BarAction).Reveal(reactionID)
			status.BarFor(action.BarMove).Reveal(reactionID)
		}
	}
	live := t.ReactionRef(reactionID)
	var h ChainHappening
	if live != nil {
		h = s.happenChain(live)
	}
	res := s.ResolveTurn(t)
	return t.ReactionRef(reactionID), res, h, nil
}

// CloseOpenTurn ends the turn under the baton explicitly, and it is the SAME path the two
// baton operations take: it resolves one last time, applies what that resolution says, and
// advances the ledgers.
//
// It exists because the old CloseTurn() did none of those three. It called
// roundOrch.CloseTurnErr directly, so the turn ended, the damage evaporated and nothing
// reported an error — the worst shape a bug can have. There is now one way to close a turn,
// and this is it.
func (s *MatchSession) CloseOpenTurn() (*TurnTransition, error) {
	if !s.activeRound.HasOpenTurn() {
		return nil, ErrNoOpenTurn
	}
	tr := s.closeOpenTurn()
	tr.LedgerChanged = s.TakeLedgerChanged()
	return tr, nil
}

// ReactionsAwaitingTheFloor is the open turn's unopened reactions that a player sent and that
// have something to narrate (Turn.AwaitingTheFloor), for the confirmation gate in CloseTurnUC.
// Empty when there is no open turn — the caller's error for that case is ErrNoOpenTurn, raised
// by CloseOpenTurn, not by this reader.
func (s *MatchSession) ReactionsAwaitingTheFloor() []action.Action {
	t := s.activeRound.CurrentTurn()
	if t == nil || t.GetFinishedAt() != nil {
		return nil
	}
	return t.AwaitingTheFloor()
}

// IsSeatedReaction reports whether a reaction of the open turn is the default one the engine
// seated and its target has not answered yet.
func (s *MatchSession) IsSeatedReaction(id uuid.UUID) bool {
	t := s.activeRound.CurrentTurn()
	return t != nil && t.IsSeated(id)
}

// CloseRound é CloseRoundWithCharge descartando o resultado da cobrança: a Vida, os efeitos e o
// Morto mudam em memória e ninguém os grava nem anuncia. Depois da Task 7 (CloseRoundUC passa ao
// CloseRoundWithCharge), não deve servir a nenhum caminho de produção; fica para os testes.
func (s *MatchSession) CloseRound() (*round.Round, error) {
	closed, _, err := s.CloseRoundWithCharge()
	return closed, err
}

// CloseRoundWithCharge fecha o round ativo. O round disputado contado soma o segundo do relógio e
// cobra os status até a hora nova (causa round, sem prévia: a morte entra direto, L3); o
// resultado vem no *ChargeResult (nil sem nada cobrado). A cobrança roda antes de o round
// fechar: a linha do livro leva o id dele, e a fila do morto sai antes do round seguinte.
func (s *MatchSession) CloseRoundWithCharge() (*round.Round, *ChargeResult, error) {
	if s.activeRound.HasOpenTurn() {
		return nil, nil, ErrRoundHasOpenTurn
	}
	// O item 2b lê as barras do round que fecha: antes de settleBars, que as zera.
	in := s.scheduleInput()
	actual := s.closing(in)
	visible := s.closing(s.publicSchedule(in))
	s.rememberFeintWait(actual.in)
	dropped := s.closeRoundForDuels(&actual, &visible)
	s.settleBars(actual, visible)
	s.compactFeintWaits(false)
	for _, status := range s.statuses {
		status.ExpireModifiers(match.LifetimeEndOfRound)
	}
	mode := s.activeRound.GetMode()
	// drained: a fila ativa estava vazia no instante do fechamento. Round disputado (counted)
	// avança 1 s da história (1 round = 1 s); o novo round nasce sem contar.
	s.activeRound.SetDrained(s.activeQueue.IsEmpty())
	var charge *ChargeResult
	if s.activeRound.IsCounted() {
		real := s.now()
		s.clock.AddRoundSecond(real)
		plan := s.SimulateCharge(s.clock.Now(real), ChargeRound, false)
		res, err := s.ApplyCharge(plan, real.Truncate(time.Microsecond))
		if err != nil {
			// Simulada e aplicada sob a mesma trava, sem nada no meio: velha aqui é um defeito.
			log.Printf("matchsession: cobrança do round %s recusada: %v", s.activeRound.GetID(), err)
		}
		charge = res
	}
	closed := s.roundOrch.CloseRound(s.activeRound, time.Now())
	s.activeRound = round.NewRound(mode)
	clear(s.tiedHolds)
	s.roundPersisted = false
	// Com o round novo de pé: as ações que esperam na fila perdem o que caiu e ganham a sobra
	// das recuperações que a cobrança deu (a sala recolhe o conjunto por TakeLedgerChanged).
	if charge != nil {
		for _, id := range charge.Recovered {
			if !slices.Contains(dropped, id) {
				dropped = append(dropped, id)
			}
		}
	}
	s.rederiveChanged(dropped)
	return closed, charge, nil
}

// settleBars liquida cada barra pelo preço congelado. Sem preço o saldo não muda,
// mas as velocidades ainda saem (uma fuga fechada pode ter usado a barra).
// Quem esperou mantém a ação e os dados na fila para o próximo round.
func (s *MatchSession) settleBars(actual, visible barClosing) {
	for _, bar := range viewBars {
		price, frozen := s.activeRound.Price(bar)
		for id, status := range s.statuses {
			b := status.BarFor(bar)
			if frozen {
				idle := 0
				if len(b.Speeds) == 0 && actual.waiting[bar][id] == nil {
					idle = max(0, s.passiveBarSpeed(id, bar))
				}
				b.SetCarry(actual.balance(id, bar, b.Balance, b.Speeds, price, idle),
					visible.balance(id, bar, b.PublicBalance(), b.Speeds, price, price))
			}
			b.ResetRound()
		}
	}
}

// passiveBarSpeed limita o crédito de quem não declarou nessa barra. Usa os
// status atuais da ficha sem rolar dados e não participa do preço.
func (s *MatchSession) passiveBarSpeed(id uuid.UUID, bar action.Bar) int {
	test := actionSpeedTest
	if bar == action.BarMove {
		skill, _ := moveSkill(enum.Shift)
		test = moveSpeedTest(skill)
	}
	value := 0
	if sheet := s.charSheets[id]; sheet != nil {
		value = skillValueOn(sheet, test.Skill)
	}
	return (service.RollCalculator{}).Derive(s.rules, action.RollAttempts{}, service.RollInput{
		SkillName: test.Skill.String(), SkillValue: value, Passive: true, Status: s.statusRoll(id, test),
	}).Total
}

// carryBars mantém as barras quando a cena troca no meio de um round (dono, 2026-12-23: elas nunca
// zeram ali). A sobra ou a dívida de quem agiu vira o saldo dele, com o teto de sempre, e a
// velocidade gasta não passa ao round novo, onde leria o personagem como quem já agiu. Quem não
// agiu segue com o saldo que tinha: o round foi interrompido, e o piso de quem fica parado é só do
// round que termina (settleBars).
func (s *MatchSession) carryBars() {
	s.recordFeintBars(feintWait{interrupted: true})
	eco := service.BarEconomy{}
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		price, frozen := s.activeRound.Price(bar)
		for _, status := range s.statuses {
			b := status.BarFor(bar)
			if frozen && len(b.Speeds) > 0 {
				b.SetCarry(eco.CloseBalance(b.Balance, b.Speeds, price),
					eco.CloseBalance(b.PublicBalance(), b.Speeds, price))
			}
			b.ResetRound()
		}
	}
	s.compactFeintWaits(false)
}

func (s *MatchSession) validateGrabTarget(actor uuid.UUID, targets []uuid.UUID) error {
	if len(targets) != 1 || targets[0] == actor || s.CategorizeTarget(targets[0]) != service.TargetKindCharacter {
		return errtext.Sentence("Escolha um único outro personagem para agarrar.")
	}
	return nil
}

// EnqueueAction validates that playerUUID may act and that the character they are acting
// through is theirs, then puts the action in the queue.
//
// Two axes, deliberately: authorization is a per-PLAYER question, and combat is a
// per-CHARACTER one. charToPlayer is the bridge. a.actorID is the sheet UUID, so the
// resolver can index the actor's sheet in the same map it indexes the target's.
func (s *MatchSession) EnqueueAction(playerUUID uuid.UUID, a *action.Action) error {
	return s.EnqueueActionWithChain(playerUUID, a, nil)
}

// EnqueueActionWithChain é EnqueueAction com a corrente de testes que o jogador mandou junto
// (chain.go). spec nil = sem corrente. A corrente é validada antes de mudar ou rolar qualquer
// coisa; os dados dos testes caem uma vez, aqui.
func (s *MatchSession) EnqueueActionWithChain(playerUUID uuid.UUID, a *action.Action, spec *ChainSpec) error {
	// Ownership via charToPlayer is checked FIRST and stands as proof of participation —
	// exactly as AttachReaction already works. This is what lets the master act through an
	// NPC: the master is never in participants (an NPC stays out of pMap on purpose, see
	// indexParticipants), so a participants-first check would reject the master before this
	// line ever ran. participants only comes in to tell an outsider (ErrParticipantNotFound)
	// apart from an insider reaching for someone else's character (ErrActionActorMismatch).
	owner, ok := s.charToPlayer[a.GetActorID().String()]
	if !ok || owner != playerUUID {
		if _, isParticipant := s.participants[playerUUID]; !isParticipant {
			return ErrParticipantNotFound
		}
		return ErrActionActorMismatch
	}
	if err := s.validateSenses(a, spec); err != nil {
		return err
	}
	if a.Feint != nil {
		if err := s.validateFeint(a, spec); err != nil {
			return err
		}
	}
	if a.ReleaseEffectID != nil {
		if err := s.validateRelease(a, spec); err != nil {
			return err
		}
	}
	if a.GrabResistance != "" {
		return errtext.Sentence("A resistência ao agarrão pertence à reação.")
	}
	if atk := a.Attack; atk != nil && atk.Grab != "" {
		if err := s.validateGrabTarget(a.GetActorID(), a.TargetID); err != nil {
			return err
		}
		skill, err := atk.GrabHitSkill()
		if err != nil {
			return err
		}
		atk.Hit.SkillName = skill
	}
	// Os status do ator, antes de qualquer dado cair: vale para toda entrada, o NPC do mestre
	// incluído.
	if err := s.StatusRefusal(a); err != nil {
		return err
	}
	plan, err := s.planChain(a, spec, 0)
	if err != nil {
		return err
	}
	// Antes de qualquer coisa que leia as barras: os testes puxam a barra de ação (Bars).
	a.Chain.Tests = plan.testCount()
	if a.HasRealMove() {
		s.stackOnChainTail(a)
		s.captureMove(a.Move)
	}
	chain := s.buildChain(a, plan)
	s.rollActionDice(a)
	s.deriveSpeeds(a, s.swapBias(a.GetActorID()))
	s.deriveSkills(a)
	s.nextArrival++
	s.noteArrival(a.GetID(), s.nextArrival)
	s.activeQueue.Insert(a)
	s.linkFeint(a)
	s.storeChain(chain)
	s.walkChain(a.GetID())
	return nil
}

// noteArrival guarda a ordem de chegada de id. Quando o mapa passa muito da fila, as entradas
// de ações que já saíram dela são podadas (o desfazer guarda a sua no StatusDrop).
func (s *MatchSession) noteArrival(id uuid.UUID, seq uint64) {
	if s.arrivals == nil {
		s.arrivals = map[uuid.UUID]uint64{}
	}
	if n := s.activeQueue.Len(); len(s.arrivals) > 64 && len(s.arrivals) > 4*n {
		kept := make(map[uuid.UUID]uint64, n+1)
		for _, q := range s.activeQueue.All() {
			if v, ok := s.arrivals[q.GetID()]; ok {
				kept[q.GetID()] = v
			}
		}
		s.arrivals = kept
	}
	s.arrivals[id] = seq
}

// insertByArrival põe a de volta na fila na posição da ordem de chegada seq: antes da primeira
// ação que chegou depois dela. A fila está sempre nessa ordem, então o lugar é o de antes.
func (s *MatchSession) insertByArrival(a *action.Action, seq uint64) {
	at := s.activeQueue.Len()
	for i, q := range s.activeQueue.All() {
		if v, ok := s.arrivals[q.GetID()]; ok && v > seq {
			at = i
			break
		}
	}
	s.noteArrival(a.GetID(), seq)
	s.activeQueue.InsertAt(at, a)
}

// stackOnChainTail empilha um movimento no último movimento pendente do mesmo personagem
// (spec 2026-11-06 D3): StackedOn = o id dele, From = o destino dele (uma cópia). Sem movimento
// pendente antes, o movimento fica como veio — From é a casa da peça, que a Room pôs. Uma action
// sem movimento nunca se empilha.
func (s *MatchSession) stackOnChainTail(a *action.Action) {
	if a.Move == nil {
		return
	}
	tail := s.MoveChainTail(a.GetActorID())
	if tail == nil {
		return
	}
	from := tail.Move.Position
	a.Move.StackedOn = tail.GetID()
	if tail.Move.From == nil {
		return
	}
	a.Move.From = &from
}

// MoveChainTail é o fim da cadeia de movimentos do personagem: a ÚLTIMA action pendente dele, em
// ordem de chegada, que tem movimento (pura ou combinada); nil quando não há nenhuma. É sobre ela
// que o próximo movimento se empilha. A Room lê para checar paredes a partir do mesmo ponto que
// EnqueueAction vai gravar em From — na mesma seção crítica do enqueue.
func (s *MatchSession) MoveChainTail(actorID uuid.UUID) *action.Action {
	var tail *action.Action
	for _, a := range s.activeQueue.All() {
		if a.GetActorID() == actorID && a.HasRealMove() {
			tail = a
		}
	}
	return tail
}

// stackedAfter são os movimentos pendentes empilhados, direta ou transitivamente, sobre a — em
// ordem de cadeia, sem o próprio a. A cadeia nasce em ordem de chegada (cada um se empilha no fim
// dela), então uma passada só pela fila acha todos.
func (s *MatchSession) stackedAfter(a *action.Action) []*action.Action {
	chain := map[uuid.UUID]bool{a.GetID(): true}
	var out []*action.Action
	for _, p := range s.activeQueue.All() {
		if p.Move != nil && p.Move.StackedOn != uuid.Nil && chain[p.Move.StackedOn] {
			chain[p.GetID()] = true
			out = append(out, p)
		}
	}
	return out
}

// dropFromQueue restaura também os totais da ação cancelada para o histórico.
func (s *MatchSession) dropFromQueue(a *action.Action) {
	s.consumeFromQueue(a)
	s.deriveSpeeds(a, a.SystemBias)
	s.deriveSkills(a)
}

// A ação consumida sai sem recalcular seus totais. Só a reação pode pedir dados
// faltantes, inclusive quando o round passou de livre para disputado.
func (s *MatchSession) consumeFromQueue(a *action.Action) {
	s.activeQueue.ExtractByID(a.GetID())
	s.unlinkFeint(a)
	// A corrente sai com a ação (dropEdits); o efeito dela na ação também. Quem pode voltar
	// (StatusDrop) já guardou a corrente e o Chain.Tests antes desta saída.
	a.Chain = action.ChainEffect{}
	s.discardEdits(a)
}

// CancelAction takes one of the caller's own actions out of the queue before it opens
// (acoes.md: "Uma ação específica pode ser cancelada e removida da fila").
//
// Same authorization as EnqueueAction — whoever may declare through a character may withdraw
// what they declared through it; the master's NPCs map to the master in charToPlayer. The queue
// is looked up FIRST: an id that is not pending answers ErrActionNotFound to anyone, so the
// answer never tells a caller whether someone else's action exists (the queue is secret).
//
// In a Race round the cancel marks the character (swapMarks): until the round ends, what they
// declare next and their non-free reactions derive speeds with Disadvantage, like any swap.
// Free marks no one — speed is passive there, a bias would change nothing. Actions already in
// the queue were derived before the cancel and are not touched.
//
// Nothing is refunded and nothing else moves: a queued action has paid nothing yet (speeds are
// recorded when an action opens), and a price already frozen stays frozen — the same rule as a
// slower action arriving after the freeze. Cancelling never closes the round; only
// OpenNextAction does.
//
// Cancelar um movimento cancela a cadeia empilhada nele (spec 2026-11-06 D5): a resposta é a
// action pedida primeiro e depois as dependentes, em ordem de cadeia. Cada uma sai pelo mesmo
// caminho (fila, edições); a marca da troca é uma só, do mesmo personagem.
func (s *MatchSession) CancelAction(playerUUID, actionID uuid.UUID) ([]*action.Action, error) {
	var target *action.Action
	for _, a := range s.activeQueue.All() {
		if a.GetID() == actionID {
			target = a
			break
		}
	}
	if target == nil {
		return nil, service.ErrActionNotFound
	}
	owner, ok := s.charToPlayer[target.GetActorID().String()]
	if !ok || owner != playerUUID {
		if _, isParticipant := s.participants[playerUUID]; !isParticipant {
			return nil, ErrParticipantNotFound
		}
		return nil, ErrActionActorMismatch
	}
	cancelled := append([]*action.Action{target}, s.stackedAfter(target)...)
	for _, a := range cancelled {
		s.dropFromQueue(a)
	}
	if s.activeRound.GetMode() == enum.Race {
		s.swapMarks[target.GetActorID()] = s.activeRound.GetID()
	}
	return cancelled, nil
}

// swapBias is the systemBias a character's next derivation starts from: -1 while their cancel
// mark belongs to the round that is active now AND that round is in Race, 0 otherwise
// (including a mark left by a round that has since closed).
//
// The regime is checked here, not only when the mark is written: Dash's moveSpeed (and an
// escape's) is rolled in ANY regime and FinalSpeed decides an escape in Free too, so a mark
// left in Race would otherwise bias them after the master switches to Free. SetRoundMode keeps
// the round id, so the mark is not erased by the switch — it is only ignored while the round is
// not in Race, and applies again if the master goes back to Race within the same round.
func (s *MatchSession) swapBias(charID uuid.UUID) int {
	if s.activeRound.GetMode() != enum.Race {
		return 0
	}
	if markedIn, ok := s.swapMarks[charID]; ok && markedIn == s.activeRound.GetID() {
		return -1
	}
	return 0
}

// PendingActions returns the actions still waiting for the master, in insertion order. Read
// by the delivery layer to publish the general bar, and by tests.
func (s *MatchSession) PendingActions() []*action.Action { return s.activeQueue.All() }

// deriveSpeeds turns the dice that just fell into the numbers the round is ordered by:
// Action.Speed.Result for the action bar, Move.FinalSpeed for the move bar.
//
// It is the only place a speed is produced — the master never re-rolls a player's die, so
// nothing downstream ever recomputes the DICE — but it is not only called once: ApplyMasterAction
// calls it again on every condition edit, so a speed/moveSpeed edit reads through. See
// Action.SystemBias for how a re-derive stays honest about the bias the action actually
// arrived under.
//
// systemBias é a vantagem/desvantagem que o motor impõe NESTA derivação — uma reação que
// trocou uma ação da fila passa -1, todo o resto passa 0, e o ApplyMasterAction devolve o viés
// com que esta ação foi derivada da última vez. É um MODO de ler os dados, nunca um Amount:
// cada nível tira um dado extra (deriveCheck) e o Derive mantém o melhor ou o pior par do monte.
//
// Os status do ator pesam aqui como em todo teste (statuseffect.RollEffectOf): a actionSpeed é
// lida como Ligeireza sem domínio ou como a Finta da ação consumida. O moveSpeed
// como um teste de movimento (o Lento, a lesão de movimento) e, numa fuga, também como a
// restrição "escape" (o Caído e a Guarda aberta põem a desvantagem nos dois testes dela). Uma
// mudança de status volta aqui pelo rederiveForStatus.
func (s *MatchSession) deriveSpeeds(a *action.Action, systemBias int) {
	s.readSpeeds(a, systemBias, nil, nil)
}

// A projeção usa a cópia da ação e nunca completa dados ou publica mudanças.
// Na releitura de uma espera, as perícias e os status são os daquele fechamento.
func (s *MatchSession) readSpeeds(a *action.Action, systemBias int, projected *match.ModifierLedger, saved waitReadings) {
	if a == nil {
		return
	}
	sheet := s.charSheets[a.GetActorID()]
	if sheet == nil {
		return
	}
	// Stored so a LATER re-derive (a master edit on an unrelated condition) can apply the same
	// engine bias this action actually arrived under, instead of ApplyMasterAction having to
	// pass a literal 0 that would silently flatten a reaction's swap-disadvantage to neutral.
	a.SystemBias = systemBias
	derive := s.deriveCheck
	readings, historical := saved[a.GetID()]
	projecting := projected != nil
	if projecting {
		derive = func(rc *action.RollCheck, in service.RollInput) service.RollOutcome {
			return service.RollCalculator{}.Derive(s.rules, rc.Attempts, in)
		}
	}
	margin := a.Chain.Feint
	var extra action.SpeedBonus
	if margin.Target != uuid.Nil && (a.Attack == nil && a.Feint == nil || slices.Contains(a.TargetID, margin.Target)) {
		if a.Feint != nil {
			extra.Action = margin.Amount
		} else if a.HasRealMove() && a.ChargesActionBar() {
			extra = action.SpeedBonus{Action: margin.Amount, Move: margin.Amount}
		}
	}
	// O ledger do ato: o que ele usou, se já agiu (uma ação aberta, uma reação enviada), senão a
	// vista do vivo do ator — o de uma ação na fila, que já carrega o bônus do repelir enquanto
	// espera se for usá-lo (golpe no repelido com a mesma arma; ModifierLedger.ViewFor).
	ledger := projected
	if !projecting {
		ledger = s.ledgerFor(a)
	}

	// Contra quem esta actionSpeed é lida. O bônus do repelir é guardado ScopeOnly(quem foi
	// repelido) — ver resolveRepel — e conta quando o ato mira esse oponente: um dos alvos da ação
	// (uma ação com vários alvos, entre eles o repelido, recebe o bônus; dono e PO, 2026-12-19) ou,
	// numa reação, o autor da ação a que ela responde (speedTargets). Nenhum alvo = ninguém em
	// particular.
	against := s.speedTargets(a)
	// A sobra das recuperações (E4) mora no mesmo ledger (match.DimBarSpeed) e é repartida pelas
	// barras que o ato cobra.
	a.RecoveryBonus = action.SpeedBonus{}
	if ledger != nil {
		a.RecoveryBonus = a.SplitSpeedBonus(ledger.TotalAmount(match.DimBarSpeed, nil))
	}

	if a.ChargesActionBar() {
		// A velocidade usa Ligeireza, exceto numa Finta ou quando herdada dela.
		// No livre é passiva. O movimento puro usa só a velocidade de movimento.
		//
		// The duel reserve (repel/parry) lives on this dimension and is read here — it is what
		// makes the repel ladder produce a duel, two characters facing each other speed up
		// against each other, without anyone programming duels. The closed dodge's reserve is a
		// different dimension (DimDodge) and is read elsewhere, inside ResolveReaction, not here.
		speedTest := speedTestOf(a)
		if a.Feint != nil {
			// A abertura copia a ação por valor. Vincule o marcador à
			// velocidade da cópia viva, sem editar a que saiu da fila.
			a.Feint = &a.Speed.RollCheck
		}
		a.Speed.SkillName = speedTest.Skill.String()
		if !historical {
			a.Speed.SkillValue = skillValueOn(sheet, speedTest.Skill)
			readings[0] = s.statusRoll(a.GetActorID(), speedTest)
		}
		// The system's bias makes a passive reading roll against the base value, like the master's:
		// os dados que ele pede caem aqui, na primeira vez que os pede (deriveCheck).
		speedIn := service.RollInput{
			SkillName:  a.Speed.SkillName,
			SkillValue: a.Speed.SkillValue,
			Passive:    a.Feint == nil && s.activeRound.GetMode() != enum.Race,
			Condition:  a.Speed.Context.Condition,
			Ledger:     ledger,
			Dimension:  match.DimActionSpeed,
			SystemBias: systemBias,
			AgainstIDs: against,
			Status:     readings[0],
			// A sobra da recuperação (E4), lida acima do ledger.
			Bonus: a.RecoveryBonus.Action + extra.Action,
		}
		out := derive(&a.Speed.RollCheck, speedIn)
		a.Speed.Result = out.Total
		a.StatusBarRelief.Action = s.statusBarRelief(out, speedIn)
		if !projecting && a.Chain.ChargePoints > 0 {
			previous := a.Chain.StrikeSpeed
			syncStrikeSpeed(a, s.chains[a.GetID()])
			if previous != a.Chain.StrikeSpeed {
				s.addChainHappening(ChainHappening{Chains: []uuid.UUID{a.GetID()}})
			}
		}
	}

	if !a.HasRealMove() && !a.FakesMoveSpeed() {
		return
	}
	// moveSpeed: the skill comes from the category, and so does whether it rolls at all.
	// Dash is an acceleration and is tested; Shift is controlled and takes the passive value.
	// Anything else never reaches here — the mapper refuses it at the WS boundary.
	skill, passive := moveSkill(a.Move.Category)
	if a.Move.Speed == nil {
		a.Move.Speed = &action.RollCheck{}
	}
	a.Move.Speed.SkillName = skill.String()
	if !historical {
		a.Move.Speed.SkillValue = skillValueOn(sheet, skill)
		moveTest := moveSpeedTest(skill)
		if a.ReactionKind.Displaces() {
			// O teste de movimento de uma fuga é o segundo teste dela (spec §16.4 itens 34 e 37).
			moveTest.Reaction = statuseffect.ReactionEscape
		}
		readings[1] = service.StatusRollOf(s.reactionEffects(a.GetActorID(), a.ReactToID), moveTest)
	}
	moveIn := service.RollInput{
		SkillName:  a.Move.Speed.SkillName,
		SkillValue: a.Move.Speed.SkillValue,
		Passive:    passive,
		Condition:  a.Move.Speed.Context.Condition,
		// No ledger on the move bar: the accumulated difference is an actionSpeed bonus.
		Dimension:  match.DimActionSpeed,
		SystemBias: systemBias,
		Status:     readings[1],
		Bonus:      a.RecoveryBonus.Move + extra.Move,
	}
	out := derive(a.Move.Speed, moveIn)
	a.Move.Speed.Result = out.Total
	a.StatusBarRelief.Move = s.statusBarRelief(out, moveIn)
	// Charge is deliberately not read. The momentum accumulating into CharacterStatus.Velocity
	// is the movement slice's, and the bar works without it (spec §5, Fase 3).
	a.Move.FinalSpeed = a.Move.Speed.Result
}

// O saldo ignora o trecho abaixo de zero causado pelo status ou ajuste do mestre.
// Separe o ajuste do duelo antes de medir esse trecho com os mesmos dados.
// Se a base já era −4 e aparar tirou 14, a barra ainda perde 14.
func (s *MatchSession) statusBarRelief(out service.RollOutcome, in service.RollInput) int {
	penalty := in.Status.Penalty
	if in.Condition != nil {
		penalty += min(0, in.Condition.Modifier)
	}
	if out.Total >= 0 || penalty >= 0 {
		return 0
	}
	raw := out.DiceTotal + out.SkillValue + out.Modifier
	if in.Ledger != nil {
		raw -= in.Ledger.TotalAmount(in.Dimension, in.AgainstIDs)
	}
	withPenalty := s.rules.CriticalTotal(raw, out.IsCritical, out.IsCriticalFailure)
	withoutPenalty := s.rules.CriticalTotal(raw-penalty, out.IsCritical, out.IsCriticalFailure)
	return min(-out.Total, max(0, min(0, withoutPenalty)-withPenalty))
}

// actionSpeedTest e moveSpeedTest são as velocidades como a leitura dos status as enxerga.
var actionSpeedTest = statuseffect.Test{Skill: enum.Legerity}

func speedTestOf(a *action.Action) statuseffect.Test {
	if a.Feint != nil || (isStrikeReaction(a) && a.Speed.SkillName == enum.Feint.String()) {
		return statuseffect.Test{Skill: enum.Feint, Domains: []statuseffect.Domain{statuseffect.DomainAttack}}
	}
	return actionSpeedTest
}

func moveSpeedTest(skill enum.SkillName) statuseffect.Test {
	return statuseffect.Test{Skill: skill, Domains: []statuseffect.Domain{statuseffect.DomainMovement}}
}

// moveSkill é a perícia do moveSpeed de cada categoria, e se ele é passivo.
func moveSkill(category enum.MoveCategory) (skill enum.SkillName, passive bool) {
	if category == enum.Shift {
		return enum.Brake, true
	}
	return enum.Accelerate, false
}

// skillValueOn reads a skill off the sheet, contributing 0 for a name the sheet does not
// know. The WS boundary already rejects unknown names, so reaching here means an internal one.
func skillValueOn(cs *csSheet.CharacterSheet, name enum.SkillName) int {
	v, err := cs.GetValueForTestOfSkill(name)
	if err != nil {
		return 0
	}
	return v
}

// statusRoll é a leitura dos efeitos de status de quem testa para um teste que a sessão deriva
// — a mesma do resolvedor (service.StatusRollOf).
func (s *MatchSession) statusRoll(charID uuid.UUID, t statuseffect.Test) service.StatusRoll {
	return service.StatusRollOf(s.statusEffects[charID], t)
}

// deriveSkills deriva o total de cada teste de skills[] (RollCheck.Result): os dados que já
// caíram, o valor da ficha, a condição do mestre e os status do ator, lidos como um teste da
// perícia sem domínio — um Tato declarado é a face do toque (spec §16.4 item 38), e um sentido
// anulado falha automaticamente (total 0). Nenhum desfecho lê esse total ainda: a corrente de
// testes vai ler (combat-engine.md § A corrente de testes).
//
// Um viés que pede dados que ainda não existem os tira uma vez (deriveCheck); um nome que não é
// perícia (um teste de atributo) lê valor 0, como no resolvedor (skillValueOf).
func (s *MatchSession) deriveSkills(a *action.Action) {
	if a == nil {
		return
	}
	s.deriveSkillList(a.GetActorID(), a.Skills)
}

// deriveSkillList é o deriveSkills sobre uma lista que ainda não está na ação (applySkillEdit).
func (s *MatchSession) deriveSkillList(actorID uuid.UUID, skills []action.Skill) {
	sheet := s.charSheets[actorID]
	for i := range skills {
		sk := &skills[i]
		name, err := enum.SkillNameFrom(sk.SkillName)
		if err != nil {
			name = ""
		}
		if sk.RollCheck.SkillName == "" {
			sk.RollCheck.SkillName = sk.SkillName
		}
		if sheet != nil && name != "" {
			sk.SkillValue = skillValueOn(sheet, name)
		}
		sk.Result = s.deriveCheck(&sk.RollCheck, service.RollInput{
			SkillName:  sk.SkillName,
			SkillValue: sk.SkillValue,
			Condition:  sk.Context.Condition,
			Status:     s.statusRoll(actorID, statuseffect.Test{Skill: name}),
		}).Total
	}
}

// rederiveForStatus relê os testes e as velocidades da fila, do ataque
// aberto e das reações do personagem com o viés original de cada ato.
// Uma penalidade nova já reordena a fila. Se o viés crescer, só caem
// os dados que faltam.
func (s *MatchSession) rederiveForStatus(charID uuid.UUID) {
	// As correntes do personagem leem os status dele: andam de novo (sem dado novo além do TopUp).
	for _, id := range slices.Clone(s.chainOrder) {
		if c := s.chains[id]; c != nil && c.ActorID == charID {
			// O efeito do próprio golpe não reescreve a corrente já liquidada.
			a := s.liveAction(id)
			if a == nil {
				continue
			}
			// Um status pode alterar qualquer teste e a margem dos passos seguintes
			// sem mudar a Guarda. A releitura não liquida os efeitos outra vez.
			before := c.Clone()
			s.addChainHappening(s.walkChainOn(id, a))
			if !reflect.DeepEqual(before.Tests, c.Tests) {
				s.addChainHappening(ChainHappening{Chains: []uuid.UUID{id}})
			}
		}
	}
	for _, a := range s.activeQueue.All() {
		if a.GetActorID() == charID {
			s.deriveSpeeds(a, a.SystemBias)
			s.deriveSkills(a)
		}
	}
	t := s.openTurn()
	if t == nil {
		return
	}
	if open := t.ActionRef(); open.GetActorID() == charID {
		// O saldo do repelir usa a velocidade atual do ataque. A média
		// conserva o valor pago na abertura. A corrente já releu a Finta.
		if open.Attack != nil && open.Feint == nil {
			s.deriveSpeeds(open, open.SystemBias)
		}
		s.deriveSkills(open)
	}
	for _, r := range t.GetReactions() {
		if r.GetActorID() != charID {
			continue
		}
		live := t.ReactionRef(r.GetID())
		// Uma reação livre não deriva velocidade nenhuma (AttachReaction): só skills[].
		if !live.ReactionKind.IsFree() {
			s.deriveSpeeds(live, live.SystemBias)
		}
		s.deriveSkills(live)
	}
}

// rollActionDice drops the dice for every test the action carries, once, the moment it
// arrives. Derive is then free to run again on every master edit and on every colliding
// reaction without a single new die — "the master never re-rolls a player's die".
//
// A RollCheck whose dice already fell is left alone, so calling this twice is harmless.
func (s *MatchSession) rollActionDice(a *action.Action) {
	if a == nil {
		return
	}
	test := s.rollCheckOnce

	// No livre a velocidade é passiva. No disputado, test preserva os dados
	// herdados pelo repelir. O movimento puro nunca rola velocidade de ação.
	if a.Feint != nil {
		a.Speed.RollCheck = *a.Feint
	}
	if s.activeRound.GetMode() == enum.Race && a.ChargesActionBar() {
		test(&a.Speed.RollCheck)
	}
	for i := range a.Skills {
		test(&a.Skills[i].RollCheck)
	}
	if a.HasRealMove() || a.FakesMoveSpeed() {
		// A Shift takes the dice set's average and rolls NOTHING. Rolling anyway would be
		// harmless in production and poisonous in a test: a scripted RollSource would be
		// drained by the phantom roll and every number after it would shift.
		if a.Move.Category != enum.Shift {
			// A combined action (charge/investida) may arrive with Move.Speed still nil —
			// only Attack was filled in by the caller. Vivify it here so there is somewhere
			// for the dice to land; deriveSpeeds fills in the skill afterwards.
			if a.Move.Speed == nil {
				a.Move.Speed = &action.RollCheck{}
			}
			test(a.Move.Speed)
		}
		test(a.Move.Charge)
	}
	if a.Defense != nil {
		test(&a.Defense.RollCheck)
	}
	// A default reaction's dodge is passive: it rolls only when a bias on it is read
	// (ResolveTurn → DiceShort), the same rule every passive reading follows.
	if a.Dodge != nil && !a.ReactionKind.IsPassive() {
		test(&a.Dodge.RollCheck)
	}
	s.rollStrikeDice(a)
}

func (s *MatchSession) rollCheckOnce(rc *action.RollCheck) {
	if rc != nil && rc.Attempts.IsEmpty() {
		rc.Attempts = service.RollCalculator{}.Roll(s.rules, s.rollSource)
	}
}

// Converter o golpe só pode pedir os dados do novo componente. A velocidade
// e os testes da reação não entram nessa operação.
func (s *MatchSession) rollStrikeDice(a *action.Action) {
	test := s.rollCheckOnce
	if a.Repel != nil {
		test(&a.Repel.RollCheck)
	}
	if a.Attack != nil {
		test(&a.Attack.Hit)
		if a.Feint != nil {
			return
		}
		test(a.Attack.Charge)
		// Damage is the OTHER family of roll: the weapon's own dice, not the match set.
		// Only Primary, because damage has no advantage.
		if a.Attack.Grab == "" && a.Attack.Damage.Attempts.IsEmpty() {
			if sides, err := service.WeaponDice(a.Attack.Weapon, s.weapons); err == nil {
				a.Attack.Damage.Attempts = action.RollAttempts{
					Primary: service.RollCalculator{}.RollDice(sides, s.rollSource),
				}
			}
		}
	}
}

// SyncMapState seeds or replaces the session's in-memory map state.
// Called by room.go when the match starts, seeding from pre-match lobby state.
func (s *MatchSession) SyncMapState(walls []mapentity.WallSegment, grid mapentity.GridShape) {
	s.walls = make(map[string]mapentity.WallSegment, len(walls))
	for _, w := range walls {
		s.walls[w.ID] = w
	}
	s.grid = grid
}

func (s *MatchSession) GetWall(id string) (mapentity.WallSegment, bool) {
	w, ok := s.walls[id]
	return w, ok
}

func (s *MatchSession) UpdateWall(w mapentity.WallSegment) {
	if s.walls == nil {
		s.walls = make(map[string]mapentity.WallSegment)
	}
	s.walls[w.ID] = w
}

func (s *MatchSession) GetWalls() []mapentity.WallSegment {
	result := make([]mapentity.WallSegment, 0, len(s.walls))
	for _, w := range s.walls {
		result = append(result, w)
	}
	return result
}

func (s *MatchSession) GetGrid() mapentity.GridShape { return s.grid }
func (s *MatchSession) GetGridSize() float64         { return s.grid.CellSize }

// CategorizeTarget returns the kind of entity the given UUID identifies.
//
// Characters are looked up in statuses, keyed by sheetUUID — which is what an
// Action.TargetID actually carries, since it comes from a board piece's CharacterID.
// It used to consult participants, keyed by playerUUID; the two key spaces never
// intersect, so TargetKindCharacter was unreachable.
//
// Characters are checked first so a character UUID is never mis-routed as a wall.
func (s *MatchSession) CategorizeTarget(id uuid.UUID) service.TargetKind {
	if _, ok := s.statuses[id]; ok {
		return service.TargetKindCharacter
	}
	if _, ok := s.walls[id.String()]; ok {
		return service.TargetKindWallSegment
	}
	return service.TargetKindUnknown
}

func (s *MatchSession) SetPieceSource(src PiecePositionSource) { s.pieceSource = src }

// SyncPlayerMemories seeds per-player memory from persisted records (nil seeds empty
// memories). Resets the visibility cache.
func (s *MatchSession) SyncPlayerMemories(mems []fog.PlayerMemory, mode fog.FogMode) {
	s.fogMode = mode
	s.memories = make(map[uuid.UUID]*fog.PlayerMemory, len(mems))
	for i := range mems {
		m := mems[i]
		s.memories[m.PlayerID] = &m
	}
	s.visCache = make(map[uuid.UUID][]service.VisibilityPolygon)
}

// memoryFor returns the existing memory for playerID, or lazily creates one.
func (s *MatchSession) memoryFor(playerID uuid.UUID) *fog.PlayerMemory {
	if s.memories == nil {
		s.memories = make(map[uuid.UUID]*fog.PlayerMemory)
	}
	m, ok := s.memories[playerID]
	if !ok {
		// mapUUID comes from SetMapUUID (Room, on StartMatch/RehydrateSession/loadBoard) —
		// the persistence-blocking TODO that used to sit here (MapID stuck at uuid.Nil,
		// colliding every player onto one row of the (match_id, map_id, player_id) unique
		// key) is resolved by T3 threading it through instead. uuid.Nil here now only means
		// "no board loaded yet", the same as before any SetMapUUID call.
		m = fog.NewPlayerMemory(playerID, s.matchUUID, s.mapUUID)
		s.memories[playerID] = m
	}
	return m
}

// losSetup monta o que o cálculo de LOS precisa: as paredes de visão (as reais mais as
// bordas do tabuleiro, que mantêm o polígono dentro do mapa em vez de vazar até maxRadius
// em toda direção aberta) e o raio máximo — a diagonal dos limites LOCAIS da grade (+20%),
// para que um mapa sem paredes ainda gere um polígono finito. Recorre a visRadius com CellSize 0.
func (s *MatchSession) losSetup(walls []mapentity.WallSegment) ([]service.WallSegmentLOS, float64) {
	losWalls := append(service.ToLOSWalls(walls), service.BoundaryLOSWalls(s.grid)...)
	minX, minY, maxX, maxY := mapservice.GridLocalBounds(s.grid)
	return losWalls, math.Hypot(maxX-minX, maxY-minY) * 1.2
}

// VisibilityFrom devolve o polígono de visão de um único ponto. É puro: não escreve no
// cache nem na memória de ninguém. Quem chama segura o lock da sala (leitura basta).
func (s *MatchSession) VisibilityFrom(pos service.Point2D) service.VisibilityPolygon {
	losWalls, maxRadius := s.losSetup(s.GetWalls())
	return service.ComputeVisibilityPolygon(pos, losWalls, maxRadius)
}

// RecomputeVisibility recomputes a player's LOS, caches the polygons, and (in explored
// mode) records every wall now in sight into that player's memory.
func (s *MatchSession) RecomputeVisibility(playerID uuid.UUID) ([]service.VisibilityPolygon, error) {
	walls := s.GetWalls()
	losWalls, maxRadius := s.losSetup(walls)

	var positions []service.Point2D
	if s.pieceSource != nil {
		positions = s.pieceSource.PlayerPiecePositions(playerID)
	}
	polys := make([]service.VisibilityPolygon, 0, len(positions))
	for _, pos := range positions {
		polys = append(polys, service.ComputeVisibilityPolygon(pos, losWalls, maxRadius))
	}

	// One call, after the loop: wallInLOS already iterates every polygon internally.
	// `walls`, never `losWalls` — the latter carries phantom board-edge segments that
	// must never enter a player's memory.
	if s.fogMode == fog.FogModeExplored {
		s.memoryFor(playerID).Remember(service.SeenWalls(walls, polys))
	}

	if s.visCache == nil {
		s.visCache = make(map[uuid.UUID][]service.VisibilityPolygon)
	}
	s.visCache[playerID] = polys
	return polys, nil
}

// RecomputeAllVisibility recomputes LOS for all participants.
func (s *MatchSession) RecomputeAllVisibility() error {
	for pid := range s.participants {
		if _, err := s.RecomputeVisibility(pid); err != nil {
			return err
		}
	}
	return nil
}

// GetVisibility returns the cached visibility polygons for a player.
func (s *MatchSession) GetVisibility(playerID uuid.UUID) []service.VisibilityPolygon {
	return s.visCache[playerID]
}

// InvalidateVisibilityCache clears all cached visibility polygons.
func (s *MatchSession) InvalidateVisibilityCache() {
	s.visCache = make(map[uuid.UUID][]service.VisibilityPolygon)
}

// RevealSecretDoor marks a wall as revealed (secret door is now visible to all)
// and invalidates the visibility cache so the next recompute sees the change.
func (s *MatchSession) RevealSecretDoor(wallID string) {
	if w, ok := s.walls[wallID]; ok {
		w.Revealed = true
		s.walls[wallID] = w
	}
	s.InvalidateVisibilityCache()
}

func (s *MatchSession) GetFogMode() fog.FogMode               { return s.fogMode }
func (s *MatchSession) GetCharToPlayer() map[string]uuid.UUID { return s.charToPlayer }

// GetPlayerMemory returns the player's memory, or nil when they have none yet.
func (s *MatchSession) GetPlayerMemory(playerID uuid.UUID) (*fog.PlayerMemory, bool) {
	m, ok := s.memories[playerID]
	return m, ok
}

func (s *MatchSession) GetAllPlayerMemories() []fog.PlayerMemory {
	out := make([]fog.PlayerMemory, 0, len(s.memories))
	for _, m := range s.memories {
		out = append(out, *m)
	}
	return out
}

// PlayerIDs returns the player UUIDs of all participants.
func (s *MatchSession) PlayerIDs() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(s.participants))
	for pid := range s.participants {
		out = append(out, pid)
	}
	return out
}
