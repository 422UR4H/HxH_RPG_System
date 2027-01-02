package match

import (
	"context"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	fogentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// TurnCloseData is everything PersistTurnClose needs to write one closed turn atomically.
// It replaced a five-argument parameter list that had already grown once (Resolution, here)
// and is about to grow again (Task 9's Overrides) — a struct absorbs that growth without
// reshuffling every call site again.
type TurnCloseData struct {
	// Clock é o relógio da história como este fechamento o deixou, gravado na mesma
	// transação. nil: não grava o relógio.
	Clock     *clock.Snapshot
	Scene     *sceneentity.Scene
	Round     *roundentity.Round
	Turn      *turnentity.Turn
	Action    *action.Action
	MatchUUID uuid.UUID
	// Resolution is the SETTLED collision — margin, damage, ladder rung, chain state — the
	// one whose damage was actually applied. nil is allowed and writes SQL NULL: a turn that
	// resolved nothing (e.g. no character or wall target) still closes, and NULL says "no
	// collision" rather than a zero-value record's "a collision that produced zero".
	Resolution *service.TurnResolution
	// Overrides is what the master's edits DISPLACED while the turn was open — never the
	// edit itself, which the Action/Resolution above already carry. Drained from the session
	// (TakeOverridesFor), not peeked: a closed turn cannot be edited again, so nothing is
	// left behind to leak into a later turn's close.
	Overrides []match.OverriddenValue
	// MasterActions is what the master did INSIDE this turn while it was open (piece and wall
	// actions, turn notes), each already built the instant it was applied — views, TurnUUID,
	// HappenedAt — but written only now, in this same transaction: everything that happens
	// inside an open turn becomes durable together with that turn's close, or not at all
	// (owner decision, 2026-10-01). Drained from the room, like Overrides from the session.
	MasterActions []masteraction.Record
	// CancelledActions are the actions cancelled while this turn was open (spec 2026-10-10
	// §8.1 P7), each built the instant it was cancelled — TurnUUID, CancelledAt — and written
	// only now, in this same transaction, by the same rule as MasterActions. Drained from the
	// room with them.
	CancelledActions []cancelledaction.Record
	// StatusEffects é o que o mestre mudou nos efeitos de status com o turno aberto, precedido
	// do que uma gravação anterior não gravou; em ordem, nesta transação (spec §10): dura com o
	// turno ou não dura. Esvaziado da sala junto com MasterActions.
	StatusEffects []statuseffect.Write
	// SkillTests são os lotes de testes que mudaram com o turno aberto (retratos, D4), gravados
	// nesta transação depois dos efeitos de status: duram com o turno ou não duram. A cura de uma
	// gravação que falhou traz só o retrato mais novo de cada lote. Esvaziado da sala junto com
	// StatusEffects.
	SkillTests []skilltest.Batch
	// Observations são as tentativas, buscas e emboscadas que o fechamento torna duráveis.
	Observations []skilltest.Observation
	// Chains são as correntes de testes das ações e reações do turno (com os testes de finta),
	// gravadas nesta transação DEPOIS das linhas de actions (o teste referencia a ação). Só o
	// que aconteceu com o turno: a fila nunca é gravada.
	Chains []skilltest.Chain
	// Board is the match's board as this close left it — the turn's move, its escapes and the
	// master's changes inside it — and Memories every player's fog memory with it, written in
	// this same transaction: the board on disk and the turns on disk never disagree. Board nil
	// means the match has no map attached (nothing to write a match_boards row for).
	Board    *matchboard.Board
	Memories []fogentity.PlayerMemory
	// MoveViews is what each player of the session saw of the action's move when the turn
	// opened — turn_opened's own move gate, run for every session player, connected or not
	// (owner decision, 2026-10-01): full, left, or no entry for "saw nothing". The master and
	// the actor's owner are not in it. Recorded the instant the move was shown and held with
	// the turn (turnWrites) like MasterActions; written to action_move_viewers. nil when the
	// action has no move.
	MoveViews map[uuid.UUID]masteraction.View
	// LandingViews is, per escaping character (the CharacterResult's TargetID), who saw where
	// that escape's piece ended — a failed escape's landing, or an escaped one's own
	// destination — by the settled resolution_updated's landing gate, run at this close for
	// every session player. Gravado em turn_landing_viewers. nil when no escape of
	// the turn moved its piece.
	LandingViews map[uuid.UUID]map[uuid.UUID]masteraction.View
	// ReactionMoveViews is, per opened reaction that moves (an escape), what each session player
	// saw of its destination when the master opened it (reaction_opened's own gate, Phase 7) —
	// held with the turn (turnWrites) and written to that reaction's action_move_viewers. A
	// reaction never opened has no entry: it was never shown. Same keys and rules as MoveViews.
	ReactionMoveViews map[uuid.UUID]map[uuid.UUID]masteraction.View
	// ActionHiddenFrom é, para o ator e cada alvo da action que estava Escondido na abertura do
	// turno, o efeito e quem o percebia então (action_concealments da action). nil = nenhum.
	ActionHiddenFrom HiddenFrom
	// ReactionHiddenFrom é, por reação (pelo id), o registro do reator Escondido na
	// abertura dela — ou no fechamento, se nunca foi aberta. Só as reações com reator Escondido;
	// as demais não têm entrada.
	ReactionHiddenFrom map[uuid.UUID]HiddenFrom
	// StatusBars is every sheet this close damaged, with its bars as the session holds them
	// after the close (copies taken under r.mu), written to character_sheets in this same
	// transaction: one master command, one transaction (owner decision, 2026-10-02). A turn that
	// is not written leaves the rows as the last close did — the HP lives on in memory and the
	// next close that touches the sheet writes it whole. Empty when the close damaged nobody.
	StatusBars []SheetStatusBars
	// NextRound is the round born when this same close also ended Round — an open_next_action
	// that closes the last turn and finds nothing that can still pay its price. Round then
	// carries its finished_at, and both are written in this same transaction: the round's end,
	// the successor's birth and the turn are one master command, one transaction (owner
	// decision, 2026-10-02) — and the scene never holds two open rounds, nor none. nil when the
	// round goes on.
	NextRound *roundentity.Round
	// UnwrittenRoundEnds are rounds that ended in an EARLIER command whose write failed — still
	// open rows on disk, or not rows at all. They are written closed in this same transaction,
	// before anything here can give birth to the round the session is in now: written alone, that
	// round would be a second open round next to a stale one. Empty in the normal case.
	UnwrittenRoundEnds []RoundEnd
	// Automatic são as cobranças dos status e os testes automáticos que este comando causou (o
	// atordoamento do golpe, a cobrança do round disputado que o mesmo comando fechou), mais os de
	// uma gravação anterior que falhou: nesta transação, depois das linhas de actions (o teste do
	// golpe referencia a ação) e com o livro antes dos testes que moram nele.
	Automatic AutomaticWrites
}

// AutomaticWrites é o que as cobranças dos status (E5) e os testes automáticos (E9) gravam, na
// transação do comando que os causou (um comando do mestre, uma transação). Charges são as linhas
// novas do livro (pgstatustick.WriteTx; idempotente), Refunded as devolvidas em RefundedAt, Tests
// os testes automáticos já com os leitores (pgskilltest.WriteAutomaticTx; o contêiner — a linha do
// livro, a ação do golpe ou o lote — precisa estar gravado antes, na mesma transação). Os testes
// do atordoamento da falha de um teste não passam por aqui: vão com o lote (Consequence.Stun).
//
// CancelledActions são as ações da fila que a morte de uma cobrança tirou fora de turno (M-2): a
// mesma transação da cobrança. MatchID é a partida dos testes (WriteAutomaticTx).
//
// Toda gravação que leva os efeitos pendentes da sala leva também estas, inteiras, na mesma
// transação (PersistTurnClose, PersistRoundClose, o flush de fora de turno, o end_match): a
// cobrança nunca é gravada pela metade. Tudo é idempotente (upsert ou DO NOTHING por uuid).
type AutomaticWrites struct {
	MatchID          uuid.UUID
	Charges          []statustick.Charge
	Refunded         []uuid.UUID
	RefundedAt       time.Time
	Tests            []skilltest.Check
	CancelledActions []cancelledaction.Record
}

// Empty diz se não há nada a gravar.
func (w AutomaticWrites) Empty() bool {
	return len(w.Charges) == 0 && len(w.Refunded) == 0 && len(w.Tests) == 0 && len(w.CancelledActions) == 0
}

// RoundCloseWrites é o que o PersistRoundClose grava além dos rounds: a cobrança do round disputado
// que fechou sem turno no mesmo comando (as fichas, os efeitos e seus eventos, o livro e os
// testes), mais o que uma gravação anterior deixou pendente. Zero = só os rounds e o relógio.
type RoundCloseWrites struct {
	StatusEffects []statuseffect.Write
	StatusBars    []SheetStatusBars
	Automatic     AutomaticWrites
}

// RoundEnd is a round that ended, with the scene it ended in — both snapshots, the round carrying
// its finished_at. Written with the same idempotent upsert as EnsureSceneAndRound, so a round that
// was never a row lands closed and a finish already on the row never moves.
type RoundEnd struct {
	Scene *sceneentity.Scene
	Round *roundentity.Round
}

// SheetStatusBars is one sheet's three bars as a turn's close left them — detached copies
// (status.ReconstructBar), never the live bars of the session's sheet.
type SheetStatusBars struct {
	CharacterID           uuid.UUID
	Health, Stamina, Aura status.IStatusBarReader
}

type IRepository interface {
	CreateMatch(ctx context.Context, match *match.Match) error
	UpdateMatch(ctx context.Context, match *match.Match) error
	DeleteMatch(ctx context.Context, matchUUID uuid.UUID) error
	GetMatch(ctx context.Context, uuid uuid.UUID) (*match.Match, error)
	GetMatchCampaignUUID(ctx context.Context, matchUUID uuid.UUID) (uuid.UUID, error)
	StartMatch(ctx context.Context, matchUUID uuid.UUID, gameStartAt time.Time) error
	ListParticipantsByMatchUUID(ctx context.Context, matchUUID uuid.UUID) ([]*match.Participant, error)
	ListMatchesByMasterUUID(ctx context.Context, masterUUID uuid.UUID) ([]*match.Summary, error)
	ListPublicUpcomingMatches(ctx context.Context, after time.Time, masterUUID uuid.UUID) ([]*match.Summary, error)
}

// IRoundRepository handles persistence of scene/round/turn/action lifecycle.
type IRoundRepository interface {
	PersistTurnClose(ctx context.Context, d TurnCloseData) error
	// EnsureSceneAndRound writes the scene and round as rows if they are not rows yet —
	// idempotent, the same two inserts PersistTurnClose runs in its own transaction. Whatever
	// references the ACTIVE scene/round before the first turn of that round closes (a master
	// action recorded the instant it happens, spec §4.8) calls this first.
	EnsureSceneAndRound(ctx context.Context, matchUUID uuid.UUID, sc *sceneentity.Scene, rd *roundentity.Round) error
	FindActiveSession(ctx context.Context, matchUUID uuid.UUID) (*matchsession.ActiveSessionData, error)
	// CloseSceneAndRound fecha o par que o change_scene encerrou (end, os dois já fechados, com
	// o resumo final e o fim na história da cena) e grava o relógio (clk != nil), numa transação.
	// Mesmo upsert idempotente de EnsureSceneAndRound: um par que nunca virou linha entra fechado.
	// w é a cobrança dos status do trecho da troca de cena (e o que uma gravação anterior deixou
	// pendente), na mesma transação — depois do par, que a linha do livro referencia.
	CloseSceneAndRound(ctx context.Context, matchUUID uuid.UUID, end RoundEnd, clk *clock.Snapshot, w RoundCloseWrites) error
	// PersistRoundClose writes round ends and the round the session is in now in one transaction:
	// every end in ends closed (each carries its finished_at and its own scene), then sc/next. It is
	// what a round that ends with no turn closing in the same command writes (open_next_action with
	// nothing open and no action that can still pay its price: ends = that round, next = its
	// successor), and what any write of a round goes through while an earlier round end is still
	// unwritten (ends = those, next = the round being written) — so no round is ever born open next
	// to a predecessor still open on disk. All rows go through the same idempotent upsert as
	// EnsureSceneAndRound. When a turn closes in the same command, PersistTurnClose writes them
	// instead (TurnCloseData.NextRound, UnwrittenRoundEnds).
	// w é a cobrança do round disputado que fechou (RoundCloseWrites), na mesma transação.
	PersistRoundClose(ctx context.Context, matchUUID uuid.UUID, ends []RoundEnd, sc *sceneentity.Scene, next *roundentity.Round, clk *clock.Snapshot, w RoundCloseWrites) error
	IHistoryTreeReader
}

// IHistoryTreeReader permite ler a árvore no mesmo instantâneo dos demais
// registros, sem exigir do leitor os métodos de escrita de IRoundRepository.
type IHistoryTreeReader interface {
	// FindMatchHistory returns the match's scenes, rounds and closed turns as the TREE the
	// domain already is — Scene -> Round -> Turn -> Action — not a flat list. See
	// HistoryScene's own doc for why flattening here would be the wrong call. A scene or round
	// with no turn is in it (B15); Events and MasterActions are NOT filled here — the use case
	// stitches them in from their own tables.
	FindMatchHistory(ctx context.Context, matchUUID uuid.UUID) ([]HistoryScene, error)
}

// HistoryScene is one logical block a match is organised into, with the rounds it contains.
//
// The tree shape (Scene -> Round -> Turn -> Action) is not decoration: the front renders
// action cards INSIDE the scope of each scene, so a flat list of turns would push the
// regrouping onto every consumer of this read path instead of doing it once, here.
type HistoryScene struct {
	UUID       uuid.UUID
	Category   string
	BriefDesc  string
	CreatedAt  time.Time
	FinishedAt *time.Time
	// BriefFinalDescription é o resumo final da cena (change_scene); nil sem resumo.
	BriefFinalDescription *string
	// StoryStartedAt/StoryFinishedAt: início e fim da cena na história (ingênuos); nil sem.
	StoryStartedAt  *time.Time
	StoryFinishedAt *time.Time
	Rounds          []HistoryRound
}

// HistoryRound is one round of a scene's history, with the turns closed inside it and what
// happened inside it that is not a turn.
type HistoryRound struct {
	UUID       uuid.UUID
	Mode       string
	CreatedAt  time.Time
	FinishedAt *time.Time
	// Counted: o round foi disputado (valeu 1 s no relógio). Drained: fechou com a fila vazia.
	Counted bool
	Drained bool
	Turns   []HistoryTurn
	// Events is what happened inside this round outside any turn the tree holds — the regime
	// changes, the master actions with no turn (or whose turn was never written) and the
	// cancelled actions, already projected for the reader, in the order they happened (spec
	// §4.5, §4.8; spec 2026-10-10 §8.1 P8). Never nil once the use case has run.
	Events []HistoryEvent
}

// HistoryEventKind discriminates a HistoryEvent.
type HistoryEventKind string

const (
	HistoryEventMapEntered       HistoryEventKind = HistoryEventKind(matchevent.KindMapEntered)
	HistoryEventRoundModeChanged HistoryEventKind = "roundModeChanged"
	HistoryEventMasterAction     HistoryEventKind = "masterAction"
	HistoryEventActionCancelled  HistoryEventKind = "actionCancelled"
	// HistoryEventStatusEffect é uma mudança de efeito de status fora de turno (ou de um turno
	// que não está na árvore).
	HistoryEventStatusEffect HistoryEventKind = "statusEffect"
	// HistoryEventSkillTestBatch é um lote de testes de perícia pedido fora de turno (ou de um
	// turno que não está na árvore).
	HistoryEventSkillTestBatch HistoryEventKind = "skillTestBatch"
	// HistoryEventStatusTick é uma cobrança dos status (uma linha do livro, E5), já cortada
	// para este leitor.
	HistoryEventStatusTick HistoryEventKind = "statusTick"
	// Eventos do relógio da história (spec 2026-11-08 §7), com o payload como foi gravado.
	HistoryEventClockStarted  HistoryEventKind = HistoryEventKind(matchevent.KindClockStarted)
	HistoryEventClockAdjusted HistoryEventKind = HistoryEventKind(matchevent.KindClockAdjusted)
	HistoryEventClockRealTime HistoryEventKind = HistoryEventKind(matchevent.KindClockRealTime)
)

// HistoryEvent is one entry of HistoryRound.Events: exactly one of RoundModeChange, ClockChange,
// MasterAction, CancelledAction and StatusEffect is set, the one Kind names. At is when it happened — what
// Events is ordered by.
type HistoryEvent struct {
	Kind            HistoryEventKind
	At              time.Time
	RoundModeChange *matchevent.Event
	MapEntry        *matchevent.Event
	// ClockChange é o evento de relógio (clockStarted/clockAdjusted/clockRealTime).
	ClockChange     *matchevent.Event
	MasterAction    *masteraction.Record
	CancelledAction *HistoryCancelledAction
	StatusEffect    *HistoryStatusEffect
	// SkillTestBatch é o lote de testes, já cortado para este leitor.
	SkillTestBatch *HistorySkillTestBatch
	// StatusTick é a cobrança dos status, já cortada para este leitor.
	StatusTick *HistoryStatusTick
}

// HistoryStatusTick é uma cobrança dos status (statustick.Charge) como um leitor a recebe: o
// mestre, todos os personagens e testes; o jogador, só os personagens dele e os testes de que é
// leitor (skilltest.SeesInHistory). Uma cobrança sem nada para o jogador não chega a ele.
type HistoryStatusTick struct {
	ID       uuid.UUID
	Cause    statustick.Cause
	From, To time.Time // trecho da história (ingênuo)
	// Characters: só quem perdeu Vida ou morreu ali. Nunca nil depois do caso de uso.
	Characters []HistoryTickCharacter
	// Tests são os testes automáticos da cobrança, como o leitor os lê. Nunca nil.
	Tests []HistoryAutomaticTest
	// RefundedAt: o mestre devolveu a Vida dela ao recuar o relógio (nil = não devolvida). A
	// linha devolvida continua no histórico, marcada (contrato).
	RefundedAt *time.Time
	CreatedAt  time.Time
}

// HistoryTickCharacter é o que uma cobrança fez a um personagem: a Vida perdida (a soma dos
// segundos) e se o Morto entrou por ela.
type HistoryTickCharacter struct {
	CharacterID uuid.UUID
	HPLost      int
	Died        bool
}

// HistoryAutomaticTest é um teste automático (E9) já decidido para este leitor: o mestre o lê
// inteiro (Master); o jogador, o corte do skilltest.ViewFor no modo afterRoll (View). Check vai
// sempre (o fio precisa da causa, do contêiner e da sobra), mas só o corte chega ao jogador.
type HistoryAutomaticTest struct {
	Check  skilltest.Check
	Master bool
	View   skilltest.CheckView
}

// HistoryStun é o atordoamento do golpe de um alvo, remontado do teste automático (cause hit):
// o desfecho contra o dano final. Master: o mestre lê a rolagem inteira; o jogador, a forma
// cortada (o total).
type HistoryStun struct {
	Outcome service.StunOutcome
	Master  bool
}

// HistoryChain é uma corrente como um leitor a recebe: o mestre, ela inteira (Master); o
// jogador, os testes e os passos que skilltest.ProjectChainFor deixou passar (Steps, só do
// jogador; o mestre lê os de Chain).
type HistoryChain struct {
	Chain  skilltest.Chain
	Master bool
	Steps  []skilltest.Step
	Tests  []skilltest.ChainTest
}

// HistorySkillTestBatch é um lote de testes de perícia já decidido para este leitor: o mestre
// recebe o lote inteiro (Master = true, Batch com todos os testes); o jogador, só o cabeçalho do
// lote (Batch sem Checks) e os testes de que é leitor, cada um cortado pelo modo de mostrar
// (skilltest.ViewFor). Um lote sem teste visível não chega ao jogador.
type HistorySkillTestBatch struct {
	Batch  skilltest.Batch
	Master bool
	Views  []skilltest.CheckView
	// AutomaticTests são os testes automáticos do lote (o atordoamento da falha de um teste,
	// cause skillTest), como este leitor os lê. Nunca nil depois do caso de uso.
	AutomaticTests []HistoryAutomaticTest
}

// HistoryStatusEffect é um evento de efeito de status já decidido para este leitor
// (statuseffect.VisibleInHistory): quem não o vê nunca o recebe.
type HistoryStatusEffect struct {
	// UUID é o id do evento.
	UUID   uuid.UUID
	Change statuseffect.Change
	// Effect é o efeito como ficou (removido: como era), com o CharacterID dentro. Audience só
	// fica para o mestre.
	Effect statuseffect.Effect
	// Public é só do mestre: a lista resolvida do instante incluía todo jogador.
	Public *bool
	// Revealed é só do mestre: uma revelação do mestre cobre este evento (o front oferece
	// "revelar" quando não). Sem revelações ainda, sempre false.
	Revealed *bool
	TurnUUID *uuid.UUID
	ActionID *uuid.UUID
	// TickID é a cobrança dos status que causou a mudança; nil fora de uma cobrança.
	TickID     *uuid.UUID
	HappenedAt time.Time
}

// HistoryCancelledAction is an action its declarer took back out of the queue (spec 2026-10-10
// §8.1 P8), already decided for this reader. Only the master and the actor's owner ever hold
// one (D1, 2026-11-20): every other reader gets no entry at all.
type HistoryCancelledAction struct {
	// UUID is the cancelled action's own id.
	UUID uuid.UUID
	// ActorUUID is the character sheet that would have acted.
	ActorUUID uuid.UUID
	// Action is the action as it stood in the queue, cut as Cut says.
	Action *action.Action
	// Cut is how much of Action this reader may see — applied by the REST mapping as an
	// actionwire level, the way MoveSight is applied after From.
	Cut CancelledActionCut
	// ByStatus: um status tirou a ação da fila (o registro tem causa) — para os dois leitores,
	// mesmo quando BlockedBy do dono é vazio. BlockedBy são os tipos que este leitor vê, fixados
	// no instante do cancelamento: todos para o mestre, os que o dono via para o dono.
	ByStatus  bool
	BlockedBy []string
	// Denied: o mestre negou a ação só de teste (tirou o único teste dela); nunca com ByStatus.
	Denied bool
}

// CancelledActionCut is how much of a cancelled action its reader may see. The zero value
// grants nothing: the REST mapping keeps the action off the wire unless the use case set a cut.
type CancelledActionCut string

const (
	// CancelledActionCutDeclaration shows what the owner declared, no numbers — the cut of
	// their own ownQueue. The actor's owner.
	CancelledActionCutDeclaration CancelledActionCut = "declaration"
	// CancelledActionCutFull shows the whole action, dice included. The master.
	CancelledActionCutFull CancelledActionCut = "full"
)

// HiddenFrom é o registro de quem estava Escondido no instante (statuseffect.HiddenFrom):
// personagem → efeito Escondido + quem o percebia (lista de permissão). O mestre e o dono são
// decididos na leitura. Alias para o caso de uso e os gateways falarem do mesmo tipo.
type HiddenFrom = statuseffect.HiddenFrom

// HistoryTurn is one closed turn: the action that drove it, whatever reactions answered it,
// the settled collision that resulted, and the master's own actions applied while it was open
// — not the master's live edits, which are not master actions (they live in
// overridden_action_values and the history shows the edited action).
type HistoryTurn struct {
	// Master indica se a Defesa do retorno inclui a rolagem completa.
	Master     bool
	UUID       uuid.UUID
	CreatedAt  time.Time
	FinishedAt time.Time
	// StoryAt é o horário da história quando o turno abriu; nil num turno de antes do relógio.
	StoryAt    *time.Time
	Action     action.Action
	Reactions  []action.Action
	Resolution *service.TurnResolution // nil for a turn that resolved nothing
	// MasterActions are the master actions recorded with this turn's UUID, already projected
	// for the reader (masteraction.Record.ProjectFor), in the order they happened. Never nil
	// once the use case has run.
	MasterActions []masteraction.Record
	// StatusEffects são os eventos de status gravados com o UUID deste turno, já decididos para
	// o leitor, na ordem em que aconteceram. Nunca nil depois do caso de uso.
	StatusEffects []HistoryStatusEffect
	// SkillTestBatches são os lotes de testes pedidos com este turno aberto, como este leitor os
	// vê, na ordem do pedido. Nunca nil depois do caso de uso.
	SkillTestBatches []HistorySkillTestBatch
	// AutomaticTests são os testes automáticos do golpe deste turno (cause hit), como este leitor
	// os lê. Nunca nil depois do caso de uso.
	AutomaticTests []HistoryAutomaticTest
	// Stuns é o atordoamento por ficha (alvo ou atacante), para quem lê o teste dela. É nil quando
	// nenhum. O registro da resolução não o guarda: vem do teste automático.
	Stuns map[uuid.UUID]HistoryStun
	// Primeiro o golpe, depois a ficha que recebeu dano direto ou retorno.
	CounterStuns map[uuid.UUID]map[uuid.UUID]HistoryStun

	// MoveViews is what each player of the session saw LIVE of the action's move — the
	// verdict turn_opened's move gate reached for them at the opening (action_move_viewers):
	// full (from and position), left (from only), no entry (neither). The master and the
	// actor's owner have no entry: they always see it all. nil on a row written before the
	// column existed — read as "nobody saw it" (fails closed). Read side only: the use case
	// turns it into MoveSight and clears it, so who saw what never reaches the wire.
	MoveViews map[uuid.UUID]masteraction.View
	// LandingViews is, per escaping character (the CharacterResult's TargetID), who saw
	// where that escape's piece ENDED live — a failed escape's landing, or an escape that
	// escaped's own destination (its reaction's move.position) — judged at the close by the
	// same gate as the settled resolution_updated's landing (turn_landing_viewers). Same rules as MoveViews: master and the escaper's owner not stored,
	// absent fails closed, cleared by the use case.
	LandingViews map[uuid.UUID]map[uuid.UUID]masteraction.View
	// ReactionMoveViews is, per reaction (by its id), what each session player saw of its
	// destination when the master opened it (that reaction's action_move_viewers). Same rules as
	// MoveViews: absent fails closed. Read side only: the use case turns it into
	// ShownReactionMoves and clears it.
	ReactionMoveViews map[uuid.UUID]map[uuid.UUID]masteraction.View
	// ActionHiddenFrom e ReactionHiddenFrom são as restrições da ação e de cada
	// reação (pelo id), como TurnCloseData os grava. nil = ninguém. Só leitura: o caso de uso os
	// transforma no que o leitor perde do turno e os limpa.
	ActionHiddenFrom   HiddenFrom
	ReactionHiddenFrom map[uuid.UUID]HiddenFrom
	// ReactionOpenedAt é, por reação aberta (pelo id), o instante em que o mestre a abriu
	// (actions.opened_at); a nunca aberta não tem entrada. CreatedAt é a abertura do turno.
	ReactionOpenedAt map[uuid.UUID]time.Time
	// ConcealedBy são os efeitos Escondido que ainda escondem algo deste turno de alguém — só
	// para o mestre (o front oferece "revelar"); nil para os demais.
	ConcealedBy []uuid.UUID
	// ActionChain e ReactionChains são as correntes de testes da ação e de cada reação (pelo id),
	// já projetadas para este leitor; nil/ausente = nada a mostrar (sem corrente, ou ele não a lê).
	ActionChain    *HistoryChain
	ReactionChains map[uuid.UUID]HistoryChain

	// The three fields below are what this reader may see of WHERE pieces went — set by the
	// use case from the views above, applied by the REST mapping after actionwire.From, exactly
	// as room.go applies the live gate after From (the domain Move cannot say "no position", and
	// a nil Landing would change awaitsMaster). Their zero values hide: a HistoryTurn that never
	// went through the use case reveals nothing.

	// MoveSight is how much of the action's move WHERE this reader may see.
	MoveSight MoveSight
	// ShownLandings names the escaping characters whose escape.landing this reader may see.
	ShownLandings map[uuid.UUID]bool
	// ShownReactionMoves names the reactions (by ID) whose move.position this reader may see.
	ShownReactionMoves map[uuid.UUID]bool
}

// MoveSight is how much of a history action's move one reader saw live. The zero value is the
// category alone — fail closed: only the use case grants more.
type MoveSight string

const (
	// MoveSightNone keeps neither from nor position: the category alone (that the actor moved
	// is public). The zero value.
	MoveSightNone MoveSight = ""
	// MoveSightOrigin keeps move.from only — the reader saw the piece leave, not arrive.
	MoveSightOrigin MoveSight = "origin"
	// MoveSightWhole keeps move.from and move.position — the master, the actor's owner, a
	// reader who saw the destination, an action with no move.
	MoveSightWhole MoveSight = "whole"
)

// ClockEvent é o evento que acompanha um checkpoint do relógio (mudança de ritmo, pausa...).
// MergeInto != uuid.Nil: em vez de inserir Event, atualiza o payload dessa linha de
// match_events (só se ela for da mesma partida) — a regra de fusão do spec §6.
type ClockEvent struct {
	Event     matchevent.Event
	MergeInto uuid.UUID
}

// IClockRepository persiste o relógio da história (match_clocks, uma linha por partida).
type IClockRepository interface {
	// Load devolve o checkpoint, ou (nil, nil) quando a partida ainda não tem relógio.
	Load(ctx context.Context, matchUUID uuid.UUID) (*clock.Snapshot, error)
	// Save grava o checkpoint e, se ev != nil, o evento — na mesma transação. w é a cobrança dos
	// status que o comando de relógio causou (salto, devolução do recuo, tempo real) e o que uma
	// gravação anterior deixou pendente (efeitos e eventos, fichas, livro, testes, canceladas),
	// também nela: um comando do mestre, uma transação. Zero = só o relógio e o evento.
	Save(ctx context.Context, matchUUID uuid.UUID, snap clock.Snapshot, ev *ClockEvent, w RoundCloseWrites) error
}

// IStatusTickRepository lê o livro de cobranças dos status (status_ticks, E5). A escrita
// (pgstatustick.WriteTx) roda dentro da transação de quem grava: o fechamento de turno, de round,
// o Save do relógio e a troca de cena.
type IStatusTickRepository interface {
	// ListAfter devolve as cobranças não devolvidas com story_to depois de `after`.
	ListAfter(ctx context.Context, matchID uuid.UUID, after time.Time) ([]statustick.Charge, error)
}

// MatchEndData é tudo o que o end_match grava, numa transação (spec 2026-11-08 §5).
type MatchEndData struct {
	Observations []skilltest.Observation
	MatchUUID    uuid.UUID
	// GameEndAt é o instante REAL do fim (matches.game_end_at).
	GameEndAt time.Time
	// StoryAt é o instante final da história (ingênuo): a data vira matches.story_end_at, avança
	// campaigns.story_current_at e o story_current_at (DATE) de toda ficha participante.
	StoryAt time.Time
	// BriefFinalDescription é o resumo final da partida (matches.brief_final_description); nil sem.
	BriefFinalDescription *string
	// End é a cena e o round ativos, já fechados (finished_at e story_finished_at).
	End RoundEnd
	// UnwrittenRoundEnds são fins de round de comandos anteriores cuja escrita falhou; entram
	// fechados na mesma transação (unwritten.go).
	UnwrittenRoundEnds []RoundEnd
	// Clock é o relógio parado no instante final.
	Clock clock.Snapshot
	// RealTimeEvent é o clockRealTime da pausa do fim; nil quando o tempo real não corria.
	RealTimeEvent *matchevent.Event
	// StatusBars são as fichas cujo HP um fechamento de turno não conseguiu gravar (unwritten.go):
	// o fim é a última escrita da partida, então elas vão nesta transação ou se perdem.
	StatusBars []SheetStatusBars
	// StatusEffects são as mudanças de efeitos de status que uma gravação anterior (fora de turno
	// ou um fechamento de turno) não gravou, em ordem: pelo mesmo motivo, vão nesta transação.
	StatusEffects []statuseffect.Write
	// SkillTests são os lotes de testes que uma gravação anterior não gravou (retratos), pelo
	// mesmo motivo: o fim é a última escrita da partida. Lote aberto fica como está (D11).
	SkillTests []skilltest.Batch
	// Automatic é a cobrança ainda não gravada (livro, testes automáticos, canceladas), pelo
	// mesmo motivo: o fim é a última escrita da partida.
	Automatic AutomaticWrites
	// DeadMarks é a marca de morte das fichas (character_sheets.dead_at): Dead grava a data do fim
	// (sem sobrescrever uma anterior); !Dead limpa a de quem teve a morte desfeita na partida.
	DeadMarks []DeadMark
}

// DeadMark é o que o fim da partida faz com o dead_at de uma ficha.
type DeadMark struct {
	SheetID uuid.UUID
	Dead    bool
}

// MatchEndState é o fim de uma partida encerrada, lido do banco (reconexão a uma partida
// encerrada): StoryAt é o relógio da história gravado (nil sem relógio).
type MatchEndState struct {
	StoryAt   *time.Time
	GameEndAt time.Time
}

// IMatchEndRepository grava e lê o fim da partida.
type IMatchEndRepository interface {
	// PersistMatchEnd grava o fim numa transação; recusa uma partida já encerrada.
	PersistMatchEnd(ctx context.Context, d MatchEndData) error
	// ReadMatchEnd devolve o fim, ou (nil, nil) quando a partida não foi encerrada.
	ReadMatchEnd(ctx context.Context, matchUUID uuid.UUID) (*MatchEndState, error)
}

// IStatusEffectReader lê os efeitos de status das fichas.
type IStatusEffectReader interface {
	// ListBySheets agrupa por ficha, em ordem applied_at, uuid. Nunca devolve nil.
	ListBySheets(ctx context.Context, sheetUUIDs []uuid.UUID) (map[uuid.UUID][]statuseffect.Effect, error)
	// ListDeathRemovals devolve as fichas pedidas que tiveram Morto removido nesta partida.
	ListDeathRemovals(ctx context.Context, matchUUID uuid.UUID, sheetUUIDs []uuid.UUID) ([]uuid.UUID, error)
}
