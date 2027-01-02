package game

import (
	"log"
	"slices"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	domainservice "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// seesCharacterLocked é a resposta ÚNICA a "este jogador vê este personagem agora" (decisão do
// dono 4): o dono sempre vê o seu; um personagem Escondido não é visto por quem está fora da
// lista dele (decisão do dono 6), com ou sem tabuleiro; partida sem tabuleiro não tem névoa,
// todos veem; com tabuleiro, só se o personagem tem peça, a peça não está escondida para pid
// (pieceHiddenForLocked) e o centro dela cai dentro da visão do jogador. Personagem sem peça
// num tabuleiro não é visto pelos outros. O mestre não passa por aqui (vê tudo).
//
// O chamador segura r.mu (leitura basta).
func (r *Room) seesCharacterLocked(pid uuid.UUID, charID uuid.UUID) bool {
	if r.session != nil && r.session.GetCharToPlayer()[charID.String()] == pid {
		return true
	}
	if r.hiddenFromLocked(pid, charID) {
		return false
	}
	if !r.hasBoardLocked() {
		// Sem mapa todos se veem. Se a carga falhou, ainda não sabemos
		// quem está na névoa nem quais peças o mestre ocultou.
		return !r.boardLoadFailed
	}
	if r.session == nil {
		return false
	}
	pieceID := r.pieceOfLocked(charID.String())
	if pieceID == "" {
		return false
	}
	piece := r.pieces[pieceID]
	if r.pieceHiddenForLocked(pid, piece) {
		return false
	}
	a, b := slotToAB(piece.Slot)
	x, y := mapservice.SlotCenterToLocal(a, b, r.session.GetGrid())
	return domainservice.IsVisible(domainservice.Point2D{X: x, Y: y}, r.session.GetVisibility(pid))
}

// hiddenFromLocked diz se charID está Escondido para pid: tem um efeito hidden e pid não está
// na lista de quem o vê (statuseffect.Listed, com o mesmo Subject da projeção —
// statusSubjectLocked). O mestre e o dono nunca: o mestre vê tudo, o dono sabe onde está.
//
// O chamador segura r.mu (leitura basta).
func (r *Room) hiddenFromLocked(pid uuid.UUID, charID uuid.UUID) bool {
	if r.session == nil || pid == r.masterUUID {
		return false
	}
	if r.session.GetCharToPlayer()[charID.String()] == pid {
		return false
	}
	var subject statuseffect.Subject
	var pcPublic, resolved bool
	viewer := statuseffect.Viewer{UserID: pid}
	for _, e := range r.session.StatusEffectsOf(charID) {
		if e.Kind != statuseffect.KindHidden {
			continue
		}
		if !resolved {
			subject, pcPublic = r.statusSubjectLocked(charID)
			resolved = true
		}
		if !statuseffect.Listed(r.session.PerceivedEffect(e), viewer, subject, pcPublic) {
			return true
		}
	}
	return false
}

// hiddenEffectOfLocked é o efeito Escondido de charID, se ele tem um (um por personagem: é a
// identidade do tipo). O chamador segura r.mu (leitura basta).
func (r *Room) hiddenEffectOfLocked(charID uuid.UUID) (uuid.UUID, bool) {
	if r.session == nil {
		return uuid.Nil, false
	}
	for _, e := range r.session.StatusEffectsOf(charID) {
		if e.Kind == statuseffect.KindHidden {
			return e.ID, true
		}
	}
	return uuid.Nil, false
}

// hiddenFromMapLocked são os jogadores da sessão (conectados ou não; nunca o mestre nem o
// dono) para quem charID está Escondido agora, com o id do efeito Escondido. nil quando
// ninguém. Só o HiddenFrom de um evento de status o usa: lá ele só ABRE o evento a quem estava
// de fora (a lista de permissão do evento é Views), então nomear só a sessão não vaza nada. O
// registro das actions é outro (hiddenRecordLocked). O chamador segura r.mu (leitura basta).
func (r *Room) hiddenFromMapLocked(charID uuid.UUID) map[uuid.UUID]uuid.UUID {
	hid, ok := r.hiddenEffectOfLocked(charID)
	if !ok {
		return nil
	}
	var out map[uuid.UUID]uuid.UUID
	for _, pid := range r.session.PlayerIDs() {
		if !r.hiddenFromLocked(pid, charID) {
			continue
		}
		if out == nil {
			out = make(map[uuid.UUID]uuid.UUID)
		}
		out[pid] = hid
	}
	return out
}

// hiddenRecordLocked é o registro do Escondido de charID agora (statuseffect.HiddenRecord): o
// efeito e quem o percebe — a lista resolvida dele, com o mesmo Subject da projeção
// (statusSubjectLocked). Lista de permissão: quem não é nomeado (inclusive quem não é jogador
// da sessão agora) não o percebia. false quando ele não está Escondido ou a lista é "todos". O
// chamador segura r.mu (leitura basta).
func (r *Room) hiddenRecordLocked(charID uuid.UUID) (statuseffect.HiddenRecord, bool) {
	if r.session == nil {
		return statuseffect.HiddenRecord{}, false
	}
	for _, e := range r.session.StatusEffectsOf(charID) {
		if e.Kind != statuseffect.KindHidden {
			continue
		}
		subject, pcPublic := r.statusSubjectLocked(charID)
		listing := statuseffect.ResolveListing(r.session.PerceivedEffect(e), subject, pcPublic)
		if listing.Everyone {
			return statuseffect.HiddenRecord{}, false
		}
		return statuseffect.HiddenRecord{Effect: e.ID, PerceivedBy: append([]uuid.UUID{}, listing.Players...)}, true
	}
	return statuseffect.HiddenRecord{}, false
}

// hiddenFromOfLocked é, para cada personagem dado que está Escondido agora, o registro dele
// (hiddenRecordLocked). nil quando nenhum. O registro de uma action ou reação no instante da
// abertura (action_concealments). O chamador segura r.mu.
func (r *Room) hiddenFromOfLocked(chars ...uuid.UUID) appmatch.HiddenFrom {
	var out appmatch.HiddenFrom
	for _, c := range chars {
		h, ok := r.hiddenRecordLocked(c)
		if !ok {
			continue
		}
		if out == nil {
			out = appmatch.HiddenFrom{}
		}
		out[c] = h
	}
	return out
}

// hiddenCharsForLocked são os personagens Escondidos para pid agora — o Viewer.Hidden da sala.
// nil para o mestre e quando ninguém. O chamador segura r.mu (leitura basta).
func (r *Room) hiddenCharsForLocked(pid uuid.UUID) map[uuid.UUID]bool {
	if r.session == nil || pid == r.masterUUID {
		return nil
	}
	var out map[uuid.UUID]bool
	for _, c := range r.session.CharactersWithStatusEffects() {
		if !r.hiddenFromLocked(pid, c) {
			continue
		}
		if out == nil {
			out = map[uuid.UUID]bool{}
		}
		out[c] = true
	}
	return out
}

// sessionSightLocked é o retrato de quem enxerga cada personagem da sessão: personagem →
// jogador da sessão (conectado ou não; o mestre fora) → seesCharacterLocked. O "antes" do
// histórico de uma mudança de status. O chamador segura r.mu (leitura basta).
func (r *Room) sessionSightLocked() map[uuid.UUID]map[uuid.UUID]bool {
	if r.session == nil {
		return nil
	}
	players := r.session.PlayerIDs()
	out := make(map[uuid.UUID]map[uuid.UUID]bool)
	for key := range r.session.GetCharToPlayer() {
		charID, err := uuid.Parse(key)
		if err != nil {
			continue
		}
		seen := make(map[uuid.UUID]bool, len(players))
		for _, pid := range players {
			if pid != r.masterUUID && r.seesCharacterLocked(pid, charID) {
				seen[pid] = true
			}
		}
		out[charID] = seen
	}
	return out
}

// sessionHiddenFromLocked é hiddenFromMapLocked de todo personagem com efeitos: o "antes" do
// HiddenFrom de um evento. O chamador segura r.mu (leitura basta).
func (r *Room) sessionHiddenFromLocked() map[uuid.UUID]map[uuid.UUID]uuid.UUID {
	if r.session == nil {
		return nil
	}
	var out map[uuid.UUID]map[uuid.UUID]uuid.UUID
	for _, charID := range r.session.CharactersWithStatusEffects() {
		if m := r.hiddenFromMapLocked(charID); m != nil {
			if out == nil {
				out = make(map[uuid.UUID]map[uuid.UUID]uuid.UUID)
			}
			out[charID] = m
		}
	}
	return out
}

// pieceHiddenForLocked protege o mapa e os avisos de movimento e retirada.
// Na partida, só conhecemos os status das fichas do elenco. Fora dele,
// a peça fica só para o mestre. O lobby mantém a visibilidade do tabuleiro.
//
// O chamador segura r.mu (leitura basta).
func (r *Room) pieceHiddenForLocked(pid uuid.UUID, p PieceMovedPayload) bool {
	if p.Visible != nil && !*p.Visible {
		return true
	}
	charID, err := uuid.Parse(p.CharacterID)
	if err != nil {
		return false
	}
	if r.session != nil && pid != r.masterUUID {
		if _, ok := r.session.GetCharToPlayer()[charID.String()]; !ok {
			return true
		}
	}
	return r.hiddenFromLocked(pid, charID)
}

// seesPieceLocked é "pid tem esta peça na tela agora", a mesma conta do map_full_state
// (FilterMapState): não escondida para ele e, então, dele ou dentro da visão. Usada para saber
// quem ganha ou perde a peça quando um Escondido muda.
//
// O chamador segura r.mu (leitura basta) e r.session não é nil.
func (r *Room) seesPieceLocked(pid uuid.UUID, p PieceMovedPayload) bool {
	if r.pieceHiddenForLocked(pid, p) {
		return false
	}
	if owner, ok := r.session.GetCharToPlayer()[p.CharacterID]; ok && owner == pid {
		return true
	}
	x, y := slotPayloadToLocal(p.Slot, r.session.GetGrid())
	return domainservice.IsVisible(domainservice.Point2D{X: x, Y: y}, r.session.GetVisibility(pid))
}

// O registro e a recuperação da névoa devem ver o lote inteiro. Os avisos
// de parede saem na ordem das interações, cada um para os leitores da vez.
// Os polígonos e o mapa só saem no fim, já com as descobertas do caminho.
type wallSightBatch struct {
	room   *Room
	before map[uuid.UUID]wallSight
}

type wallSight struct {
	polys []domainservice.VisibilityPolygon
	known int
}

// Parear com finish antes de gravar. Os avisos deste lote usam
// dispatchPerPlayer diretamente, pois a publicação já está reservada.
func (r *Room) beginWallSight() wallSightBatch {
	r.mapPublishMu.Lock()
	return wallSightBatch{room: r}
}

// Uma parede muda a visão até de quem saiu da sala. A próxima interação
// e o próximo teste público já usam essa visão. Só o envio depende de conexão.
func (b *wallSightBatch) update() {
	r := b.room
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session == nil {
		return
	}
	first := b.before == nil
	if first {
		b.before = make(map[uuid.UUID]wallSight)
	}
	for _, pid := range r.session.PlayerIDs() {
		if first && r.clients[pid] != nil {
			// RecomputeVisibility substitui os polígonos, sem alterar os anteriores.
			b.before[pid] = wallSight{
				polys: r.session.GetVisibility(pid),
				known: r.session.RememberedFeatures(pid),
			}
		}
		if _, err := r.session.RecomputeVisibility(pid); err != nil {
			log.Printf("Falha ao recalcular a visão de %s após mudar uma parede: %v", pid, err)
		}
	}
}

func (b *wallSightBatch) needsMap(pid uuid.UUID) bool {
	before, ok := b.before[pid]
	if !ok {
		return false
	}
	r := b.room
	r.mu.RLock()
	defer r.mu.RUnlock()
	// A visão pode voltar ao ponto de partida e a descoberta permanecer.
	return r.session.RememberedFeatures(pid) != before.known ||
		r.wallSightChangedLocked(pid, before.polys, r.session.GetVisibility(pid))
}

func (b *wallSightBatch) finish() {
	r := b.room
	if b.before == nil {
		r.mapPublishMu.Unlock()
		return
	}
	r.dispatchPerPlayer(func(pid uuid.UUID, master bool) *Message {
		if master {
			return nil
		}
		payload := VisibilityUpdatedPayload{VisiblePolygons: polysToPayload(r.visibilityFor(pid))}
		msg := NewServerMessage(MsgTypeVisibilityUpdated, payload)
		return &msg
	})
	r.dispatchPerPlayer(func(pid uuid.UUID, master bool) *Message {
		if master || !b.needsMap(pid) {
			return nil
		}
		return r.buildMapFullState(pid, false)
	})
	r.mapPublishMu.Unlock()

	// O que mudou a visão dos jogadores muda a da peça observada também.
	r.pushMasterPieceView()
	r.syncSight()
}

// Os vértices podem mudar até quando a porta está atrás de outra parede.
// Reponha o mapa se mudou o que o jogador enxerga. O chamador segura r.mu.
func (r *Room) wallSightChangedLocked(pid uuid.UUID, before, after []domainservice.VisibilityPolygon) bool {
	for _, p := range r.pieces {
		pos := pieceVisibilityOf(p, r.session.GetGrid()).Pos
		if domainservice.IsVisible(pos, before) != domainservice.IsVisible(pos, after) && !r.pieceHiddenForLocked(pid, p) {
			return true
		}
	}
	for _, w := range r.walls {
		if domainservice.IsWallInSight(w, before) != domainservice.IsWallInSight(w, after) {
			return true
		}
	}
	return false
}

// syncSight reacerta, depois de tudo o que pode mudar a visão de alguém (uma peça andou ou
// saiu, uma parede mudou, um NPC entrou, um Escondido mudou), as barras e os status de cada
// um: broadcastBars (cada jogador só recebe se a vista dele mudou) e syncStatusSight. A pilha compartilhada volta quando a peça reaparece.
//
// O chamador NÃO segura nenhuma trava.
func (r *Room) syncSight() {
	r.mu.RLock()
	session := r.session
	r.mu.RUnlock()
	if session == nil {
		return
	}
	r.broadcastBars(session)
	r.syncStatusSight()
	r.syncVitalSight()
}

// syncStatusSight é a metade de status do syncSight: todo personagem com efeitos, cada um
// comparado com o cache de quem o vê (quem não o vê agora não recebe nada — decisão do dono 4).
//
// O chamador NÃO segura nenhuma trava.
func (r *Room) syncStatusSight() {
	r.mu.RLock()
	var chars []uuid.UUID
	if r.session != nil {
		chars = r.session.CharactersWithStatusEffects()
	}
	r.mu.RUnlock()
	if len(chars) > 0 {
		r.syncStatusViews(chars)
	}
}

// pieceSightLocked tira o retrato de quem tem cada peça de personagem na tela: por jogador
// conectado (o mestre fora), o conjunto de peças que ele vê. É o "antes" e o "depois" de uma
// mudança de Escondido.
//
// O chamador segura r.mu (leitura basta).
func (r *Room) pieceSightLocked() map[uuid.UUID]map[string]bool {
	if r.session == nil || !r.hasBoardLocked() {
		return nil
	}
	out := make(map[uuid.UUID]map[string]bool, len(r.clients))
	for pid := range r.clients {
		if pid == r.masterUUID {
			continue
		}
		seen := make(map[string]bool)
		for id, p := range r.pieces {
			if p.CharacterID != "" && r.seesPieceLocked(pid, p) {
				seen[id] = true
			}
		}
		out[pid] = seen
	}
	return out
}

// relayHiddenChange manda a quem perdeu uma peça (o Escondido entrou ou a lista o tirou)
// piece_removed, e a quem a ganhou (o Escondido saiu ou a lista o pôs) piece_moved com a peça
// como está agora — mensagem do servidor. before/after são de pieceSightLocked.
//
// O chamador NÃO segura nenhuma trava.
func (r *Room) relayHiddenChange(before, after map[uuid.UUID]map[string]bool) {
	if before == nil || after == nil {
		return
	}
	// Entre a mudança e o aviso, uma fuga pode ter trocado o campo de
	// visão. Não desfaça o mapa novo com uma posição ou remoção antiga.
	// SendMessage só enfileira, sob a mesma leitura que confere a peça.
	r.mapPublishMu.RLock()
	defer r.mapPublishMu.RUnlock()
	r.mu.RLock()
	defer r.mu.RUnlock()
	for pid, now := range after {
		c := r.clients[pid]
		if c == nil {
			continue
		}
		was := before[pid]
		for id := range was {
			if !now[id] {
				if p, ok := r.pieces[id]; !ok || !r.seesPieceLocked(pid, p) {
					c.SendMessage(NewServerMessage(MsgTypePieceRemoved, PieceRemovedPayload{PieceID: id}))
				}
			}
		}
		for id := range now {
			if !was[id] {
				if p, ok := r.pieces[id]; ok && r.seesPieceLocked(pid, p) {
					c.SendMessage(NewServerMessage(MsgTypePieceMoved, p))
				}
			}
		}
	}
}

// A ação e cada resposta têm instantes distintos. Um novo acesso ao mapa
// não muda quem recebeu a identidade quando cada uma foi aberta.
func applySightRecord(v *domainservice.Viewer, pid uuid.UUID, root appmatch.HiddenFrom, reactions map[uuid.UUID]appmatch.HiddenFrom) {
	if v.Hidden == nil {
		v.Hidden = map[uuid.UUID]bool{}
	}
	for c, h := range root {
		if !v.Owns[c] && !slices.Contains(h.PerceivedBy, pid) {
			v.Hidden[c] = true
		}
	}
	v.HiddenReactions = map[uuid.UUID]bool{}
	for id, record := range reactions {
		for c, h := range record {
			if !v.Owns[c] && !slices.Contains(h.PerceivedBy, pid) {
				v.HiddenReactions[id] = true
			}
		}
	}
}
