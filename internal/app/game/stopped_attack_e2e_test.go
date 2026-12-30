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
		name                    string
		seesActor, seesRepeller bool
	}{
		{"sees neither", false, false},
		{"sees only attacker", true, false},
		{"sees only repeller", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHiddenTable(t)
			f := h.f
			readers := map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.playerUUID}}
			var actorEffect, repellerEffect uuid.UUID
			if !tc.seesActor {
				actorEffect = h.hide(t, f.attackerID, readers)
			}
			if !tc.seesRepeller {
				repellerEffect = h.hide(t, f.victimID, readers)
			}
			f.inRoomLock(t, func() { f.setRollSource(faceSource(5)) })
			bow := "Bow"
			enqueueChainAttack(t, h.player, f.attackerID, f.victimID, map[string]any{
				"targetId": []uuid.UUID{f.victimID, f.bystanderID},
				"attack":   game.AttackPayload{Weapon: &bow, Hit: game.RollCheckPayload{SkillName: "Accuracy"}},
			})
			h.openNext(t)
			actionID := lastTurnOpened(t, h.mc).ActionID
			f.inRoomLock(t, func() { f.setRollSource(faceSource(8)) })
			sendWS(t, h.player, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: actionID, ReactionKind: "repel", Repel: &game.RepelPayload{}})
			if !h.pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatalf("repel: %v", errorCodes(t, h.pc))
			}
			h.openReaction(t, lastReactionAttached(t, h.pc).ReactionID)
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
			if master.Resolution == nil || len(master.Resolution.Targets) != 2 || !master.Resolution.Targets[1].AttackStopped {
				t.Fatalf("master reconnect: resolution %+v", master.Resolution)
			}
			closeTurnAndWait(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, bc)
			for _, c := range []*collector{h.mc, h.pc} {
				settled := findSettledResolution(t, c)
				if !slices.Equal(settledTargets(t, "master or owner", c), []uuid.UUID{f.victimID, f.bystanderID}) || !settled.Targets[1].AttackStopped {
					t.Fatalf("complete resolution %+v", settled)
				}
			}
			var want []uuid.UUID
			if tc.seesRepeller {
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
				t.Fatalf("next target expected %v, got %s", want, raw)
			}

			f.awaitPersisted(t)

			all := []uuid.UUID{f.victimID, f.bystanderID}
			checkStoppedAttackHistory(t, f, f.masterUUID, nil, all)
			checkStoppedAttackHistory(t, f, f.playerUUID, nil, all)
			if tc.seesActor {
				checkStoppedAttackHistory(t, f, f.bystanderUUID, nil, want)
			} else {
				checkStoppedAttackHistory(t, f, f.bystanderUUID, nil, nil)
			}
			if !tc.seesActor && !tc.seesRepeller {
				at := lastClose(t, f).Turn.GetOpenedAt().Add(time.Hour)
				checkStoppedAttackHistory(t, f, f.bystanderUUID, historyReveals{repellerEffect: at}, nil)
				checkStoppedAttackHistory(t, f, f.bystanderUUID, historyReveals{actorEffect: at}, []uuid.UUID{f.bystanderID})
				checkStoppedAttackHistory(t, f, f.bystanderUUID, historyReveals{actorEffect: at, repellerEffect: at}, all)
			}
		})
	}
}

func checkStoppedAttackHistory(t *testing.T, f *combatFixture, reader uuid.UUID, reveals historyReveals, expected []uuid.UUID) {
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
	if !slices.Equal(targets, expected) || !slices.Equal(targetIDsIn(t, turns[0]["action"]), expected) || !res.Targets[len(targets)-1].AttackStopped || res.HiddenTargetsHit != 0 {
		t.Fatalf("history expected %v, got %v, action %s", expected, res, turns[0]["action"])
	}
}
