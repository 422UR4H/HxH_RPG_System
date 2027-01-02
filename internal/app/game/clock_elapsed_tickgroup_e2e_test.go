package game_test

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

// O Sangrando de A muda de reserva e depois recebe tratamento. Só B rola.
// Cada leitor precisa receber as duas listas que puder ver antes da recuperação.
func TestE2E_ElapsedTreatmentWithAnotherRecovery(t *testing.T) {
	for _, tc := range []struct{ verb, audience string }{
		{"open_next_action", "public"},
		{"pull_action", "public"},
		{"add_chain_test", "public"},
		{"open_next_action", "owner"},
	} {
		t.Run(tc.verb+"/"+tc.audience, func(t *testing.T) {
			f := newElapsedTable(t)
			a, b := f.attackerID, f.bystanderID
			sendApplyStatus(t, f.masterConn, map[string]any{
				"characterIds": []uuid.UUID{a}, "kind": "bleeding",
				"params": map[string]any{"intensity": 41}, "visibility": map[string]any{"mode": "public"},
			})
			awaitStatusCount(t, "master", f.master, 1)
			effect := lastEffectID(t, f.master, a, "bleeding")
			test := map[string]any{"skill": "Legerity", "against": effect}
			if tc.verb == "add_chain_test" {
				test = map[string]any{"skill": "Force"}
			}
			sendWS(t, f.playerConn, "enqueue_action", map[string]any{"actorId": a, "tests": []map[string]any{test}})
			if !f.master.await(game.MsgTypeActionQueued, 2*time.Second) {
				t.Fatalf("action not enqueued: %v", errorCodes(t, f.owner))
			}
			id := lastActionQueuedID(t, f.master)
			var payload any = struct{}{}
			switch tc.verb {
			case "pull_action":
				payload = game.PullActionPayload{ActionID: id}
			case "add_chain_test":
				openNext(t, f.masterConn, f.master)
				awaitClockChanged(t, f.owner, 1)
				payload = map[string]any{"actionId": id, "subject": map[string]any{"skill": "Legerity"}, "against": effect, "position": 0, "public": true}
			}
			sendApplyStatus(t, f.masterConn, map[string]any{
				"characterIds": []uuid.UUID{b}, "kind": "stunned",
				"params": map[string]any{"points": 1}, "visibility": map[string]any{"mode": tc.audience},
			})
			awaitStatusCount(t, "master", f.master, 2)
			f.betweenTicks(t)
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			start := map[*collector]int{}
			for _, c := range []*collector{f.master, f.owner, f.bystander} {
				start[c] = len(c.snapshotMessages())
			}
			saving, resume := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			f.repo.setOnSave(sync.OnceFunc(func() { close(saving); <-resume }))
			sendWS(t, f.masterConn, tc.verb, payload)
			waitRollSignal(t, saving, "elapsed charge write")
			chatBarrier(t, f.other, f.master, f.owner, f.bystander)
			for c, index := range start {
				for _, m := range c.snapshotMessages()[index:] {
					switch m.Type {
					case game.MsgTypeCharacterHpChanged, game.MsgTypeStatusEffectsUpdated, game.MsgTypeActionChainUpdated, game.MsgTypeAutomaticTests:
						t.Errorf("%s announced before the charge was saved", m.Type)
					}
				}
			}
			release()
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			f.checkElapsed(t, 1, 4)
			f.now.advance(500 * time.Millisecond)
			f.room.ChargeRealTimeForTest()
			chatBarrier(t, f.masterConn, f.master, f.owner, f.bystander)
			f.checkElapsed(t, 1, 4)
			w := f.repo.chargeWrites()
			if len(w) != 1 || len(w[0].Automatic.Charges) != 1 || len(w[0].Automatic.Tests) != 1 || w[0].Automatic.Tests[0].CharacterID != b {
				t.Fatal("expected one charge with B's recovery")
			}
			for name, c := range map[string]*collector{"master": f.master, "A": f.owner, "B": f.bystander} {
				want := []string{"hp", "status B", "chain", "status A", "recovery"}
				switch {
				case c == f.bystander:
					want = want[1:]
				case c == f.owner && tc.audience == "owner":
					want = []string{"hp", "chain", "status A"}
				}
				got := f.treatmentOrder(t, c.snapshotMessages()[start[c]:], effect, w[0].Automatic.Tests[0].ID)
				if !slices.Equal(got, want) {
					t.Errorf("%s: got %v, want %v", name, got, want)
				}
			}
		})
	}
}

func (f *elapsedTable) treatmentOrder(t *testing.T, messages []game.Message, effect, recovery uuid.UUID) []string {
	t.Helper()
	var order []string
	for _, m := range messages {
		switch m.Type {
		case game.MsgTypeCharacterHpChanged:
			order = append(order, "hp")
		case game.MsgTypeActionChainUpdated:
			order = append(order, "chain")
		case game.MsgTypeAutomaticTests:
			var roll struct {
				Tests []struct{ ID, CharacterID uuid.UUID }
			}
			if err := json.Unmarshal(m.Payload, &roll); err != nil || len(roll.Tests) != 1 ||
				roll.Tests[0].CharacterID != f.bystanderID || roll.Tests[0].ID != recovery {
				t.Errorf("expected only B's saved recovery, got %s", m.Payload)
			}
			order = append(order, "recovery")
		case game.MsgTypeStatusEffectsUpdated:
			u := decodeStatusUpdate(t, m)
			if u.CharacterID == f.bystanderID && len(u.StatusEffects) == 0 {
				order = append(order, "status B")
				continue
			}
			if u.CharacterID != f.attackerID || len(u.StatusEffects) != 1 || u.StatusEffects[0].ID != effect {
				t.Fatalf("unexpected status update %s", m.Payload)
			}
			p := u.StatusEffects[0].Params
			if p.Reserve == nil || *p.Reserve != 1 || p.Intensity == nil || *p.Intensity <= 0 || *p.Intensity >= 41 {
				t.Errorf("expected partial treatment with reserve 1, got %s", m.Payload)
			}
			order = append(order, "status A")
		case game.MsgTypeError:
			t.Errorf("unexpected error: %s", m.Payload)
		}
	}
	return order
}
