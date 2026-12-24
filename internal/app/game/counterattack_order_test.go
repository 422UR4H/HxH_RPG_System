package game

import (
	"bytes"
	"encoding/json"
	"log"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// O log de fila cheia é síncrono, ainda dentro de Client.enqueue. Uma conexão
// sem leitor dá um ponto determinístico para tentar intercalar a edição que
// muda as opções ou retira o card, sem pausas nem ganchos em produção.
type enqueueProbe struct {
	room        *Room
	clientID    uuid.UUID
	attempts    int
	interleaved bool
}

func (p *enqueueProbe) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte(p.clientID.String()+" send buffer full")) {
		p.attempts++
		if p.room.mu.TryLock() {
			p.interleaved = true
			p.room.mu.Unlock()
		}
	}
	return len(line), nil
}

func TestCounterattackEnqueueOrder(t *testing.T) {
	for _, event := range []MessageType{MsgTypeTurnOpened, MsgTypeMatchFullState, MsgTypeReactionOptionsUpdated, MsgTypeReactionConfiguring} {
		t.Run(string(event), func(t *testing.T) {
			session, a, b := racingSessionWithTwoActors(t)
			opened := session.GetActiveRound().CurrentTurn()
			root := opened.ActionRef()
			actor := a
			if actor == root.GetActorID() {
				actor = b
			}
			root.TargetID = []uuid.UUID{actor}
			seat := action.NewAction(actor, nil, root.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
			seat.ReactionKind = action.ReactDefault
			opened.Seat(seat)

			r := NewRoom(uuid.New(), uuid.New(), RoomDeps{})
			r.session = session
			owner := NewClient(session.GetCharToPlayer()[actor.String()], nil, "")
			recipient := owner
			if event == MsgTypeReactionConfiguring {
				recipient = NewClient(r.masterUUID, nil, "")
			}
			if event != MsgTypeMatchFullState {
				recipient.send = make(chan []byte)
				r.clients[recipient.userUUID] = recipient
			}
			probe := &enqueueProbe{room: r, clientID: recipient.userUUID}
			defer log.SetOutput(log.Writer())
			log.SetOutput(probe)

			switch event {
			case MsgTypeTurnOpened:
				r.announceOpenedTurn(session, opened, nil, 0, chainNews{})
			case MsgTypeMatchFullState:
				// O primeiro lugar recebe room_state. O segundo envio é o retrato.
				owner.send = make(chan []byte, 1)
				go r.Run()
				err := r.Register(owner)
				r.Stop()
				<-r.done
				if err != nil {
					t.Fatal(err)
				}
			case MsgTypeReactionOptionsUpdated:
				r.optionViews = map[uuid.UUID]ReactionOptionsUpdatedPayload{owner.userUUID: {TurnID: opened.GetID()}}
				r.syncReactionOptions()
			case MsgTypeReactionConfiguring:
				raw, err := json.Marshal(ConfiguringReactionPayload{ActorID: actor, Configuring: true})
				if err != nil {
					t.Fatal(err)
				}
				r.handleConfiguringReaction(owner, raw)
			}
			if event != MsgTypeReactionConfiguring && len(r.optionViews[owner.userUUID].ReactionOptions) == 0 {
				t.Fatal("o retrato do dono deveria oferecer uma reação")
			}
			if probe.attempts != 1 {
				t.Fatalf("tentativas de envio = %d, esperado 1", probe.attempts)
			}
			if probe.interleaved {
				t.Error("outra edição pôde tomar a trava da sala durante o envio")
			}
		})
	}
}
