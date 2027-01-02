package game

import (
	"context"
	"sync"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	matchboarduc "github.com/422UR4H/HxH_RPG_System/internal/application/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// IMasterActionRepo writes one master action row (spec §4.8). recordMasterAction is the one
// caller; the one real implementation is pgmasteraction.Repository.
type IMasterActionRepo interface {
	Insert(ctx context.Context, r masteraction.Record) error
}

// ICancelledActionRepo writes one cancelled action row (spec 2026-10-10 §8.1 P6).
// writeCancelledAction is the one caller; the one real implementation is
// pgcancelledaction.Repository.
type ICancelledActionRepo interface {
	Insert(ctx context.Context, r cancelledaction.Record) error
}

// IStatusEffectRepo lê e grava os efeitos de status das fichas. A sala grava fora de turno
// (flushStatusEffects) e lê os de um NPC que entra com a partida viva (enrollLiveNPC); com o
// turno aberto, as gravações vão no PersistTurnClose. A implementação real é
// pgstatuseffect.Repository.
type IStatusEffectRepo interface {
	appmatch.IStatusEffectReader
	// Write grava as operações e as barras (bars) numa transação só; bars são as fichas cujo HP
	// a mudança de status moveu (a volta do Morto) ou que uma gravação anterior não gravou.
	Write(ctx context.Context, ops []statuseffect.Write, bars []appmatch.SheetStatusBars) error
}

// ISkillTestRepo grava os lotes de testes de perícia com os efeitos de status e as barras que o
// mesmo comando mudou, numa transação só. A sala grava fora de turno (flushSkillTests); com o
// turno aberto, os lotes vão no PersistTurnClose. A implementação real é pgskilltest.Repository.
type ISkillTestRepo interface {
	// auto é a cobrança pendente (livro, testes automáticos, canceladas), na mesma transação dos
	// efeitos dela (ops): nunca um sem o outro.
	Write(ctx context.Context, batches []skilltest.Batch, ops []statuseffect.Write, bars []appmatch.SheetStatusBars,
		auto appmatch.AutomaticWrites) error
}

// IUserPrefRepo lê e grava as preferências do usuário que a sala usa (o "rolar quem falta" ao
// concluir um lote). A implementação real é pguserpref.Repository.
type IUserPrefRepo interface {
	SkillTestRollMissing(ctx context.Context, userUUID uuid.UUID) (bool, error)
	SetSkillTestRollMissing(ctx context.Context, userUUID uuid.UUID, v bool) error
}

// IVitalViewersWriter grava a configuração de acesso às barras da partida.
type IVitalViewersWriter interface {
	SaveVitalViewers(context.Context, uuid.UUID, matchsession.VitalViewers) error
}

// RoomDeps is everything a Room needs from the outside, in one place.
//
// It exists because the list grew past what a positional signature can carry honestly: the
// handler, the hub and the room each took the same seventeen use cases in the same order, and
// every new dependency meant editing all three plus every test that builds a handler. A field
// left nil is a capability the room does not have — the arms that need it check.
type RoomDeps struct {
	// O handler fornece a mesma leitura que decide se uma sala nova é um lobby.
	matchRepo             MatchRepository
	MapDestination        MapDestination
	MapWriter             appmatch.IMapChangeRepository
	StartMatchUC          IStartMatch
	KickPlayerUC          IKickPlayer
	InitSessionUC         IInitMatchSession
	OpenNextActionUC      IOpenNextAction
	PullActionUC          IPullAction
	EnqueueActionUC       IEnqueueAction
	CancelActionUC        appmatch.ICancelAction
	AttachReactionUC      IAttachReaction
	OpenReactionUC        IOpenReaction
	CloseTurnUC           ICloseTurn
	ChangeSceneUC         IChangeScene
	RoundRepo             appmatch.IRoundRepository
	EnqueueMasterActionUC IEnqueueMasterAction
	ChangeRoundModeUC     appmatch.IChangeRoundMode
	EditActionUC          IEditAction
	AddLiveNPCUC          IAddLiveNPC
	// LoadBoardUC loads the match's board from the database (spec §4.3, "Quem carrega",
	// B14): the Room calls it when it is born and, while still a lobby, on every master
	// reconnect. nil means the room has no board capability — the same "field left nil is a
	// capability the room does not have" rule this struct's own doc comment states, and what
	// every test built before B14 still gets by leaving it unset.
	LoadBoardUC matchboarduc.ILoadMatchBoard
	// SaveBoardUC persists the board and every player's fog memory (spec §4.3, "Quando
	// persiste", B3). persistBoard is the one caller. nil means the room has no persistence
	// capability — every test built before T3 leaves it unset.
	SaveBoardUC matchboarduc.ISaveMatchBoard
	// MemoryLoader seeds per-player fog memory when a session is born (StartMatch and
	// RehydrateSession call it before the session goes live). nil means no persisted memory
	// is loaded — the session simply starts with none, same as before T3.
	MemoryLoader matchboarduc.IMemoryLoader
	// SheetOwnership answers who owns a sheet, for the lobby's server-side piece ownership
	// check (spec §4.3, "Quem move o quê", B14): the lobby has no charToPlayer, so
	// handlePieceMoved reads the sheet's own PlayerUUID instead. Unlike every other field in
	// this struct, nil here does NOT mean "no capability, skip the check" — a player's
	// handlePieceMoved treats it as "cannot verify ownership" and refuses, the same
	// fail-closed default GetCharacterSheetRelationshipUUIDs' own AddMatchNPCUC already applies
	// to sheet reads. The one real implementation is the same sheetRepository cmd/game/main.go
	// already wires into AddMatchNPCUC.
	SheetOwnership appmatch.ISheetOwnershipReader
	// MasterActionRepo records every accepted enqueue_master_action the instant it is applied,
	// with what each player saw of it live (spec §4.8). recordMasterAction is the one caller.
	// nil means the room records nothing — the usual "no capability" rule, and what every test
	// built before T5 still gets by leaving it unset.
	MasterActionRepo IMasterActionRepo
	// CancelledActionRepo records every action cancelled with no turn open, the instant it is
	// cancelled (spec 2026-10-10 §8.1 P7); one cancelled inside a turn is written by
	// PersistTurnClose and needs none of it. nil means the room inserts nothing on its own — the
	// usual "no capability" rule.
	CancelledActionRepo ICancelledActionRepo
	// EventRepo records what happens inside a round that is not a turn and is nobody's action —
	// today the round's regime change, in the change_round_mode arm (spec §4.5, B15). The one
	// real implementation is pgmatchevent.Repository. nil means the room records no event — the
	// usual "no capability" rule.
	EventRepo interface {
		Insert(ctx context.Context, e matchevent.Event) error
	}
	// ClockUC são os comandos do mestre sobre o relógio da história (set_clock_start,
	// adjust_clock, set_clock, play_clock, pause_clock). nil: a sala recusa esses comandos.
	ClockUC appmatch.IClockCommands
	// ClockRepo grava o relógio (checkpoint + evento). nil: sem persistência — o relógio vive
	// só em memória, a sala funciona igual.
	ClockRepo appmatch.IClockRepository
	// CombatSummaryRepo lê os rounds fechados da cena para o get_combat_summary. nil: a sala
	// recusa o pedido (game_error).
	CombatSummaryRepo appmatch.ICombatSummaryRepository
	// MatchEndRepo grava o fim da partida (end_match, uma transação) e o lê na conexão: a uma
	// partida encerrada o handler responde match_ended e fecha com 4002. nil: a sala recusa o
	// end_match (game_error) e o handler não confere o encerramento.
	MatchEndRepo appmatch.IMatchEndRepository
	// StatusEffectsUC são os comandos do mestre sobre efeitos de status (apply/edit/remove).
	// nil: a sala recusa esses comandos (game_error).
	StatusEffectsUC appmatch.IStatusEffects
	// StatusEffectRepo grava as mudanças de efeitos de status feitas fora de um turno e lê os de
	// um NPC que entra ao vivo. nil: nada é gravado fora de turno nem acumulado para depois (as
	// mudanças com turno aberto seguem com o fechamento do mesmo jeito, pelo RoundRepo).
	StatusEffectRepo IStatusEffectRepo
	VitalViewersRepo IVitalViewersWriter
	// SkillTestsUC são os comandos dos testes de perícia e de atributo (pedir, rolar, decidir a
	// troca, concluir). nil: a sala recusa esses comandos (game_error).
	SkillTestsUC appmatch.ISkillTests
	// Sem gravador o mestre recebe game_error e as regras ficam intactas.
	PerceptionRulesRepo IPerceptionRulesRepo
	// ChainTestsUC são os comandos do mestre sobre a corrente de testes de uma ação ou reação
	// (editar, tirar, acrescentar, reordenar). nil: a sala recusa esses comandos (game_error).
	ChainTestsUC appmatch.IChainTests
	// SkillTestRepo grava, fora de turno, os lotes de testes com os status e as barras do mesmo
	// comando (uma transação). nil: a sala cai no flushStatusEffects e não grava os lotes fora de
	// turno (com turno aberto, eles seguem com o fechamento pelo RoundRepo).
	SkillTestRepo ISkillTestRepo
	// UserPrefRepo guarda as preferências do mestre (o "rolar quem falta"). nil: vale o padrão.
	UserPrefRepo IUserPrefRepo
	// Now é a fonte do tempo real do relógio; nil = time.Now. Testes injetam um relógio falso
	// (a sala o repassa à sessão).
	Now func() time.Time
	// ClockCheckpointEvery é o intervalo do checkpoint do relógio rodando; 0 = 60 s.
	ClockCheckpointEvery time.Duration
	// RealTimeChargeEvery é o intervalo do tick que cobra os status com o relógio rodando; 0 =
	// 1 s. Testes põem um valor alto e chamam o tick à mão (ChargeRealTimeForTest).
	RealTimeChargeEvery time.Duration
	// Barreiras de integração dos comandos do mestre e da trava da retomada.
	beforeMasterLock func(*sync.RWMutex, bool)
	observeResume    func(*sync.RWMutex) sync.Locker
}

func (r *Room) resumeLock() sync.Locker {
	if observe := r.deps.observeResume; observe != nil {
		return observe(&r.transitionMu)
	}
	return &r.transitionMu
}
