package match

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/apierr"
	apiAuth "github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/actionwire"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/statuswire"
	"github.com/422UR4H/HxH_RPG_System/internal/application/auth"
	matchUC "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	domainMatch "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

type GetMatchHistoryRequest struct {
	UUID uuid.UUID `path:"uuid" required:"true" doc:"Match UUID"`
}

// GetMatchHistoryResponseBody is the nested Scene -> Round -> Turn -> Action tree, already
// projected per viewer by the use case. This handler never filters anything itself — see
// service.ProjectAction/ProjectResolution, which is the ONE deny-list both this surface and
// the WebSocket path run.
type GetMatchHistoryResponseBody struct {
	Scenes       []HistorySceneResponse       `json:"scenes"`
	Observations []HistoryObservationResponse `json:"observations,omitempty"`
	// Characters é nome e avatar dos personagens que a árvore deste leitor já nomeia. Sempre
	// presente — {} quando vazio.
	Characters map[uuid.UUID]HistoryCharacterResponse `json:"characters"`
}

// HistoryCharacterResponse é o cartão de um personagem do histórico.
type HistoryCharacterResponse struct {
	NickName  string  `json:"nickName"`
	AvatarURL *string `json:"avatarUrl,omitempty"`
}

// historyCharacters só associa nomes às referências de ficha da árvore
// projetada. Um id em texto livre ou numa lista de efeitos não concede cartão.
func historyCharacters(
	scenes []HistorySceneResponse, observations []HistoryObservationResponse, cards map[uuid.UUID]matchUC.HistoryCharacter,
) map[uuid.UUID]HistoryCharacterResponse {
	out := make(map[uuid.UUID]HistoryCharacterResponse)
	if len(cards) == 0 {
		return out
	}
	raw, err := json.Marshal([]any{scenes, observations})
	if err != nil {
		return out
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return out
	}
	var visit func(string, any)
	visit = func(key string, value any) {
		switch v := value.(type) {
		case []any:
			for _, item := range v {
				visit(key, item)
			}
		case map[string]any:
			for k, item := range v {
				visit(k, item)
			}
		case string:
			switch key {
			case "actorId", "characterId", "targetId", "targetIds", "holderId", "controllerId", "againstId", "subject", "feintActorId":
				if id, err := uuid.Parse(v); err == nil {
					if c, ok := cards[id]; ok {
						out[id] = HistoryCharacterResponse{NickName: c.NickName, AvatarURL: c.AvatarURL}
					}
				}
			}
		}
	}
	visit("", tree)
	return out
}

type GetMatchHistoryResponse struct {
	Body GetMatchHistoryResponseBody
}

// HistorySceneResponse is one scene the match was organised into, with the rounds it contains.
// The tree shape mirrors the domain read path (matchUC.HistoryScene) on purpose: the front
// renders action cards inside the scope of each scene, so flattening here would push the
// regrouping onto every consumer.
type HistorySceneResponse struct {
	UUID       uuid.UUID `json:"uuid"`
	Category   string    `json:"category"`
	BriefDesc  string    `json:"briefDesc"`
	CreatedAt  string    `json:"createdAt"`
	FinishedAt *string   `json:"finishedAt,omitempty"`
	// BriefFinalDescription é o resumo final da cena; StoryStartedAt/StoryFinishedAt, o início e o
	// fim dela na história — ingênuos ("2006-01-02T15:04:05", sem Z). Omitidos quando nulos.
	BriefFinalDescription *string                `json:"briefFinalDescription,omitempty"`
	StoryStartedAt        *string                `json:"storyStartedAt,omitempty"`
	StoryFinishedAt       *string                `json:"storyFinishedAt,omitempty"`
	Rounds                []HistoryRoundResponse `json:"rounds"`
}

// HistoryRoundResponse is one round of a scene's history, with the turns closed inside it and
// what happened inside it that is not a turn.
type HistoryRoundResponse struct {
	UUID       uuid.UUID `json:"uuid"`
	Mode       string    `json:"mode"`
	CreatedAt  string    `json:"createdAt"`
	FinishedAt *string   `json:"finishedAt,omitempty"`
	// Counted: o round foi disputado (valeu 1 s). Drained: fechou com a fila vazia.
	Counted bool                  `json:"counted"`
	Drained bool                  `json:"drained"`
	Turns   []HistoryTurnResponse `json:"turns"`
	// Events is the round's regime changes, the master actions outside any turn the history
	// holds and the cancelled actions, in the order they happened (B15, spec §4.5, §4.8; spec
	// 2026-10-10 §8.1 P8). Always a list — [] when nothing happened — never null.
	Events []HistoryEventResponse `json:"events"`
}

// HistoryEventResponse is one entry of a round's events. Kind is the discriminator:
// "roundModeChanged" carries Payload ({"from", "to"}); "clockStarted", "clockAdjusted" and
// "clockRealTime" carry Payload as recorded (spec 2026-11-08 §7); "masterAction" carries MasterAction;
// "statusEffect" carries StatusEffect; "skillTestBatch" carries SkillTestBatch; "statusTick" carries
// StatusTick;
// "actionCancelled" exists only for the master and the actor's owner (D1, 2026-11-20) and always
// carries ActorID and Action — Full for the master, Declaration for the owner; the use case
// decided which (matchUC.HistoryCancelledAction) — and, when a status took it out of the queue,
// byStatus and the blockedBy this reader sees.
// UUID is the event's own, the master action's, or the cancelled action's; CreatedAt is when it
// happened.
type HistoryEventResponse struct {
	UUID         uuid.UUID                    `json:"uuid"`
	Kind         string                       `json:"kind"`
	CreatedAt    string                       `json:"createdAt"`
	Payload      json.RawMessage              `json:"payload,omitempty"`
	MasterAction *HistoryMasterActionResponse `json:"masterAction,omitempty"`
	ActorID      *uuid.UUID                   `json:"actorId,omitempty"`
	Action       *actionwire.Action           `json:"action,omitempty"`
	StatusEffect *HistoryStatusEffectResponse `json:"statusEffect,omitempty"`
	// SkillTestBatch é o lote de testes de perícia na forma do skill_test_batch_updated do WS
	// (skilltestwire): skilltestwire.MasterBatch para o mestre, skilltestwire.PlayerBatch para o
	// jogador. UUID é o id do lote; CreatedAt, o do pedido.
	SkillTestBatch any `json:"skillTestBatch,omitempty"`
	// ByStatus e BlockedBy são só do actionCancelled: um status tirou a ação da fila, e os tipos
	// que este leitor vê (o mestre todos, o dono os que via no instante; omitido quando nenhum).
	// Os dois omitidos num cancel_action do jogador ou do mestre.
	ByStatus  bool     `json:"byStatus,omitempty"`
	BlockedBy []string `json:"blockedBy,omitempty"`
	// Denied: o mestre negou a ação só de teste (tirou o único teste da fila); nunca com byStatus.
	Denied bool `json:"denied,omitempty"`
	// StatusTick é só do kind statusTick: a cobrança dos status, cortada para este leitor. UUID é
	// o da cobrança (o tickId dos eventos de status que ela causou); CreatedAt, quando foi cobrada.
	StatusTick *HistoryStatusTickResponse `json:"statusTick,omitempty"`
}

// HistoryStatusTickResponse é uma cobrança dos status (contrato, "kind: statusTick"): a causa, o
// trecho da história cobrado (ingênuo), a Vida perdida (o mestre, todos; o jogador, os dele), os
// testes automáticos como o leitor os lê e, quando o mestre a devolveu, refundedAt.
type HistoryStatusTickResponse struct {
	Cause      string                         `json:"cause"`
	From       string                         `json:"from"`
	To         string                         `json:"to"`
	Characters []HistoryTickCharacterResponse `json:"characters"`
	Tests      []any                          `json:"tests"`
	RefundedAt *string                        `json:"refundedAt,omitempty"`
}

// HistoryTickCharacterResponse é a Vida que a cobrança tirou de um personagem e se ele morreu nela.
type HistoryTickCharacterResponse struct {
	CharacterID uuid.UUID `json:"characterId"`
	HPLost      int       `json:"hpLost"`
	Died        bool      `json:"died"`
}

// HistoryStatusEffectResponse é um evento de efeito de status já decidido para este leitor
// pelo caso de uso (statuseffect.VisibleInHistory). StatusEffect é o efeito na mesma forma do
// fio da sala (statuswire): como ficou, ou, numa remoção, como era. visibility e public só vão
// ao mestre. TurnID: o turno aberto no instante; ActionID: a action/reação a que a mudança
// pertence (sem ela, do turno ou do round como um todo).
type HistoryStatusEffectResponse struct {
	UUID         uuid.UUID         `json:"uuid"`
	Change       string            `json:"change"`
	CharacterID  uuid.UUID         `json:"characterId"`
	TurnID       *uuid.UUID        `json:"turnId,omitempty"`
	ActionID     *uuid.UUID        `json:"actionId,omitempty"`
	HappenedAt   string            `json:"happenedAt"`
	StatusEffect statuswire.Effect `json:"statusEffect"`
	// Revealed é só do mestre: uma revelação cobre este evento.
	Revealed *bool `json:"revealed,omitempty"`
	// TickID é a cobrança dos status (o uuid do statusTick) que causou a mudança; ausente fora dela.
	TickID *uuid.UUID `json:"tickId,omitempty"`
}

// HistoryMasterActionResponse is one master action as this reader saw it live — already run
// through masteraction.Record.ProjectFor by the use case (a `left` reader's move has no
// destination in Content). It deliberately has no field for Record.Views: who saw what is how
// the projection is decided, not something any reader — the master included — is shown.
type HistoryMasterActionResponse struct {
	UUID       uuid.UUID       `json:"uuid"`
	Kind       string          `json:"kind"`
	TurnID     *uuid.UUID      `json:"turnId,omitempty"`
	HappenedAt string          `json:"happenedAt"`
	Content    json.RawMessage `json:"content"`
}

// HistoryTurnResponse is one closed turn: the action that drove it, whatever reactions
// answered it, and the settled collision that resulted — each already run through this
// viewer's projection (service.ProjectAction/ProjectResolution) before it ever reached this
// struct, and then through actionwire.From(_, actionwire.Full): the REST history is the ONE
// surface that always asks for the Full cut level, so it keeps every number ProjectAction let
// through. See internal/app/wire/actionwire for the shared shape (Action and its field docs
// — this is where the doc comments that used to live on ActionResponse and its neighbours
// moved to) and for Opened/Declaration, the two narrower cuts the WebSocket surfaces use.
type HistoryTurnResponse struct {
	UUID       uuid.UUID `json:"uuid"`
	CreatedAt  string    `json:"createdAt"`
	FinishedAt string    `json:"finishedAt"`
	// StoryAt é o horário da história quando o turno abriu (ingênuo); omitido quando nulo.
	StoryAt    *string                   `json:"storyAt,omitempty"`
	Action     HistoryActionResponse     `json:"action"`
	Reactions  []HistoryReactionResponse `json:"reactions"`
	Resolution *TurnResolutionResponse   `json:"resolution,omitempty"`
	// MasterActions are the master actions applied while this turn was open, as this reader
	// saw them live, in the order they happened (spec §4.8). Always a list, never null.
	MasterActions []HistoryMasterActionResponse `json:"masterActions"`
	// StatusEffects são as mudanças de efeito de status feitas com este turno aberto, como este
	// leitor pode vê-las, na ordem em que aconteceram. Sempre lista, nunca null.
	StatusEffects []HistoryStatusEffectResponse `json:"statusEffects"`
	// SkillTestBatches são os lotes de testes pedidos com este turno aberto, como este leitor os
	// vê (a forma de HistoryEventResponse.SkillTestBatch), na ordem do pedido. Sempre lista,
	// nunca null.
	SkillTestBatches []any `json:"skillTestBatches"`
	// AutomaticTests são os testes automáticos do golpe deste turno (cause hit), como este leitor
	// os lê (a forma do automatic_tests). Sempre lista, nunca null.
	AutomaticTests []any `json:"automaticTests"`
	// ConcealedBy são os efeitos Escondido que ainda escondem algo deste turno de alguém — só
	// para o mestre (o front oferece "revelar"); omitido quando nenhum.
	ConcealedBy []uuid.UUID `json:"concealedBy,omitempty"`
}

// HistoryReactionResponse é uma reação do histórico: a forma do actionwire (embutida, os
// mesmos campos) mais openedAt — quando o mestre a abriu (RFC3339Nano), ausente na que nunca
// abriu. Só o histórico tem esse campo; o fio do WS não muda.
type HistoryReactionResponse struct {
	actionwire.Action
	OpenedAt string `json:"openedAt,omitempty"`
	// Chain é a corrente de testes da reação como este leitor a recebe (a forma do
	// action_chain_updated); ausente sem corrente ou sem leitura.
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// HistoryActionResponse é a ação do turno: a forma do actionwire mais a corrente de testes
// como este leitor a recebe (a forma do action_chain_updated), ausente sem corrente ou sem leitura.
type HistoryActionResponse struct {
	actionwire.Action
	Chain *skilltestwire.Chain `json:"chain,omitempty"`
}

// toHistoryChain dá à corrente a forma do WS: o mestre, inteira (sem o efeito, que não é
// gravado); o jogador, os testes que o caso de uso deixou passar. O autoFailedBy do jogador
// sai vazio pelo mesmo motivo do lote (falha fechada).
func toHistoryChain(h *matchUC.HistoryChain) *skilltestwire.Chain {
	if h == nil {
		return nil
	}
	var out skilltestwire.Chain
	if h.Master {
		out = skilltestwire.MasterChainOf(&h.Chain, skilltestwire.ChainEffect{})
		out.Effect = nil
	} else {
		out = skilltestwire.PlayerChainHeader(&h.Chain, h.Steps)
		for _, ct := range h.Tests {
			out.Tests = append(out.Tests, skilltestwire.PlayerCheckOf(ct.Check, ct.View, nil))
		}
	}
	// Só turnos fechados chegam ao histórico. HappenedAt existe apenas na sala.
	out.Happened = true
	return &out
}

// TurnResolutionResponse is one recipient's view of a turn's settled resolution — the same
// per-field split ResolutionUpdatedPayload uses on the WebSocket path (see message.go), rebuilt
// here because a REST delivery package does not import the WS delivery package. Both read off
// the SAME projected service.TurnResolution; only the wire shape is duplicated, never the
// deny-list itself.
type TurnResolutionResponse struct {
	FeintActionID  uuid.UUID                 `json:"feintActionId,omitzero"`
	Counterattacks []CounterattackResponse   `json:"counterattacks,omitempty"`
	Return         *ReturnResponse           `json:"return,omitempty"`
	IsSettled      bool                      `json:"isSettled"`
	Action         RollResultResponse        `json:"action"`
	Targets        []CharacterResultResponse `json:"targets"`
	// DamageSkill names the skill that measured the damage (always "Force" now; turns closed before
	// the swap went away may say "Grab" or "None", returned as stored). Absent on a turn with no attack.
	DamageSkill      string                    `json:"damageSkill,omitempty"`
	PendingReactions []PendingReactionResponse `json:"pendingReactions,omitempty"`
	// Walls is what the turn did to each wall it targeted — the blow's effective damage, or why
	// an interact changed nothing. The row keeps the wall's id only (its HP lives in the map
	// tables), so no hp here. An unrevealed secret door is withheld by ProjectResolution.
	Walls []WallResultResponse `json:"walls,omitempty"`
	// Errors is every engine fault hit while computing this resolution — a target the engine
	// could not classify, a character on the board whose sheet it was not handed. Absent on a
	// clean resolution, which is the normal case, so its presence is the signal.
	//
	// MASTER-ONLY, exactly like PendingReactions above and by the same mechanism:
	// service.ProjectResolution strips it upstream for every other viewer, and this DTO
	// re-applies nothing. These are diagnostics about the engine rather than facts about the
	// fiction, and the master is the only person who can act on one.
	//
	// It is on this surface and not only on the WebSocket because the live path is EPHEMERAL:
	// "the master gets it live" assumes a master connected and looking at that instant. The
	// fault is persisted with the turn (resolution_record.go) for the reason written there —
	// a missing_sheet means a target produced no entry in Targets at all, and a history that
	// kept that silence would read back, a year later, as a turn that simply never aimed at
	// them. A DTO that decodes the row and then drops the field recreates exactly that
	// silence, one layer up, with the information already paid for and stored.
	//
	// It is NOT an error MESSAGE: a fault here does not mean the request failed, or that the
	// turn did. The turn resolved, these numbers are real, and one part of the collision is
	// missing from them.
	Errors []ResolutionErrorResponse `json:"errors,omitempty"`
	// HiddenTargetsHit é quantos golpes acertaram um alvo Escondido que este leitor não percebe
	// — só o número, calculado por service.ProjectResolution (espelho do campo do WS). Ausente =
	// nenhum; o mestre e o dono do alvo nunca o recebem. O front lê "Desconhecido 1..N" daqui.
	HiddenTargetsHit int `json:"hiddenTargetsHit,omitempty"`
}

// ResolutionErrorResponse is one engine fault, as the master's client reads it — the REST
// mirror of the WebSocket's ResolutionErrorPayload. Kind is the stable discriminator; Detail
// is prose for a human and must never be parsed.
type ResolutionErrorResponse struct {
	Subject uuid.UUID `json:"subject"`
	Kind    string    `json:"kind"`
	Detail  string    `json:"detail,omitempty"`
}

type RollResultResponse struct {
	SkillName         string `json:"skillName"`
	SkillValue        int    `json:"skillValue"`
	DiceRolled        []int  `json:"diceRolled"`
	Total             *int   `json:"total,omitempty"` // falta como no RollResultPayload do WS
	IsCritical        bool   `json:"isCritical"`
	IsCriticalFailure bool   `json:"isCriticalFailure"`
	Margin            *int   `json:"margin,omitempty"`
}

// ReturnedDamageResponse é o retorno deste alvo, com a Defesa rolada do
// atacante para o mestre ou só o total para o jogador.
type ReturnedDamageResponse struct {
	Raw          int                    `json:"raw"`
	Defense      *skilltestwire.Outcome `json:"defense,omitempty"`
	DefenseTotal *int                   `json:"defenseTotal,omitempty"`
	Final        int                    `json:"final"`
}

type ReturnResponse struct {
	ActorID uuid.UUID     `json:"actorId"`
	Final   int           `json:"final"`
	Dies    bool          `json:"dies,omitempty"`
	Stun    *StunResponse `json:"stun,omitempty"`
}

type CharacterResultResponse struct {
	CriticalDamage  bool                    `json:"criticalDamage,omitempty"`
	Dies            bool                    `json:"dies,omitempty"`
	HitTotal        *int                    `json:"hitTotal,omitempty"`
	Grab            *skilltestwire.Grab     `json:"grab,omitempty"`
	Returned        *ReturnedDamageResponse `json:"returned,omitempty"`
	TargetID        uuid.UUID               `json:"targetId"`
	Avoided         bool                    `json:"avoided"`
	AttackStopped   bool                    `json:"attackStopped,omitempty"`
	Defended        bool                    `json:"defended"`
	DodgeTotal      *int                    `json:"dodgeTotal,omitempty"` // falta com reaction.total
	DefenseTotal    int                     `json:"defenseTotal"`
	RawDamage       int                     `json:"rawDamage"`
	DefenseApplied  int                     `json:"defenseApplied"`
	ProjectedDamage int                     `json:"projectedDamage"`
	Reaction        *ReactionResultResponse `json:"reaction,omitempty"`
	// Payouts is what this target's own reaction EARNED — a repel's bonus or penalty, a
	// closed dodge's reserve. Absent when it earned nothing, which is most reactions.
	//
	// Same deny-list as everything else on this surface, applied upstream by
	// service.ProjectResolution and NOT re-applied here: it is withheld on exactly one
	// condition, that the reaction's LABEL was demoted. The closed dodge's reserve is the
	// other half of that secret — its size says how much Evasion was folded in — so it
	// leaves with the label. A repel is never demoted, and reacoes.md is explicit that its
	// leftover is public: "a penalidade de quem aparou vale contra todo mundo — qualquer um
	// pode aproveitar". Whoever may exploit it has to be able to read it.
	Payouts []ModifierResponse `json:"payouts,omitempty"`
	// Escape is how an escape came out — absent for every reaction that does not displace.
	// The REST mirror of the WebSocket's EscapeResultPayload, same fields, same derivation of
	// awaitsMaster (see EscapeResultResponse).
	Escape *EscapeResultResponse `json:"escape,omitempty"`
	// Stun é o atordoamento do golpe deste alvo, remontado do teste automático: o mestre com o
	// outcome; o jogador que lê o teste com a forma cortada (total). Ausente para os outros e
	// num alvo sem teste (sem dano final, ou que morreu no golpe).
	Stun *StunResponse `json:"stun,omitempty"`
}

// StunResponse é o espelho REST do StunPayload do WS: Outcome só ao mestre, Total só ao jogador.
type StunResponse struct {
	Outcome     *skilltestwire.Outcome `json:"outcome,omitempty"`
	Total       *int                   `json:"total,omitempty"`
	FinalDamage int                    `json:"finalDamage"`
	Failed      bool                   `json:"failed"`
	Points      int                    `json:"points,omitempty"`
}

// toStunResponse dá ao stun a forma do leitor que o caso de uso decidiu.
func toStunResponse(h matchUC.HistoryStun) *StunResponse {
	st := h.Outcome
	out := &StunResponse{FinalDamage: st.FinalDamage, Failed: st.Failed, Points: st.Points}
	if h.Master {
		roll := st.Roll
		out.Outcome = skilltestwire.OutcomeOf(&roll)
	} else {
		total := st.Roll.Total
		out.Total = &total
	}
	return out
}

// EscapeResultResponse is an escape's verdict: it escaped only if the movement AND the dodge
// both beat the attacker's hit (front-combat-phases.md §6A.5, B13). Landing is where the
// master put the piece of a FAILED escape; AwaitsMaster is "failed and no landing" — on a
// settled turn, which every history turn is, it means the piece stayed where it stood.
type EscapeResultResponse struct {
	Escaped      bool    `json:"escaped"`
	MovePassed   bool    `json:"movePassed"`
	DodgePassed  bool    `json:"dodgePassed"`
	AwaitsMaster bool    `json:"awaitsMaster"`
	Landing      *[3]int `json:"landing,omitempty"`
}

// ModifierResponse is one accumulated bonus or penalty a reaction wrote into its character's
// ledger — the REST mirror of the WebSocket's ModifierPayload, duplicated for the same reason
// every other shape here is: a REST delivery package does not import the WS one. Both read
// off the SAME projected service.TurnResolution.
//
// match.Scope keeps kind and id private, so the scope travels flattened through Kind()/ID(),
// exactly as the persisted record does (modifierRecord in resolution_record.go).
type ModifierResponse struct {
	Amount int `json:"amount"`
	Bias   int `json:"bias"`
	// Applies is which dimension this moves: "action_speed" or "dodge".
	Applies string `json:"applies"`
	// Source is "system" or "master".
	Source string `json:"source"`
	// AgainstKind ("anyone" | "only" | "all_but") is the whole point of a payout: it says WHO
	// may count it. AgainstID names the character the last two turn on, and is the zero UUID
	// for "anyone" — which is what that case already means, not a hole.
	AgainstKind string    `json:"againstKind"`
	AgainstID   uuid.UUID `json:"againstId"`
	// ExpiresAt is "end_of_turn", "next_own_act" or "end_of_round" ("next_turn" só em turnos
	// gravados antes de 2026-12-19).
	ExpiresAt string `json:"expiresAt"`
	Reason    string `json:"reason,omitempty"`
}

// ReactionResultResponse is what one target answered with. Kind is the SAME field
// service.ProjectResolution already demoted on CharacterResult.ReactionKind — a closed dodge
// still reads "dodge" here for anyone but the master or the owner.
type ReactionResultResponse struct {
	Kind        string    `json:"kind"`
	Total       *int      `json:"total,omitempty"` // falta como no ReactionResultPayload do WS
	ReactionID  uuid.UUID `json:"reactionId"`
	Rung        string    `json:"rung,omitempty"`
	Margin      int       `json:"margin,omitempty"`
	Difference  int       `json:"difference,omitempty"`
	StopsAttack bool      `json:"stopsAttack"`
}

type PendingReactionResponse struct {
	ReactToID  uuid.UUID `json:"reactToId,omitzero"`
	ReactionID uuid.UUID `json:"reactionId"`
	ActorID    uuid.UUID `json:"actorId"`
	Kind       string    `json:"kind"`
}

func GetMatchHistoryHandler(
	uc matchUC.IGetMatchHistory,
) func(context.Context, *GetMatchHistoryRequest) (*GetMatchHistoryResponse, error) {
	return func(ctx context.Context, req *GetMatchHistoryRequest) (*GetMatchHistoryResponse, error) {
		userUUID, ok := ctx.Value(apiAuth.UserIDKey).(uuid.UUID)
		if !ok {
			return nil, apierr.NoUser()
		}

		result, err := uc.Get(ctx, req.UUID, userUUID)
		if err != nil {
			switch {
			case errors.Is(err, matchUC.ErrMatchNotFound):
				return nil, huma.Error404NotFound(apierr.Text(err))
			case errors.Is(err, auth.ErrInsufficientPermissions):
				return nil, huma.Error403Forbidden(apierr.Text(err))
			default:
				return nil, apierr.Internal(err)
			}
		}

		scenes := make([]HistorySceneResponse, 0, len(result.Scenes))
		for _, s := range result.Scenes {
			scenes = append(scenes, toHistorySceneResponse(s))
		}
		observations := toHistoryObservations(result.Observations)
		return &GetMatchHistoryResponse{
			Body: GetMatchHistoryResponseBody{
				Scenes: scenes, Observations: observations, Characters: historyCharacters(scenes, observations, result.Characters),
			},
		}, nil
	}
}

func toHistorySceneResponse(s matchUC.HistoryScene) HistorySceneResponse {
	rounds := make([]HistoryRoundResponse, 0, len(s.Rounds))
	for _, r := range s.Rounds {
		rounds = append(rounds, toHistoryRoundResponse(r))
	}
	return HistorySceneResponse{
		UUID: s.UUID, Category: s.Category, BriefDesc: s.BriefDesc,
		CreatedAt:             s.CreatedAt.Format(time.RFC3339Nano),
		FinishedAt:            formatTimePtr(s.FinishedAt),
		BriefFinalDescription: s.BriefFinalDescription,
		StoryStartedAt:        formatStoryPtr(s.StoryStartedAt),
		StoryFinishedAt:       formatStoryPtr(s.StoryFinishedAt),
		Rounds:                rounds,
	}
}

func toHistoryRoundResponse(r matchUC.HistoryRound) HistoryRoundResponse {
	turns := make([]HistoryTurnResponse, 0, len(r.Turns))
	for _, t := range r.Turns {
		turns = append(turns, toHistoryTurnResponse(t))
	}
	events := make([]HistoryEventResponse, 0, len(r.Events))
	for _, e := range r.Events {
		if ev, ok := toHistoryEventResponse(e); ok {
			events = append(events, ev)
		}
	}
	return HistoryRoundResponse{
		UUID: r.UUID, Mode: r.Mode,
		CreatedAt:  r.CreatedAt.Format(time.RFC3339Nano),
		FinishedAt: formatTimePtr(r.FinishedAt),
		Counted:    r.Counted,
		Drained:    r.Drained,
		Turns:      turns,
		Events:     events,
	}
}

// toHistoryEventResponse maps one round event; false for an entry whose Kind and pointer
// disagree, which the use case never builds.
func toHistoryEventResponse(e matchUC.HistoryEvent) (HistoryEventResponse, bool) {
	switch {
	case e.Kind == matchUC.HistoryEventMapEntered && e.MapEntry != nil:
		return HistoryEventResponse{UUID: e.MapEntry.UUID, Kind: string(e.Kind), CreatedAt: e.At.Format(time.RFC3339Nano), Payload: e.MapEntry.Payload}, true
	case e.Kind == matchUC.HistoryEventRoundModeChanged && e.RoundModeChange != nil:
		return HistoryEventResponse{
			UUID: e.RoundModeChange.UUID, Kind: string(e.Kind),
			CreatedAt: e.At.Format(time.RFC3339Nano),
			Payload:   e.RoundModeChange.Payload,
		}, true
	case (e.Kind == matchUC.HistoryEventClockStarted || e.Kind == matchUC.HistoryEventClockAdjusted ||
		e.Kind == matchUC.HistoryEventClockRealTime) && e.ClockChange != nil:
		return HistoryEventResponse{
			UUID: e.ClockChange.UUID, Kind: string(e.Kind),
			CreatedAt: e.At.Format(time.RFC3339Nano),
			Payload:   e.ClockChange.Payload,
		}, true
	case e.Kind == matchUC.HistoryEventMasterAction && e.MasterAction != nil:
		ma := toHistoryMasterActionResponse(*e.MasterAction)
		return HistoryEventResponse{
			UUID: e.MasterAction.UUID, Kind: string(e.Kind),
			CreatedAt:    e.At.Format(time.RFC3339Nano),
			MasterAction: &ma,
		}, true
	case e.Kind == matchUC.HistoryEventActionCancelled && e.CancelledAction != nil:
		ca := e.CancelledAction
		actor := ca.ActorUUID
		out := HistoryEventResponse{
			UUID: ca.UUID, Kind: string(e.Kind),
			CreatedAt: e.At.Format(time.RFC3339Nano),
			ActorID:   &actor,
			ByStatus:  ca.ByStatus, BlockedBy: ca.BlockedBy, Denied: ca.Denied,
		}
		// The cut the use case granted, as an actionwire level; anything else — the zero value
		// included — keeps the action off the wire even if one were set.
		if ca.Action != nil {
			switch ca.Cut {
			case matchUC.CancelledActionCutFull:
				w := actionwire.From(*ca.Action, actionwire.Full)
				out.Action = &w
			case matchUC.CancelledActionCutDeclaration:
				w := actionwire.From(*ca.Action, actionwire.Declaration)
				out.Action = &w
			}
		}
		return out, true
	case e.Kind == matchUC.HistoryEventStatusEffect && e.StatusEffect != nil:
		se := toHistoryStatusEffectResponse(*e.StatusEffect)
		return HistoryEventResponse{
			UUID: e.StatusEffect.UUID, Kind: string(e.Kind),
			CreatedAt:    e.At.Format(time.RFC3339Nano),
			StatusEffect: &se,
		}, true
	case e.Kind == matchUC.HistoryEventStatusTick && e.StatusTick != nil:
		return HistoryEventResponse{
			UUID: e.StatusTick.ID, Kind: string(e.Kind),
			CreatedAt:  e.At.Format(time.RFC3339Nano),
			StatusTick: toHistoryStatusTickResponse(*e.StatusTick),
		}, true
	case e.Kind == matchUC.HistoryEventSkillTestBatch && e.SkillTestBatch != nil:
		return HistoryEventResponse{
			UUID: e.SkillTestBatch.Batch.ID, Kind: string(e.Kind),
			CreatedAt:      e.At.Format(time.RFC3339Nano),
			SkillTestBatch: toHistorySkillTestBatch(*e.SkillTestBatch),
		}, true
	default:
		return HistoryEventResponse{}, false
	}
}

// historyMasterBatch e historyPlayerBatch são o lote do WS mais automaticTests: o único campo do
// lote que o skill_test_batch_updated ao vivo não tem (ao vivo, o teste chega em automatic_tests).
type historyMasterBatch struct {
	skilltestwire.MasterBatch
	AutomaticTests []any `json:"automaticTests"`
}

type historyPlayerBatch struct {
	skilltestwire.PlayerBatch
	AutomaticTests []any `json:"automaticTests"`
}

// toHistorySkillTestBatch dá ao lote a forma do WS: o mestre, o lote inteiro; o jogador, os
// testes que o caso de uso deixou passar. O autoFailedBy do jogador sai sempre vazio ("um status
// que ele não conhece"): o histórico não sabe quais efeitos ele via no instante do teste, e a
// falha fechada é a forma segura (no WS a sala filtra pelos efeitos vistos naquele momento).
// Mais os testes automáticos do lote (o atordoamento da falha), sempre lista.
func toHistorySkillTestBatch(h matchUC.HistorySkillTestBatch) any {
	auto := toAutomaticTests(h.AutomaticTests, uuid.Nil)
	if h.Master {
		return historyMasterBatch{MasterBatch: skilltestwire.MasterBatchOf(&h.Batch), AutomaticTests: auto}
	}
	out := skilltestwire.PlayerBatchHeader(&h.Batch)
	for _, v := range h.Views {
		out.Tests = append(out.Tests, skilltestwire.PlayerTestOf(v, nil))
	}
	return historyPlayerBatch{PlayerBatch: out, AutomaticTests: auto}
}

// toAutomaticTests dá a cada teste automático a forma do automatic_tests, como o caso de uso
// decidiu que o leitor o lê. turnID é o turno do golpe (só para cause hit). O autoFailedBy do
// jogador sai vazio, como no lote. Sempre lista.
func toAutomaticTests(tests []matchUC.HistoryAutomaticTest, turnID uuid.UUID) []any {
	out := make([]any, 0, len(tests))
	for _, t := range tests {
		c := t.Check
		if t.Master {
			out = append(out, skilltestwire.AutomaticMasterTestOf(&c, turnID))
			continue
		}
		out = append(out, skilltestwire.AutomaticPlayerTestOf(&c, t.View, nil, turnID))
	}
	return out
}

// toHistoryStatusTickResponse mapeia uma cobrança já cortada pelo caso de uso.
func toHistoryStatusTickResponse(h matchUC.HistoryStatusTick) *HistoryStatusTickResponse {
	chars := make([]HistoryTickCharacterResponse, 0, len(h.Characters))
	for _, c := range h.Characters {
		chars = append(chars, HistoryTickCharacterResponse{CharacterID: c.CharacterID, HPLost: c.HPLost, Died: c.Died})
	}
	return &HistoryStatusTickResponse{
		Cause: string(h.Cause), From: clock.FormatStory(h.From), To: clock.FormatStory(h.To),
		Characters: chars, Tests: toAutomaticTests(h.Tests, uuid.Nil),
		RefundedAt: formatTimePtr(h.RefundedAt),
	}
}

// toHistoryStatusEffectResponse mapeia um evento de status; a visibilidade só entra quando o
// caso de uso deu Public (o mestre).
func toHistoryStatusEffectResponse(h matchUC.HistoryStatusEffect) HistoryStatusEffectResponse {
	w := statuswire.From(h.Effect)
	if h.Public != nil {
		vis := statuswire.VisibilityOf(h.Effect.Audience)
		public := *h.Public
		w.Visibility, w.Public = &vis, &public
	} else {
		// O caso de uso já cortou as referências de quem segura ou controla.
		// Eventos manuais ainda não guardam a visão de quem segura ou controla.
		statuswire.ForPlayer(&w, nil)
	}
	return HistoryStatusEffectResponse{
		UUID: h.UUID, Change: string(h.Change), CharacterID: h.Effect.CharacterID,
		TurnID: h.TurnUUID, ActionID: h.ActionID, Revealed: h.Revealed, TickID: h.TickID,
		HappenedAt:   h.HappenedAt.Format(time.RFC3339Nano),
		StatusEffect: w,
	}
}

// toHistoryMasterActionResponse maps one already-projected master action. Record.Views is
// dropped here for every reader — see HistoryMasterActionResponse.
func toHistoryMasterActionResponse(r masteraction.Record) HistoryMasterActionResponse {
	return HistoryMasterActionResponse{
		UUID: r.UUID, Kind: string(r.Kind), TurnID: r.TurnUUID,
		HappenedAt: r.HappenedAt.Format(time.RFC3339Nano),
		Content:    r.Content,
	}
}

func toHistoryTurnResponse(t matchUC.HistoryTurn) HistoryTurnResponse {
	// WHERE pieces went is cut after From, by what the use case read off what this reader saw
	// live (MoveSight, ShownReactionMoves, ShownLandings) — the order room.go's
	// turnActionWireLocked applies the live gate in. Every one of them defaults to hidden: a
	// HistoryTurn that never went through the use case reveals nothing. MoveViews/LandingViews
	// themselves are never mapped: who saw what is not table data.
	reactions := make([]HistoryReactionResponse, 0, len(t.Reactions))
	for _, r := range t.Reactions {
		wr := actionwire.From(r, actionwire.Full)
		// A reaction never carries From (see actionwire.Move.From); its Position is where an
		// escape tried, or managed, to put the piece.
		if wr.Move != nil && !t.ShownReactionMoves[r.GetID()] {
			wr.Move.Position = nil
		}
		hr := HistoryReactionResponse{Action: wr}
		if hc, ok := t.ReactionChains[r.GetID()]; ok {
			hr.Chain = toHistoryChain(&hc)
		}
		if at, ok := t.ReactionOpenedAt[r.GetID()]; ok {
			hr.OpenedAt = at.Format(time.RFC3339Nano)
		}
		reactions = append(reactions, hr)
	}
	masterActions := make([]HistoryMasterActionResponse, 0, len(t.MasterActions))
	for _, ma := range t.MasterActions {
		masterActions = append(masterActions, toHistoryMasterActionResponse(ma))
	}
	statusEffects := make([]HistoryStatusEffectResponse, 0, len(t.StatusEffects))
	for _, se := range t.StatusEffects {
		statusEffects = append(statusEffects, toHistoryStatusEffectResponse(se))
	}
	skillTestBatches := make([]any, 0, len(t.SkillTestBatches))
	for _, b := range t.SkillTestBatches {
		skillTestBatches = append(skillTestBatches, toHistorySkillTestBatch(b))
	}
	act := actionwire.From(t.Action, actionwire.Full)
	if act.Move != nil {
		switch t.MoveSight {
		case matchUC.MoveSightWhole:
		case matchUC.MoveSightOrigin:
			act.Move.Position = nil
		default:
			act.Move.From, act.Move.Position = nil, nil
		}
	}
	res := toTurnResolutionResponse(t.Resolution, t.Master)
	if res != nil {
		if r := res.Return; r != nil && r.Final > 0 {
			if st, ok := t.Stuns[r.ActorID]; ok {
				r.Stun = toStunResponse(st)
			}
		}
		for i := range res.Targets {
			if r := res.Return; r != nil && r.Final > 0 && res.Targets[i].TargetID == r.ActorID {
				continue
			}
			if st, ok := t.Stuns[res.Targets[i].TargetID]; ok {
				res.Targets[i].Stun = toStunResponse(st)
			}
		}
		for i := range res.Counterattacks {
			strike := &res.Counterattacks[i]
			stuns := t.CounterStuns[strike.ActionID]
			if st, ok := stuns[strike.Result.TargetID]; ok {
				strike.Result.Stun = toStunResponse(st)
			}
			if r := strike.Return; r != nil {
				if st, ok := stuns[r.ActorID]; ok {
					r.Stun = toStunResponse(st)
				}
			}
			if esc := strike.Result.Escape; esc != nil && !t.ShownLandings[strike.Result.TargetID] {
				esc.Landing = nil
			}
		}
		// After awaitsMaster was derived from the real landing: a landing withheld from this
		// reader is not a landing the master never chose.
		for i := range res.Targets {
			if esc := res.Targets[i].Escape; esc != nil && !t.ShownLandings[res.Targets[i].TargetID] {
				esc.Landing = nil
			}
		}
	}
	return HistoryTurnResponse{
		UUID:             t.UUID,
		CreatedAt:        t.CreatedAt.Format(time.RFC3339Nano),
		FinishedAt:       t.FinishedAt.Format(time.RFC3339Nano),
		StoryAt:          formatStoryPtr(t.StoryAt),
		Action:           HistoryActionResponse{Action: act, Chain: toHistoryChain(t.ActionChain)},
		Reactions:        reactions,
		Resolution:       res,
		MasterActions:    masterActions,
		StatusEffects:    statusEffects,
		SkillTestBatches: skillTestBatches,
		AutomaticTests:   toAutomaticTests(t.AutomaticTests, t.UUID),
		ConcealedBy:      t.ConcealedBy,
	}
}

// WallResultResponse is one wall's outcome in a recorded turn.
type WallResultResponse struct {
	WallID          string `json:"wallId"`
	Kind            string `json:"kind"`
	EffectiveDamage int    `json:"effectiveDamage"`
	Failure         string `json:"failure,omitempty"`
}

func toTurnResolutionResponse(res *service.TurnResolution, master bool) *TurnResolutionResponse {
	if res == nil {
		return nil
	}
	out := &TurnResolutionResponse{
		FeintActionID: res.FeintActionID,
		IsSettled:     res.IsSettled,
		Action: RollResultResponse{
			SkillName: res.ActionResult.SkillName, SkillValue: res.ActionResult.SkillValue,
			DiceRolled: res.ActionResult.DiceRolled, Total: visibleTotal(res.ActionResult.Total, res.HitTotalHidden),
			IsCritical: res.ActionResult.IsCritical, IsCriticalFailure: res.ActionResult.IsCriticalFailure,
			Margin: res.ActionResult.Margin,
		},
		Targets:          make([]CharacterResultResponse, 0, len(res.CharacterResults)),
		DamageSkill:      res.DamageSkill,
		HiddenTargetsHit: res.HiddenTargetsHit,
	}
	out.Return = toReturnResponse(res.Return)
	for _, wr := range res.WallResults {
		out.Walls = append(out.Walls, WallResultResponse{
			WallID: wr.UpdatedWall.ID, Kind: string(wr.Kind), EffectiveDamage: wr.EffectiveDamage, Failure: wr.Failure,
		})
	}
	for _, cr := range res.CharacterResults {
		target := toCharacterResponse(cr, master)
		target.HitTotal = res.TargetHitTotal(cr)
		out.Targets = append(out.Targets, target)
	}
	for _, strike := range res.Counterattacks {
		result := toCharacterResponse(strike.Result, master)
		result.HitTotal = visibleTotal(strike.Result.Hit.Total, strike.HitTotalHidden)
		out.Counterattacks = append(out.Counterattacks, CounterattackResponse{ActionID: strike.ActionID, ActorID: strike.ActorID, Result: result, Return: toReturnResponse(strike.Return)})
	}
	for _, pr := range res.PendingReactions {
		out.PendingReactions = append(out.PendingReactions, PendingReactionResponse{
			ReactToID: pr.ReactToID, ReactionID: pr.ReactionID, ActorID: pr.ActorID, Kind: pr.Kind,
		})
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, ResolutionErrorResponse{
			Subject: e.Subject, Kind: string(e.Kind), Detail: e.Detail,
		})
	}
	return out
}

// visibleTotal é um total no fio; nil = a projeção o tirou deste leitor.
func visibleTotal(total int, hidden bool) *int {
	if hidden {
		return nil
	}
	return &total
}

func toReturnedDamageResponse(r *service.ReturnedDamage, master bool) *ReturnedDamageResponse {
	if r == nil {
		return nil
	}
	out := &ReturnedDamageResponse{Raw: r.Raw, Final: r.Final}
	if master {
		out.Defense = skilltestwire.OutcomeOf(&r.Defense)
	} else {
		total := r.Defense.Total
		out.DefenseTotal = &total
	}
	return out
}

func toEscapeResultResponse(e *service.EscapeResult) *EscapeResultResponse {
	if e == nil {
		return nil
	}
	out := &EscapeResultResponse{
		Escaped: e.Escaped, MovePassed: e.MovePassed, DodgePassed: e.DodgePassed,
		AwaitsMaster: !e.Escaped && e.Landing == nil,
	}
	if e.Landing != nil {
		pos := *e.Landing
		out.Landing = &pos
	}
	return out
}

func toReactionResultResponse(cr service.CharacterResult) *ReactionResultResponse {
	if cr.ReactionKind == "" {
		return nil
	}
	return &ReactionResultResponse{
		Kind: cr.ReactionKind, Total: visibleTotal(cr.ReactionTotal, cr.ReactionTotalHidden), ReactionID: cr.ReactionID,
		Rung: string(cr.Ladder.Rung), Margin: cr.Ladder.Margin, Difference: cr.Ladder.Difference,
		StopsAttack: cr.ReactionStopsAttack,
	}
}

// toModifierResponses projects a reaction's payouts. It does NOT decide what a viewer may
// see — service.ProjectResolution already did — so this is a pure mapping. Keeping the
// deny-list in one place is what stops this surface and the WebSocket one from drifting.
func toModifierResponses(ms []domainMatch.Modifier) []ModifierResponse {
	if len(ms) == 0 {
		return nil
	}
	out := make([]ModifierResponse, 0, len(ms))
	for _, m := range ms {
		out = append(out, ModifierResponse{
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

func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.RFC3339Nano)
	return &s
}

// formatStoryPtr formata um tempo da história (ingênuo, sem Z); nil fica nil (omitido).
func formatStoryPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := clock.FormatStory(*t)
	return &v
}

type CounterattackResponse struct {
	ActionID uuid.UUID               `json:"actionId"`
	ActorID  uuid.UUID               `json:"actorId"`
	Result   CharacterResultResponse `json:"result"`
	Return   *ReturnResponse         `json:"return,omitempty"`
}

func toCharacterResponse(cr service.CharacterResult, master bool) CharacterResultResponse {
	return CharacterResultResponse{
		TargetID: cr.TargetID, Avoided: cr.Avoided || cr.AttackStopped, AttackStopped: cr.AttackStopped, Defended: cr.Defended,
		DodgeTotal: visibleTotal(cr.Dodge.Total, cr.ReactionTotalHidden), DefenseTotal: cr.Defense.Total,
		RawDamage: cr.RawDamage, DefenseApplied: cr.DefenseApplied,
		ProjectedDamage: cr.EffectiveDamage,
		Returned:        toReturnedDamageResponse(cr.Returned, master),
		Grab:            skilltestwire.GrabOf(cr.Grab, master),
		Reaction:        toReactionResultResponse(cr),
		Payouts:         toModifierResponses(cr.Payouts),
		Escape:          toEscapeResultResponse(cr.Escape),
		CriticalDamage:  cr.CriticalDamage, Dies: cr.Dies,
	}
}

func toReturnResponse(r *service.ReturnResult) *ReturnResponse {
	if r == nil {
		return nil
	}
	return &ReturnResponse{ActorID: r.ActorID, Final: r.Final, Dies: r.Dies}
}
