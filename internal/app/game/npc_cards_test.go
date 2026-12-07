package game

import (
	"encoding/json"
	"errors"
	"testing"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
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
		l.sendWith(data, func(b []byte) bool { out = append(out, b); return true })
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

	t.Run("a dropped card is not marked sent", func(t *testing.T) {
		var out [][]byte
		data := []byte(`{"type":"x","payload":{"characterId":"` + known.String() + `"}}`)
		first := true
		l.sendWith(data, func(b []byte) bool {
			if first { // o card cai (buffer cheio)
				first = false
				return false
			}
			out = append(out, b)
			return true
		})
		if len(out) != 1 {
			t.Fatalf("got %d queued messages, want only the data", len(out))
		}
	})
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
	t.Run("known id sends the card then the data (retry after the drop)", func(t *testing.T) {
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

func TestNPCCatalogSkipsNPCWithoutSheet(t *testing.T) {
	master, player := uuid.New(), uuid.New()
	withSheet, noSheet, pc := uuid.New(), uuid.New(), uuid.New()
	avatar := "https://example.test/a.png"
	owner := uuid.New()
	sheet, err := csSheet.NewCharacterSheetFactory().Build(
		&owner, nil, nil,
		csSheet.CharacterProfile{NickName: "Uvogin", FullName: "Uvogin", AvatarURL: &avatar},
		nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("build sheet: %v", err)
	}
	charToPlayer := map[string]uuid.UUID{
		withSheet.String(): master, noSheet.String(): master, pc.String(): player,
	}
	sheetOf := func(id uuid.UUID) (*csSheet.CharacterSheet, error) {
		if id == withSheet {
			return sheet, nil
		}
		return nil, errors.New("no sheet")
	}
	var missing []uuid.UUID
	got := npcCatalog(charToPlayer, master, sheetOf, func(id uuid.UUID) { missing = append(missing, id) })

	if len(got) != 1 {
		t.Fatalf("catalog = %+v, want only the NPC with a sheet", got)
	}
	card := got[withSheet]
	if card.NickName != "Uvogin" || card.MasterUUID != master || card.AvatarURL == nil || *card.AvatarURL != avatar {
		t.Fatalf("card = %+v", card)
	}
	if len(missing) != 1 || missing[0] != noSheet {
		t.Fatalf("missing = %v, want [%s]", missing, noSheet)
	}
}
