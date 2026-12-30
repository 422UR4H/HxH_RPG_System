package game_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

type historyReveals map[uuid.UUID]time.Time

func (r historyReveals) RevealedAt(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	out := map[uuid.UUID]time.Time{}
	for _, id := range ids {
		if at, ok := r[id]; ok {
			out[id] = at
		}
	}
	return out, nil
}

// O segundo alvo é do terceiro jogador. O primeiro e o atacante são do mesmo
// jogador, que percebe ambos mesmo quando o mestre os esconde do terceiro.
func TestStoppedAttackAudienceOverWebSocket(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		seesActor, seesTarget bool
		seesRepeller          bool
		attackerReactsHidden  bool
	}{
		{name: "sees neither"},
		{name: "sees only attacker", seesActor: true},
		{name: "sees only repeller", seesTarget: true, seesRepeller: true},
		{name: "repeller appears after targeting", seesRepeller: true},
		{name: "repeller disappears after targeting", seesTarget: true},
		{name: "attacker also targeted reacts hidden", seesActor: true, attackerReactsHidden: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHiddenTable(t)
			f := h.f
			readers := map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.playerUUID}}
			var actorEffect, repellerEffect uuid.UUID
			if !tc.seesActor {
				actorEffect = h.hide(t, f.attackerID, readers)
			}
			if !tc.seesTarget {
				repellerEffect = h.hide(t, f.victimID, readers)
			}
			all := []uuid.UUID{f.victimID, f.bystanderID}
			if tc.attackerReactsHidden {
				all = append(all, f.attackerID)
			}
			f.inRoomLock(t, func() { f.setRollSource(faceSource(5)) })
			bow := "Bow"
			enqueueChainAttack(t, h.player, f.attackerID, f.victimID, map[string]any{
				"targetId": all,
				"attack":   game.AttackPayload{Weapon: &bow, Hit: game.RollCheckPayload{SkillName: "Accuracy"}},
			})
			h.openNext(t)
			actionID := lastTurnOpened(t, h.mc).ActionID
			if lastTurnOpened(t, h.bc).ActorHidden == tc.seesActor {
				t.Fatal("unexpected attacker visibility at opening")
			}
			if tc.attackerReactsHidden {
				actorEffect = h.hide(t, f.attackerID, readers)
			}
			if tc.seesTarget && !tc.seesRepeller {
				repellerEffect = h.hide(t, f.victimID, readers)
			}
			if !tc.seesTarget && tc.seesRepeller {
				n := h.mc.count(game.MsgTypeStatusEffectsUpdated)
				sendWS(t, h.master, "edit_status_effect", map[string]any{"statusEffectId": repellerEffect, "visibility": map[string]any{"mode": "public"}})
				awaitStatusCount(t, "master", h.mc, n+1)
			}
			f.inRoomLock(t, func() { f.setRollSource(faceSource(8)) })
			sendWS(t, h.player, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: actionID, ReactionKind: "repel", Repel: &game.RepelPayload{}})
			if !h.pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatalf("repel: %v", errorCodes(t, h.pc))
			}
			repelID := lastReactionAttached(t, h.pc).ReactionID
			h.openReaction(t, repelID)
			if opened := lastOf[game.ReactionOpenedPayload](t, h.bc, game.MsgTypeReactionOpened); opened.ActorHidden == tc.seesRepeller || tc.seesRepeller && opened.ReactionID != repelID {
				t.Fatalf("unexpected repel visibility at opening: %+v", opened)
			}
			// A reconexão do alvo só tem a declaração da ação quando ele viu
			// o atacante. O cálculo em aberto é reservado ao mestre.
			_ = h.blind.Close()
			other := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer other.Close() //nolint:errcheck
			bc := collectFrom(other)
			full, _ := fullStateFrom(t, "next target", bc)
			if full.Resolution != nil || full.OpenTurn == nil || full.OpenTurn.ActorHidden == tc.seesActor || len(full.ReactionOptions) != 1 {
				t.Fatalf("reconnect: openTurn %+v, options %+v, resolution %+v", full.OpenTurn, full.ReactionOptions, full.Resolution)
			}
			if got := full.OpenTurn.Reactions; tc.seesRepeller && (len(got) != 1 || got[0].UUID != repelID) || !tc.seesRepeller && len(got) != 0 {
				t.Fatalf("unexpected repel visibility on reconnect: %+v", got)
			}
			sendWS(t, other, "attach_reaction", game.ActionPayload{ActorID: f.bystanderID, ReactToID: full.ReactionOptions[0].ReactToID, ReactionKind: "nothing"})
			if !bc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatalf("nothing: %v", errorCodes(t, bc))
			}
			answer := lastReactionAttached(t, bc).ReactionID
			sendWS(t, h.master, "open_reaction", game.OpenReactionPayload{ReactionID: answer})
			if !bc.await(game.MsgTypeReactionOpened, 2*time.Second) || lastOf[game.ReactionOpenedPayload](t, bc, game.MsgTypeReactionOpened).ReactionID != answer {
				t.Fatal("next target lost the announcement of its opened reaction")
			}
			_ = h.master.Close()
			h.master = connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
			defer h.master.Close() //nolint:errcheck
			h.mc = collectFrom(h.master)
			master, _ := fullStateFrom(t, "master", h.mc)
			if master.Resolution == nil || len(master.Resolution.Targets) != len(all) || !master.Resolution.Targets[1].AttackStopped {
				t.Fatalf("master reconnect: resolution %+v", master.Resolution)
			}
			closeTurnAndWait(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, bc)
			for _, c := range []*collector{h.mc, h.pc} {
				settled := findSettledResolution(t, c)
				if !slices.Equal(settledTargets(t, "master or owner", c), all) || !settled.Targets[1].AttackStopped {
					t.Fatalf("complete resolution %+v", settled)
				}
			}
			var want []uuid.UUID
			if tc.seesTarget && tc.seesRepeller {
				want = append(want, f.victimID)
			}
			if tc.seesActor || tc.seesRepeller {
				want = append(want, f.bystanderID)
			}
			raw := lastSettledRaw(t, "next target", bc)
			var p game.ResolutionUpdatedPayload
			if err := json.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(settledTargets(t, "next target", bc), want) || p.HiddenTargetsHit != 0 || len(want) > 0 && !p.Targets[len(want)-1].AttackStopped {
				t.Errorf("next target expected %v, got %s", want, raw)
			}

			f.awaitPersisted(t)

			checkStoppedAttackHistory(t, f, f.masterUUID, nil, all, all)
			checkStoppedAttackHistory(t, f, f.playerUUID, nil, all, all)
			if tc.seesActor {
				// É possível ver o atacante na mira e não ver a resposta dele.
				checkStoppedAttackHistory(t, f, f.bystanderUUID, nil, all[1:], want)
			} else {
				checkStoppedAttackHistory(t, f, f.bystanderUUID, nil, nil, nil)
			}
			at := lastClose(t, f).Turn.GetOpenedAt().Add(time.Hour)
			if tc.attackerReactsHidden {
				checkStoppedAttackHistory(t, f, f.bystanderUUID, historyReveals{actorEffect: at}, all[1:], all[1:])
			}
			if !tc.seesActor && !tc.seesTarget {
				checkStoppedAttackHistory(t, f, f.bystanderUUID, historyReveals{repellerEffect: at}, nil, nil)
				checkStoppedAttackHistory(t, f, f.bystanderUUID, historyReveals{actorEffect: at}, all[1:], all[1:])
				checkStoppedAttackHistory(t, f, f.bystanderUUID, historyReveals{actorEffect: at, repellerEffect: at}, all, all)
			}
		})
	}
}

func checkStoppedAttackHistory(t *testing.T, f *combatFixture, reader uuid.UUID, reveals historyReveals, aimed, expected []uuid.UUID) {
	t.Helper()
	turns := f.historyTurnsJSON(t, reader, reveals)
	if len(expected) == 0 {
		if len(turns) != 0 {
			t.Fatalf("hidden attacker: history includes %v", turns)
		}
		return
	}
	if len(turns) != 1 {
		t.Fatalf("history turns %d, want one", len(turns))
	}
	var res game.ResolutionUpdatedPayload
	if err := json.Unmarshal(turns[0]["resolution"], &res); err != nil {
		t.Fatal(err)
	}
	var targets []uuid.UUID
	for _, target := range res.Targets {
		targets = append(targets, target.TargetID)
	}
	if !slices.Equal(targets, expected) || !slices.Equal(targetIDsIn(t, turns[0]["action"]), aimed) || !res.Targets[len(targets)-1].AttackStopped || res.HiddenTargetsHit != 0 {
		t.Fatalf("history expected %v, got %v, action %s", expected, res, turns[0]["action"])
	}
}
