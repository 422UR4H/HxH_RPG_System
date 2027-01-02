package game

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

const (
	MsgTypeSetPerceptionViewers MessageType = "set_perception_viewers"
	MsgTypeEditStealth          MessageType = "edit_stealth"
	MsgTypeRequestSearch        MessageType = "request_search"
	MsgTypePerceptionUpdated    MessageType = "perception_updated"
)

type observationWriter interface {
	SaveObservations(context.Context, []skilltest.Observation) error
}

type ObservationPayload struct {
	ID         uuid.UUID                      `json:"id"`
	ActorID    uuid.UUID                      `json:"actorId"`
	Kind       string                         `json:"kind"`
	At         time.Time                      `json:"at"`
	Stealth    any                            `json:"stealth,omitempty"`
	EffectID   *uuid.UUID                     `json:"effectId,omitempty"`
	ActionID   *uuid.UUID                     `json:"actionId,omitempty"`
	TurnID     *uuid.UUID                     `json:"turnId,omitempty"`
	Readings   *[]readingPayload              `json:"readings,omitempty"`
	Visibility *StatusEffectVisibilityPayload `json:"visibility,omitempty"`
}

type readingPayload struct {
	TargetID uuid.UUID                `json:"targetId"`
	Check    skilltestwire.MasterTest `json:"check"`
	Grade    string                   `json:"grade"`
}

func (r *Room) observationForLocked(o skilltest.Observation, pid uuid.UUID) (ObservationPayload, bool) {
	p := ObservationPayload{ID: o.ID, ActorID: o.ActorID, Kind: o.Kind, At: o.At}
	if pid != r.masterUUID {
		if o.Kind != "stealth" || o.Stealth == nil || r.ownerOfLocked(o.ActorID) != pid {
			return p, false
		}
		v, ok := skilltest.ViewFor(o.Stealth, skilltest.DisplayAfterRoll, true)
		if !ok {
			return p, false
		}
		p.Stealth = skilltestwire.PlayerTestOf(v, []string{})
		return p, true
	}
	if o.ActionID != uuid.Nil {
		p.ActionID = &o.ActionID
	}
	if o.TurnID != uuid.Nil {
		p.TurnID = &o.TurnID
	}
	if o.EffectID != uuid.Nil {
		p.EffectID = &o.EffectID
	}
	if o.Stealth != nil {
		p.Stealth = skilltestwire.StealthOf(o.Stealth)
		p.Visibility = &StatusEffectVisibilityPayload{Mode: "players", PlayerIDs: slices.Collect(maps.Keys(o.Grants))}
		if o.Everyone {
			p.Visibility.Mode = "public"
		}
	}
	readings := make([]readingPayload, 0, len(o.Readings))
	for _, v := range o.Readings {
		readings = append(readings, readingPayload{TargetID: v.TargetID, Check: skilltestwire.MasterTestOf(&v.Check), Grade: v.Grade})
	}
	p.Readings = &readings
	return p, true
}

func (r *Room) observationsForLocked(pid uuid.UUID) []ObservationPayload {
	var out []ObservationPayload
	for _, id := range r.session.CharacterIDs() {
		if o, ok := r.session.CurrentStealth(id); ok {
			if p, show := r.observationForLocked(o, pid); show {
				out = append(out, p)
			}
		}
	}
	if w := r.pendingTurns[r.openTurnIDLocked()]; w != nil {
		for _, o := range w.observations {
			if o.Kind == "stealth" && o.Stealth != nil && !o.Stealth.Outcome.AutoFailed {
				continue
			}
			if p, show := r.observationForLocked(o, pid); show {
				out = append(out, p)
			}
		}
	}
	slices.SortFunc(out, func(a, b ObservationPayload) int { return a.At.Compare(b.At) })
	return out
}

// A geometria é a da ficha. Uma parede que só bloqueia movimento não corta a visão.
func (r *Room) perceptionPathLocked(from, to uuid.UUID) (matchsession.PerceptionTarget, bool) {
	if !r.hasBoardLocked() {
		if r.boardLoadFailed {
			return matchsession.PerceptionTarget{}, false
		}
		return matchsession.PerceptionTarget{CanSee: true}, true
	}
	a, ok := r.pieceSlotOf(from.String())
	if !ok {
		return matchsession.PerceptionTarget{}, false
	}
	b, ok := r.pieceSlotOf(to.String())
	if !ok {
		return matchsession.PerceptionTarget{}, false
	}
	grid := r.session.GetGrid()
	ax, ay := mapservice.SlotCenterToLocal(a[0], a[1], grid)
	bx, by := mapservice.SlotCenterToLocal(b[0], b[1], grid)
	poly := r.session.VisibilityFrom(service.Point2D{X: ax, Y: ay})
	sight := service.IsVisible(service.Point2D{X: bx, Y: by}, []service.VisibilityPolygon{poly})
	piece := r.pieces[r.pieceOfLocked(to.String())]
	return matchsession.PerceptionTarget{
		Distance: mapservice.SlotDistance(a[0], a[1], b[0], b[1], grid),
		Wall:     !sight, CanSee: sight && (piece.Visible == nil || *piece.Visible),
	}, true
}

func putObservation(list []skilltest.Observation, o skilltest.Observation) []skilltest.Observation {
	for i := range list {
		if list[i].ID == o.ID {
			list[i] = o
			return list
		}
	}
	return append(list, o)
}

// O chamador segura persistMu e r.mu. Enquanto o banco trabalha sem r.mu,
// um empurrão pode acrescentar outra tentativa ao fim da fila.
func (r *Room) pendingObservationsLocked() []skilltest.Observation {
	pending := make([]skilltest.Observation, len(r.unwrittenObservations))
	for i, o := range r.unwrittenObservations {
		pending[i] = o.Clone()
	}
	return pending
}

func writeObservations(repo observationWriter, pending []skilltest.Observation) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return repo.SaveObservations(ctx, pending)
}

// Escreve na transação do turno que causou o teste, inclusive na fuga que acaba de pousar.
// Entre turnos, um comando do mestre só instala a nova lista se a gravação funcionar.
// O chamador segura persistMu e r.mu para escrita. Ao voltar, deve conferir
// se a tentativa ainda vale, pois só persistMu cobre a gravação inteira.
func (r *Room) saveObservationLocked(o skilltest.Observation, turn uuid.UUID) error {
	if turn != uuid.Nil {
		w := r.turnWritesLocked(turn)
		w.observations = putObservation(w.observations, o)
		return nil
	}
	repo, ok := r.deps.SkillTestRepo.(observationWriter)
	if !ok {
		return nil
	}
	pending := r.pendingObservationsLocked()
	n := len(pending)
	pending = putObservation(pending, o.Clone())
	r.mu.Unlock()
	err := writeObservations(repo, pending)
	r.mu.Lock()
	if err == nil {
		r.unwrittenObservations = slices.Clone(r.unwrittenObservations[n:])
	}
	return err
}

// O empurrão entre turnos cria uma tentativa nova. Ela só acrescenta à fila,
// enquanto edições, concessões e gravações de turno passam por persistMu.
// Descartar apenas o prefixo gravado preserva um segundo empurrão simultâneo.
func (r *Room) flushPendingObservations() {
	repo, ok := r.deps.SkillTestRepo.(observationWriter)
	if !ok {
		return
	}
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.mu.RLock()
	pending := r.pendingObservationsLocked()
	r.mu.RUnlock()
	if len(pending) == 0 {
		return
	}
	if err := writeObservations(repo, pending); err != nil {
		log.Printf("Não foi possível salvar a percepção da partida %s: %v", r.matchUUID, err)
		return
	}
	r.mu.Lock()
	r.unwrittenObservations = slices.Clone(r.unwrittenObservations[len(pending):])
	r.mu.Unlock()
}

type perceptionCommand struct {
	AttemptID   uuid.UUID                      `json:"attemptId"`
	Visibility  *StatusEffectVisibilityPayload `json:"visibility"`
	CharacterID uuid.UUID                      `json:"characterId"`
	Sense       enum.SkillName                 `json:"sense"`
	Bias        int                            `json:"bias"`
	Modifier    int                            `json:"modifier"`
}

func (r *Room) handlePerception(client *Client, kind MessageType, raw json.RawMessage) {
	if !r.IsMaster(client.userUUID) {
		client.SendMessage(NewErrorMessage("forbidden", "Só o mestre pode fazer isso."))
		return
	}
	var p perceptionCommand
	if json.Unmarshal(raw, &p) != nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido de percepção."))
		return
	}
	r.persistMu.Lock()
	r.mu.Lock()
	if r.session == nil {
		r.mu.Unlock()
		r.persistMu.Unlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	}
	if kind == MsgTypeRequestSearch && r.boardLoadFailed && !r.hasBoardLocked() {
		r.mu.Unlock()
		r.persistMu.Unlock()
		client.SendMessage(NewErrorMessage("board_unavailable", boardUnavailableMessage))
		return
	}
	change, err := r.perceptionCommandLocked(kind, p)
	r.mu.Unlock()
	r.persistMu.Unlock()
	if err != nil {
		r.refuseSkillTest(client, err)
		return
	}
	r.announcePerception(change)
}

func (r *Room) perceptionCommandLocked(kind MessageType, p perceptionCommand) (perceptionChange, error) {
	var o skilltest.Observation
	var err error
	var change perceptionChange
	s := r.session
	turn := r.openTurnIDLocked()
	switch kind {
	case MsgTypeRequestSearch:
		o, err = s.Search(p.CharacterID, turn, uuid.Nil, p.Sense, r.perceptionPathLocked)
	case MsgTypeEditStealth:
		current, e := s.StealthAttempt(p.AttemptID)
		if e != nil {
			return change, e
		}
		if current.TurnNotPersisted || current.TurnID != turn {
			return change, errtext.Sentence("Edite a tentativa no turno em que ela surgiu ou entre turnos, se foi um empurrão fora de turno.")
		}
		if p.Bias < -match.MaxBiasLevels || p.Bias > match.MaxBiasLevels {
			return change, errtext.Sentence("Confira os níveis de vantagem ou desvantagem.")
		}
		o, err = s.ReviseStealth(p.AttemptID, action.RollCondition{Modifier: p.Modifier, Bias: p.Bias})
	case MsgTypeSetPerceptionViewers:
		if p.Visibility == nil {
			return change, errtext.Sentence("Informe quem pode ver o personagem.")
		}
		a, e := audienceOf(*p.Visibility)
		if e != nil {
			return change, e
		}
		o, err = appmatch.PerceptionReaders(s, r.masterUUID, p.AttemptID, a, r.now())
	}
	if err != nil {
		return change, err
	}
	if err = r.saveObservationLocked(o, turn); err != nil {
		return change, err
	}
	if r.session != s || r.openTurnIDLocked() != turn {
		return change, matchsession.ErrSkillTestInvalid
	}
	if kind == MsgTypeEditStealth || kind == MsgTypeSetPerceptionViewers {
		// masterTurnMu impede outra aba de substituir a tentativa durante a
		// gravação. Confira também a identidade ao retomar a sessão, pois
		// uma nova Furtividade pode ter o mesmo efeito. A visão inclui
		// quem entrou enquanto a sala esperava pelo banco.
		if _, err := s.StealthAttempt(o.ID); err != nil {
			return change, err
		}
		if kind == MsgTypeSetPerceptionViewers {
			change.before = r.pieceSightLocked()
		}
		s.RememberObservation(o)
	}
	if kind == MsgTypeSetPerceptionViewers {
		change.refreshLocked(r, o.ActorID)
		change.readers = &o
	} else {
		change.report = &o
	}
	return change, nil
}

type perceptionChange struct {
	before, after   map[uuid.UUID]map[string]bool
	actor           uuid.UUID
	report, readers *skilltest.Observation
	flush           bool
}

func (c *perceptionChange) refreshLocked(r *Room, actor uuid.UUID) {
	c.actor = actor
	c.after = r.pieceSightLocked()
	r.refreshNPCCardsLocked()
}

func (r *Room) announcePerception(change perceptionChange) {
	if change.flush {
		r.flushPendingObservations()
		r.flushStatusEffects()
	}
	if change.actor != uuid.Nil {
		r.relayHiddenChange(change.before, change.after)
		r.pushMasterPieceView()
		r.syncSight()
		r.syncStatusViews([]uuid.UUID{change.actor})
		r.refreshStrikeReach()
	}
	if change.report == nil && change.readers == nil {
		return
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	// A lista atualizada é privada do mestre. O dono do atacante já
	// recebeu sua Furtividade e não deve descobrir quem o percebeu.
	if c := r.clients[r.masterUUID]; change.readers != nil && c != nil {
		p, _ := r.observationForLocked(*change.readers, r.masterUUID)
		c.SendMessage(NewServerMessage(MsgTypePerceptionUpdated, p))
	}
	if change.report == nil {
		return
	}
	for pid, c := range r.clients {
		if p, ok := r.observationForLocked(*change.report, pid); ok {
			c.SendMessage(NewServerMessage(MsgTypePerceptionUpdated, p))
		}
	}
}

func (r *Room) recordPerceptionLocked(before statusBefore, actor, turn uuid.UUID, o *skilltest.Observation, writes []statuseffect.Write) perceptionChange {
	change := perceptionChange{report: o}
	if o != nil {
		if turn != uuid.Nil {
			w := r.turnWritesLocked(turn)
			w.observations = putObservation(w.observations, *o)
		} else if _, ok := r.deps.SkillTestRepo.(observationWriter); ok {
			r.unwrittenObservations = append(r.unwrittenObservations, *o)
			change.flush = true
		}
	}
	if len(writes) > 0 {
		change.before = before.pieces
		change.refreshLocked(r, actor)
		if turn != uuid.Nil {
			before.instant.turnID = &turn
		}
		r.stampStatusEventsLocked(writes, before.instant)
		if turn != uuid.Nil {
			w := r.turnWritesLocked(turn)
			w.statusEffects = append(w.statusEffects, writes...)
		} else {
			change.flush = r.holdStatusEffectWritesLocked(writes) || change.flush
		}
	}
	return change
}

func (r *Room) hideLocked(before statusBefore, actor, turn, act uuid.UUID, forced bool) perceptionChange {
	o, w, err := r.session.Hide(actor, turn, act, forced, r.perceptionPathLocked)
	if err != nil {
		log.Printf("Erro no teste de Furtividade da ficha %s: %v", actor, err)
		return perceptionChange{}
	}
	return r.recordPerceptionLocked(before, actor, turn, &o, w)
}

// A trava cobre também o intervalo entre o fechamento anterior e a chegada das peças.
func (r *Room) pendAmbushLocked(a *action.Action) {
	if a == nil || a.Attack == nil || !matchsession.IsMeleeWeapon(a.Attack.Weapon) {
		return
	}
	// Mesmo um Escondido manual pode ganhar a primeira CD na chegada
	// da peça. Só liberamos as respostas após avaliar esse movimento.
	if _, hidden := r.hiddenEffectOfLocked(a.GetActorID()); hidden {
		r.session.MarkSurprisePending(a)
	}
}

func (r *Room) attackPerceptionLocked(a action.Action, turn uuid.UUID) perceptionChange {
	if a.Attack == nil || a.Feint != nil || a.StrikeSuspended {
		return perceptionChange{}
	}
	s := r.session
	actor, act := a.GetActorID(), a.GetID()
	if a.ReactToID != uuid.Nil {
		w := r.turnWritesLocked(turn)
		if w.perceivedStrikes[act] {
			return perceptionChange{}
		}
		if w.perceivedStrikes == nil {
			w.perceivedStrikes = make(map[uuid.UUID]bool)
		}
		w.perceivedStrikes[act] = true
	}
	melee := matchsession.IsMeleeWeapon(a.Attack.Weapon)
	if melee {
		for _, id := range a.TargetID {
			s.SetSurprised(act, id, false)
		}
	}
	if _, hidden := r.hiddenEffectOfLocked(actor); !hidden {
		return perceptionChange{}
	}
	policy := s.HiddenAttackPolicy(act)
	current, ok := s.CurrentStealth(actor)
	measured := ok && current.Stealth != nil
	if !measured && policy != "remove" {
		return perceptionChange{}
	}
	before := r.statusBeforeLocked(s, &act)
	var report, readers *skilltest.Observation
	if melee && measured {
		o, updated, err := s.Ambush(actor, turn, act, a.TargetID)
		if err != nil {
			log.Printf("Erro na leitura da emboscada %s: %v", act, err)
			return perceptionChange{}
		}
		report, readers = o, updated
	}
	var writes []statuseffect.Write
	if policy == "remove" || melee && policy != "keep" {
		writes = s.Expose(actor)
	}
	return r.recordAttackPerceptionLocked(before, actor, turn, report, readers, writes)
}

func (r *Room) recordAttackPerceptionLocked(before statusBefore, actor, turn uuid.UUID, report, readers *skilltest.Observation, writes []statuseffect.Write) perceptionChange {
	change := r.recordPerceptionLocked(before, actor, turn, report, writes)
	if readers != nil {
		w := r.turnWritesLocked(turn)
		w.observations = putObservation(w.observations, *readers)
		change.readers = readers
		change.before = before.pieces
		change.refreshLocked(r, actor)
	}
	return change
}

// Na história, o alvo acrescentado percebeu o golpe na abertura. Só esse
// golpe ganha os leitores novos. O movimento e as demais ações conservam os seus.
func (r *Room) recordAmbushEditLocked(before statusBefore) perceptionChange {
	update := r.session.TakeAmbushUpdate()
	if update == nil {
		return perceptionChange{}
	}
	o := &update.Report
	w := r.turnWritesLocked(o.TurnID)
	if h, ok := w.actionHiddenFrom[o.ActorID]; ok && h.Effect == o.EffectID {
		for _, pid := range update.Viewers {
			if !slices.Contains(h.PerceivedBy, pid) {
				h.PerceivedBy = append(h.PerceivedBy, pid)
			}
		}
		w.actionHiddenFrom[o.ActorID] = h
	}
	return r.recordAttackPerceptionLocked(before, o.ActorID, o.TurnID, o, update.Readers, nil)
}

func (r *Room) openingPerception(turn uuid.UUID, a action.Action) {
	if a.Attack == nil && a.Search == "" && (!a.Stealth || a.Move != nil) {
		return
	}
	r.mu.Lock()
	var change perceptionChange
	actor, act := a.GetActorID(), a.GetID()
	switch {
	case a.Search != "":
		o, err := r.session.Search(actor, turn, act, enum.SkillName(a.Search), r.perceptionPathLocked)
		if err != nil {
			log.Printf("Erro na busca da ficha %s: %v", actor, err)
		} else {
			change = r.recordPerceptionLocked(statusBefore{}, actor, turn, &o, nil)
		}
	case a.Stealth:
		change = r.hideLocked(r.statusBeforeLocked(r.session, &act), actor, turn, act, false)
	default:
		change = r.attackPerceptionLocked(a, turn)
	}
	r.mu.Unlock()
	r.announcePerception(change)
}
