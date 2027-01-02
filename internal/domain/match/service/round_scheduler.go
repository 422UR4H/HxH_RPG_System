package service

import (
	"maps"
	"math"
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/google/uuid"
)

// BarStateSource hands the scheduler the per-character bar state it needs. Implemented by
// *matchsession.MatchSession, which owns the CharacterStatus map; declared here so the domain
// service never imports the session.
//
// carry is the balance that crossed over from the previous round. acted is the ordered list
// of speeds this character has ALREADY OPENED on that bar this round — never the pending ones.
type BarStateSource interface {
	BarState(charID uuid.UUID, bar action.Bar) (carry float64, acted []int)
	OrderAdjustment(charID uuid.UUID, bar action.Bar) int
}

// FeintLink pertence à sucessora. Enquanto a origem espera na fila, só
// bloqueia. Aberta a origem, vale a prioridade dela menos a falta. Depois
// da virada (Late), só o que passou de zero pesa na chave do round novo.
type FeintLink struct {
	PendingOrigin uuid.UUID
	Priority      float64
	Speed         int
	// Owed é o atraso que a própria origem já trazia dos elos anteriores. Só limita o excedente.
	Owed       float64
	Late       bool // o round em que a origem abriu já fechou
	MarginOnly bool // o movimento já aproveitou a vez
}

// Landing é a prioridade em que a sucessora cai no round em que a origem abriu: a da origem
// menos a falta de velocidade e o atraso da Carga. Zero ou menos é o que passa adiante.
func (l FeintLink) Landing(a *action.Action) float64 { return l.Priority - l.delay(a) }

// delay é a falta de velocidade da sucessora mais o atraso da Carga dela.
func (l FeintLink) delay(a *action.Action) float64 {
	speed := math.MaxInt
	for _, bar := range a.Bars() {
		speed = min(speed, a.SpeedOn(bar))
	}
	return float64(max(0, speed-l.Speed) + a.QueueDelay(action.BarAction))
}

// Excess é o que passa ao round seguinte. Nunca é mais que a soma das faltas e da Carga: a
// dívida com que a finta abriu já está na barra e não se cobra outra vez (PO, 2026-12-24).
func (l FeintLink) Excess(a *action.Action) float64 {
	return min(max(0, -l.Landing(a)), l.Owed+l.delay(a))
}

// OwedBy é o atraso ainda em aberto quando a é a próxima finta: o acumulado no mesmo round ou,
// depois da virada, só o excedente que chegou até ela.
func (l FeintLink) OwedBy(a *action.Action) float64 {
	if l.MarginOnly {
		return 0
	}
	if l.Late {
		return l.Excess(a)
	}
	return l.Owed + l.delay(a)
}

// ScheduleInput is everything one scheduling decision reads.
type ScheduleInput struct {
	Queue *action.PriorityQueue
	Round *round.Round
	Bars  BarStateSource
	// Provisional is the price an UNFROZEN bar is going to freeze at. When set, keyOnBar scores
	// (key and gate) against it instead of treating the bar as price-less. Projections set it, and
	// so does OpenNextAction: it selects against the price it will freeze only once an action opens.
	Provisional map[action.Bar]int
	// Sem turno nem pagante, a melhor ação com velocidade de pelo menos 1
	// em cada barra pode abrir em dívida. Depois dela só vale o portão.
	Unstarted     bool
	Feints        map[uuid.UUID]FeintLink
	NewProjection func() QueueProjection
	// Só na espera de quem vê um ataque imitado, a sucessora não
	// disputa o crédito de ação antes dele. Preço e portão não mudam.
	WaitBehindStrike map[uuid.UUID]bool
}

// QueueProjection acompanha os modificadores durante uma única simulação.
// As ações recalculadas substituem apenas as cópias na fila simulada.
type QueueProjection interface {
	SpendOwnAct(opened *action.Action, remaining []*action.Action)
	// Origem nil retira a margem se o próprio ator interromper a sequência.
	ProjectFeint(origin, next *action.Action) *action.Action
}

// OrderSlot is one entry of the projected order: who acts, which clocks it charges, and where
// in the round it lands. It deliberately carries no action identity — the queue is secret, the
// order is public.
type OrderSlot struct {
	ActorID uuid.UUID
	Bars    []action.Bar
	// Speeds traz a contribuição para cada barra, usada na prévia de saldo.
	// A chave usa as velocidades reais. BarSlotPayload leva só a chave e as barras.
	Speeds map[action.Bar]int
	Key    float64
}

// RoundScheduler decides which pending action opens next and when the round is over. It is a
// stateless domain service: all the state lives in the Round and behind BarStateSource.
type RoundScheduler struct{}

// ProvisionalPrices considera apenas as ações da fila que usam cada barra ainda sem preço.
// O piso filtra quem pode definir o preço. As velocidades reais continuam decidindo
// a ordem e o saldo, inclusive para quem ficou abaixo do piso.
func (RoundScheduler) ProvisionalPrices(in ScheduleInput) map[action.Bar]int {
	if in.Round == nil || in.Queue == nil || in.Round.GetMode() != enum.Race {
		return nil
	}
	pending := in.Queue.All()
	prices := map[action.Bar]int{}
	// A maior velocidade positiva sempre entra na conta. Se todas forem nulas ou
	// negativas, conservar o mínimo de 1 para a barra com declarações.
	for _, a := range pending {
		for _, bar := range a.Bars() {
			if _, frozen := in.Round.Price(bar); !frozen {
				prices[bar] = max(1, prices[bar], a.SpeedOn(bar))
			}
		}
	}
	if len(prices) == 0 {
		return prices
	}
	floors := map[action.Bar]int{}
	for bar, fastest := range prices {
		// Arredonda para cima sem somar 3 ao maior inteiro possível.
		floors[bar] = 1 + (fastest-1)/4
	}
	for _, a := range pending {
		for _, bar := range a.Bars() {
			speed := a.SpeedOn(bar)
			if floor, pricing := floors[bar]; pricing && speed >= floor {
				prices[bar] = min(prices[bar], speed)
			}
		}
	}
	return prices
}

// FreezeAt congela os preços calculados ainda com a ação escolhida na fila, só depois
// que ela abriu. A barra que já tinha preço o mantém mesmo com novas declarações.
// No round livre não há preços.
func (RoundScheduler) FreezeAt(r *round.Round, prices map[action.Bar]int) {
	for bar, price := range prices {
		r.FreezePrice(bar, price)
	}
}

// SelectNext returns the pending action that opens next, or nil when nothing passes its gate.
//
// Nil in a Race round is the round-close signal: everything still queued belongs to the next
// round, carrying the roll it already made.
func (rs RoundScheduler) SelectNext(in ScheduleInput) *action.Action {
	if in.Queue == nil {
		return nil
	}
	candidates := in.Queue.All()
	idx, _ := rs.best(in, candidates)
	if idx < 0 {
		return nil
	}
	return candidates[idx]
}

// best is the single scoring pass: the highest-keyed candidate that passes its gate, and where
// it sits. It answers -1 when nothing does.
//
// SelectNext and ProjectRound both go through it, and that is the point — the order the table
// plays and the order the table is shown are computed by the same code, so they cannot drift
// apart.
func (rs RoundScheduler) best(in ScheduleInput, candidates []*action.Action) (int, float64) {
	idx, key := rs.bestPassing(in, candidates, true)
	if idx < 0 && in.Unstarted {
		return rs.bestPassing(in, candidates, false)
	}
	return idx, key
}

// A exceção ignora a falta de saldo, mas preserva os bloqueios da fila
// e exige velocidade positiva em cada barra que a ação realmente cobra.
func (rs RoundScheduler) bestPassing(in ScheduleInput, candidates []*action.Action, gated bool) (int, float64) {
	bestIdx, bestKey := -1, 0.0
	for i, a := range candidates {
		// Um movimento empilhado num pendente não é candidato (D4). "Pendente" é candidates: a
		// fila em SelectNext, o que a simulação ainda não escolheu em ProjectRound — então um
		// anterior adiado adia o empilhado junto, e um anterior escolhido o libera na hora.
		if a.IsBlockedIn(candidates) {
			continue
		}
		key, ok := rs.Priority(in, a)
		if !ok && (gated || in.Feints[a.GetID()].PendingOrigin != uuid.Nil || !canOpenInDebt(a)) {
			continue
		}
		if bestIdx == -1 || in.precedes(a, key, candidates[bestIdx], bestKey) {
			bestIdx, bestKey = i, key
		}
	}
	return bestIdx, bestKey
}

func canOpenInDebt(a *action.Action) bool {
	for _, bar := range a.Bars() {
		if a.SpeedOn(bar) < 1 {
			return false
		}
	}
	return true
}

// AnyEligible reports whether any pending action passes the gate that applies to it. Its
// negation is the round-close predicate: the round ends when nothing pending can still pay.
//
// It is deliberately NOT "when the bars run out". A bar does not zero — it ends wherever it
// ends, debt included. And it is not about the key either: an action whose key fell below the
// price still happens, as long as it had already been granted.
func (rs RoundScheduler) AnyEligible(in ScheduleInput) bool {
	return rs.SelectNext(in) != nil
}

// RoundProjection is the round as it is going to be played (Order) plus every queued action
// that will not open in it (Deferred, in queue order, Key zero).
type RoundProjection struct {
	Order    []OrderSlot
	Deferred []OrderSlot
}

// ProjectOrder returns the projected order alone; see ProjectRound.
//
// No production code calls it: the bars (matchsession.BarsView) read ProjectRound, which also
// reports the deferred actions. It stays as the guard round_scheduler_test.go pins — that the
// projection equals the order the round is actually played in, slot by slot.
func (rs RoundScheduler) ProjectOrder(in ScheduleInput) []OrderSlot {
	return rs.ProjectRound(in).Order
}

// ProjectRound returns the round as it is going to be played: every pending action that can
// still pay, in the order the master will open them, and the ones that cannot (Deferred).
// It is what the general bar publishes.
//
// It SIMULATES THE ROUND FORWARD rather than scoring everything once. Scoring once is wrong
// past the first slot, because a character's second pending action is keyed and gated against
// the state their FIRST one leaves behind — the average slides as soon as that first action
// opens. In the canonical example (price 11; p2 pending at 23 and 17, p1 at 20, p3 at 11) a
// single pass publishes p2 → p1 → p2 → p3, keying p2's second action at 17 as if it were their
// first; the table then plays p2 → p1 → p3 → p2, because that second key drops to
// mean(23,17) − 11 = 9 the moment the first one opens. Position 1 was the only one guaranteed
// right.
//
// So it walks a copy of the bar state, picks the best candidate exactly as SelectNext would,
// records it as opened in the copy, drops it from the candidates, and repeats until nothing
// passes its gate. Nothing real is mutated: the queue hands out a copy and the bar state is
// read through an overlay.
//
// Before a bar's first open it has no frozen price. The projection scores it against the
// PROVISIONAL price (the one the first open will freeze), unless the caller already set
// in.Provisional, so the preview shows the gate the table will actually face. The round itself
// is never frozen by projecting.
func (rs RoundScheduler) ProjectRound(in ScheduleInput) RoundProjection {
	if in.Queue == nil {
		return RoundProjection{}
	}
	sim := &simulatedBars{base: in.Bars, extra: map[simKey][]int{}}
	simIn := in
	simIn.Bars = sim
	simIn.Feints = maps.Clone(in.Feints)
	if simIn.Provisional == nil {
		simIn.Provisional = rs.ProvisionalPrices(in)
	}

	remaining := in.Queue.All() // already a copy — reshaping it cannot touch the queue
	var effects QueueProjection
	if in.NewProjection != nil {
		effects = in.NewProjection()
	}
	var proj RoundProjection
	for len(remaining) > 0 {
		idx, key := rs.best(simIn, remaining)
		if idx < 0 {
			break
		}
		a := remaining[idx]
		slot := slotOf(a)
		slot.Key = key
		proj.Order = append(proj.Order, slot)
		sim.open(a)
		simIn.Unstarted = false
		remaining = append(remaining[:idx], remaining[idx+1:]...)
		if effects != nil {
			effects.SpendOwnAct(a, remaining)
		}
		simIn.advanceFeints(a, key, remaining, idx, effects)
	}
	for _, a := range remaining {
		proj.Deferred = append(proj.Deferred, slotOf(a))
	}
	return proj
}

// A simulação ainda acompanha a margem depois de um movimento, para
// retirá-la em caso de interrupção. A prioridade e os portões são comuns.
func (in ScheduleInput) priorityLink(a *action.Action) (FeintLink, bool) {
	link, ok := in.Feints[a.GetID()]
	return link, ok && !link.MarginOnly
}

func (in ScheduleInput) precedes(a *action.Action, key float64, b *action.Action, other float64) bool {
	_, linked := in.priorityLink(a)
	_, current := in.priorityLink(b)
	return key > other || (key == other && linked && !current)
}

// Só a cópia da simulação anda. O mesmo ator pode ter outra ação
// independente na fila, inclusive uma anterior à finta.
func (in ScheduleInput) advanceFeints(a *action.Action, key float64, remaining []*action.Action, index int, effects QueueProjection) {
	if len(in.Feints) == 0 {
		return
	}
	_, linked := in.Feints[a.GetID()]
	delete(in.Feints, a.GetID())
	for i, next := range remaining {
		link, ok := in.Feints[next.GetID()]
		if !ok || next.GetActorID() != a.GetActorID() {
			continue
		}
		var origin *action.Action
		switch link.PendingOrigin {
		case a.GetID():
			origin = a
			in.Feints[next.GetID()] = FeintLink{Priority: key, Speed: a.Speed.Result}
		case uuid.Nil:
			delete(in.Feints, next.GetID())
		default:
			continue
		}
		if effects != nil {
			remaining[i] = effects.ProjectFeint(origin, next)
		}
	}
	// Após retirar o movimento, o índice dele inicia a parte da fila que
	// chegou depois. Só a margem alcança o primeiro ato posterior do autor.
	if linked && a.HasRealMove() && !a.ChargesActionBar() {
		for i := index; i < len(remaining); i++ {
			if remaining[i].GetActorID() == a.GetActorID() {
				in.Feints[remaining[i].GetID()] = FeintLink{MarginOnly: true}
				if effects != nil {
					remaining[i] = effects.ProjectFeint(a, remaining[i])
				}
				break
			}
		}
	}
}

// slotOf describes an action as a slot, without a key.
func slotOf(a *action.Action) OrderSlot {
	speeds := map[action.Bar]int{}
	for _, bar := range a.Bars() {
		speeds[bar] = a.BarSpeed(bar)
	}
	return OrderSlot{ActorID: a.GetActorID(), Bars: a.Bars(), Speeds: speeds}
}

// simKey addresses one character's one clock.
type simKey struct {
	char uuid.UUID
	bar  action.Bar
}

// simulatedBars is a read-only overlay on the real bar state, used only while ProjectRound
// walks the round forward. It never writes through: extra holds the speeds the simulation has
// opened, appended to whatever the session actually reports.
//
// It keeps RoundScheduler stateless — it is created per call and dies with it.
type simulatedBars struct {
	base        BarStateSource
	extra       map[simKey][]int
	adjustments map[simKey]int
}

func (s *simulatedBars) BarState(charID uuid.UUID, bar action.Bar) (float64, []int) {
	var carry float64
	var acted []int
	if s.base != nil {
		carry, acted = s.base.BarState(charID, bar)
	}
	extra := s.extra[simKey{char: charID, bar: bar}]
	if len(extra) == 0 {
		return carry, acted
	}
	out := make([]int, 0, len(acted)+len(extra))
	out = append(out, acted...)
	out = append(out, extra...)
	return carry, out
}

func (s *simulatedBars) OrderAdjustment(id uuid.UUID, bar action.Bar) int {
	delta := s.adjustments[simKey{char: id, bar: bar}]
	if s.base != nil {
		delta += s.base.OrderAdjustment(id, bar)
	}
	return delta
}

// open records, inside the simulation only, that an action opened — on every bar it charges,
// because a combined action moves both averages.
func (s *simulatedBars) open(a *action.Action) {
	for _, bar := range a.Bars() {
		k := simKey{char: a.GetActorID(), bar: bar}
		s.extra[k] = append(s.extra[k], a.BarSpeed(bar))
		if delta := a.SpeedOn(bar) - a.BarSpeed(bar); delta != 0 {
			if s.adjustments == nil {
				s.adjustments = make(map[simKey]int)
			}
			s.adjustments[k] += delta
		}
	}
}

// Priority devolve a chave efetiva mesmo sem saldo, inclusive para a
// escolha manual. Só a continuação dispensa o portão da barra de ação.
func (rs RoundScheduler) Priority(in ScheduleInput, a *action.Action) (float64, bool) {
	link, linked := in.priorityLink(a)
	key := math.Inf(1)
	admitted := link.PendingOrigin == uuid.Nil
	for _, bar := range a.Bars() {
		k, ok := rs.keyOnBar(in, a, bar)
		if !ok && (!linked || bar != action.BarAction) {
			admitted = false
		}
		if linked && bar == action.BarAction {
			// A falta já inclui a Carga quando atravessou o round.
			k += float64(a.QueueDelay(bar))
		}
		key = min(key, k)
	}
	if math.IsInf(key, 1) {
		return 0, false
	}
	if !linked || link.PendingOrigin != uuid.Nil {
		return key, admitted
	}
	if link.Late {
		// Só o excedente passa, com a Carga já incluída. Uma prioridade que
		// coube no round anterior não deixa nada a descontar. Até com saldo
		// negativo o personagem pode agir, sem um ciclo de rounds vazios.
		return key - link.Excess(a), admitted
	}
	priority := link.Landing(a)
	return priority, admitted && priority > 0
}

// Admits usa os mesmos portões da seleção, sem o empilhamento de movimento.
func (rs RoundScheduler) Admits(in ScheduleInput, a *action.Action) bool {
	_, ok := rs.Priority(in, a)
	return ok
}

// WaitingActions liga cada barra à declaração que limita o crédito de cada personagem.
type WaitingActions map[action.Bar]map[uuid.UUID]*action.Action

// WaitingActions escolhe a próxima declaração de cada personagem por barra antes
// de liquidar qualquer saldo. A ação combinada disputa pela menor chave, como
// na abertura. Mesmo sem saldo, vale a primeira desbloqueada. Se só houver
// declarações bloqueadas na barra, a melhor delas ainda limita o crédito.
func (rs RoundScheduler) WaitingActions(in ScheduleInput) WaitingActions {
	if in.Queue == nil || in.Queue.IsEmpty() {
		return nil
	}
	type choice struct {
		act     *action.Action
		key     float64
		blocked bool
	}
	best := map[simKey]choice{}
	pending := in.Queue.All()
	for _, a := range pending {
		key, _ := rs.Priority(in, a)
		blocked := a.IsBlockedIn(pending) || in.Feints[a.GetID()].PendingOrigin != uuid.Nil
		for _, bar := range a.Bars() {
			if bar == action.BarAction && in.WaitBehindStrike[a.GetID()] {
				continue
			}
			k := simKey{char: a.GetActorID(), bar: bar}
			prev := best[k]
			if prev.act == nil || (prev.blocked && !blocked) || (prev.blocked == blocked && in.precedes(a, key, prev.act, prev.key)) {
				best[k] = choice{act: a, key: key, blocked: blocked}
			}
		}
	}
	waiting := WaitingActions{}
	for k, pick := range best {
		if waiting[k.bar] == nil {
			waiting[k.bar] = map[uuid.UUID]*action.Action{}
		}
		waiting[k.bar][k.char] = pick.act
	}
	return waiting
}

// BestPendingFor returns the pending action that would open first for one character on one
// bar, or nil when they have none there.
//
// It exists for the reaction: reacting actively consumes the action you had queued, and the
// one it consumes is the moment that was about to be spent — the best key. Scoring reuses
// keyOnBar, so this invents no criterion the round did not already have.
//
// The gate is deliberately NOT consulted. An action that could not have opened this round is
// still the one whose moment the reaction takes; refusing to consume it would let a character
// react AND keep a queued action, which is the trade the Disadvantage is paying for.
//
// Só os NÃO bloqueados contam (spec 2026-11-06 D6): a cabeça de uma cadeia de movimentos é "o
// momento prestes a ser gasto", não o empilhado mais rápido. Quando a barra não tem nenhum
// candidato desbloqueado, vale qualquer pendente nela, como antes.
func (rs RoundScheduler) BestPendingFor(in ScheduleInput, actorID uuid.UUID, bar action.Bar) *action.Action {
	if in.Queue == nil {
		return nil
	}
	if best := rs.BestPendingWhere(in, actorID, bar, true, nil); best != nil {
		return best
	}
	return rs.BestPendingWhere(in, actorID, bar, false, nil)
}

// BestPendingWhere é uma passada de BestPendingFor: o pendente de melhor chave do personagem na
// barra, pulando os bloqueados quando unblockedOnly e o que skip recusar (nil = nada). Bloqueado é
// sempre medido contra a fila inteira de in.Queue — tirar um candidato da conta nunca desbloqueia
// quem está empilhado nele. MatchSession.consumePendingFor usa as duas passadas separadas para que
// uma reação de duas barras escolha os desbloqueados de todas antes de cair no fallback.
func (rs RoundScheduler) BestPendingWhere(in ScheduleInput, actorID uuid.UUID, bar action.Bar, unblockedOnly bool, skip func(*action.Action) bool) *action.Action {
	if in.Queue == nil {
		return nil
	}
	pending := in.Queue.All()
	var best *action.Action
	bestKey := math.Inf(-1)
	for _, a := range pending {
		if a.GetActorID() != actorID || !slices.Contains(a.Bars(), bar) {
			continue
		}
		if unblockedOnly && (a.IsBlockedIn(pending) || in.Feints[a.GetID()].PendingOrigin != uuid.Nil) {
			continue
		}
		if skip != nil && skip(a) {
			continue
		}
		// The gate (ok) is deliberately ignored — an action that could not have opened this
		// round is still the one whose moment the reaction takes, per this function's own doc
		// comment. keyOnBar now hands back the REAL key even when ineligible (a real key can be
		// negative — a deep-in-debt carry, see BarEconomy.Key), so there is no more 0 sentinel
		// to distrust here. bestKey still starts at -Inf rather than 0, on the same principle:
		// nothing scored here should be able to lose to an arbitrary constant.
		key, _ := rs.keyOnBar(in, a, bar)
		if _, linked := in.priorityLink(a); linked {
			key, _ = rs.Priority(in, a)
		}
		if best == nil || in.precedes(a, key, best, bestKey) {
			best, bestKey = a, key
		}
	}
	return best
}

// keyOnBar scores one action against one of the bars it charges.
func (rs RoundScheduler) keyOnBar(in ScheduleInput, a *action.Action, bar action.Bar) (float64, bool) {
	speed := a.SpeedOn(bar)
	// A troca para livre preserva o estado das barras, mas ele não pesa na fila.
	if in.Round != nil && in.Round.GetMode() == enum.Free {
		return float64(speed - a.QueueDelay(bar)), true
	}

	var carry float64
	var acted []int
	if in.Bars != nil {
		carry, acted = in.Bars.BarState(a.GetActorID(), bar)
	}

	price, frozen := 0, false
	if in.Round != nil {
		price, frozen = in.Round.Price(bar)
	}
	if !frozen {
		// Not frozen yet: a projection before the bar's first open supplies the price it WILL
		// freeze at, and the bar is scored (key and gate) against it.
		provisional, ok := in.Provisional[bar]
		if !ok {
			// Sem preço a carga ainda atrasa, mas não há portão.
			return carry + float64(speed-a.QueueDelay(bar)), true
		}
		price = provisional
	}

	eco := BarEconomy{}
	// The key is computed either way. Priority (via best/SelectNext/ProjectOrder) discards it the
	// instant ok is false and never looks at the value, so a 0 sentinel there cost nothing —
	// but BestPendingFor deliberately keeps scoring an ineligible candidate (see its own
	// comment: the gate is not consulted for a reaction's consumption), and a literal 0 in
	// place of the real key let an ineligible action's sentinel outrank an eligible one's
	// genuinely negative key. Returning the real key regardless of ok closes that without
	// touching what ok means to either caller.
	// A média da chave inclui as velocidades reais de todas as ações.
	// Reponha na soma a diferença dos pagamentos anteriores, só para a ordem.
	if len(acted) > 0 {
		speed += in.Bars.OrderAdjustment(a.GetActorID(), bar)
	}
	key := eco.Key(carry, acted, speed, price) - float64(a.QueueDelay(bar))
	if !eco.IsEligible(carry, acted, a.BarSpeed(bar), price) {
		return key, false
	}
	return key, true
}
