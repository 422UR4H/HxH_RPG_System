package service

import (
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/item"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/battle"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// TargetKind identifies the entity type a UUID refers to in an active match.
type TargetKind string

const (
	TargetKindCharacter   TargetKind = "character" // checked first in CategorizeTarget
	TargetKindWallSegment TargetKind = "wall_segment"
	TargetKindUnknown     TargetKind = "unknown"
	// TODO: TargetKindFloorTile, TargetKindItem — future phases
)

// ResolutionErrorKind names one way a resolution can fail to compute part of itself. These
// are ENGINE faults, never game outcomes: a dodge that missed is not an error, a target the
// engine cannot classify is.
type ResolutionErrorKind string

const (
	// ResolutionErrUnknownTarget is an action target that CategorizeTarget could not place —
	// neither a character nor a wall. It used to hit an empty `case TargetKindUnknown` and
	// evaporate, leaving a turn that targeted a ghost indistinguishable from one that
	// targeted nothing.
	ResolutionErrUnknownTarget ResolutionErrorKind = "unknown_target"
	// ResolutionErrMissingSheet is a character on the board whose CharacterSheet was not in
	// ResolveInput.Sheets. It used to be a bare `return false` out of resolveCharacterStep,
	// which skipped the target silently and let the chain walk on as if they had never been
	// aimed at.
	ResolutionErrMissingSheet ResolutionErrorKind = "missing_sheet"
	// ResolutionErrNoAttack is a defensive guard: resolveCharacterStep is only ever reached
	// from inside `if a.Attack != nil`, so this cannot fire today. It exists so that the
	// guard cannot become the next silent drop if that call site ever changes.
	ResolutionErrNoAttack ResolutionErrorKind = "no_attack"
)

// ResolutionError is one engine fault, as the resolution reports it.
//
// It is DATA on the resolution rather than an error returned from Resolve, because a
// resolution with one hole in it is still worth every other number it computed — the same
// containment trade-off FindMatchHistory makes for one unreadable row. Resolve stays total:
// it always returns a resolution, and the faults ride along in it.
type ResolutionError struct {
	// Subject is the UUID the engine could not resolve — the unclassifiable target, or the
	// character whose sheet was missing.
	Subject uuid.UUID
	Kind    ResolutionErrorKind
	// Detail is free text for a human reading the log or the master's client. It is never
	// parsed.
	Detail string
}

func (e ResolutionError) Error() string {
	return string(e.Kind) + ": " + e.Subject.String() + " (" + e.Detail + ")"
}

// TargetReader allows TurnResolver to categorize and read action targets
// without importing matchsession (prevents circular imports).
// *matchsession.MatchSession implements this interface implicitly.
type TargetReader interface {
	CategorizeTarget(id uuid.UUID) TargetKind
	GetWall(id string) (mapentity.WallSegment, bool)
}

// WallResultKind discriminates attack vs interact outcomes in WallResult.
type WallResultKind string

const (
	WallResultKindAttack   WallResultKind = "attack"
	WallResultKindInteract WallResultKind = "interact"
)

// WallResult is the computed outcome of one player action targeting a wall.
//
// When it lands differs by kind, like a move and a blow on a character: an INTERACT is applied
// when the turn opens (the door opens with the step that reaches it), an ATTACK when the turn
// closes, with the characters' damage — so the master's edits to the damage reach the wall too,
// and the projection recomputed after each reaction never counts a blow twice.
type WallResult struct {
	UpdatedWall     mapentity.WallSegment
	EffectiveDamage int
	ReboundDamage   int // melee rebound candidate; TODO: apply to actor if melee, subtract actor Defense
	Kind            WallResultKind
	// Failure is why an interact changed nothing ("" = it changed the wall): "locked" for a
	// character trying a locked passage, "noRoll" for lockpick/examine (the roll chain does
	// not run yet), "notApplicable" for anything else. UpdatedWall is then the wall as it was.
	// Only the result's readers see it; nothing is applied to the board.
	Failure string
	// Leitores da porta secreta na abertura da interação ou na queda do golpe.
	// O registro é interno e não acompanha a projeção entregue aos jogadores.
	DoorReaders []uuid.UUID
}

// ResolveInput is everything a resolution reads. It is a struct rather than a parameter
// list because the list has already grown twice and will grow again — the match rules and
// the weapon catalogue arrived with the collision, and reactions arrive after it.
type ResolveInput struct {
	FreeRound bool // no livre, o repelir não gera saldo de duelo
	Turn      *turn.Turn
	// Sheets is keyed by sheet UUID — the same ID the board pieces carry as CharacterID,
	// and the same ID Action.actorID and Action.TargetID carry.
	Sheets map[uuid.UUID]*csSheet.CharacterSheet
	// Statuses is keyed the same way as Sheets. Each character's ModifierLedger is read
	// (never written) while resolving their reaction — a closed dodge's reserve from an
	// earlier turn only does anything if a later resolution can see it. nil, or a missing
	// entry, reads as an empty ledger: Resolve stays pure either way.
	Statuses map[uuid.UUID]*match.CharacterStatus
	// ActLedgers é o que cada reação enviada gastou das mecânicas do fluxo disputado, pelo id
	// da reação (a sessão os guarda no gasto). Uma reação com entrada aqui lê este ledger no
	// lugar do vivo do alvo: a reserva da esquiva fechada que uma fuga gastou continua pesando
	// na esquiva dela. Lido, nunca escrito; nil = nenhuma gastou.
	ActLedgers map[uuid.UUID]*match.ModifierLedger
	Targets    TargetReader // nil disables target routing
	// Com nil, calcula a interação na abertura. Uma lista vazia registra que não houve
	// interação, por exemplo se a corrente pulou o passo ou a parede já caiu.
	InteractionsAtOpen []WallResult
	CanUseSecretDoor   func(*action.Action, mapentity.WallSegment) bool
	Rules              match.MatchRules
	Weapons            *item.WeaponsManager
	// Effects são os efeitos de status de cada personagem, pela mesma chave de Sheets. Pesam
	// nas rolagens que a resolução deriva (statuseffect.RollEffectOf): o acerto lê os do
	// atacante, a reação os do alvo. nil, ou uma entrada ausente, é "sem efeitos".
	Effects map[uuid.UUID][]statuseffect.Effect
	// DefenseEffects inclui a Guarda particular só contra o autor deste golpe.
	DefenseEffects func(defender, attacker uuid.UUID) []statuseffect.Effect
}

func (in ResolveInput) defenseEffects(defender, attacker uuid.UUID) []statuseffect.Effect {
	if in.DefenseEffects != nil {
		return in.DefenseEffects(defender, attacker)
	}
	return in.Effects[defender]
}

// TurnResolution is the snapshot of a Turn's result — character combat, wall
// interactions, or any mix thereof.
//
// It is a DRY RUN. Nothing here has been applied to a sheet. The master sees the projected
// HP reduction from the first resolution onward, and the real application happens once, at
// turn close. That is what lets the collision be recomputed on every reaction without
// applying damage several times.
//
// Cada golpe guarda as respostas em CharacterResult. A ação principal
// usa CharacterResults e os contra-ataques usam Counterattacks, um
// resultado por golpe, mesmo quando a ação principal caiu.
type TurnResolution struct {
	// O autor do golpe vem da ação do turno, inclusive na leitura do histórico.
	// Serve à projeção do repelir e não é um campo da mensagem.
	AttackerID uuid.UUID
	// A revelação acompanha o turno liquidado mesmo se a sala já abriu outro.
	// O autor permite aplicar o corte de Escondido antes de enviar o id.
	FeintActionID, FeintActorID uuid.UUID
	// HitTotalHidden: o total do acerto saiu desta cópia (Viewer.HideHitTotal). Só a projeção de um
	// jogador o liga; não é gravado.
	HitTotalHidden   bool
	Return           *ReturnResult
	ActionResult     RollResult
	CharacterResults []CharacterResult
	Counterattacks   []CounterattackResult
	Blows            []*battle.Blow
	WallResults      []WallResult
	IsSettled        bool
	// DamageSkill identifica o dano comum (Force) ou o esmagamento (Grab).
	DamageSkill string
	// Conditions is every master condition in force on the turn — filled only while the turn
	// is OPEN, when the whole resolution is the master's. It is how a master who reloads
	// mid-edit finds what they had set (match_full_state.resolution is a fresh Resolve). Not
	// persisted: the conditions already live in the actions table, inside each RollCheck, and a
	// second copy in turns.resolution would be one that can diverge. ProjectResolution strips
	// it for anyone but the master.
	Conditions []CheckCondition
	// PendingReactions contém as reações que o mestre ainda pode abrir.
	// As respostas de um contra-ataque aguardam a abertura dele.
	// Também inclui as padrão e "nada". Mesmo sem abrir, elas entram no
	// cálculo depois das que o mestre já abriu (buildChainOrder).
	PendingReactions []PendingReaction
	// Errors is every engine fault this resolution hit — see ResolutionError. Empty on a
	// clean resolution, which is the overwhelmingly common case; a non-empty list means part
	// of the collision could NOT be computed, and the numbers above are therefore incomplete
	// rather than merely uneventful. It is master-only on the wire (see the WS contract):
	// these are diagnostics about the engine, not facts about the fiction.
	Errors []ResolutionError
	// HiddenTargetsHit é quantos golpes ACERTARAM um alvo Escondido que o leitor não percebe —
	// só o número, preenchido por ProjectResolution numa cópia projetada (nunca na resolução do
	// mestre nem na original). Quem lê não recebe id, número, reação nem posição do atingido: o
	// front mostra "Desconhecido 1..N" a partir da contagem (dono do produto, D2). Um alvo que
	// esquivou, aparou ou foi barrado antes na cadeia não conta: a mesa não pode saber que havia
	// alguém ali.
	HiddenTargetsHit int
	// DiceShort é cada teste que esta resolução leu com menos dados do que o viés pede (ver
	// DiceShortage). A sessão tira os que faltam e resolve de novo (MatchSession.ResolveTurn),
	// então uma resolução que sai da sessão o traz vazio. Nunca vai ao fio nem é gravado.
	DiceShort []DiceShortage
}

// PendingReaction is one attached-but-not-yet-opened reaction, as the master needs to choose
// among them: who answered, with what, and the ID open_reaction expects back.
type PendingReaction struct {
	ReactToID  uuid.UUID
	ReactionID uuid.UUID
	ActorID    uuid.UUID
	Kind       string
	// Arrival is the reaction's place in the order the reactions of this turn were attached
	// (1 = first), counting the opened ones too.
	Arrival int
	// Speed is the reaction's key — the same number that orders the action queue: its speed on
	// the bars it charges (the slower one, for an escape that charges two). Nil for a reaction
	// that charges no bar (dodge, closed dodge, nothing): it rolls no speed.
	Speed *int
	// SystemBias is the engine's own advantage/disadvantage on this reaction's speeds
	// (action.Action.SystemBias): -1 when it swapped out a queued action. The master reads it
	// to know what the system already applied before adding a condition of their own.
	SystemBias int
	// Seated is true for the default reaction the engine seated for a target that has not
	// answered yet — the master can tell "still silent" from "chose the default".
	Seated bool
}

// reactionKey is the speed a reaction entered the round with — the lowest across the bars it
// charges, like a combined action, which happens at the time of its slower half. Nil when it
// charges none.
func reactionKey(r action.Action) *int {
	if len(r.Bars()) == 0 {
		return nil
	}
	key := r.OrderSpeed()
	return &key
}

// RollResult holds the outcome of a single dice roll check.
type RollResult struct {
	SkillName  string
	SkillValue int
	DiceRolled []int
	Total      int
	// Os sinalizadores de crítico viajam intactos. O Total já traz a regra do crítico
	// (Derive → MatchRules.CriticalTotal: dobra no crítico, metade na falha crítica); o
	// resolvedor não mexe no total de novo. O crítico do acerto é lido pela regra do dano:
	// dobra o dano final de cada alvo e o de uma parede (MatchRules.CriticalDamage).
	IsCritical        bool
	IsCriticalFailure bool
	// Margin is nil until an opposed roll gives this test a CD.
	Margin *int
	// AutoFailed: um efeito de status fez o teste falhar sem rolar (RollOutcome.AutoFailed).
	AutoFailed bool
}

// CharacterResult is the computed outcome of one attack against one character.
type CharacterResult struct {
	Grab     *GrabOutcome
	Returned *ReturnedDamage
	TargetID uuid.UUID
	Hit      RollOutcome
	Dodge    RollOutcome
	// Defense is the zero value when the dodge already stopped the attack.
	Defense RollOutcome
	// Avoided is true when the blow did not land on this target at all — a dodge cleared it,
	// or a repel stopped it here. It is NOT "dodged": a successful repel and a closed escape
	// set it too, and neither is a dodge. Ask ReactionKind if the distinction matters.
	Avoided  bool
	Defended bool
	// Escape is nil outside the three escapes (ReactionKind.Displaces()). See EscapeResult's
	// own doc — Landing is filled by the resolver from the turn's escapeLanding, never by
	// ResolveReaction.
	Escape *EscapeResult

	// ReactionKind is what this target answered with — "default" for the passives the engine
	// seated, "" only when the turn holds no reaction for them at all.
	ReactionKind string
	// ReactionOpened is whether the master gave this reaction the floor. An unopened reaction
	// is in the calculation all the same; it only collides after every opened one.
	ReactionOpened bool
	// Ladder is the zero value outside a repel.
	Ladder LadderOutcome
	// AttackStopped is true when a repel earlier in the chain already stopped this attack
	// before it reached this target. Their own reaction above still resolved and still
	// narrates — stopping is not cancelling — it simply could not be hit any more.
	AttackStopped bool
	// ReactionStopsAttack is true when THIS target's OWN reaction stopped the attack — a
	// repel that cleared the ladder. Do not confuse this
	// with AttackStopped: that one reads the INCOMING chain state, whether someone earlier
	// in the walk already stopped it before it reached this target. This one is the verdict
	// on this target's own answer. A target can have AttackStopped false and
	// ReactionStopsAttack true (their repel is what stopped it going further), or
	// AttackStopped true and ReactionStopsAttack false (an earlier repel stopped it before
	// they even got a swing to answer).
	ReactionStopsAttack bool
	// ReactionSystemBias is the opened reaction's SystemBias (see PendingReaction.SystemBias).
	ReactionSystemBias int
	// ReactionTotal is the reaction's own roll total, whichever kind it was — the dodge
	// family's Dodge.Total, or a repel's own total (which CharacterResult otherwise has no
	// place for: ResolveReaction's Repel RollOutcome is not copied onto this struct the way
	// Dodge and Defense are). Computed once here, at the one place that already knows which
	// roll a given kind reads, so a consumer (the WS payload) does not have to know the
	// kind-to-roll mapping — or worse, reconstruct the number by algebra off Ladder.Margin.
	ReactionTotal int
	// ReactionTotalHidden: ReactionTotal e Dodge.Total saíram desta cópia (Viewer.HideReactionTotals).
	// Só a projeção de um jogador o liga; não é gravado.
	ReactionTotalHidden bool
	// ReactionID is the attached reaction's own Action ID — the zero value only when the turn
	// holds no reaction for this target. It is the identifier
	// MatchSession.OpenReaction expects on a later open_reaction; without projecting it here,
	// the wire never tells the master what to send back, and open_reaction becomes
	// unreachable from a real client that only ever sees TargetID and ReactionKind. Read
	// straight off step.reaction, the one place resolveCharacterStep already holds the actual
	// attached Action rather than just its derived kind/total.
	ReactionID uuid.UUID
	// Payouts is what this target's own reaction earned — a closed dodge's reserve, a
	// repel's bonus or penalty. Written into their ledger once, at turn close, alongside the
	// damage (see MatchSession.applyResolution, which reads this field by TargetID directly
	// — there is deliberately no second, resolution-level list to keep in sync with it).
	Payouts []match.Modifier

	DamageDice     []int
	RawDamage      int
	DefenseApplied int
	// EffectiveDamage é o dano final deste alvo — já dobrado num acerto crítico
	// (MatchRules.CriticalDamage), depois de toda redução.
	EffectiveDamage int
	// CriticalDamage diz que o acerto crítico dobrou o dano final deste alvo (só quando havia
	// dano: 0 continua 0).
	CriticalDamage bool
	// Dies diz que, aplicado este dano, o alvo morreria: o HP atual da ficha menos
	// EffectiveDamage fica abaixo do mínimo da barra (−máximo negativo), e ele ainda não está
	// Morto. É leitura da resolução (nada é aplicado aqui); o Morto entra no fechamento do turno.
	Dies bool
	// Stun é o teste de Tenacidade do alvo contra o dano final (o atordoamento depois do dano,
	// E10); nil sem dano final. Leitura da resolução: o Atordoado entra no fechamento do turno
	// (MatchSession.closeOpenTurn), e não entra em quem morre nele.
	Stun *StunOutcome

	Blow *battle.Blow
}

// StunOutcome é o teste de Tenacidade contra o dano final de um alvo. Os dados caem uma vez por
// (golpe, alvo) e ficam no turno (Turn.DiceFor); cada resolução os relê contra o dano final
// dela, então uma edição do mestre no golpe muda a comparação, nunca os dados.
type StunOutcome struct {
	Roll        RollOutcome
	FinalDamage int // a CD
	// Failed: o total ficou abaixo do dano final (empate passa) ou o teste falhou sozinho.
	Failed bool
	// Points são os pontos do Atordoado que a falha põe (ou soma): dano final − total. 0 quando
	// passou.
	Points int
}

// NewStunOutcome lê um teste de atordoamento contra o dano final: passa com total >= dano final.
func NewStunOutcome(roll RollOutcome, finalDamage int) StunOutcome {
	out := StunOutcome{Roll: roll, FinalDamage: finalDamage}
	if roll.AutoFailed || roll.Total < finalDamage {
		out.Failed = true
		out.Points = max(finalDamage-roll.Total, 1)
	}
	return out
}

// TurnResolver is a stateless domain service that calculates Turn resolution
// for any action type: character combat, wall attacks, door interactions, etc.
type TurnResolver struct{}

// Resolve calculates the current resolution snapshot for the given Turn.
//
// It is PURE: every die it needs has already fallen and lives in the action's RollCheck
// Attempts, put there by MatchSession the moment the action arrived. Resolve derives, it
// never rolls. That is what makes it safe to call again on every reaction and on every
// master edit — the master never re-rolls a player's die.
//
// Um teste cujo viés pede mais dados do que caíram é lido com os que existem e informado em
// TurnResolution.DiceShort; quem pode rolar (MatchSession.ResolveTurn) tira os que faltam,
// uma vez, e resolve de novo.
func (tr TurnResolver) Resolve(in ResolveInput) *TurnResolution {
	res := &TurnResolution{}
	if in.Turn == nil {
		return res
	}
	res.IsSettled = in.Turn.GetFinishedAt() != nil
	a := in.Turn.GetAction()
	if res.IsSettled && a.Feint != nil {
		res.FeintActionID, res.FeintActorID = a.GetID(), a.GetActorID()
	}
	if a.Attack != nil && a.Feint == nil {
		res.DamageSkill = enum.Force.String()
		if a.Attack.Grab != "" {
			res.DamageSkill = enum.Grab.String()
		}
	}

	if in.Targets != nil {
		// The character targets are NOT an independent loop over a.TargetID: they are a
		// walk. What leaves one target is what enters the next, in the order the master
		// opened the reactions — see buildChainOrder and ChainState. Wall and unknown
		// targets have no chain to walk; they stay in the second loop, in the attack's own
		// target order, untouched by this.
		//
		// actorSheetMissing reports that fault ONCE, before the walk, rather than letting
		// the per-step guard fire for every target: the actor is one character shared by
		// every step, so N identical entries would be N copies of a single fact — and
		// without their sheet the walk has nothing to derive anyway.
		// Uma corrente que caiu antes do ataque o desfaz: ele não acontece (nenhum passo, nenhum golpe).
		if a.Attack != nil && !a.Chain.Skipped && !tr.actorSheetMissing(in, a, res) {
			tr.resolveStrike(in, a, res)
			// Os dados são os mesmos em todos os passos. A margem da finta
			// pertence só ao alvo enganado. Com vários alvos, o resultado
			// comum não escolhe uma CD nem herda a margem do primeiro.
			if len(res.CharacterResults) > 0 {
				first := res.CharacterResults[0]
				hit := first.Hit
				var cd *int
				if len(res.CharacterResults) == 1 {
					d := first.Dodge.Total
					cd = &d
				} else if a.Chain.Feint.Target != uuid.Nil {
					hit = tr.deriveHit(in, a, in.Sheets[a.GetActorID()], nil)
				}
				res.ActionResult = rollResultOf(hit, cd)
			}
		}

		tr.resolveCounterattacks(in, res)

		// Preserve a ordem de ataque e interação por parede nas novas leituras.
		// Cada ocorrência consome um resultado da abertura, sem alterar a lista da sessão.
		byWall := make(map[string][]int, len(in.InteractionsAtOpen))
		used := make([]bool, len(in.InteractionsAtOpen))
		for i, wr := range in.InteractionsAtOpen {
			id := wr.UpdatedWall.ID
			byWall[id] = append(byWall[id], i)
		}
		for _, targetID := range a.TargetID {
			switch in.Targets.CategorizeTarget(targetID) {
			case TargetKindCharacter:
				// Walked above, in chain order rather than a.TargetID order.

			case TargetKindWallSegment:
				if a.Feint != nil {
					continue
				}
				wall, found := in.Targets.GetWall(targetID.String())
				if !found || wall.Destroyed {
					// Rubble takes nothing: no blow lands on it, no passage is left to open.
					break
				}
				if a.Attack != nil && !a.Chain.Skipped {
					raw, err := tr.rawDamage(in, a)
					if err != nil {
						raw = 0
					}
					// O acerto é derivado uma vez para a parede (sem alvo contra quem ler o
					// ledger, com os efeitos do atacante): o crítico dobra o dano dela também.
					// A falta de dados vai pelo mesmo endereço do ramo de personagens.
					hit := tr.deriveHit(in, a, in.Sheets[a.GetActorID()], nil)
					res.DiceShort = noteShortage(res.DiceShort, DiceRef{ActionID: a.GetID(), Field: action.FieldHit}, hit.Short)
					sdr := ApplyStructuralDamage(wall, raw, hit.IsCritical)
					res.WallResults = append(res.WallResults, WallResult{
						UpdatedWall:     sdr.UpdatedWall,
						EffectiveDamage: sdr.EffectiveDamage,
						ReboundDamage:   sdr.ReboundDamage,
						Kind:            WallResultKindAttack,
					})
				}
				if in.InteractionsAtOpen == nil && a.Interact != nil && !a.Chain.InteractSkipped {
					knows := !PrivateDoor(wall) || in.CanUseSecretDoor != nil && in.CanUseSecretDoor(&a, wall)
					res.WallResults = append(res.WallResults, ResolveWallInteraction(wall, a.Interact, knows))
				}

			case TargetKindUnknown:
				res.Errors = append(res.Errors, ResolutionError{
					Subject: targetID,
					Kind:    ResolutionErrUnknownTarget,
					Detail:  "action target is neither a character nor a wall segment",
				})
			}
			if len(byWall) == 0 {
				continue
			}
			id := targetID.String()
			if pending := byWall[id]; len(pending) > 0 {
				i := pending[0]
				byWall[id] = pending[1:]
				used[i] = true
				res.WallResults = append(res.WallResults, in.InteractionsAtOpen[i])
			}
		}
		// Destruir a porta ou editar os alvos depois não apaga o que já aconteceu.
		for i, wr := range in.InteractionsAtOpen {
			if !used[i] {
				res.WallResults = append(res.WallResults, wr)
			}
		}
	}

	reactions := in.Turn.GetReactions()

	// Attached, not opened: the ones the master can still give the floor to (see
	// PendingReactions' own comment).
	opened := make(map[uuid.UUID]bool, len(in.Turn.OpenedReactionIDs()))
	for _, id := range in.Turn.OpenedReactionIDs() {
		opened[id] = true
	}
	for i, r := range reactions {
		if opened[r.GetID()] || !in.Turn.CanOpenReaction(&r) {
			continue
		}
		pr := PendingReaction{
			ReactToID:  r.ReactToID,
			ReactionID: r.GetID(),
			ActorID:    r.GetActorID(),
			Kind:       string(r.ReactionKind),
			Arrival:    i + 1,
			SystemBias: r.SystemBias,
			Seated:     in.Turn.IsSeated(r.GetID()),
		}
		pr.Speed = reactionKey(r)
		res.PendingReactions = append(res.PendingReactions, pr)
	}
	if !res.IsSettled {
		res.Conditions = turnConditions(in.Turn)
	}
	return res
}

// actorSheetMissing reports whether the attacker's own sheet is absent, recording the fault
// on res when it is. Nothing in the chain can be derived without it: every step reads the
// actor's skill for the shared hit roll.
func (tr TurnResolver) actorSheetMissing(in ResolveInput, a action.Action, res *TurnResolution) bool {
	if cs, ok := in.Sheets[a.GetActorID()]; ok && cs != nil {
		return false
	}
	res.Errors = append(res.Errors, ResolutionError{
		Subject: a.GetActorID(),
		Kind:    ResolutionErrMissingSheet,
		Detail:  "the acting character's sheet was not handed to the resolver",
	})
	return true
}

// actorDamageSkill reads the attacker's skill that measures damage — always Force.
//
// It nil-guards on purpose: the wall branch is NOT behind actorSheetMissing, so an action
// whose actor sheet never reached the resolver arrives here with nothing. Zero is the honest
// answer there, and the missing sheet is already reported as a ResolutionError by the
// character branch when it applies.
func (tr TurnResolver) actorDamageSkill(in ResolveInput, a action.Action) int {
	cs, ok := in.Sheets[a.GetActorID()]
	if !ok || cs == nil {
		return 0
	}
	// TODO(armas): arma de fogo não soma Força — dano só da arma, quando existirem os tipos de dano.
	return skillValueOf(cs, enum.Force.String())
}

// rawDamage soma ao dano da arma e da perícia o bônus da Carga e o ajuste
// do mestre. Só o modificador vale aqui, pois o dano tem um único conjunto
// de dados. O piso zero evita iniciar a transmissão com dano negativo.
// Tanto as paredes quanto os personagens recebem esse mesmo dano bruto.
func (tr TurnResolver) rawDamage(in ResolveInput, a action.Action) (int, error) {
	raw, err := RawDamage(a.Attack.Damage.Attempts.Primary, a.Attack.Weapon, in.Weapons, tr.actorDamageSkill(in, a))
	if err != nil {
		return 0, err
	}
	raw += a.Chain.ChargeBonus
	if c := a.Attack.Damage.Context.Condition; c != nil {
		raw = floorZero(raw + c.Modifier)
	}
	return raw, nil
}

// actorWeaponProficiency reads the attacker's proficiency LEVEL with the weapon this attack
// swings — the number the combat catalogue publishes as proficiencyLevel — which is added to
// the hit, the same way actorDamageSkill is added to the damage.
//
// The weapon decides which proficiency, and Accuracy stays the skill: proficiency is a bonus
// on top of it, not a skill of its own. A nil weapon is the bare-handed blow, so it reads the
// Fist proficiency; a character without that proficiency (or without a sheet here, for the
// same reason actorDamageSkill nil-guards) adds zero, which is the honest answer, not a penalty.
func (tr TurnResolver) actorWeaponProficiency(in ResolveInput, a action.Action) int {
	cs, ok := in.Sheets[a.GetActorID()]
	if !ok || cs == nil || a.Attack == nil || a.Attack.Grab != "" {
		return 0
	}
	name := enum.Fist
	if a.Attack.Weapon != nil {
		name = *a.Attack.Weapon
	}
	p, ok := cs.GetCommonProficiencies()[name]
	if !ok || p == nil {
		return 0
	}
	return p.GetLevel()
}

// seedChain computes ataque₀: the whole attack's raw damage, rolled once when the action
// arrived and never re-rolled. Every target in the walk only ever subtracts from this one
// number — it is not recomputed per target.
func (tr TurnResolver) seedChain(in ResolveInput, a action.Action) ChainState {
	if a.Feint != nil || a.Attack.Grab != "" {
		return ChainState{}
	}
	raw, err := tr.rawDamage(in, a)
	if err != nil {
		return ChainState{}
	}
	return ChainState{Residual: raw}
}

// resolveCharacterStep runs one attack against one target in the walk: the hit, the
// target's reaction (or the passive defaults, when none was opened), what THIS target takes,
// and what the chain leaves for whoever is walked next.
//
// chainIn is the residual the walk carries INTO this target — what this target takes is read
// off chainIn, not off a fresh roll: the attack already happened once, and the chain is what
// is left of it by the time it reaches them.
//
// A non-nil ResolutionError means this target produced NO result and the chain was not
// advanced past them — the caller records the fault and walks on. It is deliberately not a
// plain `error`: the caller has to put the fault on the resolution, and that needs the
// subject's UUID, not a sentence.
//
// short é cada teste deste passo lido com menos dados do que o viés pede (o acerto e os da
// reação do alvo) — ver TurnResolution.DiceShort.
func (tr TurnResolver) resolveCharacterStep(
	in ResolveInput, a action.Action, step chainStep, chainIn ChainState,
) (cr CharacterResult, chainOut ChainState, short []DiceShortage, resErr *ResolutionError) {
	if a.Attack == nil {
		return CharacterResult{}, chainIn, nil, &ResolutionError{
			Subject: step.targetID,
			Kind:    ResolutionErrNoAttack,
			Detail:  "character step reached with no attack on the action",
		}
	}
	actorSheet, okActor := in.Sheets[a.GetActorID()]
	if !okActor || actorSheet == nil {
		return CharacterResult{}, chainIn, nil, &ResolutionError{
			Subject: a.GetActorID(),
			Kind:    ResolutionErrMissingSheet,
			Detail:  "the acting character's sheet was not handed to the resolver",
		}
	}
	targetSheet, okTarget := in.Sheets[step.targetID]
	if !okTarget || targetSheet == nil {
		return CharacterResult{}, chainIn, nil, &ResolutionError{
			Subject: step.targetID,
			Kind:    ResolutionErrMissingSheet,
			Detail:  "the target character's sheet was not handed to the resolver",
		}
	}

	cr = CharacterResult{TargetID: step.targetID}

	// 1. O acerto usa os mesmos dados contra todos, mas a margem da finta só vale no par.
	//    Ledger is deliberately nil here: the duel reserve (repel/parry) modifies
	//    actionSpeed, not the hit — see match.Modifier.Applies — and the closed dodge's
	//    reserve modifies the dodge, which ResolveReaction reads on the target's own side,
	//    not on this roll.
	cr.Hit = tr.deriveHit(in, a, actorSheet, &step.targetID)
	short = noteShortage(nil, DiceRef{ActionID: a.GetID(), Field: action.FieldHit}, cr.Hit.Short)

	// 2. The target's answer — the reaction attached for them, opened or not (the default one
	//    the engine seated, unless they sent their own), the passive defaults when the turn
	//    holds none. This is Task 9's ResolveReaction, reused
	//    rather than re-derived: it is the one place that already knows how every kind of
	//    reaction reads against a hit.
	kind := action.ReactionKind("")
	if step.reaction != nil {
		kind = step.reaction.ReactionKind
	}
	var ledger *match.ModifierLedger
	if st, ok := in.Statuses[step.targetID]; ok && st != nil {
		ledger = &st.Ledger
	}
	if step.reaction != nil {
		if l, ok := in.ActLedgers[step.reaction.GetID()]; ok {
			ledger = l
		}
	}
	out := ResolveReaction(ReactionInput{
		Kind:          kind,
		Grab:          a.Attack.Grab != "",
		Reaction:      step.reaction,
		Target:        targetSheet,
		Ledger:        ledger,
		AttackerID:    a.GetActorID(),
		AttackerSpeed: a.Speed.Result,
		FreeRound:     in.FreeRound,
		HitTotal:      cr.Hit.Total,
		Rules:         in.Rules,
		Effects:       in.defenseEffects(step.targetID, a.GetActorID()),
	})
	short = append(short, out.DiceShort...)
	cr.ReactionKind = string(out.Kind)
	cr.Dodge = out.Dodge
	cr.Defense = out.Defense
	cr.Avoided = out.Avoided || (a.Attack.Grab != "" && cr.Hit.AutoFailed)
	cr.Defended = out.Defended
	cr.Escape = out.Escape
	cr.Ladder = out.Ladder
	cr.Payouts = out.Payouts
	cr.AttackStopped = chainIn.Stopped
	cr.ReactionStopsAttack = out.StopsAttack
	// The repel branch is the one kind whose own RollOutcome CharacterResult does not
	// otherwise keep (see the field comment on ReactionTotal) — every other kind's total is
	// already sitting on cr.Dodge.Total above.
	cr.ReactionTotal = out.Dodge.Total
	if out.Kind == action.ReactRepel {
		cr.ReactionTotal = out.Repel.Total
	}
	if step.reaction != nil {
		cr.ReactionID = step.reaction.GetID()
		cr.ReactionSystemBias = step.reaction.SystemBias
		cr.ReactionOpened = step.opened
	}

	// O acerto falso decide a reação, inclusive a fuga e o saldo do
	// repelir. O golpe imitado não chega ao cálculo de dano ou retorno.
	if a.Feint != nil {
		return cr, chainIn, short, nil
	}

	// 3. What THIS target takes: the chain's current residual, reduced exactly the way a
	//    single-target attack always was (ApplicableDefense/DefenseOutcome.Split) —
	//    unless the chain never reached them at all, stopped earlier by someone else's
	//    repel, or they avoided the blow themselves (a dodge, or a repel that stopped it
	//    here). Either way that is zero, and nothing else here changes.
	//
	//    This is deliberately a SEPARATE computation from step 4's onward reduction, not one
	//    number feeding the other: ApplicableDefense already knows the armed-vs-armed rules
	//    (block entirely, or nothing, for lack of damage types) that decide what THIS target
	//    takes, while the chain's Reduce only ever needs a flat weapon-defense number for
	//    what carries on. Collapsing them would change what a bare-handed default defense
	//    does to an armed attack today — see the single-target test that pins EffectiveDamage
	//    at the full raw value even though Defended is true.
	if a.Attack.Grab != "" {
		short = resolveGrabStep(in, a, step.reaction, &cr, short)
	} else if !chainIn.Stopped && !out.Avoided {
		cr.DamageDice = append([]int(nil), a.Attack.Damage.Attempts.Primary...)
		cr.RawDamage = chainIn.Residual
		def := ApplicableDefense(DefenseInput{
			AttackWeapon: a.Attack.Weapon,
			// The passive defense is always bare-handed. An armed parry needs the target
			// to declare one, which is the repel reaction, handled by ReduceSpread below —
			// not by this per-target damage math.
			DefenseWeapon: nil,
			Defended:      cr.Defended,
			Total:         cr.Defense.Total,
		})
		cr.DefenseApplied = def.Amount
		// O crítico do acerto dobra o dano FINAL deste alvo, depois de toda redução; o resíduo
		// que segue na cadeia (passo 4) não é dobrado — cada alvo dobra o que ele mesmo toma.
		eff, excess := def.Split(cr.RawDamage)
		if raw := ReturnDamage(excess, cr.Hit); raw > 0 && len(short) == 0 {
			cr.Returned = returnedDamage(in, a.GetID(), a.GetActorID(), step.targetID, raw)
			short = noteShortage(short, DiceRef{ActionID: a.GetID(), ReturnSource: step.targetID}, cr.Returned.Defense.Short)
		}
		cr.EffectiveDamage = in.Rules.CriticalDamage(eff, cr.Hit.IsCritical)
		cr.CriticalDamage = cr.Hit.IsCritical && eff > 0
	}
	cr.Dies = dies(targetSheet, cr.EffectiveDamage, in.Effects[step.targetID])
	if cr.EffectiveDamage > 0 && len(short) == 0 {
		// O atordoamento depois do dano (E10): Tenacidade contra o dano final, lida com os status
		// do alvo, dos dados guardados no turno (que a sessão tira na primeira falta).
		stun := tr.deriveStun(in, a.GetID(), step.targetID, targetSheet, cr.EffectiveDamage)
		cr.Stun = &stun
		short = noteShortage(short, DiceRef{ActionID: a.GetID(), StunTarget: step.targetID}, stun.Roll.Short)
	}

	// 4. What the chain leaves for whoever is walked next.
	var defenseWeapon *enum.WeaponName
	if out.Kind == action.ReactRepel && step.reaction != nil && step.reaction.Repel != nil {
		defenseWeapon = step.reaction.Repel.Weapon
	}
	// Armour does not exist in this codebase — there is no armour entity and no sheet field
	// — so the hit row currently subtracts zero. Encoded anyway, exactly as
	// ApplicableDefense encodes the damage-type rows it cannot yet read: the shape is what
	// matters, not the number. Do not invent an armour model to fill it.
	const armour = 0
	chainOut = chainIn.ReduceSpread(a.Attack.Spread, out, weaponDefenseBonus(defenseWeapon, in.Weapons), armour)

	cr.Blow = battle.NewBlow(a.GetActorID(), step.targetID, *a.Attack, nil, nil, nil)
	return cr, chainOut, short, nil
}

// deriveHit deriva o acerto do atacante: Accuracy (ou a perícia da ação) mais a proficiência
// com a arma na mão, a condição do mestre e os efeitos de status do atacante (domínio de
// ataque). against é o alvo do passo da cadeia; nil na parede. Uma ficha ausente lê 0 (o
// ramo de parede não passa por actorSheetMissing).
func (tr TurnResolver) deriveHit(
	in ResolveInput, a action.Action, actorSheet *csSheet.CharacterSheet, against *uuid.UUID,
) RollOutcome {
	skill := 0
	if actorSheet != nil {
		skill = skillValueOf(actorSheet, a.Attack.Hit.SkillName)
	}
	bonus := a.Chain.Bonus
	if against != nil && *against == a.Chain.Feint.Target && a.Feint == nil && !a.HasRealMove() {
		bonus += a.Chain.Feint.Amount
	}
	return RollCalculator{}.Derive(in.Rules, a.Attack.Hit.Attempts, RollInput{
		SkillName: a.Attack.Hit.SkillName,
		// Accuracy plus the proficiency with the weapon in hand: the swing is read on the
		// skill, and knowing the weapon adds to it. Same shape as the damage, which reads
		// the weapon's dice and adds the attacker's Force.
		SkillValue: skill + tr.actorWeaponProficiency(in, a),
		Condition:  a.Attack.Hit.Context.Condition,
		AgainstID:  against,
		Bonus:      bonus,
		Status: StatusRollOf(in.Effects[a.GetActorID()], statuseffect.Test{
			Skill: skillNameOf(a.Attack.Hit.SkillName), Domains: []statuseffect.Domain{statuseffect.DomainAttack},
		}),
	})
}

// deriveStun deriva o teste de Tenacidade do alvo contra o dano final, com os dados que o turno
// guarda para ele (nunca rola: a falta vai em DiceShort).
func (tr TurnResolver) deriveStun(
	in ResolveInput, actionID, targetID uuid.UUID, targetSheet *csSheet.CharacterSheet, finalDamage int,
) StunOutcome {
	roll := RollCalculator{}.Derive(in.Rules, in.Turn.DiceFor(actionID).StunAttempts(targetID), RollInput{
		SkillName:  enum.Tenacity.String(),
		SkillValue: skillValueOf(targetSheet, enum.Tenacity.String()),
		Status:     StatusRollOf(in.Effects[targetID], statuseffect.Test{Skill: enum.Tenacity}),
	})
	return NewStunOutcome(roll, finalDamage)
}

// StatusRollOf é a leitura dos efeitos de status de quem testa para um teste. A sessão lê pela
// mesma função os testes que ela deriva (velocidades e skills[]).
func StatusRollOf(effects []statuseffect.Effect, t statuseffect.Test) StatusRoll {
	e := statuseffect.RollEffectOf(effects, t)
	return StatusRoll{Bias: e.Bias, Penalty: e.Penalty, AutoFail: e.AutoFail, RolledOnly: e.RolledOnly}
}

// skillNameOf atravessa a fronteira string→enum; um nome desconhecido é "sem perícia".
func skillNameOf(name string) enum.SkillName {
	s, err := enum.SkillNameFrom(name)
	if err != nil {
		return ""
	}
	return s
}

// dies diz se o alvo morreria com este dano: HP atual − dano abaixo do mínimo da barra (um
// além dele; ficar no mínimo é vivo). Lê a ficha ao vivo sem escrever nada. Quem já está
// Morto não morre de novo.
func dies(cs *csSheet.CharacterSheet, damage int, effects []statuseffect.Effect) bool {
	for _, e := range effects {
		if e.Kind == statuseffect.KindDead {
			return false
		}
	}
	bar, ok := cs.GetAllStatusBar()[enum.Health]
	if !ok || bar == nil {
		return false
	}
	return bar.GetCurrent()-damage < bar.GetMin()
}

// skillValueOf reads a skill off the sheet, crossing the string→enum boundary. A name the
// sheet does not know contributes 0 rather than failing the whole resolution: the mapper at
// the WS boundary already rejects unknown skill names, so reaching here means an internal
// name, and a resolution that silently drops one test is better than one that drops the turn.
func skillValueOf(cs *csSheet.CharacterSheet, name string) int {
	skillName, err := enum.SkillNameFrom(name)
	if err != nil {
		return 0
	}
	v, err := cs.GetValueForTestOfSkill(skillName)
	if err != nil {
		return 0
	}
	return v
}

// rollResultOf flattens an outcome into the wire-facing shape, deriving the margin now that
// a CD exists.
func rollResultOf(o RollOutcome, cd *int) RollResult {
	r := RollResult{
		SkillName:         o.SkillName,
		SkillValue:        o.SkillValue,
		DiceRolled:        append([]int(nil), o.Dice...),
		Total:             o.Total,
		IsCritical:        o.IsCritical,
		IsCriticalFailure: o.IsCriticalFailure,
		AutoFailed:        o.AutoFailed,
	}
	if cd != nil {
		m := o.Margin(*cd)
		r.Margin = &m
	}
	return r
}

// resolveStrike resolve um golpe com sua própria cadeia, respostas e retorno.
func (tr TurnResolver) resolveStrike(in ResolveInput, a action.Action, res *TurnResolution) {
	res.AttackerID = a.GetActorID()
	chain := tr.seedChain(in, a)
	landings := in.Turn.EscapeLandings()
	for _, step := range buildChainOrder(a, in.Turn.GetReactions(), in.Turn.OpenedReactionIDs()) {
		if a.Attack.Grab != "" && len(a.TargetID) != 1 {
			continue
		}
		if in.Targets.CategorizeTarget(step.targetID) != TargetKindCharacter {
			continue
		}
		cr, next, short, resErr := tr.resolveCharacterStep(in, a, step, chain)
		if resErr != nil {
			res.Errors = append(res.Errors, *resErr)
			continue
		}
		// Where a FAILED escape lands is the master's choice, stored on the turn
		// (edit_action's escapeLanding) — the engine has no rule for it
		// (front-combat-phases.md §6A.5, B13). An escape that passed goes to its own
		// slot, so a stored choice is not copied for it: the choice stands while the
		// turn is open and only counts if, as read now, the escape failed. A fresh
		// EscapeResult rather than a write through the pointer ResolveReaction made.
		if cr.Escape != nil && !cr.Escape.Escaped {
			if pos, ok := landings[cr.ReactionID]; ok {
				esc := *cr.Escape
				esc.Landing = &pos
				cr.Escape = &esc
			}
		}
		chain = next
		// Os dados do acerto são os mesmos em todo passo: noteShortage os pede uma vez só.
		for _, ds := range short {
			res.DiceShort = noteShortage(res.DiceShort, ds.Ref, ds.Need)
		}
		res.CharacterResults = append(res.CharacterResults, cr)
		if cr.Blow != nil {
			res.Blows = append(res.Blows, cr.Blow)
		}
	}
	tr.resolveReturns(in, res, a.GetID(), a.GetActorID())
}
