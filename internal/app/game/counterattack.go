package game

import (
	"reflect"
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// A oferta e o envio usam as mesmas peças que o movimento do servidor.
// O chamador segura r.mu. Só a arma corpo a corpo exige vizinhança.
func (r *Room) strikeReachableLocked(from, to uuid.UUID, weapon *enum.WeaponName) bool {
	if !r.canSeeStrikeLocked(from, to) {
		return false
	}
	melee, ranged := r.strikeRangesLocked(from, to)
	if matchsession.IsMeleeWeapon(weapon) {
		return melee
	}
	return ranged
}

// A decisão é da ficha que reage, inclusive quando o mestre consulta a oferta.
func (r *Room) canSeeStrikeLocked(from, to uuid.UUID) bool {
	owner := r.ownerOfLocked(from)
	if owner == r.masterUUID {
		return true
	}
	// O dono conhece a própria ficha, mas a ocultação manual da peça
	// vale até para ele. A oferta e o envio seguem o mapa do jogador.
	piece, ok := r.pieces[r.pieceOfLocked(to.String())]
	return owner != uuid.Nil && ok && r.seesPieceLocked(owner, piece)
}

func (r *Room) strikeRangesLocked(from, to uuid.UUID) (melee, ranged bool) {
	a, ok := r.pieceSlotOf(from.String())
	if !ok {
		return false, false
	}
	b, ok := r.pieceSlotOf(to.String())
	if !ok || r.pathBlockedLocked(*a, *b) {
		return false, false
	}
	return mapservice.SlotDistance(a[0], a[1], b[0], b[1], r.session.GetGrid()) <= 1, true
}

// Arrastar, tirar e recolocar uma peça ou mudar uma parede pode suspender
// ou reativar um golpe já pago, mesmo sem editar a ação.
func (r *Room) refreshStrikeReach() {
	r.mu.Lock()
	if r.session == nil || !r.session.HasReactionStrikes() {
		r.mu.Unlock()
		return
	}
	id := r.session.CurrentTurnID()
	res := r.session.ResolveOpenTurn()
	age := r.stampResolutionLocked()
	r.mu.Unlock()
	r.publishResolution(id, res, age)
}

// As opções pertencem à ficha, inclusive quando o mestre lê todas.
// Não entregar a posição nem o ID do autor Escondido no convite.
func (r *Room) reactionOptionsLocked(t *turn.Turn, v service.Viewer) []ReactionOptionPayload {
	out := []ReactionOptionPayload{}
	root := t.ActionRef()
	for _, re := range t.GetReactions() {
		actor := re.GetActorID()
		if !v.SeesAllOf(actor) {
			continue
		}
		parent := root
		seated := t.IsSeated(re.GetID())
		if re.ReactToID != root.GetID() {
			parent = t.ReactionRef(re.ReactToID)
			if parent == nil || !t.IsOpened(re.ReactToID) || (seated && t.Counterattack(re.ReactToID) == nil) {
				continue
			}
		}
		opt := ReactionOptionPayload{ActorID: actor, ReactToID: re.ReactToID, Kinds: []string{}}
		visible := r.parentVisibleLocked(parent.GetID(), v)
		if !visible {
			opt.ReactToID = re.GetID()
		}
		if !seated {
			opt.ReactionID = re.GetID()
			opt.ReactionKind = string(re.ReactionKind)
			opt.Suspended = re.StrikeSuspended
		}
		reachable := false
		if parent == root {
			if parent.Attack != nil && parent.Attack.Grab != "" && !r.session.Surprised(re.ReactToID, actor) {
				opt.GrabResistance = []string{enum.Force.String(), enum.Sneak.String()}
			}
			if r.session.HasCounterattackOpeningFor(root, actor) && r.canSeeStrikeLocked(actor, parent.GetActorID()) {
				melee, ranged := r.strikeRangesLocked(actor, parent.GetActorID())
				reachable = melee || ranged
				if visible {
					opt.MeleeReachable = &melee
					opt.RangedReachable = &ranged
				}
			}
		}
		for _, kind := range r.session.ReactionChoices(actor, re.ReactToID, reachable) {
			opt.Kinds = append(opt.Kinds, string(kind))
		}
		strike := re.ReactionKind == action.ReactCounterattack || re.ReactionKind == action.ReactRepel
		offered := slices.Contains(opt.Kinds, string(action.ReactRepel)) || slices.Contains(opt.Kinds, string(action.ReactCounterattack))
		if visible && parent == root && (strike || offered) {
			opt.prepareStrike(r.session.PreparedStrike(actor, re.ReactToID))
		}
		out = append(out, opt)
	}
	return out
}

// Só intenção, nunca a rolagem, uma condição do mestre ou o resultado da Carga.
func (opt *ReactionOptionPayload) prepareStrike(cfg *matchsession.StrikeConfig) {
	var weapon *string
	hit, damage := enum.Accuracy.String(), enum.Force.String()
	if cfg != nil {
		hit, damage = cfg.HitSkill, cfg.DamageSkill
		opt.ChargePoints = cfg.ChargePoints
		if cfg.Weapon != nil {
			w := cfg.Weapon.String()
			weapon = &w
		}
	}
	opt.Attack = &AttackPayload{Weapon: weapon, Hit: RollCheckPayload{SkillName: hit}, Damage: RollCheckPayload{SkillName: damage}}
	opt.Repel = &RepelPayload{Weapon: weapon, RollCheck: RollCheckPayload{SkillName: enum.Repel.String()}}
}

// O dono pode responder sem descobrir a identidade de um pai Escondido.
// Só a sentada atual dessa ficha serve de referência opaca. Uma referência
// de outra ficha, ou já substituída, continua inválida.
func (r *Room) resolveReactionParentLocked(pid, actorID, id uuid.UUID) uuid.UUID {
	s := r.session
	if s == nil || s.GetActiveRound() == nil || !s.GetActiveRound().HasOpenTurn() || s.GetCharToPlayer()[actorID.String()] != pid {
		return id
	}
	t := s.GetActiveRound().CurrentTurn()
	if seat := t.ReactionRef(id); seat != nil && t.IsSeated(id) && seat.GetActorID() == actorID {
		if !r.parentVisibleLocked(seat.ReactToID, r.viewerFor(pid, r.IsMaster(pid))) {
			return seat.ReactToID
		}
	}
	return id
}

func (r *Room) visibleParentLocked(id uuid.UUID, v service.Viewer) uuid.UUID {
	if r.parentVisibleLocked(id, v) {
		return id
	}
	return uuid.Nil
}

// A comparação e o envio ocorrem sob a trava da sala. Cada comando pode
// alterar a oferta, até um arrasto antes da primeira reação. Um leitor
// cuja lista não mudou não fica sabendo da declaração de outra pessoa.
func (r *Room) syncReactionOptions() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.syncFeintGuardsLocked()
	if r.session == nil || r.session.GetActiveRound() == nil || !r.session.GetActiveRound().HasOpenTurn() {
		r.optionViews = nil
		return
	}
	t := r.session.GetActiveRound().CurrentTurn()
	// Uma conversão pode retirar uma defesa enquanto o painel está aberto.
	for pair, card := range r.configuring {
		if len(r.session.ReactionChoices(pair.actor, pair.parent, false)) == 0 {
			delete(r.configuring, pair)
			r.sendConfiguringLocked(card.turnID, pair, false)
		}
	}
	for pid, c := range r.clients {
		prev, ok := r.optionViews[pid]
		if !ok || prev.TurnID != t.GetID() {
			continue
		}
		opts := r.reactionOptionsLocked(t, r.viewerFor(pid, r.IsMaster(pid)))
		if reflect.DeepEqual(prev.ReactionOptions, opts) {
			continue
		}
		next := ReactionOptionsUpdatedPayload{TurnID: t.GetID(), ReactionOptions: opts}
		r.optionViews[pid] = next
		c.SendMessage(NewServerMessage(MsgTypeReactionOptionsUpdated, next))
	}
}

func (r *Room) parentVisibleLocked(id uuid.UUID, v service.Viewer) bool {
	actor, ok := r.reactedActorLocked(id)
	if !ok {
		return false
	}
	if id != r.session.GetActiveRound().CurrentTurn().ActionRef().GetID() {
		return !v.HiddenReactions[id]
	}
	return v.Perceives(actor)
}
