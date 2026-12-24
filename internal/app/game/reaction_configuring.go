package game

import (
	"encoding/json"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// O card "fulano está configurando a reação" (spec §5.7, §17.8; decisão T14). É presença de UI,
// não estado de jogo: mora na sala, não é gravado, e não segura o close_turn. O dono de um alvo
// personagem da ação aberta (o mestre, pelo NPC) liga e desliga; o mestre vê o card.

// configuringCard é um card ligado: de que turno, e a conexão (jogador) que o ligou.
type configuringCard struct {
	turnID uuid.UUID
	owner  uuid.UUID
}

// O mesmo atacante pode estar configurando respostas a dois golpes.
type reactionPair struct{ actor, parent uuid.UUID }

// handleConfiguringReaction trata o configuring_reaction. true de quem não é alvo da ação aberta
// (ou sem turno aberto) é recusado com a frase de sempre; repetir true não reenvia nada; false
// de quem não tem card não manda nada.
func (r *Room) handleConfiguringReaction(client *Client, raw json.RawMessage) {
	var p ConfiguringReactionPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.ActorID == uuid.Nil {
		client.SendMessage(NewErrorMessage("invalid_payload", "Não entendi o pedido do card de reação."))
		return
	}
	var master *Client
	var out *Message
	r.mu.Lock()
	pair := reactionPair{p.ActorID, r.resolveReactionParentLocked(client.userUUID, p.ActorID, p.ReactToID)}
	if r.session != nil && r.session.GetActiveRound() != nil && r.session.GetActiveRound().HasOpenTurn() && pair.parent == uuid.Nil {
		pair.parent = r.session.GetActiveRound().CurrentTurn().ActionRef().GetID()
	}
	switch {
	case r.session == nil:
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	case !p.Configuring:
		if card, on := r.configuring[pair]; on && card.owner == client.userUUID {
			delete(r.configuring, pair)
			master, out = r.configuringNewsLocked(card.turnID, pair, false)
		}
	default:
		turnID := r.session.CurrentTurnID()
		if r.session.GetCharToPlayer()[p.ActorID.String()] != client.userUUID || len(r.session.ReactionChoices(pair.actor, pair.parent, false)) == 0 {
			r.mu.Unlock()
			client.SendMessage(NewErrorMessage("game_error", gameErrorText(matchsession.ErrReactorNotTargeted)))
			return
		}
		if card, on := r.configuring[pair]; on && card.turnID == turnID {
			break
		}
		if r.configuring == nil {
			r.configuring = map[reactionPair]configuringCard{}
		}
		r.configuring[pair] = configuringCard{turnID: turnID, owner: client.userUUID}
		master, out = r.configuringNewsLocked(turnID, pair, true)
	}
	r.mu.Unlock()
	if master != nil && out != nil {
		master.SendMessage(*out)
	}
}

// configuringNewsLocked monta o reaction_configuring ao mestre conectado; nil sem ele. O
// chamador segura r.mu.
func (r *Room) configuringNewsLocked(turnID uuid.UUID, pair reactionPair, on bool) (*Client, *Message) {
	c, ok := r.clients[r.masterUUID]
	if !ok {
		return nil, nil
	}
	msg := NewServerMessage(MsgTypeReactionConfiguring,
		ReactionConfiguringPayload{TurnID: turnID, ActorID: pair.actor, ReactToID: pair.parent, Configuring: on})
	return c, &msg
}

// dropConfiguringOf apaga os cards ligados por userID, que saiu, e avisa o mestre de cada um
// (configuring: false). O chamador NÃO segura r.mu.
func (r *Room) dropConfiguringOf(userID uuid.UUID) {
	type news struct {
		c   *Client
		msg Message
	}
	var out []news
	r.mu.Lock()
	for actor, card := range r.configuring {
		if card.owner != userID {
			continue
		}
		delete(r.configuring, actor)
		if c, msg := r.configuringNewsLocked(card.turnID, actor, false); c != nil && c.userUUID != userID {
			out = append(out, news{c, *msg})
		}
	}
	r.mu.Unlock()
	for _, n := range out {
		n.c.SendMessage(n.msg)
	}
}

// clearConfiguringLocked apaga o card do ator SEM mensagem: a reação chegou (o reaction_attached
// já diz ao mestre). O chamador segura r.mu (escrita).
func (r *Room) clearConfiguringLocked(actorID, parentID uuid.UUID) {
	delete(r.configuring, reactionPair{actorID, parentID})
}

// clearAllConfiguringLocked apaga todos os cards sem mensagem: o turno fechou (o turn_closed já
// diz ao mestre). O chamador segura r.mu (escrita).
func (r *Room) clearAllConfiguringLocked() { clear(r.configuring) }

// configuringForFullStateLocked são os cards ligados do turno aberto, para o match_full_state do
// mestre. Sempre lista. O chamador segura r.mu.
func (r *Room) configuringForFullStateLocked() *[]ConfiguringCardPayload {
	out := []ConfiguringCardPayload{}
	if r.session != nil {
		cur := r.session.CurrentTurnID()
		for actor, card := range r.configuring {
			if card.turnID == cur {
				out = append(out, ConfiguringCardPayload{TurnID: card.turnID, ActorID: actor.actor, ReactToID: actor.parent})
			}
		}
	}
	return &out
}

// perceivedFeintsLocked são as ações do turno aberto cuja finta pid percebeu: as que ele lê
// por um teste contra a finta (Viewer.PerceivedFeints). Só a linha de leitor conta, não o
// desfecho de agora: ela só nasce quando o teste passa e nunca sai, e uma edição do mestre que
// faz o teste falhar depois não tira a finta de quem a viu (T10: quem viu, viu). O chamador
// segura r.mu.
func (r *Room) perceivedFeintsLocked(pid uuid.UUID) map[uuid.UUID]bool {
	s := r.session
	if s == nil {
		return nil
	}
	rd := s.GetActiveRound()
	if rd == nil || !rd.HasOpenTurn() || rd.CurrentTurn() == nil {
		return nil
	}
	id := rd.CurrentTurn().ActionRef().GetID()
	ch := s.Chain(id)
	if ch == nil {
		return nil
	}
	for _, ck := range ch.FeintChecks {
		for _, v := range ck.Viewers {
			if v.PlayerID == pid {
				return map[uuid.UUID]bool{id: true}
			}
		}
	}
	return nil
}
