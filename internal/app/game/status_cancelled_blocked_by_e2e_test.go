package game_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/google/uuid"
)

// rawCancelled devolve o payload bruto de cada action_cancelled recebido, para provar que a
// chave blockedBy some do fio (omitempty) em vez de chegar vazia.
func rawCancelled(t *testing.T, c *collector) []map[string]json.RawMessage {
	t.Helper()
	var out []map[string]json.RawMessage
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeActionCancelled {
			continue
		}
		var p map[string]json.RawMessage
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal action_cancelled: %v", err)
		}
		out = append(out, p)
	}
	return out
}

// blockedByOf lê o blockedBy do action_cancelled de id; present = a chave veio no fio.
func blockedByOf(t *testing.T, c *collector, id uuid.UUID) (kinds []string, present bool) {
	t.Helper()
	for _, p := range rawCancelled(t, c) {
		var got uuid.UUID
		if err := json.Unmarshal(p["actionId"], &got); err != nil || got != id {
			continue
		}
		raw, ok := p["blockedBy"]
		if !ok {
			return nil, false
		}
		if err := json.Unmarshal(raw, &kinds); err != nil {
			t.Fatalf("unmarshal blockedBy: %v", err)
		}
		return kinds, true
	}
	t.Fatalf("no action_cancelled for %v", id)
	return nil, false
}

// byStatusOf lê o byStatus do action_cancelled de id; ausente no fio = false.
func byStatusOf(t *testing.T, c *collector, id uuid.UUID) bool {
	t.Helper()
	for _, p := range rawCancelled(t, c) {
		var got uuid.UUID
		if err := json.Unmarshal(p["actionId"], &got); err != nil || got != id {
			continue
		}
		raw, ok := p["byStatus"]
		if !ok {
			return false
		}
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("unmarshal byStatus: %v", err)
		}
		return v
	}
	t.Fatalf("no action_cancelled for %v", id)
	return false
}

// cancelledRecordOf é o registro gravado da action id (fora de turno, gravado na hora).
func cancelledRecordOf(t *testing.T, f *combatFixture, id uuid.UUID) cancelledaction.Record {
	t.Helper()
	for _, r := range f.cancelled.await(t, 1, 2*time.Second) {
		if r.UUID == id {
			return r
		}
	}
	t.Fatalf("no cancelled_actions record for %v", id)
	return cancelledaction.Record{}
}

func TestActionCancelled_BlockedBy(t *testing.T) {
	run := func(t *testing.T, params map[string]any) (f *combatFixture, mc, pc *collector, id uuid.UUID) {
		f = newStatusFixture(t)
		master, player := f.connect(t)
		t.Cleanup(func() { master.Close(); player.Close() }) //nolint:errcheck
		mc, pc = collectFrom(master), collectFrom(player)
		f.enqueueAttack(t, player)
		if !pc.await(game.MsgTypeActionEnqueued, 2*time.Second) {
			t.Fatalf("never enqueued; errors: %v", errorCodes(t, pc))
		}
		id = actionIDsInOrder(t, pc)[0]
		if !awaitCount(mc, game.MsgTypeBarsUpdated, 1, 2*time.Second) {
			t.Fatal("no bars after the enqueue")
		}
		p := map[string]any{"characterIds": []string{f.attackerID.String()}, "kind": "stunned",
			"params": map[string]any{"points": 3}}
		for k, v := range params {
			p[k] = v
		}
		n := mc.count(game.MsgTypeStatusEffectsUpdated)
		sendApplyStatus(t, master, p)
		if !awaitCount(mc, game.MsgTypeStatusEffectsUpdated, n+1, 2*time.Second) {
			t.Fatalf("apply never reached the master; errors: %v", errorCodes(t, mc))
		}
		awaitCancelled(t, "master", mc, id)
		awaitCancelled(t, "owner", pc, id)
		return f, mc, pc, id
	}

	t.Run("public status: master and owner both get the kind", func(t *testing.T) {
		f, mc, pc, id := run(t, nil)
		for who, c := range map[string]*collector{"master": mc, "owner": pc} {
			if got, ok := blockedByOf(t, c, id); !ok || !reflect.DeepEqual(got, []string{"stunned"}) {
				t.Errorf("%s blockedBy = %v (present %v), want [stunned]", who, got, ok)
			}
			if !byStatusOf(t, c, id) {
				t.Errorf("%s byStatus = false, want true", who)
			}
		}
		want := &cancelledaction.BlockedBy{All: []string{"stunned"}, Owner: []string{"stunned"}}
		if got := cancelledRecordOf(t, f, id).Blocked; !reflect.DeepEqual(got, want) {
			t.Errorf("record Blocked = %+v, want %+v", got, want)
		}
	})

	t.Run("status the owner cannot see: only the master gets the kind", func(t *testing.T) {
		f, mc, pc, id := run(t, map[string]any{"visibility": map[string]any{"mode": "players", "playerIds": []string{}}})
		if got, ok := blockedByOf(t, mc, id); !ok || !reflect.DeepEqual(got, []string{"stunned"}) {
			t.Errorf("master blockedBy = %v (present %v), want [stunned]", got, ok)
		}
		if got, ok := blockedByOf(t, pc, id); ok {
			t.Errorf("owner got blockedBy %v for a status he cannot see", got)
		}
		// O dono sabe que foi um status, não qual.
		for who, c := range map[string]*collector{"master": mc, "owner": pc} {
			if !byStatusOf(t, c, id) {
				t.Errorf("%s byStatus = false, want true", who)
			}
		}
		got := cancelledRecordOf(t, f, id).Blocked
		if got == nil || !reflect.DeepEqual(got.All, []string{"stunned"}) || len(got.Owner) != 0 {
			t.Errorf("record Blocked = %+v, want All [stunned] and no Owner kinds", got)
		}
	})
}

func TestActionCancelled_CancelActionHasNoBlockedBy(t *testing.T) {
	f := newStatusFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)
	f.enqueueAttack(t, player)
	if !pc.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatalf("never enqueued; errors: %v", errorCodes(t, pc))
	}
	id := actionIDsInOrder(t, pc)[0]
	sendWS(t, player, string(game.MsgTypeCancelAction), game.CancelActionPayload{ActionID: id})
	awaitCancelled(t, "master", mc, id)
	awaitCancelled(t, "owner", pc, id)
	for who, c := range map[string]*collector{"master": mc, "owner": pc} {
		if _, ok := blockedByOf(t, c, id); ok {
			t.Errorf("%s: cancel_action carried blockedBy", who)
		}
		if byStatusOf(t, c, id) {
			t.Errorf("%s: cancel_action carried byStatus", who)
		}
	}
	if got := cancelledRecordOf(t, f, id).Blocked; got != nil {
		t.Errorf("cancel_action record Blocked = %+v, want nil", got)
	}
}
