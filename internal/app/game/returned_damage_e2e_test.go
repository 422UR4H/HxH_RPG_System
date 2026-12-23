package game_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/gorilla/websocket"
)

// A Defesa do NPC supera o dano de um soco. A edição cria o retorno sem mudar
// os dados da declaração, e o atacante fica vivo para testar Tenacidade.
func openReturnedPunch(t *testing.T, f *combatFixture, master, player *websocket.Conn, mc *collector) game.ResolutionUpdatedPayload {
	t.Helper()
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID, "targetId": []string{f.npcID.String()},
		"speed":  map[string]any{"rollCheck": map[string]any{"skillName": "Legerity"}},
		"attack": map[string]any{"hit": map[string]any{}, "damage": map[string]any{}},
	})
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("punch not queued")
	}
	sendWS(t, master, "open_next_action", struct{}{})
	if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("no preview")
	}
	first := lastResolutionUpdated(t, mc)
	if len(first.Targets) != 1 || first.Targets[0].Reaction == nil || first.Return != nil {
		t.Fatalf("expected default reaction without return: %+v", first)
	}
	sendWS(t, master, "edit_action", game.EditActionPayload{
		ActionID:   first.Targets[0].Reaction.ReactionID,
		Conditions: []game.ConditionEditPayload{{Field: "dodge", Modifier: -20}, {Field: "defense", Modifier: 24}},
	})
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, 2, 2*time.Second) {
		t.Fatalf("no new preview: %v", messageTypes(mc.snapshotMessages()))
	}
	p := lastResolutionUpdated(t, mc)
	hit := p.Targets[0]
	back := hit.Returned
	if back == nil || back.Defense == nil || back.DefenseTotal != nil || back.Defense.Passive ||
		back.Raw != hit.DefenseTotal-hit.RawDamage || back.Final != back.Raw-back.Defense.Total ||
		p.Return == nil || p.Return.ActorID != f.attackerID || p.Return.Final != back.Final || p.Return.Final <= 0 ||
		p.Return.Dies || p.Return.Stun == nil || p.Return.Stun.Outcome == nil || p.Return.Stun.FinalDamage != back.Final {
		t.Fatalf("wrong return preview: hit=%+v, returned=%+v, return=%+v", hit, back, p.Return)
	}
	return p
}

func TestPhase4TurnClose(t *testing.T) {
	for _, verb := range []string{"close_turn", "open_next_action", "pull_action"} {
		t.Run(verb, func(t *testing.T) {
			f := newStatusFixture(t)
			f.seedStatusBoard(t, statusNPCInSight)
			f.setRollSource(faceSource(4))
			master, player, blind, mc, pc, bc := f.connectTable(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
			open := openReturnedPunch(t, f, master, player, mc)
			if len(hpChangesFor(t, mc, f.attackerID)) != 0 || pc.count(game.MsgTypeResolutionUpdate) != 0 {
				t.Fatal("preview applied or disclosed")
			}
			var body any = struct{}{}
			switch verb {
			case "close_turn":
				body = game.CloseTurnPayload{Confirm: true}
			case "pull_action":
				n := mc.count(game.MsgTypeActionQueued)
				f.enqueueAttackAt(t, player, f.victimID, f.npcID)
				if !awaitCount(mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
					t.Fatal("second action not queued")
				}
				body = game.PullActionPayload{ActionID: lastActionQueuedID(t, mc)}
			}
			sendWS(t, master, verb, body)
			for who, c := range map[string]*collector{"master": mc, "owner": pc, "observer": bc} {
				if !c.await(game.MsgTypeTurnClosed, 2*time.Second) || !awaitSettled(c, 2*time.Second) {
					t.Fatalf("%s missing settlement: %v", who, messageTypes(c.snapshotMessages()))
				}
				settled := findSettledResolution(t, c)
				if settled.TurnID != open.TurnID || settled.Return == nil || settled.Return.Final != open.Return.Final || len(settled.Targets) != 1 || settled.Targets[0].Returned == nil {
					t.Fatalf("%s missing return: %+v", who, settled)
				}
				back := settled.Targets[0].Returned
				if who == "master" {
					if !reflect.DeepEqual(settled.Return, open.Return) || !reflect.DeepEqual(back, open.Targets[0].Returned) {
						t.Fatal("return changed at close")
					}
				} else if back.Defense != nil || back.DefenseTotal == nil || *back.DefenseTotal != open.Targets[0].Returned.Defense.Total || settled.Return.Dies ||
					(settled.Return.Stun != nil && (settled.Return.Stun.Outcome != nil || settled.Return.Stun.Total == nil)) {
					t.Fatalf("%s wrong projection: %+v, %+v", who, back, settled.Return)
				}
				hp := hpChangesFor(t, c, f.attackerID)
				// O terceiro enxerga o atacante e o Atordoado público, mas não a Vida.
				if c.count(game.MsgTypeAutomaticTests) != 1 || settled.Return.Stun == nil {
					t.Fatalf("%s missing return stun: %+v", who, settled.Return)
				}
				if who == "observer" {
					if len(hp) != 0 {
						t.Fatalf("observer saw attacker HP: %+v", hp)
					}
				} else if len(hp) != 1 || hp[0].HPChange != -open.Return.Final {
					t.Fatalf("%s wrong HP: %+v", who, hp)
				}
			}
			f.awaitPersisted(t)
			writes := f.roundRepo.closeData()[0]
			if len(writes.Automatic.Tests) != 1 || writes.Automatic.Tests[0].CharacterID != f.attackerID || len(writes.StatusBars) != 1 || writes.StatusBars[0].CharacterID != f.attackerID {
				t.Fatal("return was not written once for the attacker")
			}
		})
	}
}

func TestReturnedDamageReconnect(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	f.setRollSource(faceSource(4))
	master, player, blind, mc, _, _ := f.connectTable(t)
	defer blind.Close()  //nolint:errcheck
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	open := openReturnedPunch(t, f, master, player, mc)
	if reconnectMatchFullState(t, f, player, f.playerUUID).Resolution != nil {
		t.Fatal("owner saw preview")
	}
	res := reconnectMatchFullState(t, f, master, f.masterUUID).Resolution
	if res == nil || len(res.Targets) != 1 || !reflect.DeepEqual(open.Return, res.Return) || !reflect.DeepEqual(open.Targets[0].Returned, res.Targets[0].Returned) {
		t.Fatal("master did not recover the same return")
	}
}

func TestReturnedDamageHiddenAttacker(t *testing.T) {
	h := newHiddenTable(t)
	h.f.inRoomLock(t, func() { h.f.setRollSource(faceSource(4)) })
	h.hide(t, h.f.attackerID, nil)
	openReturnedPunch(t, h.f, h.master, h.player, h.mc)
	closeTurnAndWait(t, h.master, h.mc)
	if !awaitSettled(h.bc, 2*time.Second) {
		t.Fatal("missing observer settlement")
	}
	got := findSettledResolution(t, h.bc)
	if got.Return != nil || len(got.Targets) != 1 || got.Targets[0].Returned != nil {
		t.Fatalf("observer saw hidden attacker's return: %+v", got)
	}
}

func TestReturnedDamageKillsAttacker(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	f.setRollSource(faceSource(4))
	master, player, blind, mc, pc, _ := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	open := openReturnedPunch(t, f, master, player, mc)
	sendWS(t, master, "edit_action", game.EditActionPayload{
		ActionID:   open.Targets[0].Reaction.ReactionID,
		Conditions: []game.ConditionEditPayload{{Field: "defense", Modifier: 100}},
	})
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, 3, 2*time.Second) {
		t.Fatal("missing lethal preview")
	}
	if ret := lastResolutionUpdated(t, mc).Return; ret == nil || !ret.Dies || ret.Stun != nil {
		t.Fatalf("missing lethal return: %+v", ret)
	}
	closeTurnAndWait(t, master, mc)
	for who, c := range map[string]*collector{"master": mc, "owner": pc} {
		if !awaitSettled(c, 2*time.Second) {
			t.Fatalf("%s missing settlement", who)
		}
		got := findSettledResolution(t, c).Return
		if got == nil || got.Dies != (who == "master") || got.Stun != nil || c.count(game.MsgTypeAutomaticTests) != 0 {
			t.Fatalf("%s wrong lethal settlement: %+v", who, got)
		}
	}
}
