package match_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// TestGetMatchHistoryAutomaticWire: a forma do fio da fase 3, PR 2 (contrato, match-history.md
// "Mudanças da fase 3, PR 2"): o evento statusTick, o tickId dos eventos de status,
// turns[].automaticTests com o stun no alvo da resolução, e automaticTests do lote — sempre
// listas, como o caso de uso decidiu cada leitor.
func TestGetMatchHistoryAutomaticWire(t *testing.T) {
	now := time.Date(2026, 12, 19, 15, 2, 0, 123456000, time.UTC)
	turnUUID, pc, tickID, batchID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	act := action.NewAction(uuid.New(), nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	against := uuid.New()

	auto := func(cause skilltest.Cause, origin skilltest.Origin, cd int) skilltest.Check {
		return skilltest.Check{
			ID: uuid.New(), CharacterID: pc, Origin: origin, Cause: cause, Against: &against,
			Subject:  skilltest.Subject{Skill: enum.Tenacity},
			Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
			Difficulty: skilltest.Difficulty{Value: cd}, NoDifficulty: cd == 0, Leftover: 0,
			Outcome:    &service.RollOutcome{Total: 12, Dice: []int{3, 5}, Rolled: []int{3, 5}, DiceTotal: 8, SkillValue: 4},
			ResolvedAt: &now,
		}
	}
	tickTest := auto(skilltest.CauseRound, skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: tickID}, 0)
	tickTest.Leftover = 5
	hitTest := auto(skilltest.CauseHit, skilltest.Origin{Kind: skilltest.OriginAutomatic, ActionID: act.GetID()}, 20)
	batchTest := auto(skilltest.CauseSkillTest, skilltest.Origin{Kind: skilltest.OriginAutomatic, BatchID: batchID}, 6)
	stun := service.NewStunOutcome(*hitTest.Outcome, 20)
	refunded := now.Add(time.Minute)

	read := func(c skilltest.Check, master bool) match.HistoryAutomaticTest {
		if master {
			return match.HistoryAutomaticTest{Check: c, Master: true}
		}
		v, _ := skilltest.ViewFor(&c, skilltest.DisplayAfterRoll, true)
		return match.HistoryAutomaticTest{Check: c, View: v}
	}
	tree := func(master bool) []match.HistoryScene {
		chars := []match.HistoryTickCharacter{{CharacterID: pc, HPLost: 6}}
		tick := match.HistoryStatusTick{
			ID: tickID, Cause: statustick.CauseClock,
			From: time.Date(2000, 1, 1, 8, 30, 0, 0, time.UTC), To: time.Date(2000, 1, 1, 8, 40, 0, 0, time.UTC),
			Characters: chars, Tests: []match.HistoryAutomaticTest{read(tickTest, master)},
			RefundedAt: &refunded, CreatedAt: now,
		}
		se := match.HistoryStatusEffect{
			UUID: uuid.New(), Change: statuseffect.ChangeEdited, TickID: &tickID, HappenedAt: now,
			Effect: statuseffect.Effect{ID: against, CharacterID: pc, Kind: statuseffect.KindStunned,
				Params: statuseffect.Params{Points: 3}},
		}
		batch := match.HistorySkillTestBatch{
			Batch:          skilltest.Batch{ID: batchID, Display: skilltest.DisplayAfterRoll, CreatedAt: now},
			Views:          []skilltest.CheckView{},
			AutomaticTests: []match.HistoryAutomaticTest{read(batchTest, master)},
		}
		if master {
			batch.Master, batch.Views = true, nil
		}
		return []match.HistoryScene{{
			UUID: uuid.New(), Category: "battle", CreatedAt: now,
			Rounds: []match.HistoryRound{{
				UUID: uuid.New(), Mode: "Race", CreatedAt: now,
				Turns: []match.HistoryTurn{{
					UUID: turnUUID, CreatedAt: now, FinishedAt: now, Action: *act, Reactions: []action.Action{},
					Resolution: &service.TurnResolution{IsSettled: true, CharacterResults: []service.CharacterResult{
						{TargetID: pc}, {TargetID: uuid.New()},
					}},
					AutomaticTests: []match.HistoryAutomaticTest{read(hitTest, master)},
					Stuns:          map[uuid.UUID]match.HistoryStun{pc: {Outcome: stun, Master: master}},
				}},
				Events: []match.HistoryEvent{
					{Kind: match.HistoryEventStatusTick, At: now, StatusTick: &tick},
					{Kind: match.HistoryEventStatusEffect, At: now, StatusEffect: &se},
					{Kind: match.HistoryEventSkillTestBatch, At: now, SkillTestBatch: &batch},
				},
			}},
		}}
	}
	type wire struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					AutomaticTests []map[string]any `json:"automaticTests"`
					Resolution     struct {
						Targets []map[string]any `json:"targets"`
					} `json:"resolution"`
				} `json:"turns"`
				Events []map[string]any `json:"events"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	decode := func(t *testing.T, master bool) (turn struct {
		AutomaticTests []map[string]any `json:"automaticTests"`
		Resolution     struct {
			Targets []map[string]any `json:"targets"`
		} `json:"resolution"`
	}, events []map[string]any) {
		t.Helper()
		body := getHistory(t, tree(master))
		var w wire
		if err := json.Unmarshal(body, &w); err != nil {
			t.Fatalf("unmarshal: %v\n%s", err, body)
		}
		ro := w.Scenes[0].Rounds[0]
		return ro.Turns[0], ro.Events
	}

	t.Run("master", func(t *testing.T) {
		turn, events := decode(t, true)
		if len(events) != 3 {
			t.Fatalf("events = %v", events)
		}
		ev := events[0]
		st, _ := ev["statusTick"].(map[string]any)
		if ev["kind"] != "statusTick" || ev["uuid"] != tickID.String() || ev["createdAt"] != now.Format(time.RFC3339Nano) || st == nil {
			t.Fatalf("statusTick event = %v", ev)
		}
		if st["cause"] != "clock" || st["from"] != "2000-01-01T08:30:00" || st["to"] != "2000-01-01T08:40:00" ||
			st["refundedAt"] != refunded.Format(time.RFC3339Nano) {
			t.Fatalf("statusTick = %v", st)
		}
		chars, _ := st["characters"].([]any)
		c0, _ := chars[0].(map[string]any)
		if len(chars) != 1 || c0["characterId"] != pc.String() || c0["hpLost"] != float64(6) || c0["died"] != false {
			t.Fatalf("characters = %v", chars)
		}
		tests, _ := st["tests"].([]any)
		t0, _ := tests[0].(map[string]any)
		if len(tests) != 1 || t0["origin"] != "automatic" || t0["cause"] != "round" || t0["display"] != "afterRoll" ||
			t0["noDifficulty"] != true || t0["leftover"] != float64(5) || t0["outcome"] == nil || t0["against"] != against.String() {
			t.Fatalf("tick tests = %v", tests)
		}
		se, _ := events[1]["statusEffect"].(map[string]any)
		if se["tickId"] != tickID.String() {
			t.Fatalf("statusEffect tickId = %v", se)
		}
		b, _ := events[2]["skillTestBatch"].(map[string]any)
		bt, _ := b["automaticTests"].([]any)
		b0, _ := bt[0].(map[string]any)
		if b["id"] != batchID.String() || len(bt) != 1 || b0["cause"] != "skillTest" || b0["batchId"] != batchID.String() {
			t.Fatalf("batch = %v", b)
		}
		if len(turn.AutomaticTests) != 1 || turn.AutomaticTests[0]["cause"] != "hit" ||
			turn.AutomaticTests[0]["turnId"] != turnUUID.String() || turn.AutomaticTests[0]["outcome"] == nil {
			t.Fatalf("turn automaticTests = %v", turn.AutomaticTests)
		}
		s, _ := turn.Resolution.Targets[0]["stun"].(map[string]any)
		if s == nil || s["outcome"] == nil || s["total"] != nil || s["finalDamage"] != float64(20) ||
			s["failed"] != true || s["points"] != float64(8) {
			t.Fatalf("master stun = %v", s)
		}
		if _, has := turn.Resolution.Targets[1]["stun"]; has {
			t.Fatalf("a target with no test carries a stun: %v", turn.Resolution.Targets[1])
		}
	})

	t.Run("player", func(t *testing.T) {
		turn, events := decode(t, false)
		st, _ := events[0]["statusTick"].(map[string]any)
		tests, _ := st["tests"].([]any)
		t0, _ := tests[0].(map[string]any)
		if t0["outcome"] != nil || t0["total"] != float64(12) || t0["leftover"] != float64(5) {
			t.Fatalf("player tick test = %v", t0)
		}
		b, _ := events[2]["skillTestBatch"].(map[string]any)
		if bt, _ := b["automaticTests"].([]any); len(bt) != 1 {
			t.Fatalf("player batch = %v", b)
		}
		if _, has := b["public"]; has {
			t.Fatalf("player batch carries a master field: %v", b)
		}
		s, _ := turn.Resolution.Targets[0]["stun"].(map[string]any)
		if s == nil || s["outcome"] != nil || s["total"] != float64(12) || s["finalDamage"] != float64(20) || s["points"] != float64(8) {
			t.Fatalf("player stun = %v", s)
		}
		if turn.AutomaticTests[0]["outcome"] != nil || turn.AutomaticTests[0]["total"] != float64(12) {
			t.Fatalf("player hit test = %v", turn.AutomaticTests[0])
		}
	})
}

func TestPhase4HistoryReturnedDamage(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	act := action.NewAction(actor, []uuid.UUID{target}, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)
	now := time.Now()
	for _, tc := range []struct {
		name          string
		master, reads bool
	}{
		{"master", true, true}, {"reader", false, true}, {"bystander", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := match.HistoryTurn{
				UUID: uuid.New(), Action: *act, CreatedAt: now, FinishedAt: now, Master: tc.master,
				Resolution: &service.TurnResolution{
					IsSettled: true,
					CharacterResults: []service.CharacterResult{{
						TargetID: target, Returned: &service.ReturnedDamage{Raw: 30, Final: 8, Defense: service.RollOutcome{Dice: []int{5, 7}, Total: 22}},
					}},
					Return: &service.ReturnResult{ActorID: actor, Final: 8},
				},
			}
			if tc.reads {
				turn.Stuns = map[uuid.UUID]match.HistoryStun{actor: {Master: tc.master, Outcome: service.NewStunOutcome(service.RollOutcome{Total: 6}, 8)}}
			}
			body := getHistory(t, []match.HistoryScene{{UUID: uuid.New(), CreatedAt: now, Rounds: []match.HistoryRound{{UUID: uuid.New(), CreatedAt: now, Turns: []match.HistoryTurn{turn}}}}})
			var w struct {
				Scenes []struct {
					Rounds []struct {
						Turns []struct {
							Resolution struct {
								Targets []struct {
									Returned map[string]any
									Stun     any
								}
								Return map[string]any
							}
						}
					}
				}
			}
			if err := json.Unmarshal(body, &w); err != nil {
				t.Fatal(err)
			}
			res := w.Scenes[0].Rounds[0].Turns[0].Resolution
			got := res.Targets[0].Returned
			if got["raw"] != float64(30) || got["final"] != float64(8) || res.Targets[0].Stun != nil {
				t.Fatalf("target = %+v", res.Targets)
			}
			if tc.master {
				def, _ := got["defense"].(map[string]any)
				if def["total"] != float64(22) || def["dice"] == nil || got["defenseTotal"] != nil {
					t.Fatalf("master defense = %v", got)
				}
			} else if got["defenseTotal"] != float64(22) || got["defense"] != nil {
				t.Fatalf("player defense = %v", got)
			}
			ret := res.Return
			stun, _ := ret["stun"].(map[string]any)
			if ret["actorId"] != actor.String() || ret["final"] != float64(8) || (stun != nil) != tc.reads {
				t.Fatalf("return = %v", ret)
			}
			if tc.reads && (stun["points"] != float64(2) || (stun["outcome"] != nil) != tc.master) {
				t.Fatalf("stun = %v", stun)
			}
		})
	}
}

func TestPhase4HistoryGrab(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	act := action.NewAction(actor, []uuid.UUID{target}, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, &action.Attack{Grab: "simple", VetoRestraint: true}, nil, nil, nil, nil)
	now := time.Now()
	for _, tc := range []struct {
		name            string
		master, contact bool
	}{
		{"master", true, true}, {"player", false, true}, {"avoided", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &service.GrabOutcome{Contact: tc.contact, Held: true, Vetoed: true, ResistanceSkill: "Sneak", Grab: service.RollOutcome{Total: 30, Dice: []int{6, 7}}, Resistance: service.RollOutcome{Total: 18}, Defense: service.RollOutcome{Total: 7}}
			turn := match.HistoryTurn{UUID: uuid.New(), Action: *act, CreatedAt: now, FinishedAt: now, Master: tc.master, Resolution: &service.TurnResolution{IsSettled: true, CharacterResults: []service.CharacterResult{{TargetID: target, Grab: g}}}}
			raw := getHistory(t, []match.HistoryScene{{UUID: uuid.New(), CreatedAt: now, Rounds: []match.HistoryRound{{UUID: uuid.New(), CreatedAt: now, Turns: []match.HistoryTurn{turn}}}}})
			var body struct {
				Scenes []struct {
					Rounds []struct {
						Turns []struct {
							Action     struct{ Attack map[string]any }
							Resolution struct {
								Targets []struct{ Grab map[string]any }
							}
						}
					}
				}
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			got := body.Scenes[0].Rounds[0].Turns[0]
			if got.Action.Attack["grab"] != "simple" || got.Action.Attack["vetoRestraint"] != nil {
				t.Fatalf("attack: %+v", got.Action.Attack)
			}
			wire := got.Resolution.Targets[0].Grab
			if wire["contact"] != tc.contact {
				t.Fatalf("grab contact: %+v", wire)
			}
			if !tc.contact {
				if len(wire) != 1 {
					t.Fatalf("unexpected contest: %+v", wire)
				}
				return
			}
			if wire["held"] != true || wire["resistanceSkill"] != "Sneak" || wire["holderId"] != nil {
				t.Fatalf("grab result: %+v", wire)
			}
			if tc.master {
				if wire["grab"] == nil || wire["resistance"] == nil || wire["defense"] == nil || wire["vetoed"] != true || wire["grabTotal"] != nil {
					t.Fatalf("master: %+v", wire)
				}
			} else if wire["grabTotal"] != float64(30) || wire["resistanceTotal"] != float64(18) || wire["defenseTotal"] != float64(7) || wire["grab"] != nil || wire["resistance"] != nil || wire["defense"] != nil || wire["vetoed"] != nil || wire["applyRestraint"] != nil || wire["alreadyRestrained"] != nil {
				t.Fatalf("player: %+v", wire)
			}
		})
	}
}

func TestFreezingHistoryWire(t *testing.T) {
	now := time.Now().UTC()
	id := uuid.New()
	e := match.HistoryStatusEffect{UUID: uuid.New(), Change: statuseffect.ChangeEdited, TickID: &id, HappenedAt: now, Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: uuid.New(), Kind: statuseffect.KindFreezing, Params: statuseffect.Params{Cold: statuseffect.ColdState{Mode: "warmed", Bar: 25, Step: 4}}}}
	body := getHistory(t, []match.HistoryScene{{UUID: uuid.New(), Category: "battle", CreatedAt: now, Rounds: []match.HistoryRound{{UUID: uuid.New(), Mode: "Free", CreatedAt: now, Events: []match.HistoryEvent{{Kind: match.HistoryEventStatusEffect, At: now, StatusEffect: &e}}}}}})
	var wire struct {
		Scenes []struct {
			Rounds []struct {
				Events []struct {
					StatusEffect struct {
						TickID       uuid.UUID
						StatusEffect struct {
							Params struct {
								Cold struct {
									Mode      string
									Bar, Step int
								}
							}
						}
					}
				}
			}
		}
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatal(err)
	}
	got := wire.Scenes[0].Rounds[0].Events[0].StatusEffect
	cold := got.StatusEffect.Params.Cold
	if got.TickID != id || cold.Mode != "warmed" || cold.Bar != 25 || cold.Step != 4 {
		t.Fatalf("history = %s", body)
	}
}

func TestPhase4HistoryChargedStrike(t *testing.T) {
	actor := uuid.New()
	act := action.NewAction(actor, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)
	now := time.Now()
	for _, tc := range []struct {
		name    string
		master  bool
		display skilltest.DisplayMode
		visible bool
	}{
		{"master", true, skilltest.DisplayHidden, true},
		{"owner", false, skilltest.DisplayAfterRoll, true},
		{"hidden", false, skilltest.DisplayHidden, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chk := &skilltest.Check{
				ID: uuid.New(), CharacterID: actor, Subject: skilltest.Subject{Skill: enum.Charge}, State: skilltest.StateRolled, Display: tc.display,
				Outcome: &service.RollOutcome{Total: 26}, Difficulty: skilltest.Difficulty{Value: 30},
				ChargePoints: 20, ChargeBonus: 16, ChargeShortfall: 4, StrikeSpeed: 36,
			}
			view, _ := skilltest.ViewFor(chk, tc.display, true)
			chain := match.HistoryChain{Master: tc.master, Chain: skilltest.Chain{Origin: skilltest.OriginAction, ActorID: actor, Tests: []*skilltest.Check{chk}}, Tests: []skilltest.ChainTest{{Check: chk, View: view}}}
			turn := match.HistoryTurn{UUID: uuid.New(), Action: *act, CreatedAt: now, FinishedAt: now, Master: tc.master, ActionChain: &chain}
			body := getHistory(t, []match.HistoryScene{{UUID: uuid.New(), CreatedAt: now, Rounds: []match.HistoryRound{{UUID: uuid.New(), CreatedAt: now, Turns: []match.HistoryTurn{turn}}}}})
			var w struct {
				Scenes []struct {
					Rounds []struct {
						Turns []struct {
							Action struct {
								Chain struct {
									Happened bool
									Tests    []map[string]json.RawMessage
								}
							}
						}
					}
				}
			}
			if err := json.Unmarshal(body, &w); err != nil {
				t.Fatal(err)
			}
			saved := w.Scenes[0].Rounds[0].Turns[0].Action.Chain
			if !saved.Happened {
				t.Error("history returned a pending chain")
			}
			got := saved.Tests[0]
			for k, want := range map[string]string{"chargePoints": "20", "chargeBonus": "16", "chargeShortfall": "4", "strikeSpeed": "36"} {
				if !tc.visible {
					want = ""
				}
				if string(got[k]) != want {
					t.Errorf("%s = %s, want %q", k, got[k], want)
				}
			}
		})
	}
}
