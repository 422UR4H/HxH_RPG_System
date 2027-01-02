package game

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"log"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/actionwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	fogentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type RoomState string

const (
	RoomStateLobby RoomState = "lobby"
	// O banco confirmou o início. Só existe na sala, nunca no room_state.
	roomStateStarting RoomState = "starting"
	RoomStatePlaying  RoomState = "playing"
	RoomStateClosed   RoomState = "closed"
)

var (
	ErrNotMaster      = errtext.Sentence("Só o mestre pode fazer isso.")
	ErrAlreadyPlaying = errtext.Sentence("A partida já começou.")
	ErrRoomClosed     = errtext.Sentence("A partida está fechada.")
	// ErrMasterMovesByMasterAction and ErrPlayersMoveByAction are the two refusals a live
	// session gives handlePieceMoved/handlePieceRemoved (spec §4.3, "Quem move o quê", B14):
	// piece_moved/piece_removed are a LOBBY-ONLY pair of verbs. Once a match has a session,
	// the master places/moves/removes pieces through enqueue_master_action's move/remove
	// (Task 5), and a player only ever moves a piece by acting.
	ErrMasterMovesByMasterAction = errtext.Sentence("Durante a partida o mestre move as peças pela ação do mestre.")
	ErrPlayersMoveByAction       = errtext.Sentence("Os jogadores movem pelas ações do personagem.")
	// ErrPieceNotOwnedByPlayer is the lobby-phase refusal for a player's piece_moved: the
	// piece has to already exist, and its CURRENT CharacterID has to belong to the sender
	// (spec §4.3, "Quem move o quê" — "só peça existente de personagem dele"). It also covers
	// the payload trying to relabel the piece under a different CharacterID: a player moves
	// their own piece, they do not reassign whose piece it is.
	ErrPieceNotOwnedByPlayer = errtext.Sentence("Você só pode mover as suas próprias peças.")
	// ErrPlayersCannotRemovePieces is the lobby-phase refusal for a player's piece_removed:
	// the spec's table gives removal to the master only, in the lobby ("lobby | jogador |
	// piece_moved | ... não remove") — there is no ownership carve-out the way piece_moved has
	// one, a player never removes any piece, theirs or not.
	ErrPlayersCannotRemovePieces = errtext.Sentence("Só o mestre pode tirar peças do mapa.")
)

type IStartMatch interface {
	Start(ctx context.Context, matchUUID uuid.UUID, masterUUID uuid.UUID) error
}

type IKickPlayer interface {
	Kick(ctx context.Context, matchUUID uuid.UUID, playerUUID uuid.UUID, masterUUID uuid.UUID) error
}

type IInitMatchSession interface {
	Init(ctx context.Context, matchUUID uuid.UUID) (*matchsession.MatchSession, error)
}

type IOpenNextAction interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID) (*appmatch.OpenNextActionResult, error)
}

type IPullAction interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, actionID uuid.UUID) (*appmatch.PullActionResult, error)
}

type IEnqueueAction interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, playerUUID uuid.UUID, a *action.Action, chain *matchsession.ChainSpec) error
}

type IAttachReaction interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, callerUUID uuid.UUID, r *action.Action, chain *matchsession.ChainSpec) (*appmatch.AttachReactionResult, error)
}

type IOpenReaction interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, callerUUID, reactionID uuid.UUID) (*appmatch.OpenReactionResult, error)
}

type ICloseTurn = appmatch.ICloseTurn

type IChangeScene = appmatch.IChangeScene

type IEnqueueMasterAction interface {
	Execute(ctx context.Context, session *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, ma *action.MasterAction) error
}

type IEditAction = appmatch.IEditAction

type IAddLiveNPC = appmatch.IAddLiveNPC

type Room struct {
	// A reconexão troca o socket sem interromper o comando em curso.
	// Mudar de turno, encerrar a partida, interagir com uma parede e
	// retirar uma peça excluem os demais comandos do mestre. Outra aba
	// não pode mudar a visão entre a retirada e o aviso a quem via a peça.
	// O empurrão pode gravar a percepção antes de anunciar o movimento.
	// A nota de turno acrescenta uma ação ao turno sem r.mu.
	// O fim espera a inscrição inteira, inclusive ao pôr uma peça.
	// Se encerrar primeiro, a conexão já estará fechada ao soltar a trava.
	masterTurnMu sync.RWMutex
	// Sob a leitura de masterTurnMu, arrastar ou pôr uma peça toma
	// masterMoveMu para escrita até gravar o histórico e concluir os envios.
	// Outra aba não pode trocar a cena antes do registro nem esconder um NPC
	// entre a captura e a entrega do mapa do dono. Só add_npc passa direto.
	masterMoveMu sync.RWMutex
	// O início, sua retomada e a troca de mapa excluem os comandos de jogo e
	// o registro até entregar os retratos já filtrados. O chat independe do mapa.
	transitionMu sync.RWMutex
	// O registro, a recuperação da névoa e a mudança de visão por uma
	// parede excluem os avisos que dependem do mapa. Ordem de aquisição:
	// transitionMu, mapPublishMu, r.mu. Nenhum I/O sob mapPublishMu.
	mapPublishMu    sync.RWMutex
	lobbyAttachedAt time.Time
	lobbyEdits      uint64 // Última edição aplicada na sala, sob r.mu.
	lobbySaved      uint64 // Até onde o anexo atual já pode ser relido do banco.
	mapRevision     int64
	visitedMaps     []uuid.UUID
	matchUUID       uuid.UUID
	masterUUID      uuid.UUID
	state           RoomState
	clients         map[uuid.UUID]*Client
	// chainRevision numera as leituras das correntes (chainMessageLocked).
	chainRevision atomic.Uint64
	// pieces holds the authoritative in-memory board state. Updated on every
	// piece_moved / piece_removed. Sent to every new client on register so
	// late-joiners always see the current board.
	pieces     map[string]PieceMovedPayload     // keyed by piece_id
	walls      map[string]mapentity.WallSegment // in-memory runtime wall state; keyed by wall ID
	grid       mapentity.GridShape              // full grid shape; used for movement blocking and fog coords
	broadcast  chan []byte
	register   chan *Client
	unregister chan *Client
	stop       chan struct{}
	stopOnce   sync.Once
	// done is closed when Run returns — B7 (spec §4.6). Register and the unregister send in
	// ReadPump both select on it, so neither blocks forever against a Room whose goroutine
	// already exited: Register returns ErrRoomClosed instead of hanging on an unregister
	// channel nobody is draining anymore.
	done chan struct{}
	mu   sync.RWMutex
	// barsSeq stamps every bars_updated snapshot. Bumped under mu at the instant the snapshot
	// is taken, so the number orders the SNAPSHOTS, not the sends — broadcastBars sends after
	// releasing mu, and two broadcasts from two read pumps can reach a client out of order.
	// Every recipient's copy of one snapshot carries the same number.
	//
	// It starts at the clock (NewRoom), not at 0: the contract promises the counter never
	// restarts, and clients drop any seq lower than the highest they applied, across
	// reconnects. A Room that replaces another for the same match — the process restarted, or
	// the room emptied and closed itself in Run — would otherwise count from 0 again and lose
	// every snapshot to the old room's last one. Microseconds keep it below 2^53, exact as a
	// JavaScript number.
	barsSeq uint64
	// barsCacheMu protege playerBars. Ordem das travas: mu, depois barsCacheMu.
	barsCacheMu sync.Mutex
	// npcCardsMissingMu guarda npcCardsMissingLogged: os NPCs sem ficha na sessão já registrados
	// no log (npc_cards.go), para o log sair uma vez por NPC. Trava folha, depois de mu.
	npcCardsMissingMu     sync.Mutex
	npcCardsMissingLogged map[uuid.UUID]bool
	// playerBars is, per player, the bars view that player holds, as JSON with seq zero
	// (barsViewKey). broadcastBars compares each player's new view against theirs and skips
	// that player when nothing they may see changed (spec 2026-11-04 D1): a fresh seq with
	// nothing new in it would tell them that something secret just happened.
	//
	// Por jogador desde a Task 10 (decisão do dono 5): a vista de cada um lista só os
	// personagens que ele tem ou vê, então já não há uma cópia só para todos. O "stale" de
	// antes (alguém recebeu uma vista que nenhum bars_updated levou) vira a falta de entrada:
	// sem entrada, o próximo retrato vai a esse jogador mesmo que seja igual. Gravada por todo
	// retrato que vai ao jogador e por todo match_full_state que ele recebe; apagada quando ele
	// sai e, inteira, quando a sessão nasce. A new Room (restart) starts empty, so what it first
	// tells anyone is what defines it.
	playerBars map[uuid.UUID][]byte
	// boardLoaded is true once loadBoard has installed a board at least once for this Room (a
	// load that found no map attached does not count). It is what
	// narrows the master-reconnect half of "quando carrega" (spec §4.3) to a SINGLE load once
	// the match has started: in a lobby every master register
	// reloads regardless of this flag, but once playing, boardLoaded stops a reconnecting
	// master from silently resetting a live board out from under the session.
	boardLoaded bool
	// boardLoadFailed is true while the LAST loadBoard call ended in an error (false after any
	// call that returned without one, board or no map attached). Together with !hasBoardLocked it
	// means "this room has no board now and the table does not know why": every register then
	// retries the load, a player's included, and tells the registering client with
	// board_unavailable. Guarded by mu, like boardLoaded.
	boardLoadFailed bool
	// Com o mapa instalado, uma falha ao ler a exploração deixa só as
	// descobertas da sessão em memória até o próximo registro.
	partialMemory bool
	// mapUUID is the map the room's board belongs to — set from Board.MapUUID in loadBoard.
	// uuid.Nil means "no board loaded yet" (or no map attached at all), and persistBoard is a
	// no-op in that state: there is nothing to write a match_boards row FOR (spec §4.3).
	mapUUID uuid.UUID
	// bg is the board's own background, part of its portrait: loaded from Board.Bg in
	// loadBoard and preserved on every persistBoard save. nil means the board has no background.
	bg *mapentity.BgImage
	// persistMu ordena a captura e a gravação do tabuleiro entre ReadPumps,
	// tanto em persistBoard quanto em persistClosedTurn (na transação do
	// turno via PersistTurnClose). Assim os retratos chegam ao banco na
	// ordem da captura. A sala toma persistMu antes de r.mu e solta r.mu
	// entre capturar o retrato e confirmar a gravação.
	persistMu sync.Mutex
	// A ação que depende do resultado da Furtividade antes de anunciar seus leitores.
	// A conexão pode entrar enquanto a sala ainda grava o turno anterior.
	pendingSight uuid.UUID

	// pendingTurns is what happened inside each open turn and is written only with that turn's
	// close (turnWrites, owner decision 2026-10-01), keyed by turn. Guarded by mu.
	pendingTurns          map[uuid.UUID]*turnWrites
	unwrittenObservations []skilltest.Observation
	// unwrittenSheets and unwrittenRoundEnds are what a failed write left for the next one to
	// carry (unwritten.go). Guarded by mu.
	unwrittenSheets    map[uuid.UUID]*pendingSheet
	unwrittenRoundEnds []appmatch.RoundEnd
	// turnSheets marca, entre as unwrittenSheets, as fichas cujo HP pendente é SÓ de um turno (a
	// volta do Morto dentro dele, o dano da corrente no fechamento): esperam o fechamento dele. A
	// gravação do relógio as deixa de fora; tudo o mais pendente (sobras de uma gravação que falhou,
	// a cobrança) vai inteiro (Task 8, N-1). Uma ficha que também tem pendência de fora do turno
	// perde a marca: as barras vão com o livro dela. Protegido por mu.
	turnSheets map[uuid.UUID]bool
	// unwrittenStatusEffects são as mudanças de efeitos de status ainda não gravadas, em ordem:
	// as de fora de turno à espera do flushStatusEffects e as que uma gravação falha deixou
	// (unwritten.go). A próxima gravação — fora de turno ou o fechamento de um turno — leva
	// todas na frente das suas. Protegido por mu; só é descartado com persistMu.
	unwrittenStatusEffects []statuseffect.Write
	// unwrittenAutomatic são as cobranças dos status (o livro) e os testes automáticos ainda não
	// gravados: os de uma cobrança à espera da gravação do round (ou do turno) que a causou e os
	// que uma gravação falha deixou. Vão no próximo PersistRoundClose ou PersistTurnClose, na
	// frente do que ele traz. Protegido por mu; só é descartado com persistMu (charge.go).
	unwrittenAutomatic appmatch.AutomaticWrites
	// hitStunViewers são, do último turno fechado, os leitores do teste do atordoamento de cada
	// alvo (turno → par ficha e golpe → jogadores), para o corte do stun na resolução liquidada. Protegido por mu.
	hitStunViewers map[uuid.UUID]map[reactionPair][]uuid.UUID
	// hitDeaths são, do último turno fechado, os alvos que o Morto do fechamento (o golpe) matou
	// (turno → alvo), fixados antes da cobrança do mesmo comando: um alvo que a cobrança matou
	// depois não morreu no golpe e fica com o stun na resolução liquidada. Protegido por mu.
	hitDeaths map[uuid.UUID]map[uuid.UUID]bool
	// unwrittenSkillTests são os retratos de lotes de testes ainda não gravados — os de fora de
	// turno à espera do flushSkillTests e os que uma gravação falha deixou —, por lote, com o de
	// maior Version (D4). Protegido por mu; só é descartado com persistMu.
	unwrittenSkillTests map[uuid.UUID]skilltest.Batch
	// skillTestRollMissing é a preferência do mestre ("rolar por quem falta"), lida do
	// UserPrefRepo no registro do mestre e atualizada a cada conclusão. nil = ainda não lida.
	// Protegido por mu.
	skillTestRollMissing *bool
	// masterViewPieceID é a peça pela qual o mestre está vendo o tabuleiro
	// (watch_piece_view); "" é sem observação. Protegido por mu. Vive enquanto durar a conexão
	// do mestre: um socket novo do mestre nasce sem observação, e o front a reenvia.
	masterViewPieceID string
	// configuring são os cards "configurando a reação" ligados, por ficha e golpe (reaction_configuring.go).
	// Presença de UI: não é gravado. Sob r.mu.
	configuring map[reactionPair]configuringCard
	// Último retrato entregue ao mestre e a cada dono. Protegido por mu.
	optionViews map[uuid.UUID]ReactionOptionsUpdatedPayload
	guardViews  map[uuid.UUID][]FeintGuardPayload
	// statusViews é, por jogador e por personagem, o JSON da última lista de efeitos de status
	// que ele recebeu (status_effects.go): syncStatusViews só manda o que difere dela, e o
	// match_full_state a troca pelo que entregou. Protegido por mu.
	statusViews map[uuid.UUID]map[uuid.UUID][]byte

	session *matchsession.MatchSession

	// endedMsg é o match_ended desta sala, gravado por handleEndMatch junto do fim; não-nil =
	// partida encerrada: nenhum comando roda mais e quem ainda entrar recebe ele e o 4002.
	// Protegido por mu.
	endedMsg []byte

	// lastAdjust é a janela de fusão dos ajustes do relógio (clock.go); nil = fechada.
	// Protegido por mu.
	lastAdjust *clockAdjustMark
	// mergeGen conta os fechamentos da janela de fusão; clockSeq numera os retratos do relógio
	// anunciados (começa no relógio, como barsSeq, para não recomeçar numa sala nova).
	// Protegidos por mu.
	mergeGen uint64
	clockSeq uint64
	// clockPersistMu serializa retrato e escrita do relógio (persistClock). Ordem: persistMu →
	// mu em tudo que grava (tabuleiro, fechamento de turno, efeitos de status); só o end_match
	// segura as três, na cadeia clockPersistMu → persistMu → mu. Nada que segura persistMu
	// toma clockPersistMu.
	clockPersistMu sync.Mutex
	// resolutionAge conta os cálculos de turno: cada comando que recalcula a resolução o
	// avança na MESMA seção crítica (sob mu, write lock) que mudou a sessão, então a idade
	// segue a ordem real das mudanças (stampResolutionLocked). Protegido por mu.
	resolutionAge uint64
	// A interação com uma porta secreta pode ganhar permissão na chegada.
	// Até a sala aplicar o lote e fixar os leitores, a idade da primeira
	// prévia válida daquele turno fica em zero. Protegido por mu.
	doorPreview struct {
		turnID uuid.UUID
		age    uint64
	}
	// resolutionSendMu serializa os envios de resolution_updated, e sentResolutionAge é a
	// idade do mais novo já entregue ao mestre. Cálculos nascem em read pumps diferentes (a
	// abertura no do mestre, cada reação no de quem reagiu) e saem fora de mu: sem isto, um
	// retrato mais velho podia chegar DEPOIS de um mais novo (publishResolution). Ordem:
	// resolutionSendMu, depois mu.
	resolutionSendMu  sync.Mutex
	sentResolutionAge uint64
	// clockWriteGen conta os retratos do relógio entregues a uma gravação — persistClock e as
	// transações que também gravam match_clocks sem clockPersistMu (fechamento de turno, de
	// round, troca de cena, fim). O checkpoint assíncrono compara o seu com o corrente antes de
	// gravar e desiste se outro retrato saiu depois do dele (clockSnapshotForWriteLocked).
	// Atômico: alguns retratos saem sob r.mu.RLock.
	clockWriteGen atomic.Uint64
	// nowFn é a fonte do tempo real do relógio (RoomDeps.Now; nil = time.Now); a sessão recebe a
	// mesma quando RoomDeps.Now é dado, para haver uma fonte só.
	nowFn func() time.Time
	// clockCheckpointEvery é o intervalo do checkpoint do relógio rodando (Run).
	clockCheckpointEvery time.Duration
	// realTimeChargeEvery é o intervalo do tick do tempo real que cobra os status (Run, E8).
	realTimeChargeEvery time.Duration
	// realTimeBusy impede dois ticks do tempo real ao mesmo tempo (cada um roda numa goroutine).
	realTimeBusy atomic.Bool

	// O relógio que cobra (fase 3, PR 2; clock_charge.go). Protegidos por mu.
	//   - clockPreview: a prévia de agora (uma por vez; a nova troca a anterior).
	//   - dyingWarning: o tempo real parou antes de uma morte; some no próximo play, ajuste ou
	//     troca de cena.
	//   - deathAllowedAt: o play depois do dyingWarning — o tick cobra esse segundo sem parar.
	clockPreview   *clockPreview
	dyingWarning   *dyingWarning
	deathAllowedAt *time.Time
	// ending: o end_match planejou o fim e está gravando (fora de mu). Enquanto vale, o tempo real
	// não cobra (chargeRealTime). Protegido por mu.
	ending bool
	// A saída do mestre durante a gravação só gera pausa própria se o
	// fim falhar. O comando em curso recolhe a pausa sob r.mu.
	pauseOnEndFailure *clock.Pause
	// afterTickCharge, só em teste: roda no tick do tempo real logo depois da cobrança, já fora
	// de mu (a janela da N-2). nil em produção.
	afterTickCharge func()
	// afterTickPersist, só em teste: roda no tick do tempo real depois da gravação e antes de
	// decidir se avisa (a janela de um end_match que começa ali e falha). nil em produção.
	afterTickPersist func()
	// afterSessionWallUpdate permite pausar o teste entre as duas cópias da parede.
	afterSessionWallUpdate func()
	// Barreiras de teste antes de publicar a visão e avisar a remoção.
	afterWallNotice    func()
	afterMasterRemoval func()
	// afterMapSnapshot pausa o teste entre a captura sob r.mu e o filtro da névoa.
	afterMapSnapshot func()
	// beforeRegister pausa o teste depois que Run aceitou o registro e antes de tomar transitionMu.
	beforeRegister func()
	// beforeLobbyRemove pausa o teste depois de aceitar o comando do mestre.
	beforeLobbyRemove func()

	deps RoomDeps
}

func NewRoom(
	matchUUID, masterUUID uuid.UUID,
	deps RoomDeps,
) *Room {
	r := &Room{
		matchUUID:  matchUUID,
		masterUUID: masterUUID,
		state:      RoomStateLobby,
		clients:    make(map[uuid.UUID]*Client),
		pieces:     make(map[string]PieceMovedPayload),
		walls:      make(map[string]mapentity.WallSegment),
		grid:       mapentity.DefaultGrid(), // default; overridden by map_state_sync
		broadcast:  make(chan []byte, 256),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		deps:       deps,
		barsSeq:    uint64(time.Now().UnixMicro()),

		statusViews: make(map[uuid.UUID]map[uuid.UUID][]byte),

		nowFn:                deps.Now,
		clockSeq:             uint64(time.Now().UnixMicro()),
		clockCheckpointEvery: defaultClockCheckpointEvery,
		realTimeChargeEvery:  defaultRealTimeChargeEvery,
	}
	if deps.ClockCheckpointEvery > 0 {
		r.clockCheckpointEvery = deps.ClockCheckpointEvery
	}
	if deps.RealTimeChargeEvery > 0 {
		r.realTimeChargeEvery = deps.RealTimeChargeEvery
	}
	return r
}

// adoptSessionClockSource dá à sessão a fonte de tempo da sala, quando a sala tem uma
// injetada; sem ela as duas já são time.Now. O chamador segura r.mu.
func (r *Room) adoptSessionClockSource(session *matchsession.MatchSession) {
	if r.deps.Now != nil {
		session.SetNowFunc(r.deps.Now)
	}
}

func (r *Room) GetMatchUUID() uuid.UUID {
	return r.matchUUID
}

func (r *Room) GetState() RoomState {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.state
}

func (r *Room) GetSession() *matchsession.MatchSession {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.session
}

// RehydrateSession restaura uma partida já iniciada antes do primeiro registro.
// O primeiro registro carrega o mapa e consulta a exploração com o UUID
// dele. Uma falha só nessa consulta preserva a geometria da partida.
func (r *Room) RehydrateSession(ctx context.Context, session *matchsession.MatchSession) {
	r.mu.Lock()
	if r.session != nil {
		r.mu.Unlock()
		return // another goroutine already rehydrated
	}
	r.session = session
	r.adoptSessionClockSource(session)
	// Sessão nova: NPCs e Escondidos novos para os cards de NPC dos jogadores já na mesa.
	r.refreshNPCCardsLocked()
	wallSlice := make([]mapentity.WallSegment, 0, len(r.walls))
	for _, w := range r.walls {
		wallSlice = append(wallSlice, w)
	}
	r.session.SyncMapState(wallSlice, r.grid)
	r.session.SetPieceSource(r)
	r.session.SetStrikeReach(r.strikeReachableLocked)
	r.session.SetPerceptionPath(r.perceptionPathLocked)
	// fogMode fixo em explored: PENDENTE de configurações de partida.
	// FogMode é real e usado (filter_map_state.go decide memória de parede por ele), mas
	// o valor persistido em maps.fog_mode nunca chega aqui porque não existe ainda o
	// mecanismo de configuração de campanha/partida no backend — fog_mode será uma opção
	// que o mestre escolhe ao criar/editar a partida. Quando esse mecanismo existir, ler o
	// modo da configuração da partida e passar aqui. NÃO remover FogMode achando que é
	// código morto: isso eliminaria o modo `live` do produto.
	// Ver: System_X_System_React/docs/superpowers/specs/2026-08-06-tactical-map-refactor-design.md §3
	r.session.SyncPlayerMemories(nil, fogentity.FogModeExplored)
	for _, pid := range r.session.PlayerIDs() {
		if _, err := r.session.RecomputeVisibility(pid); err != nil {
			log.Printf("rehydrate recompute visibility for %s: %v", pid, err)
		}
	}
	r.state = RoomStatePlaying
	r.mu.Unlock()

	// The active pair is usually rows already — FindActiveSession rebuilt the session from them.
	// It is not when the match had none to find (started before B15, or the start-time write
	// failed): the session then opened a fresh pair, which becomes rows now, at birth (§4.5).
	r.ensureActiveSceneAndRound(ctx, "rehydrate")
}

func (r *Room) IsMaster(userUUID uuid.UUID) bool {
	return r.masterUUID == userUUID
}

// removeClient tira client da sala se ele ainda é a conexão registrada para o seu usuário, e
// diz se tirou. Sair o mestre apaga o ponto de vista dele (watch_piece_view): sem ninguém para
// receber, cada movimento pagaria uma linha de visão à toa. Toma r.mu; não manda nada.
func (r *Room) removeClient(client *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.clients[client.userUUID]
	if !ok || current != client {
		return false
	}
	delete(r.clients, client.userUUID)
	if r.IsMaster(client.userUUID) {
		r.masterViewPieceID = ""
	}
	// O que esta conexão recebeu de efeitos de status morre com ela; a próxima recomeça do
	// match_full_state.
	delete(r.statusViews, client.userUUID)
	delete(r.guardViews, client.userUUID)
	// As barras também: a próxima conexão recomeça do match_full_state dela.
	r.barsCacheMu.Lock()
	delete(r.playerBars, client.userUUID)
	r.barsCacheMu.Unlock()
	// Signal shutdown via done, never by closing send: a concurrent
	// SendMessage on a closed channel panics and kills the process.
	client.Close()
	return true
}

func (r *Room) ClientCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.clients)
}

// Register hands the client to Run's own goroutine. It returns ErrRoomClosed, instead of
// blocking forever, when Run has already returned (B7, spec §4.6) — the caller (handler.go)
// retries against a fresh room (master) or refuses the connection (player), exactly as if
// the room had never existed.
func (r *Room) Register(client *Client) error {
	select {
	case r.register <- client:
		return nil
	case <-r.done:
		return ErrRoomClosed
	}
}

func (r *Room) Broadcast(data []byte) {
	r.broadcast <- data
}

// O chat é igual para todos e independe do mapa. A ReadPump preserva
// a ordem do remetente esperando uma vaga sem segurar transitionMu.
// Run pode precisar dessa trava para terminar um registro antes de ler a fila.
func (r *Room) handleChat(client *Client, raw json.RawMessage) {
	var payload ChatPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para enviar a mensagem."))
		return
	}
	data, _ := json.Marshal(NewClientMessage(MsgTypeChatMessage, client.userUUID, payload))
	select {
	case r.broadcast <- data:
	case <-r.done:
	}
}

// O fim da partida ou o fechamento do lobby pode coincidir com a parada do hub.
func (r *Room) Stop() {
	r.signalStop(func() { close(r.stop) })
}

// Só uma chamada pode emitir o sinal, mesmo que o canal ainda esteja aberto.
func (r *Room) signalStop(signal func()) {
	r.stopOnce.Do(signal)
}

func (r *Room) Run() {
	// B7 (spec §4.6): done is closed exactly once Run has genuinely stopped servicing this
	// room's channels — every select alongside it (Register, ReadPump's unregister send) can
	// then stop waiting instead of blocking on a goroutine that is never coming back.
	defer close(r.done)
	checkpoint := time.NewTicker(r.clockCheckpointEvery)
	defer checkpoint.Stop()
	realTime := time.NewTicker(r.realTimeChargeEvery)
	defer realTime.Stop()
	for {
		select {
		case <-checkpoint.C:
			r.checkpointClock()

		case <-realTime.C:
			// O tempo real cobra os status segundo a segundo (E8). Em outra goroutine: grava e
			// anuncia, e o Run não pode parar de entregar o broadcast.
			go r.chargeRealTime()

		case client := <-r.register:
			if r.beforeRegister != nil {
				r.beforeRegister()
			}
			// Keep both snapshots and the queued projections on the same map revision.
			r.transitionMu.RLock()
			r.mu.Lock()
			// Só um início interrompido fecha a sala enquanto Run espera
			// nesta trava. Nos demais casos, conclua o registro já aceito.
			if r.state == RoomStateClosed && r.endedMsg == nil {
				r.mu.Unlock()
				r.transitionMu.RUnlock()
				client.Close()
				continue
			}
			// Se o início já foi confirmado, o tabuleiro de lobby não
			// pode aparecer nem substituir uma conexão que espera a sessão.
			if r.state == roomStateStarting {
				r.mu.Unlock()
				r.transitionMu.RUnlock()
				rejectPendingStart(client, r.IsMaster(client.userUUID))
				continue
			}
			old, hadOld := r.clients[client.userUUID]
			// B4 (spec §4.6): the same account connecting again — a second tab, a reload that
			// raced its own close — means the LAST connection wins. The old one is told and
			// closed BEFORE the new one is written into r.clients. Neither the send nor the
			// close runs with r.mu held: SendMessage/Close never touch the room's state.
			// Close() signals `done`, never closes `send` — the old client's own WritePump
			// flushes this error out before it tears the connection down, and the unregister
			// its ReadPump sends afterwards cannot remove the user: r.clients[userUUID]
			// points at the NEW client, so the pointer guard below skips the removal instead
			// of evicting the connection that replaced it (review focus 5).
			if r.endedMsg == nil && hadOld && old != client {
				r.mu.Unlock()
				old.SendMessage(NewErrorMessage(
					"connection_replaced", "Sua conta entrou de novo em outro lugar.",
				))
				old.Close()
				r.mu.Lock()
			}
			// Enquanto a exploração é lida, a mesa pode mover peças ou
			// trocar de mapa. Confira a revisão depois de voltar à leitura.
			if r.partialMemory && r.endedMsg == nil {
				session, mapID, rev := r.session, r.mapUUID, r.mapRevision
				r.mu.Unlock()
				r.transitionMu.RUnlock()
				ctx, cancel := r.contextUntilStop()
				mems, err := r.readPlayerMemories(ctx, mapID)
				cancel()
				r.transitionMu.RLock()
				if err == nil {
					r.mergePlayerMemories(session, mapID, rev, client.userUUID, mems)
				}
				r.mu.Lock()
			}
			isMaster := r.IsMaster(client.userUUID)
			// The board loads at the room's birth and, while still a lobby, on every master
			// reconnect — exactly the moment map_state_sync used to arrive in production
			// (spec §4.3, "Quem carrega", B14). After the pending-start check,
			// r.session == nil is still a lobby. !r.boardLoaded
			// narrows the OTHER case — session already live, because handler.go rehydrated
			// it before Register — to a single load, at birth.
			//
			// A failed load that never installed a board is retried by ANY connection, a
			// player's too: otherwise the table waits on the master reconnecting. An installed
			// board is never reloaded by a player — that would throw away the moves of an open
			// turn, which are only written at its close.
			//
			// "No board" is read from the board itself (hasBoardLocked), not from boardLoaded:
			// boardLoaded stays true after a lobby board is cleared (map detached over REST), and
			// a load that fails after that would otherwise leave the table waiting forever.
			noBoard := !r.hasBoardLocked()
			retryBoard := r.boardLoadFailed && noBoard
			shouldLoadBoard := (isMaster && (r.session == nil || !r.boardLoaded)) ||
				retryBoard || (r.session != nil && !r.boardLoaded && r.deps.MapDestination != nil)
			ended := r.endedMsg != nil
			r.mu.Unlock()

			var boardCleared, loadFailed bool
			if shouldLoadBoard && !ended {
				ctx, cancel := r.contextUntilStop()
				boardCleared, loadFailed = r.loadBoard(ctx)
				cancel()
			}
			if isMaster && !ended {
				r.loadSkillTestPreference(client.userUUID)
			}

			// A partir da inclusão em clients, até um aviso enviado antes de
			// capturar o primeiro mapa já teria este socket como destinatário.
			// As leituras acima ficam fora da trava de publicação.
			r.mapPublishMu.Lock()
			r.mu.Lock()
			// O fim pode ter sido gravado até durante a troca de conexão.
			// Confira na mesma seção que inclui o cliente na lista do fim.
			if endedMsg := r.endedMsg; endedMsg != nil {
				r.mu.Unlock()
				r.mapPublishMu.Unlock()
				sendMatchEnded(client, endedMsg)
				r.transitionMu.RUnlock()
				continue
			}
			r.clients[client.userUUID] = client
			// Esta conexão só terá uma oferta depois do retrato inicial ou de turn_opened.
			delete(r.optionViews, client.userUUID)
			delete(r.guardViews, client.userUUID)
			// Os cards de NPC desta conexão (só jogador): catálogo e Escondidos de agora, antes de
			// qualquer mensagem que lhe vá daqui em diante.
			r.refreshNPCCardsLocked()
			if isMaster {
				// Um socket novo do mestre nasce sem ponto de vista: o front reenvia o
				// watch_piece_view se ainda quiser assistir por uma peça.
				r.masterViewPieceID = ""
			}
			r.mu.Unlock()
			if shouldLoadBoard {
				// A load that just failed changed nothing on the board: repushing the map would
				// hand the others an empty map_full_state (clearing their board_unavailable
				// state with no board) or an identical copy of the board they already have. Only
				// the map repush is gated; the match_full_state one below does not depend on the
				// load succeeding.
				if !loadFailed {
					// Após a recarga, reenvie o mapa filtrado a quem já
					// estava na mesa (B14). Quem entra recebe o seu abaixo.
					// Copie as conexões para conferir as edições de cada uma
					// sem reter r.mu enquanto o mapa é filtrado.
					r.mu.RLock()
					clients := maps.Clone(r.clients)
					r.mu.RUnlock()
					for pid, c := range clients {
						if pid != client.userUUID {
							r.sendUpdatedMap(c)
						}
					}
					// O tabuleiro sob a peça que o mestre observa também pode ter acabado de mudar.
					r.pushMasterPieceView()
				}
				// match_full_state goes along, AFTER the map (the same order as the client's own
				// register below): the session may have just come alive under whoever was already
				// at the table — a server restart, with a player faster than the master's
				// rehydration, registered while r.session was nil and was greeted with no
				// match_full_state at all. Nothing else would ever send it. A lobby sends nothing here.
				//
				// Only on the MASTER's register: that is the one that follows RehydrateSession
				// (handler.go). A player's retry brings no new session, and the front reads every
				// match_full_state as a reconnection, so repushing it would reset the armed UI
				// of everyone at the table.
				if isMaster {
					r.mu.Lock()
					for pid, c := range r.clients {
						if pid != client.userUUID {
							r.sendMatchFullStateLocked(c)
						}
					}
					r.mu.Unlock()
				}
			}

			r.sendRoomState(client)
			r.mu.RLock()
			boardUnavailable := r.boardLoadFailed && !r.hasBoardLocked()
			// The board is the match's map: whenever the room HAS one, every connecting client
			// gets it — grid and bg included, even with no piece and no wall on it yet (a
			// bg-only map before anything is placed). Without it the client has nothing to draw
			// but the campaign map, which the match must never show. mapUUID is the guard
			// loadBoard itself sets; pieces/walls cover a board seeded in memory with no map.
			hasBoard := r.hasBoardLocked()
			r.mu.RUnlock()
			// A lobby board just cleared (its map was detached) is news too: this client may
			// still be drawing the old one, and a cleared board has no mapUUID any more.
			if hasBoard || boardCleared {
				msg := r.buildMapFullState(client.userUUID, r.IsMaster(client.userUUID))
				client.SendMessage(*msg)
			}
			// The load failed and the room has no board to show: say so where the
			// map_full_state would have gone, instead of leaving the client waiting forever.
			// The connection stays open; a later map_full_state replaces this state.
			if boardUnavailable {
				client.SendMessage(NewErrorMessage(
					"board_unavailable", boardUnavailableMessage,
				))
			}
			// map_full_state above covers the board and nothing else. A client that connects
			// or reconnects mid-combat still needs the bars, the round regime, the open turn
			// and — if they are the master — its resolution, or they sit blind until something
			// changes by luck.
			r.mu.Lock()
			sent := r.sendMatchFullStateLocked(client)
			r.mu.Unlock()
			r.mapPublishMu.Unlock()
			if !isMaster && retryBoard && !boardUnavailable {
				// O mapa voltou para quem já estava na mesa, mas só o recém-chegado recebeu o retrato.
				r.syncSight()
			}
			if sent {
				r.sendPendingMoves()
			}
			r.transitionMu.RUnlock()
			r.broadcastPlayerJoined(client)
			client.SetRoom(r)

		case client := <-r.unregister:
			// Só a saída da conexão atual remove o usuário e pausa o relógio.
			if r.removeClient(client) {
				r.dropConfiguringOf(client.userUUID)
				r.broadcastPlayerLeft(client)
				if r.IsMaster(client.userUUID) {
					r.pauseClockMasterLeft()
				}
			}

			// Uma conexão substituída ainda pode estar executando um comando
			// do mestre. Run precisa continuar atendendo registros e envios,
			// sem esperar a trava. Toda ReadPump que começou um comando já
			// instalou o defer de unregister. Ao soltar a trava e sair, ela
			// volta aqui e reavalia a sala vazia, mesmo se foi substituída.
			if r.ClientCount() == 0 && r.masterTurnMu.TryLock() {
				r.mu.Lock()
				r.state = RoomStateClosed
				dropped := r.describeDroppedTurnLocked()
				r.mu.Unlock()
				r.masterTurnMu.Unlock()
				logDroppedTurn(r.matchUUID, dropped)
				return
			}

		case message := <-r.broadcast:
			r.mu.RLock()
			for _, client := range r.clients {
				// Pelo livro de cards também (sendData): uma anotação de turno pode citar um NPC.
				// Ordem r.mu → livro, a mesma de refreshNPCCardsLocked.
				client.sendData(message)
			}
			r.mu.RUnlock()

		case <-r.stop:
			r.mu.Lock()
			r.state = RoomStateClosed
			for _, client := range r.clients {
				client.Close()
			}
			r.clients = make(map[uuid.UUID]*Client)
			dropped := r.describeDroppedTurnLocked()
			r.mu.Unlock()
			logDroppedTurn(r.matchUUID, dropped)
			return
		}
	}
}

// loadBoard carrega o tabuleiro sem desfazer uma edição do mesmo anexo no lobby.
// Antes, o mestre o enviava por map_state_sync (spec §4.3, "Quem carrega",
// B14). Run carrega ao criar a sala e a cada reconexão do mestre no lobby
// (ver boardLoaded). StartMatch também carrega na ReadPump do mestre antes
// de gravar o tabuleiro, pois o anexo pode mudar por HTTP com o lobby aberto.
//
// r.deps.LoadBoardUC == nil means the room has no board capability — every test built before
// B14 leaves it unset, and this is a no-op for them, same as every other optional dependency.
//
// A leitura no banco fica fora de r.mu. Só uma edição já gravada ANTES
// da consulta está garantida no resultado. A gravação pode terminar até
// entre a leitura e a instalação, por isso a referência é a do início.
//
// Returns (cleared, failed). failed is true when the read errored (boardLoadFailed was set).
// cleared is true when it CLEARED a lobby's board: the match has no map attached any more (it
// was detached over REST while the lobby was open), so the detached map's board must go — or
// the lobby keeps showing it, the session is built on its walls, and start_match writes a row
// for a map the match no longer has. The caller pushes the now-empty board to whoever needs it.
func (r *Room) loadBoard(ctx context.Context) (cleared, failed bool) {
	if r.deps.LoadBoardUC == nil {
		return false, false
	}
	r.mu.RLock()
	saved := r.lobbySaved
	r.mu.RUnlock()
	board, err := r.deps.LoadBoardUC.Load(ctx, r.matchUUID)
	var revision int64
	var visited []uuid.UUID
	if err == nil && r.deps.MapDestination != nil {
		revision, visited, err = r.deps.MapDestination.MapState(ctx, r.matchUUID)
	}
	if err != nil {
		log.Printf("load match board for match %s: %v", r.matchUUID, err)
		r.mu.Lock()
		r.boardLoadFailed = true
		r.mu.Unlock()
		return false, true
	}

	// Na retomada, a posição das peças e as paredes precisam valer mesmo
	// sem a exploração anterior. No início, resumeStart exige a leitura.
	r.mu.RLock()
	hasSession := r.session != nil
	r.mu.RUnlock()
	var mems []fogentity.PlayerMemory
	var memoryErr error
	if board != nil && hasSession {
		mems, memoryErr = r.readPlayerMemories(ctx, board.MapUUID)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.boardLoadFailed = false
	if r.state == RoomStateLobby && board != nil && board.MapUUID == r.mapUUID &&
		board.LobbyAttachedAt.Equal(r.lobbyAttachedAt) && saved != r.lobbyEdits {
		// O registro reenvia o mapa vivo, sem esperar a gravação em persistMu.
		return false, false
	}
	// Ao trocar ou remover o anexo por HTTP, as edições do vínculo
	// anterior deixam de contar, inclusive ao reanexar o mesmo mapa.
	r.lobbySaved = r.lobbyEdits
	r.mapRevision, r.visitedMaps = revision, visited
	if board == nil {
		// No map attached at all — nothing to load. A lobby that attaches a map later is
		// picked up by the NEXT master connect (or start_match), since boardLoaded only gates
		// the post-start case. And boardLoaded stays as it was: a load that installed nothing
		// is not the room's one load, or a playing room would never pick up a board that shows
		// up later.
		//
		// A LOBBY that still holds a board here had its map detached: the board is cleared,
		// mapUUID with it (so persistBoard is a no-op and start_match writes no row). A live
		// session's board is left alone — attach/detach are refused once the match started.
		if r.session == nil && (r.mapUUID != uuid.Nil || len(r.pieces) > 0 || len(r.walls) > 0) {
			r.pieces = map[string]PieceMovedPayload{}
			r.walls = map[string]mapentity.WallSegment{}
			r.grid = mapentity.GridShape{}
			r.bg = nil
			r.mapUUID = uuid.Nil
			return true, false
		}
		return false, false
	}
	r.installBoardLocked(board, mems)
	r.partialMemory = memoryErr != nil
	return false, false
}

func (r *Room) readPlayerMemories(ctx context.Context, mapID uuid.UUID) ([]fogentity.PlayerMemory, error) {
	if mapID == uuid.Nil || r.deps.MemoryLoader == nil {
		return nil, nil
	}
	mems, err := r.deps.MemoryLoader.FindByMatchMap(ctx, r.matchUUID, mapID)
	if err != nil {
		log.Printf("Falha ao ler a exploração da partida %s no mapa %s: %v", r.matchUUID, mapID, err)
		return nil, err
	}
	return mems, nil
}

// O registro já retomou a leitura de transitionMu. Ordene a união e o
// reenvio com os avisos e mapas das peças e paredes, sem esperar pela
// gravação de um comando que já enviou a nova posição.
func (r *Room) mergePlayerMemories(
	session *matchsession.MatchSession, mapID uuid.UUID, revision int64, joining uuid.UUID, mems []fogentity.PlayerMemory,
) {
	r.mapPublishMu.Lock()
	defer r.mapPublishMu.Unlock()
	r.mu.Lock()
	if r.session != session || r.mapUUID != mapID || r.mapRevision != revision || !r.partialMemory || r.endedMsg != nil {
		r.mu.Unlock()
		return
	}
	changed := make(map[uuid.UUID]bool)
	for _, m := range mems {
		live, ok := session.GetPlayerMemory(m.PlayerID)
		if !ok || m.MatchID != r.matchUUID || m.MapID != mapID {
			continue
		}
		before := len(live.Seen)
		maps.Copy(live.Seen, m.Seen)
		if len(live.Seen) > before {
			changed[m.PlayerID] = true
		}
	}
	r.partialMemory = false
	r.mu.Unlock()

	// Quem entra já receberá o mapa atualizado. A visão do mestre é completa.
	r.dispatchPerPlayer(func(pid uuid.UUID, master bool) *Message {
		if master || pid == joining || !changed[pid] {
			return nil
		}
		return r.buildMapFullState(pid, false)
	})
}

func (r *Room) installBoardLocked(board *matchboard.Board, mems []fogentity.PlayerMemory) {
	r.boardLoaded = true
	r.boardLoadFailed = false
	r.partialMemory = false
	if !slices.Contains(r.visitedMaps, board.MapUUID) {
		r.visitedMaps = append(r.visitedMaps, board.MapUUID)
	}
	pieces := make(map[string]PieceMovedPayload, len(board.Pieces))
	for _, p := range board.Pieces {
		payload, perr := pieceToPayload(p)
		if perr != nil {
			// A piece that will not convert is logged and skipped, not a reason to fail
			// loading the rest of the board.
			log.Printf("load match board for match %s: skipping piece %s: %v", r.matchUUID, p.ID, perr)
			continue
		}
		pieces[payload.PieceID] = payload
	}
	walls := make(map[string]mapentity.WallSegment, len(board.Walls))
	for _, w := range board.Walls {
		walls[w.ID] = w
	}
	r.pieces = pieces
	r.walls = walls
	r.grid = board.Grid
	r.mapUUID = board.MapUUID
	r.lobbyAttachedAt = board.LobbyAttachedAt
	r.bg = board.Bg

	if r.session != nil {
		wallSlice := append([]mapentity.WallSegment(nil), board.Walls...)
		r.session.SyncMapState(wallSlice, board.Grid)
		r.session.SetMapUUID(r.mapUUID)
		// Replaces whatever RehydrateSession seeded (none, today — see its own doc comment)
		// with the persisted rows, now that the real mapUUID is known. A restart's fog memory
		// comes back HERE, not in RehydrateSession itself (spec §4.3, §5).
		r.session.SyncPlayerMemories(mems, fogentity.FogModeExplored)
		// The board just changed, so every player's cached LOS is stale — the same
		// recompute map_state_sync's arm used to do after seeding.
		for _, pid := range r.session.PlayerIDs() {
			if _, verr := r.session.RecomputeVisibility(pid); verr != nil {
				log.Printf("load match board recompute visibility for %s: %v", pid, verr)
			}
		}
	}
}

// hasBoardLocked reports whether the room holds a board right now: a map's board (mapUUID is
// always set by loadBoard) or one seeded in memory with pieces/walls only. Caller holds r.mu.
const boardUnavailableMessage = "Não foi possível carregar o mapa. Entre de novo na partida."

func (r *Room) hasBoardLocked() bool {
	return r.mapUUID != uuid.Nil || len(r.pieces) > 0 || len(r.walls) > 0
}

// Durante o registro e o início, Run pode estar esperando a própria
// consulta terminar. A parada do Hub precisa cancelá-la por fora.
func (r *Room) contextUntilStop() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-r.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

func (r *Room) StartMatch(userUUID uuid.UUID) error {
	if !r.IsMaster(userUUID) {
		return ErrNotMaster
	}
	r.transitionMu.Lock()
	defer r.transitionMu.Unlock()

	// Com um registro à espera de transitionMu, Run não consegue atender
	// stop até terminar o início. A parada cancela a operação no banco.
	// A simples saída do socket do mestre não cancela a partida.
	ctx, cancel := r.contextUntilStop()
	defer func() {
		if ctx.Err() != nil {
			// A parada cancelou este início. Feche antes de soltar
			// transitionMu para quem já esperava pelo retrato.
			r.mu.Lock()
			r.state = RoomStateClosed
			r.mu.Unlock()
		}
		cancel()
	}()

	switch r.GetState() {
	case RoomStateLobby:
		if err := r.deps.StartMatchUC.Start(ctx, r.matchUUID, userUUID); err != nil {
			return err
		}
		r.mu.Lock()
		if r.state == RoomStateClosed {
			r.mu.Unlock()
			return ErrRoomClosed
		}
		r.state = roomStateStarting
		r.mu.Unlock()
	case roomStateStarting:
		// O início e o elenco já foram gravados pela tentativa anterior.
	default:
		return ErrAlreadyPlaying
	}
	return r.resumeStart(ctx)
}

// resumeStart exige transitionMu para escrita. Uma falha de leitura deixa
// a sala indisponível até o mestre repetir o comando ou se reconectar.
func (r *Room) resumeStart(ctx context.Context) error {
	// O anexo pode ter mudado por REST. Só a recarga após a confirmação
	// identifica o mapa ativo sem o carimbo do lobby. A gravação anterior
	// ao Init permite que a inscrição de NPCs consulte este tabuleiro.
	r.persistMu.Lock()
	_, failed := r.loadBoard(ctx)
	if !failed {
		r.persistBoardLocked(ctx, "start_match", false)
	}
	r.persistMu.Unlock()
	if failed {
		return errtext.Sentence(boardUnavailableMessage)
	}

	session, err := r.deps.InitSessionUC.Init(ctx, r.matchUUID)
	if err != nil {
		return err
	}

	// r.mapUUID is known by now: loadBoard just ran above, against the map attached NOW. Read
	// outside the lock, same shape every DB-round-trip-before-lock in this file uses.
	r.mu.RLock()
	mapUUID := r.mapUUID
	r.mu.RUnlock()
	mems, err := r.readPlayerMemories(ctx, mapUUID)
	if err != nil {
		return errtext.Sentence(boardUnavailableMessage)
	}

	r.mu.Lock()
	if r.state == RoomStateClosed {
		r.mu.Unlock()
		return ErrRoomClosed
	}
	r.session = session
	r.adoptSessionClockSource(session)
	// Sessão nova: NPCs e Escondidos novos para os cards de NPC dos jogadores já na mesa.
	r.refreshNPCCardsLocked()
	// The players at the table hold no bars yet: whatever the cache says, the next snapshot
	// goes to them (see the broadcastBars at the end of this function).
	r.barsCacheMu.Lock()
	r.playerBars = nil
	r.barsCacheMu.Unlock()
	wallSlice := make([]mapentity.WallSegment, 0, len(r.walls))
	for _, w := range r.walls {
		wallSlice = append(wallSlice, w)
	}
	r.session.SyncMapState(wallSlice, r.grid)
	r.session.SetPieceSource(r)
	r.session.SetStrikeReach(r.strikeReachableLocked)
	r.session.SetPerceptionPath(r.perceptionPathLocked)
	r.session.SetMapUUID(mapUUID)
	// fogMode fixo em explored: PENDENTE de configurações de partida.
	// FogMode é real e usado (filter_map_state.go decide memória de parede por ele), mas
	// o valor persistido em maps.fog_mode nunca chega aqui porque não existe ainda o
	// mecanismo de configuração de campanha/partida no backend — fog_mode será uma opção
	// que o mestre escolhe ao criar/editar a partida. Quando esse mecanismo existir, ler o
	// modo da configuração da partida e passar aqui. NÃO remover FogMode achando que é
	// código morto: isso eliminaria o modo `live` do produto.
	// Ver: System_X_System_React/docs/superpowers/specs/2026-08-06-tactical-map-refactor-design.md §3
	r.session.SyncPlayerMemories(mems, fogentity.FogModeExplored)
	// Persistence of whatever memory this recompute just grew happens through
	// persistBoard() at the next definitive board change (a turn closing, a wall
	// interaction, a master action) — not here. The playerMemoryRepo.Upsert TODO that
	// used to sit on this line is resolved by that path, not by adding a call here.
	for _, pid := range session.PlayerIDs() {
		if _, err := session.RecomputeVisibility(pid); err != nil {
			log.Printf("recompute visibility for %s: %v", pid, err)
		}
	}
	r.state = RoomStatePlaying
	// Quem saiu do lobby recebe match_started sem match_full_state.
	r.guardViews = make(map[uuid.UUID][]FeintGuardPayload, len(r.clients))
	for id := range r.clients {
		r.guardViews[id] = nil
	}
	r.mu.Unlock()

	// The scene and round the match starts on are rows from this moment, not from their first
	// closed turn (B15, spec §4.5) — a match whose first scene closes without a turn still has it.
	r.ensureActiveSceneAndRound(ctx, "start_match")
	r.recordInitialMap(ctx, mapUUID)
	if err := ctx.Err(); err != nil {
		return err
	}

	// Send match_started directly per-client (in order) so it always precedes the
	// per-player map_full_state that follows. Using the broadcast channel here would
	// race against the direct sends below.
	startedMsg := NewServerMessage(MsgTypeMatchStarted, struct{}{})
	r.dispatchPerPlayer(func(_ uuid.UUID, _ bool) *Message {
		m := startedMsg
		return &m
	})

	// Push the filtered full board state to each client (master unfiltered).
	r.dispatchPerPlayer(func(pid uuid.UUID, isMaster bool) *Message {
		return r.buildMapFullState(pid, isMaster)
	})
	// Depois do map_full_state do mestre, na mesma fila direta.
	r.pushMasterPieceView()
	// The bars from the first instant: every player holds the base view, so the enqueues
	// that follow — which change nothing a player may see — reach the master alone.
	r.broadcastBars(session)
	return nil
}

func (r *Room) KickPlayer(masterUUID uuid.UUID, playerUUID uuid.UUID) error {
	if !r.IsMaster(masterUUID) {
		return ErrNotMaster
	}

	if err := r.deps.KickPlayerUC.Kick(context.Background(), r.matchUUID, playerUUID, masterUUID); err != nil {
		return err
	}

	r.mu.Lock()
	client, ok := r.clients[playerUUID]
	if ok {
		delete(r.clients, playerUUID)
	}
	r.mu.Unlock()

	if ok {
		kickedMsg := NewServerMessage(MsgTypePlayerKicked, PlayerKickedPayload{
			UUID:     playerUUID,
			Nickname: client.nickname,
			Reason:   "kicked by master",
		})

		// A mensagem entra na fila ANTES do sinal de fechamento: a WritePump esvazia a fila e só
		// então escreve o quadro de fechamento, então o expulso lê player_kicked. Fecha-se pelo
		// done, nunca fechando send: outra goroutine pode ter pegado este cliente antes do delete
		// acima e estar enviando agora — enviar num canal fechado entra em pânico e derruba o
		// servidor do jogo com todas as mesas.
		client.SendMessage(kickedMsg)
		client.Close()

		data, _ := json.Marshal(kickedMsg)
		r.mu.RLock()
		for _, c := range r.clients {
			select {
			case c.send <- data:
			default:
			}
		}
		r.mu.RUnlock()
	}
	return nil
}

func (r *Room) CloseLobby(masterUUID uuid.UUID) error {
	if !r.IsMaster(masterUUID) {
		return ErrNotMaster
	}

	r.mu.RLock()
	state := r.state
	r.mu.RUnlock()
	if state != RoomStateLobby {
		return ErrAlreadyPlaying // room is not in lobby state
	}

	msg := NewServerMessage(MsgTypeLobbyClosed, struct{}{})
	data, _ := json.Marshal(msg)

	r.mu.RLock()
	for _, c := range r.clients {
		select {
		case c.send <- data:
		default:
		}
	}
	r.mu.RUnlock()

	r.Stop()
	return nil
}

func (r *Room) handleClientMessage(client *Client, rawMsg []byte) {
	var incoming Message
	if err := json.Unmarshal(rawMsg, &incoming); err != nil {
		client.SendMessage(NewErrorMessage("invalid_message", "Não entendi a mensagem. Recarregue a página."))
		return
	}
	var masterAction *masterActionRequest
	var masterActionErr error
	if r.IsMaster(client.userUUID) {
		exclusive := incoming.Type == MsgTypeOpenNextAction || incoming.Type == MsgTypePullAction ||
			incoming.Type == MsgTypeCloseTurn || incoming.Type == MsgTypeEndMatch
		if incoming.Type == MsgTypeEnqueueMasterAction {
			// Arrastar e pôr peças podem avançar durante add_npc. Decodifique
			// uma vez, mas só recuse depois das verificações comuns da sala.
			masterAction = new(masterActionRequest)
			masterActionErr = json.Unmarshal(incoming.Payload, masterAction)
			exclusive = masterAction.Move == nil || masterAction.Move.Forced ||
				masterAction.Remove != nil || masterAction.Interact != nil
		}
		if observe := r.deps.beforeMasterLock; observe != nil {
			observe(&r.masterTurnMu, exclusive)
		}
		if exclusive {
			r.masterTurnMu.Lock()
			defer r.masterTurnMu.Unlock()
		} else {
			r.masterTurnMu.RLock()
			defer r.masterTurnMu.RUnlock()
			if masterAction != nil {
				r.masterMoveMu.Lock()
				defer r.masterMoveMu.Unlock()
			} else if incoming.Type != MsgTypeAddNPC {
				r.masterMoveMu.RLock()
				defer r.masterMoveMu.RUnlock()
			}
		}
		select {
		case <-client.done:
			return
		default:
		}
	}
	if incoming.Type == MsgTypeStartMatch || incoming.Type == MsgTypeChat {
		if r.isMatchEnded() {
			client.SendMessage(NewErrorMessage("match_already_ended", matchsession.ErrMatchEnded.Error()))
		} else if incoming.Type == MsgTypeChat {
			r.handleChat(client, incoming.Payload)
		} else if err := r.StartMatch(client.userUUID); err != nil {
			client.SendMessage(NewErrorMessage("forbidden", gameErrorText(err)))
		}
		return
	}
	if incoming.Type == MsgTypeChangeMap {
		r.transitionMu.Lock()
		defer r.transitionMu.Unlock()
		r.handleChangeMap(client, incoming.Payload)
		return
	}
	r.transitionMu.RLock()
	defer r.transitionMu.RUnlock()
	if r.IsMaster(client.userUUID) && r.GetState() == roomStateStarting {
		// Esses comandos podem alterar ou enviar o tabuleiro e o elenco
		// mesmo sem sessão. Os demais mantêm as próprias recusas.
		switch incoming.Type {
		case MsgTypeMapStateSync, MsgTypeEnqueueMasterAction:
			client.SendMessage(NewErrorMessage("forbidden", ErrAlreadyPlaying.Error()))
			return
		case MsgTypeAddNPC:
			client.SendMessage(NewErrorMessage("game_error", "Esta partida não aceita NPCs agora."))
			return
		}
	}
	switch incoming.Type {
	case MsgTypePieceMoved, MsgTypePieceRemoved, MsgTypeWatchPieceView, MsgTypeEnqueueAction, MsgTypeAttachReaction, MsgTypeEnqueueMasterAction, MsgTypeEditAction:
		r.mu.RLock()
		rev := r.mapRevision
		r.mu.RUnlock()
		if (incoming.MapRevision == nil && rev != 0) || (incoming.MapRevision != nil && *incoming.MapRevision != rev) {
			client.SendMessage(NewErrorMessage("stale_map", "O mapa mudou. Confira o tabuleiro antes de tentar novamente."))
			return
		}
	}
	// Partida encerrada: o que ainda chegar pelas leituras abertas (o próximo quadro do próprio
	// mestre incluído) não roda.
	// O ajuste responde com requestId mesmo depois do fim e verifica o encerramento sob r.mu.
	if incoming.Type != MsgTypeAdjustStatusBar && r.isMatchEnded() {
		client.SendMessage(NewErrorMessage("match_already_ended", matchsession.ErrMatchEnded.Error()))
		return
	}
	// Atualizar as opções após recolher as correntes, mesmo se a mudança foi só do tabuleiro.
	defer r.syncReactionOptions()
	// O que uma corrente fez num caminho que não o devolve e que o comando não recolheu na
	// própria seção crítica (o enqueue, a troca de regime…):
	// recolhido no fim de todo comando, sucesso ou falha (drainChainHappeningLocked).
	defer r.drainChainsAfterCommand()

	switch incoming.Type {
	case MsgTypeKickPlayer:
		var kickPayload KickPlayerPayload
		if err := json.Unmarshal(incoming.Payload, &kickPayload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para expulsar o jogador."))
			return
		}
		if err := r.KickPlayer(client.userUUID, kickPayload.PlayerUUID); err != nil {
			client.SendMessage(NewErrorMessage("forbidden", gameErrorText(err)))
		}

	case MsgTypeOpenNextAction:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		// The write lock is held ACROSS Execute, not just around reading the pointer.
		// MatchSession has no lock of its own — r.mu is the only thing serializing it — and
		// this path mutates a lot of it: it closes a turn, resolves it, applies damage to
		// the target sheets, pops the priority queue and resolves the newly opened turn.
		// A player enqueueing an action at the same moment writes to that same queue.
		r.mu.Lock()
		session := r.session
		var result *appmatch.OpenNextActionResult
		var err error
		var resAge uint64
		var deaths closedDeaths
		var charge chargeNews
		var pendingChains, closedChains, openedChains chainNews
		var requeued []ActionQueuedPayload
		if session != nil {
			// O que sobrou de outro comando aconteceu no turno que vai fechar.
			pendingChains = r.drainChainHappeningLocked()
			// A fila como o mestre a tem: o fechamento e a abertura mexem nas mecânicas do fluxo
			// disputado, e a ação que espera na fila muda de velocidade (requeuedByLedgerLocked).
			queuedBefore := r.queuedSnapshotLocked(session)
			result, err = r.deps.OpenNextActionUC.Execute(context.Background(), session, r.masterUUID, client.userUUID)
			resAge = r.stampResolutionLocked()
			r.clearClockMergeLocked()
			// Também o fim do round que este comando fez (CloseRound só anota no acumulador) e a
			// cobrança dele: a recuperação que saiu re-deriva a fila (I-1 da revisão final).
			var roundCharge *matchsession.ChargeResult
			if result != nil {
				roundCharge = result.RoundCharge
			}
			requeued = r.requeuedByLedgerLocked(session, queuedBefore,
				append(result.ChangedLedgers(), chargedCharacters(roundCharge)...))
			if result != nil {
				r.awaitDoorPreviewLocked(result.OpenedTurn, result.Resolution)
				r.mirrorClosedWallDamageLocked(result.ClosedResolution)
				// O Morto do fechamento entra no turno que fechou, antes do persistClosedTurn.
				deaths = r.recordTurnCloseLocked(result.ClosedTurn, result.ClosedRound, turnCloseStatus{
					deaths: result.Deaths, deathDrops: result.DeathDrops,
					stuns: result.Stuns, stunDrops: result.StunDrops, stunTests: result.StunTests,
					restraints: result.Restraints, restraintDrops: result.RestraintDrops,
				})
				// A cobrança do round que o mesmo comando fechou (I-1), depois do fechamento do turno.
				charge = r.recordChargeLocked(result.RoundCharge, result.ClosedRound, result.ClosedTurn, nil)
				// As correntes que aconteceram no fechamento e na abertura, na mesma seção crítica.
				if result.OpenedTurn != nil {
					r.pendAmbushLocked(result.OpenedTurn.ActionRef())
				}
				closedChains, openedChains = r.transitionChainsLocked(
					result.ClosedTurn, result.ClosedChains, result.OpenedTurn, result.OpenedChain)
			}
		}
		r.mu.Unlock()
		r.announceChainNews(pendingChains)
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}

		// The closed half of the transition is handled BEFORE the error is reported, even when
		// Execute also failed: OpenNextActionUC.Execute only returns a non-nil result alongside
		// a non-nil error when the previous turn already closed and its damage already applied
		// (tr.Closed != nil) before the next one failed to open. That closed turn still needs
		// PersistTurnClose and its settled resolution_updated — losing them here would silently
		// drop a real turn from the table and from the Action History. The master still learns
		// the open failed, just after the table has the turn that actually ended.
		//
		// The bars go out on every exit past Execute, the failed ones included: a failed command
		// can still have closed the previous turn or changed what the views read. The price
		// itself freezes only when an action opens, so a failed open/pull leaks none (spec
		// 2026-11-04 D7). A player whose view did not change gets nothing
		// (playerBars).
		//
		// A ação da fila que mudou de velocidade vai ao mestre antes das barras, como na mudança de
		// status: as barras que seguem já são as da fila nova.
		r.announceRequeued(requeued)
		r.broadcastBars(session)
		if result != nil {
			if result.ClosedTurn != nil {
				closedTurn := result.ClosedTurn
				// Opening the next action is ALSO a close, so the escapes whose step waited for
				// this moment are walked here too — an escape whose outcome depended on which
				// verb the master happened to use would be a bug, not a rule. Before
				// persistClosedTurn (a DB round trip) and before announceOpenedTurn, so the
				// table sees the turn that ended finish moving before the next one starts.
				r.applyClosedEscapes(closedTurn, result.ClosedResolution)
				// O aviso do golpe acompanha o fechamento, depois das fugas.
				r.broadcastWallDamage(result.ClosedResolution)
				// The board — the escape's piece included — is written by persistClosedTurn, in the
				// turn's own transaction (spec §4.3, "Quando persiste"; owner decision 2026-10-01):
				// the board on disk and the turns on disk never disagree. Before announceOpenedTurn
				// below, so the next turn's opened move is not in this turn's board.
				// result.ClosedRound is set when this same call also ended the round — no action
				// left that can pay its price: the session's active round is then already its
				// successor, the turn belongs to the round it closed in, and the round's end and
				// the successor's birth go in the turn's transaction.
				r.persistClosedTurn(session, closedTurn, result.ClosedResolution, result.ClosedRound, result.Damaged)
				// The HP the close applied, to the master and to each damaged sheet's owner.
				// After the write, so nobody is told a number the database does not hold yet,
				// and before turn_closed: both are on the direct per-client lane now
				// (dispatchPerPlayer, since B2) and sent by this same goroutine, so send
				// order IS arrival order — sending this one first is what keeps "the bar
				// moved" from landing after "the turn ended".
				r.broadcastHpChanges(result.Damaged)
				// A morte que esse HP causou, antes do fim do turno (announceDeaths).
				r.announceDeaths(deaths)
				// As correntes das reações que aconteceram no fechamento, antes do fim do turno.
				r.announceChainNews(closedChains)
				r.announceTurnCloseTests(deaths)
				// The implicit close is announced exactly like the explicit one, in the same
				// place in the sequence close_turn puts it: after the escapes and the write,
				// before the settled resolution, and above all before the announceOpenedTurn
				// below — the table has to see this turn end before the next one begins.
				r.broadcastTurnClosed(closedTurn.GetID())
				// The settled resolution of the turn that just ended — this is the one whose
				// damage was actually applied.
				if result.ClosedResolution != nil {
					r.publishResolutionWithChain(closedTurn.GetID(), result.ClosedResolution, resAge, closedChains.settled)
				}
			}
		}

		if err != nil {
			// O turno fechado subiu o limite: o painel do mestre fica sabendo mesmo sem abertura.
			if result != nil && result.ClosedTurn != nil {
				r.announceClockLimit(session)
			}
			client.SendMessage(NewErrorMessage(clockErrorCode(err), gameErrorText(err)))
			return
		}

		// The round ended: no action pending could still pay its price, so it closed instead of
		// opening anything. Everyone is told — the regime and the bars are table state.
		if result.ClosedRound != nil {
			// Written before the table is told. Its end and the round born in its place (a row
			// from birth, B15) go together: when a turn closed in this same command,
			// persistClosedTurn above already wrote both in that turn's transaction; when none
			// did, they get a transaction of their own. Never one without the other.
			if result.ClosedTurn == nil {
				r.persistRoundClose(session, result.ClosedRound)
			}
			// A cobrança do round (já gravada com ele, ou pendente), antes do round_closed.
			r.announceCharge(charge)
			out := NewServerMessage(MsgTypeRoundClosed, RoundClosedPayload{
				RoundMode: string(result.ClosedRound.GetMode()),
			})
			data, _ := json.Marshal(out)
			// O round contado somou 1 s ao relógio ao fechar (1 round = 1 s): depois do
			// round_closed, pela mesma goroutine, para chegar nessa ordem.
			var clockData []byte
			if result.ClosedRound.IsCounted() {
				// Lido numa seção crítica depois da do Execute: seguro, os comandos do mestre são
				// serializados pela leitura única dele — nenhum outro mexe no relógio no meio.
				r.mu.RLock()
				to := session.Clock().Now(r.now())
				r.mu.RUnlock()
				clockData = r.clockChangedData(session, ClockChangePayload{
					Kind: "round", From: storyPtr(to.Add(-time.Second)), To: storyPtr(to), DeltaSeconds: 1,
				})
			}
			if clockData == nil && result.ClosedTurn != nil {
				// Round não contado: o turno que fechou subiu o limite, e só ele.
				clockData = r.clockChangedData(session, ClockChangePayload{Kind: "limit"})
			}
			r.broadcastInOrder(data, clockData)
			return
		}

		// Belt and braces: a successful call that opened nothing has nothing to announce.
		if result.OpenedTurn == nil {
			if result.ClosedTurn != nil {
				r.announceClockLimit(session)
			}
			return
		}

		r.announceOpenedTurn(session, result.OpenedTurn, result.Resolution, resAge, openedChains)
		// Fechar e abrir o turno subiram o limite (só em memória): o painel do mestre precisa
		// saber. Um anúncio só cobre os dois.
		r.announceClockLimit(session)

	case MsgTypeChangeRoundMode:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload ChangeRoundModePayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para trocar o regime do round."))
			return
		}
		// Write lock across Execute — the regime decides how every later selection is scored.
		// The regime the table is told is read back from the session under the same lock, not
		// echoed from the client's request: what is public is the round's actual state.
		//
		// The regime it had before, and the scene/round it was applied to, are read under that
		// same lock too: they are what the roundModeChanged event records (B15, spec §4.5).
		r.mu.Lock()
		session := r.session
		var err error
		var oldMode, newMode enum.RoundMode
		var modeScene *sceneentity.Scene
		var modeRound *roundentity.Round
		var modePause *clock.Pause
		var battleEnd settledStatus
		var battleEnded bool
		var feints []cancelledNotice
		var writes []*cancelledWrite
		var requeued []ActionQueuedPayload
		if session != nil {
			modeScene, modeRound = session.GetActiveScene(), session.GetActiveRound()
			oldMode = modeRound.GetMode()
			// O fim da batalha (Race → Free) derruba as mecânicas do fluxo disputado: a fila de antes,
			// para re-descrever ao mestre a ação que perdeu o bônus ou a penalidade.
			queuedBefore := r.queuedSnapshotLocked(session)
			modePause, err = r.deps.ChangeRoundModeUC.Execute(
				context.Background(), session, r.masterUUID, client.userUUID,
				enum.RoundMode(payload.Mode),
			)
			if err == nil {
				requeued = r.requeuedByLedgerLocked(session, queuedBefore, nil)
				newMode = session.GetActiveRound().GetMode()
				// Copies, taken after the switch: the record below writes them after the unlock.
				modeScene, modeRound = snapshotSceneAndRound(modeScene, modeRound)
				r.clearClockMergeLocked()
				// Fim da batalha: do turno disputado para o livre, a Guarda aberta sai (spec §10).
				// Na mesma seção crítica da troca; sem garantia de ordem entre o round_mode_changed (pista de difusão) e o status_effects_updated (pista direta).
				if oldMode == enum.Race && newMode == enum.Free {
					drops := session.TakeBattleFeints()
					feints = r.battleFeintNoticesLocked(drops)
					writes, _ = r.holdCancelledActionsLocked(drops, r.masterUUID, nil)
					battleEnd, battleEnded = r.endBattleStatusEffectsLocked(session)
				}
			}
		}
		r.mu.Unlock()
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		if err != nil {
			client.SendMessage(NewErrorMessage(clockErrorCode(err), gameErrorText(err)))
			return
		}
		// Recorded before the table is told, so the history never lags what the table saw.
		r.recordRoundModeChanged(session, modeScene, modeRound, oldMode, newMode)
		for _, w := range writes {
			r.writeCancelledAction(w)
		}
		r.announceBattleFeints(feints)
		// O retrato do relógio sai de seção crítica posterior à da troca: seguro, os comandos do
		// mestre são serializados pela leitura única dele.
		// A troca de regime pausa o relógio (clockRealTime) e sobe o limite; sem pausa, o
		// limite novo é gravado e anunciado sozinho (kind limit).
		clockData := r.announceClockPause(session, modePause, nil, "change_round_mode")
		if clockData == nil {
			r.persistClock(session, nil, "change_round_mode")
			clockData = r.clockChangedData(session, ClockChangePayload{Kind: "limit"})
		}
		out := NewServerMessage(MsgTypeRoundModeChanged, RoundModeChangedPayload{Mode: string(newMode)})
		data, _ := json.Marshal(out)
		r.broadcastInOrder(data, clockData)
		// A fila re-descrita vai antes das barras, como na mudança de status.
		r.announceRequeued(requeued)
		r.broadcastBars(session)
		if battleEnded {
			// Grava (fora de turno) e manda a cada um a lista nova, sem a Guarda aberta.
			r.announceStatusChange(battleEnd)
		}

	case MsgTypePullAction:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload PullActionPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para antecipar a ação."))
			return
		}
		// Write lock across Execute — same reason as open_next_action.
		r.mu.Lock()
		session := r.session
		var result *appmatch.PullActionResult
		var err error
		var resAge uint64
		var deaths closedDeaths
		var pendingChains, closedChains, openedChains chainNews
		var requeued []ActionQueuedPayload
		if session != nil {
			// O que sobrou de outro comando aconteceu no turno que vai fechar.
			pendingChains = r.drainChainHappeningLocked()
			// Como no open_next_action: a fila de antes, para re-descrever o que o comando mudou.
			queuedBefore := r.queuedSnapshotLocked(session)
			result, err = r.deps.PullActionUC.Execute(context.Background(), session, r.masterUUID, client.userUUID, payload.ActionID)
			if err != nil {
				r.mu.Unlock()
				r.announceChainNews(pendingChains)
				client.SendMessage(NewErrorMessage(clockErrorCode(err), gameErrorText(err)))
				return
			}
			resAge = r.stampResolutionLocked()
			r.clearClockMergeLocked()
			requeued = r.requeuedByLedgerLocked(session, queuedBefore, result.ChangedLedgers())
			if result != nil {
				r.awaitDoorPreviewLocked(result.OpenedTurn, result.Resolution)
				r.mirrorClosedWallDamageLocked(result.ClosedResolution)
				// O Morto do fechamento entra no turno que fechou, antes do persistClosedTurn.
				deaths = r.recordTurnCloseLocked(result.ClosedTurn, nil, turnCloseStatus{
					deaths: result.Deaths, deathDrops: result.DeathDrops,
					stuns: result.Stuns, stunDrops: result.StunDrops, stunTests: result.StunTests,
					restraints: result.Restraints, restraintDrops: result.RestraintDrops,
				})
				if result.OpenedTurn != nil {
					r.pendAmbushLocked(result.OpenedTurn.ActionRef())
				}
				closedChains, openedChains = r.transitionChainsLocked(
					result.ClosedTurn, result.ClosedChains, result.OpenedTurn, result.OpenedChain)
			}
		}
		r.mu.Unlock()
		r.announceChainNews(pendingChains)
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}

		r.announceRequeued(requeued)
		r.broadcastBars(session)
		if result != nil {
			if result.ClosedTurn != nil {
				closedTurn := result.ClosedTurn
				// Opening the next action is ALSO a close, so the escapes whose step waited for
				// this moment are walked here too — an escape whose outcome depended on which
				// verb the master happened to use would be a bug, not a rule. Before
				// persistClosedTurn (a DB round trip) and before announceOpenedTurn, so the
				// table sees the turn that ended finish moving before the next one starts.
				r.applyClosedEscapes(closedTurn, result.ClosedResolution)
				// O aviso do golpe acompanha o fechamento, depois das fugas.
				r.broadcastWallDamage(result.ClosedResolution)
				// The board — the escape's piece included — is written by persistClosedTurn, in the
				// turn's own transaction (spec §4.3, "Quando persiste"; owner decision 2026-10-01):
				// the board on disk and the turns on disk never disagree. Before announceOpenedTurn
				// below, so the next turn's opened move is not in this turn's board.
				r.persistClosedTurn(session, closedTurn, result.ClosedResolution, nil, result.Damaged)
				// The HP the close applied, to the master and to each damaged sheet's owner.
				// After the write, so nobody is told a number the database does not hold yet,
				// and before turn_closed: both are on the direct per-client lane now
				// (dispatchPerPlayer, since B2) and sent by this same goroutine, so send
				// order IS arrival order — sending this one first is what keeps "the bar
				// moved" from landing after "the turn ended".
				r.broadcastHpChanges(result.Damaged)
				// A morte que esse HP causou, antes do fim do turno (announceDeaths).
				r.announceDeaths(deaths)
				// As correntes das reações que aconteceram no fechamento, antes do fim do turno.
				r.announceChainNews(closedChains)
				r.announceTurnCloseTests(deaths)
				// The implicit close is announced exactly like the explicit one, in the same
				// place in the sequence close_turn puts it: after the escapes and the write,
				// before the settled resolution, and above all before the announceOpenedTurn
				// below — the table has to see this turn end before the next one begins.
				r.broadcastTurnClosed(closedTurn.GetID())
				// The settled resolution of the turn that just ended — this is the one whose
				// damage was actually applied.
				if result.ClosedResolution != nil {
					r.publishResolutionWithChain(closedTurn.GetID(), result.ClosedResolution, resAge, closedChains.settled)
				}
			}
		}

		// Belt and braces: a successful call that opened nothing has nothing to announce.
		if result.OpenedTurn == nil {
			if result.ClosedTurn != nil {
				r.announceClockLimit(session)
			}
			return
		}

		r.announceOpenedTurn(session, result.OpenedTurn, result.Resolution, resAge, openedChains)
		r.announceClockLimit(session)

	case MsgTypeEnqueueAction:
		var payload ActionPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido da ação."))
			return
		}
		// The two travel together or not at all. reactToId says "this is a reaction"; the kind
		// says what it costs. One without the other is a client that is going to be surprised.
		if (payload.ReactToID != uuid.Nil) != (payload.ReactionKind != "") {
			client.SendMessage(NewErrorMessage("invalid_action",
				"Uma reação precisa da ação a que responde e do tipo; uma ação não leva nenhum dos dois."))
			return
		}
		if payload.ActorID == uuid.Nil {
			client.SendMessage(NewErrorMessage("invalid_action", "Escolha o personagem que age."))
			return
		}
		r.mu.RLock()
		session := r.session
		r.mu.RUnlock()
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		// TODO: consider collapsing enqueue_action and attach_reaction into a single message type
		if payload.ReactToID != uuid.Nil {
			r.handleReaction(client, session, payload)
			return
		}
		a, err := buildAction(payload.ActorID, payload)
		if err != nil {
			client.SendMessage(NewErrorMessage("invalid_action", gameErrorText(err)))
			return
		}
		chain, err := chainSpecOf(payload)
		if err != nil {
			client.SendMessage(NewErrorMessage(actionErrorCode(err), gameErrorText(err)))
			return
		}
		if a.ReleaseEffectID != nil && chain == nil {
			chain = &matchsession.ChainSpec{}
		}
		r.aimChain(chain, client.userUUID)
		// A character's hand on a wall: only the kinds a character declares (lock, unlock and
		// reveal are the master's, through enqueue_master_action). The reach is checked below,
		// under the lock, after the move.
		if a.Interact != nil && !a.Interact.Kind.IsCharacterInteract() {
			client.SendMessage(NewErrorMessage("invalid_action",
				"Esse tipo de interação não é uma ação de personagem."))
			return
		}
		// Write lock across the board checks AND Execute: enqueueing pushes onto the priority
		// queue AND rolls the action's dice into it, both of which the master's open_next_action
		// reads. O fim da cadeia de movimentos (D3) é lido da fila nesta mesma seção crítica, então
		// a origem que a checagem de parede usa é a que EnqueueAction grava em From.
		//
		// The master's action_queued payload is built in the SAME critical section: once
		// Execute returns, `a` sits in the session's queue and belongs to the session, and
		// newActionQueuedPayload walks its pointer fields — after the unlock that read would
		// race whatever the master does to the queue next. It is also QUEUED to the sockets there
		// (sendEnqueuedLocked): after the unlock the master could open this very action first and
		// be told about it in the queue afterwards.
		r.mu.Lock()
		var refusalCode, refusal string
		// Para outra ficha, deixe a sessão recusar a autoria sem consultar a
		// peça, as paredes ou a Furtividade que o remetente pode desconhecer.
		if r.ownerOfLocked(a.GetActorID()) == client.userUUID {
			refusalCode, refusal = r.enqueueRefusalLocked(session, a)
			if a.Interact != nil && payload.Confirm && r.IsMaster(client.userUUID) {
				id := r.mapUUID
				a.Interact.ConfirmedMap = &id
			}
		}
		var errEnqueue error
		var errText string
		moves := a.HasRealMove()
		if refusalCode == "" {
			errEnqueue = r.deps.EnqueueActionUC.Execute(context.Background(), session, client.userUUID, a, chain)
			if errEnqueue == nil {
				r.sendEnqueuedLocked(client, session, a)
			} else {
				errText = r.actionErrorMessageLocked(errEnqueue, client.userUUID)
			}
		}
		r.mu.Unlock()
		if refusalCode != "" {
			client.SendMessage(NewErrorMessage(refusalCode, refusal))
			return
		}
		if errEnqueue != nil {
			client.SendMessage(NewErrorMessage(actionErrorCode(errEnqueue), errText))
			return
		}
		if moves {
			r.sendPendingMoves()
		}
		r.broadcastBars(session)

	case MsgTypeCancelAction:
		var payload CancelActionPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil || payload.ActionID == uuid.Nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para cancelar a ação."))
			return
		}
		// Write lock across Execute: cancelling takes the action out of the same queue
		// open_next_action and pull_action read. Nothing is sent under the lock.
		r.mu.Lock()
		session := r.session
		var err error
		var writes []*cancelledWrite
		var cancelledIDs []uuid.UUID
		if session != nil && r.deps.CancelActionUC != nil {
			var acts []*action.Action
			acts, err = r.deps.CancelActionUC.Execute(context.Background(), session, client.userUUID, payload.ActionID)
			// The record is built in this same critical section, so the turn it names is the one
			// open at the cancellation; with a turn open it is held for that turn's close.
			// Um registro por action: a pedida e as empilhadas nela (D5), cada uma como um
			// cancelamento pedido por quem pediu o primeiro.
			if err == nil {
				writes, cancelledIDs = r.holdCancelledActionsLocked(acts, client.userUUID, nil)
			}
		}
		r.mu.Unlock()
		if session == nil || r.deps.CancelActionUC == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		if err != nil {
			client.SendMessage(NewErrorMessage("game_error", gameErrorText(err)))
			return
		}
		// No turn open: written now, before the news goes out.
		for _, w := range writes {
			r.writeCancelledAction(w)
		}
		// The master decides what opens next, so they hear it first; the sender gets the same
		// news as the ack of their own request. A master cancelling an NPC's action is both —
		// one message, not two. The table only sees the public order change.
		// Um action_cancelled por action, em ordem de cadeia, e um bars_updated no fim.
		r.announceCancelled(client, cancelledIDs)
		r.broadcastBars(session)

	case MsgTypeConfiguringReaction:
		r.handleConfiguringReaction(client, incoming.Payload)

	case MsgTypeAttachReaction:
		var payload ActionPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido da ação."))
			return
		}
		if payload.ReactToID == uuid.Nil {
			client.SendMessage(NewErrorMessage("invalid_action", "Uma reação precisa da ação a que responde."))
			return
		}
		// The two travel together or not at all. reactToId says "this is a reaction"; the kind
		// says what it costs. One without the other is a client that is going to be surprised.
		if (payload.ReactToID != uuid.Nil) != (payload.ReactionKind != "") {
			client.SendMessage(NewErrorMessage("invalid_action",
				"Uma reação precisa da ação a que responde e do tipo; uma ação não leva nenhum dos dois."))
			return
		}
		if payload.ActorID == uuid.Nil {
			client.SendMessage(NewErrorMessage("invalid_action", "Escolha o personagem que age."))
			return
		}
		r.mu.RLock()
		session := r.session
		r.mu.RUnlock()
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		r.handleReaction(client, session, payload)

	case MsgTypeOpenReaction:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload OpenReactionPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para abrir a reação."))
			return
		}
		r.mu.RLock()
		session := r.session
		r.mu.RUnlock()
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		r.mu.Lock()
		result, err := r.deps.OpenReactionUC.Execute(context.Background(), session, client.userUUID, payload.ReactionID)
		resAge := r.stampResolutionLocked()
		turnID := session.CurrentTurnID()
		var notices map[*Client]Message
		var perception perceptionChange
		if err == nil {
			opened := *result.Opened
			perception = r.attackPerceptionLocked(opened, turnID)
			r.recordReactionSightLocked(turnID, opened)
			r.recordOpenedReactionMoveViews(turnID, opened)
			// A resposta do jogador pode substituir a padrão e levar os leitores
			// para outro ID assim que a trava sair. Projete a abertura agora.
			notices = r.openedReactionMessagesLocked(turnID, opened)
		}
		// A corrente da reação aconteceu ao abrir (OpenReaction a deixa pendente): Guarda,
		// leitores e action_chain_updated, anunciados depois do reaction_opened.
		chains := r.drainChainHappeningLocked()
		r.mu.Unlock()
		if err != nil {
			r.announceChainNews(chains)
			client.SendMessage(NewErrorMessage("game_error", gameErrorText(err)))
			return
		}
		// A percepção também pode recalcular o alcance e publicar
		// resolution_updated. Primeiro o mestre precisa conhecer a reação.
		for c, msg := range notices {
			c.SendMessage(msg)
		}
		r.announcePerception(perception)
		r.announceChainNews(chains)
		r.publishResolution(turnID, result.Resolution, resAge)
		// The reactor's speed just turned public: the players' bars show it from here on.
		r.broadcastBars(session)

	case MsgTypeEditAction:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload EditActionPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para editar a ação."))
			return
		}
		if payload.DamageSkill != nil {
			// Cliente antigo: a Força sempre mede o dano. Recusa inteira, sem aplicar o resto.
			client.SendMessage(NewErrorMessage("invalid_payload", "A perícia que mede o dano não pode ser trocada."))
			return
		}
		ma, err := buildEditAction(payload)
		if err != nil {
			client.SendMessage(NewErrorMessage("invalid_action", gameErrorText(err)))
			return
		}
		r.mu.RLock()
		session := r.session
		r.mu.RUnlock()
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		// Write lock across Execute: the edit mutates the action itself and re-derives the
		// open turn's resolution — the same surface open_next_action and close_turn mutate.
		//
		// An edit on a QUEUED action re-describes it to the master in the same critical
		// section, for the reason the enqueue arm builds its action_queued there: the action
		// belongs to the session's queue, and reading its pointers after the unlock would race
		// the next command.
		r.mu.Lock()
		if r.escapeLandingBlockedLocked(payload) {
			r.mu.Unlock()
			client.SendMessage(NewErrorMessage("move_blocked", wallBlockedMessage))
			return
		}
		var before statusBefore
		if ma.TargetID != nil {
			before.pieces = r.pieceSightLocked()
		}
		result, err := r.deps.EditActionUC.Execute(
			context.Background(), session, r.masterUUID, client.userUUID, ma, escapeLandingEditOf(payload))
		resAge := r.stampResolutionLocked()
		var perception perceptionChange
		if err == nil && !result.Queued && ma.TargetID != nil {
			perception = r.recordAmbushEditLocked(before)
			r.recordActionSightLocked(result.TurnID, r.now().UTC().Truncate(time.Microsecond), ma.TargetID...)
		}
		// Uma sentada que saiu (o mestre trocou os alvos) passa as âncoras para a action.
		followed := r.followAnchorsLocked()
		// A edição relê as correntes (a finta editada, um viés): o que elas fizeram, na mesma
		// seção crítica, anunciado depois do action_edited (ou do erro).
		chains := r.drainChainHappeningLocked()
		successor := session.OpenFeintSuccessor()
		r.mu.Unlock()
		r.syncStatusViews(followed)
		if err != nil {
			client.SendMessage(NewErrorMessage("game_error", gameErrorText(err)))
			r.announceChainNews(chains)
			return
		}
		client.SendMessage(NewServerMessage(MsgTypeActionEdited, ActionEditedPayload{
			TurnID: result.TurnID, ActionID: ma.ActionID,
		}))
		r.announcePerception(perception)
		r.announceChainNews(chains)
		if result.Queued {
			// The master's view of the action is replaced, never appended: action_queued for an
			// actionId the client already holds is an update. The order moves when the speed
			// did, so the bars go out too, each recipient their own view of them.
			r.announceQueued(ma.ActionID)
			r.broadcastBars(session)
			return
		}
		if successor != uuid.Nil {
			r.announceQueued(successor)
			r.broadcastBars(session)
		}
		r.publishResolution(result.TurnID, result.Resolution, resAge)

	case MsgTypeCloseTurn:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload CloseTurnPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para fechar o turno."))
			return
		}
		// Write lock across Execute — closing resolves the turn, applies damage to the target
		// sheets and advances every ledger. Exactly the same surface open_next_action mutates.
		r.mu.Lock()
		session := r.session
		var result *appmatch.CloseTurnResult
		var err error
		var turnID uuid.UUID
		var resAge uint64
		var deaths closedDeaths
		var pendingChains, closedChains chainNews
		var requeued []ActionQueuedPayload
		if session != nil {
			// O que sobrou de outro comando aconteceu no turno que vai fechar.
			pendingChains = r.drainChainHappeningLocked()
			turnID = session.CurrentTurnID()
			// O fechamento faz nascer o bônus do repelir e a penalidade do aparar: a fila de antes,
			// para re-descrever ao mestre a ação que mudou de velocidade.
			queuedBefore := r.queuedSnapshotLocked(session)
			result, err = r.deps.CloseTurnUC.Execute(
				context.Background(), session, r.masterUUID, client.userUUID, payload.Confirm)
			resAge = r.stampResolutionLocked()
			r.clearClockMergeLocked()
			requeued = r.requeuedByLedgerLocked(session, queuedBefore, result.ChangedLedgers())
			if err == nil && result != nil {
				r.mirrorClosedWallDamageLocked(result.Resolution)
				// O Morto do fechamento entra no turno que fechou, antes do persistClosedTurn.
				deaths = r.recordTurnCloseLocked(result.ClosedTurn, nil, turnCloseStatus{
					deaths: result.Deaths, deathDrops: result.DeathDrops,
					stuns: result.Stuns, stunDrops: result.StunDrops, stunTests: result.StunTests,
					restraints: result.Restraints, restraintDrops: result.RestraintDrops,
				})
				closedChains, _ = r.transitionChainsLocked(result.ClosedTurn, result.ClosedChains, nil, matchsession.ChainHappening{})
			}
		}
		r.mu.Unlock()
		r.announceChainNews(pendingChains)
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		if err != nil {
			client.SendMessage(NewErrorMessage("game_error", gameErrorText(err)))
			return
		}
		if len(result.Refused) > 0 {
			pending := make([]PendingReactionPayload, 0, len(result.Refused))
			for i := range result.Refused {
				pending = append(pending, PendingReactionPayload{
					ReactToID:  result.Refused[i].ReactToID,
					ReactionID: result.Refused[i].GetID(),
					ActorID:    result.Refused[i].GetActorID(),
					Kind:       string(result.Refused[i].ReactionKind),
				})
			}
			client.SendMessage(NewServerMessage(MsgTypeCloseTurnRefused,
				CloseTurnRefusedPayload{TurnID: turnID, PendingReactions: pending}))
			return
		}

		closedTurn := result.ClosedTurn
		// result.Resolution here is the SETTLED one — CloseTurnUC resolves the turn it just
		// closed, not a next one — the same resolution published below via publishResolution.
		//
		// The escapes that were waiting on their own test settle with it: this is the third
		// way a turn closes (open_next_action and pull_action are the other two) and all three
		// have to walk the piece, or an escape's outcome would depend on which verb the master
		// used. Before turn_closed goes out: piece_moved and turn_closed are both on the
		// direct per-client lane (dispatchPerPlayer) since B2, sent by this same goroutine, so
		// applying the escape's move first is what keeps the table from seeing the turn end
		// with the piece still in its old slot.
		r.applyClosedEscapes(closedTurn, result.Resolution)
		// O aviso do golpe acompanha o fechamento, depois das fugas.
		r.broadcastWallDamage(result.Resolution)
		// Same as the two implicit closes: the board — the escape's piece included — is written
		// by persistClosedTurn, in the turn's own transaction (spec §4.3).
		r.persistClosedTurn(session, closedTurn, result.Resolution, nil, result.Damaged)

		// Same place in the sequence the two implicit closes put it: after the write, before
		// turn_closed. See the comment there for why the order matters.
		r.broadcastHpChanges(result.Damaged)
		// A morte que esse HP causou, antes do fim do turno (announceDeaths).
		r.announceDeaths(deaths)
		r.announceChainNews(closedChains)
		r.announceTurnCloseTests(deaths)
		r.broadcastTurnClosed(closedTurn.GetID())
		r.publishResolutionWithChain(closedTurn.GetID(), result.Resolution, resAge, closedChains.settled)
		// A fila re-descrita vai antes das barras, como na mudança de status.
		r.announceRequeued(requeued)
		r.broadcastBars(session)
		// O fechamento subiu o limite (RaiseLimit(turn), só em memória): anunciado como nas
		// aberturas, sem evento.
		r.announceClockLimit(session)

	case MsgTypeChangeScene:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload ChangeScenePayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para trocar de cena."))
			return
		}
		// Validated against the enum's exact values (same pattern as skill/weapon names),
		// not just cast and stored: an unrecognized category used to sail through as a
		// string matching neither "battle" nor "roleplay", and would come back out that
		// way in scene_changed and match_full_state for every client to trip on.
		//
		// Before the lock on purpose: it reads nothing of the session, and validating under
		// the write lock would hold the whole room for a pure string check.
		category, err := enum.SceneCategoryFrom(payload.Category)
		if err != nil {
			client.SendMessage(NewErrorMessage("invalid_action", gameErrorText(err)))
			return
		}
		sceneClose := matchsession.SceneClose{
			BriefFinalDescription: payload.BriefFinalDescription,
			ConfirmLongSkip:       payload.ConfirmLongSkip,
		}
		if payload.StoryAt != nil {
			at, perr := clock.ParseStory(*payload.StoryAt)
			if perr != nil {
				client.SendMessage(NewErrorMessage("invalid_payload", "Hora da história inválida. Use o formato AAAA-MM-DDTHH:MM:SS."))
				return
			}
			sceneClose.StoryAt = &at
		}

		// The write lock is held ACROSS Execute, the same way open_next_action holds it and
		// for the same reason: ChangeScene closes the active scene and round and installs new
		// ones, and MatchSession has no lock of its own. This arm used to release the lock
		// before Execute and mutate the session unguarded — a real race against every reader
		// (buildMatchFullStateLocked serving a client that connects at that instant is the one the
		// race detector catches). The scene_changed payload is built in the SAME critical
		// section, because reading the new scene's fields after the unlock is the same race
		// one step later.
		r.mu.Lock()
		session := r.session
		var sceneWasPersisted bool
		var oldScene *sceneentity.Scene
		var oldRound *roundentity.Round
		var scenePayload SceneChangedPayload
		var newScene *sceneentity.Scene
		var newRound *roundentity.Round
		var oldEnd *appmatch.RoundEnd
		var scenePause *clock.Pause
		// O relógio antes do comando (o from do clock_changed kind scene) e o retrato depois
		// dele — gravado junto do fechamento do par antigo, na mesma transação.
		var clockFrom, clockTo time.Time
		var clockSnap clock.Snapshot
		// A cobrança dos status do trecho (fase 3, PR 2): uma cobrança clock do segundo do round
		// contado mais o salto; com perda de Vida, a prévia (hold) e nada muda.
		var hold *clockHold
		var charge chargeNews
		var feints []cancelledNotice
		if session != nil && payload.ConfirmPreview != nil &&
			(r.clockPreview == nil || r.clockPreview.id != *payload.ConfirmPreview) {
			r.mu.Unlock()
			client.SendMessage(NewErrorMessage("invalid_payload", previewGoneText))
			return
		}
		var requeued []ActionQueuedPayload
		if session != nil {
			// Captured BEFORE ChangeScene resets it.
			sceneWasPersisted = session.IsScenePersisted()
			clockFrom = session.Clock().Now(r.now())
			// A troca de cena derruba as mecânicas do fluxo disputado: a fila de antes, para
			// re-descrever ao mestre a ação que perdeu o bônus ou a penalidade.
			queuedBefore := r.queuedSnapshotLocked(session)
			var plan *matchsession.ChargePlan
			plan, hold, err = r.sceneChargeLocked(client, session, sceneClose, payload.ConfirmPreview)
			var res *matchsession.ChargeResult
			if err == nil && hold == nil {
				oldScene, oldRound, scenePause, res, err = r.deps.ChangeSceneUC.Execute(
					context.Background(), session,
					r.masterUUID, client.userUUID,
					category, payload.BriefInitialDescription, sceneClose, plan,
				)
			}
			// A cobrança da troca de cena também re-deriva a fila de quem ela tocou.
			requeued = r.requeuedByLedgerLocked(session, queuedBefore, chargedCharacters(res))
			if err == nil && hold == nil {
				if payload.ConfirmPreview != nil {
					r.clockPreview = nil
				}
				r.dyingWarning, r.deathAllowedAt = nil, nil
				// A cobrança é do round que fechou (a linha do livro leva o id dele).
				charge = r.recordChargeLocked(res, oldRound, nil, nil)
				drops := session.TakeBattleFeints()
				feints = r.battleFeintNoticesLocked(drops)
				// A troca já instalou a cena nova. O cancelamento pertence
				// à transação de fechamento da anterior.
				for _, a := range drops {
					if w := r.holdCancelledActionInLocked(a, r.masterUUID, nil, false, uuid.Nil, oldRound); w != nil {
						w.rec.SceneUUID = oldScene.GetID()
						r.unwrittenAutomatic.CancelledActions = append(r.unwrittenAutomatic.CancelledActions, w.rec)
					}
				}
				r.clearClockMergeLocked()
				clockTo = session.Clock().Now(r.now())
				clockSnap = r.clockSnapshotForWriteLocked(session)
				// Copies: they are written after the unlock (ensureSceneAndRoundRows).
				newScene, newRound = snapshotSceneAndRound(session.GetActiveScene(), session.GetActiveRound())
				if oldScene != nil && oldRound != nil && oldRound.GetFinishedAt() != nil {
					sc, rd := snapshotSceneAndRound(oldScene, oldRound)
					oldEnd = &appmatch.RoundEnd{Scene: sc, Round: rd}
					// The old pair was never a row (its birth write failed): there is nothing for
					// CloseSceneAndRound to close, but the pair happened. It becomes an unwritten
					// round end, and the new pair's write below carries it, closed, in its own
					// transaction (unwritten.go).
					if !sceneWasPersisted {
						r.markRoundEndUnwrittenLocked(*oldEnd)
					}
				}
				if activeScene := session.GetActiveScene(); activeScene != nil {
					scenePayload = SceneChangedPayload{
						SceneID:                 activeScene.GetID(),
						Category:                string(activeScene.GetCategory()),
						BriefInitialDescription: activeScene.BriefInitialDescription,
					}
				}
			}
		}
		r.mu.Unlock()

		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		if errors.Is(err, matchsession.ErrBriefFinalTooLong) {
			client.SendMessage(NewErrorMessage("invalid_payload", "O resumo final deve ter no máximo 255 caracteres."))
			return
		}
		if errors.Is(err, matchsession.ErrChargePlanStale) {
			client.SendMessage(NewErrorMessage(previewStale, gameErrorText(err)))
			return
		}
		if err != nil {
			client.SendMessage(NewErrorMessage(clockErrorCode(err), gameErrorText(err)))
			return
		}
		if hold != nil {
			r.deliverClockOutcome(client, session, clockOutcome{hold: hold})
			return
		}

		// Since B15 every scene and round is a row from birth, so sceneWasPersisted is true unless
		// the birth-time write itself failed (logged there). The check stays: closing a row that
		// was never written would be an UPDATE of nothing, and the flag is what says which case
		// this is. The old pair is closed BEFORE the new one is written, so the database never
		// holds two open scenes for the match — FindActiveSession reads the open one on a restart.
		// The close carries the old scene's final description and story end, and the clock, in
		// one transaction (spec §4); on the unwritten path the new pair's ensure carries them
		// (the end's scene snapshot, and PersistRoundClose's clock).
		if sceneWasPersisted && oldEnd != nil {
			if dbErr := r.closeSceneWithCharge(*oldEnd, &clockSnap); dbErr != nil {
				// Left open on disk, the old pair would sit next to the new one. Not just logged:
				// it becomes an unwritten round end, and the new pair's write right below closes it
				// in the same transaction — or, if that fails too, the next write does.
				log.Printf("CloseSceneAndRound FAILED — scene %s / round %s of match %s left open (kept for the next write): %v",
					oldEnd.Scene.GetID(), oldEnd.Round.GetID(), r.matchUUID, dbErr)
				r.mu.Lock()
				r.markRoundEndUnwrittenLocked(*oldEnd)
				r.mu.Unlock()
			}
		}
		// The new scene and its round are rows from this moment (B15, spec §4.5) — with any
		// round end still unwritten, the old pair's included, in the same transaction.
		r.ensureSceneAndRoundRows(session, newScene, newRound, "change_scene")
		// A troca de cena pausa o relógio (pause, com o clockRealTime, só se o tempo real
		// corria) e o move (scene: o segundo do round contado e o horário de fim que o mestre
		// deu): os dois vão depois do scene_changed, nessa ordem, na mesma goroutine.
		// O clockRealTime é do par que estava rodando (o antigo), não do que acabou de nascer.
		pauseData := r.announceClockPause(session, scenePause, oldEnd, "change_scene")
		if scenePause != nil {
			// A troca começa onde a pausa parou: o relógio lido antes do comando pode estar um
			// segundo atrás do to da pausa (virada de segundo entre as duas leituras).
			clockFrom = scenePause.To
		}
		sceneData := r.clockChangedData(session, ClockChangePayload{
			Kind: "scene", From: storyPtr(clockFrom), To: storyPtr(clockTo),
			DeltaSeconds: int64(clockTo.Sub(clockFrom) / time.Second),
		})

		out := NewServerMessage(MsgTypeSceneChanged, scenePayload)
		data, _ := json.Marshal(out)
		// A cobrança já foi gravada (no fechamento do par antigo) ou ficou pendente.
		r.announceCharge(charge)
		r.announceBattleFeints(feints)
		r.broadcastInOrder(data, pauseData, sceneData)
		// The new round has no price and no turn: everyone's bars changed here, and the players
		// are told now, not at the next secret send by anyone (spec 2026-11-04 D1).
		// A fila re-descrita vai antes das barras, como na mudança de status.
		r.announceRequeued(requeued)
		r.broadcastBars(session)

	case MsgTypeSetClockStart:
		r.handleSetClockStart(client, incoming.Payload)
	case MsgTypeAdjustClock:
		r.handleAdjustClock(client, incoming.Payload)
	case MsgTypeSetClock:
		r.handleSetClock(client, incoming.Payload)
	case MsgTypePlayClock:
		r.handlePlayClock(client)
	case MsgTypePauseClock:
		r.handlePauseClock(client)
	case MsgTypeAnnounceDying:
		r.handleAnnounceDying(client, incoming.Payload)
	case MsgTypeGetCombatSummary:
		r.handleGetCombatSummary(client)
	case MsgTypeEndMatch:
		r.handleEndMatch(client, incoming.Payload)

	case MsgTypeCancelLobby:
		if err := r.CloseLobby(client.userUUID); err != nil {
			client.SendMessage(NewErrorMessage("forbidden", gameErrorText(err)))
		}

	case MsgTypePieceMoved:
		// Relay piece moves per-player with fog-of-war filtering. Lobby-only, and
		// server-side piece ownership IS validated as of B14 (spec §4.3, "Quem move o
		// quê") — handlePieceMoved refuses a session outright and, in the lobby, a
		// player who does not own the piece's current CharacterID. See its own comment.
		var payload PieceMovedPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para mover a peça."))
			return
		}
		r.handlePieceMoved(client, payload)

	case MsgTypePieceRemoved:
		var payload PieceRemovedPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para tirar a peça."))
			return
		}
		r.handlePieceRemoved(client, payload)

	case MsgTypeMapStateSync:
		// OBSOLETE since B14 (spec §4.3, "Quem carrega"): the server now owns the board —
		// it loads it itself, in Run's register branch, at the moment this used to arrive.
		// Still accepted from the master and answered with the current map_full_state, so the
		// front that has not yet dropped this send (F13) gets a reply instead of silence, but
		// it WRITES NOTHING. Remove this arm once F13 ships.
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload MapStateSyncPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para sincronizar o mapa."))
			return
		}
		client.SendMessage(*r.buildMapFullState(client.userUUID, true))

	case MsgTypeWatchPieceView:
		// O mestre passa a ver o tabuleiro pelos olhos de uma peça (ou deixa de ver, com
		// pieceId vazio). A partir daqui o servidor reenvia piece_view sempre que a linha de
		// visão dela pode mudar (pushMasterPieceView).
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload WatchPieceViewPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para ver pela peça."))
			return
		}
		r.mu.Lock()
		if payload.PieceID == "" {
			r.masterViewPieceID = ""
			r.mu.Unlock()
			return
		}
		// Sem partida viva ou sem a peça no tabuleiro, o watch se apaga em silêncio. Depois de
		// um restart, o watch que o front manda no onopen chega antes de o tabuleiro carregar;
		// como o front o reenvia a cada match_full_state, um erro aqui só acenderia o banner do
		// mestre (e roubaria a atribuição do erro do último comando dele).
		_, known := r.pieces[payload.PieceID]
		if r.session == nil || !known {
			r.masterViewPieceID = ""
			r.mu.Unlock()
			return
		}
		r.masterViewPieceID = payload.PieceID
		r.mu.Unlock()
		if msg := r.buildPieceView(); msg != nil {
			client.SendMessage(*msg)
		}

	case MsgTypeEnqueueMasterAction:
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		if masterActionErr != nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para executar a ação do mestre."))
			return
		}
		if masterAction.Attack != nil {
			client.SendMessage(NewErrorMessage("invalid_action",
				"O mestre ataca por meio de um NPC."))
			return
		}
		r.mu.RLock()
		session := r.session
		r.mu.RUnlock()
		payload := masterAction.MasterActionPayload
		ma := buildMasterAction(client.userUUID, payload)
		// Every branch below that ACCEPTS the master action records it, the instant it is
		// applied, with what each player saw of it (spec §4.8, recordMasterAction). A refused one
		// is never recorded. edit_action has its own arm and never reaches here. With a turn
		// open, the record and the board save both wait for that turn's close and are written
		// with it (recordMasterAction, persistBoardOutsideTurn; owner decision, 2026-10-01).
		//
		// Piece: the master's drag, place or take-off (spec §4.3, "Master action de peça"). Before
		// the Interact branch: a piece action names a character, not a wall.
		if ma.Move != nil || payload.Remove != nil {
			r.applyMasterPieceAction(client, ma, payload.Remove != nil, payload.Move != nil && payload.Move.Forced)
			r.refreshStrikeReach()
			return
		}
		// Reveal: master-only secret-door reveal. Marks the wall revealed in the session
		// and broadcasts the full real WallSegment to ALL clients.
		if ma.Interact != nil && ma.Interact.Kind == action.InteractReveal && len(ma.TargetID) > 0 {
			revealed, views := r.revealSecretDoors(client, ma.TargetID)
			r.persistBoardOutsideTurn("wall_interact")
			if len(revealed) > 0 {
				r.recordMasterAction(masteraction.KindRevealWall,
					wallActionContent{WallIDs: revealed, Interact: string(ma.Interact.Kind)}, views)
			}
			return
		}
		// Wall interaction: handled in-memory + broadcast; does not go through the use case queue.
		if ma.Interact != nil && len(ma.TargetID) > 0 {
			// One record per changed wall, each with ITS OWN views: a batch can mix an ordinary
			// door the table saw with an unrevealed secret door nobody but the master saw, and a
			// single record listing both under the union of their views would hand the secret
			// door's id to every player who saw the ordinary one, through GET /history.
			type wallRecord struct {
				wallID string
				views  map[uuid.UUID]masteraction.View
			}
			var changed []wallRecord
			var lastApplied bool
			sight := r.beginWallSight()
			for i, targetID := range ma.TargetID {
				wallID := targetID.String()
				r.mu.RLock()
				_, exists := r.walls[wallID]
				r.mu.RUnlock()
				if !exists {
					// Last defense (spec §4.3): a wall the server does not know about answers
					// unknown_wall to the master instead of the silent skip this used to be.
					client.SendMessage(NewErrorMessage("unknown_wall",
						"Essa parede não está no mapa da partida."))
					continue
				}
				updated, ok := r.applyWallInteract(wallID, ma.Interact)
				if !ok {
					// The wall exists but the interact kind does not apply to it (lockpick,
					// examine — require a roll check, not yet handled). Not "unknown": the
					// server DOES know this wall, it just cannot act on this kind yet.
					continue
				}
				var views map[uuid.UUID]masteraction.View
				if ma.Interact.Kind == action.InteractDestroy {
					// Destroyed lives in the HP news, gated by line of sight to the wall — what
					// an attack that brought it down would have sent.
					sight.broadcastWallHpChanged(updated)
					views = r.sessionViews(seenWall(updated))
				} else {
					views = sight.broadcastWallStateChangedGated(wallID, updated.Open, updated.Locked)
				}
				changed = append(changed, wallRecord{wallID: wallID, views: views})
				// A próxima parede do lote já usa a visão e as descobertas desta mudança.
				lastApplied = i+1 == len(ma.TargetID)
				if !lastApplied {
					sight.update()
				}
			}
			r.refreshStrikeReach()
			if r.afterWallNotice != nil {
				r.afterWallNotice()
			}
			// Preserve a leitura de alcance antes do último recálculo.
			// Se só os primeiros alvos se aplicaram, a visão já está atual.
			if lastApplied || len(changed) == 0 {
				sight.update()
			}
			sight.finish()
			r.persistBoardOutsideTurn("wall_interact")
			for _, c := range changed {
				r.recordMasterAction(masteraction.KindWallInteract,
					wallActionContent{WallIDs: []string{c.wallID}, Interact: string(ma.Interact.Kind)}, c.views)
			}
			return
		}
		if session == nil {
			client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
			return
		}
		if err := r.deps.EnqueueMasterActionUC.Execute(context.Background(), session, r.masterUUID, client.userUUID, ma); err != nil {
			client.SendMessage(NewErrorMessage("game_error", gameErrorText(err)))
			return
		}
		// A turn note: it hangs on the open turn and emits nothing to the table as an action, so
		// nobody but the master saw it — no views (spec §4.8). There is always a turn open here
		// (EnqueueMasterAction refuses otherwise), so it is written with that turn's close.
		r.recordMasterAction(masteraction.KindTurnNote, payload, map[uuid.UUID]masteraction.View{})
		// Nota de turno: o mestre recebe o eco inteiro; cada jogador, sem os alvos que ele não vê (Escondido ou fora da visão; decisão do dono, 2026-12-07).
		// Cada payload é montado sob r.mu (seesCharacterLocked); o envio, na via direta, fora dela.
		type noteTo struct {
			c   *Client
			msg Message
		}
		r.mu.RLock()
		notes := make([]noteTo, 0, len(r.clients))
		for id, c := range r.clients {
			echo := MasterActionEnqueuedPayload(payload)
			if id != r.masterUUID {
				echo.TargetIDs = make([]uuid.UUID, 0, len(payload.TargetIDs))
				for _, tid := range payload.TargetIDs {
					if r.seesCharacterLocked(id, tid) {
						echo.TargetIDs = append(echo.TargetIDs, tid)
					}
				}
			}
			notes = append(notes, noteTo{c: c, msg: NewServerMessage(MsgTypeMasterActionEnqueued, echo)})
		}
		r.mu.RUnlock()
		for _, n := range notes {
			n.c.SendMessage(n.msg)
		}

	case MsgTypeSetVitalViewers:
		r.handleSetVitalViewers(client, incoming.Payload)
	case MsgTypeAdjustStatusBar:
		r.handleAdjustStatusBar(client, incoming.Payload)
	case MsgTypeApplyStatusEffect:
		r.handleApplyStatusEffect(client, incoming.Payload)
	case MsgTypeEditStatusEffect:
		r.handleEditStatusEffect(client, incoming.Payload)
	case MsgTypeRemoveStatusEffect:
		r.handleRemoveStatusEffect(client, incoming.Payload)
	case MsgTypeRelinkStatusEffect:
		r.handleRelinkStatusEffect(client, incoming.Payload)

	case MsgTypeSetPerceptionViewers, MsgTypeEditStealth, MsgTypeRequestSearch:
		r.handlePerception(client, incoming.Type, incoming.Payload)
	case MsgTypeSetHiddenAttackPolicy:
		r.handleSetHiddenAttackPolicy(client, incoming.Payload)
	case MsgTypeSetPerceptionRules:
		r.handleSetPerceptionRules(client, incoming.Payload)

	case MsgTypeRequestSkillTest:
		r.handleRequestSkillTest(client, incoming.Payload)
	case MsgTypeRollSkillTest:
		r.handleRollSkillTest(client, incoming.Payload)
	case MsgTypeDecideSkillTestSwap:
		r.handleDecideSkillTestSwap(client, incoming.Payload)
	case MsgTypeConcludeSkillTestBatch:
		r.handleConcludeSkillTestBatch(client, incoming.Payload)

	case MsgTypeEditChainTest:
		r.handleEditChainTest(client, incoming.Payload)
	case MsgTypeRemoveChainTest:
		r.handleRemoveChainTest(client, incoming.Payload)
	case MsgTypeAddChainTest:
		r.handleAddChainTest(client, incoming.Payload)
	case MsgTypeReorderChain:
		r.handleReorderChain(client, incoming.Payload)

	case MsgTypeAddNPC:
		// Puts an NPC into the match mid-game. It lives ALONGSIDE the REST POST /npcs, it does
		// not replace it: REST builds the roster before there is a room, this verb is for the
		// middle of one. It does not call the REST either — it runs the very same AddMatchNPCUC
		// (same guards, same match_participants write) and then injects the sheet into the live
		// session, so the database and the memory cannot drift apart over a second step the
		// front might forget.
		if !r.IsMaster(client.userUUID) {
			client.SendMessage(NewErrorMessage("forbidden", ErrNotMaster.Error()))
			return
		}
		var payload AddNPCPayload
		if err := json.Unmarshal(incoming.Payload, &payload); err != nil || payload.CharacterSheetUUID == uuid.Nil {
			client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido para pôr o NPC na partida."))
			return
		}
		r.enrollLiveNPC(client, payload.CharacterSheetUUID)

	default:
		client.SendMessage(NewErrorMessage("unknown_type", "Não reconheço essa operação."))
	}
}

// broadcastTurnClosed tells the table a turn ended. Three verbs close one: close_turn says so
// outright, and open_next_action and pull_action close the open turn on their way through.
// All three reach here, because which verb the master happened to use must not change what
// the table is told — the implicit close used to be silent, and an event list that shows
// turns beginning and never ending is the front's problem to reconcile, not the back's to
// create.
//
// DIRECT lane (dispatchPerPlayer), not r.broadcast, since B2 (design spec §4.2): the very
// next thing every caller sends is announceOpenedTurn's turn_opened, which is now projected
// PER RECIPIENT and therefore has to live on this same lane. Sending both from here, in this
// order, on the SAME lane, from the SAME goroutine, is what makes "turn_closed arrives before
// turn_opened" a guarantee instead of a usual case: with one lane and one sender, send order
// IS arrival order — there is no channel hop in between for a later, faster send to overtake.
// Before B2 this queued onto r.broadcast synchronously, ahead of turn_opened's own detached
// `go func` — safe only because both eventually rode the SAME channel; the day turn_opened
// needed per-recipient projection, dispatchPerPlayer was the only way to build it, and leaving
// this one behind on the channel would have let a fast direct-lane turn_opened overtake a
// turn_closed still waiting on Run()'s goroutine to pick it up.
//
// The payload is IDENTICAL for every recipient — nothing here is projected — so the builder
// below ignores both of dispatchPerPlayer's arguments.
func (r *Room) broadcastTurnClosed(turnID uuid.UUID) {
	out := NewServerMessage(MsgTypeTurnClosed, TurnClosedPayload{TurnID: turnID})
	r.dispatchPerPlayer(func(_ uuid.UUID, _ bool) *Message {
		msg := out
		return &msg
	})
}

// broadcastHpChanges usa a visão no envio. A trava protege a leitura e o enfileiramento
// sem bloqueio, como no estado inicial. Nenhum aviso antigo ultrapassa uma revogação.
func (r *Room) broadcastHpChanges(damaged []matchsession.DamagedCharacter) {
	if len(damaged) == 0 {
		return
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, d := range damaged {
		if d.Sheet == nil {
			continue
		}
		bar, ok := d.Sheet.GetAllStatusBar()[enum.Health]
		// Um segundo ajuste durante a gravação já substituiu esta variação.
		if !ok || bar.GetCurrent() != d.NewHP {
			continue
		}
		msg := NewServerMessage(MsgTypeCharacterHpChanged, CharacterHpChangedPayload{
			CharacterID: d.CharacterID, HP: d.NewHP, MaxHP: bar.GetMax(), HPChange: d.Delta,
		})
		for pid, c := range r.clients {
			if r.vitalAccessLocked(pid, d.CharacterID).visible() {
				c.SendMessage(msg)
			}
		}
	}
}

// turnActionWireLocked projects act to the wire cut this playerID/isMaster is entitled to AT
// TURN-OPEN TIME (isSettled=false, always — design spec §4.2, B2): the master keeps every
// number (actionwire.Full); everyone else — the actor's own owner included — gets the
// mechanics with the numbers cut (actionwire.Opened), only after service.ProjectAction's
// deny-list has already run (feint/trigger hidden from a third party while the turn stays
// open, closed reactions' label demoted). From carries no deny-list of its own — see its own
// doc — so ProjectAction has to run first, every time, for every non-master recipient.
//
// Then the move's WHERE, which no Level decides: move.from and move.position are the actor's
// piece leaving one cell and entering another, so a non-master who does not own the actor
// gets them only as far as the piece's own fog gate lets them (gatePieceMoveLocked, the
// decision the live relay makes) — the whole move, the origin alone, or neither. category
// stays: that the actor moves is public mechanics, where is not (owner decision 2026-10-01).
//
// origin is the cell the gate judges the piece as LEAVING. On the live turn_opened it is where
// the piece actually stood when the turn opened (applyOpenedMove) — the very origin the relay
// judged. The queued move's from is updated to that origin at execution,
// so a reconnect uses that same cell. And move.from only travels when it IS
// that origin: an "origin only" verdict on a cell the stale move.from does not name would
// otherwise hand out a slot the relay never showed this player.
//
// Shared by announceOpenedTurn (live turn_opened) and buildMatchFullStateLocked (OpenTurn on a
// reconnect's match_full_state), so a reconnecting client's snapshot can never disagree with
// the live event they may already have received — save for a change in their sight.
//
// The caller MUST hold r.mu (a read lock is enough): the gate reads r.pieces and the session's
// grid and visibility cache, and act's pointer fields point at live session memory (see
// announceOpenedTurn).
func (r *Room) turnActionWireLocked(act action.Action, pid uuid.UUID, v domainservice.Viewer, origin *[3]int) actionwire.Action {
	if v.IsMaster {
		return actionwire.From(act, actionwire.Full)
	}
	out := actionwire.From(domainservice.ProjectAction(act, v, false), actionwire.Opened)
	// O movimento que a corrente pulou na abertura não aconteceu: o jogador não o recebe (o dono
	// também não). Vale o valor da abertura, não o de agora: a peça não anda depois (§17.3d). O
	// mestre fica com move e o effect da corrente.
	if r.session != nil && moveSkippedAtOpen(r.session.Chain(act.GetID())) {
		out.Move = nil
	}
	if out.Move == nil || v.SeesAllOf(out.ActorID) {
		return out
	}
	view, ok := r.openedMoveViewLocked(pid, out.ActorID, out.Move.From, out.Move.Position, origin)
	if w := r.pendingTurns[r.openTurnIDLocked()]; w != nil {
		if act.ReactToID == uuid.Nil {
			view, ok = w.moveViews[pid]
		} else if views, exists := w.reactionMoveViews[act.GetID()]; exists {
			view, ok = views[pid]
		}
	}
	switch {
	case !ok:
		out.Move.From, out.Move.Position = nil, nil
	case view == masteraction.ViewLeft:
		out.Move.Position = nil
	}
	return out
}

// reactionWireLocked cuts an opened reaction for one recipient — the same rule as the turn's
// action (turnActionWireLocked), with the gate's origin at the reactor's piece NOW: a reaction
// never moves at the opening (an escape waits for the close, B13), so where the piece stands is
// both where it stood when the master opened it and what a reconnect can still read. A reaction
// carries no move.from (buildAction never derives one), so an "origin only" verdict leaves it
// with the category alone — position only reaches who sees the destination.
//
// Shared by the live reaction_opened and match_full_state's openTurn.reactions. The caller
// MUST hold r.mu (a read lock is enough).
//
// reactToId sai quando o autor do golpe, ação ou contra-ataque, está Escondido.
func (r *Room) reactionWireLocked(react action.Action, pid uuid.UUID, v domainservice.Viewer) actionwire.Action {
	origin, _ := r.pieceSlotOf(react.GetActorID().String())
	out := r.turnActionWireLocked(react, pid, v, origin)
	if r.visibleParentLocked(react.ReactToID, v) == uuid.Nil {
		out.ReactToID = nil
	}
	return out
}

// reactedActorLocked é o ator da action do turno atual cujo id é actionID. O chamador segura
// r.mu (leitura basta).
func (r *Room) reactedActorLocked(actionID uuid.UUID) (uuid.UUID, bool) {
	if r.session == nil || r.session.GetActiveRound() == nil {
		return uuid.Nil, false
	}
	t := r.session.GetActiveRound().CurrentTurn()
	if t == nil {
		return uuid.Nil, false
	}
	act := t.GetAction()
	if act.GetID() == actionID {
		return act.GetActorID(), true
	}
	if parent := t.ReactionRef(actionID); parent != nil && parent.ReactToID == act.GetID() {
		return parent.GetActorID(), true
	}
	return uuid.Nil, false
}

// openedMoveViewLocked is what recipient pid may see of an opened move's WHERE: full (from and
// position), left (from only), or nothing (false). It is the ONE decision behind both the
// live turn_opened/openTurn (turnActionWireLocked) and the verdict the history records for
// the move (recordOpenedMoveViews), so GET /history can only ever show a reader what this
// told them live (owner decision, 2026-10-01).
//
// The piece's fog gate (gatePieceMoveLocked) judges the move from origin, and a "left" verdict
// carries move.from only when move.from IS that origin — otherwise it would hand out a slot the
// relay never showed this player, so it is nothing instead (see turnActionWireLocked).
//
// The caller MUST hold r.mu (a read lock is enough).
func (r *Room) openedMoveViewLocked(pid, actorID uuid.UUID, from, to, origin *[3]int) (masteraction.View, bool) {
	view, ok := r.gatePieceMoveLocked(pid, actorID, origin, to)
	if !ok {
		return "", false
	}
	if view == masteraction.ViewLeft && (from == nil || origin == nil || *from != *origin) {
		return "", false
	}
	return view, true
}

// ownerOfLocked is the player who owns characterID in the session (an NPC maps to the master),
// uuid.Nil when nobody does. The caller MUST hold r.mu and r.session must not be nil.
func (r *Room) ownerOfLocked(characterID uuid.UUID) uuid.UUID {
	return r.session.GetCharToPlayer()[characterID.String()]
}

// recordOpenedMoveViews records, for the turn that just opened, what each session player saw
// of its move — openedMoveViewLocked from the same origin the live turn_opened is judged on —
// and holds it with the turn (turnWrites.moveViews), to be written by PersistTurnClose with the
// action (action_move_viewers). The history projects the move by it: nothing is recomputed at
// read time, when the fog is no longer that moment's.
//
// Only while that turn is still the open one: a turn already closed by a racing close has been
// drained, and an entry written now would never be. The caller must NOT hold r.mu.
func (r *Room) recordOpenedMoveViews(opened *turnentity.Turn, origin *[3]int, moveSkipped bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	turnID := opened.GetID()
	if r.openTurnIDLocked() != turnID {
		return
	}
	// Under the lock: the copy's Move points at live session memory (announceOpenedTurn).
	act := opened.GetAction()
	// Um movimento que a corrente derrubou não aconteceu (§17.3d): ninguém o viu, e o histórico
	// não pode mostrar um movimento que não houve.
	// A imitação também teve origem e destino visíveis, embora a peça tenha ficado.
	if act.Move == nil || act.Move.Unplaced || moveSkipped {
		return
	}
	actorID, from, to := act.GetActorID(), act.Move.From, act.Move.Position
	r.turnWritesLocked(turnID).moveViews = r.sessionPlayerViewsLocked(r.ownerOfLocked(actorID), func(pid uuid.UUID) (masteraction.View, bool) {
		return r.openedMoveViewLocked(pid, actorID, from, &to, origin)
	})
}

// recordActionSightLocked fixa quem percebia cada personagem quando ele
// entrou na ação. Trocar de alvo não esconde retroativamente o que a mesa viu.
func (r *Room) recordActionSightLocked(turnID uuid.UUID, targetedAt time.Time, chars ...uuid.UUID) {
	w := r.turnWritesLocked(turnID)
	if w.actionSeen == nil {
		w.actionSeen = make(map[uuid.UUID]bool)
	}
	for _, id := range chars {
		if w.actionSeen[id] {
			continue
		}
		w.actionSeen[id] = true
		if hidden, ok := r.hiddenRecordLocked(id); ok {
			if w.actionHiddenFrom == nil {
				w.actionHiddenFrom = appmatch.HiddenFrom{}
			}
			hidden.TargetedAt = targetedAt
			w.actionHiddenFrom[id] = hidden
		}
	}
}

// A primeira abertura fixa a lista de quem via o reator. Uma entrada
// vazia também conta, inclusive se o mestre reabrir a reação.
func (r *Room) recordReactionSightLocked(turnID uuid.UUID, react action.Action) {
	w := r.turnWritesLocked(turnID)
	if w.reactionHiddenFrom == nil {
		w.reactionHiddenFrom = map[uuid.UUID]appmatch.HiddenFrom{}
	}
	if _, recorded := w.reactionHiddenFrom[react.GetID()]; !recorded {
		w.reactionHiddenFrom[react.GetID()] = r.hiddenFromOfLocked(react.GetActorID())
	}
}

// O chamador segura r.mu desde a abertura. A mensagem já leva uma cópia
// serializada, inclusive dos campos que apontam para a reação do turno.
func (r *Room) openedReactionMessagesLocked(turnID uuid.UUID, opened action.Action) map[*Client]Message {
	notices := make(map[*Client]Message, len(r.clients))
	for pid, c := range r.clients {
		v := r.viewerFor(pid, r.IsMaster(pid))
		p := ReactionOpenedPayload{TurnID: turnID, ActorHidden: v.HiddenReactions[opened.GetID()]}
		if !p.ActorHidden {
			p.ReactionID = opened.GetID()
			p.Reaction = r.reactionWireLocked(opened, pid, v)
		}
		notices[c] = NewServerMessage(MsgTypeReactionOpened, p)
	}
	return notices
}

// Na abertura, o escape mostra a intenção. Mesmo sem rolar movimento, ele
// pode falhar e só applyClosedEscapes desloca a peça no fechamento (B13).
// Guarde o que cada jogador viu do destino para o histórico. O chamador
// segura r.mu para registrar e projetar a mesma leitura.
func (r *Room) recordOpenedReactionMoveViews(turnID uuid.UUID, react action.Action) {
	if r.openTurnIDLocked() != turnID {
		return
	}
	if react.Move == nil {
		return
	}
	// from is the reaction's own move.from, as the wire path (turnActionWireLocked) passes it:
	// none today (buildAction never derives one), but the recorded verdict and the live one
	// must not be able to diverge the day one carries it.
	actorID, from, to := react.GetActorID(), react.Move.From, react.Move.Position
	origin, _ := r.pieceSlotOf(actorID.String())
	views := r.sessionPlayerViewsLocked(r.ownerOfLocked(actorID), func(pid uuid.UUID) (masteraction.View, bool) {
		return r.openedMoveViewLocked(pid, actorID, from, &to, origin)
	})
	w := r.turnWritesLocked(turnID)
	if w.reactionMoveViews == nil {
		w.reactionMoveViews = map[uuid.UUID]map[uuid.UUID]masteraction.View{}
	}
	if _, exists := w.reactionMoveViews[react.GetID()]; !exists {
		w.reactionMoveViews[react.GetID()] = views
	}
}

// moveFromOf is the opened move's actual origin, nil when it has no Move or no origin.
func moveFromOf(a action.Action) *[3]int {
	if a.Move == nil {
		return nil
	}
	return a.Move.From
}

// gatePieceMoveLocked is pieceMoveView — the live relay's fog gate — for one character's piece
// going from `from` to `to`, as recipient pid sees it RIGHT NOW: their cached visibility
// polygons, the session's grid (cell centres, as the wall check reads them), and the piece's
// own visible flag. It is the one place the wire's move.from/position (turn_opened, openTurn)
// and a settled escape's landing ask "may this player know where the piece went", so those
// surfaces cannot drift from what piece_moved/piece_removed told the same player.
//
// nil from means no known origin (only the destination can be seen); nil to means no
// destination (only the origin can) — never cell (0,0).
//
// The piece is hidden — nothing for that player — when it is visible:false or its character is
// Hidden from pid (pieceHiddenForLocked), and also when the character has NO piece on the
// board: applyMove then moves nothing and the relay tells nobody anything, so neither may this.
//
// No session (the lobby) means no fog: everything is visible, as relayPieceMove has it.
//
// The caller MUST hold r.mu (a read lock is enough): it reads r.pieces and session state.
func (r *Room) gatePieceMoveLocked(pid, characterID uuid.UUID, from, to *[3]int) (masteraction.View, bool) {
	if r.session == nil {
		return masteraction.ViewFull, true
	}
	pieceID := r.pieceOfLocked(characterID.String())
	if pieceID == "" {
		return "", false
	}
	// Escondida para pid — visible:false ou o personagem Escondido fora da lista dele.
	if r.pieceHiddenForLocked(pid, r.pieces[pieceID]) {
		return "", false
	}
	grid := r.session.GetGrid()
	polys := r.session.GetVisibility(pid)
	var oldPt domainservice.Point2D
	if from != nil {
		ox, oy := mapservice.SlotCenterToLocal(from[0], from[1], grid)
		oldPt = domainservice.Point2D{X: ox, Y: oy}
	}
	if to == nil {
		// No destination to see: only the origin can decide, and only as "left".
		if from != nil && domainservice.IsVisible(oldPt, polys) {
			return masteraction.ViewLeft, true
		}
		return "", false
	}
	nx, ny := mapservice.SlotCenterToLocal(to[0], to[1], grid)
	return pieceMoveView(polys, domainservice.Point2D{X: nx, Y: ny}, oldPt, from != nil, false)
}

// gateEscapeLandingsLocked withholds a settled escape's landing from a recipient who could not
// see the piece land there — the same news as a move's destination, so the same gate
// (gatePieceMoveLocked, with no origin: the escape payload names none). The master and the
// escaping character's owner keep it. Only the landing goes: the verdict (escaped, movePassed,
// dodgePassed, awaitsMaster) is public once settled.
//
// The caller MUST hold r.mu (a read lock is enough).
func (r *Room) gateEscapeLandingsLocked(p *ResolutionUpdatedPayload, pid uuid.UUID, v domainservice.Viewer) {
	gate := func(tr *CharacterResultPayload) {
		if tr.Escape == nil || tr.Escape.Landing == nil || v.SeesAllOf(tr.TargetID) {
			return
		}
		if _, ok := r.escapeLandingViewLocked(pid, tr.TargetID, tr.Escape.Landing); !ok {
			esc := *tr.Escape
			esc.Landing = nil
			tr.Escape = &esc
		}
	}
	for i := range p.Targets {
		gate(&p.Targets[i])
	}
	for i := range p.Counterattacks {
		gate(&p.Counterattacks[i].Result)
	}
}

// escapeLandingViewLocked is whether recipient pid may see where an escaping character's piece
// ended — the ONE decision behind both the live settled resolution_updated
// (gateEscapeLandingsLocked) and the verdict the history records (escapeLandingViewsLocked).
// With no origin it is "full iff the destination is visible" — exactly when the relay of that
// move sent this player a piece_moved.
//
// The caller MUST hold r.mu (a read lock is enough).
func (r *Room) escapeLandingViewLocked(pid, characterID uuid.UUID, landing *[3]int) (masteraction.View, bool) {
	return r.gatePieceMoveLocked(pid, characterID, nil, landing)
}

// escapeLandingViewsLocked records, per escape of the closed turn that moved its piece, what
// each session player saw of WHERE it ended — keyed by the escaping character (TargetID). The
// destination is closedEscapeMove's, the one applyClosedEscapes applied: a failed escape's
// landing (the settled escape.landing) or an escaped one's own destination (its reaction's
// move.position, which the history shows only by this). Run by persistClosedTurn after
// applyClosedEscapes put the pieces down and before the settled resolution_updated is sent, on
// that same board, so it is the verdict the live gate and the relay reached. nil when no escape
// moved.
//
// The caller MUST hold r.mu (a read lock is enough). closed's reactions are frozen (the turn is
// finished), as applyClosedEscapes already relies on.
func (r *Room) escapeLandingViewsLocked(closed *turnentity.Turn, res *domainservice.TurnResolution) map[uuid.UUID]map[uuid.UUID]masteraction.View {
	if closed == nil || res == nil || r.session == nil {
		return nil
	}
	reactions := closed.GetReactions()
	byID := make(map[uuid.UUID]*action.Action, len(reactions))
	for i := range reactions {
		byID[reactions[i].GetID()] = &reactions[i]
	}
	var out map[uuid.UUID]map[uuid.UUID]masteraction.View
	for cr := range res.AllCharacterResults() {
		reaction, ok := byID[cr.ReactionID]
		if !ok {
			continue
		}
		mv := closedEscapeMove(reaction, cr)
		if mv == nil {
			continue
		}
		target, dest := cr.TargetID, mv.Position
		if out == nil {
			out = map[uuid.UUID]map[uuid.UUID]masteraction.View{}
		}
		out[target] = r.sessionPlayerViewsLocked(r.ownerOfLocked(target), func(pid uuid.UUID) (masteraction.View, bool) {
			return r.escapeLandingViewLocked(pid, target, &dest)
		})
	}
	return out
}

// announceOpenedTurn is the tail both open_next_action and pull_action end with, byte for
// byte: once the baton has moved, "the next one opened" and "this one was pulled out of
// order" are the same news, and the two arms had drifted apart only by accident so far.
//
// The move goes out BEFORE turn_opened, with no r.mu held: Execute released it in the caller,
// and applyMove takes it itself. The table must never see the turn open with the piece still
// in the old slot, and piece_moved goes straight into each client's queue while turn_opened
// is now ALSO on that same direct lane — so applying the move first is still what fixes the
// order, exactly as before B2; only the reason the two shared a fate (both eventually landing
// in the same client queue) changed from "same broadcast channel" to "same direct lane".
//
// Cada leitor recebe sua projeção. A trava cobre a leitura da ação (a cópia ainda
// aponta para a sessão), a troca da oferta e o envio para a fila da conexão. Assim
// reaction_options_updated nunca ultrapassa a abertura que lhe deu origem.
//
// res is nil-safe: a turn can open with nothing to resolve.
func (r *Room) announceOpenedTurn(
	session *matchsession.MatchSession, opened *turnentity.Turn, res *domainservice.TurnResolution, resAge uint64,
	chains chainNews,
) {
	// origin is where the piece stood when the turn opened — what the relay just judged the
	// move on, and so what turn_opened's move gate judges it on too (turnActionWireLocked).
	//
	// O movimento que a corrente derrubou antes dele não acontece: a peça fica (§17.3d), e
	// nenhuma mudança depois a anda ou a devolve. origin é então a casa onde ela está.
	var origin *[3]int
	//
	// act é a cópia da ação para a abertura inteira, tirada sob a trava: um teste que outro
	// jogador rola agora pode reescrever a corrente dentro da ação viva.
	r.mu.RLock()
	act := opened.GetAction()
	// O valor da abertura, o mesmo do turn_opened: quem quebra a corrente depois não segura a peça.
	moveSkipped := moveSkippedAtOpen(session.Chain(act.GetID()))
	if moveSkipped {
		origin, _ = r.pieceSlotOf(act.GetActorID().String())
	}
	r.mu.RUnlock()
	if !moveSkipped {
		origin = r.applyOpenedMove(act, opened.GetID())
	} else {
		r.mu.Lock()
		r.rebaseMovesLocked()
		r.mu.Unlock()
	}
	// A Furtividade na chegada já definiu quem viu o trajeto. O ataque pode revelar a peça
	// em seguida sem revelar de onde ela veio.
	r.recordOpenedMoveViews(opened, origin, moveSkipped)
	r.openingPerception(opened.GetID(), act)

	turnID, actorID, actionID := opened.GetID(), act.GetActorID(), act.GetID()

	r.mu.Lock()
	// O registro de quem percebe o ator e os alvos considera a exposição na abertura.
	if r.openTurnIDLocked() == turnID {
		chars := append([]uuid.UUID{actorID}, act.TargetID...)
		r.recordActionSightLocked(turnID, time.Time{}, chars...)
	}
	if r.pendingSight == actionID {
		r.pendingSight = uuid.Nil
		if ch := session.Chain(actionID); ch != nil && ch.HappenedAt != nil {
			r.grantChainViewersLocked(ch, r.now().Truncate(time.Microsecond))
			chains.deliveries = append(chains.deliveries, r.chainDeliveryLocked(ch, nil, false)...)
		}
	}
	if r.optionViews == nil {
		r.optionViews = map[uuid.UUID]ReactionOptionsUpdatedPayload{}
	}
	for pid, c := range r.clients {
		v := r.viewerFor(pid, r.IsMaster(pid))
		if !v.Perceives(actorID) {
			r.optionViews[pid] = ReactionOptionsUpdatedPayload{TurnID: turnID, ReactionOptions: []ReactionOptionPayload{}}
			// Quem não percebe o ator Escondido sabe que um turno abriu, e só (Task 15).
			c.SendMessage(NewServerMessage(MsgTypeTurnOpened, TurnOpenedPayload{TurnID: turnID, ActorHidden: true}))
			continue
		}
		opts := r.reactionOptionsLocked(opened, v)
		r.optionViews[pid] = ReactionOptionsUpdatedPayload{TurnID: turnID, ReactionOptions: opts}
		wireAction := r.turnActionWireLocked(act, pid, v, origin)
		c.SendMessage(NewServerMessage(MsgTypeTurnOpened, TurnOpenedPayload{
			TurnID:  turnID,
			ActorID: actorID,
			// The id the enqueuer got back in action_enqueued and the master got in
			// action_queued. Without it, two queued actions of the same character produce two
			// turn_openeds a client cannot tell apart — actorId is the same in both.
			ActionID:        actionID,
			Action:          wireAction,
			ReactionOptions: &opts,
		}))
	}
	r.mu.Unlock()

	if act.HasRealMove() {
		r.sendPendingMoves()
	}

	// A corrente da ação aconteceu: depois do turn_opened, ela (action_chain_updated) e então o
	// que ela pôs (a Guarda aberta, status_effects_updated), antes do resolution_updated.
	r.announceChainNews(chains)

	if res != nil {
		// A porta abre com o passo de quem a alcança na abertura do turno.
		// Os golpes caem no fechamento, dentro de MatchSession.applyResolution.
		if act.Interact != nil {
			r.applyOpeningInteractions(session, &act, res)
			// Refazer só a leitura, já com a porta aplicada e com as reações
			// e mudanças de Vida que chegaram durante a abertura. A idade
			// pertence a esse retrato inteiro, nunca ao cálculo anterior.
			r.mu.Lock()
			if r.waitingForDoorLocked(turnID) {
				res = session.PeekTurnResolution(opened)
				resAge = r.stampResolutionLocked()
				r.doorPreview.age = resAge
			}
			r.mu.Unlock()
		}
		// The projection for the turn just opened. publishResolution keeps this master-only on
		// its own: the mechanics are public when a turn opens, but the calculation stays with
		// the master until it closes (IsSettled is false here).
		r.publishResolution(opened.GetID(), res, resAge)
	}
}

// persistClosedTurn writes one turn that just closed to the round repository, together with
// its settled resolution, and marks the session's round persisted on success. It is the one
// place that does this — open_next_action, pull_action and close_turn all reach a closed
// turn by different paths, but from here on they all needed the same read-persist-flip
// sequence, and it had been copy-pasted into three ~15-line blocks.
//
// It takes r.mu itself, exactly as the three call sites used to: a Lock to snapshot the
// scene/round/matchUUID session needs, the board as the close left it (boardSnapshotLocked) and
// drain the turn's captured overrides and the master actions held for it (turnWrites) — both
// drains mutate, so this is a Lock now, not the RLock it started as — then, only on success, a
// second Lock to flip MarkRoundPersisted. Callers must NOT hold r.mu when calling this:
// sync.RWMutex is not reentrant, and a nested acquire would deadlock the room permanently.
// Every call site below already releases r.mu before reaching here.
//
// Everything the turn changed is written by ONE PersistTurnClose, in one transaction: the turn,
// its action and reactions, the overrides, the HP the close applied (damaged, copied here), the
// master actions applied inside it, and the board with every player's fog memory (owner
// decisions, 2026-10-01 and 2026-10-02: one master command, one transaction). It also carries
// what an earlier failed write left behind (unwritten.go): sheets whose HP a failed close never
// wrote, and round ends that were never written — so a failure heals on the next success. The board is the
// board AFTER applyClosedEscapes and BEFORE announceOpenedTurn — every caller walks the escapes
// first and announces the next turn after this returns — so an open_next_action that already
// opened the next turn in the same Execute never writes that turn's opened move under this one.
//
// persistMu is held from the snapshot through the write, the same rule persistBoard follows
// (lock order persistMu, then r.mu): a between-turns save racing this close lands after it,
// never under it with an older picture.
//
// A PersistTurnClose failure is logged and swallowed, not returned: the turn already closed
// in memory and the match goes on regardless. But say WHAT was lost — this ran silently for
// two phases while an FK mismatch dropped every single turn on the floor.
//
// closedIn is the round the turn closed in when that is no longer the session's active round —
// an open_next_action that closes the turn AND, finding no action that can still pay its price,
// the round with it (CloseRound installs the successor before this runs). nil means the active
// round. The turn is written under closedIn, and closedIn's finish and the successor's birth go
// in the same transaction (TurnCloseData.NextRound): one master command, one transaction (owner
// decision, 2026-10-02).
func (r *Room) persistClosedTurn(
	session *matchsession.MatchSession, t *turnentity.Turn, res *domainservice.TurnResolution,
	closedIn *roundentity.Round, damaged []matchsession.DamagedCharacter,
) {
	act := t.GetAction()
	// O turnActionId e o cancelledActionIds que o mestre vê somem com o fechamento: depois de
	// soltar persistMu, a vista dele é refeita para os personagens com mudança ancorada ou com
	// registro do desfazer no turno (registrado antes do Unlock abaixo, os defers rodam ao
	// contrário).
	var anchored []uuid.UUID
	defer func() { r.syncStatusViews(anchored) }()
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	// Write lock, not read: TakeOverridesFor DRAINS two maps on the session, it does not just
	// read them, so it needs the same lock a mutation would. Reading Scene/Round/MatchUUID
	// here too costs nothing extra — they were already read under a lock, just a lesser one —
	// and doing the drain in the same critical section avoids a second acquire.
	//
	// The lock is released before PersistTurnClose: that call is a DB round trip, and every
	// caller of persistClosedTurn has already released r.mu before calling in, so there is no
	// nested acquire on this path either way — but holding the mutex across network I/O would
	// still block the whole room's message loop for no reason.
	r.mu.Lock()
	activeScene := session.GetActiveScene()
	activeRound := session.GetActiveRound()
	var nextRound *roundentity.Round
	if closedIn != nil {
		// This same command also ended the round: CloseRound already made its successor the
		// active round, and that successor is born a row in this turn's transaction.
		if activeRound != nil && activeRound.GetID() != closedIn.GetID() {
			nextRound = activeRound
		}
		activeRound = closedIn
	}
	// Copies: PersistTurnClose reads them after the unlock, and the live objects are the
	// session's (a regime switch mutates the active round under this lock).
	activeScene, activeRound = snapshotSceneAndRound(activeScene, activeRound)
	_, nextRound = snapshotSceneAndRound(nil, nextRound)
	matchUUID := session.GetMatchUUID()
	overrides := session.TakeOverridesFor(t)
	// What the master did inside this turn, held until now (turnWrites): written in the turn's
	// own transaction, or lost with it.
	r.followAnchorsLocked()
	inTurn := r.takeTurnWritesLocked(t.GetID())
	observations := slices.Clone(r.unwrittenObservations)
	r.unwrittenObservations = nil
	for _, o := range inTurn.observations {
		observations = putObservation(observations, o)
	}
	// O cancelledActionIds também: o registro do desfazer morre com o turno.
	anchored = uniqueIDs(append(anchoredChars(inTurn.statusEffects), inTurn.statusCancelChars()...))
	// Para quem cada reator estava Escondido: o da abertura, ou — reação nunca aberta — agora,
	// no fechamento. Só as reações com alguém seguem para a gravação.
	reactionHiddenFrom := r.closedReactionsHiddenFromLocked(t, inTurn.reactionHiddenFrom)
	// The board as this close left it, in the same critical section: what the turn's write
	// says the board is, exactly.
	board, memories := r.boardSnapshotLocked()
	// Who saw where each escape's piece ended, on that same board — the verdict the settled
	// resolution_updated sent after this applies (escapeLandingViewLocked), recorded for the
	// history. A separate lock section from that send, but nothing can move a piece or change
	// anyone's sight in between: every message that can (master drags, wall changes, the next
	// open) comes from the master, on the same read pump that is running this close.
	landingViews := r.escapeLandingViewsLocked(t, res)
	// The bars of every sheet this close damaged — and of any an earlier failed close left
	// unwritten — as the session holds them now: copies, read in this same critical section,
	// since the next message may move the live ones.
	// A Vida da cobrança do round que fechou junto (C-1) vai com a do turno.
	damaged = append(slices.Clone(damaged), inTurn.chargeDamaged...)
	sheets := r.sheetsToWriteLocked(damaged)
	statusBars := statusBarsLocked(sheets)
	// Round ends an earlier command could not write: closed in this same transaction, before the
	// round this turn belongs to (or its successor) can be born next to them still open.
	roundEnds := r.unwrittenRoundEndsLocked()
	// Os efeitos de status que uma gravação anterior não gravou vão na frente dos do turno, na
	// mesma transação; persistMu (segurado acima) impede um flushStatusEffects de descartá-los
	// no meio.
	pendingStatus := append([]statuseffect.Write(nil), r.unwrittenStatusEffects...)
	// Morto, Atordoado e Preso do fechamento entram depois dos efeitos do turno aberto.
	turnStatus := append(append([]statuseffect.Write(nil), inTurn.statusEffects...), inTurn.deaths...)
	// A cobrança do round que o mesmo comando fechou vem depois de tudo o que o turno fez: a ordem
	// da sessão (C-1). Um upsert/DELETE por uuid: a última escrita vence.
	turnStatus = append(turnStatus, inTurn.chargeStatus...)
	statusOps := append(append([]statuseffect.Write(nil), pendingStatus...), turnStatus...)
	// Os lotes de testes: os que uma gravação anterior não gravou e os que mudaram no turno, o
	// retrato mais novo de cada um (D4), na mesma transação, depois dos status.
	skillTests := r.skillTestsToWriteLocked(inTurn.skillTests)
	// O relógio da história como este fechamento o deixou (um round que acabou junto com o
	// turno já somou o seu segundo), copiado na mesma seção crítica das demais cópias.
	clockSnap := r.clockSnapshotForWriteLocked(session)
	// As correntes da ação e das reações do turno, com os leitores, vão na transação dele; a
	// sessão as esquece já (gravadas ou perdidas com o turno: a linha da ação é deste fechamento).
	chains := r.closedTurnChainsLocked(t)
	session.ForgetClosedChains(t)
	// O livro e os testes automáticos pendentes (a cobrança do round que fechou junto) na frente dos
	// testes do atordoamento do golpe deste turno.
	pendingAuto := r.automaticToWriteLocked()
	automatic := pendingAuto
	automatic.Tests = append(slices.Clone(pendingAuto.Tests), inTurn.automaticTests...)
	automatic.Charges = append(slices.Clone(pendingAuto.Charges), inTurn.chargeAuto.Charges...)
	automatic.Tests = append(automatic.Tests, inTurn.chargeAuto.Tests...)
	automatic.CancelledActions = append(slices.Clone(pendingAuto.CancelledActions), inTurn.chargeAuto.CancelledActions...)
	r.mu.Unlock()

	err := r.deps.RoundRepo.PersistTurnClose(context.Background(), appmatch.TurnCloseData{
		Scene: activeScene, Round: activeRound, Turn: t, Action: &act,
		MatchUUID: matchUUID, Resolution: res, Overrides: overrides,
		Observations:  observations,
		MasterActions: inTurn.masterActions, CancelledActions: inTurn.cancelledActions, Board: board, Memories: memories,
		MoveViews: inTurn.moveViews, LandingViews: landingViews, ReactionMoveViews: inTurn.reactionMoveViews, StatusBars: statusBars,
		NextRound: nextRound, UnwrittenRoundEnds: roundEnds, Clock: &clockSnap,
		StatusEffects:    statusOps,
		SkillTests:       skillTests,
		Chains:           chains,
		ActionHiddenFrom: inTurn.actionHiddenFrom, ReactionHiddenFrom: reactionHiddenFrom,
		Automatic: automatic,
	})
	if err != nil {
		log.Printf("PersistTurnClose FAILED — turn %s of match %s was NOT persisted, nor the %d master action(s) applied and the %d action(s) cancelled inside it, "+
			"nor the HP it applied to %d sheet(s) (character_sheets keep the last close), "+
			"nor the board it left (match_boards and player_memories keep the last close), "+
			"nem %d gravação(ões) de efeitos de status (continuam pendentes para a próxima gravação): %v",
			t.GetID(), matchUUID, len(inTurn.masterActions), len(inTurn.cancelledActions), len(statusBars), len(statusOps), err)
		// The overrides, the turn's master actions and its cancellations were already drained
		// above and are lost with the turn. That is correct, not a leak to plug:
		// overridden_action_values.action_uuid references actions(uuid), so the override rows
		// could not have been inserted without the action row; and the master actions and
		// cancellations belong to the turn by decision — durable with it or not at all. The
		// board in memory is untouched and still live: the next save (a close, or a change
		// between turns) writes it whole.
		//
		// The HP is not lost either: the sheets keep it in memory, and they are remembered as
		// unwritten (the ones of earlier failed closes stay remembered), so the NEXT close writes
		// them with its own, whichever character it damages (unwritten.go).
		//
		// Os efeitos de status do turno também não se perdem: ficam pendentes logo atrás dos que
		// já estavam (a ordem em que aconteceram), e a próxima gravação os leva.
		r.mu.Lock()
		r.markSheetsUnwrittenLocked(damaged)
		// Uma tentativa vigente continua ligada à ficha. O turno que falhou não virou linha.
		for _, o := range observations {
			if o.TurnID == t.GetID() {
				o.TurnID = uuid.Nil
				o.ActionID = uuid.Nil
				o.TurnNotPersisted = true
			}
			r.unwrittenObservations = putObservation(r.unwrittenObservations, o)
			if current, ok := session.CurrentStealth(o.ActorID); ok && current.ID == o.ID {
				session.RememberObservation(o)
			}
		}
		// O que era do turno virou sobra de uma gravação que falhou: vai com a próxima, inteiro.
		for id := range sheets {
			delete(r.turnSheets, id)
		}
		r.keepFailedTurnStatusEffectsLocked(len(pendingStatus), turnStatus)
		// Os lotes do turno também ficam pendentes (o retrato mais novo de cada um).
		r.keepSkillTestsUnwrittenLocked(inTurn.skillTests)
		// A cobrança do round que fechou junto fica pendente inteira (os efeitos dela já vieram
		// com turnStatus, as fichas com damaged): livro e testes atrás dos que já estavam.
		r.keepAutomaticUnwrittenLocked(inTurn.chargeAuto)
		r.mu.Unlock()
		// The round's end is salvaged at once. The round DID end at the table, and leaving
		// its row open while the successor is not one would have the successor's first write (a
		// master action, the next close) leave the scene with two open rounds. So the end and the
		// birth still go together, in a transaction of their own — the same one a round that ends
		// with no turn closing writes. If that fails too, writeRoundClose remembers the end, and
		// the successor's next write carries it.
		if nextRound != nil {
			r.writeRoundClose(session, activeScene, activeRound, nextRound, clockSnap, "round end after its last turn's failed close")
		}
		return
	}
	// The round the session is in is a row now — the one this wrote, or, when this close also
	// ended it, the successor this same transaction gave birth to. Only if it is still the active
	// one: a later command may already have moved on.
	written := activeRound
	if nextRound != nil {
		written = nextRound
	}
	r.mu.Lock()
	r.forgetSheetsWrittenLocked(sheets)
	r.forgetRoundEndsWrittenLocked(roundEnds)
	r.dropWrittenStatusEffectsLocked(len(pendingStatus))
	r.forgetSkillTestsWrittenLocked(skillTests)
	r.forgetAutomaticWrittenLocked(pendingAuto)
	markRoundPersistedIfActiveLocked(session, written.GetID())
	r.mu.Unlock()
}

// closedReactionsHiddenFromLocked completa, para um turno que fecha, o registro de cada reator
// Escondido (efeito e quem o percebia): a reação aberta leva o que a abertura registrou; a nunca
// aberta, o de agora. Só as reações com registro; nil quando nenhuma. O chamador segura r.mu.
func (r *Room) closedReactionsHiddenFromLocked(
	t *turnentity.Turn, opened map[uuid.UUID]appmatch.HiddenFrom,
) map[uuid.UUID]appmatch.HiddenFrom {
	var out map[uuid.UUID]appmatch.HiddenFrom
	for _, re := range t.GetReactions() {
		m, ok := opened[re.GetID()]
		if !ok {
			m = r.hiddenFromOfLocked(re.GetActorID())
		}
		if len(m) == 0 {
			continue
		}
		if out == nil {
			out = map[uuid.UUID]appmatch.HiddenFrom{}
		}
		out[re.GetID()] = m
	}
	return out
}

// aimChain dá à corrente do envio o corte de quem a mandou (E12): um teste contra um
// status só vale contra um efeito que o remetente vê agora — a mesma lista do
// status_effects_updated dele. O mestre vê todos (nil). A função é lida sob r.mu, dentro do Execute.
func (r *Room) aimChain(chain *matchsession.ChainSpec, sender uuid.UUID) {
	if chain == nil || r.IsMaster(sender) {
		return
	}
	chain.CanSee = func(id uuid.UUID) bool {
		e, ok := r.session.FindStatusEffect(id)
		if !ok {
			return false
		}
		list, _ := r.projectStatusEffectsLocked(e.CharacterID, sender, false)
		for _, v := range list {
			if v.ID == id {
				return true
			}
		}
		return false
	}
}

// sendEnqueuedLocked enfileira o que o envio de uma ação diz: a confirmação a quem mandou, com a
// corrente como ele a declarou, e ao mestre a ação e a previsão da corrente (spec §5.6). Sob
// r.mu, como na reação: um open_next_action logo em seguida só pode falar depois. SendMessage
// não bloqueia.
func (r *Room) sendEnqueuedLocked(client *Client, session *matchsession.MatchSession, a *action.Action) {
	id := a.GetID()
	client.SendMessage(NewServerMessage(MsgTypeActionEnqueued,
		ActionEnqueuedPayload{ActionID: id, Chain: r.declaredChainLocked(id)}))
	// The sender's own ack now names the action too — it says "we got it, and here is what
	// you can refer to it by". This is different news, for a different recipient: the
	// master is the one who has to decide when it opens, and they need the ID to be able
	// to pull it.
	if master := r.clients[r.masterUUID]; master != nil {
		master.SendMessage(NewServerMessage(MsgTypeActionQueued, r.newActionQueuedPayloadLocked(session, a)))
	}
	if d := r.masterChainDeliveryLocked(id); d != nil {
		d.client.SendMessage(d.msg)
	}
}

func (r *Room) handleReaction(client *Client, session *matchsession.MatchSession, payload ActionPayload) {
	reaction, err := buildAction(payload.ActorID, payload)
	if err != nil {
		client.SendMessage(NewErrorMessage("invalid_action", gameErrorText(err)))
		return
	}
	chain, err := chainSpecOf(payload)
	if err != nil {
		client.SendMessage(NewErrorMessage(actionErrorCode(err), gameErrorText(err)))
		return
	}
	r.aimChain(chain, client.userUUID)
	// Write lock across Execute: attaching a reaction rolls its dice and re-resolves the
	// open turn, and the master may be closing that same turn from another goroutine.
	r.mu.Lock()
	// Só o dono pode consultar o caminho da peça. O caso de uso recusa os demais.
	if reaction.Move != nil && r.ownerOfLocked(reaction.GetActorID()) == client.userUUID &&
		r.escapeBlockedLocked(reaction.GetActorID(), reaction.Move.Position) {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("move_blocked", wallBlockedMessage))
		return
	}
	// A corrente da reação sentada do reator, se houver: a reação declarada a leva (os testes do
	// mestre seguem para ela) e a sentada sai — quem a via recebe a forma "sumida".
	reaction.ReactToID = r.resolveReactionParentLocked(client.userUUID, reaction.GetActorID(), reaction.ReactToID)
	seatedChain, seatedReaders := r.seatedChainLocked(reaction.GetActorID(), reaction.ReactToID)
	// A reação enviada gasta as mecânicas do fluxo disputado do reator: a fila de antes, para
	// re-descrever ao mestre a outra ação dele que perdeu o bônus ou a penalidade.
	queuedBefore := r.queuedSnapshotLocked(session)
	result, err := r.deps.AttachReactionUC.Execute(context.Background(), session, client.userUUID, reaction, chain)
	resAge := r.stampResolutionLocked()
	requeued := r.requeuedByLedgerLocked(session, queuedBefore, nil)
	var turnID uuid.UUID
	var attached ReactionAttachedPayload
	var cancelWrites []*cancelledWrite
	var cancelledIDs []uuid.UUID
	var errText string
	var masterChain *skillTestDelivery
	var goneSeated []skillTestDelivery
	if err != nil {
		errText = r.actionErrorMessageLocked(err, client.userUUID)
	}
	if err == nil {
		// Os movimentos que caíram em cascata (D6) são gravados como um cancelamento pedido pelo
		// dono do reator, na mesma seção crítica — com o turno aberto, seguem com o fechamento dele.
		cancelWrites, cancelledIDs = r.holdCancelledActionsLocked(result.Cancelled, client.userUUID, nil)
		turnID = session.CurrentTurnID()
		// A reação chegou: o card some sem mensagem (o reaction_attached já diz ao mestre).
		r.clearConfiguringLocked(reaction.GetActorID(), reaction.ReactToID)
		// Read under the lock: `reaction` is ours, but Execute just wrote ConsumedActionIDs into
		// it, and the session's copy is the one later readers use — both are written before the
		// unlock, never after.
		attached = ReactionAttachedPayload{
			TurnID: turnID, ReactionID: reaction.GetID(), ActorID: reaction.GetActorID(),
			ConsumedActionIDs: append([]uuid.UUID{}, reaction.ConsumedActionIDs...),
			Chain:             r.declaredChainLocked(reaction.GetID()),
		}
		masterChain = r.masterChainDeliveryLocked(reaction.GetID())
		goneSeated = r.goneSeatedChainLocked(seatedChain, seatedReaders)
		if c := session.Chain(reaction.GetID()); c != nil && c.HappenedAt != nil {
			// A corrente já aconteceu. O anúncio abaixo inclui o mestre.
			masterChain = nil
		}
	}
	// Depois do aviso de remoção da sentada, a substituta herda as âncoras
	// e os leitores da abertura antes de projetarmos a primeira corrente.
	followed := r.followAnchorsLocked()
	// A reação já aberta pode ter resolvido um teste contra um status.
	// Registre a escrita neste turno antes que o mestre possa abrir outro.
	news := r.drainChainHappeningLocked()
	// Enfileire a confirmação e as correntes na ordem da mudança, antes que
	// uma edição do mestre ou outro turno possa publicar uma leitura mais nova.
	// SendMessage só enfileira. A escrita no socket fica com o cliente.
	if err == nil {
		attached.ReactToID = r.visibleParentLocked(reaction.ReactToID, r.viewerFor(client.userUUID, r.IsMaster(client.userUUID)))
		client.SendMessage(NewServerMessage(MsgTypeReactionAttached, attached))
		if master := r.clients[r.masterUUID]; master != nil && !r.IsMaster(client.userUUID) {
			attached.ReactToID = reaction.ReactToID
			master.SendMessage(NewServerMessage(MsgTypeReactionAttached, attached))
		}
		if masterChain != nil {
			masterChain.client.SendMessage(masterChain.msg)
		}
		for _, d := range goneSeated {
			d.client.SendMessage(d.msg)
		}
		for _, d := range news.deliveries {
			d.client.SendMessage(d.msg)
		}
		news.deliveries = nil
	}
	r.mu.Unlock()
	r.syncStatusViews(followed)
	defer r.announceChainNews(news)
	if err != nil {
		client.SendMessage(NewErrorMessage(actionErrorCode(err), errText))
		return
	}
	// Depois do reaction_attached (que nomeia o consumido): um action_cancelled por movimento
	// empilhado que caiu com ele, ao mestre e ao dono do reator. Com o turno aberto (sempre, numa
	// reação) os registros ficaram retidos para o fechamento e cancelWrites vem vazio.
	for _, w := range cancelWrites {
		r.writeCancelledAction(w)
	}
	r.announceCancelled(client, cancelledIDs)
	// publishResolution is the single place that decides master-only vs projected, by reading
	// IsSettled. An attach lands on an open, unsettled turn — and ONLY that, because
	// MatchSession.AttachReaction now refuses (ErrTurnAlreadyClosed) before rolling a single
	// die or charging a single bar when the turn's finishedAt is already set, so `err` above
	// is non-nil and we never reach this line for a closed turn. That guard did not exist
	// before Phase 5's close_turn made "closed and nothing open" a state the master could sit
	// in on purpose; until then a stale attach was merely caught downstream by a ReactToID
	// mismatch. This is routed through the same door as every other resolution anyway, so a
	// future change to attach timing cannot silently reintroduce a master-only leak here — but
	// the guard, not the routing, is what keeps this comment true.
	r.publishResolution(turnID, result.Resolution, resAge)
	// A cobrança já aparece para o mestre. Se a reação herdou a abertura
	// da padrão, a velocidade também já aparece para os jogadores.
	// A fila re-descrita vai antes das barras, como na mudança de status.
	r.announceRequeued(requeued)
	r.broadcastBars(session)
}

// applyWallInteract applies the master's hand to a wall in memory (open, close, toggle, lock,
// unlock, destroy). Returns the updated wall; ok=false means wall not found or interaction
// not applicable (e.g. lockpick/examine are character actions requiring rolls).
func (r *Room) applyWallInteract(wallID string, interact *action.Interact) (mapentity.WallSegment, bool) {
	// Hold the write lock across the session update too: MatchSession has no internal
	// lock, so r.mu is the only thing serializing access to its wall map.
	r.mu.Lock()
	defer r.mu.Unlock()

	w, exists := r.walls[wallID]
	if !exists {
		return mapentity.WallSegment{}, false
	}
	updated, ok := domainservice.ApplyWallInteract(w, interact, true)
	if !ok {
		return mapentity.WallSegment{}, false
	}
	r.walls[wallID] = updated
	if r.session != nil {
		r.session.UpdateWall(updated)
	}
	return updated, true
}

// ---------------------------------------------------------------------------
// Fog of war: per-player dispatch + filtering helpers
// ---------------------------------------------------------------------------

// dispatchPerPlayer sends a per-player-built message to each client. build returns nil to skip.
func (r *Room) dispatchPerPlayer(build func(playerID uuid.UUID, isMaster bool) *Message) {
	r.mu.RLock()
	type entry struct {
		c        *Client
		isMaster bool
	}
	entries := make(map[uuid.UUID]entry, len(r.clients))
	for id, c := range r.clients {
		entries[id] = entry{c: c, isMaster: id == r.masterUUID}
	}
	r.mu.RUnlock()

	for id, e := range entries {
		if msg := build(id, e.isMaster); msg != nil {
			e.c.SendMessage(*msg)
		}
	}
}

// Um aviso de peça, parede ou visão não pode ser desfeito por um
// map_full_state capturado antes da mudança no registro ou na recuperação.
func (r *Room) dispatchMapChange(build func(uuid.UUID, bool) *Message) {
	r.mapPublishMu.RLock()
	defer r.mapPublishMu.RUnlock()
	r.dispatchPerPlayer(build)
}

// O mapa do dono também precisa sair antes da recuperação se a captura
// ainda não inclui as paredes que ela vai acrescentar.
func (r *Room) sendOwnerMap(owner uuid.UUID) {
	r.mapPublishMu.RLock()
	defer r.mapPublishMu.RUnlock()
	r.mu.RLock()
	c := r.clients[owner]
	r.mu.RUnlock()
	if c != nil {
		c.SendMessage(*r.buildMapFullState(owner, false))
	}
}

// No lobby, o aviso de movimento ou remoção pula a conta de origem.
// Só o socket antigo desenhou a mudança. Se o registro do substituto
// capturou o mapa antes dela, atualize a tela sem ecoar o comando.
// Como no registro, nenhum outro aviso pode ultrapassar essa captura.
func (r *Room) sendReplacementLobbyMap(origin *Client) {
	select {
	case <-origin.done:
	default:
		return
	}
	r.mapPublishMu.Lock()
	defer r.mapPublishMu.Unlock()

	r.mu.RLock()
	current := r.clients[origin.userUUID]
	r.mu.RUnlock()
	if current != nil && current != origin {
		r.sendUpdatedMap(current)
	}
}

// Reenvio após recarregar o tabuleiro ou substituir a conexão de origem.
// O chamador segura mapPublishMu para escrita.
func (r *Room) sendUpdatedMap(current *Client) {
	r.mu.RLock()
	lobby := r.session == nil
	before := current.lobbyChanges
	r.mu.RUnlock()

	isMaster := r.IsMaster(current.userUUID)
	msg := r.buildMapFullState(current.userUUID, isMaster)
	if !lobby {
		current.SendMessage(*msg)
		return
	}
	// Quem já está no lobby pode editar a mesa durante o reenvio. Confira
	// e enfileire na mesma leitura, pois o aviso pula a conta de origem.
	r.mu.RLock()
	if current.lobbyChanges == before {
		current.SendMessage(*msg)
		r.mu.RUnlock()
		return
	}
	r.mu.RUnlock()

	// Basta recapturar uma vez. A ReadPump desse socket só poderá ler
	// outro comando após publicar a edição, que aguarda mapPublishMu.
	current.SendMessage(*r.buildMapFullState(current.userUUID, isMaster))
}

func (r *Room) sendToMaster(msg Message) {
	r.mu.RLock()
	c, ok := r.clients[r.masterUUID]
	r.mu.RUnlock()
	if ok {
		c.SendMessage(msg)
	}
}

// newBarsUpdatedPayload snapshots both clocks as the master (isMaster) or a player sees them —
// matchsession.BarsView decides what each may see; this only puts it on the wire. sees, when
// not nil, limits the characters to the ones it accepts (BarsViewFor — the player's sight).
//
// The caller holds r.mu — it reads session state that every open and every enqueue mutates —
// and stamps Seq from the room counter in that same critical section.
func newBarsUpdatedPayload(session *matchsession.MatchSession, isMaster bool, sees func(uuid.UUID) bool) BarsUpdatedPayload {
	return barsPayload(session.BarsViewFor(isMaster, sees))
}

func barsPayload(view matchsession.BarsView) BarsUpdatedPayload {
	out := BarsUpdatedPayload{
		Prices:     barPricesWire(view.Prices),
		Characters: make([]CharacterBarsPayload, 0, len(view.Characters)),
		Order:      make([]BarSlotPayload, 0, len(view.Order)),
		RoundTurns: view.RoundTurns,
	}
	if len(view.Provisional) > 0 {
		out.ProvisionalPrices = barPricesWire(view.Provisional)
	}
	for _, c := range view.Characters {
		out.Characters = append(out.Characters, CharacterBarsPayload{
			CharacterID:          c.CharacterID,
			ActionCarry:          c.Action.Carry,
			MoveCarry:            c.Move.Carry,
			ActionBalance:        c.Action.Balance,
			MoveBalance:          c.Move.Balance,
			ActionSpeeds:         append([]int{}, c.Action.Acted...),
			MoveSpeeds:           append([]int{}, c.Move.Acted...),
			PendingActionSpeeds:  append([]int(nil), c.Action.Pending...),
			PendingMoveSpeeds:    append([]int(nil), c.Move.Pending...),
			DeferredActionSpeeds: append([]int(nil), c.Action.Deferred...),
			DeferredMoveSpeeds:   append([]int(nil), c.Move.Deferred...),
		})
	}
	for _, slot := range view.Order {
		bars := make([]string, 0, len(slot.Bars))
		for _, b := range slot.Bars {
			bars = append(bars, string(b))
		}
		out.Order = append(out.Order, BarSlotPayload{
			ActorID: slot.ActorID,
			Bars:    bars,
			Key:     slot.Key,
		})
	}
	return out
}

// barPricesWire keys a price map by bar name, as the wire carries it.
func barPricesWire(prices map[action.Bar]int) map[string]int {
	out := make(map[string]int, len(prices))
	for bar, price := range prices {
		out[string(bar)] = price
	}
	return out
}

// viewerFor builds the domainservice.Viewer this playerID/isMaster pair is entitled to, from
// the session's live charToPlayer. The caller MUST hold r.mu (a read lock is enough) —
// MatchSession has no lock of its own, and GetCharToPlayer reads live session state.
//
// Pulled out of buildMatchFullStateLocked and publishResolution, which had each grown their own copy
// of this exact loop (uuid.Parse of the char string, matched against playerID) for the same
// reason: both need a per-recipient Viewer, one to project a resolution, the other to project
// an action. Now announceOpenedTurn's per-recipient turn_opened uses it too.
//
// Hidden (Task 15) são os personagens Escondidos para este jogador agora (hiddenCharsForLocked):
// quem monta a mensagem corta um ator/reator que ele não percebe (Viewer.Perceives), e as
// projeções tiram dele os alvos que ele não percebe.
func (r *Room) viewerFor(playerID uuid.UUID, isMaster bool) domainservice.Viewer {
	owns := map[uuid.UUID]bool{}
	if r.session != nil {
		for charStr, pid := range r.session.GetCharToPlayer() {
			if pid != playerID {
				continue
			}
			if charID, err := uuid.Parse(charStr); err == nil {
				owns[charID] = true
			}
		}
	}
	v := domainservice.Viewer{
		IsMaster: isMaster, PlayerID: playerID, Owns: owns, Hidden: r.hiddenCharsForLocked(playerID),
		PerceivedFeints: r.perceivedFeintsLocked(playerID),
	}
	if !isMaster && r.session != nil {
		if w := r.pendingTurns[r.openTurnIDLocked()]; w != nil {
			for c := range w.actionSeen {
				delete(v.Hidden, c)
			}
			applySightRecord(&v, playerID, w.actionHiddenFrom, w.reactionHiddenFrom)
		}
	}
	return v
}

// stampResolutionLocked dá a idade do cálculo que o comando corrente acabou de produzir.
// Chamado sob mu (write lock), na mesma seção crítica do Execute que mudou a sessão.
func (r *Room) stampResolutionLocked() uint64 {
	r.resolutionAge++
	return r.resolutionAge
}

// Ainda na seção crítica que abriu o turno. Nem a releitura de uma
// corrente nem a de uma reação pode anunciar uma tentativa provisória.
func (r *Room) awaitDoorPreviewLocked(opened *turnentity.Turn, res *domainservice.TurnResolution) {
	if opened == nil || res == nil {
		return
	}
	for _, wr := range res.WallResults {
		if wr.Kind == domainservice.WallResultKindInteract && domainservice.PrivateDoor(wr.UpdatedWall) {
			r.doorPreview.turnID, r.doorPreview.age = opened.GetID(), 0
			return
		}
	}
}

func (r *Room) waitingForDoorLocked(turnID uuid.UUID) bool {
	return r.doorPreview.turnID == turnID && r.doorPreview.age == 0
}

// publishResolution sends one turn's resolution to everyone entitled to a version of it.
//
// TWO axes, not one:
//
//   - TIME: while the turn is open the calculation belongs to the master alone
//     (combat-engine.md § Visibilidade). Only a SETTLED resolution reaches the table.
//   - CLASS: master / owner / everyone else, applied by service.ProjectResolution.
//
// It reuses dispatchPerPlayer, which is the mechanism the fog of war already uses for exactly
// this. Do not grow a second one.
//
// age é a idade do cálculo (stampResolutionLocked, na seção crítica que o produziu). O
// resolution_updated é o retrato inteiro do turno, e retratos nascem em read pumps
// diferentes — a abertura e as edições no do mestre, cada reação no de quem reagiu —, então
// dois deles podiam chegar ao mestre invertidos: a abertura, ainda com a reação padrão
// sentada, chegando depois da esquiva fechada que já a tinha substituído. A tela do mestre
// ficava com o velho, e abrir aquela reação respondia "reaction not found". Por isso:
//
//   - um cálculo de turno aberto mais velho que o último entregue ao mestre é DESCARTADO —
//     o mais novo já tem tudo o que ele tinha (é o retrato inteiro, não uma diferença);
//   - o liquidado sai SEMPRE (é outra notícia — o fim do turno —, não um retrato a mais do
//     turno aberto) e aposenta os cálculos abertos mais velhos que ele;
//   - mesma idade não é mais velho: o fechamento e a abertura de um open_next_action saem
//     do mesmo comando, com a mesma idade, e os dois vão.
//
// resolutionSendMu envolve a decisão E o envio, para que a ordem de entrega siga a ordem das
// idades. Quem chama não segura mu (dispatchPerPlayer e sendToMaster exigem).
func (r *Room) publishResolution(turnID uuid.UUID, res *domainservice.TurnResolution, age uint64) {
	r.publishResolutionWithChain(turnID, res, age, settledChains{})
}

// publishResolutionWithChain é publishResolution com as correntes do turno que fechou.
func (r *Room) publishResolutionWithChain(turnID uuid.UUID, res *domainservice.TurnResolution, age uint64, chains settledChains) {
	if res == nil {
		return
	}
	r.resolutionSendMu.Lock()
	defer r.resolutionSendMu.Unlock()
	if !res.IsSettled {
		if age < r.sentResolutionAge {
			return
		}
		// Uma prévia provisória pode tentar sair até depois de a sala
		// aplicar a porta, antes de a primeira leitura válida chegar aqui.
		r.mu.RLock()
		door := r.doorPreview
		r.mu.RUnlock()
		if door.turnID == turnID && (door.age == 0 || age < door.age) {
			return
		}
		r.sentResolutionAge = age
		r.sendToMaster(NewServerMessage(
			MsgTypeResolutionUpdate, newResolutionUpdatedPayload(turnID, res)))
		return
	}
	r.sentResolutionAge = max(r.sentResolutionAge, age)

	r.mu.RLock()
	stunReaders := r.hitStunViewers[turnID]
	// A morte aplicada no fechamento (o golpe), não a prevista (cr.Dies) nem a de uma cobrança do
	// mesmo comando: fixada por recordTurnCloseLocked, antes da cobrança.
	dead := r.hitDeaths[turnID]
	r.mu.RUnlock()
	r.dispatchPerPlayer(func(playerID uuid.UUID, isMaster bool) *Message {
		// The landing gate reads the board and the visibility cache, so the payload is built
		// under the same RLock as the Viewer; it is sent, as always, after the unlock.
		r.mu.RLock()
		v := r.viewerFor(playerID, isMaster)
		if !isMaster {
			// A próxima ação pode já estar aberta. Usar os leitores da que fechou.
			v.Hidden = nil
			v.HiddenReactions = nil
			applySightRecord(&v, playerID, chains.hiddenAtOpen, chains.hiddenReactions)
			v.SawAttackerAtOpen = v.Perceives(res.AttackerID)
			for id, c := range chains.rootReactions {
				if v.HiddenReactions[id] {
					v.Hidden[c] = true
				}
			}
			chains.hiddenTotals(&v, playerID)
			if res.FeintActionID != uuid.Nil {
				rec, hidden := chains.hiddenAtOpen[res.FeintActorID]
				seen := !hidden || v.Owns[res.FeintActorID] || slices.Contains(rec.PerceivedBy, playerID)
				v.SawFeintActorAtOpen = &seen
			}
		}
		p := resolutionPayloadFor(turnID, domainservice.ProjectResolution(res, v), isMaster)
		r.gateEscapeLandingsLocked(&p, playerID, v)
		r.mu.RUnlock()
		gateSettledStun(&p, res, playerID, isMaster, stunReaders, dead)
		msg := NewServerMessage(MsgTypeResolutionUpdate, p)
		return &msg
	})
}

// broadcastBars publishes the clocks to everyone, each recipient their own view of them: the
// master the whole live view, every player only what the master has opened (spec 2026-11-04
// D1), and only for the characters that player owns or sees (seesCharacterLocked — decisão do
// dono 5). Called after anything that moves them: an action enqueued, a turn opened, a reaction
// attached or opened, a round closed, a regime switched, a scene changed — and a failed open
// (open_next_action), que pode ter fechado um turno — e, via syncSight, após
// anything that changes who sees whom.
//
// A player gets it only when THEIR view CHANGED (see playerBars): an enqueue or an attach
// moves only the master's bars, and a player copy with a new seq and nothing new in it would
// still announce that something secret happened. A skipped copy simply never arrives — the
// seq a player sees still only rises. The seq is one counter for the whole room.
//
// On the direct lane, like turn_opened: sends are synchronous and ordered per client.
func (r *Room) broadcastBars(session *matchsession.MatchSession) {
	if session == nil {
		return
	}
	// Até uma ação de PJ pode ser a primeira a projetar as barras com a
	// nova visão. Espere o mapa antes de comparar e gravar a vista enviada.
	r.mapPublishMu.RLock()
	defer r.mapPublishMu.RUnlock()
	// Write-locked, not read-locked: the sequence counter is bumped in the same critical
	// section that reads the state, so the number and the snapshot it stamps cannot disagree —
	// and every view is built in it, so the master's copy and each player's copy of one seq
	// describe the same instant. The comparison with playerBars is in it too, so two
	// snapshots cannot both decide against the same stale copy.
	type send struct {
		c   *Client
		msg Message
	}
	r.mu.Lock()
	r.barsSeq++
	var out []send
	for pid, c := range r.clients {
		if pid == r.masterUUID {
			view := newBarsUpdatedPayload(session, true, nil)
			view.Seq = r.barsSeq
			out = append(out, send{c: c, msg: NewServerMessage(MsgTypeBarsUpdated, view)})
			continue
		}
		view := r.playerBarsPayloadLocked(session, pid)
		if !r.notePlayerBarsSentLocked(pid, barsViewKey(view)) {
			continue
		}
		view.Seq = r.barsSeq
		out = append(out, send{c: c, msg: NewServerMessage(MsgTypeBarsUpdated, view)})
	}
	r.mu.Unlock()
	for _, s := range out {
		s.c.SendMessage(s.msg)
	}
}

// playerBarsPayloadLocked é a vista das barras de um jogador: só o que o mestre já abriu, e só
// dos personagens que ele tem ou vê agora. A MESMA para o bars_updated e para o
// match_full_state.bars. O chamador segura r.mu (leitura basta).
func (r *Room) playerBarsPayloadLocked(session *matchsession.MatchSession, pid uuid.UUID) BarsUpdatedPayload {
	return barsPayload(session.PlayerBarsView(pid, func(charID uuid.UUID) bool {
		return r.seesCharacterLocked(pid, charID)
	}))
}

// notePlayerBarsSentLocked decides whether a snapshot whose view for pid is key goes to pid,
// and if so records it as what pid holds. The caller holds mu (write).
func (r *Room) notePlayerBarsSentLocked(pid uuid.UUID, key []byte) bool {
	r.barsCacheMu.Lock()
	defer r.barsCacheMu.Unlock()
	if prev, ok := r.playerBars[pid]; ok && bytes.Equal(key, prev) {
		return false
	}
	r.notePlayerBarsCacheLocked(pid, key)
	return true
}

// notePlayerBarsHandedLocked records that pid was just handed the view key in a
// match_full_state: from here on it is what pid holds. The caller holds mu (a read lock is
// enough).
func (r *Room) notePlayerBarsHandedLocked(pid uuid.UUID, key []byte) {
	r.barsCacheMu.Lock()
	defer r.barsCacheMu.Unlock()
	r.notePlayerBarsCacheLocked(pid, key)
}

// notePlayerBarsCacheLocked grava key como a vista de pid. O chamador segura barsCacheMu.
func (r *Room) notePlayerBarsCacheLocked(pid uuid.UUID, key []byte) {
	if r.playerBars == nil {
		r.playerBars = make(map[uuid.UUID][]byte)
	}
	r.playerBars[pid] = key
}

// barsViewKey is a bars view as JSON with seq zero — what two snapshots are compared by. JSON
// rather than a deep compare: the map keys marshal sorted and the rows come sorted by ID, so
// equal views give equal bytes, and the wire is exactly what "nothing changed" is about.
func barsViewKey(p BarsUpdatedPayload) []byte {
	p.Seq = 0
	key, _ := json.Marshal(p)
	return key
}

// O histórico da mão do mestre e o aviso usam os mesmos leitores. O
// recálculo seguinte guarda também quem passou a enxergar a porta aberta.
func (b *wallSightBatch) broadcastWallStateChangedGated(wallID string, open, locked bool) map[uuid.UUID]masteraction.View {
	r := b.room
	r.mu.RLock()
	w := r.walls[wallID]
	private := domainservice.PrivateDoor(w)
	var views map[uuid.UUID]masteraction.View
	if r.session != nil {
		views = r.sessionPlayerViewsLocked(uuid.Nil, func(pid uuid.UUID) (masteraction.View, bool) {
			return masteraction.ViewFull, r.session.KnowsDoor(pid, w) ||
				(open && domainservice.IsWallInSight(w, r.session.GetVisibility(pid)))
		})
	}
	r.mu.RUnlock()
	msg := NewServerMessage(MsgTypeWallStateChanged, WallStateChangedPayload{WallID: wallID, Open: open, Locked: locked})
	r.dispatchPerPlayer(func(pid uuid.UUID, master bool) *Message {
		if private && !master && views[pid] != masteraction.ViewFull {
			return nil
		}
		return &msg
	})
	return views
}

// broadcastWallHpChanged dispatches wall_hp_changed only to clients who can see the wall.
// The master always receives it. The payload carries no wall type, so this never leaks
// secret-door identity.
func (b *wallSightBatch) broadcastWallHpChanged(w mapentity.WallSegment) {
	r := b.room
	r.dispatchPerPlayer(func(pid uuid.UUID, isMaster bool) *Message {
		if !isMaster && !domainservice.IsWallInSight(w, r.visibilityFor(pid)) {
			return nil
		}
		m := NewServerMessage(MsgTypeWallHpChanged, WallHpChangedPayload{
			WallID:    w.ID,
			HP:        w.HP,
			MaxHP:     w.MaxHP,
			Destroyed: w.Destroyed,
		})
		return &m
	})
}

// revealSecretDoors marks each target wall revealed in the session and broadcasts the full
// real WallSegment to ALL clients. Master-only; the caller gates on master.
//
// A target wall the server does not know answers unknown_wall to client — the master, always,
// since the caller already gated on master — instead of the silent skip this used to be (spec
// §4.3, "Última defesa"). The rest of the batch still runs.
//
// It returns the walls it actually revealed and what each player of the session saw: a reveal
// goes to everyone, so everyone saw it in full (spec §4.8). Both are empty when nothing was
// revealed — then there is no master action to record.
func (r *Room) revealSecretDoors(client *Client, targetIDs []uuid.UUID) ([]string, map[uuid.UUID]masteraction.View) {
	r.mu.Lock()
	sess := r.session
	for _, targetID := range targetIDs {
		wallID := targetID.String()
		if sess != nil {
			sess.RevealSecretDoor(wallID)
			if w, ok := sess.GetWall(wallID); ok {
				r.walls[wallID] = w
			}
		} else if w, ok := r.walls[wallID]; ok {
			w.Revealed = true
			r.walls[wallID] = w
		}
	}
	r.mu.Unlock()

	var revealed []string
	for _, targetID := range targetIDs {
		wallID := targetID.String()
		r.mu.RLock()
		var w mapentity.WallSegment
		var ok bool
		if sess != nil {
			w, ok = sess.GetWall(wallID)
		} else {
			w, ok = r.walls[wallID]
		}
		r.mu.RUnlock()
		if !ok {
			client.SendMessage(NewErrorMessage("unknown_wall",
				"Essa parede não está no mapa da partida."))
			continue
		}
		msg := NewServerMessage(MsgTypeWallRevealed, WallRevealedPayload{Wall: toWallSegmentPayload(w)})
		r.dispatchMapChange(func(uuid.UUID, bool) *Message { return &msg })
		revealed = append(revealed, wallID)
	}
	// Depois de wall_revealed, envie visibility_updated mesmo se a visão continuar igual.
	r.pushVisibilityUpdates()
	if len(revealed) == 0 {
		return nil, nil
	}
	return revealed, r.sessionViews(seenByAll)
}

// O aviso da parede já saiu. O mapa atualizado precisa chegar antes das barras e dos status.
func (r *Room) pushVisibilityUpdates() {
	sight := r.beginWallSight()
	sight.update()
	sight.finish()
}

// buildPieceView é o piece_view da peça que o mestre observa: o que ela vê agora, de onde
// está — sem memória, sem a regra de peça própria por jogador (FilterPerspective). nil quando
// não há observação, não há sessão ou a peça observada saiu do tabuleiro; nesse último caso a
// observação é limpa, para que uma peça que volte com o mesmo id não seja observada de surpresa.
//
// Calculado sob demanda, nunca em cache: o mestre continua sem LOS próprio (ver relayPieceMove).
//
// Quem chama NÃO pode estar segurando r.mu.
func (r *Room) buildPieceView() *Message {
	r.mu.RLock()
	watched := r.masterViewPieceID
	if watched == "" || r.session == nil {
		r.mu.RUnlock()
		return nil
	}
	viewer, ok := r.pieces[watched]
	if !ok {
		r.mu.RUnlock()
		// Um lock de escrita separado, nunca um upgrade do de leitura acima; só limpa se
		// ninguém escolheu outra peça no intervalo.
		r.mu.Lock()
		if r.masterViewPieceID == watched {
			r.masterViewPieceID = ""
		}
		r.mu.Unlock()
		return nil
	}
	grid := r.session.GetGrid()
	allWalls := make([]mapentity.WallSegment, 0, len(r.walls))
	for _, w := range r.walls {
		allWalls = append(allWalls, w)
	}
	// A peça observada vê como o dono dela: quem está Escondido para ele some aqui também. O
	// NPC é do mestre, e para o mestre o Escondido não esconde nada.
	watcher := r.session.GetCharToPlayer()[viewer.CharacterID]
	pieceProj := make([]domainservice.PieceVisibility, 0, len(r.pieces))
	for _, p := range r.pieces {
		pv := pieceVisibilityOf(p, grid)
		if watcher != uuid.Nil && r.pieceHiddenForLocked(watcher, p) {
			pv.Visible = false
		}
		pieceProj = append(pieceProj, pv)
	}
	poly := r.session.VisibilityFrom(pieceVisibilityOf(viewer, grid).Pos)
	r.mu.RUnlock()

	walls, visIDs := domainservice.FilterPerspective(allWalls, pieceProj, poly, watched)
	wallIDs := make([]string, 0, len(walls))
	for _, w := range walls {
		wallIDs = append(wallIDs, w.ID)
	}
	pieceIDs := make([]string, 0, len(visIDs))
	for id := range visIDs {
		pieceIDs = append(pieceIDs, id)
	}
	slices.Sort(wallIDs)
	slices.Sort(pieceIDs)
	msg := NewServerMessage(MsgTypePieceView, PieceViewPayload{
		PieceID:         watched,
		VisiblePolygons: polysToPayload([]domainservice.VisibilityPolygon{poly}),
		WallIDs:         wallIDs,
		PieceIDs:        pieceIDs,
	})
	return &msg
}

// pushMasterPieceView manda ao mestre um piece_view novo, quando ele observa uma peça. Vai pela
// fila DIRETA do mestre (sendToMaster → client.SendMessage), a mesma do piece_moved e do
// map_full_state, então chega sempre depois da notícia que mudou a visão.
//
// Quem chama NÃO pode estar segurando r.mu.
func (r *Room) pushMasterPieceView() {
	if msg := r.buildPieceView(); msg != nil {
		r.sendToMaster(*msg)
	}
}

// pieceVisibilityOf é uma peça como os filtros de fog a leem: o centro LOCAL dela e se ela
// aparece. Visible nil é peça visível.
func pieceVisibilityOf(p PieceMovedPayload, grid mapentity.GridShape) domainservice.PieceVisibility {
	x, y := slotPayloadToLocal(p.Slot, grid)
	visible := true
	if p.Visible != nil {
		visible = *p.Visible
	}
	return domainservice.PieceVisibility{
		ID:          p.PieceID,
		CharacterID: p.CharacterID,
		Pos:         domainservice.Point2D{X: x, Y: y},
		Visible:     visible,
	}
}

// visibilityFor returns the cached visibility polygons for a player (nil if no session).
func (r *Room) visibilityFor(pid uuid.UUID) []domainservice.VisibilityPolygon {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.session == nil {
		return nil
	}
	return r.session.GetVisibility(pid)
}

// gridShape returns the session's grid when a match is live, else the room's grid.
func (r *Room) gridShape() mapentity.GridShape {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.session != nil {
		return r.session.GetGrid()
	}
	return r.grid
}

// slotToAB reads a piece's grid position [a, b] out of its SlotPayload — (a, b) is (q, r)
// axial on a hex slot, (col, row) on a square one. Shared by slotPayloadToLocal (which turns
// it into a LOCAL point) and pieceSlotOf (which reports it as the Move.From a/b pair
// verbatim), so the two never drift into disagreeing about which field means what.
func slotToAB(s SlotPayload) (a, b int) {
	if s.Kind == "hex" {
		if s.Q != nil {
			a = *s.Q
		}
		if s.R != nil {
			b = *s.R
		}
		return a, b
	}
	if s.Col != nil {
		a = *s.Col
	}
	if s.Row != nil {
		b = *s.Row
	}
	return a, b
}

// slotPayloadToLocal returns the center of a piece's slot in the grid's LOCAL (pre-transform)
// space — the space walls and visibility polygons live in.
func slotPayloadToLocal(s SlotPayload, g mapentity.GridShape) (float64, float64) {
	a, b := slotToAB(s)
	return mapservice.SlotCenterToLocal(a, b, g)
}

// PlayerPiecePositions implements matchsession.PiecePositionSource. It returns the LOCAL
// positions of the pieces owned by playerID (resolved via the session's char→player map).
//
// LOCKING: the caller MUST already hold r.mu. This method deliberately takes no lock of
// its own because the session calls it back from inside RecomputeVisibility, which every
// caller invokes while holding r.mu for writing — taking r.mu.RLock() here would be an
// RLock inside a Lock on the same goroutine, which deadlocks Go's RWMutex permanently.
// This matches the room-owns-the-lock invariant documented in game-server.instructions.md.
// Guarded by TestRecomputeVisibilityUnderRoomWriteLock_DoesNotDeadlock.
func (r *Room) PlayerPiecePositions(playerID uuid.UUID) []domainservice.Point2D {
	grid := r.grid
	if r.session != nil {
		grid = r.session.GetGrid()
	}
	var charToPlayer map[string]uuid.UUID
	if r.session != nil {
		charToPlayer = r.session.GetCharToPlayer()
	}
	out := make([]domainservice.Point2D, 0)
	for _, p := range r.pieces {
		// Safe default: if the char→player map is missing, own nothing rather than
		// treating every piece as this player's LOS origin.
		if charToPlayer == nil || charToPlayer[p.CharacterID] != playerID {
			continue
		}
		x, y := slotPayloadToLocal(p.Slot, grid)
		out = append(out, domainservice.Point2D{X: x, Y: y})
	}
	return out
}

// buildMapFullState builds the filtered map_full_state for one viewer. Master gets the
// unfiltered board with no polygons; players get LOS-filtered walls/pieces plus their
// visible polygons and explored cells.
func (r *Room) buildMapFullState(playerID uuid.UUID, isMaster bool) *Message {
	r.mu.RLock()
	allWalls := make([]mapentity.WallSegment, 0, len(r.walls))
	for _, w := range r.walls {
		allWalls = append(allWalls, w)
	}
	allPieces := make([]PieceMovedPayload, 0, len(r.pieces))
	pieceProj := make([]domainservice.PieceVisibility, 0, len(r.pieces))
	grid := r.grid
	if r.session != nil {
		grid = r.session.GetGrid()
	}
	boardBg := r.bg
	revision := r.mapRevision
	var mapID string
	if r.mapUUID != uuid.Nil {
		mapID = r.mapUUID.String()
	}
	var visited []uuid.UUID
	if isMaster {
		visited = slices.Clone(r.visitedMaps)
	}
	for _, p := range r.pieces {
		allPieces = append(allPieces, p)
		pv := pieceVisibilityOf(p, grid)
		// O Escondido por jogador entra nos filtros como uma peça visible:false — só nesta
		// projeção, nunca no PieceMovedPayload (o visible dele é global e vai gravado).
		if !isMaster && r.pieceHiddenForLocked(playerID, p) {
			pv.Visible = false
		}
		pieceProj = append(pieceProj, pv)
	}
	var polys []domainservice.VisibilityPolygon
	fogMode := fogentity.FogModeLive
	var memory *fogentity.PlayerMemory
	charToPlayer := map[string]uuid.UUID{}
	// LOS fog applies only once a match is live. In the lobby (no session) there is no LOS,
	// but secret doors are still masked and invisible pieces hidden from non-master players.
	isLobby := r.session == nil
	if r.session != nil {
		polys = r.session.GetVisibility(playerID)
		fogMode = r.session.GetFogMode()
		charToPlayer = r.session.GetCharToPlayer()
		if m, ok := r.session.GetPlayerMemory(playerID); ok && m != nil {
			// Depois de soltar r.mu, um movimento pode acrescentar paredes a Seen.
			cp := *m
			cp.Seen = maps.Clone(m.Seen)
			memory = &cp
		}
	}
	afterSnapshot := r.afterMapSnapshot
	r.mu.RUnlock()
	if afterSnapshot != nil {
		afterSnapshot()
	}

	var walls []mapentity.WallSegment
	var visIDs map[string]bool
	switch {
	case isMaster:
		// Master sees the true board, unmasked, with every piece.
		walls, visIDs = domainservice.FilterMapState(
			allWalls, pieceProj, polys, memory, fogMode, playerID, charToPlayer, true,
		)
	case isLobby:
		// Lobby: no LOS gating, but mask unrevealed secret doors and hide invisible pieces.
		walls, visIDs = computeLobbyMapState(allWalls, pieceProj)
	default:
		// In-match player: full per-player LOS filtering.
		walls, visIDs = domainservice.FilterMapState(
			allWalls, pieceProj, polys, memory, fogMode, playerID, charToPlayer, false,
		)
	}

	pieces := make([]PieceMovedPayload, 0, len(allPieces))
	for _, p := range allPieces {
		if isMaster || visIDs[p.PieceID] {
			pieces = append(pieces, p)
		}
	}
	wallPayloads := make([]WallSegmentPayload, len(walls))
	for i, w := range walls {
		wallPayloads[i] = toWallSegmentPayload(w)
	}
	payload := MapFullStatePayload{MapUUID: mapID, MapRevision: revision, VisitedMapUUIDs: visited,
		Pieces: pieces, Walls: wallPayloads, FogMode: string(fogMode),
		Bg: toBgImagePayload(boardBg),
	}
	if grid.CellSize > 0 {
		g := toGridShapePayload(grid)
		payload.Grid = &g
	}
	if !isMaster && !isLobby {
		payload.VisiblePolygons = polysToPayload(polys)
	}
	msg := NewServerMessage(MsgTypeMapFullState, payload)
	return &msg
}

// sendMatchFullStateLocked requer r.mu de escrita até o enfileiramento.
// Uma edição que mude opções ou remova um card precisa entrar na fila depois
// do retrato que ainda os inclui. SendMessage não espera pela escrita no socket.
func (r *Room) sendMatchFullStateLocked(c *Client) bool {
	playerID := c.userUUID
	isMaster := r.IsMaster(playerID)
	payload := r.buildMatchFullStateLocked(playerID, isMaster)
	if payload == nil {
		return false
	}
	var views map[uuid.UUID][]byte
	payload.StatusEffects, views = r.statusEffectsForLocked(playerID, isMaster)
	payload.Vitals = r.vitalsForLocked(c)
	if isMaster {
		payload.VitalViewers = vitalViewersPayload(r.session.VitalViewers())
	}
	if r.guardViews == nil {
		r.guardViews = make(map[uuid.UUID][]FeintGuardPayload)
	}
	payload.FeintGuards = r.feintGuardsForLocked(playerID, r.session.OpenFeintGuards())
	r.guardViews[playerID] = payload.FeintGuards
	if r.statusViews == nil {
		r.statusViews = make(map[uuid.UUID]map[uuid.UUID][]byte)
	}
	r.statusViews[playerID] = views
	payload.Observations = r.observationsForLocked(playerID)
	r.skillTestsForFullStateLocked(payload, playerID, isMaster)
	r.chainsForFullStateLocked(payload, playerID, isMaster)
	if isMaster {
		payload.ConfiguringReactions = r.configuringForFullStateLocked()
		payload.PerceptionRules = perceptionRulesPayload(r.session.PerceptionRules())
		payload.HiddenAttackPolicies = r.session.HiddenAttackPolicies()
		// O aviso de morte volta enquanto o relógio está parado por ele (fase 3, PR 2).
		payload.DyingWarning = r.dyingWarningPayloadLocked()
	}
	c.SendMessage(NewServerMessage(MsgTypeMatchFullState, *payload))
	return true
}

func (r *Room) buildMatchFullStateLocked(playerID uuid.UUID, isMaster bool) *MatchFullStatePayload {
	session := r.session
	if session == nil {
		return nil
	}

	var payload MatchFullStatePayload
	payload.ReactionOptions = []ReactionOptionPayload{}
	if isMaster {
		payload.Bars = newBarsUpdatedPayload(session, true, nil)
	} else {
		payload.Bars = r.playerBarsPayloadLocked(session, playerID)
		r.notePlayerBarsHandedLocked(playerID, barsViewKey(payload.Bars))
	}
	// The CURRENT counter, not a new one — see MatchFullStatePayload.Bars' own doc comment.
	// broadcastBars is the only place that bumps r.barsSeq; this just reads it.
	payload.Bars.Seq = r.barsSeq
	payload.PassiveValue = session.GetRules().PassiveValue()
	clockState := r.clockPayloadLocked(session)
	payload.Clock = &clockState

	if scene := session.GetActiveScene(); scene != nil {
		// The same struct scene_changed sends, not a second flattened copy of it — see
		// MatchFullStatePayload.Scene's own doc comment.
		payload.Scene = &SceneChangedPayload{
			SceneID:  scene.GetID(),
			Category: string(scene.GetCategory()),
			// BriefInitialDescription is a public field on scene.Scene, not a getter — there is
			// no GetBriefInitialDescription method (the brief for this task assumed one;
			// checked against the real type before writing this).
			BriefInitialDescription: scene.BriefInitialDescription,
		}
	}
	if round := session.GetActiveRound(); round != nil {
		payload.RoundMode = string(round.GetMode())
		// HasOpenTurn, not a bare "CurrentTurn() != nil" check: CurrentTurn returns the round's
		// LAST turn regardless of whether it already closed, and a round sits with its last
		// turn closed for the whole window between close_turn and the next open_next_action.
		// A bare nil check would hand a late joiner a stale OpenTurn for a turn that already
		// settled — and would hand the master a Resolution for it too, which is table state
		// they were already sent when it closed, not something this snapshot owes them again.
		if round.HasOpenTurn() && r.pendingSight == uuid.Nil {
			t := round.CurrentTurn()
			// GetAction returns a COPY (turn.go is explicit about this — ActionRef is the one
			// that hands out a pointer, deliberately narrower, for the one caller that mutates
			// it). Assigning it to a variable first, then calling GetActorID on the variable,
			// is required: Go cannot take the address of a bare method-call result to satisfy
			// GetActorID's pointer receiver.
			act := t.GetAction()
			// v is this recipient's Viewer — built once and reused for BOTH the action
			// projection below and, on the master branch, the resolution projection: the two
			// used to build their own copy of the exact same owns-lookup loop (viewerFor's own
			// doc).
			v := r.viewerFor(playerID, isMaster)
			payload.ReactionOptions = r.reactionOptionsLocked(t, v)
			if r.optionViews == nil {
				r.optionViews = map[uuid.UUID]ReactionOptionsUpdatedPayload{}
			}
			r.optionViews[playerID] = ReactionOptionsUpdatedPayload{TurnID: t.GetID(), ReactionOptions: payload.ReactionOptions}
			if !v.Perceives(act.GetActorID()) {
				// O mesmo corte do turn_opened ao vivo para um ator Escondido.
				payload.OpenTurn = &OpenTurnPayload{TurnID: t.GetID(), ActorHidden: true}
			} else {
				payload.OpenTurn = &OpenTurnPayload{
					TurnID:  t.GetID(),
					ActorID: act.GetActorID(),
					// ActionID and Action are B2 (design spec §4.2): the same two fields the live
					// turn_opened carries, projected by the exact same rule (turnActionWireLocked) — a
					// reconnecting client's snapshot can never disagree with the live event they
					// may already have received.
					ActionID: act.GetID(),
					// The opening saved the piece's actual origin for this same fog decision.
					Action: r.turnActionWireLocked(act, playerID, v, moveFromOf(act)),
				}
			}
			// The opened reactions, in opening order, each cut as the live reaction_opened cut
			// it — reactionWireLocked needs r.mu, held here for the whole function.
			reactions := t.GetReactions()
			byID := make(map[uuid.UUID]action.Action, len(reactions))
			for _, re := range reactions {
				byID[re.GetID()] = re
			}
			openedIDs := t.OpenedReactionIDs()
			opened := make(map[uuid.UUID]bool, len(openedIDs))
			for _, id := range openedIDs {
				opened[id] = true
				// A reação aberta de um reator Escondido para este leitor fica de fora (o
				// reaction_opened dele chegou reduzido).
				if re, ok := byID[id]; ok && !v.HiddenReactions[id] {
					payload.OpenTurn.Reactions = append(payload.OpenTurn.Reactions, r.reactionWireLocked(re, playerID, v))
				}
			}
			// This recipient's own reactions, opened or not (OwnReactions' doc) — the master's
			// through their NPCs, which charToPlayer maps to them. Unprojected: the owner sees
			// their own true kind and what it consumed.
			charToPlayer := session.GetCharToPlayer()
			for _, re := range reactions {
				// A seated default is not an answer the owner gave: they can still send one,
				// and listing it would tell a reconnecting client they had already reacted.
				if charToPlayer[re.GetActorID().String()] != playerID || t.IsSeated(re.GetID()) {
					continue
				}
				payload.OwnReactions = append(payload.OwnReactions, OwnReactionPayload{
					ReactToID: r.visibleParentLocked(re.ReactToID, v), Suspended: re.StrikeSuspended,
					ReactionID: re.GetID(), ActorID: re.GetActorID(),
					ReactionKind: string(re.ReactionKind), Opened: opened[re.GetID()],
					// A fresh slice: never nil (always a list on the wire), and never aliasing
					// the turn's own reaction once the lock is released.
					ConsumedActionIDs: append([]uuid.UUID{}, re.ConsumedActionIDs...),
					Chain:             r.ownDeclaredChainLocked(re.GetID()),
				})
			}
			if isMaster && !r.waitingForDoorLocked(t.GetID()) {
				// PeekTurnResolution nunca tira dado nem anda as correntes de
				// testes. Os dados que um viés pede e o andar das correntes já aconteceram no
				// comando que mudou algo (ResolveTurn sob a trava de escrita).
				if res := session.PeekTurnResolution(t); res != nil {
					// ProjectResolution is called even though this branch is master-only and the
					// projection is the IDENTITY for a master (Viewer.SeesAllOf is true for every
					// character, and PendingReactions/Errors are exactly what a master keeps).
					// The call is here so the PORT is already the right shape: without it this is
					// the only emitter of a resolution that never goes through the projection,
					// and the day reaction visibility stops being master-only it would start
					// leaking with no test able to catch it.
					p := newResolutionUpdatedPayload(t.GetID(), domainservice.ProjectResolution(res, v))
					payload.Resolution = &p
				}
			}
		}
	}

	if isMaster {
		// MASTER-ONLY, the same axis Resolution above is gated on, and for the reason
		// MatchFullStatePayload.Queue documents: the queue is secret. Deliberately OUTSIDE the
		// round/HasOpenTurn block — the queue exists whether or not a turn is open, and the
		// state a reconnecting master is most likely to land in ("nothing opened yet, three
		// things waiting") is exactly the one where round.HasOpenTurn() is false.
		//
		// PendingActions reads s.activeQueue with no lock of its own; r.mu (held for this whole
		// function) is what serializes it against a concurrent enqueue_action.
		for _, a := range session.PendingActions() {
			payload.Queue = append(payload.Queue, r.newActionQueuedPayloadLocked(session, a))
		}
	} else {
		// OwnQueue is B12 (design spec §4.2) — see MatchFullStatePayload.OwnQueue's own doc for
		// the shape and the reconciliation rule. Deliberately OUTSIDE the round/HasOpenTurn
		// block too, mirroring Queue above: a recipient's own pending actions exist whether or
		// not a turn is open.
		//
		// charToPlayer is read directly rather than through r.viewerFor: viewerFor builds an
		// Owns SET keyed by character for a visibility deny-list, which is not what this filter
		// needs — this is the same actor-owns-the-queue-entry check EnqueueAction itself made
		// at insertion time (matchsession.EnqueueAction's own doc), just re-applied per pending
		// action instead of once at insert.
		//
		// The slice is built non-nil even when no entry matches, and the field is a taken
		// address of it — never left as the zero `*[]OwnQueuedActionPayload` (nil) — so a
		// non-master ALWAYS gets `"ownQueue": []` at minimum. See the field's own doc for why
		// that distinction (present-and-empty vs absent) matters to a reconnecting client.
		charToPlayer := session.GetCharToPlayer()
		pending := session.PendingActions()
		own := make([]OwnQueuedActionPayload, 0, len(pending))
		for _, a := range pending {
			if charToPlayer[a.GetActorID().String()] != playerID {
				continue
			}
			own = append(own, OwnQueuedActionPayload{
				ActionID: a.GetID(),
				Action:   actionwire.From(*a, actionwire.Declaration),
				Chain:    r.ownDeclaredChainLocked(a.GetID()),
			})
		}
		payload.OwnQueue = &own
	}

	return &payload
}

// newActionQueuedPayload is one pending action as the MASTER reads it: the ID pull_action
// needs, who queued it, which clocks it will charge, and — B1, design spec §4.2 — the whole
// declaration, at actionwire.Full. No projection: both surfaces this feeds are already
// master-only, so Full is safe here the same way it is safe on the REST Action History (see
// ActionQueuedPayload's own doc).
//
// Shared by the action_queued emitted at enqueue time and by match_full_state's Queue, so the
// live event and the snapshot can never describe the same action differently.
//
// StatusNotes são as anotações dos status do ator que valem para esta action (statusNotesFor).
// O chamador segura r.mu (leitura basta).
func (r *Room) newActionQueuedPayloadLocked(session *matchsession.MatchSession, a *action.Action) ActionQueuedPayload {
	p := newActionQueuedPayload(a)
	p.StatusNotes = statusNotesFor(session.StatusSummaryOf(a.GetActorID()), a)
	return p
}

func newActionQueuedPayload(a *action.Action) ActionQueuedPayload {
	bars := make([]string, 0, 2)
	for _, b := range a.Bars() {
		bars = append(bars, string(b))
	}
	p := ActionQueuedPayload{
		ActionID: a.GetID(), ActorID: a.GetActorID(), Bars: bars,
		Action:     actionwire.From(*a, actionwire.Full),
		Conditions: conditionPayloadsOf(domainservice.ActionConditions(*a)),
	}
	if a.Attack != nil && a.Feint == nil {
		p.DamageSkill = enum.Force.String()
		if a.Attack.Grab != "" {
			p.DamageSkill = enum.Grab.String()
		}
	}
	return p
}

func polysToPayload(polys []domainservice.VisibilityPolygon) [][]Point2DPayload {
	out := make([][]Point2DPayload, 0, len(polys))
	for _, poly := range polys {
		pts := make([]Point2DPayload, 0, len(poly.Vertices))
		for _, v := range poly.Vertices {
			pts = append(pts, Point2DPayload{X: v.X, Y: v.Y})
		}
		out = append(out, pts)
	}
	return out
}

// computeLobbyMapState computes masked walls and piece visibility for the lobby phase.
// It masks unrevealed secret doors (calling MaskSecretDoorForPlayer) and passes through
// normal walls. This wiring must remain testable independently since the computed walls
// are not sent to clients (see buildMapFullState override at ~line 1144).
func computeLobbyMapState(allWalls []mapentity.WallSegment, pieceProj []domainservice.PieceVisibility) ([]mapentity.WallSegment, map[string]bool) {
	walls := make([]mapentity.WallSegment, 0, len(allWalls))
	for _, w := range allWalls {
		if w.WallType == mapentity.WallTypeSecretDoor && !w.Revealed {
			walls = append(walls, domainservice.MaskSecretDoorForPlayer(w))
		} else {
			walls = append(walls, w)
		}
	}
	visIDs := make(map[string]bool, len(pieceProj))
	for _, p := range pieceProj {
		if p.Visible {
			visIDs[p.ID] = true
		}
	}
	return walls, visIDs
}

// applyAndRelayPieceMove puts a piece on the board and tells everyone entitled to know.
//
// The fog gate is the point, and it is a PAIR: whoever can see the destination gets
// piece_moved, whoever could only see the origin gets piece_removed (the piece walked out of
// sight), whoever sees neither gets nothing. That is why the server-applied move reuses this
// instead of growing a second path — and why it stays on piece_moved rather than a new type,
// which would have to duplicate the pair to keep the "walked out of sight" case.
//
// origin é a conexão que já desenhou o arrasto no lobby. O aviso pula a
// conta dela. Quando o servidor move, chama relayPieceMove diretamente
// com uuid.Nil e o aviso sem remetente vai a todos que podem ver a peça.
//
// The owner is not a parameter: it comes from payload.CharacterID through GetCharToPlayer().
// The PLAYER who owns the moved character gets a fresh map_full_state, because their line of
// sight just changed — and that holds even when the mover is someone else (the master dragging
// a player's piece, or the engine applying a resolved move). An NPC's owner is the master,
// whose view has no fog, so an NPC's move refreshes nobody (see relayPieceMove).
//
// The caller must NOT hold r.mu — this takes it, and so do gridShape, visibilityFor,
// dispatchPerPlayer and buildMapFullState. The short lock/unlock blocks here and in
// relayPieceMove are deliberate: nothing that sends to a client runs inside a critical section.
func (r *Room) applyAndRelayPieceMove(payload PieceMovedPayload, origin *Client) {
	r.mu.Lock()
	old, hadOld := r.pieces[payload.PieceID]
	r.pieces[payload.PieceID] = payload
	r.noteLobbyEditLocked(origin)
	r.mu.Unlock()

	r.relayPieceMove(payload, old, hadOld, origin.userUUID)
}

// applyAndRelayPieceMoveIfOwned is applyAndRelayPieceMove, guarded: it only writes when the
// piece STILL exists with the exact CharacterID requireCharacterID — checked in the SAME
// critical section as the write, not before it.
//
// This is the fix for a TOCTOU handlePieceMoved's player path would otherwise hit:
// playerOwnsExistingPiece's ownership read is I/O and runs UNLOCKED, so a concurrent
// handlePieceRemoved (master-only) can delete the exact piece being approved while that read
// is in flight. Re-checking existence and CharacterID here, atomically with the write, is what
// stops a stale approval from resurrecting a piece the master just removed — relayed to the
// table and persisted, as if the removal had never happened (review round 1, Important 1).
//
// Returns false — writing, relaying and persisting NOTHING — when the piece is gone or its
// CharacterID no longer matches; the caller must refuse the same way it would have refused
// had playerOwnsExistingPiece failed outright.
//
// The caller must NOT hold r.mu.
func (r *Room) applyAndRelayPieceMoveIfOwned(
	payload PieceMovedPayload, origin *Client, requireCharacterID string,
) bool {
	r.mu.Lock()
	old, hadOld := r.pieces[payload.PieceID]
	if !hadOld || old.CharacterID != requireCharacterID {
		r.mu.Unlock()
		return false
	}
	r.pieces[payload.PieceID] = payload
	r.noteLobbyEditLocked(origin)
	r.mu.Unlock()

	r.relayPieceMove(payload, old, hadOld, origin.userUUID)
	return true
}

// relayPieceMove is everything applyAndRelayPieceMove does once the board is already written:
// the fog-gated per-player dispatch and the owner's refreshed map_full_state. It is split out
// so a caller that has to CHOOSE the piece before writing it — applyOpenedMove does — can do
// the read and the write in one critical section and still reuse the relay.
//
// old/hadOld are the piece as it stood BEFORE the write; they are what the piece_removed half
// of the pair is decided on.
//
// It returns what each player of the session saw of the move (spec §4.8) — the SAME fog gate
// the dispatch uses (pieceMoveView), run over every player of the session, connected or not.
// Only a master action records it; every other caller ignores it. nil in the lobby.
//
// The caller must NOT hold r.mu.
func (r *Room) relayPieceMove(payload, old PieceMovedPayload, hadOld bool, origin uuid.UUID) map[uuid.UUID]masteraction.View {
	grid := r.gridShape()
	newX, newY := slotPayloadToLocal(payload.Slot, grid)
	var oldX, oldY float64
	if hadOld {
		oldX, oldY = slotPayloadToLocal(old.Slot, grid)
	}

	// A server-authored move carries no sender. NewClientMessage with uuid.Nil would encode
	// the same bytes, but saying NewServerMessage keeps the intent readable at the call site.
	moved := NewServerMessage(MsgTypePieceMoved, payload)
	removed := NewServerMessage(MsgTypePieceRemoved, PieceRemovedPayload{PieceID: payload.PieceID})
	if origin != uuid.Nil {
		moved = NewClientMessage(MsgTypePieceMoved, origin, payload)
		removed = NewClientMessage(MsgTypePieceRemoved, origin, PieceRemovedPayload{PieceID: payload.PieceID})
	}

	// The owner of the moved character is resolved from the CHARACTER, not from the sender: a
	// move the owner did not send (master drag, engine-applied move) changes their sight just
	// the same, and resolving it here is what lets the server-authored path reuse this helper.
	r.mu.RLock()
	sess := r.session
	live := sess != nil
	var owner uuid.UUID
	if sess != nil {
		owner = sess.GetCharToPlayer()[payload.CharacterID]
	}
	r.mu.RUnlock()
	// An NPC is "owned" by the master in charToPlayer, but the master's view has no fog: they
	// see the board unfiltered, and buildMapFullState drops the polygons for isMaster anyway.
	// Treating the master as an owner cost a recompute of (NPCs × walls) under the WRITE lock,
	// a PlayerMemory nobody ever reads, and the whole board resent to the master on every drag.
	// So the master owns nothing here: the recompute, the memory and the extra map_full_state
	// are all skipped. The master still hears about the move through the isMaster branch of
	// the dispatch below — or gets no echo, when the master is the one who dragged it. This
	// holds for all three paths through here: a client drag, a turn's move, a reaction escape.
	// Ver o tabuleiro pelos olhos de uma peça (watch_piece_view) não muda isso: essa visão é
	// calculada sob demanda a partir da posição da peça (buildPieceView), nunca guardada aqui.
	if owner == r.masterUUID {
		owner = uuid.Nil
	}

	// The owner's line of sight is recomputed BEFORE the dispatch below, not after it.
	//
	// The fog gate in the dispatch reads the CACHE (r.visibilityFor), which is pure. Refreshing
	// the cache afterwards gated the owner on the polygon of the slot they had just LEFT: a
	// piece stepping out of its own former field of view scored seesOld=true, seesNew=false,
	// and its own owner was sent piece_removed for it — the corrective map_full_state only
	// arriving later. A client that treats piece_removed as authoritative and map_full_state as
	// a merge loses the token for good.
	//
	// Skipping the owner in the dispatch would hide the symptom too, but it would make the
	// map_full_state below their ONLY notice of the move — and that one is not sent when the
	// recompute fails. Fixing the staleness keeps the gate honest for every recipient instead
	// of carving out an exception, and still leaves the owner a piece_moved on the error path.
	var recomputeErr error
	if live && owner != uuid.Nil {
		r.mu.Lock()
		_, recomputeErr = r.session.RecomputeVisibility(owner)
		r.mu.Unlock()
		if recomputeErr != nil {
			// Logged, not swallowed: every other RecomputeVisibility call site in this file
			// logs, and a failure here means somebody is being gated on a stale polygon.
			log.Printf("piece move recompute visibility for %s: %v", owner, recomputeErr)
		}
	}

	// The fog gate, one player at a time: seeing the destination is the move (full); seeing only
	// the origin is the piece leaving (left, the piece_removed half); neither is nothing. Hidden
	// pieces never reach players — visible:false, or (per player) a character Hidden from them
	// (pieceHiddenForLocked). It is used TWICE — for the connected clients below, and for
	// every player of the session in views — so what is recorded is what was sent.
	// The caller of gate holds r.mu (read).
	newPt := domainservice.Point2D{X: newX, Y: newY}
	oldPt := domainservice.Point2D{X: oldX, Y: oldY}
	gate := func(pid uuid.UUID, polys []domainservice.VisibilityPolygon) (masteraction.View, bool) {
		return pieceMoveView(polys, newPt, oldPt, hadOld, r.pieceHiddenForLocked(pid, payload))
	}
	views := r.sessionViewsPer(gate)

	r.dispatchMapChange(func(pid uuid.UUID, isMaster bool) *Message {
		if origin != uuid.Nil && pid == origin {
			return nil // mover already applied the move locally
		}
		if isMaster {
			m := moved
			return &m
		}
		if !live {
			// Lobby phase: no fog, share the move with everyone.
			m := moved
			return &m
		}
		v, ok := r.gateForLocking(pid, gate)
		switch {
		case !ok:
			return nil
		case v == masteraction.ViewFull:
			m := moved
			return &m
		default:
			m := removed
			return &m
		}
	})
	// A peça andou: a visão de alguém pode ter mudado, então as barras e os status de cada um
	// são reacertados (syncSight) — por último, depois do piece_moved e do map_full_state do
	// dono, para que o jogador já tenha a peça quando os status dela chegam. Chamado aqui, e não
	// só no comando, porque este relay é o caminho de toda peça que anda (arrasto do mestre,
	// movimento aberto, fugas fechadas). O open_next_action/pull_action já mandam um
	// broadcastBars, mas ANTES do movimento — com a visão velha —, então aqui vai o syncSight
	// inteiro, não só a metade de status: sem ele, as barras do jogador ficariam com a visão de
	// antes do passo até o próximo comando. O preço é um bars_updated a mais para o mestre.
	defer r.syncSight()
	// Toda saída abaixo — inclusive a de owner == uuid.Nil, que é a que o movimento de um NPC
	// toma — atualiza a peça que o mestre observa, DEPOIS do piece_moved acima.
	defer r.pushMasterPieceView()

	// The owner's line of sight already changed, so resend them the full state. This stays
	// AFTER the dispatch on purpose: the negative assertions in the move tests use the owner's
	// second map_full_state as the ordering barrier that proves the relay was already queued.
	if !live || owner == uuid.Nil || recomputeErr != nil {
		return views
	}
	// The cache was refreshed even for an owner who is not connected — they would otherwise
	// reconnect onto a stale polygon. Only the push needs somebody on the other end.
	r.sendOwnerMap(owner)
	return views
}

// refuseIfInMatch is handlePieceMoved's and handlePieceRemoved's shared mid-match refusal
// (spec §4.3, "Quem move o quê", B14): once the start is committed, BOTH verbs are refused
// unconditionally for master AND player alike — the master moves/places/removes pieces
// through enqueue_master_action's move/remove (applyMasterPieceAction), and a player only ever
// moves by acting. This verb specifically is never the master's, in a match.
//
// Returns true when it sent a refusal — the caller must return immediately, without touching
// r.pieces or calling persistBoard.
func (r *Room) refuseIfInMatch(client *Client) bool {
	r.mu.RLock()
	inMatch := r.session != nil || r.state == roomStateStarting
	isMaster := r.masterUUID == client.userUUID
	r.mu.RUnlock()

	if !inMatch {
		return false
	}
	if isMaster {
		client.SendMessage(NewErrorMessage("forbidden", ErrMasterMovesByMasterAction.Error()))
	} else {
		client.SendMessage(NewErrorMessage("forbidden", ErrPlayersMoveByAction.Error()))
	}
	return true
}

// handlePieceMoved relays a move a client made in its own browser — but only in the LOBBY,
// and only a piece the sender is actually allowed to touch (spec §4.3, "Quem move o quê",
// B14). See refuseIfInMatch for the mid-match refusal.
//
// In the lobby the master can drag anything — the lobby has no notion of ownership beyond
// "the master runs the table". A player can only move a piece that ALREADY exists in
// r.pieces, whose CURRENT CharacterID's sheet is theirs (per SheetOwnership — the lobby has
// no charToPlayer to ask instead), and whose payload does not try to relabel that piece under
// a different CharacterID: moving is not how a player reassigns whose piece something is.
//
// The ownership read is I/O and runs outside r.mu — which opens a TOCTOU a concurrent
// handlePieceRemoved (master-only) can hit: the piece this check just approved can be gone by
// the time the write would happen. applyAndRelayPieceMoveIfOwned is what closes that window —
// see its own comment (review round 1, Important 1).
func (r *Room) handlePieceMoved(client *Client, payload PieceMovedPayload) {
	if r.refuseIfInMatch(client) {
		return
	}

	r.mu.RLock()
	isMaster := r.masterUUID == client.userUUID
	existing, hadExisting := r.pieces[payload.PieceID]
	r.mu.RUnlock()

	if isMaster {
		r.applyAndRelayPieceMove(payload, client)
	} else {
		if !r.playerOwnsExistingPiece(client.userUUID, payload, existing, hadExisting) {
			client.SendMessage(NewErrorMessage("forbidden", ErrPieceNotOwnedByPlayer.Error()))
			return
		}
		if !r.applyAndRelayPieceMoveIfOwned(payload, client, existing.CharacterID) {
			// The piece playerOwnsExistingPiece just approved is gone now, or its
			// CharacterID changed under us (e.g. the master's handlePieceRemoved ran while
			// the ownership I/O above was in flight, unlocked) — refuse instead of
			// resurrecting/relaying/persisting a piece that no longer exists as approved.
			client.SendMessage(NewErrorMessage("forbidden", ErrPieceNotOwnedByPlayer.Error()))
			return
		}
	}

	r.sendReplacementLobbyMap(client)
	// "lobby": persistBoard itself only writes once a map is attached (r.mapUUID != uuid.Nil);
	// restricting this call to the LOBBY phase specifically is T4's job (spec §4.3, "Quando
	// persiste" lists "movimento e remoção no lobby" as its own line, distinct from the
	// master's in-match piece actions).
	r.persistBoard("lobby")
}

// playerOwnsExistingPiece answers handlePieceMoved's lobby-phase question for a NON-master
// sender: does this piece already exist, does the sheet behind its CURRENT CharacterID belong
// to this player, and does the payload agree on which character it is (a player cannot use a
// move to relabel a piece under a different CharacterID — that would be reassigning ownership,
// not moving).
//
// r.deps.SheetOwnership == nil is NOT "no capability, skip the check" the way most of
// RoomDeps' fields read: nobody has wired a way to verify ownership, so the only safe answer
// is "no" — this is the one field in RoomDeps whose absence fails closed, not open.
//
// Must NOT be called with r.mu held: the ownership read is I/O.
func (r *Room) playerOwnsExistingPiece(
	playerUUID uuid.UUID, payload PieceMovedPayload, existing PieceMovedPayload, hadExisting bool,
) bool {
	if !hadExisting || r.deps.SheetOwnership == nil {
		return false
	}
	if payload.CharacterID != existing.CharacterID {
		return false
	}
	charUUID, err := uuid.Parse(existing.CharacterID)
	if err != nil {
		return false
	}
	rel, err := r.deps.SheetOwnership.GetCharacterSheetRelationshipUUIDs(context.Background(), charUUID)
	if err != nil {
		return false
	}
	return rel.PlayerUUID != nil && *rel.PlayerUUID == playerUUID
}

// applyOpenedMove walks the opened action's Move onto the board.
//
// The position cannot wait for the close the way damage does: damage may still be edited
// while the turn is open, but the reactions that follow depend on where the piece IS.
//
// A imitação grava a mesma origem para projeção e histórico, sem mover a peça.
//
// The caller must NOT hold r.mu — applyMove takes it.
func (r *Room) applyOpenedMove(a action.Action, turn uuid.UUID) *[3]int {
	if a.Move == nil {
		return nil
	}
	if a.Feint != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		a.Move.From, _ = r.pieceSlotOf(a.GetActorID().String())
		return a.Move.From
	}
	return r.applyMove(a, a.Move, true, turn)
}

// applyClosedEscapes puts on the board what the close decided about every escape of the turn
// — the one moment an escape's piece moves, since none moves when it opens (any of them can
// fail; see the open_reaction arm). The rule (front-combat-phases.md §6A.5, B13):
//
//   - it ESCAPED (movement and dodge both beat the attacker's hit) → its own destination;
//   - it failed and the master chose where the piece ended up (edit_action's escapeLanding) →
//     there;
//   - it failed with no choice → the piece stays where it stood.
//
// "Escaped" is read off cr.Escape, the verdict the resolver already reached — never
// recomputed here, so the board and the resolution the table reads can never disagree about
// it. cr.Escape is nil for every reaction that does not displace, which is also what keeps a
// Move that reached a non-escape by some other path from walking anyone.
//
// A reaction whose actor produced no CharacterResult at all — the engine could not classify
// the target, or their sheet never reached the resolver — displaces nothing. That is the safe
// side of the two: a piece that stays put is a visible non-event the master can narrate
// around, while moving it on a test that was never computed would be a rule applied out of
// nothing.
//
// It reads the closed turn without r.mu. That turn is finished — ApplyMasterAction,
// SetEscapeLanding and OpenReaction all refuse a turn with a finishedAt — so its reactions are
// frozen; it is the same window persistClosedTurn already reads GetAction() in. The caller
// must NOT hold r.mu: applyMove takes it.
func (r *Room) applyClosedEscapes(closed *turnentity.Turn, res *domainservice.TurnResolution) {
	if closed == nil || res == nil {
		return
	}
	reactions := closed.GetReactions()
	byID := make(map[uuid.UUID]*action.Action, len(reactions))
	for i := range reactions {
		byID[reactions[i].GetID()] = &reactions[i]
	}
	for cr := range res.AllCharacterResults() {
		reaction, ok := byID[cr.ReactionID]
		if !ok {
			// The zero ReactionID of a target that answered with the passive defaults lands
			// here too: no reaction, nothing to displace.
			continue
		}
		if mv := closedEscapeMove(reaction, cr); mv != nil {
			r.applyMove(*reaction, mv, false, closed.GetID())
			r.sendPendingMoves()
		}
	}
}

// closedEscapeMove is the Move the close walks an escape's piece by — nil when it stays put.
// Shared by applyClosedEscapes (which applies it) and escapeLandingViewsLocked (which records
// who saw where it put the piece), so the destination recorded is exactly the one applied.
// Pure.
func closedEscapeMove(reaction *action.Action, cr domainservice.CharacterResult) *action.Move {
	switch {
	case cr.Escape != nil && cr.Escape.Escaped:
		return reaction.Move
	case cr.Escape != nil && cr.Escape.Landing != nil:
		// The escape failed and the master decided where the piece ended up, as part of
		// resolving this turn — not a drag (front-combat-phases.md §6A.5, B13). This is the
		// branch the definitive collision design will replace: where a failed escape lands
		// is a rule that does not exist yet.
		var landing action.Move
		if reaction.Move != nil {
			landing = *reaction.Move
		}
		landing.Position = *cr.Escape.Landing
		return &landing
	default:
		// Failed with no choice made: the piece stays where it stood. Same pointer as above
		// for the definitive design.
		return nil
	}
}

// escapeLandingEditOf lifts edit_action's escapeLanding into the use case's shape. nil when
// the payload carries none. ActionID names the escape; the session decides whether it is one.
func escapeLandingEditOf(p EditActionPayload) *appmatch.EscapeLandingEdit {
	if p.EscapeLanding == nil {
		return nil
	}
	return &appmatch.EscapeLandingEdit{ReactionID: p.ActionID, Position: p.EscapeLanding.Position}
}

// applyMove walks ONE Move onto the board, on behalf of the character that owns it.
//
// It is the ONE displacement path, shared by both callers: the action of a turn
// (applyOpenedMove) and an escape REACTION (applyClosedEscapes). Only queued
// moves are relative. An escape keeps the absolute landing chosen at close.
//
// WHEN each caller fires is the rule, and the two halves of it are different questions:
//
//   - An ACTION displaces at the OPENING, whatever the category. Nothing is coming at it, so
//     there is nothing to clear, and the position cannot wait the way damage can: the
//     reactions that follow depend on where the piece stands.
//   - An escape REACTION displaces only at the CLOSE. It has a test to clear — movement and
//     dodge against the attacker's hit — and any escape can fail it, so where its piece ends
//     up is only known once the turn settles. See applyClosedEscapes.
//
// A move that DOES test for any OTHER reason (a leap, a squeeze past, a landing on an occupied
// slot) still has no case that can reach this code — moveSpeedSkill refuses Back, Roll, Slide,
// Jump and FlatJump at the WS boundary — so that branch is still not written here. Inventing
// one to fill the table would be guessing at a rule nobody has decided.
//
// A nil Move is a no-op: most actions and most reactions do not displace at all.
//
// A character with no piece on the board is NOT an error: there is simply nothing to move, so
// no error message goes out for it.
//
// It returns where the piece stood BEFORE the write, as a grid position [a, b, 0] (the same
// shape pieceSlotOf reports) — the origin the relay just judged the move on. nil when nothing
// moved (no Move, no piece). Only announceOpenedTurn reads it: turn_opened's move.from/position
// have to be gated from this same origin (turnActionWireLocked).
//
// The caller must NOT hold r.mu — this takes it, and applyAndRelayPieceMove's relay takes it
// again afterwards.
func (r *Room) applyMove(a action.Action, move *action.Move, relative bool, turn uuid.UUID) *[3]int {
	actor, act := a.GetActorID(), a.GetID()
	if move == nil {
		return nil
	}
	actorID := actor.String()

	// Finding the piece and writing it back happen in ONE write-locked section. Reading it
	// under RLock, releasing, and then storing the edited copy would leave a window in which
	// a concurrent piece_removed or map_state_sync lands: the stale copy would resurrect a
	// piece that was just taken off the board, or overwrite Visible/CharacterID with values
	// that are no longer true. The race detector can never see this — every single access is
	// correctly locked; it is the gap between two of them that is wrong.
	r.mu.Lock()
	// TODO: a character with more than one piece on the board is not a decided situation.
	// Nothing creates it today; whoever makes it possible has to say which piece an action
	// moves. Until then the lowest piece ID wins — an arbitrary choice, but a STABLE one, so
	// the day it happens it reproduces instead of flickering with map iteration order.
	pieceID := r.pieceOfLocked(actorID)
	if pieceID == "" {
		r.mu.Unlock()
		return nil
	}
	old := r.pieces[pieceID]
	oa, ob := slotToAB(old.Slot)
	origin := [3]int{oa, ob, 0}
	if relative {
		r.session.ProjectMove(move, &origin)
		if move.Unplaced || r.movementBlockedLocked(actor, origin, move.Position) {
			// TODO(colisão): decidir rompimento, dano, atraso, parada intermediária,
			// Acrobacia e interrupção. Até lá só o deslocamento fica sem efeito.
			move.Unplaced = true
			move.Position = origin
			r.rebaseMovesLocked()
			r.mu.Unlock()
			return nil
		}
	}
	moved := old
	moved.Slot = slotKeepingKind(old.Slot, move.Position)
	// Z is deliberately NOT touched. It is the piece's virtual height in METRES, while
	// Move.Position[2] is a grid index — nobody has checked that the two are the same number,
	// and the front draws whatever position arrives without recomputing it. Writing pos[2]
	// here would drop an elevated piece to the ground on any horizontal step whose z is 0.
	// Preserving it is always right for a horizontal move; the vertical case belongs to
	// whoever writes the contract.
	_, hidden := r.hiddenEffectOfLocked(actor)
	renew := (a.Stealth || hidden) && (oa != move.Position[0] || ob != move.Position[1])
	var before statusBefore
	if renew {
		before = r.statusBeforeLocked(r.session, &act)
	}
	r.pieces[pieceID] = moved
	r.rebaseMovesLocked()
	var change perceptionChange
	if renew {
		change = r.hideLocked(before, actor, turn, act, false)
	}
	r.mu.Unlock()
	r.announcePerception(change)
	// origin is uuid.Nil: the server moved this one and nobody's browser predicted it, so
	// nobody is skipped and the message goes out as a server message.
	r.relayPieceMove(moved, old, true, uuid.Nil)
	return &origin
}

// pieceOfLocked is the piece a character moves by: its lowest piece ID — see the TODO in
// applyMove for why that choice. "" when the character has no piece on the board.
//
// The caller MUST hold r.mu (for writing, when it goes on to write the piece back: the read and
// the write have to be one critical section — see applyMove).
func (r *Room) pieceOfLocked(characterID string) string {
	pieceID := ""
	for id, p := range r.pieces {
		if p.CharacterID == characterID && (pieceID == "" || id < pieceID) {
			pieceID = id
		}
	}
	return pieceID
}

// pieceSlotOf is the origin B6 reads for a Move: the ACTOR'S OWN piece position on the
// server's board, never the client's declared "from" (spec §4.3 "B5, B6 e B10"). It reuses
// pieceOfLocked for the same "lowest piece ID wins" lookup applyMove already does, so the two
// never disagree about which piece a multi-piece character moves by.
//
// Returns (nil, false) when the character has no piece on the board — there is nothing to
// check and nothing to report. Otherwise [a, b, 0]: (a, b) is (col, row) on a square slot or
// (q, r) axial on a hex one (slotToAB), and z is always 0 — a piece's z is its virtual height
// in metres (see applyMove's own doc), not a grid index, so it has no place in a grid position.
//
// The caller MUST hold r.mu (a read lock is enough: this only reads r.pieces).
// boardGeometryLocked returns the grid and the walls everything spatial is checked against: the
// session's once the match runs, the room's own before. The caller holds r.mu.
func (r *Room) boardGeometryLocked() (mapentity.GridShape, []mapentity.WallSegment) {
	if r.session != nil {
		return r.session.GetGrid(), r.session.GetWalls()
	}
	walls := make([]mapentity.WallSegment, 0, len(r.walls))
	for _, w := range r.walls {
		walls = append(walls, w)
	}
	return r.grid, walls
}

const wallBlockedMessage = "Uma parede bloqueia o movimento."

func (r *Room) pathBlockedLocked(from, to [3]int) bool {
	return r.movementBlockedLocked(uuid.Nil, from, to)
}

// A trajetória de um PJ usa a parede que ele conhece. A geometria real
// continua valendo para NPCs e para o alcance de golpes (sem ator).
func (r *Room) movementBlockedLocked(actor uuid.UUID, from, to [3]int) bool {
	grid, walls := r.boardGeometryLocked()
	if actor != uuid.Nil && r.session != nil {
		owner := r.ownerOfLocked(actor)
		if owner != r.masterUUID {
			for i, w := range walls {
				if w.Open && !r.session.KnowsDoor(owner, w) {
					walls[i].Open = false
				}
			}
		}
	}
	fx, fy := mapservice.SlotCenterToLocal(from[0], from[1], grid)
	tx, ty := mapservice.SlotCenterToLocal(to[0], to[1], grid)
	return mapservice.IsPathBlocked([2]float64{fx, fy}, [2]float64{tx, ty}, walls)
}

// O escape parte da peça, mesmo que o personagem tenha movimentos na fila.
func (r *Room) escapeBlockedLocked(actorID uuid.UUID, to [3]int) bool {
	from, ok := r.pieceSlotOf(actorID.String())
	return ok && r.movementBlockedLocked(actorID, *from, to)
}

func (r *Room) escapeLandingBlockedLocked(p EditActionPayload) bool {
	if p.EscapeLanding == nil || p.EscapeLanding.Position == nil {
		return false
	}
	round := r.session.GetActiveRound()
	if round == nil || !round.HasOpenTurn() {
		return false
	}
	reaction := round.CurrentTurn().ReactionRef(p.ActionID)
	return reaction != nil && reaction.ReactionKind.Displaces() &&
		r.escapeBlockedLocked(reaction.GetActorID(), *p.EscapeLanding.Position)
}

// enqueueRefusalLocked faz as checagens de tabuleiro de uma action declarada — a parede no
// caminho do movimento e o alcance da mão na parede — e devolve o código e a mensagem da recusa,
// ou "" quando passa. O caller segura r.mu para escrita, na mesma seção crítica do enqueue.
//
// Movement blocking: validate path against walls with move=true and !open.
//
// B6: the origin is never the client's — the server owns the board, so `from` is the ACTOR'S OWN
// PIECE POSITION, read off r.pieceSlotOf, not payload.Move.From (already discarded by
// buildAction). nil (no piece on the board) means there is nothing to check: the sentinel-based
// skip this used to do for [0,0,0] — which made a piece genuinely standing at (0,0) unblockable —
// is gone along with the sentinel itself.
//
// Movimento empilhado (D3, spec 2026-11-06): com um movimento do personagem ainda na fila, a
// origem da checagem é o destino do último deles (session.MoveChainTail) — de onde este movimento
// vai partir —, não a peça. Sem peça no tabuleiro continua sem checagem, empilhado ou não.
//
// B5/B10: the wall check reads cell CENTERS with the session's own grid, not `col × cellSize`
// (that lands on a cell's top-left corner). The centers are LOCAL (SlotCenterToLocal), because
// that is the space wall P1/P2 live in: comparing transformed centers against local walls put the
// path somewhere else on any rotated or squashed grid.
func (r *Room) enqueueRefusalLocked(session *matchsession.MatchSession, a *action.Action) (code, msg string) {
	if r.boardLoadFailed && !r.hasBoardLocked() {
		// Sem a geometria, a emboscada perderia a comparação de cada alvo.
		o, measured := session.CurrentStealth(a.GetActorID())
		ambush := measured && o.Stealth != nil && a.Attack != nil && a.Feint == nil && matchsession.IsMeleeWeapon(a.Attack.Weapon)
		if a.Stealth || a.Search != "" || ambush {
			return "board_unavailable", boardUnavailableMessage
		}
	}
	if a.HasRealMove() {
		from, hasPiece := r.pieceSlotOf(a.GetActorID().String())
		a.Move.From = from
		if hasPiece {
			origin := *from
			if tail := session.MoveChainTail(a.GetActorID()); tail != nil {
				origin = tail.Move.Position
			}
			if r.movementBlockedLocked(a.GetActorID(), origin, a.Move.Position) {
				return "move_blocked", wallBlockedMessage
			}
		}
	}
	if a.Interact != nil {
		if refusal := r.interactOutOfReachLocked(a); refusal != "" {
			return "out_of_reach", refusal
		}
	}
	return "", ""
}

// interactOutOfReachLocked checks that a character interacting with walls (open, close, lockpick…)
// TOUCHES each of them — stands on one of the wall's contact cells (WallContactSlots) — where
// the action leaves them: the action's own move destination, or where the piece stands now.
// An attack needs nothing of the sort: a ranged attack is a ranged attack. Something that would
// let a character act on a wall from afar (an ability) goes through the master's hand.
//
// Returns the refusal, or "" when every wall target is within reach. Character targets are
// not this check's business. The caller holds r.mu.
func (r *Room) interactOutOfReachLocked(a *action.Action) string {
	grid, walls := r.boardGeometryLocked()
	byID := make(map[string]mapentity.WallSegment, len(walls))
	for _, w := range walls {
		byID[w.ID] = w
	}
	var at *[3]int
	if a.Move != nil {
		to := a.Move.Position
		at = &to
	} else if pos, ok := r.pieceSlotOf(a.GetActorID().String()); ok {
		at = pos
	}
	for _, id := range a.TargetID {
		w, isWall := byID[id.String()]
		if !isWall {
			continue
		}
		if at == nil {
			return "the actor has no piece on the board to reach the wall from"
		}
		if !mapservice.IsWallInReach(at[0], at[1], w, grid) {
			return fmt.Sprintf("wall %s is out of reach: the actor must stand next to it", w.ID)
		}
	}
	return ""
}

func (r *Room) pieceSlotOf(characterID string) (pos *[3]int, ok bool) {
	pieceID := r.pieceOfLocked(characterID)
	if pieceID == "" {
		return nil, false
	}
	a, b := slotToAB(r.pieces[pieceID].Slot)
	out := [3]int{a, b, 0}
	return &out, true
}

// slotKeepingKind puts a piece at grid position pos in the slot SHAPE it already had. The
// board can be hexagonal, and forcing "square" here would put a hex piece at the LOCAL position
// of a square cell. An empty Kind is left empty on purpose: slotPayloadToLocal already reads
// anything that is not "hex" as square, and rewriting it would change what the client seeded.
func slotKeepingKind(old SlotPayload, pos [3]int) SlotPayload {
	if old.Kind == "hex" {
		qAxis, rAxis := pos[0], pos[1]
		return SlotPayload{Kind: "hex", Q: &qAxis, R: &rAxis}
	}
	col, row := pos[0], pos[1]
	return SlotPayload{Kind: old.Kind, Col: &col, Row: &row}
}

// handlePieceRemoved removes a piece and relays the removal per-player — lobby-only, and
// master-only, the same rule handlePieceMoved's own doc comment explains (spec §4.3, "Quem
// move o quê", B14): a session forbids it outright for master AND player alike (the master
// removes through enqueue_master_action's remove, Task 5), and even in the lobby a player
// never removes any piece — only the master does. See refuseIfInMatch for the mid-match half.
// A hidden piece (visible=false) is treated as master-only.
func (r *Room) handlePieceRemoved(client *Client, payload PieceRemovedPayload) {
	if r.refuseIfInMatch(client) {
		return
	}

	r.mu.RLock()
	isMaster := r.masterUUID == client.userUUID
	beforeRemove := r.beforeLobbyRemove
	r.mu.RUnlock()

	if !isMaster {
		client.SendMessage(NewErrorMessage("forbidden", ErrPlayersCannotRemovePieces.Error()))
		return
	}

	if beforeRemove != nil {
		beforeRemove()
	}
	r.mu.Lock()
	old, hadOld := r.pieces[payload.PieceID]
	if hadOld {
		delete(r.pieces, payload.PieceID)
		r.noteLobbyEditLocked(client)
	}
	r.mu.Unlock()
	if !hadOld {
		// Nothing was there: the relay still goes out under the id the client named, as it
		// always has — there is just no last position to gate it on.
		old = PieceMovedPayload{PieceID: payload.PieceID}
	}

	r.relayPieceRemoved(old, hadOld, client.userUUID)
	if hadOld {
		r.sendReplacementLobbyMap(client)
	}
	// "lobby" — see handlePieceMoved's own comment; the same rule applies here.
	r.persistBoard("lobby")
}

// relayPieceRemoved is everything handlePieceRemoved does once the piece is already gone from
// r.pieces: the fog-gated per-player dispatch — only whoever could see the piece at its last
// position is told; a hidden piece reaches the master alone — split out so the master's
// mid-match "remove" (applyMasterPieceAction) can share it.
//
// old is the piece as it stood before the delete (hadOld false: only its PieceID is known).
// origin is the sender, skipped by the dispatch because their screen already removed it;
// uuid.Nil for a server-applied removal, which then goes out as a server message to everyone
// entitled, the master included.
//
// With a live session, the removed piece's OWNER then has their line of sight recomputed and
// resent: the piece was one of the points they see from, and a stale cache would keep showing
// them the board through a piece that is gone. AFTER the dispatch, unlike relayPieceMove: here
// the owner is supposed to be told the piece left, and the old polygon is the one that saw it.
// The master owns nothing, for the reason relayPieceMove gives.
//
// It returns what each player of the session saw (spec §4.8), from the same gate as the
// dispatch (pieceRemovedView). nil in the lobby.
//
// The caller must NOT hold r.mu.
func (r *Room) relayPieceRemoved(old PieceMovedPayload, hadOld bool, origin uuid.UUID) map[uuid.UUID]masteraction.View {
	grid := r.gridShape()
	var oldPt domainservice.Point2D
	if hadOld {
		oldPt.X, oldPt.Y = slotPayloadToLocal(old.Slot, grid)
	}

	payload := PieceRemovedPayload{PieceID: old.PieceID}
	removed := NewServerMessage(MsgTypePieceRemoved, payload)
	if origin != uuid.Nil {
		removed = NewClientMessage(MsgTypePieceRemoved, origin, payload)
	}

	r.mu.RLock()
	live := r.session != nil
	var owner uuid.UUID
	if live && hadOld {
		owner = r.session.GetCharToPlayer()[old.CharacterID]
	}
	r.mu.RUnlock()
	if owner == r.masterUUID {
		owner = uuid.Nil
	}

	// Escondida para pid (visible:false, ou o personagem Escondido fora da lista dele): nada.
	// Quem chama gate segura r.mu (leitura).
	gate := func(pid uuid.UUID, polys []domainservice.VisibilityPolygon) (masteraction.View, bool) {
		return pieceRemovedView(polys, oldPt, hadOld, hadOld && r.pieceHiddenForLocked(pid, old))
	}
	views := r.sessionViewsPer(gate)

	r.dispatchMapChange(func(pid uuid.UUID, isMaster bool) *Message {
		if origin != uuid.Nil && pid == origin {
			return nil
		}
		if isMaster {
			m := removed
			return &m
		}
		if !live {
			// Lobby phase: no fog, share the removal with everyone.
			m := removed
			return &m
		}
		_, ok := r.gateForLocking(pid, gate)
		if !ok {
			return nil
		}
		m := removed
		return &m
	})
	// A peça saiu: quem a via deixa de ver o personagem — barras e status reacertados por
	// último, como no relayPieceMove.
	defer r.syncSight()
	// Toda saída abaixo atualiza a peça que o mestre observa, DEPOIS do piece_removed acima;
	// quando a peça removida É a observada, buildPieceView limpa a observação em vez disso.
	defer r.pushMasterPieceView()

	if !live || owner == uuid.Nil {
		return views
	}
	r.mu.Lock()
	_, err := r.session.RecomputeVisibility(owner)
	r.mu.Unlock()
	if err != nil {
		log.Printf("piece removal recompute visibility for %s: %v", owner, err)
		return views
	}
	r.sendOwnerMap(owner)
	return views
}

// gateForLocking roda a porta de um relay para um destinatário, sob r.mu (leitura): a porta lê
// o cache de visão e os efeitos do personagem (pieceHiddenForLocked). Sem sessão, nada.
//
// O chamador NÃO segura r.mu.
func (r *Room) gateForLocking(
	pid uuid.UUID, gate func(uuid.UUID, []domainservice.VisibilityPolygon) (masteraction.View, bool),
) (masteraction.View, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.session == nil {
		return "", false
	}
	return gate(pid, r.session.GetVisibility(pid))
}

func (r *Room) sendRoomState(client *Client) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	players := make([]PlayerInfo, 0, len(r.clients))
	for _, c := range r.clients {
		players = append(players, PlayerInfo{
			UUID:     c.userUUID,
			Nickname: c.nickname,
			IsMaster: r.masterUUID == c.userUUID,
			IsOnline: true,
		})
	}

	msg := NewServerMessage(MsgTypeRoomState, RoomStatePayload{
		MatchUUID: r.matchUUID,
		State:     string(r.state),
		Players:   players,
	})
	client.SendMessage(msg)
}

func (r *Room) broadcastPlayerJoined(client *Client) {
	msgType := MsgTypePlayerJoined
	if r.IsMaster(client.userUUID) {
		msgType = MsgTypeMasterJoined
	}
	msg := NewServerMessage(msgType, PlayerPayload{
		UUID:     client.userUUID,
		Nickname: client.nickname,
	})
	data, _ := json.Marshal(msg)

	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, c := range r.clients {
		if c.userUUID != client.userUUID {
			select {
			case c.send <- data:
			default:
			}
		}
	}
}

func (r *Room) broadcastPlayerLeft(client *Client) {
	msgType := MsgTypePlayerLeft
	if r.IsMaster(client.userUUID) {
		msgType = MsgTypeMasterLeft
	}
	msg := NewServerMessage(msgType, PlayerPayload{
		UUID:     client.userUUID,
		Nickname: client.nickname,
	})
	data, _ := json.Marshal(msg)

	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, c := range r.clients {
		select {
		case c.send <- data:
		default:
		}
	}
}

// A sessão já aplicou o golpe antes de calcular a próxima abertura. A sala
// espelha esse dano sob a mesma trava do Execute, antes de liberar os leitores.
func (r *Room) mirrorClosedWallDamageLocked(res *domainservice.TurnResolution) {
	if res == nil {
		return
	}
	for _, wr := range res.WallResults {
		if wr.Kind == domainservice.WallResultKindAttack && wr.Failure == "" {
			r.mirrorWallLocked(wr.UpdatedWall)
		}
	}
}

func (r *Room) mirrorWallLocked(w mapentity.WallSegment) {
	if r.afterSessionWallUpdate != nil {
		r.afterSessionWallUpdate()
	}
	r.walls[w.ID] = w
}

// O golpe chega aplicado. O aviso de dano depende da visão da parede e
// não carrega o tipo dela, inclusive para uma porta ainda desconhecida.
func (r *Room) broadcastWallDamage(res *domainservice.TurnResolution) {
	if res == nil || len(res.WallResults) == 0 {
		return
	}
	sight := r.beginWallSight()
	defer sight.finish()
	changed := false
	for _, wr := range res.WallResults {
		if wr.Kind == domainservice.WallResultKindAttack && wr.Failure == "" {
			sight.broadcastWallHpChanged(wr.UpdatedWall)
			changed = true
		}
	}
	if changed {
		sight.update()
	}
}

// Depois de gravar o turno anterior e mover a peça, cada interação lê o
// tabuleiro deixado pela anterior. Uma tentativa sem efeito não gera aviso.
func (r *Room) applyOpeningInteractions(session *matchsession.MatchSession, a *action.Action, res *domainservice.TurnResolution) {
	sight := r.beginWallSight()
	defer sight.finish()
	index := 0
	for i, wr := range res.WallResults {
		if wr.Kind != domainservice.WallResultKindInteract {
			continue
		}
		r.mu.Lock()
		wr = session.ApplyOpeningInteraction(a, index)
		res.WallResults[i] = wr
		w := wr.UpdatedWall
		if wr.Failure == "" {
			r.mirrorWallLocked(w)
		}
		r.mu.Unlock()
		if wr.Failure == "" {
			sight.broadcastWallStateChangedGated(w.ID, w.Open, w.Locked)
			sight.update()
		}
		r.mu.Lock()
		session.RecordInteractionReaders(index)
		r.mu.Unlock()
		index++
	}
}
