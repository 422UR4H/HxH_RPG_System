package game

import (
	"slices"
	"sort"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A corrente de testes de uma ação ou reação na sala (spec 2026-12-06 §5, fase 2). A sessão a
// guarda e a anda; a sala decide quem a recebe e quando:
//   - o mestre recebe action_chain_updated a cada mudança, também na fila, com o resultado
//     previsto;
//   - o dono, antes de a corrente acontecer, só a declaração (DeclaredChain) no action_enqueued,
//     no reaction_attached e no match_full_state (ownQueue/ownReactions);
//   - cada jogador, depois de acontecer, os passos (se percebe o ator) e só os testes de que é
//     leitor, cortados por skilltest.ViewFor.
//
// O que a corrente faz ao acontecer, ou depois por uma mudança (matchsession.ChainHappening), passa
// por um caminho só: applyChainHappeningLocked (escritas de status pela regra da casa, leitores,
// action_chain_updated) e announceChainNews, sem a trava.

// Guarda com as correntes a visão do autor da finta registrada na
// abertura. A persistência pode drenar turnWrites antes do anúncio.
type settledChains struct {
	chains          []skilltest.Chain
	hiddenAtOpen    appmatch.HiddenFrom
	hiddenReactions map[uuid.UUID]appmatch.HiddenFrom
	rootReactions   map[uuid.UUID]uuid.UUID
}

// hiddenTotals escreve em v os totais da resolução final que este jogador não pode ver
// (skilltest.HidesFinalTotal): o do golpe e o de cada reação.
func (s settledChains) hiddenTotals(v *domainservice.Viewer, pid uuid.UUID) {
	cs := s.chains
	for i := range cs {
		if !skilltest.HidesFinalTotal(&cs[i], skilltest.ChainReader{Player: pid}) {
			continue
		}
		if cs[i].Origin == skilltest.OriginReaction {
			if v.HideReactionTotals == nil {
				v.HideReactionTotals = map[uuid.UUID]bool{}
			}
			v.HideReactionTotals[cs[i].ActionID] = true
		} else {
			v.HideHitTotal = true
		}
	}
}

// chainNews é o que applyChainHappeningLocked deixou para anunciar sem a trava.
type chainNews struct {
	perceptions []perceptionChange
	// settled são as correntes do turno que fechou. Elas podem sair da sessão antes de a resolução
	// final ser publicada, e é por elas que cada jogador perde o total que não pode ver.
	settled settledChains
	// deliveries são os action_chain_updated montados sob a trava (o mestre primeiro).
	deliveries []skillTestDelivery
	// A leitura muda as barras até para o alvo que não viu o autor na abertura.
	feintReaders []*Client
	// statuses são a Guarda aberta posta ou tirada no turno aberto (ou fora dele), assentada pelo
	// mesmo caminho de uma mudança de status (settleStatusChangeLocked), uma por leva.
	statuses []settledStatus
	// closedChars são os personagens cuja Guarda mudou no fechamento de um turno: as escritas já
	// estão no turno que fechou; falta só a lista nova de status a quem vê.
	closedChars []uuid.UUID
	// closedHP e closedCancelled são, no fechamento, a Vida que o último desconto de um tratar
	// tirou e as ações da fila que o Morto dele tirou (E12/E15): já no turno que fechou; falta
	// anunciar, como o fechamento anuncia os seus.
	closedHP        []matchsession.DamagedCharacter
	closedCancelled []cancelledNotice
	// Testes da cobrança cuja lista de efeitos vem com esta corrente.
	elapsedTests [][]*skilltest.Check
}

func (n chainNews) empty() bool {
	return len(n.perceptions) == 0 && len(n.deliveries) == 0 && len(n.feintReaders) == 0 &&
		len(n.statuses) == 0 && len(n.closedChars) == 0 && len(n.closedHP) == 0 && len(n.closedCancelled) == 0 && len(n.elapsedTests) == 0
}

// merge junta duas notícias na ordem: as correntes de n antes das de o.
func (n chainNews) merge(o chainNews) chainNews {
	n.perceptions = append(n.perceptions, o.perceptions...)
	n.deliveries = append(n.deliveries, o.deliveries...)
	n.feintReaders = append(n.feintReaders, o.feintReaders...)
	n.closedChars = append(n.closedChars, o.closedChars...)
	n.statuses = append(n.statuses, o.statuses...)
	n.closedHP = append(n.closedHP, o.closedHP...)
	n.closedCancelled = append(n.closedCancelled, o.closedCancelled...)
	n.elapsedTests = append(n.elapsedTests, o.elapsedTests...)
	return n
}

// beforeChains deixa a projeção final das fichas para depois das correntes.
// A leva de testes espera a última lista da cobrança, mesmo que uma ficha
// tenha rolado e outra tenha mudado só a reserva. A gravação não espera.
func (p *elapsedCharge) beforeChains(groups ...*chainNews) {
	for _, group := range slices.Backward(groups) {
		start := len(p.laterStatus)
		p.laterStatus = append(p.laterStatus, group.closedChars...)
		for _, status := range group.statuses {
			p.laterStatus = append(p.laterStatus, status.change.Characters...)
			p.laterStatus = append(p.laterStatus, status.followed...)
		}
		chars := p.laterStatus[start:]
		for i, news := range p.news {
			if len(news.tests) > 0 && slices.ContainsFunc(chars, func(id uuid.UUID) bool { return slices.Contains(news.related, id) }) {
				group.elapsedTests = append(group.elapsedTests, news.tests)
				p.news[i].tests = nil
			}
		}
	}
}

// announceChainNews manda as correntes (o mestre primeiro) e só então o que a Guarda mudou
// (status_effects_updated e o que mais a mudança de status anuncia). O chamador NÃO segura
// nenhuma trava.
func (r *Room) announceChainNews(n chainNews) {
	for _, c := range n.perceptions {
		r.announcePerception(c)
	}
	for _, d := range n.deliveries {
		d.client.SendMessage(d.msg)
	}
	for _, c := range n.feintReaders {
		r.syncFeintReaderBars(c)
	}
	// A resolução que a mudança refez vai depois da lista nova de status, como a da abertura
	// (status_effects_updated → resolution_updated).
	for _, s := range n.statuses {
		res, age := s.res, s.resAge
		s.res = nil
		r.announceStatusChange(s)
		defer r.publishResolution(s.turnID, res, age)
	}
	r.broadcastHpChanges(n.closedHP)
	if len(n.closedCancelled) > 0 {
		r.announceStatusCancelled(n.closedCancelled)
	}
	if len(n.closedChars) > 0 {
		r.syncStatusViews(uniqueIDs(n.closedChars))
	}
	if len(n.elapsedTests) > 0 {
		r.announceClockIfActive(func() {
			for _, tests := range n.elapsedTests {
				r.sendAutomaticTests(tests, uuid.Nil)
			}
		})
	}
}

// maxChainDrains limita as voltas do drainChainHappeningLocked: assentar a Guarda relê o turno,
// e a releitura pode deixar outra mudança pendente; a corrente corta a recursão sozinha (a
// Guarda só muda na passagem), então duas voltas bastam — o limite é só um cinto.
const maxChainDrains = 4

// drainChainHappeningLocked recolhe o que as correntes fizeram nos caminhos que não o devolvem
// (TakeChainHappening: uma mudança de status, a releitura do turno, o desfazer, a abertura de
// reação) e o aplica como o turno aberto (ou fora de turno). Toda seção crítica que pode andar
// uma corrente o chama antes de soltar a trava, senão outro comando pode trocar o turno no meio e
// a mudança seria gravada no turno errado. Por isso os três fechamentos também o chamam antes do
// Execute; o handleClientMessage o chama ainda uma vez no
// fim de todo comando, para o que um caminho sem chamada própria deixou. O chamador segura r.mu
// (escrita).
func (r *Room) drainChainHappeningLocked() chainNews {
	var out chainNews
	if r.session == nil {
		return out
	}
	for range maxChainDrains {
		h := r.session.TakeChainHappening()
		if h.Empty() {
			break
		}
		out = out.merge(r.applyChainHappeningLocked(h, nil))
	}
	// Uma substituição da padrão já aberta ou a conversão de um repelir
	// também pode abrir o golpe, sem outro open_reaction do mestre.
	if id := r.openTurnIDLocked(); id != uuid.Nil && r.session.HasReactionStrikes() {
		t := r.session.GetActiveRound().CurrentTurn()
		for _, rid := range t.OpenedReactionIDs() {
			if a := t.Counterattack(rid); a != nil {
				change := r.attackPerceptionLocked(*a, id)
				if change.report != nil || change.actor != uuid.Nil {
					out.perceptions = append(out.perceptions, change)
				}
			}
		}
	}
	return out
}

// applyChainHappeningLocked aplica o que uma corrente fez:
//   - as escritas de status (a Guarda aberta) vão pelo caminho dos status: com closed (as
//     correntes que aconteceram no fechamento), carimbadas e guardadas no turno que fechou, como
//     o Morto (recordDeathsLocked); sem ele, settleStatusChangeLocked — turno aberto, guardadas
//     para o fechamento; fora de turno, gravadas antes do aviso. Uma Guarda posta e tirada no
//     mesmo turno aberto se desfaz como a remoção do mestre de um efeito do mesmo turno
//     (undoInTurnAppliesLocked), e o par que chega na mesma leva se anula aqui (eraseAppliedPairs);
//   - as correntes que aconteceram, e as cuja Guarda mudou, ganham os leitores
//     (grantChainViewersLocked) e o action_chain_updated de cada destinatário, montado aqui;
//   - passar contra a finta dá ao dono do alvo a leitura e as barras reais. Só quem viu o
//     autor na abertura recebe também feint_perceived (feintsPassedLocked).
//
// O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) applyChainHappeningLocked(h matchsession.ChainHappening, closed *turnentity.Turn) chainNews {
	return r.applyChainHappeningReadersLocked(h, closed, nil)
}

// chainReaders são, por ação, os jogadores que tinham linha de leitor em algum teste da corrente
// ANTES de uma mudança do mestre (os testes tirados inclusive): quem vai receber o aviso mesmo
// que já não leia nada (a forma "sumiu", tests: []).
type chainReaders map[uuid.UUID][]uuid.UUID

// chainReadersLocked colhe os leitores de cada corrente da sessão. O mestre nunca é linha. O
// chamador segura r.mu.
func (r *Room) chainReadersLocked() chainReaders {
	out := chainReaders{}
	if r.session == nil {
		return out
	}
	for _, ch := range r.session.Chains() {
		var ids []uuid.UUID
		for _, t := range ch.Tests {
			for _, v := range t.Viewers {
				if v.PlayerID != r.masterUUID && !slices.Contains(ids, v.PlayerID) {
					ids = append(ids, v.PlayerID)
				}
			}
		}
		if len(ids) > 0 {
			out[ch.ActionID] = ids
		}
	}
	return out
}

// applyChainHappeningReadersLocked é o applyChainHappeningLocked que também leva os leitores de
// antes da mudança (prev, pode ser nil) ao action_chain_updated.
func (r *Room) applyChainHappeningReadersLocked(
	h matchsession.ChainHappening, closed *turnentity.Turn, prev chainReaders,
) chainNews {
	var out chainNews
	s := r.session
	now := r.now().Truncate(time.Microsecond)
	writes := eraseAppliedPairs(h.Writes)
	ids := slices.Clone(h.Chains)
	var chars []uuid.UUID
	for _, w := range h.Writes {
		chars = append(chars, w.Effect.CharacterID)
	}
	chars = uniqueIDs(chars)
	// A corrente cuja Guarda mudou também mudou para quem a vê (a marca "derruba").
	for _, ch := range s.Chains() {
		if ch.HappenedAt != nil && slices.Contains(chars, ch.ActorID) {
			ids = append(ids, ch.ActionID)
		}
	}
	ids = uniqueIDs(ids)
	if len(writes) > 0 {
		if closed != nil {
			out.closedChars = r.holdClosedChainWritesLocked(closed, writes)
		} else {
			before := r.statusBeforeLocked(s, nil)
			settled := r.settleStatusChangeLocked(s, before,
				appmatch.StatusEffectChange{Characters: chars, Writes: writes}, statusUndo{allowed: true})
			out.statuses = append(out.statuses, settled)
		}
	}
	out = out.merge(r.applyAgainstLocked(h, closed))
	// A chegada pode renovar as permissões, e o golpe pode expor o ator.
	// announceOpenedTurn entrega essa corrente com os mesmos leitores da ação.
	if r.pendingSight != uuid.Nil {
		ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return id == r.pendingSight })
	}
	for _, id := range ids {
		if ch := s.Chain(id); ch != nil && ch.HappenedAt != nil {
			r.grantChainViewersLocked(ch, now)
		}
	}
	out.deliveries = r.chainDeliveriesLocked(ids, prev)
	// Logo depois do action_chain_updated da abertura (ou da edição que o fez passar): a finta
	// percebida vai ao dono do alvo que passou, se viu a ação abrir.
	r.feintsPassedLocked(h.Feints, &out)
	return out
}

// feintsPassedLocked trata os testes contra a finta que passaram agora (T10). O teste é
// secreto, então só passar dá ao dono jogador do alvo a linha de leitor, com granted_at
// no instante do teste. A linha nunca é tirada, mesmo sem conexão ou sem visão do autor.
// Com o turno aberto, feint_perceived leva a finta e o teste em afterRoll só a quem viu
// a ação abrir, pela mesma projeção da reconexão (match_full_state, PerceivedFeints).
// O chamador segura r.mu (escrita).
func (r *Room) feintsPassedLocked(ids []uuid.UUID, out *chainNews) {
	if len(ids) == 0 || r.session == nil {
		return
	}
	now := r.now().Truncate(time.Microsecond)
	owners := r.session.GetCharToPlayer()
	for _, ch := range r.session.Chains() {
		for _, ck := range ch.FeintChecks {
			if !slices.Contains(ids, ck.ID) || !ck.Passed() {
				continue
			}
			owner := owners[ck.CharacterID.String()]
			if owner == uuid.Nil || owner == r.masterUUID {
				continue
			}
			if !slices.ContainsFunc(ck.Viewers, func(v skilltest.Viewer) bool { return v.PlayerID == owner }) {
				// O leitor conta desde o teste (como os da cobrança, charge.go): um GrantedAt de agora,
				// depois do ResolvedAt, o esconderia do histórico (SeesInHistory).
				granted := now
				if ck.ResolvedAt != nil {
					granted = *ck.ResolvedAt
				}
				ck.Viewers = append(ck.Viewers, skilltest.Viewer{PlayerID: owner, GrantedAt: granted})
			}
			a, open := r.chainActionLocked(ch.ActionID)
			c, connected := r.clients[owner]
			if a == nil || !open || a.Feint == nil || !connected {
				continue
			}
			out.feintReaders = append(out.feintReaders, c)
			if !r.viewerFor(owner, false).Perceives(a.GetActorID()) {
				continue
			}
			v, ok := skilltest.FeintView(ck)
			if !ok {
				continue
			}
			out.deliveries = append(out.deliveries, skillTestDelivery{c, NewServerMessage(MsgTypeFeintPerceived, FeintPerceivedPayload{
				TurnID: r.session.CurrentTurnID(), ActionID: ch.ActionID, TargetID: ck.CharacterID,
				Feint: FeintPerceivedFeint{SkillName: enum.Feint.String()},
				Test:  skilltestwire.PlayerCheckOf(ck, v, nil),
			})})
		}
	}
}

// eraseAppliedPairs tira, de uma leva de escritas, o efeito aplicado e removido na mesma leva
// (a Guarda que entrou e saiu entre duas leituras): nunca existiu para ninguém. É o mesmo
// "desfazer" que undoInTurnAppliesLocked faz contra o que o turno já guardou.
func eraseAppliedPairs(writes []statuseffect.Write) []statuseffect.Write {
	var gone []uuid.UUID
	for i, w := range writes {
		if !w.Delete {
			continue
		}
		if slices.ContainsFunc(writes[:i], func(p statuseffect.Write) bool {
			return !p.Delete && p.Effect.ID == w.Effect.ID
		}) {
			gone = append(gone, w.Effect.ID)
		}
	}
	if len(gone) == 0 {
		return writes
	}
	out := writes[:0:0]
	for _, w := range writes {
		if !slices.Contains(gone, w.Effect.ID) {
			out = append(out, w)
		}
	}
	return out
}

// holdClosedChainWritesLocked carimba as escritas de status de uma corrente que aconteceu no
// fechamento (a reação que ninguém abriu) no turno que fechou, com a action dele como causa, e as
// guarda nos turnWrites desse turno — o persistClosedTurn as leva na transação dele. Devolve os
// personagens tocados. O chamador segura r.mu (escrita).
func (r *Room) holdClosedChainWritesLocked(closed *turnentity.Turn, writes []statuseffect.Write) []uuid.UUID {
	turnID := closed.GetID()
	act := closed.GetAction()
	actionID := act.GetID()
	instant := statusInstant{
		at: r.now().Truncate(time.Microsecond), actionID: &actionID,
		sight: r.sessionSightLocked(), hidden: r.sessionHiddenFromLocked(),
		turnID: &turnID,
	}
	writes = append([]statuseffect.Write(nil), writes...)
	r.stampStatusEventsLocked(writes, instant)
	w := r.turnWritesLocked(turnID)
	w.statusEffects = append(w.statusEffects, writes...)
	var chars []uuid.UUID
	for _, op := range writes {
		chars = append(chars, op.Effect.CharacterID)
	}
	return uniqueIDs(chars)
}

// ─── leitores ──────────────────────────────────────────────────────────────

// testViewersLocked é a regra de quem lê um teste (D3), a mesma para o lote (fase 1) e a
// corrente (fase 2): secreto, ninguém; "Público" desligado, só o dono do personagem (um PC; o NPC
// não tem jogador); ligado, o dono e cada jogador da sessão (conectado ou não) que enxerga o
// personagem agora. O mestre nunca é linha. players vem em ordem estável. O chamador segura r.mu.
func (r *Room) testViewersLocked(
	charID uuid.UUID, display skilltest.DisplayMode, public bool, players []uuid.UUID, now time.Time,
) []skilltest.Viewer {
	if display == skilltest.DisplaySecret {
		return nil
	}
	owner := r.session.GetCharToPlayer()[charID.String()]
	var vs []skilltest.Viewer
	if owner != uuid.Nil && owner != r.masterUUID {
		vs = append(vs, skilltest.Viewer{PlayerID: owner, GrantedAt: now})
	}
	if public {
		for _, pid := range players {
			if pid == r.masterUUID || pid == owner {
				continue
			}
			if r.seesCharacterLocked(pid, charID) {
				vs = append(vs, skilltest.Viewer{PlayerID: pid, GrantedAt: now})
			}
		}
	}
	return vs
}

// sortedPlayersLocked são os jogadores da sessão em ordem estável. O chamador segura r.mu.
func (r *Room) sortedPlayersLocked() []uuid.UUID {
	players := r.session.PlayerIDs()
	sort.Slice(players, func(i, j int) bool { return players[i].String() < players[j].String() })
	return players
}

// grantChainViewersLocked fixa os leitores de cada teste da corrente pela regra da fase 1
// (testViewersLocked), uma vez por teste: quando a corrente acontece, ou quando o mestre
// acrescenta o teste depois — com granted_at no instante do teste (chainTestGrantAt). Um teste já fixado (ViewersFixed) não muda mais. Os testes contra a
// finta são da Tarefa 9. O chamador segura r.mu (escrita).
func (r *Room) grantChainViewersLocked(ch *skilltest.Chain, now time.Time) {
	if ch == nil || r.session == nil {
		return
	}
	players := r.sortedPlayersLocked()
	for _, t := range ch.Tests {
		if t.ViewersFixed {
			// Quem lê um teste é fixado quando ele passa a ser visto; mudar "Público" ou o modo
			// depois (edit_chain_test) não tira nem dá linhas.
			continue
		}
		t.ViewersFixed = true
		for _, v := range r.testViewersLocked(t.CharacterID, t.Display, t.Public, players, chainTestGrantAt(ch, t, now)) {
			if !slices.ContainsFunc(t.Viewers, func(o skilltest.Viewer) bool { return o.PlayerID == v.PlayerID }) {
				t.Viewers = append(t.Viewers, v)
			}
		}
		// Quem pode saber quem segura também fica fixado para a recarga e o histórico: a mesma
		// regra do status (dono, 2026-12-23). A névoa não esconde quem segura, só o Escondido. E só
		// para quem o mestre deixa ver o Preso (o efeito como estava na disputa: a saída já o
		// tirou): a disputa diz quem segura e que ele existe.
		if h := t.Hold; h != nil && !h.Unavailable && h.Restraint != nil {
			subject, pcPublic := r.statusSubjectLocked(h.Restraint.CharacterID)
			for _, v := range t.Viewers {
				listed := statuseffect.Listed(*h.Restraint, statuseffect.Viewer{UserID: v.PlayerID}, subject, pcPublic)
				if listed && !r.hiddenFromLocked(v.PlayerID, h.HolderID) {
					h.Viewers = append(h.Viewers, v.PlayerID)
				}
			}
		}
	}
}

// chainTestGrantAt é o granted_at dos leitores de um teste da corrente: o instante do próprio
// teste (ResolvedAt, carimbado pela sessão ao andar a corrente; sem ele, o da corrente), nunca
// depois de agora. A sala lê o relógio depois da sessão: dar "agora" deixaria toda linha depois
// do teste, e o histórico (SeesInHistory: granted_at <= resolvedAt) não a contaria.
func chainTestGrantAt(ch *skilltest.Chain, t *skilltest.Check, now time.Time) time.Time {
	at := t.ResolvedAt
	if at == nil {
		at = ch.HappenedAt
	}
	if at != nil && at.Before(now) {
		return *at
	}
	return now
}

// ─── projeção ──────────────────────────────────────────────────────────────

// chainActionLocked acha a ação ou reação viva da corrente: na fila ou no turno corrente. nil se
// ela já saiu. O chamador segura r.mu.
func (r *Room) chainActionLocked(id uuid.UUID) (a *action.Action, inOpenTurn bool) {
	s := r.session
	for _, q := range s.PendingActions() {
		if q.GetID() == id {
			return q, false
		}
	}
	rd := s.GetActiveRound()
	if rd == nil {
		return nil, false
	}
	t := rd.CurrentTurn()
	if t == nil {
		return nil, false
	}
	open := rd.HasOpenTurn()
	if act := t.ActionRef(); act.GetID() == id {
		return act, open
	}
	if re := t.ReactionRef(id); re != nil {
		return re, open
	}
	return nil, false
}

func (r *Room) chainTurnIDLocked(id uuid.UUID) *uuid.UUID {
	if _, open := r.chainActionLocked(id); open {
		tid := r.session.CurrentTurnID()
		return &tid
	}
	return nil
}

// masterChainLocked é o action_chain_updated do mestre. O chamador segura r.mu.
func (r *Room) masterChainLocked(ch *skilltest.Chain) ActionChainUpdatedPayload {
	var eff skilltestwire.ChainEffect
	if a, _ := r.chainActionLocked(ch.ActionID); a != nil {
		eff = skilltestwire.ChainEffect{
			Bonus: a.Chain.Bonus, Skipped: a.Chain.Skipped,
			MoveSkipped: a.Chain.MoveSkipped, InteractSkipped: a.Chain.InteractSkipped,
		}
	}
	return ActionChainUpdatedPayload{
		ActionID: ch.ActionID, TurnID: r.chainTurnIDLocked(ch.ActionID),
		Chain: skilltestwire.MasterChainOf(ch, eff),
	}
}

// playerChainLocked é o action_chain_updated de pid: só depois de a corrente acontecer, a quem
// percebe o ator ou lê algum teste dela, com os testes de que ele é leitor (cada um por
// skilltest.ViewFor). false = nada a mandar. O chamador segura r.mu.
func (r *Room) playerChainLocked(ch *skilltest.Chain, pid uuid.UUID) (ActionChainUpdatedPayload, bool) {
	return r.playerChainFormLocked(ch, pid, false, false)
}

// playerChainFormLocked é o playerChainLocked que também conhece quem lia a corrente antes de
// uma mudança do mestre (wasReader): se nada mais resta a esse jogador, ele recebe a mesma
// mensagem com tests: [] — a forma "sumiu" — e steps: [] se ele não percebe o ator ou se a
// corrente saiu da sessão (gone). Nunca leva um teste que ele não lê. O chamador segura r.mu.
func (r *Room) playerChainFormLocked(
	ch *skilltest.Chain, pid uuid.UUID, wasReader, gone bool,
) (ActionChainUpdatedPayload, bool) {
	// A corrente só de Visão é privada. Uma lista de passos sem testes
	// também anunciaria o blefe a quem ainda não o reconheceu.
	if ch.HappenedAt == nil || len(ch.FeintChecks) > 0 {
		return ActionChainUpdatedPayload{}, false
	}
	owners := r.session.GetCharToPlayer()
	v := r.viewerFor(pid, false)
	perceives := v.Perceives(ch.ActorID)
	if ch.Origin == skilltest.OriginReaction {
		// O turno já pode ter mudado. Uma reação ainda sem registro usa a
		// percepção de agora. Uma lista gravada vazia significa reação pública.
		perceives = !r.hiddenFromLocked(pid, ch.ActorID)
		for _, w := range r.pendingTurns {
			if record, fixed := w.reactionHiddenFrom[ch.ActionID]; fixed {
				h, hidden := record[ch.ActorID]
				perceives = !hidden || owners[ch.ActorID.String()] == pid || slices.Contains(h.PerceivedBy, pid)
				break
			}
		}
	}
	if !perceives {
		return ActionChainUpdatedPayload{}, false
	}
	proj, ok := skilltest.ProjectChainFor(ch, skilltest.ChainReader{
		Player:    pid,
		Perceives: perceives,
		Owns:      func(c uuid.UUID) bool { return owners[c.String()] == pid },
		WasReader: wasReader, Gone: gone,
	})
	if !ok {
		return ActionChainUpdatedPayload{}, false
	}
	out := skilltestwire.PlayerChainHeader(ch, proj.Steps)
	for _, ct := range proj.Tests {
		var kinds []string
		if ct.View.AutoFailed {
			kinds = r.visibleKindsLocked(ct.Check.CharacterID, pid, ct.View.AutoFailKinds)
		}
		out.Tests = append(out.Tests, skilltestwire.PlayerCheckOf(ct.Check, ct.View, kinds))
	}
	return ActionChainUpdatedPayload{ActionID: ch.ActionID, TurnID: r.chainTurnIDLocked(ch.ActionID), Chain: out}, true
}

// chainMessageLocked é o action_chain_updated com o número da leitura: quem monta segura r.mu,
// então um número maior é sempre uma leitura mais nova (chainLedger).
func (r *Room) chainMessageLocked(p ActionChainUpdatedPayload) Message {
	msg := NewServerMessage(MsgTypeActionChainUpdated, p)
	msg.chainID, msg.chainRevision = p.ActionID, r.chainRevision.Add(1)
	return msg
}

// chainDeliveriesLocked monta o action_chain_updated de cada conectado para cada corrente de ids
// (as que existem): o mestre primeiro, depois os jogadores. prev traz quem lia a corrente antes
// da mudança (pode ser nil). O chamador segura r.mu.
func (r *Room) chainDeliveriesLocked(ids []uuid.UUID, prev chainReaders) []skillTestDelivery {
	var out []skillTestDelivery
	if r.session == nil {
		return out
	}
	for _, id := range ids {
		if ch := r.session.Chain(id); ch != nil {
			out = append(out, r.chainDeliveryLocked(ch, prev[id], false)...)
		}
	}
	return out
}

// chainDeliveryLocked é o action_chain_updated de uma corrente a cada conectado: o mestre
// primeiro, depois os jogadores em ordem estável. readers são os que a liam antes; gone diz que a
// corrente saiu da sessão. O chamador segura r.mu.
func (r *Room) chainDeliveryLocked(ch *skilltest.Chain, readers []uuid.UUID, gone bool) []skillTestDelivery {
	var out []skillTestDelivery
	if c, ok := r.clients[r.masterUUID]; ok {
		out = append(out, skillTestDelivery{c, r.chainMessageLocked(r.masterChainLocked(ch))})
	}
	pids := make([]uuid.UUID, 0, len(r.clients))
	for pid := range r.clients {
		if pid != r.masterUUID {
			pids = append(pids, pid)
		}
	}
	sort.Slice(pids, func(i, j int) bool { return pids[i].String() < pids[j].String() })
	for _, pid := range pids {
		if p, ok := r.playerChainFormLocked(ch, pid, slices.Contains(readers, pid) || r.session.ReadWithdrawnCharge(ch.ActionID, pid), gone); ok {
			out = append(out, skillTestDelivery{r.clients[pid], r.chainMessageLocked(p)})
		}
	}
	return out
}

// masterChainDeliveryLocked é o action_chain_updated só do mestre (uma corrente que ainda não
// aconteceu: a chegada na fila, a reação presa). nil sem corrente ou sem o mestre conectado. O
// chamador segura r.mu.
func (r *Room) masterChainDeliveryLocked(id uuid.UUID) *skillTestDelivery {
	if r.session == nil {
		return nil
	}
	ch := r.session.LiveChain(id)
	c, ok := r.clients[r.masterUUID]
	if ch == nil || !ok {
		return nil
	}
	return &skillTestDelivery{c, r.chainMessageLocked(r.masterChainLocked(ch))}
}

// declaredChainLocked é a corrente da ação como o dono a declarou, fixada na chegada
// (Chain.Declared): o que o mestre mudou depois não aparece. nil sem corrente ou sem teste
// declarado. O chamador segura r.mu.
func (r *Room) declaredChainLocked(id uuid.UUID) *skilltestwire.Chain {
	if r.session == nil {
		return nil
	}
	ch := r.session.Chain(id)
	if ch == nil || ch.Declared == nil || len(ch.Declared.Tests) == 0 {
		return nil
	}
	c := skilltestwire.DeclaredChain(ch)
	return &c
}

// chainsForFullStateLocked põe no match_full_state as correntes como o destinatário as vê (a
// projeção do action_chain_updated): o mestre, todas; o jogador, as que aconteceram e lhe dizem
// respeito. Sempre lista. O chamador segura r.mu.
func (r *Room) chainsForFullStateLocked(p *MatchFullStatePayload, pid uuid.UUID, isMaster bool) {
	p.Chains = []ActionChainUpdatedPayload{}
	if r.session == nil {
		return
	}
	for _, ch := range r.session.Chains() {
		if ch.ActionID == r.pendingSight {
			continue
		}
		if isMaster {
			p.Chains = append(p.Chains, r.masterChainLocked(ch))
			continue
		}
		if c, ok := r.playerChainLocked(ch, pid); ok {
			p.Chains = append(p.Chains, c)
		}
	}
}

// closedTurnChainsLocked são as correntes da ação e das reações do turno que fecha, copiadas com
// os leitores (TurnCloseData.Chains). Só as do turno: as linhas de actions delas são gravadas na
// mesma transação (uma corrente cuja ação não tem linha quebraria a chave estrangeira). O
// chamador segura r.mu (escrita) e depois chama ForgetClosedChains.
func (r *Room) closedTurnChainsLocked(t *turnentity.Turn) []skilltest.Chain {
	s := r.session
	ids := []uuid.UUID{t.ActionRef().GetID()}
	for _, re := range t.GetReactions() {
		ids = append(ids, re.GetID())
	}
	var out []skilltest.Chain
	for _, id := range ids {
		if ch := s.Chain(id); ch != nil {
			out = append(out, ch.Clone())
		}
	}
	return out
}

// drainChainsAfterCommand é o recolhimento do fim de todo comando (handleClientMessage): o que
// sobrou pendente vai como o turno aberto. Sem nada pendente não anuncia nada. O chamador NÃO
// segura nenhuma trava.
func (r *Room) drainChainsAfterCommand() {
	r.mu.Lock()
	news := r.drainChainHappeningLocked()
	r.mu.Unlock()
	if !news.empty() {
		r.announceChainNews(news)
	}
}

// transitionChainsLocked aplica o que as correntes fizeram numa troca de turno: as do turno que
// fechou (closedH, as reações que ninguém abriu) no turno que fechou, as da abertura (openedH) no
// turno que abriu, e o que ficou pendente das releituras — no turno aberto, ou, sem abertura, no
// que fechou (nunca fora de turno: tudo isso aconteceu dentro dele). O chamador segura r.mu
// (escrita), na seção crítica do Execute.
func (r *Room) transitionChainsLocked(
	closed *turnentity.Turn, closedH matchsession.ChainHappening,
	opened *turnentity.Turn, openedH matchsession.ChainHappening,
) (closedNews, openedNews chainNews) {
	if r.session == nil {
		return
	}
	if closed != nil {
		// O turno fechou: o card "configurando a reação" some, sem mensagem (turn_closed).
		r.clearAllConfiguringLocked()
		// Uma reação que não abriu acontece agora. Fixar os leitores antes de
		// projetar a corrente, ainda com a identidade do turno que fechou.
		for _, a := range closed.GetReactions() {
			if closed.IsOpened(a.GetID()) {
				continue
			}
			if closed.Counterattack(a.GetID()) != nil {
				change := r.attackPerceptionLocked(a, closed.GetID())
				if change.report != nil || change.actor != uuid.Nil {
					closedNews.perceptions = append(closedNews.perceptions, change)
				}
			}
			r.recordReactionSightLocked(closed.GetID(), a)
		}
		closedNews = closedNews.merge(r.applyChainHappeningLocked(closedH, closed))
		closedNews.settled.chains = r.closedTurnChainsLocked(closed)
		if w := r.pendingTurns[closed.GetID()]; w != nil {
			closedNews.settled.hiddenAtOpen = w.actionHiddenFrom
			closedNews.settled.hiddenReactions = r.closedReactionsHiddenFromLocked(closed, w.reactionHiddenFrom)
			closedNews.settled.rootReactions = map[uuid.UUID]uuid.UUID{}
			for _, re := range closed.GetReactions() {
				if re.ReactToID == closed.ActionRef().GetID() {
					closedNews.settled.rootReactions[re.GetID()] = re.GetActorID()
				}
			}
		}
	}
	if opened != nil {
		a := opened.ActionRef()
		if _, hidden := r.hiddenEffectOfLocked(a.GetActorID()); hidden || a.Stealth {
			r.pendingSight = a.GetID()
		}
		if closed != nil {
			// Até a confirmação de A, tanto a corrente de B quanto o jogador que rola
			// um teste de lote em B podem mudar a Vida pela primeira vez.
			r.openingSheets = make(map[uuid.UUID]openingSheet)
		}
		openedNews = r.applyChainHappeningLocked(openedH, nil)
		openedNews = openedNews.merge(r.drainChainHappeningLocked())
		return
	}
	if closed != nil {
		for range maxChainDrains {
			h := r.session.TakeChainHappening()
			if h.Empty() {
				break
			}
			closedNews = closedNews.merge(r.applyChainHappeningLocked(h, closed))
		}
	}
	return
}

// ownDeclaredChainLocked é a declaração ao dono no match_full_state (ownQueue, ownReactions):
// só enquanto a corrente não aconteceu — depois disso ela vem em chains. O chamador segura r.mu.
func (r *Room) ownDeclaredChainLocked(id uuid.UUID) *skilltestwire.Chain {
	if r.session == nil {
		return nil
	}
	if ch := r.session.Chain(id); ch != nil && ch.HappenedAt != nil {
		return nil
	}
	return r.declaredChainLocked(id)
}

// moveSkippedAtOpen diz se a corrente, quando aconteceu, pulou o movimento da ação: o valor da
// abertura (skilltest.Chain.MoveSkippedAtHappen), nunca o de agora.
func moveSkippedAtOpen(ch *skilltest.Chain) bool {
	return ch != nil && ch.HappenedAt != nil && ch.MoveSkippedAtHappen
}

// seatedChainLocked é a corrente da reação sentada de actorID no turno atual (nil sem ela) e quem
// lia algum teste dela, colhidos antes de a reação declarada a substituir. O chamador segura r.mu.
func (r *Room) seatedChainLocked(actorID, parentID uuid.UUID) (*skilltest.Chain, []uuid.UUID) {
	if r.session == nil || r.session.GetActiveRound() == nil {
		return nil, nil
	}
	t := r.session.GetActiveRound().CurrentTurn()
	if t == nil {
		return nil, nil
	}
	seated := t.SeatedForParent(actorID, parentID)
	if seated == nil {
		return nil, nil
	}
	ch := r.session.Chain(seated.GetID())
	if ch == nil {
		return nil, nil
	}
	return ch, r.chainReadersLocked()[ch.ActionID]
}

// goneSeatedChainLocked é o action_chain_updated da corrente da reação sentada que saiu da sessão
// (a reação declarada a substituiu e levou os testes): o mestre a recebe vazia e quem a lia, a
// forma "sumida". Nada se a sentada não tinha corrente ou ela ainda está na sessão. O chamador
// segura r.mu.
func (r *Room) goneSeatedChainLocked(ch *skilltest.Chain, readers []uuid.UUID) []skillTestDelivery {
	if ch == nil || r.session.Chain(ch.ActionID) != nil {
		return nil
	}
	gone := ch.Clone()
	gone.Tests = nil
	gone.Steps = slices.DeleteFunc(gone.Steps, func(st skilltest.Step) bool { return st.Kind == skilltest.StepTest })
	return r.chainDeliveryLocked(&gone, readers, true)
}

// applyAgainstLocked aplica o que os testes contra um status fizeram (E12): as escritas (tratar,
// sair do Preso, o Morto do último desconto), a Vida que o último desconto tirou e as ações da
// fila que o Morto tirou — o mesmo caminho de toda morte. Cada evento fica com a âncora que traz
// (a ação ou reação dona do teste). Com closed (a corrente aconteceu no fechamento), tudo vai no
// turno que fechou, como o Morto do fechamento; sem ele, pela mudança de status do sistema
// (settleStatusChangeLocked, sem desfazer): turno aberto, guardado para o fechamento; fora de
// turno, gravado antes do aviso. O chamador segura r.mu (escrita) e r.session não é nil.
func (r *Room) applyAgainstLocked(h matchsession.ChainHappening, closed *turnentity.Turn) chainNews {
	var out chainNews
	if len(h.AgainstWrites) == 0 && len(h.AgainstHP) == 0 && len(h.DeathDrops) == 0 && len(h.DeathSwaps) == 0 {
		return out
	}
	s := r.session
	// M-3: as reações não abertas que o Morto trocou ficam registradas como as de toda mudança de
	// status (no Morto que as causou), para o mestre vê-las no efeito (swappedReactionIds).
	if turnID := r.openTurnIDLocked(); turnID != uuid.Nil {
		for _, sw := range h.DeathSwaps {
			r.turnWritesLocked(turnID).noteReactionSwap(sw.EffectID, sw.CharacterID, sw.Reactions)
		}
	}
	writes := append([]statuseffect.Write(nil), h.AgainstWrites...)
	chars := charactersOf(writes)
	for _, d := range h.AgainstHP {
		chars = append(chars, d.CharacterID)
	}
	chars = uniqueIDs(chars)
	owners := s.GetCharToPlayer()
	acts := matchsession.DroppedActions(h.DeathDrops)
	if len(acts) > 0 {
		r.clearClockMergeLocked()
	}
	if closed != nil {
		turnID := closed.GetID()
		r.stampStatusEventsLocked(writes, statusInstant{
			at: r.now().Truncate(time.Microsecond), sight: r.sessionSightLocked(),
			hidden: r.sessionHiddenFromLocked(), turnID: &turnID, keepActionID: true,
		})
		w := r.turnWritesLocked(turnID)
		w.statusEffects = append(w.statusEffects, writes...)
		r.markTurnSheetsUnwrittenLocked(h.AgainstHP)
		out.closedHP = h.AgainstHP
		out.closedChars = chars
		for i, a := range acts {
			owner := owners[a.GetActorID().String()]
			cause := r.statusCauseLocked(a.GetActorID(), owner, h.DeathDrops[i].Kinds)
			r.holdCancelledActionInLocked(a, r.masterUUID, cause, false, turnID, nil)
			out.closedCancelled = append(out.closedCancelled, cancelledNotice{id: a.GetID(), owner: owner, cause: *cause})
		}
		return out
	}
	before := r.statusBeforeLocked(s, nil)
	before.instant.keepActionID = true
	settled := r.settleStatusChangeLocked(s, before,
		appmatch.StatusEffectChange{Characters: chars, Writes: writes, HP: h.AgainstHP}, statusUndo{allowed: false})
	// Uma reação do turno aberto trocada pelo Morto muda o cálculo: o mestre recebe o novo.
	if len(h.DeathSwaps) > 0 && settled.res == nil && r.openTurnIDLocked() != uuid.Nil {
		settled.res = s.ResolveOpenTurn()
		settled.resAge = r.stampResolutionLocked()
	}
	// A fila que o Morto do último desconto tirou já saiu na sessão (chain_against.go): registrada
	// aqui como cancelada pelo mestre, anunciada pelo announceStatusChange.
	for i, a := range acts {
		owner := owners[a.GetActorID().String()]
		cause := r.statusCauseLocked(a.GetActorID(), owner, h.DeathDrops[i].Kinds)
		if w := r.holdCancelledActionInLocked(a, r.masterUUID, cause, false, r.openTurnIDLocked(), nil); w != nil {
			settled.cancelWrites = append(settled.cancelWrites, w)
		}
		settled.cancelled = append(settled.cancelled, cancelledNotice{id: a.GetID(), owner: owner, cause: *cause})
	}
	out.statuses = append(out.statuses, settled)
	return out
}
