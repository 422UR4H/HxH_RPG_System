package service

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/battle"
	"github.com/google/uuid"
)

// Viewer is one recipient's standing, and there are exactly THREE classes, not four: the
// master, the owner of a given action or reaction, and everyone else.
//
// The target is deliberately NOT a class. A feint against you does not tell you it was a
// feint — privileging the target would delete the feint from the game.
type Viewer struct {
	IsMaster bool
	PlayerID uuid.UUID
	// HideHitTotal: o acerto levou uma penalidade cuja CD este leitor não vê
	// (skilltest.HidesFinalTotal). HideReactionTotals é o mesmo para cada reação, pelo id dela.
	HideHitTotal       bool
	HideReactionTotals map[uuid.UUID]bool
	// O atacante pode estar visível na abertura e Escondido ao responder
	// como alvo. Hidden já inclui quem reagiu sem ser visto.
	SawAttackerAtOpen bool
	// Por id de reação, na abertura dela ou no fechamento se não abriu.
	// Sem registro separado (nil), só existe a percepção por personagem.
	HiddenReactions map[uuid.UUID]bool
	// Owns is the set of character sheet UUIDs this viewer controls.
	Owns map[uuid.UUID]bool
	// Hidden são os personagens Escondidos para este leitor: na sala, os que estão agora; no
	// histórico, os que o registro do turno esconde dele e ainda não foram revelados. Quem não
	// percebe um personagem não recebe o id dele como alvo nem o resultado dele (dono do
	// produto, Q4) — a ação de um ator Escondido é cortada por quem monta a mensagem.
	Hidden map[uuid.UUID]bool
	// PerceivedFeints são as ações do turno aberto cuja finta este leitor percebeu: o dono de um
	// alvo que passou no teste contra ela (T10). Só vale com o turno aberto; depois do fechamento
	// a finta é de todos. Mapa nil não dá finta a ninguém.
	PerceivedFeints map[uuid.UUID]bool
	// Na liquidação ao vivo, só o identificador da finta segue a visão
	// da abertura. No histórico, Hidden já reflete o registro do turno.
	SawFeintActorAtOpen *bool
}

// Perceives diz se este leitor percebe o personagem: o mestre e o dono sempre; os demais,
// quando ele não está Escondido para eles. Um mapa nil não esconde ninguém.
func (v Viewer) Perceives(charID uuid.UUID) bool {
	return v.IsMaster || v.Owns[charID] || !v.Hidden[charID]
}

// A mira e o Repelir podem ter leitores diferentes. Reconhecer quem
// repeliu permite ver o golpe parar, sem revelar o alvo antes oculto.
func (v Viewer) perceivesStop(attackerID, repellerID, reactionID uuid.UUID) bool {
	return v.SawAttackerAtOpen || v.Perceives(attackerID) || v.perceivesReactor(repellerID, reactionID)
}

// A reação e o retorno do seu golpe seguem a abertura dela. Só a ação
// inicial e os leitores sem registro por reação usam a visão por ficha.
func (v Viewer) perceivesReactor(actorID, reactionID uuid.UUID) bool {
	if v.HiddenReactions == nil || reactionID == uuid.Nil {
		return v.Perceives(actorID)
	}
	return v.SeesAllOf(actorID) || !v.HiddenReactions[reactionID]
}

// withoutConcealedTargets tira dos alvos de a quem este leitor não percebe. Cópia: a fatia é
// a da action viva.
func withoutConcealedTargets(a action.Action, v Viewer) action.Action {
	if len(v.Hidden) == 0 || len(a.TargetID) == 0 {
		return a
	}
	kept := make([]uuid.UUID, 0, len(a.TargetID))
	for _, id := range a.TargetID {
		if v.Perceives(id) {
			kept = append(kept, id)
		}
	}
	if len(kept) == len(a.TargetID) {
		return a
	}
	a.TargetID = kept
	return a
}

// SeesAllOf reports whether this viewer is entitled to the unprojected truth about one
// character's action or reaction.
func (v Viewer) SeesAllOf(charID uuid.UUID) bool {
	return v.IsMaster || v.Owns[charID]
}

// publicKind demotes the closed variants to the open ones they must be indistinguishable
// from.
//
// The LABEL is the leak. If closedDodge arrives public, nobody has to deduce anything — the
// name already said there was an Evasion folded in. Deducing from the public bar is
// legitimate (a closed escape charges one bar where the standard charges two, and
// bars_updated is public); being told is not.
func publicKind(k string) string {
	switch action.ReactionKind(k) {
	case action.ReactClosedDodge:
		return string(action.ReactDodge)
	case action.ReactClosedEscape:
		return string(action.ReactEscape)
	default:
		return k
	}
}

// hideTotals tira do resultado de um alvo (uma cópia) os totais que este leitor não pode ver e
// todo número que os entregaria por conta: a margem e a diferença do repelir e o que ele rendeu são
// repelir − acerto. Os dados, os críticos, o degrau e o dano final ficam. true = tirou algo.
func (v Viewer) hideTotals(cr *CharacterResult) bool {
	reaction := cr.ReactionID != uuid.Nil && v.HideReactionTotals[cr.ReactionID]
	if !reaction && !v.HideHitTotal {
		return false
	}
	if v.HideHitTotal {
		cr.Hit.Total = 0
	}
	if reaction {
		cr.ReactionTotal, cr.Dodge.Total, cr.ReactionTotalHidden = 0, 0, true
	}
	cr.Ladder = LadderOutcome{Rung: cr.Ladder.Rung}
	// O que o repelir rendeu sai dos dois totais; a reserva da esquiva fechada, só do da reação.
	if reaction || cr.ReactionKind == string(action.ReactRepel) {
		cr.Payouts = nil
	}
	return true
}

func (v Viewer) projectReturn(ret *ReturnResult, reactionID uuid.UUID) *ReturnResult {
	if ret == nil || v.IsMaster {
		return ret
	}
	if !v.perceivesReactor(ret.ActorID, reactionID) {
		return nil
	}
	return &ReturnResult{ActorID: ret.ActorID, Final: ret.Final}
}

// O acerto pertence ao golpe e a reação a quem o recebeu. O segundo
// resultado indica se a margem do acerto também precisa sair.
func (v Viewer) projectResult(cr CharacterResult, ret *ReturnResult) (CharacterResult, bool) {
	// A morte é segredo do mestre, aberto o turno ou não: a mesa a descobre pelo status dead.
	hidden := false
	if !v.IsMaster {
		cr.Dies = false
		if v.hideTotals(&cr) {
			// Acerto − margem = o total da reação, e o contrário também.
			hidden = true
		}
		// O bônus de repelir e a reserva de esquiva podem nomear o
		// oponente Escondido. O livro de modificadores fica intacto.
		if len(v.Hidden) > 0 && len(cr.Payouts) > 0 {
			cr.Payouts = slices.DeleteFunc(slices.Clone(cr.Payouts), func(m match.Modifier) bool {
				return !v.Perceives(m.Against.ID())
			})
		}
		if g := cr.Grab; g != nil {
			// O bruto e a resistência juntos revelariam o total de quem agarrou.
			cr.Grab = nil
			if cr.Blow == nil || v.Perceives(cr.Blow.GetActorID()) {
				cr.Grab = &GrabOutcome{
					Contact: g.Contact, Held: g.Held, ResistanceSkill: g.ResistanceSkill,
					Grab:       RollOutcome{Total: g.Grab.Total},
					Resistance: RollOutcome{Total: g.Resistance.Total},
					Defense:    RollOutcome{Total: g.Defense.Total},
				}
			}
		}
		if back := cr.Returned; back != nil {
			cr.Returned = nil
			if ret != nil {
				copyBack := *back
				copyBack.Defense = RollOutcome{Total: back.Defense.Total}
				cr.Returned = &copyBack
			}
		}
		// O atordoamento depois do dano (E10) não passa por aqui: quem lê o teste é fixado
		// pela sala (os leitores do teste automático), e a forma do jogador é cortada no fio.
		cr.Stun = nil
	}
	if !v.SeesAllOf(cr.TargetID) {
		public := publicKind(cr.ReactionKind)
		// The DEMOTION is the discriminator, not the field. A payout is secret only when
		// the reaction that earned it is: the closed dodge's reserve is the other half of
		// the same secret, because the size of the dodge that was not spent says how much
		// Evasion was folded in — so it goes out with the label.
		//
		// Everything else stays. reacoes.md is explicit about the one that matters:
		// "a penalidade de quem aparou vale contra todo mundo — qualquer um pode
		// aproveitar", and a repel is never demoted, so its penalty travels. Zeroing
		// Payouts for every third party took that one with it and left the table to
		// reconstruct it by algebra off Ladder.Difference — the exact reconstruction
		// ReactionTotal exists to spare a client.
		if public != cr.ReactionKind {
			cr.Payouts = nil
		}
		cr.ReactionKind = public
	}
	return cr, hidden
}

// TargetHitTotal só acrescenta o acerto próprio deste alvo quando difere
// do comum. Registros antigos sem a rolagem de acerto não inventam zero.
func (res *TurnResolution) TargetHitTotal(cr CharacterResult) *int {
	if res.HitTotalHidden || cr.Hit.SkillName == "" || cr.Hit.Total == res.ActionResult.Total {
		return nil
	}
	return &cr.Hit.Total
}

// ProjectResolution returns the copy of res this viewer is entitled to.
//
// Public by omission: the numbers travel, because "the opponent has to deduce from the
// numbers" is impossible without them. What is withheld is a closed list.
//
// It NEVER mutates res: the master holds the same pointer, and a projection that edited in
// place would turn their copy into a lie one recipient at a time.
func ProjectResolution(res *TurnResolution, v Viewer) *TurnResolution {
	if res == nil {
		return nil
	}
	out := *res
	sawActor := v.Perceives(res.FeintActorID)
	if v.SawFeintActorAtOpen != nil {
		sawActor = *v.SawFeintActorAtOpen
	}
	if !sawActor {
		out.FeintActionID, out.FeintActorID = uuid.Nil, uuid.Nil
	}
	if v.HideHitTotal && !v.IsMaster {
		out.ActionResult.Total, out.ActionResult.Margin = 0, nil
		out.HitTotalHidden = true
	}
	out.Return = v.projectReturn(res.Return, uuid.Nil)
	out.Counterattacks = nil
	for _, strike := range res.Counterattacks {
		if !v.perceivesReactor(strike.ActorID, strike.ActionID) ||
			!v.Perceives(strike.Result.TargetID) || v.HiddenReactions[strike.Result.ReactionID] {
			continue
		}
		blowViewer := v
		blowViewer.HideHitTotal = v.HideReactionTotals[strike.ActionID]
		strike.HitTotalHidden = blowViewer.HideHitTotal && !v.IsMaster
		strike.Return = v.projectReturn(strike.Return, strike.ActionID)
		strike.Result, _ = blowViewer.projectResult(strike.Result, strike.Return)
		out.Counterattacks = append(out.Counterattacks, strike)
	}
	out.HiddenTargetsHit = 0 // sempre recontado abaixo; nunca herdado da origem
	out.CharacterResults = make([]CharacterResult, 0, len(res.CharacterResults))
	cutTargets := make(map[uuid.UUID]bool)
	hiddenStop := false
	for _, cr := range res.CharacterResults {
		// Os resultados chegam na ordem da cadeia. Um segundo repelir depois da
		// interrupção não muda quem parou o golpe.
		if cr.ReactionStopsAttack && !cr.AttackStopped {
			hiddenStop = !v.perceivesStop(res.AttackerID, cr.TargetID, cr.ReactionID)
		}
		// O corte tira o resultado inteiro, inclusive a fuga, mesmo do dono
		// de um alvo ao qual o golpe não chegou.
		if !v.Perceives(cr.TargetID) || (cr.AttackStopped && hiddenStop) {
			cutTargets[cr.TargetID] = true
			// Só o golpe que ACERTOU deixa rastro, e só como número (dono do produto, D2): o
			// que esquivou, aparou ou foi barrado não revela que havia alguém ali.
			if !cr.Avoided && !cr.AttackStopped {
				out.HiddenTargetsHit++
			}
			continue
		}
		cr, hidden := v.projectResult(cr, out.Return)
		if hidden {
			out.ActionResult.Margin = nil
		}
		out.CharacterResults = append(out.CharacterResults, cr)
	}
	// A margem do ataque é medida contra o alvo (total - margem = a esquiva dele) e só existe num
	// ataque de um único alvo. Se algum alvo saiu da vista, ela entregaria a esquiva do Escondido
	// — inclusive a de quem esquivou, que não pode deixar rastro — e diria que havia um só alvo.
	// Corta-se na cópia (ActionResult é valor; só o ponteiro Margin é refeito): a resolução do
	// mestre segue intacta, e para o leitor ela lê como um ataque de vários alvos.
	if len(cutTargets) > 0 {
		out.ActionResult.Margin = nil
	}
	// A ausência de resultado também identificaria a porta. Quem não sabia
	// dela vê o golpe na parede ou a tentativa sem efeito, inclusive na tranca.
	if !v.IsMaster && len(res.WallResults) > 0 {
		out.WallResults = make([]WallResult, 0, len(res.WallResults))
		for _, wr := range res.WallResults {
			if PrivateDoor(wr.UpdatedWall) {
				knows := slices.Contains(wr.DoorReaders, v.PlayerID)
				wr.UpdatedWall = WallForPlayer(wr.UpdatedWall, knows)
				if !knows && wr.Kind == WallResultKindInteract && wr.Failure != "noRoll" {
					wr.Failure = "notApplicable"
				}
			}
			wr.DoorReaders = nil
			out.WallResults = append(out.WallResults, wr)
		}
	}
	// PendingReactions is the master's own to-do list — attached, not yet given the floor.
	// Nobody else is owed the knowledge that an answer is waiting.
	if !v.IsMaster {
		out.PendingReactions = nil
		// Errors is on the same side of the fence, for a different reason: these are
		// diagnostics about the ENGINE, not facts about the fiction, and the master is the
		// only recipient who can act on one. A target the engine could not classify is also,
		// in practice, a name the table was never told about.
		out.Errors = nil
		// The master's conditions — what they edited, and why — are theirs alone, open turn or
		// not. The numbers they produced are the table's once the turn settles; the reasons
		// are not.
		out.Conditions = nil
	}
	// O golpe sai com o resultado do alvo, inclusive quando a cadeia parou antes dele.
	if len(v.Hidden) > 0 && len(res.Blows) > 0 {
		out.Blows = make([]*battle.Blow, 0, len(res.Blows))
		for _, b := range res.Blows {
			if v.Perceives(b.GetTargetID()) && !cutTargets[b.GetTargetID()] {
				out.Blows = append(out.Blows, b)
			}
		}
	}
	// Blows carry no numbers (see battle.Blow) and are not projected beyond the hidden-target
	// cut above. There is no separate per-reaction list to project either — every reaction
	// outcome is already on the CharacterResult of the target that sent it, projected above.
	return &out
}

// ProjectAction returns the copy of an action this viewer is entitled to. Used by the Action
// History, where the same policy applies to the DECLARATION rather than to the arithmetic.
//
// isSettled is the TIME axis, the same one ProjectResolution reads. A feint is secret while
// the turn is open and public once it closes: the target who fell for it finds out inside that
// same turn's resolution, because their success was against a false attack and the real one
// follows. Hiding it after the turn closed hides it forever, which is not the rule.
func ProjectAction(a action.Action, v Viewer, isSettled bool) action.Action {
	// Antes de tudo, e também para o dono do ator: um alvo que o leitor não percebe não é
	// nomeado (Q4). O mestre percebe todos.
	a = withoutConcealedTargets(a, v)
	if v.SeesAllOf(a.GetActorID()) {
		return a
	}
	out := a
	out.Stealth = false
	out.StrikeSuspended = false
	// A soltura identifica um efeito que pode estar oculto para terceiros.
	out.ReleaseEffectID = nil
	// A mesma forma pública para o golpe real e o imitado. Só tirar os
	// dados na imitação já diria qual é ela. A velocidade de uma reação
	// pode vir da fila privada, que nem a liquidação revela.
	if a.PaidStrike() || (!isSettled && (a.ReactToID == uuid.Nil || a.Feint != nil) && !v.PerceivedFeints[a.GetID()]) {
		out.SpeedTotalOnly = true
		out.Speed.RollCheck = action.RollCheck{SkillName: a.Speed.SkillName, Result: a.Speed.Result}
		if a.Speed.SkillName == enum.Feint.String() {
			out.Speed.SkillName = enum.Legerity.String()
		}
		if !isSettled && a.Feint != nil {
			out.Feint = nil
			if a.Move != nil {
				mv := *a.Move
				if a.Attack == nil {
					mv.FinalSpeed = a.Speed.Result
					out.TargetID, out.Speed = nil, action.ActionSpeed{}
				}
				if mv.Speed != nil {
					mv.Speed = &action.RollCheck{SkillName: mv.Speed.SkillName, Result: mv.FinalSpeed}
				}
				out.Move = &mv
			}
		}
	}
	// Trigger stays hidden on both axes. The feint's rule was decided; the trigger's has not
	// been written, and action.Trigger is an empty object today. Do not widen the decision by
	// symmetry.
	out.Trigger = nil
	// What the reaction took off the queue is the queue's secret (the queue is the master's;
	// the owner knows their own) — see action.Action.ConsumedActionIDs.
	out.ConsumedActionIDs = nil
	// Sobre qual movimento este se empilhou também é segredo da fila (spec 2026-11-06 D3): só o
	// mestre e o dono. Cópia do Move — o ponteiro é o da action viva.
	if out.Move != nil && out.Move.StackedOn != uuid.Nil {
		mv := *out.Move
		mv.StackedOn = uuid.Nil
		out.Move = &mv
	}
	// For the escape the demotion closedEscape->escape is cosmetic: the movement category is
	// fixed per kind (closedEscape moves with Shift, escape/escapeGuard with Dash) and
	// move.category/move.speed.skillName travel to everyone, and the public bar shows a closed
	// escape charged only the move bar. The label is not handed out, but the mechanics let it
	// be deduced; hiding it for real would mean changing the bars and the category cut.
	out.ReactionKind = action.ReactionKind(publicKind(string(a.ReactionKind)))
	if len(a.Skills) > 0 {
		// The Evasion entry is NOT the same rule as the feint: it is the other half of the
		// closed dodge's secret, tied to the label demotion above, and that demotion is
		// permanent by design.
		kept := make([]action.Skill, 0, len(a.Skills))
		for _, s := range a.Skills {
			if s.SkillName == enum.Evasion.String() {
				continue
			}
			kept = append(kept, s)
		}
		out.Skills = kept
	}
	return out
}
