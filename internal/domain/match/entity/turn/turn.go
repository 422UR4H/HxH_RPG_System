package turn

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

type Turn struct {
	id        uuid.UUID
	action    action.Action
	reactions []action.Action
	// openedReactions is the order the MASTER opened the reactions, which is not the order
	// they arrived — reactions land whenever their players send them, and the master picks.
	// The chain walks this order, and walking it in reverse produces a different outcome; that
	// is game power, not a matter of pacing.
	openedReactions []uuid.UUID
	masterActions   []action.MasterAction
	finishedAt      *time.Time
	// storyAt é o horário da história em que o turno abriu: fixado na abertura, em memória, e
	// só gravado quando o turno fecha (nada dentro de um turno aberto vai ao banco).
	storyAt *time.Time
	// openedAt é o instante real (do relógio da sala, em µs) em que o turno abriu; zero num
	// turno que nunca passou pela abertura (testes). É o turns.created_at.
	openedAt time.Time
	// reactionOpenedAt é o instante real em que o mestre abriu cada reação (a primeira vez);
	// uma reação nunca aberta não tem entrada. É o actions.opened_at dela.
	reactionOpenedAt map[uuid.UUID]time.Time
	// escapeLandings is where the MASTER put the piece of an escape, keyed by the reaction's
	// own ID — chosen over edit_action while the turn is open (front-combat-phases.md §6A.5,
	// B13). It is only a standing choice: the resolver copies it into the resolution only
	// for an escape that FAILED, and an escape that passes goes to its own slot whatever is
	// stored here. nil until the first choice.
	escapeLandings map[uuid.UUID][3]int
	// seated is every reaction the ENGINE attached rather than a player: the default reaction
	// (action.ReactDefault) MatchSession seats for each character the attack names, the moment
	// the turn opens. It is the target's answer until the target sends one of its own, which
	// replaces it (ReplaceSeated) — even when they answer "default" too; MatchSession then moves
	// the seated one's dice and edits onto theirs, so nothing is rolled again. nil until the
	// first seat.
	seated map[uuid.UUID]bool
	// Cada golpe guarda dados independentes, inclusive quando a mesma ficha
	// responde a vários. Os da ação principal ficam no próprio turno.
	StrikeDice
	counterDice map[uuid.UUID]*StrikeDice
	grabDice    map[grabKey]*action.RollAttempts
	// A exclusão do teste pelo mestre não desfaz o empate ocorrido neste turno.
	tiedHolds []HoldTie
	// A barra cobrada na abertura não muda com as edições do mestre.
	canAttemptEscape bool
}

func (t *Turn) CanAttemptEscape() bool { return t.canAttemptEscape }
func (t *Turn) MarkEscapeAttempt()     { t.canAttemptEscape = false }

type HoldTie struct {
	EffectID uuid.UUID
	HolderID uuid.UUID
}

func (t *Turn) AddHoldTie(tie HoldTie) { t.tiedHolds = append(t.tiedHolds, tie) }

// ForgetHoldTies vale quando a batalha acaba com o turno aberto: a trava acabou com ela.
func (t *Turn) ForgetHoldTies() { t.tiedHolds = nil }

func (t *Turn) TiedHolds() []HoldTie { return slices.Clone(t.tiedHolds) }

func NewTurn(action action.Action) *Turn {
	return &Turn{
		id:               uuid.New(),
		action:           action,
		canAttemptEscape: action.ChargesActionBar(),
	}
}

func (t *Turn) SetStoryAt(at time.Time) { t.storyAt = &at }

func (t *Turn) GetStoryAt() *time.Time { return t.storyAt }

// SetOpenedAt fixa o instante real da abertura do turno.
func (t *Turn) SetOpenedAt(at time.Time) { t.openedAt = at }

// GetOpenedAt é o instante real da abertura; zero se nunca fixado.
func (t *Turn) GetOpenedAt() time.Time { return t.openedAt }

// OpenReactionAt é OpenReaction registrando o instante da abertura — o primeiro: abrir de novo
// não o move.
func (t *Turn) OpenReactionAt(id uuid.UUID, at time.Time) bool {
	if !t.OpenReaction(id) {
		return false
	}
	if _, ok := t.reactionOpenedAt[id]; !ok {
		if t.reactionOpenedAt == nil {
			t.reactionOpenedAt = make(map[uuid.UUID]time.Time)
		}
		t.reactionOpenedAt[id] = at
	}
	return true
}

// ReactionOpenedAt é o instante em que a reação foi aberta; false se nunca foi.
func (t *Turn) ReactionOpenedAt(id uuid.UUID) (time.Time, bool) {
	at, ok := t.reactionOpenedAt[id]
	return at, ok
}

func (t *Turn) GetID() uuid.UUID {
	return t.id
}

func (t *Turn) AddMasterAction(ma action.MasterAction) {
	t.masterActions = append(t.masterActions, ma)
}

func (t *Turn) AddReaction(action *action.Action) {
	t.reactions = append(t.reactions, *action)
}

// Seat attaches a reaction on the target's behalf — the default one, before the target says
// anything. See the seated field's own doc.
func (t *Turn) Seat(r *action.Action) {
	t.AddReaction(r)
	if t.seated == nil {
		t.seated = make(map[uuid.UUID]bool)
	}
	t.seated[r.GetID()] = true
}

// IsSeated reports whether a reaction on this turn is one the engine attached and no player has
// answered yet.
func (t *Turn) IsSeated(id uuid.UUID) bool { return t.seated[id] }

// SeatedFor procura a reação padrão à ação principal.
func (t *Turn) SeatedFor(actorID uuid.UUID) *action.Action {
	return t.SeatedForParent(actorID, t.action.GetID())
}

func (t *Turn) SeatedForParent(actorID, parentID uuid.UUID) *action.Action {
	if r := t.ReactionForParent(actorID, parentID); r != nil && t.IsSeated(r.GetID()) {
		return r
	}
	return nil
}

func (t *Turn) ReactionForParent(actorID, parentID uuid.UUID) *action.Action {
	for i := range t.reactions {
		r := &t.reactions[i]
		if r.ReactToID == parentID && r.GetActorID() == actorID {
			return r
		}
	}
	return nil
}

// Counterattack é o golpe que ainda acontece, aberto ou não. Só uma
// resposta direta à ação principal pode ser um contra-ataque.
func (t *Turn) Counterattack(id uuid.UUID) *action.Action {
	r := t.ReactionRef(id)
	if r == nil || r.ReactToID != t.action.GetID() || r.ReactionKind != action.ReactCounterattack ||
		r.Attack == nil || r.StrikeSuspended || r.Chain.Skipped ||
		len(r.TargetID) != 1 || r.TargetID[0] != t.action.GetActorID() || !slices.Contains(t.action.TargetID, r.GetActorID()) {
		return nil
	}
	return r
}

// CanOpenReaction impede dar a palavra a uma defesa antes do golpe
// correspondente ou enquanto ele estiver suspenso.
func (t *Turn) CanOpenReaction(r *action.Action) bool {
	return r.ReactToID == t.action.GetID() || (t.IsOpened(r.ReactToID) && t.Counterattack(r.ReactToID) != nil)
}

// ReplaceSeated swaps a seated reaction for the one its target just sent, which has to be on
// the turn already (AddReaction). The newcomer takes the seated one's place in the opening
// order: if the master had already given the default the floor, the character is still the one
// holding it — they only answered differently. Reports whether seatedID was seated here.
func (t *Turn) ReplaceSeated(seatedID, newID uuid.UUID) bool {
	if !t.seated[seatedID] {
		return false
	}
	delete(t.seated, seatedID)
	t.removeReaction(seatedID)
	// Quem responde herda o lugar na ordem de abertura — e o instante dela.
	if at, ok := t.reactionOpenedAt[seatedID]; ok {
		delete(t.reactionOpenedAt, seatedID)
		if _, has := t.reactionOpenedAt[newID]; !has {
			t.reactionOpenedAt[newID] = at
		}
	}
	if i := slices.Index(t.openedReactions, seatedID); i >= 0 {
		if slices.Contains(t.openedReactions, newID) {
			t.openedReactions = slices.Delete(t.openedReactions, i, i+1)
		} else {
			t.openedReactions[i] = newID
		}
	}
	return true
}

// Unseat takes a seated reaction off the turn — the attack stopped naming its character (the
// master edited the targets). A reaction a player sent is never unseated.
func (t *Turn) Unseat(id uuid.UUID) bool {
	if !t.seated[id] {
		return false
	}
	delete(t.seated, id)
	t.removeReaction(id)
	if i := slices.Index(t.openedReactions, id); i >= 0 {
		t.openedReactions = slices.Delete(t.openedReactions, i, i+1)
	}
	delete(t.escapeLandings, id)
	delete(t.reactionOpenedAt, id)
	return true
}

// DropUnopened tira do turno uma reação que o mestre ainda não abriu — sentada ou enviada —, com
// a escolha de pouso dela. Uma reação aberta fica: o que já foi narrado não sai. Diz se tirou.
// Usado quando um status novo proíbe o que o personagem tinha mandado (MatchSession.
// DropRefusedByStatus), que senta outra no lugar.
func (t *Turn) DropUnopened(id uuid.UUID) bool {
	if slices.Contains(t.openedReactions, id) || t.ReactionRef(id) == nil {
		return false
	}
	delete(t.seated, id)
	t.removeReaction(id)
	delete(t.escapeLandings, id)
	return true
}

// ReactionIndex é a posição da reação entre as do turno; -1 se ela não está nele.
func (t *Turn) ReactionIndex(id uuid.UUID) int {
	for i := range t.reactions {
		if t.reactions[i].GetID() == id {
			return i
		}
	}
	return -1
}

// RestoreUnopened põe de volta uma reação que DropUnopened tirou, como estava: na posição dada
// (o fim, se ela não existe mais), sentada ou não, com a escolha de pouso dela. Quem chama
// revalida antes (MatchSession.RestoreSwappedReactions); o turno só a recoloca.
func (t *Turn) RestoreUnopened(r action.Action, index int, seated bool, landing *[3]int) {
	if index < 0 || index > len(t.reactions) {
		index = len(t.reactions)
	}
	t.reactions = slices.Insert(t.reactions, index, r)
	if seated {
		if t.seated == nil {
			t.seated = make(map[uuid.UUID]bool)
		}
		t.seated[r.GetID()] = true
	}
	if landing != nil {
		t.SetEscapeLanding(r.GetID(), *landing)
	}
}

// IsOpened diz se o mestre já deu a palavra a esta reação.
func (t *Turn) IsOpened(id uuid.UUID) bool { return slices.Contains(t.openedReactions, id) }

func (t *Turn) removeReaction(id uuid.UUID) {
	for i := range t.reactions {
		if t.reactions[i].GetID() == id {
			t.reactions = slices.Delete(t.reactions, i, i+1)
			return
		}
	}
}

func (t *Turn) Close(finishedAt time.Time) {
	t.finishedAt = &finishedAt
}

func (t *Turn) GetAction() action.Action {
	return t.action
}

// ActionRef and ReactionRef hand out POINTERS, unlike GetAction/GetReactions which copy.
//
// The copies exist so a reader cannot mutate the turn by accident. The master's edit is the
// one caller that must mutate it — the edited action IS the action — so it gets the real
// thing, deliberately and narrowly, rather than by turning the safe accessors unsafe.
func (t *Turn) ActionRef() *action.Action { return &t.action }

func (t *Turn) ReactionRef(id uuid.UUID) *action.Action {
	for i := range t.reactions {
		if t.reactions[i].GetID() == id {
			return &t.reactions[i]
		}
	}
	return nil
}

func (t *Turn) GetReactions() []action.Action {
	reactionsCp := make([]action.Action, len(t.reactions))
	copy(reactionsCp, t.reactions)
	return reactionsCp
}

func (t *Turn) GetMasterActions() []action.MasterAction {
	masterActionsCp := make([]action.MasterAction, len(t.masterActions))
	copy(masterActionsCp, t.masterActions)
	return masterActionsCp
}

func (t *Turn) GetFinishedAt() *time.Time {
	return t.finishedAt
}

// OpenReaction records that the master passed the microphone to one of the attached
// reactions, and reports whether it found it. Idempotent: opening the same one twice does not
// give it a second slot in the order.
func (t *Turn) OpenReaction(id uuid.UUID) bool {
	found := false
	for i := range t.reactions {
		if t.reactions[i].GetID() == id {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	if slices.Contains(t.openedReactions, id) {
		return true
	}
	t.openedReactions = append(t.openedReactions, id)
	return true
}

// OpenedReactionIDs returns a copy of the opening order.
func (t *Turn) OpenedReactionIDs() []uuid.UUID {
	out := make([]uuid.UUID, len(t.openedReactions))
	copy(out, t.openedReactions)
	return out
}

// UnopenedReactions is every attached reaction the master has not yet given the floor to.
//
// They ARE in the calculation — the chain walks the opened ones first and then everyone left
// over, each with the reaction attached for them (service.buildChainOrder) — so nobody is
// punished mechanically. What they lose is the moment to narrate.
func (t *Turn) UnopenedReactions() []action.Action {
	out := make([]action.Action, 0, len(t.reactions))
	for i := range t.reactions {
		if !slices.Contains(t.openedReactions, t.reactions[i].GetID()) {
			out = append(out, t.reactions[i])
		}
	}
	return out
}

// AwaitingTheFloor is what close_turn asks the master to confirm away: the unopened reactions a
// PLAYER sent and is waiting to narrate. A seated default was never sent — nobody is waiting to
// tell it — and a nothing has nothing to tell (ReactionKind.AwaitsNarration). Both stay openable
// by the master; they just do not hold the close.
func (t *Turn) AwaitingTheFloor() []action.Action {
	out := make([]action.Action, 0, len(t.reactions))
	for _, r := range t.UnopenedReactions() {
		if !r.StrikeSuspended && r.ReactionKind.AwaitsNarration() && !t.seated[r.GetID()] {
			out = append(out, r)
		}
	}
	return out
}

// SetEscapeLanding records where the master decided a failed escape leaves the piece. Setting
// it again replaces the previous choice. The turn does not judge the reaction or the position
// — MatchSession.SetEscapeLanding does, before calling this.
func (t *Turn) SetEscapeLanding(reactionID uuid.UUID, pos [3]int) {
	if t.escapeLandings == nil {
		t.escapeLandings = make(map[uuid.UUID][3]int)
	}
	t.escapeLandings[reactionID] = pos
}

// ClearEscapeLanding takes the master's choice back: a failed escape goes back to staying
// where it stood. Clearing what was never set is a no-op.
func (t *Turn) ClearEscapeLanding(reactionID uuid.UUID) {
	delete(t.escapeLandings, reactionID)
}

// EscapeLandings returns a copy of every landing the master has chosen, by reaction ID.
func (t *Turn) EscapeLandings() map[uuid.UUID][3]int {
	out := make(map[uuid.UUID][3]int, len(t.escapeLandings))
	for id, pos := range t.escapeLandings {
		out[id] = pos
	}
	return out
}

// StrikeDice guarda os dados condicionais por ficha, mesmo que a reação
// seja substituída. A Defesa do retorno é por origem do dano devolvido.
type StrikeDice struct {
	defaultDefense map[uuid.UUID]*action.RollAttempts
	defaultDodge   map[uuid.UUID]*action.RollAttempts
	stunDice       map[uuid.UUID]*action.RollAttempts
	returnDefense  map[uuid.UUID]*action.RollAttempts
}

// DiceFor lê sem criar dados durante a previsão.
func (t *Turn) DiceFor(id uuid.UUID) StrikeDice {
	if id == t.action.GetID() {
		return t.StrikeDice
	}
	if d := t.counterDice[id]; d != nil {
		return *d
	}
	return StrikeDice{}
}

// DiceForRef só é usado pela sessão, ao completar os dados faltantes.
func (t *Turn) DiceForRef(id uuid.UUID) *StrikeDice {
	if id == t.action.GetID() {
		return &t.StrikeDice
	}
	if t.counterDice == nil {
		t.counterDice = make(map[uuid.UUID]*StrikeDice)
	}
	if t.counterDice[id] == nil {
		t.counterDice[id] = &StrikeDice{}
	}
	return t.counterDice[id]
}

// StunAttempts são os dados do teste de atordoamento do alvo neste turno (cópia); vazio se
// ainda não caíram.
func (t StrikeDice) StunAttempts(targetID uuid.UUID) action.RollAttempts {
	return copyAttempts(t.stunDice[targetID])
}

// ReturnDefense lê os dados sem criar estado na prévia.
func (t StrikeDice) ReturnDefense(source uuid.UUID) action.RollAttempts {
	return copyAttempts(t.returnDefense[source])
}

func copyAttempts(a *action.RollAttempts) action.RollAttempts {
	if a == nil {
		return action.RollAttempts{}
	}
	return action.RollAttempts{
		Primary: slices.Clone(a.Primary),
		Extra:   slices.Clone(a.Extra),
	}
}

// DefaultDefenseRef guarda o conjunto e os extras já tirados para o alvo.
func (t *StrikeDice) DefaultDefenseRef(targetID uuid.UUID) *action.RollAttempts {
	return attemptsRef(&t.defaultDefense, targetID)
}

// DefaultDodgeRef é o DefaultDefenseRef da esquiva por reflexo da reação padrão.
func (t *StrikeDice) DefaultDodgeRef(targetID uuid.UUID) *action.RollAttempts {
	return attemptsRef(&t.defaultDodge, targetID)
}

// StunAttemptsRef é o conjunto vivo do alvo, criado vazio na primeira vez: quem rola (a sessão)
// completa nele os dados que faltam.
func (t *StrikeDice) StunAttemptsRef(targetID uuid.UUID) *action.RollAttempts {
	return attemptsRef(&t.stunDice, targetID)
}

// ReturnDefenseRef identifica a rolagem pelo alvo, mesmo quando o mestre muda a ordem.
func (t *StrikeDice) ReturnDefenseRef(source uuid.UUID) *action.RollAttempts {
	return attemptsRef(&t.returnDefense, source)
}

func attemptsRef(rolls *map[uuid.UUID]*action.RollAttempts, id uuid.UUID) *action.RollAttempts {
	if *rolls == nil {
		*rolls = make(map[uuid.UUID]*action.RollAttempts)
	}
	if (*rolls)[id] == nil {
		(*rolls)[id] = &action.RollAttempts{}
	}
	return (*rolls)[id]
}
