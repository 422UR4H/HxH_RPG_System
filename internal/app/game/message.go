package game

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/actionwire"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/statuswire"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
)

type MessageType string

const (
	// Server → Client
	MsgTypeRoomState    MessageType = "room_state"
	MsgTypePlayerJoined MessageType = "player_joined"
	MsgTypeMasterJoined MessageType = "master_joined"
	MsgTypePlayerLeft   MessageType = "player_left"
	MsgTypeMasterLeft   MessageType = "master_left"
	MsgTypePlayerKicked MessageType = "player_kicked"
	MsgTypeMatchStarted MessageType = "match_started"
	MsgTypeChatMessage  MessageType = "chat_message"
	MsgTypeError        MessageType = "error"

	// Client → Server
	MsgTypeStartMatch MessageType = "start_match"
	MsgTypeKickPlayer MessageType = "kick_player"
	MsgTypeChat       MessageType = "chat"

	// Client → Server (game actions)
	MsgTypeEnqueueAction  MessageType = "enqueue_action"
	MsgTypeOpenNextAction MessageType = "open_next_action"
	MsgTypePullAction     MessageType = "pull_action"
	MsgTypeCancelAction   MessageType = "cancel_action"
	MsgTypeAttachReaction MessageType = "attach_reaction"
	MsgTypeOpenReaction   MessageType = "open_reaction"
	MsgTypeCloseTurn      MessageType = "close_turn"
	MsgTypeEditAction     MessageType = "edit_action"

	// Server → Client (game events)
	MsgTypeTurnOpened       MessageType = "turn_opened"
	MsgTypeRoundClosed      MessageType = "round_closed"
	MsgTypeResolutionUpdate MessageType = "resolution_updated"
	MsgTypeActionEnqueued   MessageType = "action_enqueued"
	MsgTypeActionQueued     MessageType = "action_queued"
	MsgTypeActionCancelled  MessageType = "action_cancelled"
	// action_restored: uma ação que um status tirou da fila voltou a ela porque o mestre desfez
	// esse status no turno aberto (D3) — ao mestre e ao dono, cada um com o seu corte.
	MsgTypeActionRestored MessageType = "action_restored"
	// reaction_restored: uma reação não aberta que um status tirou do turno voltou a ele pelo
	// mesmo desfazer — ao mestre e, quando o efeito era visível a ele, ao dono.
	MsgTypeReactionRestored MessageType = "reaction_restored"
	MsgTypeBarsUpdated      MessageType = "bars_updated"
	MsgTypeReactionOpened   MessageType = "reaction_opened"
	// Retrato substitutivo das opções por ficha, inclusive quando a última saiu.
	MsgTypeReactionOptionsUpdated MessageType = "reaction_options_updated"
	// reaction_attached answers attach_reaction: to whoever reacted, and to the master — the
	// one message that names the queued actions a charged reaction consumed (Phase 7, item 3).
	MsgTypeReactionAttached MessageType = "reaction_attached"
	MsgTypeTurnClosed       MessageType = "turn_closed"
	MsgTypeCloseTurnRefused MessageType = "close_turn_refused"
	MsgTypeActionEdited     MessageType = "action_edited"

	// Server → Client (game events, projected): one character's HP moved on the sheet.
	// Its own message rather than a field of resolution_updated — see CharacterHpChangedPayload.
	MsgTypeCharacterHpChanged     MessageType = "character_hp_changed"
	MsgTypeCharacterVitalsUpdated MessageType = "character_vitals_updated"
	MsgTypeVitalViewersUpdated    MessageType = "vital_viewers_updated"

	// Client → Server (scene management)
	MsgTypeChangeScene MessageType = "change_scene"

	// Server → Client (scene events)
	MsgTypeSceneChanged MessageType = "scene_changed"

	// Client → Server (master actions)
	MsgTypeEnqueueMasterAction MessageType = "enqueue_master_action"
	MsgTypeChangeRoundMode     MessageType = "change_round_mode"

	// Server → Client
	MsgTypeMasterActionEnqueued MessageType = "master_action_enqueued"
	// MsgTypeMasterActionRecorded: a master action applied outside a turn is now a row of
	// the history this reader can read — the cue to refetch GET /history (see
	// Room.notifyMasterActionRecorded).
	MsgTypeMasterActionRecorded MessageType = "master_action_recorded"
	MsgTypeRoundModeChanged     MessageType = "round_mode_changed"

	// Client → Server (roster, master only): put an NPC into the match — live if a session
	// is running, onto the roster only if the room is still a lobby.
	MsgTypeAddNPC MessageType = "add_npc"

	// Server → Client (roster): só o mestre fica sabendo que um NPC entrou (decisão do dono
	// 3: aos jogadores ele chega pela névoa, como qualquer peça); o front busca a ficha por
	// REST, the same way it reacts to scene_changed.
	MsgTypeNPCAdded MessageType = "npc_added"
	// Server → Client (só jogador): o card de NPCs (nome, avatar, dono) logo antes da primeira
	// mensagem desta conexão que cita cada um — nunca de um Escondido que ele não percebe.
	// Montado pelo próprio Client.SendMessage (npc_cards.go); o mestre nunca recebe.
	MsgTypeNPCCards MessageType = "npc_cards"

	// Server → Client (lobby lifecycle)
	MsgTypeLobbyClosed MessageType = "lobby_closed" // master cancelled the lobby
	// MsgTypeLobbyNotOpen is sent by handler.go when a participant tries to connect before the master opens the lobby
	MsgTypeLobbyNotOpen MessageType = "lobby_not_open"

	// Client → Server (lobby lifecycle)
	MsgTypeCancelLobby MessageType = "cancel_lobby" // master requests lobby cancellation

	// Client → Server (lobby map sync)
	MsgTypePieceMoved   MessageType = "piece_moved"
	MsgTypePieceRemoved MessageType = "piece_removed"
	// Sent by master on WS connect to seed backend in-memory state from DB.
	MsgTypeChangeMap    MessageType = "change_map"
	MsgTypeMapStateSync MessageType = "map_state_sync"

	// Server → Client (lobby map sync)
	// Sent to every client that registers, so late-joiners get the current board.
	MsgTypeMapFullState MessageType = "map_full_state"

	// Server → Client (wall events)
	MsgTypeWallStateChanged MessageType = "wall_state_changed"

	// Server → Client (wall HP/structural events)
	MsgTypeWallHpChanged MessageType = "wall_hp_changed"

	// Server → Client (fog of war events)
	MsgTypeVisibilityUpdated MessageType = "visibility_updated"
	MsgTypeWallRevealed      MessageType = "wall_revealed"

	// Cliente → servidor (só o mestre): o relógio da história (spec 2026-11-08 §7).
	MsgTypeSetClockStart MessageType = "set_clock_start"
	MsgTypeAdjustClock   MessageType = "adjust_clock"
	MsgTypeSetClock      MessageType = "set_clock"
	MsgTypePlayClock     MessageType = "play_clock"
	MsgTypePauseClock    MessageType = "pause_clock"

	// Servidor → cliente (mesa inteira): o relógio mudou.
	MsgTypeClockChanged MessageType = "clock_changed"

	// Fase 3, PR 2 (o relógio cobra os status). Servidor → mestre: a prévia de um avanço com
	// perda de Vida ou morte por frio, a pergunta de devolução da Vida e o aviso de que o tempo real
	// parou antes de uma morte. Mestre → servidor: announce_dying; servidor → jogador que vê o
	// personagem: character_dying.
	MsgTypeClockJumpPreview    MessageType = "clock_jump_preview"
	MsgTypeClockRewindQuestion MessageType = "clock_rewind_question"
	MsgTypeDyingWarning        MessageType = "dying_warning"
	MsgTypeAnnounceDying       MessageType = "announce_dying"
	MsgTypeCharacterDying      MessageType = "character_dying"

	// Cliente → servidor (só o mestre): o resumo do combate da cena ativa (spec 2026-11-08 §4);
	// a resposta, combat_summary, vai só a quem pediu.
	MsgTypeGetCombatSummary MessageType = "get_combat_summary"
	MsgTypeCombatSummary    MessageType = "combat_summary"

	// Cliente → servidor (só o mestre): encerra a partida (spec 2026-11-08 §5). A mesa inteira
	// recebe match_ended e toda conexão fecha com o código 4002 "match ended".
	MsgTypeEndMatch   MessageType = "end_match"
	MsgTypeMatchEnded MessageType = "match_ended"

	// Cliente → servidor (só o mestre): o mestre passa a ver o tabuleiro pelos olhos de uma
	// peça. pieceId vazio encerra.
	MsgTypeWatchPieceView MessageType = "watch_piece_view"
	// Servidor → cliente (só o mestre): o que a peça assistida enxerga agora. Reenviado
	// sempre que a linha de visão dela pode ter mudado.
	MsgTypePieceView MessageType = "piece_view"

	// Server → Client (combat snapshot)
	// Sent to every client that registers while a match session is live, so a late joiner — or a
	// reconnect, and the front's hook reconnects up to five times on its own — does not sit
	// without bars, regime, scene, open turn or pending reactions until something changes by luck.
	MsgTypeMatchFullState MessageType = "match_full_state"

	// Cliente → servidor (só o mestre): ajusta as barras da ficha.
	MsgTypeAdjustStatusBar MessageType = "adjust_status_bar"
	MsgTypeSetVitalViewers MessageType = "set_vital_viewers"

	// Cliente → servidor (só o mestre): aplica, edita e remove efeitos de status.
	MsgTypeApplyStatusEffect  MessageType = "apply_status_effect"
	MsgTypeEditStatusEffect   MessageType = "edit_status_effect"
	MsgTypeRemoveStatusEffect MessageType = "remove_status_effect"
	// Cliente → servidor, só o mestre, só com turno aberto: troca a âncora (actionId; null = do
	// turno) de toda mudança pendente de um efeito no turno aberto.
	MsgTypeRelinkStatusEffect MessageType = "relink_status_effect"
	// Servidor → cliente, projetado por destinatário: a lista INTEIRA que ele vê de um
	// personagem (quem vê + visão).
	MsgTypeStatusEffectsUpdated MessageType = "status_effects_updated"

	// Cliente → servidor: o mestre pede um lote de testes de perícia/atributo; o dono do
	// personagem rola o teste que aguarda.
	MsgTypeSetHiddenAttackPolicy     MessageType = "set_hidden_attack_policy"
	MsgTypeHiddenAttackPolicyUpdated MessageType = "hidden_attack_policy_updated"
	MsgTypeSetPerceptionRules        MessageType = "set_perception_rules"
	MsgTypePerceptionRulesUpdated    MessageType = "perception_rules_updated"

	MsgTypeRequestSkillTest MessageType = "request_skill_test"
	MsgTypeRollSkillTest    MessageType = "roll_skill_test"
	// Cliente → servidor, só o mestre: decide a troca de perícia pedida e conclui um lote.
	MsgTypeDecideSkillTestSwap    MessageType = "decide_skill_test_swap"
	MsgTypeConcludeSkillTestBatch MessageType = "conclude_skill_test_batch"
	// Servidor → cliente, projetado por destinatário: o lote como ele o vê (o mestre, inteiro; o
	// jogador, só os testes de que é leitor, cortados pelo modo de mostrar).
	MsgTypeSkillTestBatchUpdated MessageType = "skill_test_batch_updated"
	// MsgTypeAutomaticTests: os testes automáticos de uma leva (cobrança, fechamento de turno,
	// falha de teste), por leitor, na pista direta (charge.go).
	MsgTypeAutomaticTests MessageType = "automatic_tests"
	// Servidor → cliente, projetado por destinatário: a corrente de testes de uma ação ou reação
	// (fase 2). O mestre recebe toda mudança, também na fila, com o resultado previsto; cada
	// jogador só depois de a corrente acontecer, e só com os testes de que é leitor.
	MsgTypeActionChainUpdated MessageType = "action_chain_updated"
	// Servidor → cliente, só o dono de um alvo personagem que passou no teste contra a finta da
	// ação aberta. O aviso também leva o teste que revelou a finta.
	MsgTypeFeintPerceived     MessageType = "feint_perceived"
	MsgTypeFeintGuardsUpdated MessageType = "feint_guards_updated"
	// Cliente → servidor: o dono de um alvo da ação aberta (o mestre, pelo NPC) avisa que está
	// configurando a reação. Servidor → mestre: o card "fulano está configurando a reação".
	MsgTypeConfiguringReaction MessageType = "configuring_reaction"
	MsgTypeReactionConfiguring MessageType = "reaction_configuring"
	// Cliente → servidor, só o mestre: edita, tira, acrescenta e reordena os testes da corrente.
	MsgTypeEditChainTest   MessageType = "edit_chain_test"
	MsgTypeRemoveChainTest MessageType = "remove_chain_test"
	MsgTypeAddChainTest    MessageType = "add_chain_test"
	MsgTypeReorderChain    MessageType = "reorder_chain"
)

type Message struct {
	MapRevision *int64          `json:"mapRevision,omitempty"`
	Type        MessageType     `json:"type"`
	Payload     json.RawMessage `json:"payload"`
	SenderID    uuid.UUID       `json:"senderId"`
	Timestamp   time.Time       `json:"timestamp"`

	// chainID e chainRevision, só no action_chain_updated, dizem qual leitura de qual corrente a
	// mensagem é (chainLedger). Fora do fio.
	chainID       uuid.UUID
	chainRevision uint64
}

type ErrorPayload struct {
	SentType  MessageType `json:"sentType,omitempty"`
	RequestID string      `json:"requestId,omitempty"`
	Code      string      `json:"code"`
	Message   string      `json:"message"`
	// CharacterIDs só vem com status_effect_exists: todos os personagens do lote que já têm
	// o efeito. Ausente em qualquer outro erro.
	CharacterIDs []uuid.UUID `json:"characterIds,omitempty"`
}

type PlayerPayload struct {
	UUID     uuid.UUID `json:"uuid"`
	Nickname string    `json:"nickname"`
}

type RoomStatePayload struct {
	MatchUUID uuid.UUID    `json:"matchUuid"`
	State     string       `json:"state"`
	Players   []PlayerInfo `json:"players"`
}

type PlayerInfo struct {
	UUID     uuid.UUID `json:"uuid"`
	Nickname string    `json:"nickname"`
	IsMaster bool      `json:"isMaster"`
	IsOnline bool      `json:"isOnline"`
}

type ChatPayload struct {
	Message string `json:"message"`
}

type KickPlayerPayload struct {
	PlayerUUID uuid.UUID `json:"playerUuid"`
}

type PlayerKickedPayload struct {
	UUID     uuid.UUID `json:"uuid"`
	Nickname string    `json:"nickname"`
	Reason   string    `json:"reason"`
}

// SlotPayload represents a grid slot coordinate (square or hex).
type SlotPayload struct {
	Kind string `json:"kind"`          // "square" | "hex"
	Col  *int   `json:"col,omitempty"` // square only
	Row  *int   `json:"row,omitempty"` // square only
	Q    *int   `json:"q,omitempty"`   // hex only
	R    *int   `json:"r,omitempty"`   // hex only
}

type PieceMovedPayload struct {
	PieceID     string      `json:"pieceId"`
	Slot        SlotPayload `json:"slot"`
	CharacterID string      `json:"characterId,omitempty"`
	Visible     *bool       `json:"visible,omitempty"`
	// Z is the piece's virtual height in metres (0 = ground). The game server never
	// reads it: line of sight is computed in 2D, so elevation rides through as opaque
	// passthrough exactly like Slot does. It is on the wire because the client used to
	// recover it from GET /maps/:id, and that endpoint no longer hands a player any
	// pieces — without this field every piece would flatten to the ground for players.
	Z float64 `json:"z,omitempty"`
}

type PieceRemovedPayload struct {
	PieceID string `json:"pieceId"`
}

type PullActionPayload struct {
	ActionID uuid.UUID `json:"actionId"`
}

// CancelActionPayload withdraws one of the sender's own queued actions (spec 2026-10-10).
type CancelActionPayload struct {
	ActionID uuid.UUID `json:"actionId"`
}

// ActionCancelledPayload names the action that left the queue. Master-only plus the sender:
// the queue is secret, the table only sees the public order change in bars_updated.
type ActionCancelledPayload struct {
	ActionID uuid.UUID `json:"actionId"`
	// BlockedBy são os tipos de status que derrubaram a ação, só os que o destinatário vê;
	// omitido no cancel_action e quando ele não vê nenhum.
	BlockedBy []string `json:"blockedBy,omitempty"`
	// ByStatus diz que um status tirou a ação da fila (aplicado/editado pelo mestre, ou o Morto
	// no fechamento), ao mestre e ao dono — true mesmo quando o blockedBy do dono sai vazio (ele
	// sabe que foi um status, não qual); omitido no cancel_action.
	ByStatus bool `json:"byStatus,omitempty"`
	// Denied diz que o mestre negou a ação só de teste (tirou o único teste dela); ao mestre e
	// ao dono. Nunca vem com byStatus; omitido no cancel_action.
	Denied bool `json:"denied,omitempty"`
}

// ActionEnqueuedPayload acks the sender's own enqueue AND names the action.
//
// The name is not decoration and it is not a leak: this goes only to the player who sent the
// action, about their own action. The queue stays secret — what the table cannot learn is what
// OTHER people queued, and action_queued (master-only) is still the only surface that names
// someone else's.
//
// Without it the player's browser cannot refer to what it just sent: it cannot cancel it,
// cannot highlight it on the general bar, cannot tell that the next one up is theirs. It is
// the same hole PendingReactions closed for the master, with the same consequence — an ID a
// client cannot learn is an operation a client cannot invoke.
type ActionEnqueuedPayload struct {
	ActionID uuid.UUID `json:"actionId"`
	// Chain é a corrente como o dono a declarou (skilltestwire.DeclaredChain): passos, ids e
	// assuntos, nunca dado nem resultado. Ausente sem corrente.
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// ActionChainUpdatedPayload é o action_chain_updated: a corrente da ação ou reação ActionID,
// cortada para o destinatário. TurnID vem quando a ação/reação está no turno aberto.
type ActionChainUpdatedPayload struct {
	ActionID uuid.UUID           `json:"actionId"`
	TurnID   *uuid.UUID          `json:"turnId,omitempty"`
	Chain    skilltestwire.Chain `json:"chain"`
}

// FeintPerceivedPayload é o feint_perceived: o teste do alvo contra a finta (PlayerCheck, pelo
// ViewFor em afterRoll) e a finta que ele percebeu.
type FeintPerceivedPayload struct {
	TurnID   uuid.UUID                 `json:"turnId"`
	ActionID uuid.UUID                 `json:"actionId"`
	TargetID uuid.UUID                 `json:"targetId"`
	Feint    FeintPerceivedFeint       `json:"feint"`
	Test     skilltestwire.PlayerCheck `json:"test"`
}

// FeintPerceivedFeint leva só o nome. O total já vai na CD do teste.
type FeintPerceivedFeint struct {
	SkillName string `json:"skillName"`
}

// ConfiguringReactionPayload é o configuring_reaction do cliente.
type ConfiguringReactionPayload struct {
	ReactToID   uuid.UUID `json:"reactToId,omitzero"`
	ActorID     uuid.UUID `json:"actorId"`
	Configuring bool      `json:"configuring"`
}

// ReactionConfiguringPayload é o reaction_configuring do mestre: o card ligado ou desligado.
type ReactionConfiguringPayload struct {
	ReactToID   uuid.UUID `json:"reactToId,omitzero"`
	TurnID      uuid.UUID `json:"turnId"`
	ActorID     uuid.UUID `json:"actorId"`
	Configuring bool      `json:"configuring"`
}

// ConfiguringCardPayload é um card ligado no match_full_state do mestre.
type ConfiguringCardPayload struct {
	ReactToID uuid.UUID `json:"reactToId,omitzero"`
	TurnID    uuid.UUID `json:"turnId"`
	ActorID   uuid.UUID `json:"actorId"`
}

// ChainStepPayload é um passo da corrente pedida: kind é move | attack | interact | test;
// test é o índice do teste em ActionPayload.Tests (só num passo test).
type ChainStepPayload struct {
	Kind string `json:"kind"`
	Test *int   `json:"test,omitempty"`
}

// ReactionRestoredPayload é o reaction_restored: uma reação não aberta que um status desfeito no
// turno tinha tirado do turno e que voltou, com o MESMO reactionId de antes (D3, revisão final).
// Vai ao mestre — com ReplacedReactionID, a sentada que saiu do lugar dela — e ao dono do reator
// quando a reação é dele (uma sentada nunca está em ownReactions) e o efeito desfeito era visível
// a ele (a troca também só chegou a ele por esse efeito).
// Não é ack de nada: o reaction_attached é casado pelo cliente com o envio pendente do mesmo
// personagem, e um reaction_attached sem pedido cairia num envio em andamento.
type ReactionRestoredPayload struct {
	ReactToID          uuid.UUID   `json:"reactToId,omitzero"`
	TurnID             uuid.UUID   `json:"turnId"`
	ReactionID         uuid.UUID   `json:"reactionId"`
	ActorID            uuid.UUID   `json:"actorId"`
	ReactionKind       string      `json:"reactionKind"`
	ConsumedActionIDs  []uuid.UUID `json:"consumedActionIds"`
	ReplacedReactionID *uuid.UUID  `json:"replacedReactionId,omitempty"`
	// Chain leva só ao dono a declaração original, quando houver.
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// ActionRestoredPayload é o action_restored: a ação que voltou à fila, com o mesmo actionId de
// antes, como o destinatário pode vê-la — o mestre em actionwire.Full, o dono no corte do
// ownQueue (actionwire.Declaration). Não é ack de nada (o action_enqueued é casado pela ordem
// dos envios do cliente, por isso não é usado aqui). BeforeActionID é a ação, entre as que o
// destinatário conhece na fila (o mestre: todas; o dono: as dele), diante da qual ela voltou —
// o lugar dela, que desempata a fila; ausente = ela é a última.
type ActionRestoredPayload struct {
	ActionID       uuid.UUID         `json:"actionId"`
	Action         actionwire.Action `json:"action"`
	BeforeActionID *uuid.UUID        `json:"beforeActionId,omitempty"`
	// Chain leva só ao dono a declaração original, quando houver.
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// ActionQueuedPayload tells the MASTER that something landed in the queue, and names it.
//
// Master-only, and that is the whole point: the queue is secret (combat-engine.md § As barras
// são públicas — "a fila é secreta; a barra e a ordem são públicas"), so a player learning
// what is pending would read the table's intentions off the wire.
//
// ActionID is not decoration. pull_action takes an action ID, and until this payload existed
// the master had no legitimate way to learn one — the same hole PendingReactions closed for
// open_reaction, with the same consequence: an ID a client cannot learn is an operation a
// client cannot invoke.
//
// Design spec §4.1/§4.2, B1: Action now DOES describe the action's content — weapon, target,
// skills, dice, everything actionwire.Full keeps — where an earlier version of this doc
// comment said "nothing here describes the action's CONTENT". That is safe for exactly the
// reason the rest of this doc comment already argues: BOTH surfaces this payload feeds
// (action_queued and match_full_state.queue) are already master-only, so widening what this
// struct carries widens nothing about who receives it. The deny-list that decides visibility
// (service.ProjectAction) is a wholly separate axis from Level and never runs here — see
// actionwire.From's own doc — but it does not need to: this recipient was already entitled to
// everything Full holds before this field existed, one number at a time, the instant the
// master opened the turn. Action only moves that same entitlement earlier, to enqueue time.
type ActionQueuedPayload struct {
	ActionID uuid.UUID `json:"actionId"`
	ActorID  uuid.UUID `json:"actorId"`
	// Bars is which clocks it will charge — the master's scheduling surface, and already
	// derivable from the public bars_updated order. Nothing new is disclosed by naming it here.
	Bars []string `json:"bars"`
	// Action is the whole declaration, at actionwire.Full — no projection: see the type doc
	// above for why Full is safe on this master-only surface. Shared verbatim by both
	// action_queued and match_full_state.queue (see newActionQueuedPayload, room.go), so the
	// two can never describe the same pending action differently.
	Action actionwire.Action `json:"action"`
	// Conditions is every master condition in force on this queued action (edit_action on the
	// queue) — the same shape as resolution_updated.conditions, and the only surface that
	// carries them: actionwire never maps RollCheck.Context. Absent when there is none.
	Conditions []ConditionPayload `json:"conditions,omitempty"`
	// DamageSkill is the skill that measures the damage of the action's attack, as
	// resolution_updated.damageSkill names it. Absent when the action has no attack.
	DamageSkill string `json:"damageSkill,omitempty"`
	// StatusNotes são as anotações dos status do ator que valem para esta action: o aviso de um
	// domínio inutilizado que ela usa (Lesionado) e toda conduta imposta (Compelido). Só o
	// mestre recebe esta superfície. Ausente quando não há nenhuma.
	StatusNotes []StatusNotePayload `json:"statusNotes,omitempty"`
}

// StatusNotePayload é uma anotação de status para o mestre.
type StatusNotePayload struct {
	Kind         string `json:"kind"` // o tipo do status
	Domain       string `json:"domain,omitempty"`
	Conduct      string `json:"conduct,omitempty"`
	Irresistible bool   `json:"irresistible,omitempty"`
}

// OpenReactionPayload names which attached reaction the master is giving the floor to. The
// order is theirs, and it changes the result.
type OpenReactionPayload struct {
	ReactionID uuid.UUID `json:"reactionId"`
}

// CloseTurnPayload ends the open turn. Master only.
//
// Confirm is the master answering the refusal below. It is not a general "yes": a clean close
// never needs it, so a client that always sends true is not cheating anything — there is
// nothing to confirm when nothing is pending.
type CloseTurnPayload struct {
	Confirm bool `json:"confirm,omitempty"`
}

// ActionPayload is the unified shape for both enqueue_action and attach_reaction messages.
// The presence of ReactToID determines routing: non-zero means it is a reaction.
// The presence of sub-fields (Dodge, Attack, etc.) describes the action composition.
type ActionPayload struct {
	// O mestre confirma a intenção de abrir uma passagem desconhecida pelo NPC.
	Confirm         bool       `json:"confirm,omitempty"`
	Stealth         bool       `json:"stealth,omitempty"`
	Search          string     `json:"search,omitempty"`
	GrabResistance  string     `json:"grabResistance,omitempty"`
	ReleaseEffectID *uuid.UUID `json:"releaseEffectId,omitempty"`
	// ActorID is the acting character's sheet UUID — the same ID the board piece carries
	// as CharacterID. It is NOT the player UUID: one person drives several characters (the
	// master drives every NPC), so the actor has to be named explicitly. The server still
	// checks that the authenticated player owns that character.
	ActorID   uuid.UUID            `json:"actorId"`
	ReactToID uuid.UUID            `json:"reactToId,omitempty"`
	TargetID  []uuid.UUID          `json:"targetId,omitempty"`
	Skills    []ActionSkillPayload `json:"skills,omitempty"`
	Speed     *ActionSpeedPayload  `json:"speed,omitempty"`
	Feint     *RollCheckPayload    `json:"feint,omitempty"`
	Move      *MovePayload         `json:"move,omitempty"`
	Attack    *AttackPayload       `json:"attack,omitempty"`
	Defense   *DefensePayload      `json:"defense,omitempty"`
	Dodge     *DodgePayload        `json:"dodge,omitempty"`
	Interact  *InteractPayload     `json:"interact,omitempty"`
	// ReactionKind names what the target chose to do, and it is MANDATORY on a reaction. The
	// server never infers the cost from the shape of what arrived — the three escapes are
	// shape-identical and priced differently. Empty on a plain action.
	ReactionKind string        `json:"reactionKind,omitempty"`
	Repel        *RepelPayload `json:"repel,omitempty"`
	// Chain é a ordem da corrente de testes da ação (ausente = a ordem padrão: movimento →
	// testes → ataque → interação). A reação não manda ordem: os testes vêm antes dela.
	Chain []ChainStepPayload `json:"chain,omitempty"`
	// Tests são os testes da corrente (ação e reação), na ordem do toque.
	Tests []ChainTestPayload `json:"tests,omitempty"`
}

// ChainTestPayload leva o assunto e, se houver, o efeito a enfrentar (against)
// ou os pontos do golpe carregado (chargePoints).
type ChainTestPayload struct {
	skilltestwire.Subject
	Against      *uuid.UUID `json:"against,omitempty"`
	ChargePoints *int       `json:"chargePoints,omitempty"`
}

type RollCheckPayload struct {
	SkillName string `json:"skillName"`
}

// RepelPayload is the hardest reaction in the catalogue, shaped like the defense: a weapon and
// a test.
type RepelPayload struct {
	Weapon    *string          `json:"weapon,omitempty"`
	RollCheck RollCheckPayload `json:"rollCheck"`
}

type DodgePayload struct {
	Category  string            `json:"category"`
	RollCheck *RollCheckPayload `json:"rollCheck,omitempty"`
}

type AttackPayload struct {
	Grab   string            `json:"grab,omitempty"`
	Spread string            `json:"spread,omitempty"`
	Weapon *string           `json:"weapon,omitempty"`
	Hit    RollCheckPayload  `json:"hit"`
	Damage RollCheckPayload  `json:"damage"`
	Charge *RollCheckPayload `json:"charge,omitempty"`
}

type DefensePayload struct {
	Weapon    *string          `json:"weapon,omitempty"`
	RollCheck RollCheckPayload `json:"rollCheck"`
}

type InteractPayload struct {
	Kind string `json:"kind"` // "open" | "close" | "toggle" | "lockpick" | "examine"
}

type MovePayload struct {
	Forced   bool   `json:"forced,omitempty"`
	Category string `json:"category"`
	// From is IGNORED by buildAction (B6, spec §4.3 "B5, B6 e B10"): the server owns the
	// board, so the origin it checks against is the actor's own piece position, read off
	// room.go's r.pieceSlotOf at enqueue time — never this field. It stays on the wire only
	// so a client payload that still sends it decodes without error; nothing reads it.
	From [3]int `json:"from,omitempty"`
	// Position is the declared destination — [a, b, z], (a, b) = (col, row) square or (q, r)
	// axial hex, z not read by the server (see action.Move.From's own doc for the convention).
	Position [3]int            `json:"position"`
	Speed    *RollCheckPayload `json:"speed,omitempty"`
	Charge   *RollCheckPayload `json:"charge,omitempty"`
}

type ActionSpeedPayload struct {
	Bar       int               `json:"bar"`
	RollCheck *RollCheckPayload `json:"rollCheck,omitempty"`
}

type ActionSkillPayload struct {
	SkillName  string `json:"skillName"`
	Difficulty *int   `json:"difficulty,omitempty"`
}

// EditActionPayload is the master editing the open turn's action, or one of its reactions.
// Master only.
//
// Every section is optional and independent: send only what changes. A section that is
// present REPLACES its list wholesale — partial list merging would need a per-entry identity
// the wire does not have.
type EditActionPayload struct {
	HitSkill      *string `json:"hitSkill,omitempty"`
	VetoRestraint *bool   `json:"vetoRestraint,omitempty"`
	// ActionID names the target. Omitted or zero means the turn's own action.
	ActionID   uuid.UUID              `json:"actionId,omitempty"`
	Conditions []ConditionEditPayload `json:"conditions,omitempty"`
	Skills     *[]ActionSkillPayload  `json:"skills,omitempty"`
	TargetIDs  *[]uuid.UUID           `json:"targetIds,omitempty"`
	// Recusa a edição antiga da perícia do dano sem aplicar o restante do comando.
	DamageSkill *string `json:"damageSkill,omitempty"`
	// EscapeLanding is where the master puts the piece of the escape named by ActionID IF it
	// fails (front-combat-phases.md §6A.5, B13) — the engine has no rule for where a failed
	// escape ends up. Absent = untouched. It is its own section, independent of the others:
	// it edits no roll, and a payload may carry it alone.
	EscapeLanding *EscapeLandingPayload `json:"escapeLanding,omitempty"`
}

// EscapeLandingPayload is edit_action's escapeLanding. A null Position clears the choice: a
// failed escape goes back to staying where it stood.
type EscapeLandingPayload struct {
	Position *[3]int `json:"position"`
}

// ConditionEditPayload changes how one test is read. Field and skillName are alternatives:
// one names a fixed check on the action, the other names an entry of skills.
type ConditionEditPayload struct {
	Field       string `json:"field,omitempty"`
	SkillName   string `json:"skillName,omitempty"`
	Bias        int    `json:"bias,omitempty"`
	Modifier    int    `json:"modifier,omitempty"`
	Description string `json:"description,omitempty"`
}

// TurnOpenedPayload announces whose turn it is AND, since B2 (design spec §4.2), what that
// turn's action publicly is — projected PER RECIPIENT, not broadcast: the master gets
// actionwire.Full (every number), everyone else — the owner included — gets
// actionwire.Opened, after service.ProjectAction's own deny-list (feint/trigger hidden from a
// third party while the turn is open, closed reactions' label demoted) already ran. That is
// why this now travels through dispatchPerPlayer, on the DIRECT lane, one payload built per
// recipient, and not through r.broadcast.
//
// ActionID is the SAME id action_enqueued gave back to whoever enqueued and action_queued
// gave the master. It is what ties the three messages together, and it is not decoration:
// actorId alone is ambiguous the moment one character has two actions waiting, and then
// nothing on the wire says which of them just opened.
//
// ⚠️ Moving to the direct lane is not just "add a field": turn_closed had to move there WITH
// it, in the SAME call chain, or the two could arrive out of order — see broadcastTurnClosed's
// own doc for why, and the design spec's own ⚠️ in §4.2.
//
// Para quem não percebe um ator Escondido, a mensagem é reduzida: actorId, actionId e action
// saem (omitzero) e actorHidden vem true. Nas mensagens normais os três estão sempre lá.
type TurnOpenedPayload struct {
	ReactionOptions *[]ReactionOptionPayload `json:"reactionOptions,omitempty"`
	TurnID          uuid.UUID                `json:"turnId"`
	ActorID         uuid.UUID                `json:"actorId,omitzero"`
	ActionID        uuid.UUID                `json:"actionId,omitzero"`
	ActionType      string                   `json:"actionType"`
	Action          actionwire.Action        `json:"action,omitzero"`
	ActorHidden     bool                     `json:"actorHidden,omitempty"`
}

type RoundClosedPayload struct {
	RoundMode string `json:"roundMode"`
}

// ReactionAttachedPayload answers an accepted attach_reaction. It goes to whoever reacted —
// the only one who did not otherwise learn the reaction's ID, which open_reaction and the
// reconnect's ownReactions key on — and to the master, because ConsumedActionIDs is the news
// that a pending action left the queue, and the queue is theirs. The same message, not two
// shapes for one fact (game-server.instructions.md, "fewer event types"). The table hears
// nothing: that someone reacted is not table news until the master opens it.
//
// ConsumedActionIDs is ALWAYS a list ([] on a free reaction): the client reconciles its
// declared actions against it, and "absent" would be one more case to read.
type ReactionAttachedPayload struct {
	ReactToID         uuid.UUID   `json:"reactToId,omitzero"`
	TurnID            uuid.UUID   `json:"turnId"`
	ReactionID        uuid.UUID   `json:"reactionId"`
	ActorID           uuid.UUID   `json:"actorId"`
	ConsumedActionIDs []uuid.UUID `json:"consumedActionIds"`
	// Chain é a corrente como o dono a declarou (skilltestwire.DeclaredChain); ausente sem
	// corrente.
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// ReactionOpenedPayload announces who narrates next, and with what (Phase 7, item 1). Reaction
// is the opened reaction cut for THIS recipient by the very rule turn_opened.action uses
// (turnActionWireLocked): the master gets it whole (Full); everyone else — its own owner
// included — gets service.ProjectAction (closedDodge/closedEscape demoted, the Evasion entry
// and consumedActionIds stripped for a third party) at Opened, with move.position passing the
// reactor's piece's fog gate. Projected, so it travels on the DIRECT lane (dispatchPerPlayer),
// and the master's resolution_updated that follows is sent after it by the same goroutine.
//
// Reator Escondido para o leitor: reactionId e reaction saem e actorHidden vem true.
type ReactionOpenedPayload struct {
	TurnID      uuid.UUID         `json:"turnId"`
	ReactionID  uuid.UUID         `json:"reactionId,omitzero"`
	Reaction    actionwire.Action `json:"reaction,omitzero"`
	ActorHidden bool              `json:"actorHidden,omitempty"`
}

// TurnClosedPayload announces that the baton was put down. Same message for the whole table —
// nothing here is projected — but it travels on the DIRECT per-client lane (dispatchPerPlayer),
// not r.broadcast, since B2 (design spec §4.2): the very next thing the table hears is
// turn_opened, which IS projected and therefore has to be on that lane, and the two have to
// stay in the order they were sent in. Putting turn_closed on the direct lane too, from the
// SAME goroutine, is what makes that order a guarantee rather than a usual case — a fast
// direct-lane message can no longer overtake a turn_closed still waiting on r.broadcast's
// Run() goroutine to pick it up. The numbers still travel separately, in the projected
// resolution_updated that follows.
type TurnClosedPayload struct {
	TurnID uuid.UUID `json:"turnId"`
}

// CharacterHpChangedPayload is one character's health bar after something moved it.
//
// A mesma projeção das barras vale para a variação de Vida. Mestre e dono
// recebem sempre. Um terceiro precisa da permissão e da visão no envio.
//
// The same message covers a manual HP adjustment and a return from Dead, including
// changes outside combat.
//
// This is the applied number, not a projection: resolution_updated carries the dry run, and
// only the close writes it to the sheet. HP is what the sheet holds now; MaxHP is the bar's
// own maximum, so a client can draw the bar without a REST round trip; HPChange is what took
// it there, with the natural sign (HP now minus HP before): -16 for a loss, +45 for a return
// from Dead. It is what an event list needs to say "-16" without diffing two snapshots.
type CharacterHpChangedPayload struct {
	CharacterID uuid.UUID `json:"characterId"`
	HP          int       `json:"hp"`
	MaxHP       int       `json:"maxHp"`
	HPChange    int       `json:"hpChange"`
}

// ActionEditedPayload confirms the edit to the MASTER. It carries no numbers — the recomputed
// resolution travels in the resolution_updated that follows, projected like every other. An
// edit on a QUEUED action has no turn: TurnID is the zero UUID, and what follows is the
// action_queued that re-describes that action (and bars_updated) instead of a resolution.
type ActionEditedPayload struct {
	TurnID   uuid.UUID `json:"turnId"`
	ActionID uuid.UUID `json:"actionId"`
}

// CloseTurnRefusedPayload is the confirmation dialog's content, computed by the server.
//
// Master-only, because it names reactions the table has not been shown yet. The front draws
// the dialog from this; the back is what decides the dialog is needed, which is why the
// criterion is verifiable with no front at all.
type CloseTurnRefusedPayload struct {
	TurnID           uuid.UUID                `json:"turnId"`
	PendingReactions []PendingReactionPayload `json:"pendingReactions"`
}

// BarsUpdatedPayload is the two clocks as ONE recipient may see them.
//
// It is PROJECTED per recipient (spec 2026-11-04 D1): pending actions and every unopened die
// are the master's secret. The master gets the whole live view — provisional prices, the
// projected order, every character's pending and deferred speeds. A player — for every
// character, their own included — gets only what the master has already opened: the frozen
// prices, the public speeds, an empty order. The master-only fields are OMITTED for a player
// (Order, which every client reads, is the exception: always present, `[]` for a player).
//
// Order carries who acts next and on which bar — and NOTHING that identifies the action
// itself. No action ID, no weapon, no target, no skill.
type BarsUpdatedPayload struct {
	// Seq orders the snapshots. A client keeps the highest it has applied and DISCARDS
	// anything lower — through reconnects too, because match_full_state.bars carries the
	// current value.
	//
	// It is assigned under r.mu at the instant the snapshot is taken, rises by one per
	// snapshot, and is the SAME on the master's copy and on every player's copy of one
	// snapshot.
	Seq uint64 `json:"seq"`
	// Prices maps a bar name to its frozen round price. A bar that has not priced is absent.
	Prices map[string]int `json:"prices"`
	// ProvisionalPrices (master only) maps a bar that has NOT frozen yet to the price it would
	// freeze at now. Race only; absent when every bar with work has frozen.
	ProvisionalPrices map[string]int `json:"provisionalPrices,omitempty"`
	// Characters is every character's standing on both bars, sorted by characterId.
	Characters []CharacterBarsPayload `json:"characters"`
	// Order (master only — always `[]` for a player) is the projection of who acts next,
	// highest key first.
	Order []BarSlotPayload `json:"order"`
	// RoundTurns is how many turns opened in the current round. Zero = nothing happened yet,
	// and the round cannot be ended (open_next_action refuses: no turn opened in this round yet).
	RoundTurns int `json:"roundTurns"`
}

type CharacterBarsPayload struct {
	CharacterID uuid.UUID `json:"characterId"`
	// ActionCarry and MoveCarry are what crossed from the previous round, credit or debt.
	ActionCarry float64 `json:"actionCarry"`
	MoveCarry   float64 `json:"moveCarry"`
	// ActionBalance and MoveBalance are the LIVE balance on each clock: the carry charged with
	// the speeds this recipient may see (acted + pending for the master, public only for a
	// player) against the price (frozen, or provisional for the master). No price → the
	// carry. Fractional: the average behind them rarely divides evenly.
	ActionBalance float64 `json:"actionBalance"`
	MoveBalance   float64 `json:"moveBalance"`
	// ActionSpeeds and MoveSpeeds are the speeds that acted this round, in order — every one
	// for the master, only the public ones (their action or reaction opened) for a player.
	// Never null.
	ActionSpeeds []int `json:"actionSpeeds"`
	MoveSpeeds   []int `json:"moveSpeeds"`
	// PendingActionSpeeds/PendingMoveSpeeds (master only) are the queued speeds that open this
	// round, in projected order; DeferredActionSpeeds/DeferredMoveSpeeds (master only) the
	// queued ones that do not fit it. Omitted when empty — always, for a player.
	PendingActionSpeeds  []int `json:"pendingActionSpeeds,omitempty"`
	PendingMoveSpeeds    []int `json:"pendingMoveSpeeds,omitempty"`
	DeferredActionSpeeds []int `json:"deferredActionSpeeds,omitempty"`
	DeferredMoveSpeeds   []int `json:"deferredMoveSpeeds,omitempty"`
}

// BarSlotPayload is one slot of the general bar: who acts, which clocks it charges, and where
// in the round it lands. A combined action reports both bars and a single key — the one from
// its slower half.
type BarSlotPayload struct {
	ActorID uuid.UUID `json:"actorId"`
	Bars    []string  `json:"bars"`
	Key     float64   `json:"key"`
}

// ResolutionUpdatedPayload is one recipient's view of a turn's current resolution.
//
// It is a SLICE of service.TurnResolution, not the whole thing: it carries the mechanics and
// the projection, and nothing that would let a client reconstruct state it is not entitled
// to. While the turn is open the calculation still belongs to the master alone; once it is
// settled (IsSettled), room.go's publishResolution projects a copy per recipient via
// service.ProjectResolution — master, owner, everyone else. PendingReactions is the one field
// that stays master-only regardless: it is the master's own to-do list, not table state.
//
// The turn applies its projected damage on close. A manual HP adjustment updates this preview.
type ResolutionUpdatedPayload struct {
	FeintActionID  uuid.UUID                `json:"feintActionId,omitzero"`
	Counterattacks []CounterattackPayload   `json:"counterattacks,omitempty"`
	Return         *ReturnResultPayload     `json:"return,omitempty"`
	TurnID         uuid.UUID                `json:"turnId"`
	IsSettled      bool                     `json:"isSettled"`
	Action         RollResultPayload        `json:"action"`
	Targets        []CharacterResultPayload `json:"targets"`
	// PendingReactions is every reaction attached and not yet opened (the seated default and a
	// "nothing" included) — master-only, like the rest of this payload. An unopened reaction IS in the calculation (Targets[].Reaction,
	// opened false, after every opened one); this list is the master's to-do list of who can
	// still get the floor, which is how they choose the ORDER — the power opening carries.
	PendingReactions []PendingReactionPayload `json:"pendingReactions,omitempty"`
	// Errors is every engine fault hit while computing this resolution — a target the engine
	// could not classify, a character on the board whose sheet it was not handed. Absent on a
	// clean resolution, which is the normal case, so its presence is the signal.
	//
	// MASTER-ONLY, like PendingReactions and for a related reason: service.ProjectResolution
	// strips it for every other recipient. It is diagnostics about the engine rather than a
	// fact about the fiction, and the master is the only person who can do anything about one.
	//
	// It is NOT an error MESSAGE: a fault here does not mean the operation failed. The turn
	// resolved, these numbers are real, and one part of the collision is missing from them.
	Errors []ResolutionErrorPayload `json:"errors,omitempty"`
	// DamageSkill identifica o dano comum (Force) ou o esmagamento (Grab).
	DamageSkill string `json:"damageSkill,omitempty"`
	// Conditions is every master condition in force on the open turn — what the master's
	// editor shows after a reload. MASTER-ONLY and OPEN-TURN-ONLY: service.ProjectResolution
	// strips it for anyone else, and the resolver does not fill it once the turn is settled.
	// Absent = nothing edited.
	Conditions []ConditionPayload `json:"conditions,omitempty"`
	// Resultado por parede na ordem dos alvos. Na prévia, só o mestre.
	// Na liquidação, porta ainda desconhecida recebe resultado de parede.
	Walls []WallResultPayload `json:"walls,omitempty"`
	// HiddenTargetsHit é quantos golpes acertaram um alvo Escondido que este destinatário não
	// percebe — só o número: nenhum id, valor, reação ou posição, e o alvo segue fora de Targets
	// e de targetId. O front lê "Desconhecido 1..N" a partir daqui (dono do produto, D2). Ausente
	// = nenhum; o mestre e o dono do alvo nunca o recebem (percebem o alvo, veem o resultado).
	HiddenTargetsHit int `json:"hiddenTargetsHit,omitempty"`
}

// ConditionPayload is one master condition in force — the shape of an edit_action conditions
// entry plus the action it lives on. ActionID is always the real ID (the turn's own action
// included, never zero). Field and SkillName are alternatives.
type ConditionPayload struct {
	ActionID    uuid.UUID `json:"actionId"`
	Field       string    `json:"field,omitempty"`
	SkillName   string    `json:"skillName,omitempty"`
	Bias        int       `json:"bias"`
	Modifier    int       `json:"modifier"`
	Description string    `json:"description,omitempty"`
}

// ResolutionErrorPayload is one engine fault, as the master's client reads it. Kind is the
// stable discriminator; Detail is prose for a human and must never be parsed.
type ResolutionErrorPayload struct {
	Subject uuid.UUID `json:"subject"`
	Kind    string    `json:"kind"`
	Detail  string    `json:"detail,omitempty"`
}

// PendingReactionPayload is one attached-but-not-yet-opened reaction, as the master needs to
// choose among them: who answered, with what, and the ID open_reaction expects back.
type PendingReactionPayload struct {
	ReactToID  uuid.UUID `json:"reactToId,omitzero"`
	ReactionID uuid.UUID `json:"reactionId"`
	ActorID    uuid.UUID `json:"actorId"`
	Kind       string    `json:"kind"`
	// Arrival is the order the reaction was attached in this turn (1 = first).
	Arrival int `json:"arrival"`
	// Speed is the reaction's action-speed key; absent when it rolls none (dodge, nothing).
	Speed *int `json:"speed,omitempty"`
	// SystemBias is the disadvantage the engine itself put on the reaction's speeds (-1 when it
	// swapped out a queued action or the reactor cancelled earlier this round); absent = none.
	SystemBias int `json:"systemBias,omitempty"`
	// Seated is true for the default reaction the engine seated for a target that has not
	// answered yet; absent once the target answered (a "default" they declared included).
	Seated bool `json:"seated,omitempty"`
}

// WallResultPayload is what the turn did to one wall. Attack: the blow's effective damage and
// the wall as the close will leave it (hp, destroyed) — indestructible walls (maxHp 0) take
// none. Interact: the wall as the open left it, or failure ("locked", "noRoll",
// "notApplicable") when nothing changed.
type WallResultPayload struct {
	WallID          string `json:"wallId"`
	Kind            string `json:"kind"`
	EffectiveDamage int    `json:"effectiveDamage"`
	HP              int    `json:"hp"`
	MaxHP           int    `json:"maxHp"`
	Destroyed       bool   `json:"destroyed"`
	Open            bool   `json:"open"`
	Failure         string `json:"failure,omitempty"`
}

// RollResultPayload is one test as the master reads it. The individual dice travel because
// a critical is the combination, not the sum.
type RollResultPayload struct {
	SkillName  string `json:"skillName"`
	SkillValue int    `json:"skillValue"`
	DiceRolled []int  `json:"diceRolled"`
	// Total falta quando o acerto levou uma penalidade cuja CD este jogador não vê; margin também.
	Total             *int `json:"total,omitempty"`
	IsCritical        bool `json:"isCritical"`
	IsCriticalFailure bool `json:"isCriticalFailure"`
	Margin            *int `json:"margin,omitempty"`
	// AutoFailed: um efeito de status fez o teste falhar sem rolar (Total 0, sem dados).
	AutoFailed bool `json:"autoFailed,omitempty"`
}

// ReactionResultPayload is what one target answered with, as the master reads it.
//
// The rung and the difference travel because they are the master's whole decision surface on a
// repel: whether to let the attack continue past it, and how big the reserve it just created
// was. The individual dice do not — the reaction's own roll is a field-visibility question, and
// per-recipient projection is Phase 5.
type ReactionResultPayload struct {
	Kind string `json:"kind"`
	// Total falta quando a reação levou uma penalidade cuja CD este jogador não vê (dodgeTotal
	// também). Nesse caso, ou sem o total do acerto, margin, difference e o que um repelir rendeu
	// (payouts) também faltam; o degrau fica.
	Total *int `json:"total,omitempty"`
	// ReactionID is the attached reaction's own ID — what a later open_reaction must send
	// back as OpenReactionPayload.ReactionID. Without this, the master has no legitimate way
	// to learn the server-generated ID a reaction was assigned: attach_reaction's ack carries
	// TargetID and ReactionKind but never named the reaction itself before this field existed.
	ReactionID uuid.UUID `json:"reactionId"`
	// Rung, Margin and Difference are the zero value outside a repel — every other kind
	// reads against a flat CD, not the ladder, so there is no rung to report.
	Rung       string `json:"rung,omitempty"`
	Margin     int    `json:"margin,omitempty"`
	Difference int    `json:"difference,omitempty"`
	// StopsAttack is this reaction's OWN contribution — the repel matched or beat the hit —
	// not whether an earlier target's repel already stopped the chain
	// before it reached this one (that is CharacterResultPayload's concern, not this
	// reaction's).
	StopsAttack bool `json:"stopsAttack"`
	// SystemBias: see PendingReactionPayload.SystemBias.
	SystemBias int `json:"systemBias,omitempty"`
	// Opened is whether the master gave this reaction the floor. An unopened reaction is in
	// the calculation all the same — it collides after every opened one — and is still listed
	// in pendingReactions.
	Opened bool `json:"opened"`
}

// CharacterResultPayload is what one attack did to one target.
type CharacterResultPayload struct {
	HitTotal *int                   `json:"hitTotal,omitempty"`
	Grab     *skilltestwire.Grab    `json:"grab,omitempty"`
	Returned *ReturnedDamagePayload `json:"returned,omitempty"`
	TargetID uuid.UUID              `json:"targetId"`
	// Avoided is true when the blow did not land at all, by any means: a dodge, an escape,
	// a parry, or a repel that stopped it. It replaces the old "dodged" wire name, which
	// told the same lie at the wire that Task 10 removed from the domain — a client reading
	// dodged: true for a repel that stopped the attack was misled about what happened. Safe
	// to rename now: there is no front-end consumer yet (grepped both repos; the only other
	// reader was this package's own e2e test, updated alongside this field).
	Avoided bool `json:"avoided"`
	// AttackStopped is true when an EARLIER parry in the chain had already stopped the blow
	// by the time it reached this target (avoided is then true too). It lets a client tell
	// "dodged" from "the blow was already stopped" when this target's reaction was nothing.
	AttackStopped   bool `json:"attackStopped,omitempty"`
	Defended        bool `json:"defended"`
	DodgeTotal      *int `json:"dodgeTotal,omitempty"` // falta com reaction.total
	DefenseTotal    int  `json:"defenseTotal"`
	RawDamage       int  `json:"rawDamage"`
	DefenseApplied  int  `json:"defenseApplied"`
	ProjectedDamage int  `json:"projectedDamage"`
	// CriticalDamage: o acerto crítico dobrou o dano final deste alvo. Segue a visibilidade
	// do projectedDamage — é um fato sobre o dano.
	CriticalDamage bool `json:"criticalDamage,omitempty"`
	// Dies: aplicado este dano, o alvo morreria. Só o mestre recebe (service.ProjectResolution
	// zera para os demais); a mesa fica sabendo pelo status dead, através da névoa.
	Dies bool `json:"dies,omitempty"`
	// Reaction is what this target answered with, opened or not — the default reaction the
	// engine seated for a target that never answered included. nil only when the turn holds
	// no reaction for this target.
	Reaction *ReactionResultPayload `json:"reaction,omitempty"`
	// Payouts is what this target's own reaction EARNED — a repel's bonus or penalty, a
	// closed dodge's reserve. Absent when the reaction earned nothing, which is most of them.
	//
	// It is subject to service.ProjectResolution's deny-list, which withholds it on exactly
	// one condition: the reaction's LABEL was demoted. The closed dodge's reserve is the
	// other half of that same secret — the size of the dodge that was not spent says how much
	// Evasion was folded in — so it leaves with the label. A repel is never demoted, and
	// reacoes.md is explicit that what it leaves behind is public: "a penalidade de quem
	// aparou vale contra todo mundo — qualquer um pode aproveitar". Anyone who may exploit it
	// has to be able to read it, which is what this field is for; deriving it by algebra off
	// Ladder.Difference is the reconstruction ReactionTotal already exists to spare a client.
	Payouts []ModifierPayload `json:"payouts,omitempty"`
	// Escape is how an escape came out — nil for every reaction that does not displace. It
	// follows the rest of the resolution: master-only while the turn is open, projected to
	// everyone once it is settled (the numbers are public then).
	Escape *EscapeResultPayload `json:"escape,omitempty"`
	// Stun é o teste de Tenacidade contra o dano final (E10): ausente sem dano final. Turno
	// aberto, só o mestre; liquidado, o mestre com o outcome e o jogador que lê o teste com a
	// forma cortada (total no lugar do outcome); ausente no liquidado de um alvo que morreu.
	Stun *StunPayload `json:"stun,omitempty"`
}

// ReturnedDamagePayload detalha o dano que este alvo devolveu ao atacante.
type ReturnedDamagePayload struct {
	Raw          int                    `json:"raw"`
	Defense      *skilltestwire.Outcome `json:"defense,omitempty"`
	DefenseTotal *int                   `json:"defenseTotal,omitempty"`
	Final        int                    `json:"final"`
}

// ReturnResultPayload reúne o dano líquido de todas as devoluções do turno.
type ReturnResultPayload struct {
	ActorID uuid.UUID    `json:"actorId"`
	Final   int          `json:"final"`
	Dies    bool         `json:"dies,omitempty"`
	Stun    *StunPayload `json:"stun,omitempty"`
}

func returnedDamagePayloadOf(d *service.ReturnedDamage, isMaster bool) *ReturnedDamagePayload {
	if d == nil {
		return nil
	}
	p := &ReturnedDamagePayload{Raw: d.Raw, Final: d.Final}
	if isMaster {
		p.Defense = skilltestwire.OutcomeOf(&d.Defense)
	} else {
		total := d.Defense.Total
		p.DefenseTotal = &total
	}
	return p
}

// StunPayload é service.StunOutcome no fio: Outcome só ao mestre, Total só ao jogador.
type StunPayload struct {
	Outcome     *skilltestwire.Outcome `json:"outcome,omitempty"`
	Total       *int                   `json:"total,omitempty"`
	FinalDamage int                    `json:"finalDamage"`
	Failed      bool                   `json:"failed"`
	Points      int                    `json:"points,omitempty"`
}

// stunPayloadOf é a forma do mestre (nil sem teste).
func stunPayloadOf(st *service.StunOutcome) *StunPayload {
	if st == nil {
		return nil
	}
	roll := st.Roll
	return &StunPayload{Outcome: skilltestwire.OutcomeOf(&roll), FinalDamage: st.FinalDamage, Failed: st.Failed, Points: st.Points}
}

// playerStunPayloadOf é a forma cortada do jogador: o total, sem o resto da rolagem.
func playerStunPayloadOf(st *service.StunOutcome) *StunPayload {
	if st == nil {
		return nil
	}
	total := st.Roll.Total
	return &StunPayload{Total: &total, FinalDamage: st.FinalDamage, Failed: st.Failed, Points: st.Points}
}

// EscapeResultPayload is service.EscapeResult on the wire. An escape clears its test only if
// the movement AND the dodge both beat the attacker's hit (front-combat-phases.md §6A.5, B13).
//
// AwaitsMaster is derived here, not in the domain: the escape failed and the master has not
// said where the piece lands, so at the close it would stay where it stood. On a settled
// resolution it reads "it stayed". Landing is the master's choice, present only while the
// escape FAILS — an escape that passes goes to its own slot, whatever was chosen.
type EscapeResultPayload struct {
	Escaped      bool    `json:"escaped"`
	MovePassed   bool    `json:"movePassed"`
	DodgePassed  bool    `json:"dodgePassed"`
	AwaitsMaster bool    `json:"awaitsMaster"`
	Landing      *[3]int `json:"landing,omitempty"`
}

// ModifierPayload is one accumulated bonus or penalty a reaction wrote into its character's
// ledger. It mirrors match.Modifier field for field, with the Scope flattened: match.Scope
// keeps kind and id private, so it travels through Kind()/ID() exactly as the persisted
// record does (see modifierRecord in resolution_record.go).
//
// Amount and Bias are different currencies and never substitute for each other: Amount is a
// flat adjustment to a total; Bias is advantage/disadvantage on the dice (−1/0/+1), a change
// in HOW the roll is read, not a number that can be added to it.
type ModifierPayload struct {
	Amount int `json:"amount"`
	Bias   int `json:"bias"`
	// Applies is which dimension this moves: "action_speed" or "dodge". The system has more
	// than one kind of reserve and they are not interchangeable.
	Applies string `json:"applies"`
	// Source is "system" or "master".
	Source string `json:"source"`
	// AgainstKind is "anyone", "only" or "all_but", and it is the whole point of a payout:
	// it says WHO may count it. AgainstID names the one character "only"/"all_but" turn on,
	// and is the zero UUID for "anyone" — which is what that case already means, not a hole.
	AgainstKind string    `json:"againstKind"`
	AgainstID   uuid.UUID `json:"againstId"`
	// ExpiresAt is "end_of_turn", "next_own_act" or "end_of_round" ("next_turn" só em turnos
	// gravados antes de 2026-12-19).
	ExpiresAt string `json:"expiresAt"`
	Reason    string `json:"reason,omitempty"`
}

// A prévia e a reconexão do mestre levam a Defesa completa. Ao liquidar, a
// sala usa resolutionPayloadFor para dar a cada jogador só o total dela.
func newResolutionUpdatedPayload(turnID uuid.UUID, res *service.TurnResolution) ResolutionUpdatedPayload {
	return resolutionPayloadFor(turnID, res, true)
}

func resolutionPayloadFor(turnID uuid.UUID, res *service.TurnResolution, isMaster bool) ResolutionUpdatedPayload {
	p := ResolutionUpdatedPayload{TurnID: turnID, Targets: []CharacterResultPayload{}}
	if res == nil {
		return p
	}
	p.IsSettled = res.IsSettled
	p.FeintActionID = res.FeintActionID
	p.Return = returnPayloadOf(res.Return)
	p.Action = RollResultPayload{
		SkillName:         res.ActionResult.SkillName,
		SkillValue:        res.ActionResult.SkillValue,
		DiceRolled:        res.ActionResult.DiceRolled,
		Total:             visibleTotal(res.ActionResult.Total, res.HitTotalHidden),
		IsCritical:        res.ActionResult.IsCritical,
		IsCriticalFailure: res.ActionResult.IsCriticalFailure,
		Margin:            res.ActionResult.Margin,
		AutoFailed:        res.ActionResult.AutoFailed,
	}
	for _, cr := range res.CharacterResults {
		target := characterPayloadOf(cr, isMaster)
		target.HitTotal = res.TargetHitTotal(cr)
		p.Targets = append(p.Targets, target)
	}
	for _, strike := range res.Counterattacks {
		result := characterPayloadOf(strike.Result, isMaster)
		result.HitTotal = visibleTotal(strike.Result.Hit.Total, strike.HitTotalHidden)
		p.Counterattacks = append(p.Counterattacks, CounterattackPayload{ActionID: strike.ActionID, ActorID: strike.ActorID, Result: result, Return: returnPayloadOf(strike.Return)})
	}
	for _, pr := range res.PendingReactions {
		p.PendingReactions = append(p.PendingReactions, PendingReactionPayload{
			ReactToID: pr.ReactToID, ReactionID: pr.ReactionID,
			ActorID:    pr.ActorID,
			Kind:       pr.Kind,
			Arrival:    pr.Arrival,
			Speed:      pr.Speed,
			SystemBias: pr.SystemBias,
			Seated:     pr.Seated,
		})
	}
	for _, wr := range res.WallResults {
		p.Walls = append(p.Walls, WallResultPayload{
			WallID:          wr.UpdatedWall.ID,
			Kind:            string(wr.Kind),
			EffectiveDamage: wr.EffectiveDamage,
			HP:              wr.UpdatedWall.HP,
			MaxHP:           wr.UpdatedWall.MaxHP,
			Destroyed:       wr.UpdatedWall.Destroyed,
			Open:            wr.UpdatedWall.Open,
			Failure:         wr.Failure,
		})
	}
	for _, e := range res.Errors {
		p.Errors = append(p.Errors, ResolutionErrorPayload{
			Subject: e.Subject,
			Kind:    string(e.Kind),
			Detail:  e.Detail,
		})
	}
	p.DamageSkill = res.DamageSkill
	p.Conditions = conditionPayloadsOf(res.Conditions)
	p.HiddenTargetsHit = res.HiddenTargetsHit
	return p
}

// visibleTotal é um total no fio; nil = a projeção o tirou deste leitor.
func visibleTotal(total int, hidden bool) *int {
	if hidden {
		return nil
	}
	return &total
}

func conditionPayloadsOf(cs []service.CheckCondition) []ConditionPayload {
	var out []ConditionPayload
	for _, c := range cs {
		out = append(out, ConditionPayload{
			ActionID: c.ActionID, Field: c.Field, SkillName: c.SkillName,
			Bias: c.Condition.Bias, Modifier: c.Condition.Modifier, Description: c.Condition.Description,
		})
	}
	return out
}

// escapeResultPayloadOf projects an escape's verdict; nil outside the escapes.
func escapeResultPayloadOf(e *service.EscapeResult) *EscapeResultPayload {
	if e == nil {
		return nil
	}
	p := &EscapeResultPayload{
		Escaped:      e.Escaped,
		MovePassed:   e.MovePassed,
		DodgePassed:  e.DodgePassed,
		AwaitsMaster: !e.Escaped && e.Landing == nil,
	}
	if e.Landing != nil {
		pos := *e.Landing
		p.Landing = &pos
	}
	return p
}

// reactionResultPayloadOf projects what one target answered with — opened or not, the default
// reaction the engine seated included. It returns nil only when ReactionKind is empty: the
// turn held no reaction for this target at all.
//
// Total and StopsAttack are read straight off CharacterResult, not recomputed here: both are
// domain facts service.resolveCharacterStep already derived (ReactionTotal, ReactionStopsAttack)
// and this payload's job is to project them, not to re-derive them from Ladder.Rung or
// reconstruct them by algebra off Hit.Total. Re-deriving them here previously duplicated rules
// that live in resolveRepel and ClimbLadder — correct only as long as nobody changed either
// without remembering this file too. Do NOT reintroduce that coupling.
func reactionResultPayloadOf(cr service.CharacterResult) *ReactionResultPayload {
	if cr.ReactionKind == "" {
		return nil
	}
	return &ReactionResultPayload{
		Kind:        cr.ReactionKind,
		Total:       visibleTotal(cr.ReactionTotal, cr.ReactionTotalHidden),
		ReactionID:  cr.ReactionID,
		Rung:        string(cr.Ladder.Rung),
		Margin:      cr.Ladder.Margin,
		Difference:  cr.Ladder.Difference,
		StopsAttack: cr.ReactionStopsAttack,
		SystemBias:  cr.ReactionSystemBias,
		Opened:      cr.ReactionOpened,
	}
}

// MatchFullStatePayload is everything about the COMBAT that map_full_state does not carry.
//
// Projected per recipient, by the same two axes as everything else: Resolution is the open
// turn's, therefore master-only by the TIME axis, and PendingReactions travel inside it.
type MatchFullStatePayload struct {
	FeintGuards     []FeintGuardPayload     `json:"feintGuards,omitempty"`
	ReactionOptions []ReactionOptionPayload `json:"reactionOptions"`
	// Scene is the WHOLE scene_changed payload, for the same reason Bars is the whole
	// bars_updated one: three values under two different sets of names, in one protocol, would
	// be a second shape to keep in sync with the first. Being a pointer also makes "no active
	// scene" expressible, which three flat zero-valued fields could not say.
	Scene     *SceneChangedPayload `json:"scene,omitempty"`
	RoundMode string               `json:"roundMode"`
	// Clock é o relógio da história, no mesmo formato do clock_changed; ausente só antes de
	// existir sessão. storyAt null = horário não definido (o mestre recebe o diálogo).
	Clock *ClockPayload `json:"clock,omitempty"`
	// DyingWarning é o dying_warning de agora, só ao mestre, enquanto o relógio está parado antes
	// de uma morte (fase 3, PR 2); ausente fora disso.
	DyingWarning *DyingWarningPayload `json:"dyingWarning,omitempty"`
	// PassiveValue is the dice set's base value — what a passive test reads instead of rolling
	// (11 on 2D10, 10 on D20; MatchRules.PassiveValue). The master's editor names it when it says
	// a bias makes a passive test roll against it. A rule of the match, so it travels with the
	// rest of the match state; absent before the session exists.
	PassiveValue int `json:"passiveValue,omitempty"`
	// Bars is the WHOLE bars_updated payload, reused rather than re-shaped: a second bar
	// format would be a second thing to keep in sync with the first. Projected like it, too —
	// the master's view for the master, the player view for everyone else.
	//
	// ⚠️ Its Seq is the CURRENT counter, NOT a new one. The client keeps the highest seq it
	// applied and discards anything lower; stamping a fresh number here would reset that guard
	// across a reconnect, and the first late bars_updated to arrive afterwards would be applied
	// on top of newer state.
	Bars BarsUpdatedPayload `json:"bars"`
	// OpenTurn is nil when the master is sitting on "closed and nothing opened", which is a
	// state they are allowed to be in.
	OpenTurn *OpenTurnPayload `json:"openTurn,omitempty"`
	// Resolution is the open turn's, MASTER-ONLY. nil for everyone else, and nil for the
	// master too when no turn is open.
	// Também ausente enquanto a sala aplica a interação com uma porta secreta
	// sem revelação pública. O mestre recebe a prévia em resolution_updated.
	Resolution *ResolutionUpdatedPayload `json:"resolution,omitempty"`
	// Queue is everything still waiting for the master, in the queue's own insertion order —
	// one entry per pending action, in the SAME shape action_queued sends.
	//
	// MASTER-ONLY, exactly like Resolution above and for the same reason ActionQueuedPayload
	// is: the queue is secret (combat-engine.md § As barras são públicas), so a player who
	// learned what is pending would read the table's intentions off the wire. The public
	// half of the same fact is already here — Bars.Order carries the projected order with no
	// action identity in it.
	//
	// It exists because action_queued fires ONCE, at the instant of the enqueue, and a master
	// who was disconnected then never hears it again: the Room only closes when the last
	// client leaves, so the queue outlives a master who dropped while the players stayed. On
	// reconnect they were handed bars, scene, regime, open turn and resolution and not one
	// action ID — and pull_action takes an action ID, so every action already in the queue was
	// unreachable to them. An ID a client cannot learn is an operation a client cannot invoke.
	//
	// It reuses ActionQueuedPayload whole rather than re-shaping it, for the same reason Scene
	// and Bars reuse theirs: a second format for the same fact would be a second thing to keep
	// in sync with the first.
	Queue []ActionQueuedPayload `json:"queue,omitempty"`
	// OwnQueue is B12 (design spec §4.2): the reconnecting recipient's OWN queued actions —
	// the ones whose actor belongs to them (charToPlayer), in the queue's own insertion
	// order — at actionwire.Declaration. Nothing else about the queue is theirs to see: the
	// queue stays secret (Queue's own doc), so this is not a weaker Queue, it is a narrower
	// fact entirely — "what YOU are waiting on", never "what is pending".
	//
	// It exists because action_enqueued (the only thing that ever named one of these actions
	// to its owner) fires ONCE, at enqueue time, and a client that reconnects afterwards —
	// including the front's own five-attempt auto-reconnect — has no way to learn it again.
	// Without this field a reconnecting owner cannot tell "the server lost my draft" from "the
	// server has it and I should not resend" — resending would re-roll the dice
	// (EnqueueAction rolls on arrival), which is exactly what reconciliation must never do.
	//
	// A POINTER, and ALWAYS non-nil for a non-master: nil serializes to an ABSENT key
	// (`omitempty` on a nil pointer), `&[]OwnQueuedActionPayload{}` to a PRESENT, empty one
	// (`[]`). The master always gets nil (absent) — Queue is their surface, not this one — and
	// every other connected recipient always gets a non-nil pointer, even pointing at an empty
	// slice, so the front can tell "the server says you have nothing queued" apart from "an
	// older server that never sent this field at all". A bare (non-pointer) slice could not
	// make that distinction: encoding/json has no `omitempty` reading on "nil vs empty slice",
	// only on "nil vs non-nil".
	//
	// Reconciliation rule (contract, match-combat-ws.md): a declared action the client still
	// holds is KNOWN to the server iff its actionId is in OwnQueue OR equals
	// OpenTurn.ActionId — the two together are the complete set of "the server still has
	// this". Anything else is stale; the client discards it (with a warning) and returns the
	// draft to the user. The client NEVER re-sends it on its own — see this field's own outer
	// doc for why a resend is not the same declaration twice.
	OwnQueue *[]OwnQueuedActionPayload `json:"ownQueue,omitempty"`
	// OwnReactions are the open turn's reactions whose actor belongs to this recipient
	// (charToPlayer — the master through their NPCs), opened or not, in arrival order: what
	// reaction_attached told them live, for a client that reconnected after it. Opened says
	// whether the master already gave it the floor. ReactionKind is the TRUE kind — the owner
	// sees their own. ConsumedActionIDs are the queued actions it consumed: a declared action
	// named there was consumed, not lost (the contract's reconciliation rule). Absent when the
	// recipient has none, or no turn is open — absent and empty mean the same here, unlike
	// OwnQueue: no reconciliation hinges on telling them apart.
	OwnReactions []OwnReactionPayload `json:"ownReactions,omitempty"`
	// StatusEffects são os efeitos de status que este destinatário vê, por personagem — só os
	// personagens que ele enxerga agora e que têm algo visível para ele (a mesma projeção do
	// status_effects_updated). Ausente quando não há nenhum.
	StatusEffects map[uuid.UUID][]StatusEffectPayload `json:"statusEffects,omitempty"`
	Vitals        map[uuid.UUID]CharacterVitals       `json:"vitals,omitempty"`
	VitalViewers  *VitalViewersPayload                `json:"vitalViewers,omitempty"`
	// SkillTestBatches são os lotes de testes abertos, projetados como no
	// skill_test_batch_updated: o mestre, cada lote inteiro (MasterSkillTestBatchPayload); o
	// jogador, só os lotes em que lê algum teste, só esses testes (PlayerSkillTestBatchPayload).
	// Sempre presente: [] quando não há nenhum.
	Observations     []ObservationPayload `json:"observations,omitempty"`
	SkillTestBatches []any                `json:"skillTestBatches"`
	// Só o mestre recebe as regras e as escolhas sobre os golpes.
	HiddenAttackPolicies map[uuid.UUID]string    `json:"hiddenAttackPolicies,omitempty"`
	PerceptionRules      *PerceptionRulesPayload `json:"perceptionRules,omitempty"`
	// SkillTestRollMissing é a preferência do mestre para "rolar por quem falta" ao concluir.
	// SÓ O MESTRE; ausente para o jogador.
	SkillTestRollMissing *bool `json:"skillTestRollMissing,omitempty"`
	// SkillTestPrivateByDefault é a tabela do "Público" desligado por padrão. SÓ O MESTRE.
	SkillTestPrivateByDefault *SkillTestPrivateByDefaultPayload `json:"skillTestPrivateByDefault,omitempty"`
	// Chains são as correntes de testes, projetadas como no action_chain_updated: o mestre,
	// todas (fila e turno); o jogador, só as que já aconteceram e cujo ator ele percebe.
	// Sempre presente: [] quando não há nenhuma.
	Chains []ActionChainUpdatedPayload `json:"chains"`
	// ConfiguringReactions são os cards "configurando a reação" ligados. SÓ O MESTRE (ausente
	// para o jogador); para ele, sempre lista.
	ConfiguringReactions *[]ConfiguringCardPayload `json:"configuringReactions,omitempty"`
}

// OwnReactionPayload is one entry of MatchFullStatePayload.OwnReactions — see its doc.
// ConsumedActionIDs is never nil: [] on a free reaction, like reaction_attached's.
type OwnReactionPayload struct {
	Suspended         bool        `json:"suspended,omitempty"`
	ReactToID         uuid.UUID   `json:"reactToId,omitzero"`
	ReactionID        uuid.UUID   `json:"reactionId"`
	ActorID           uuid.UUID   `json:"actorId"`
	ReactionKind      string      `json:"reactionKind"`
	Opened            bool        `json:"opened"`
	ConsumedActionIDs []uuid.UUID `json:"consumedActionIds"`
	// Chain é a corrente como o dono a declarou, enquanto ela não aconteceu (depois disso ela vem
	// em MatchFullStatePayload.Chains); ausente sem corrente.
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// OwnQueuedActionPayload is one entry of MatchFullStatePayload.OwnQueue — see its doc for the
// reconciliation rule this exists to serve.
//
// Action is cut to actionwire.Declaration, not Full or Opened: this is the OWNER'S OWN
// action, re-read back to them from the queue, not a projection of someone else's — there is
// no number here they have not already seen (they are the ones who rolled it), so the cut is
// not about visibility. It is about LOWEST COMMITMENT: the front's reconciliation only needs
// to know WHICH declared action the server still has (actionId) and WHAT was declared
// (weapon, targets, move's category/from/position, skill names) to match it against a local
// draft — never the numbers, which the client already holds locally and which
// EnqueueActionUC would only reroll anyway on a genuine resend, not report back on a
// reconnect. actionwire.From carries no visibility deny-list of its own (see its doc), and
// none is needed here: the actor already owns everything Full would show; Declaration is
// chosen for economy, not secrecy.
type OwnQueuedActionPayload struct {
	ActionID uuid.UUID         `json:"actionId"`
	Action   actionwire.Action `json:"action"`
	// Chain é a corrente como o dono a declarou (skilltestwire.DeclaredChain); ausente sem
	// corrente.
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// OpenTurnPayload is the open turn's snapshot inside MatchFullStatePayload. ActionID and
// Action are B2 (design spec §4.2): before them, a reconnecting client had turnId/actorId but
// no way to tell WHICH of an actor's actions opened (the same ambiguity turn_opened's own
// ActionID exists to close — see its doc), and no cut of the action itself to reconcile
// against what the live turn_opened already told them. Action follows the exact same
// per-recipient rule turn_opened does — buildMatchFullStateLocked projects it with the recipient's
// own Viewer, at Full for the master and Opened for everyone else — so the two can never
// disagree about the same turn.
type OpenTurnPayload struct {
	TurnID uuid.UUID `json:"turnId"`
	// ActorID, ActionID e Action saem para quem não percebe o ator Escondido (actorHidden
	// true), como no turn_opened.
	ActorID     uuid.UUID         `json:"actorId,omitzero"`
	ActionID    uuid.UUID         `json:"actionId,omitzero"`
	Action      actionwire.Action `json:"action,omitzero"`
	ActorHidden bool              `json:"actorHidden,omitempty"`
	// Reactions are the open turn's OPENED reactions, in the order the master opened them —
	// each cut for this recipient exactly as the live reaction_opened cut it
	// (reactionWireLocked), so a reconnect shows the table the same balloons and escape ghosts,
	// in the same order (the order changes the outcome). A reaction attached but not opened is
	// never here: it was never announced. Absent when none is open.
	Reactions []actionwire.Action `json:"reactions,omitempty"`
}

// payoutPayloadsOf projects a reaction's payouts onto the wire. It does NOT decide what a
// viewer may see — service.ProjectResolution already did, by nilling the slice for a demoted
// label — so this is a pure mapping. Keeping the deny-list in one place is what stops the two
// from drifting.
func payoutPayloadsOf(ms []match.Modifier) []ModifierPayload {
	if len(ms) == 0 {
		return nil
	}
	out := make([]ModifierPayload, 0, len(ms))
	for _, m := range ms {
		out = append(out, ModifierPayload{
			Amount:      m.Amount,
			Bias:        m.Bias,
			Applies:     string(m.Applies),
			Source:      string(m.Source),
			AgainstKind: m.Against.Kind(),
			AgainstID:   m.Against.ID(),
			ExpiresAt:   string(m.ExpiresAt),
			Reason:      m.Reason,
		})
	}
	return out
}

func NewServerMessage(msgType MessageType, payload any) Message {
	data, _ := json.Marshal(payload)
	return Message{
		Type:      msgType,
		Payload:   data,
		SenderID:  uuid.Nil,
		Timestamp: time.Now(),
	}
}

func NewClientMessage(msgType MessageType, senderID uuid.UUID, payload any) Message {
	data, _ := json.Marshal(payload)
	return Message{
		Type:      msgType,
		Payload:   data,
		SenderID:  senderID,
		Timestamp: time.Now(),
	}
}

func NewErrorMessage(code, message string) Message {
	return NewServerMessage(MsgTypeError, ErrorPayload{
		Code:    code,
		Message: message,
	})
}

type ChangeScenePayload struct {
	Category                string `json:"category"`
	BriefInitialDescription string `json:"briefInitialDescription"`
	// BriefFinalDescription é o resumo final (opcional, 255) da cena que fecha.
	BriefFinalDescription *string `json:"briefFinalDescription,omitempty"`
	// StoryAt é o horário exato do fim da cena (ingênuo); nil mantém o relógio (+1 s do round
	// contado). Não pode ficar abaixo do mínimo (clock_below_limit).
	StoryAt         *string `json:"storyAt,omitempty"`
	ConfirmLongSkip bool    `json:"confirmLongSkip,omitempty"`
	// ConfirmPreview confirma a prévia (clock_jump_preview) do salto da troca de cena.
	ConfirmPreview *uuid.UUID `json:"confirmPreview,omitempty"`
	// RefundHp é aceito e ignorado: a troca de cena nunca recua o relógio.
	RefundHp *bool `json:"refundHp,omitempty"`
}

type SceneChangedPayload struct {
	SceneID                 uuid.UUID `json:"sceneId"`
	Category                string    `json:"category"`
	BriefInitialDescription string    `json:"briefInitialDescription"`
}

// AddNPCPayload asks to put an NPC into the match. The field name is the REST one
// (POST /matches/{uuid}/npcs), so the front sends the same key on both paths.
type AddNPCPayload struct {
	CharacterSheetUUID uuid.UUID `json:"characterSheetUuid"`
}

// NPCAddedPayload names the character that joined. Nothing else: the sheet is fetched by
// REST, and the bars that now include it arrive in the bars_updated that follows.
type NPCAddedPayload struct {
	CharacterID uuid.UUID `json:"characterId"`
}

// NPCCardPayload é o card de um NPC ao jogador: nome e avatar da ficha e o dono (o mestre).
// Não põe o NPC na lista do jogador; só lhe dá nome e rosto.
type NPCCardPayload struct {
	CharacterID uuid.UUID `json:"characterId"`
	NickName    string    `json:"nickName"`
	AvatarURL   *string   `json:"avatarUrl,omitempty"`
	MasterUUID  uuid.UUID `json:"masterUuid"`
}

// NPCCardsPayload são os cards que chegam juntos, ordenados por characterId.
type NPCCardsPayload struct {
	Cards []NPCCardPayload `json:"cards"`
}

// RemovePiecePayload is the master taking a character's piece off the board mid-match (spec
// §4.3, "Master action de peça"). Empty on purpose: its presence is the whole verb — the
// character is targetIds[0], and the server knows where the piece is.
type RemovePiecePayload struct{}

// MasterActionPayload is enqueue_master_action. With Move or Remove it is a PIECE master
// action (the master's drag, place or take-off — spec §4.3); with Interact, a wall one;
// otherwise it hangs on the open turn.
//
// There is no Attack field (B9, spec §2, decided with the product owner): nothing ever read
// one — what an "attack" master action would even mean is a game rule that was never
// written — and the master already has a way to attack: through an NPC, with enqueue_action.
// A master attack as an environment effect (a trap) is future work, not a pending mapping.
type MasterActionPayload struct {
	TargetIDs   []uuid.UUID          `json:"targetIds"`
	Skills      []ActionSkillPayload `json:"skills,omitempty"`
	Move        *MovePayload         `json:"move,omitempty"`
	Remove      *RemovePiecePayload  `json:"remove,omitempty"`
	ActionSpeed *RollCheckPayload    `json:"actionSpeed,omitempty"`
	Interact    *InteractPayload     `json:"interact,omitempty"`
}

// A sala lê a chave "attack" junto do pedido para recusar até um valor
// nulo (B9). O MasterActionPayload sozinho descartaria a chave em silêncio
// e o mestre não saberia que precisa atacar por um NPC com enqueue_action.
type masterActionRequest struct {
	MasterActionPayload
	Attack json.RawMessage `json:"attack"`
}

// MasterActionEnqueuedPayload echoes the accepted MasterActionPayload back to the master. No
// Attack field, same reason as MasterActionPayload above (B9).
type MasterActionEnqueuedPayload struct {
	TargetIDs   []uuid.UUID          `json:"targetIds"`
	Skills      []ActionSkillPayload `json:"skills,omitempty"`
	Move        *MovePayload         `json:"move,omitempty"`
	Remove      *RemovePiecePayload  `json:"remove,omitempty"`
	ActionSpeed *RollCheckPayload    `json:"actionSpeed,omitempty"`
	Interact    *InteractPayload     `json:"interact,omitempty"`
}

// MasterActionRecordedPayload names only the kind: like scene_changed, it announces that
// something changed and the reader fetches it — the history projects it per reader.
type MasterActionRecordedPayload struct {
	Kind string `json:"kind"`
}

// ChangeRoundModePayload asks to switch the round regime. Master only.
type ChangeRoundModePayload struct {
	Mode string `json:"mode"` // "Free" | "Race"
}

// RoundModeChangedPayload announces the new regime to the whole table. The regime is public:
// everyone needs to know whether the bars are running.
type RoundModeChangedPayload struct {
	Mode string `json:"mode"`
}

// WallStateChangedPayload is broadcast to all clients when a wall's open/locked state changes.
type WallStateChangedPayload struct {
	WallID string `json:"wallId"`
	Open   bool   `json:"open"`
	Locked bool   `json:"locked"`
}

// WallHpChangedPayload is broadcast to all clients when a wall's HP or destroyed state changes.
type WallHpChangedPayload struct {
	WallID    string `json:"wallId"`
	HP        int    `json:"hp"`
	MaxHP     int    `json:"maxHp"`
	Destroyed bool   `json:"destroyed"`
}

// MapStateSyncPayload carries pieces, walls and grid.
// Sent by the master on WS connect to seed the room's in-memory state from the DB.
// Walls are full WallSegment objects so the room can perform movement blocking without
// additional DB queries.
// Pieces is a pointer so the room can tell "this sync carries no piece information"
// (field absent → nil → keep the current board) apart from "the board is empty"
// (field present but empty → clear it). The in-match master client syncs walls only;
// treating its absent pieces as an empty board would erase every LOS origin and leave
// players with no visibility polygons at all.
type MapStateSyncPayload struct {
	Pieces *[]PieceMovedPayload `json:"pieces,omitempty"`
	Walls  []WallSegmentPayload `json:"walls,omitempty"`
	Grid   *GridShapePayload    `json:"grid,omitempty"`
}

type Point2DPayload struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type VisibilityUpdatedPayload struct {
	VisiblePolygons [][]Point2DPayload `json:"visiblePolygons"`
}

// WatchPieceViewPayload é o watch_piece_view (cliente→servidor, só o mestre). PieceID vazio
// encerra a observação.
type WatchPieceViewPayload struct {
	PieceID string `json:"pieceId"`
}

// PieceViewPayload é o piece_view (servidor→mestre): o que a peça observada enxerga agora.
// VisiblePolygons está em coordenadas LOCAIS da grade, como no visibility_updated, com um
// polígono só. WallIDs e PieceIDs saem sempre como arrays, nunca null. WallIDs são só ids:
// uma porta secreta não revelada à vista é listada, e quem a mascara é o front.
type PieceViewPayload struct {
	PieceID         string             `json:"pieceId"`
	VisiblePolygons [][]Point2DPayload `json:"visiblePolygons"`
	WallIDs         []string           `json:"wallIds"`
	PieceIDs        []string           `json:"pieceIds"`
}

type WallRevealedPayload struct {
	Wall WallSegmentPayload `json:"wall"`
}

// MapFullStatePayload is the per-player map_full_state (server→client).
type MapFullStatePayload struct {
	MapUUID         string               `json:"mapUuid,omitempty"`
	MapRevision     int64                `json:"mapRevision"`
	VisitedMapUUIDs []uuid.UUID          `json:"visitedMapUuids,omitempty"`
	Pieces          []PieceMovedPayload  `json:"pieces"`
	Walls           []WallSegmentPayload `json:"walls,omitempty"`
	VisiblePolygons [][]Point2DPayload   `json:"visiblePolygons,omitempty"`
	FogMode         string               `json:"fogMode"`
	// Grid and Bg are the MATCH BOARD's own grid and background (what the room loaded), the
	// ones the server measures with: the table draws with these, not with the campaign map's.
	// Grid is absent only when the room has no board (CellSize 0), and Bg goes with it; with a
	// board, Bg is null when the board has no background (MarshalJSON below).
	Grid *GridShapePayload `json:"grid,omitempty"`
	Bg   *BgImagePayload   `json:"bg"`
}

// MarshalJSON omits bg when there is no grid (no board at all), and keeps the explicit
// "bg": null when there IS a board with no background — "no board" and "a board with no
// background" are different things to the client.
func (p MapFullStatePayload) MarshalJSON() ([]byte, error) {
	type plain MapFullStatePayload
	if p.Grid != nil {
		return json.Marshal(plain(p))
	}
	return json.Marshal(struct {
		plain
		Bg *BgImagePayload `json:"bg,omitempty"`
	}{plain: plain(p)})
}

// BgImagePayload is the WS wire-format mirror of entity.BgImage (and of the REST
// BgImageResponse), camelCase-tagged.
type BgImagePayload struct {
	URL      string  `json:"url"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	Rotation float64 `json:"rotation"`
	Opacity  float64 `json:"opacity"`
}

// WallSegmentPayload is the WS wire-format mirror of entity.WallSegment, camelCase-tagged.
// Kept local to the game package (not shared with internal/app/api/map) so this delivery
// channel stays self-contained, mirroring the REST boundary DTOs in map_request.go/map_response.go.
type WallSegmentPayload struct {
	ID            string     `json:"id"`
	P1            [2]float64 `json:"p1"`
	P2            [2]float64 `json:"p2"`
	WallType      string     `json:"wallType"`
	Material      string     `json:"material"`
	DoorSubtype   *string    `json:"doorSubtype,omitempty"`
	WindowSubtype *string    `json:"windowSubtype,omitempty"`
	Move          bool       `json:"move"`
	Sense         string     `json:"sense"`
	Direction     string     `json:"direction"`
	Open          bool       `json:"open"`
	Locked        bool       `json:"locked"`
	HP            int        `json:"hp"`
	MaxHP         int        `json:"maxHp"`
	Resistance    int        `json:"resistance"`
	Destroyed     bool       `json:"destroyed"`
	Revealed      bool       `json:"revealed"`
}

// GridShapePayload is the WS wire-format mirror of entity.GridShape, camelCase-tagged.
type GridShapePayload struct {
	Kind      string  `json:"kind"`
	Cols      int     `json:"cols"`
	Rows      int     `json:"rows"`
	CellSize  float64 `json:"cellSize"`
	SkewRatio float64 `json:"skewRatio"`
	Rotation  float64 `json:"rotation"`
	Color     string  `json:"color"`
	Opacity   float64 `json:"opacity"`
	LineStyle string  `json:"lineStyle"`
}

func toGridShapePayload(g mapentity.GridShape) GridShapePayload {
	return GridShapePayload{
		Kind:      string(g.Kind),
		Cols:      g.Cols,
		Rows:      g.Rows,
		CellSize:  g.CellSize,
		SkewRatio: g.SkewRatio,
		Rotation:  g.Rotation,
		Color:     g.Color,
		Opacity:   g.Opacity,
		LineStyle: string(g.LineStyle),
	}
}

func toBgImagePayload(b *mapentity.BgImage) *BgImagePayload {
	if b == nil {
		return nil
	}
	return &BgImagePayload{
		URL: b.URL, X: b.X, Y: b.Y, Width: b.Width, Height: b.Height,
		Rotation: b.Rotation, Opacity: b.Opacity,
	}
}

func toWallSegmentPayload(w mapentity.WallSegment) WallSegmentPayload {
	p := WallSegmentPayload{
		ID:         w.ID,
		P1:         w.P1,
		P2:         w.P2,
		WallType:   string(w.WallType),
		Material:   string(w.Material),
		Move:       w.Move,
		Sense:      string(w.Sense),
		Direction:  string(w.Direction),
		Open:       w.Open,
		Locked:     w.Locked,
		HP:         w.HP,
		MaxHP:      w.MaxHP,
		Resistance: w.Resistance,
		Destroyed:  w.Destroyed,
		Revealed:   w.Revealed,
	}
	if w.DoorSubtype != nil {
		s := string(*w.DoorSubtype)
		p.DoorSubtype = &s
	}
	if w.WindowSubtype != nil {
		s := string(*w.WindowSubtype)
		p.WindowSubtype = &s
	}
	return p
}

// toEntityWallSegment and toEntityGridShape (payload → entity, the inbound half of
// map_state_sync) were removed with B14: the arm no longer writes anything it receives, so
// nothing decodes a WallSegmentPayload/GridShapePayload back into the domain shape any more.
// toWallSegmentPayload above (entity → payload) is still very much alive — it is how the
// server's OWN board goes out over the wire.

// SetClockStartPayload: time é "HH:MM" ou "HH:MM:SS"; a data é a da história da partida.
type SetClockStartPayload struct {
	Time string `json:"time"`
}

type AdjustClockPayload struct {
	DeltaSeconds    int64 `json:"deltaSeconds"`
	ConfirmLongSkip bool  `json:"confirmLongSkip,omitempty"`
	// ConfirmPreview é o previewId do último clock_jump_preview; RefundHp responde ao
	// clock_rewind_question. Ignorados quando o comando não pede nada (fase 3, PR 2).
	ConfirmPreview *uuid.UUID `json:"confirmPreview,omitempty"`
	RefundHp       *bool      `json:"refundHp,omitempty"`
}

type SetClockPayload struct {
	StoryAt         string     `json:"storyAt"`
	ConfirmLongSkip bool       `json:"confirmLongSkip,omitempty"`
	ConfirmPreview  *uuid.UUID `json:"confirmPreview,omitempty"`
	RefundHp        *bool      `json:"refundHp,omitempty"`
}

// ClockJumpPreviewPayload é a prévia de um avanço do relógio em que alguém perde Vida (só ao
// mestre): o relógio não andou; confirmPreview com o previewId aplica a mesma simulação.
type ClockJumpPreviewPayload struct {
	PreviewID  uuid.UUID                     `json:"previewId"`
	From       string                        `json:"from"`
	To         string                        `json:"to"`
	Characters []JumpPreviewCharacterPayload `json:"characters"`
}

// JumpPreviewCharacterPayload é um personagem da prévia: quem perde Vida, morre de frio ou tem efeito saindo.
type JumpPreviewCharacterPayload struct {
	CharacterID   uuid.UUID             `json:"characterId"`
	HPLost        int                   `json:"hpLost"`
	HP            int                   `json:"hp"`
	MaxHP         int                   `json:"maxHp"`
	Dies          bool                  `json:"dies"`
	EndingEffects []EndingEffectPayload `json:"endingEffects"`
}

// EndingEffectPayload é um efeito que sai no trecho da prévia.
type EndingEffectPayload struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
}

// ClockRewindQuestionPayload é a pergunta de um recuo com cobranças no trecho (só ao mestre): o
// relógio não andou; o mesmo comando com refundHp responde.
type ClockRewindQuestionPayload struct {
	From       string                           `json:"from"`
	To         string                           `json:"to"`
	Characters []RewindQuestionCharacterPayload `json:"characters"`
}

// RewindQuestionCharacterPayload é quem perdeu Vida nas cobranças do trecho do recuo.
type RewindQuestionCharacterPayload struct {
	CharacterID uuid.UUID `json:"characterId"`
	HPRefund    int       `json:"hpRefund"`
	HP          int       `json:"hp"`
	MaxHP       int       `json:"maxHp"`
	Revives     bool      `json:"revives"`
}

// DyingWarningPayload é o dying_warning (só ao mestre): quem morreria e o segundo da morte.
type DyingWarningPayload struct {
	CharacterIDs []uuid.UUID `json:"characterIds"`
	At           string      `json:"at"`
}

// AnnounceDyingPayload é o announce_dying do mestre: a quem contar que está morrendo.
type AnnounceDyingPayload struct {
	CharacterIDs []uuid.UUID `json:"characterIds"`
}

// CharacterDyingPayload é o character_dying: um por personagem, a cada jogador que o vê.
type CharacterDyingPayload struct {
	CharacterID uuid.UUID `json:"characterId"`
}

// EndMatchPayload é o end_match: o instante final da história (obrigatório, ingênuo) e o resumo
// final da partida (opcional, até 255 caracteres).
type EndMatchPayload struct {
	StoryAt               string  `json:"storyAt"`
	BriefFinalDescription *string `json:"briefFinalDescription,omitempty"`
	ConfirmLongSkip       bool    `json:"confirmLongSkip,omitempty"`
}

// MatchEndedPayload é o match_ended: storyAt é o instante final da história (ingênuo; null se a
// partida não tem relógio gravado) e gameEndAt o instante real do fim, RFC 3339 em UTC.
type MatchEndedPayload struct {
	MatchID   uuid.UUID `json:"matchId"`
	StoryAt   *string   `json:"storyAt"`
	GameEndAt string    `json:"gameEndAt"`
}

// ClockPayload é o estado do relógio: em match_full_state.clock e em todo clock_changed.
// Tempos no formato ingênuo "2006-01-02T15:04:05"; storyAt/limitAt nil = não definido. Com
// running, o cliente conta a partir do instante em que recebeu a mensagem.
type ClockPayload struct {
	// Seq ordena os retratos do relógio, entre faixas de envio e reconexões: o cliente descarta
	// um seq menor que o maior que aplicou. match_full_state leva o corrente, sem avançá-lo.
	Seq         uint64  `json:"seq"`
	StoryAt     *string `json:"storyAt"`
	Running     bool    `json:"running"`
	LimitAt     *string `json:"limitAt"`
	LimitReason string  `json:"limitReason"`
}

// ClockChangePayload diz o que mudou. Kind ∈ start|adjust|set|play|pause|round|scene|end|limit;
// Reason só em pause (manual|roundMode|scene|masterLeft|end|restart).
type ClockChangePayload struct {
	Kind         string  `json:"kind"`
	From         *string `json:"from,omitempty"`
	To           *string `json:"to,omitempty"`
	DeltaSeconds int64   `json:"deltaSeconds,omitempty"`
	Reason       string  `json:"reason,omitempty"`
	// ElapsedSeconds é o tempo real que o relógio correu (kind pause); to − from inclui os ajustes.
	ElapsedSeconds int64 `json:"elapsedSeconds,omitempty"`
}

type ClockChangedPayload struct {
	Clock  ClockPayload       `json:"clock"`
	Change ClockChangePayload `json:"change"`
}

// CombatSummaryPayload é o resumo do combate (combat_summary). CountedRounds/CountedSeconds são
// os rounds fechados contados da cena, já no relógio; ActiveRoundCounts diz que o round em
// andamento vai somar 1 s ao fechar; MinimumStoryAt (ingênuo) é o início do editor do relógio.
type CombatSummaryPayload struct {
	SceneID           uuid.UUID       `json:"sceneId"`
	CountedRounds     int             `json:"countedRounds"`
	CountedSeconds    int             `json:"countedSeconds"`
	ActiveRoundCounts bool            `json:"activeRoundCounts"`
	MinimumStoryAt    string          `json:"minimumStoryAt"`
	Hiatuses          []HiatusPayload `json:"hiatuses"`
}

// HiatusPayload é um intervalo sem disputa (spec §3.6): o último turno antes e o primeiro depois.
type HiatusPayload struct {
	Before HiatusTurn `json:"before"`
	After  HiatusTurn `json:"after"`
}

// HiatusTurn é uma ponta do hiato. RoundNumber é a posição (1-based) do round na cena;
// ActionKind é o tipo da ação (o mesmo de actions.type).
type HiatusTurn struct {
	RoundNumber int       `json:"roundNumber"`
	TurnID      uuid.UUID `json:"turnId"`
	ActorID     uuid.UUID `json:"actorId"`
	ActionKind  string    `json:"actionKind"`
}

// StatusEffectParamsPayload e StatusEffectVisibilityPayload são a forma do fio compartilhada
// com o histórico REST (statuswire); os nomes ficam aqui para a sala e seus testes.
type StatusEffectParamsPayload = statuswire.Params

type StatusEffectVisibilityPayload = statuswire.Visibility

// ApplyStatusEffectPayload aplica um efeito a um ou mais personagens (tudo ou nada).
// Na soma, Alias e Visibility ausentes preservam o valor de cada personagem.
type ApplyStatusEffectPayload struct {
	CharacterIDs []uuid.UUID                    `json:"characterIds"`
	Kind         string                         `json:"kind"`
	Sense        string                         `json:"sense,omitempty"`
	Aptitude     string                         `json:"aptitude,omitempty"`
	Params       StatusEffectParamsPayload      `json:"params"`
	Alias        *string                        `json:"alias,omitempty"`
	Visibility   *StatusEffectVisibilityPayload `json:"visibility,omitempty"`
	// ActionID é a action do turno aberto (ou uma reação dela) a que esta mudança pertence, no
	// histórico; ausente = do turno/round como um todo. Igual nos três comandos.
	ActionID *uuid.UUID `json:"actionId,omitempty"`
	// BringAlong diz o que este status traz junto (hoje só o Inconsciente traz o Caído):
	// ausente = tudo; {"prone": false} = sem o Caído.
	BringAlong map[string]bool `json:"bringAlong,omitempty"`
}

// EditStatusEffectPayload edita um efeito. Params ausente = intocado, presente = substitui
// todos; Alias ausente = intocado, "" limpa; Visibility ausente = intocada, "default" volta ao
// padrão do tipo.
type EditStatusEffectPayload struct {
	StatusEffectID uuid.UUID                      `json:"statusEffectId"`
	Params         *StatusEffectParamsPayload     `json:"params,omitempty"`
	Alias          *string                        `json:"alias,omitempty"`
	Visibility     *StatusEffectVisibilityPayload `json:"visibility,omitempty"`
	ActionID       *uuid.UUID                     `json:"actionId,omitempty"`
}

type RemoveStatusEffectPayload struct {
	StatusEffectID uuid.UUID  `json:"statusEffectId"`
	ActionID       *uuid.UUID `json:"actionId,omitempty"`
	// RestoreCancelledActions pede, ao desfazer no turno aberto um efeito aplicado nele, que as
	// ações da fila que ele cancelou voltem (D3), revalidadas. Fora da janela do desfazer é
	// ignorado: não há o que devolver. Ausente = false.
	RestoreCancelledActions bool `json:"restoreCancelledActions,omitempty"`
	// HP é o HP com que o personagem volta ao tirar o Morto, dentro de [mínimo, máximo] da barra
	// de vida. Ausente = o mínimo, só se o HP estiver abaixo dele. Recusado em outro tipo.
	HP *int `json:"hp,omitempty"`
}

// RelinkStatusEffectPayload é o relink_status_effect: ActionID nil (ou null) = a mudança é do
// turno, sem âncora.
type RelinkStatusEffectPayload struct {
	StatusEffectID uuid.UUID  `json:"statusEffectId"`
	ActionID       *uuid.UUID `json:"actionId"`
}

// StatusEffectPayload é um efeito como o destinatário o vê (statuswire.Effect). Visibility e
// Public só vão ao mestre.
type StatusEffectPayload = statuswire.Effect

// StatusEffectsUpdatedPayload é a lista INTEIRA que o destinatário vê do personagem; nunca
// null (vazia = não vê mais nenhum).
type StatusEffectsUpdatedPayload struct {
	CharacterID   uuid.UUID             `json:"characterId"`
	StatusEffects []StatusEffectPayload `json:"statusEffects"`
}

// ─── testes de perícia e de atributo (fase 1) ───────────────────────────────

// SkillTestSubjectPayload é o que o teste mede (skilltestwire.Subject): skill OU attribute (os nomes do
// enum, ex.: "Acrobatics", "Resilience"); face só com a perícia Tact.
type SkillTestSubjectPayload = skilltestwire.Subject

// SkillTestDifficultyPayload é a CD do pedido: value (digitada) OU dice (lados: 4, 6, 8, 10,
// 12, 20; o servidor rola uma vez no pedido).
type SkillTestDifficultyPayload struct {
	Value *int  `json:"value,omitempty"`
	Dice  []int `json:"dice,omitempty"`
}

// SkillTestDamagePayload é o dano que a falha causa: value (fixo) e/ou dice (rolados uma vez no
// pedido; o bruto é a soma dos dois).
type SkillTestDamagePayload struct {
	Value      *int  `json:"value,omitempty"`
	Dice       []int `json:"dice,omitempty"`
	Defendable bool  `json:"defendable"`
	// halfOnSuccess saiu (dono, 2026-12-22): quem passa não leva dano. Um pedido que ainda o
	// mande é aceito e a chave, ignorada (o json.Unmarshal descarta chaves desconhecidas).
}

// SkillTestFailurePayload é o que a falha causa: status e/ou dano.
type SkillTestFailurePayload struct {
	Statuses []SkillTestFailureStatusPayload `json:"statuses,omitempty"`
	Damage   *SkillTestDamagePayload         `json:"damage,omitempty"`
}

// RequestSkillTestCharacterPayload é um personagem do pedido, com o ajuste dele: cada campo
// dito troca o do lote, inteiro.
type RequestSkillTestCharacterPayload struct {
	CharacterID uuid.UUID                   `json:"characterId"`
	Difficulty  *SkillTestDifficultyPayload `json:"difficulty,omitempty"`
	Bias        *int                        `json:"bias,omitempty"`
	Modifier    *int                        `json:"modifier,omitempty"`
	Failure     *SkillTestFailurePayload    `json:"failure,omitempty"`
}

// RequestSkillTestPayload é o request_skill_test (só o mestre). displayMode ausente = afterRoll;
// public ausente = o padrão do servidor (skilltest.PublicByDefault).
type RequestSkillTestPayload struct {
	DisplayMode string                             `json:"displayMode,omitempty"`
	Public      *bool                              `json:"public,omitempty"`
	Passive     bool                               `json:"passive,omitempty"`
	Subject     SkillTestSubjectPayload            `json:"subject"`
	Difficulty  *SkillTestDifficultyPayload        `json:"difficulty,omitempty"`
	Bias        *int                               `json:"bias,omitempty"`
	Modifier    *int                               `json:"modifier,omitempty"`
	Failure     *SkillTestFailurePayload           `json:"failure,omitempty"`
	Characters  []RequestSkillTestCharacterPayload `json:"characters"`
}

// RollSkillTestPayload é o roll_skill_test (o dono do personagem). swapTo pede ao mestre a troca
// de perícia ou de atributo: os dados caem, e o resultado espera a decisão dele.
type RollSkillTestPayload struct {
	TestID uuid.UUID                `json:"testId"`
	SwapTo *SkillTestSubjectPayload `json:"swapTo,omitempty"`
}

// DecideSkillTestSwapPayload é o decide_skill_test_swap (só o mestre). decision: "accept" (lê a
// perícia que o jogador pediu), "deny" (lê a original) ou "replace" (lê subject, obrigatório só
// aqui). difficulty ({value} ou {dice}) e bias, opcionais, valem em accept e replace e
// substituem os do teste; em deny são ignorados. Os dados do teste são os que já caíram.
type DecideSkillTestSwapPayload struct {
	TestID     uuid.UUID                   `json:"testId"`
	Decision   string                      `json:"decision"`
	Subject    *SkillTestSubjectPayload    `json:"subject,omitempty"`
	Difficulty *SkillTestDifficultyPayload `json:"difficulty,omitempty"`
	Bias       *int                        `json:"bias,omitempty"`
}

// ConcludeSkillTestBatchPayload é o conclude_skill_test_batch (só o mestre). rollMissing
// (obrigatório): true rola pelo sistema quem ainda aguarda; false os deixa "não rolou". Vira a
// preferência do mestre para o próximo lote.
type ConcludeSkillTestBatchPayload struct {
	BatchID     uuid.UUID `json:"batchId"`
	RollMissing *bool     `json:"rollMissing"`
}

// EditChainTestPayload é o edit_chain_test (só o mestre): o que vier muda, o que faltar fica.
// displayMode é afterRoll | hidden | secret; breaks é "auto" | "yes" | "no".
type EditChainTestPayload struct {
	ChargePoints *int                        `json:"chargePoints,omitempty"` // Só para recusar a troca sem remover o teste.
	TestID       uuid.UUID                   `json:"testId"`
	Subject      *SkillTestSubjectPayload    `json:"subject,omitempty"`
	Difficulty   *SkillTestDifficultyPayload `json:"difficulty,omitempty"`
	Bias         *int                        `json:"bias,omitempty"`
	Modifier     *int                        `json:"modifier,omitempty"`
	DisplayMode  *string                     `json:"displayMode,omitempty"`
	Public       *bool                       `json:"public,omitempty"`
	Breaks       *string                     `json:"breaks,omitempty"`
}

// RemoveChainTestPayload é o remove_chain_test (só o mestre).
type RemoveChainTestPayload struct {
	TestID uuid.UUID `json:"testId"`
}

// AddChainTestPayload é o add_chain_test (só o mestre, só no turno aberto). position é o índice
// do passo da corrente onde o teste entra.
type AddChainTestPayload struct {
	ActionID     uuid.UUID                   `json:"actionId"`
	Subject      SkillTestSubjectPayload     `json:"subject"`
	Against      *uuid.UUID                  `json:"against,omitempty"`
	ChargePoints *int                        `json:"chargePoints,omitempty"`
	Position     *int                        `json:"position"`
	Difficulty   *SkillTestDifficultyPayload `json:"difficulty,omitempty"`
	Bias         *int                        `json:"bias,omitempty"`
	Modifier     *int                        `json:"modifier,omitempty"`
	DisplayMode  *string                     `json:"displayMode,omitempty"`
	Public       *bool                       `json:"public,omitempty"`
}

// ChainOrderStepPayload é um passo da ordem nova do reorder_chain (testId só no passo test).
type ChainOrderStepPayload struct {
	Kind   string     `json:"kind"`
	TestID *uuid.UUID `json:"testId,omitempty"`
}

// ReorderChainPayload é o reorder_chain (só o mestre, só no turno aberto).
type ReorderChainPayload struct {
	ActionID uuid.UUID               `json:"actionId"`
	Order    []ChainOrderStepPayload `json:"order"`
}

// SkillTestPrivateByDefaultPayload é a tabela de assuntos que nascem com "Público" desligado
// (skilltest.PrivateByDefault), para o mestre mostrar o padrão no pedido (D9).
type SkillTestPrivateByDefaultPayload struct {
	Skills     []string `json:"skills"`
	Attributes []string `json:"attributes"`
	TactFaces  []string `json:"tactFaces"`
}

// SkillTestBatchUpdatedPayload é o skill_test_batch_updated: Batch é um
// MasterSkillTestBatchPayload para o mestre e um PlayerSkillTestBatchPayload para o jogador.
type SkillTestBatchUpdatedPayload struct {
	Batch any `json:"batch"`
}

// A forma do que o servidor devolve de um lote mora em skilltestwire, a mesma do histórico (REST).
type (
	// SkillTestFailureStatusPayload é um status que a falha aplica: o mesmo formato do
	// apply_status_effect, sem characterIds e sem actionId.
	SkillTestFailureStatusPayload = skilltestwire.FailureStatus
	// PlayerSkillTestBatchPayload é o lote como um jogador o vê: só os testes de que ele é leitor.
	PlayerSkillTestBatchPayload = skilltestwire.PlayerBatch
	// PlayerSkillTestPayload é o skilltest.CheckView no fio: campo ausente = o leitor não o vê.
	PlayerSkillTestPayload = skilltestwire.PlayerTest
	// MasterSkillTestBatchPayload é o lote inteiro, como o mestre o vê.
	MasterSkillTestBatchPayload = skilltestwire.MasterBatch
	// MasterSkillTestPayload é um teste inteiro, como o mestre o vê.
	MasterSkillTestPayload = skilltestwire.MasterTest
)

// AutomaticTestsPayload é o automatic_tests: cada item é o teste como o leitor o lê
// (skilltestwire.AutomaticMasterTest para o mestre, AutomaticPlayerTest para o jogador).
type AutomaticTestsPayload struct {
	Tests []any `json:"tests"`
}

type CounterattackPayload struct {
	ActionID uuid.UUID              `json:"actionId"`
	ActorID  uuid.UUID              `json:"actorId"`
	Result   CharacterResultPayload `json:"result"`
	Return   *ReturnResultPayload   `json:"return,omitempty"`
}

func characterPayloadOf(cr service.CharacterResult, isMaster bool) CharacterResultPayload {
	return CharacterResultPayload{
		Grab:            skilltestwire.GrabOf(cr.Grab, isMaster),
		Returned:        returnedDamagePayloadOf(cr.Returned, isMaster),
		TargetID:        cr.TargetID,
		Avoided:         cr.Avoided || cr.AttackStopped,
		AttackStopped:   cr.AttackStopped,
		Defended:        cr.Defended,
		DodgeTotal:      visibleTotal(cr.Dodge.Total, cr.ReactionTotalHidden),
		DefenseTotal:    cr.Defense.Total,
		RawDamage:       cr.RawDamage,
		DefenseApplied:  cr.DefenseApplied,
		ProjectedDamage: cr.EffectiveDamage,
		CriticalDamage:  cr.CriticalDamage,
		Dies:            cr.Dies,
		Reaction:        reactionResultPayloadOf(cr),
		Payouts:         payoutPayloadsOf(cr.Payouts),
		Escape:          escapeResultPayloadOf(cr.Escape),
		Stun:            stunPayloadOf(cr.Stun),
	}
}

func returnPayloadOf(ret *service.ReturnResult) *ReturnResultPayload {
	if ret == nil {
		return nil
	}
	return &ReturnResultPayload{ActorID: ret.ActorID, Final: ret.Final, Dies: ret.Dies, Stun: stunPayloadOf(ret.Stun)}
}

// ReactionOptionPayload é a escolha da ficha contra um golpe. Depois
// do envio, Kinds fica vazio e a entrada acompanha o mesmo ReactionID.
type ReactionOptionPayload struct {
	ActorID         uuid.UUID      `json:"actorId"`
	ReactToID       uuid.UUID      `json:"reactToId"`
	Kinds           []string       `json:"kinds"`
	MeleeReachable  *bool          `json:"meleeReachable,omitempty"`
	RangedReachable *bool          `json:"rangedReachable,omitempty"`
	Attack          *AttackPayload `json:"attack,omitempty"`
	Repel           *RepelPayload  `json:"repel,omitempty"`
	ChargePoints    int            `json:"chargePoints,omitempty"`
	GrabResistance  []string       `json:"grabResistance,omitempty"`
	ReactionID      uuid.UUID      `json:"reactionId,omitzero"`
	ReactionKind    string         `json:"reactionKind,omitempty"`
	Suspended       bool           `json:"suspended,omitempty"`
}

type ReactionOptionsUpdatedPayload struct {
	TurnID          uuid.UUID               `json:"turnId"`
	ReactionOptions []ReactionOptionPayload `json:"reactionOptions"`
}
