package game_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// Forçar 16 contra a CD 20 da corrente. A Acrobacia passa a margem adiante.
func TestPrivateRestraintDifficultyOverTheWire(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.setRollSource(faceSource(8))
	master, player, other, mc, pc, oc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer other.Close()  //nolint:errcheck
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []uuid.UUID{f.attackerID}, "kind": "restrained",
		"params":     map[string]any{"difficulty": map[string]int{"value": 20}, "difficultyDisplayMode": "explicit"},
		"visibility": map[string]any{"mode": "owner"},
	})
	awaitStatusCount(t, "master", mc, 1)
	effect := lastEffectID(t, mc, f.attackerID, "restrained")
	tests := chainTests("Force", "Acrobatics")
	tests[0]["against"] = effect
	preview := openChainSetup(t, f, player, mc, map[string]any{"tests": tests})
	force, next := preview.Chain.Tests[0], preview.Chain.Tests[1]
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": force.ID, "modifier": 16 - force.Outcome.Total})
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": next.ID, "difficulty": map[string]int{"value": 1}})
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, oc)
	check := func(who string, chain json.RawMessage, visible bool) {
		t.Helper()
		var p struct {
			Tests []map[string]json.RawMessage `json:"tests"`
		}
		if err := json.Unmarshal(chain, &p); err != nil || len(p.Tests) != 2 {
			t.Fatalf("%s: invalid chain %s: %v", who, chain, err)
		}
		a, b := p.Tests[0], p.Tests[1]
		if string(a["total"]) != "16" || string(a["passed"]) != "false" || string(a["against"]) != `"`+effect.String()+`"` || string(a["dice"]) != `[8,8]` || string(b["dice"]) != `[8,8]` || string(b["passed"]) != "true" {
			t.Errorf("%s: public data lost: %s", who, chain)
		}
		if visible {
			if string(a["difficulty"]) != "20" || string(a["margin"]) != "-4" || string(a["breaks"]) != "false" || string(b["bonus"]) != "-4" || b["total"] == nil {
				t.Errorf("%s: lost opposition: %s", who, chain)
			}
			return
		}
		if a["difficulty"] != nil || a["margin"] != nil || a["breaks"] != nil || a["hold"] != nil {
			t.Errorf("%s: private opposition: %s", who, chain)
		}
		if b["bonus"] != nil || b["margin"] != nil || b["total"] != nil || b["breaks"] != nil {
			t.Errorf("%s: leaked shortfall in next check: %s", who, chain)
		}
		for _, k := range []string{`"difficulty":20`, `:-4`, `"effect":`, `"viewers":`} {
			if strings.Contains(string(chain), k) {
				t.Errorf("%s: leaked %s: %s", who, k, chain)
			}
		}
	}
	gm := string(rawLast(t, "master", mc, game.MsgTypeActionChainUpdated)["chain"])
	if !strings.Contains(gm, `"difficulty":{"value":20}`) || !strings.Contains(gm, `"margin":-4`) {
		t.Errorf("master lost the opposition: %s", gm)
	}
	check("owner", rawLast(t, "owner", pc, game.MsgTypeActionChainUpdated)["chain"], true)
	check("other", rawLast(t, "other", oc, game.MsgTypeActionChainUpdated)["chain"], false)
	// Depois da disputa, trocar a lista e remover o efeito não muda a corrente.
	sendWS(t, master, "edit_status_effect", map[string]any{"statusEffectId": effect, "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.bystanderUUID}}})
	awaitStatusCount(t, "other", oc, 1)
	sendWS(t, master, "remove_status_effect", map[string]any{"statusEffectId": effect})
	awaitStatusCount(t, "other", oc, 2)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": next.ID, "modifier": 1})
	awaitChainCount(t, "owner", pc, 2)
	awaitChainCount(t, "other", oc, 2)
	check("after removal: owner", rawLast(t, "owner", pc, game.MsgTypeActionChainUpdated)["chain"], true)
	check("after removal: other", rawLast(t, "other", oc, game.MsgTypeActionChainUpdated)["chain"], false)
	_ = other.Close()
	reconnect := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer reconnect.Close() //nolint:errcheck
	oc = collectFrom(reconnect)
	if !oc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("missing full state")
	}
	full := findMessage(t, oc.snapshotMessages(), game.MsgTypeMatchFullState).Payload
	var state struct {
		Chains []struct{ Chain json.RawMessage }
	}
	if err := json.Unmarshal(full, &state); err != nil || len(state.Chains) != 1 {
		t.Fatalf("missing chain: %v, %s", err, full)
	}
	check("on reconnect", state.Chains[0].Chain, false)
	if strings.Contains(string(full), `"difficulty":20`) || strings.Contains(string(full), `:-4`) {
		t.Errorf("private opposition on reconnect: %s", full)
	}
	closeTurnAndWait(t, master, mc)
	for who, c := range map[string]*collector{"master": mc, "owner": pc, "other": oc} {
		if !awaitSettled(c, 2*time.Second) {
			t.Fatalf("%s: no settled resolution", who)
		}
		if who == "other" {
			raw := rawLast(t, who, c, game.MsgTypeResolutionUpdate)
			var action map[string]json.RawMessage
			if err := json.Unmarshal(raw["action"], &action); err != nil {
				t.Fatal(err)
			}
			if action["total"] != nil || action["margin"] != nil {
				t.Errorf("settled action leaked the shortfall: %s", raw["action"])
			}
			if strings.Contains(string(raw["targets"]), `"hitTotal":`) {
				t.Errorf("hit total leaked in targets: %s", raw["targets"])
			}
		}
		res := findSettledResolution(t, c)
		if (res.Action.Total == nil) != (who == "other") || len(res.Action.DiceRolled) == 0 || (who == "other" && (res.Action.Margin != nil || res.Targets[0].HitTotal != nil)) {
			t.Errorf("%s: unexpected resolution: %+v", who, res)
		}
	}
}

func TestRestraintDifficultyUsesThePrisonersSight(t *testing.T) {
	for _, tc := range []struct {
		name           string
		mode           string
		cd             int
		concealed, fog bool
		seesCD         bool
		wantPassed     string
		wantBreaks     string
	}{
		{"public after roll", "afterRoll", 20, false, false, true, "false", "false"},
		{"public hidden", "hidden", 20, false, false, false, "false", ""},
		{"can see the helper but not the prisoner", "explicit", 20, true, false, false, "false", ""},
		{"the prisoner is off the board", "explicit", 20, false, true, false, "false", ""},
		{"break by ten", "explicit", 26, true, false, false, "false", "true"},
		{"success permits deduction", "explicit", 16, true, false, true, "true", "false"},
		{"no difficulty yet", "explicit", 0, false, false, false, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			f.setRollSource(faceSource(8))
			connect := f.connectNoBoard
			if tc.fog {
				f.seedMoverBoard(t, [2]int{14, 4}, true)
				connect = f.connectTable
			}
			master, player, other, mc, pc, oc := connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer other.Close()  //nolint:errcheck
			params := map[string]any{"difficultyDisplayMode": tc.mode}
			if tc.cd != 0 {
				params["difficulty"] = map[string]int{"value": tc.cd}
			}
			sendApplyStatus(t, master, map[string]any{
				"characterIds": []uuid.UUID{f.victimID}, "kind": "restrained",
				"params": params, "visibility": map[string]any{"mode": "public"},
			})
			awaitStatusCount(t, "master", mc, 1)
			id := lastEffectID(t, mc, f.victimID, "restrained")
			sendWS(t, player, "enqueue_action", map[string]any{"actorId": f.attackerID, "tests": []map[string]any{{"skill": "Force", "against": id}}})
			awaitChainCount(t, "master", mc, 1)
			first := lastChainUpdate(t, "master", mc).Chain.Tests[0]
			sendWS(t, master, "edit_chain_test", map[string]any{"testId": first.ID, "modifier": 16 - first.Outcome.Total})
			// Esconder o preso depois da declaração impede a leitura na disputa.
			if tc.concealed {
				sendApplyStatus(t, master, map[string]any{"characterIds": []uuid.UUID{f.victimID}, "kind": "hidden", "visibility": map[string]any{"mode": "owner"}})
				awaitStatusCount(t, "master", mc, 2)
			}
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, oc)
			chain := rawLast(t, "other", oc, game.MsgTypeActionChainUpdated)["chain"]
			var p struct{ Tests []map[string]json.RawMessage }
			if err := json.Unmarshal(chain, &p); err != nil || len(p.Tests) != 1 {
				t.Fatalf("unexpected chain: %v %s", err, chain)
			}
			test := p.Tests[0]
			if string(test["total"]) != "16" || string(test["passed"]) != tc.wantPassed || string(test["breaks"]) != tc.wantBreaks ||
				(test["difficulty"] != nil) != tc.seesCD || (test["margin"] != nil) != tc.seesCD || test["hold"] != nil || (test["noDifficulty"] != nil) != (tc.cd == 0) {
				t.Errorf("unexpected public projection: %s", chain)
			}
			closeTurnAndWait(t, master, mc)
			f.awaitPersisted(t)
			writes := f.roundRepo.closeData()
			if len(writes) != 1 || len(writes[0].Chains) != 1 || len(writes[0].Chains[0].Tests) != 1 {
				t.Fatal("expected one persisted contest")
			}
			readers := writes[0].Chains[0].Tests[0].ThingViewers
			if (tc.mode == "hidden" || tc.cd == 0) && len(readers) != 0 {
				t.Errorf("hidden or absent difficulty granted to %v", readers)
			}
		})
	}
}

// Quem ajuda é dono de Forçar. O dono do Preso só ganha a leitura do teste
// se ele for público. A escolha do mestre na fila ainda vale para a disputa.
func TestRestraintAndHelperHaveDifferentOwners(t *testing.T) {
	for _, tc := range []struct {
		name   string
		public bool
	}{{"public Force", true}, {"private Force", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			f.setRollSource(faceSource(8))
			m, helper, prisoner, mc, hc, pc := f.connectNoBoard(t)
			defer m.Close()        //nolint:errcheck
			defer helper.Close()   //nolint:errcheck
			defer prisoner.Close() //nolint:errcheck
			sendApplyStatus(t, m, map[string]any{
				"characterIds": []uuid.UUID{f.bystanderID}, "kind": "restrained",
				"params":     map[string]any{"difficulty": map[string]int{"value": 20}},
				"visibility": map[string]any{"mode": "public"},
			})
			awaitStatusCount(t, "master", mc, 1)
			id := lastEffectID(t, mc, f.bystanderID, "restrained")
			sendWS(t, helper, "enqueue_action", map[string]any{"actorId": f.attackerID, "tests": []map[string]any{{"skill": "Force", "against": id}}})
			awaitChainCount(t, "master", mc, 1)
			force := lastChainUpdate(t, "master", mc).Chain.Tests[0]
			sendWS(t, m, "edit_chain_test", map[string]any{"testId": force.ID, "modifier": 16 - force.Outcome.Total, "public": tc.public})
			sendWS(t, m, "edit_status_effect", map[string]any{"statusEffectId": id, "visibility": map[string]string{"mode": "owner"}})
			awaitStatusCount(t, "helper", hc, 2)
			openNext(t, m, mc)
			chatBarrier(t, m, mc, hc, pc)
			if chain := string(rawLast(t, "helper", hc, game.MsgTypeActionChainUpdated)["chain"]); !strings.Contains(chain, `"total":16`) || strings.Contains(chain, `"difficulty"`) || strings.Contains(chain, `"margin"`) {
				t.Errorf("the helper lost the result or learned the private difficulty: %s", chain)
			}
			chain := string(rawLast(t, "prisoner", pc, game.MsgTypeActionChainUpdated)["chain"])
			for _, field := range []string{force.ID.String(), id.String(), `"total":16`, `"difficulty":20`, `"margin":-4`} {
				if strings.Contains(chain, field) != tc.public {
					t.Errorf("wrong access to %s: %s", field, chain)
				}
			}
			closeTurnAndWait(t, m, mc)
		})
	}
}

// O terceiro já lê Forçar durante a suspensão. A visão do Preso na
// retomada é a que vale, mesmo após outra edição do mestre.
func TestRestraintReadersOnResumedCounterattack(t *testing.T) {
	for _, tc := range []struct {
		name string
		sees bool
	}{{"lost sight after settlement", true}, {"gained sight after settlement", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			f.setRollSource(faceSource(8))
			seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{
				squarePiece(attackerPieceID, f.attackerID, 3, 4),
				squarePiece(victimPieceID, f.victimID, 4, 4),
				squarePiece(bystanderPieceID, f.bystanderID, 4, 5),
				squarePiece("prisoner", f.npcID, 3, 5),
			}, nil)
			master, player, other, mc, pc, oc := f.connectTable(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer other.Close()  //nolint:errcheck
			sendApplyStatus(t, master, map[string]any{
				"characterIds": []uuid.UUID{f.npcID}, "kind": "restrained",
				"params":     map[string]any{"difficulty": map[string]int{"value": 20}, "difficultyDisplayMode": "afterRoll"},
				"visibility": map[string]string{"mode": "public"},
			})
			awaitStatusCount(t, "master", mc, 1)
			effect := lastEffectID(t, mc, f.npcID, "restrained")
			m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
			chatBarrier(t, master, mc, pc, oc)
			f.setMargin(t, m, -10)
			openNext(t, master, mc)
			sendWS(t, player, "attach_reaction", map[string]any{
				"actorId": f.victimID, "reactToId": m.ActionID, "reactionKind": "counterattack",
				"attack": map[string]any{"weapon": "Sword"}, "tests": chainTests("Acrobatics"),
			})
			if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
				t.Fatal(errorCodes(t, pc))
			}
			rid := lastReactionAttached(t, pc).ReactionID
			sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: rid})
			sendMasterMove(t, master, f.victimID, [3]int{5, 4})
			sendWS(t, master, "add_chain_test", map[string]any{
				"actionId": rid, "subject": map[string]string{"skill": "Force"}, "position": 0, "against": effect, "public": true,
			})
			chatBarrier(t, master, mc, pc, oc)
			chain := lastChainUpdate(t, "master", mc)
			if chain.ActionID != rid || !chain.Chain.Happened || len(chain.Chain.Tests) != 2 {
				t.Fatalf("expected an open counterattack with two tests: %+v %v", chain, errorCodes(t, mc))
			}
			acro, force := chain.Chain.Tests[0], chain.Chain.Tests[1]
			sendWS(t, master, "edit_chain_test", map[string]any{"testId": force.ID, "modifier": 16 - force.Outcome.Total})
			hide := func() {
				sendApplyStatus(t, master, map[string]any{"characterIds": []uuid.UUID{f.npcID}, "kind": "hidden", "visibility": map[string]string{"mode": "owner"}})
			}
			if !tc.sees {
				hide()
			}
			chatBarrier(t, master, mc, pc, oc)
			check := func(where string, visible bool, chains ...game.ActionChainUpdatedPayload) {
				t.Helper()
				for _, msg := range chains {
					if msg.ActionID != rid {
						continue
					}
					for _, raw := range msg.Chain.Tests {
						p, ok := raw.(map[string]any)
						if !ok || p["id"] != force.ID.String() {
							continue
						}
						if p["against"] != effect.String() || p["total"] != float64(16) || p["passed"] != false {
							t.Errorf("%s: lost public Force: %v", where, p)
						}
						if visible {
							if p["difficulty"] != float64(20) || p["margin"] != float64(-4) || p["breaks"] != false {
								t.Errorf("%s: lost opposition: %v", where, p)
							}
						} else if p["difficulty"] != nil || p["margin"] != nil || p["breaks"] != nil {
							t.Errorf("%s: private opposition: %v", where, p)
						}
						return
					}
				}
				t.Errorf("%s: Force absent: %v", where, chains)
			}
			check("suspended", false, lastOf[game.ActionChainUpdatedPayload](t, oc, game.MsgTypeActionChainUpdated))
			before := oc.count(game.MsgTypeActionChainUpdated)
			sendMasterMove(t, master, f.victimID, [3]int{4, 4})
			chatBarrier(t, master, mc, pc, oc)
			if got := oc.count(game.MsgTypeActionChainUpdated) - before; got != 1 {
				t.Errorf("expected one update at settlement, got %d", got)
			}
			check("settled", tc.sees, lastOf[game.ActionChainUpdatedPayload](t, oc, game.MsgTypeActionChainUpdated))
			first, full, _ := reconnectFullState(t, "other", other, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer first.Close() //nolint:errcheck
			check("first reconnect", tc.sees, full.Chains...)
			if tc.sees {
				hide()
			} else {
				sendWS(t, master, "remove_status_effect", map[string]any{"statusEffectId": lastEffectID(t, mc, f.npcID, "hidden")})
			}
			sendWS(t, master, "edit_chain_test", map[string]any{"testId": acro.ID, "modifier": 1})
			chatBarrier(t, master, mc, pc)
			second, full, _ := reconnectFullState(t, "other", first, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer second.Close() //nolint:errcheck
			check("after sight change and edit", tc.sees, full.Chains...)
			closeTurnAndWait(t, master, mc)
			f.awaitPersisted(t)
			for _, c := range f.roundRepo.closeData()[0].Chains {
				if c.ActionID != rid {
					continue
				}
				ck := c.Test(force.ID)
				if ck == nil || !skilltest.SeesInHistory(ck, f.bystanderUUID) || slices.Contains(ck.ThingViewers, f.bystanderUUID) != tc.sees {
					t.Errorf("wrong history readers: %+v", ck)
				}
				return
			}
			t.Error("missing persisted reaction")
		})
	}
}
