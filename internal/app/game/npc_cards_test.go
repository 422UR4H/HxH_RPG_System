package game

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestNPCCardLedgerSendWith(t *testing.T) {
	known, hidden, unknown := uuid.New(), uuid.New(), uuid.New()
	master := uuid.New()
	catalog := map[uuid.UUID]NPCCardPayload{
		known:  {CharacterID: known, NickName: "Known", MasterUUID: master},
		hidden: {CharacterID: hidden, NickName: "Hidden", MasterUUID: master},
	}
	l := newNPCCardLedger()
	l.reset(catalog, map[uuid.UUID]bool{hidden: true})

	send := func(id uuid.UUID) [][]byte {
		var out [][]byte
		data := []byte(`{"type":"x","payload":{"characterId":"` + id.String() + `"}}`)
		l.sendWith(data, func(b []byte) { out = append(out, b) })
		return out
	}
	cardsIn := func(b []byte) []NPCCardPayload {
		var m Message
		if err := json.Unmarshal(b, &m); err != nil || m.Type != MsgTypeNPCCards {
			t.Fatalf("not an npc_cards: %s (%v)", b, err)
		}
		var p NPCCardsPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal npc_cards: %v", err)
		}
		return p.Cards
	}

	t.Run("unknown id sends only the data", func(t *testing.T) {
		if got := send(unknown); len(got) != 1 {
			t.Fatalf("got %d messages, want 1", len(got))
		}
	})
	t.Run("hidden id sends only the data", func(t *testing.T) {
		if got := send(hidden); len(got) != 1 {
			t.Fatalf("got %d messages, want 1", len(got))
		}
	})
	t.Run("known id sends the card then the data", func(t *testing.T) {
		got := send(known)
		if len(got) != 2 {
			t.Fatalf("got %d messages, want 2", len(got))
		}
		cards := cardsIn(got[0])
		if len(cards) != 1 || cards[0].CharacterID != known || cards[0].NickName != "Known" || cards[0].MasterUUID != master {
			t.Fatalf("cards = %+v", cards)
		}
	})
	t.Run("second call sends only the data", func(t *testing.T) {
		if got := send(known); len(got) != 1 {
			t.Fatalf("got %d messages, want 1", len(got))
		}
	})
	t.Run("reset keeps what was sent", func(t *testing.T) {
		l.reset(catalog, nil)
		if got := send(known); len(got) != 1 {
			t.Fatalf("known after reset: got %d messages, want 1", len(got))
		}
		got := send(hidden)
		if len(got) != 2 || cardsIn(got[0])[0].CharacterID != hidden {
			t.Fatalf("hidden revealed after reset: got %d messages, want card + data", len(got))
		}
	})
}
