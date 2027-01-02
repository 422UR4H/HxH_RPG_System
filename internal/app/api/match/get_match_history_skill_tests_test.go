package match_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// TestGetMatchHistoryCarriesSkillTestBatches: um lote fora de turno vai em rounds[].events com
// kind "skillTestBatch" e o lote em skillTestBatch; o de dentro do turno, em
// turns[].skillTestBatches (sempre lista, nunca null). A forma é a do skill_test_batch_updated
// do WS: o mestre recebe o lote inteiro (public, passive, outcome, consequence); o jogador, só
// o que skilltest.ViewFor deixou passar, sem nenhum campo do mestre.
func TestGetMatchHistoryCarriesSkillTestBatches(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 123456000, time.UTC)
	turnUUID, pc := uuid.New(), uuid.New()
	act := action.NewAction(uuid.New(), nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)

	check := &skilltest.Check{
		ID: uuid.New(), CharacterID: pc,
		Subject:    skilltest.Subject{Skill: enum.Stealth},
		Difficulty: skilltest.Difficulty{Value: 15}, Condition: action.RollCondition{Bias: 1},
		Producer: skilltest.ProducerPlayer, State: skilltest.StateRolled,
		Outcome:       &service.RollOutcome{Total: 12, Dice: []int{4, 5}, AutoFailed: true},
		AutoFailKinds: []statuseffect.Kind{statuseffect.KindProne}, AutoFailEffectIDs: []uuid.UUID{uuid.New()},
		Consequence: &skilltest.Consequence{Died: false},
	}
	batch := skilltest.Batch{
		ID: uuid.New(), Display: skilltest.DisplayAfterRoll, Public: true, Passive: false,
		Checks: []*skilltest.Check{check}, CreatedAt: now,
	}
	view, _ := skilltest.ViewFor(check, batch.Display, true)
	header := batch
	header.Checks = nil

	tree := func(master bool) []match.HistoryScene {
		hb := match.HistorySkillTestBatch{Batch: batch, Master: true}
		chain := match.HistoryChain{
			Chain:  skilltest.Chain{ActionID: act.GetID(), Origin: skilltest.OriginAction, Tests: []*skilltest.Check{check}},
			Master: master,
		}
		if !master {
			chain.Tests = []skilltest.ChainTest{{Check: check, View: view}}
			hb = match.HistorySkillTestBatch{Batch: header, Views: []skilltest.CheckView{view}}
		}
		return []match.HistoryScene{{
			UUID: uuid.New(), Category: "battle", CreatedAt: now,
			Rounds: []match.HistoryRound{{
				UUID: uuid.New(), Mode: "Race", CreatedAt: now,
				Turns: []match.HistoryTurn{
					{UUID: turnUUID, CreatedAt: now, FinishedAt: now, Action: *act, Reactions: []action.Action{},
						ActionChain: &chain, SkillTestBatches: []match.HistorySkillTestBatch{hb}},
					// Antes do caso de uso (nil): ainda [] no fio.
					{UUID: uuid.New(), CreatedAt: now, FinishedAt: now, Action: *act, Reactions: []action.Action{}},
				},
				Events: []match.HistoryEvent{{Kind: match.HistoryEventSkillTestBatch, At: now, SkillTestBatch: &hb}},
			}},
		}}
	}

	type wire struct {
		Scenes []struct {
			Rounds []struct {
				Turns []struct {
					Action           struct{ Chain map[string]any }
					SkillTestBatches []map[string]any `json:"skillTestBatches"`
				} `json:"turns"`
				Events []struct {
					UUID           uuid.UUID      `json:"uuid"`
					Kind           string         `json:"kind"`
					CreatedAt      string         `json:"createdAt"`
					SkillTestBatch map[string]any `json:"skillTestBatch"`
				} `json:"events"`
			} `json:"rounds"`
		} `json:"scenes"`
	}
	decode := func(t *testing.T, body []byte) wire {
		t.Helper()
		if strings.Contains(string(body), check.AutoFailEffectIDs[0].String()) {
			t.Fatalf("history exposed a cause id: %s", body)
		}
		var w wire
		if err := json.Unmarshal(body, &w); err != nil {
			t.Fatalf("unmarshal: %v\n%s", err, body)
		}
		return w
	}
	testsOf := func(t *testing.T, b map[string]any) []map[string]any {
		t.Helper()
		raw, _ := b["tests"].([]any)
		out := make([]map[string]any, 0, len(raw))
		for _, r := range raw {
			out = append(out, r.(map[string]any))
		}
		return out
	}

	t.Run("the master's copy is the whole batch in camelCase", func(t *testing.T) {
		body := getHistory(t, tree(true))
		if strings.Contains(string(body), `"skillTestBatches":null`) {
			t.Fatalf("skillTestBatches is null: %s", body)
		}
		ro := decode(t, body).Scenes[0].Rounds[0]
		if len(ro.Events) != 1 || ro.Events[0].Kind != "skillTestBatch" || ro.Events[0].SkillTestBatch == nil {
			t.Fatalf("events = %+v", ro.Events)
		}
		ev := ro.Events[0]
		b := ev.SkillTestBatch
		if ev.UUID != batch.ID || b["id"] != batch.ID.String() || ev.CreatedAt != now.Format(time.RFC3339Nano) ||
			b["displayMode"] != "afterRoll" || b["public"] != true || b["passive"] != false || b["createdAt"] != ev.CreatedAt {
			t.Fatalf("master batch = %+v (event %+v)", b, ev)
		}
		tests := testsOf(t, b)
		if len(tests) != 1 {
			t.Fatalf("tests = %v", tests)
		}
		tst := tests[0]
		sub, _ := tst["subject"].(map[string]any)
		out, _ := tst["outcome"].(map[string]any)
		by, _ := tst["autoFailedBy"].([]any)
		if tst["characterId"] != pc.String() || sub["skill"] != "Stealth" || tst["bias"] != float64(1) ||
			out == nil || out["total"] != float64(12) || len(by) != 1 || by[0] != "prone" || tst["consequence"] == nil {
			t.Fatalf("master test = %+v", tst)
		}
		in := ro.Turns[0].SkillTestBatches
		if len(in) != 1 || in[0]["id"] != batch.ID.String() {
			t.Fatalf("turn batches = %+v", in)
		}
		if ro.Turns[1].SkillTestBatches == nil || len(ro.Turns[1].SkillTestBatches) != 0 {
			t.Fatalf("empty turn skillTestBatches = %v, want []", ro.Turns[1].SkillTestBatches)
		}
	})

	t.Run("a player's copy has no master field and an unknown cause", func(t *testing.T) {
		body := getHistory(t, tree(false))
		ro := decode(t, body).Scenes[0].Rounds[0]
		b := ro.Events[0].SkillTestBatch
		for _, k := range []string{"public", "passive", "rollMissing"} {
			if _, has := b[k]; has {
				t.Fatalf("a player's batch carries %q: %s", k, body)
			}
		}
		chain := testsOf(t, ro.Turns[0].Action.Chain)
		if len(chain) != 1 || chain[0]["autoFailed"] != true {
			t.Fatalf("player missing the automatic failure in the chain: %v", chain)
		}
		if causes, ok := chain[0]["autoFailedBy"].([]any); !ok || len(causes) != 0 {
			t.Fatalf("player must see an unknown cause in the chain: %v", chain)
		}
		if b["displayMode"] != "afterRoll" {
			t.Fatalf("player batch = %+v", b)
		}
		tests := testsOf(t, b)
		if len(tests) != 1 {
			t.Fatalf("tests = %v", tests)
		}
		tst := tests[0]
		for _, k := range []string{"bias", "modifier", "outcome", "consequence", "failure"} {
			if _, has := tst[k]; has {
				t.Fatalf("a player's test carries %q: %v", k, tst)
			}
		}
		by, has := tst["autoFailedBy"].([]any)
		if !has || len(by) != 0 {
			t.Fatalf("autoFailedBy = %#v, want []: the history does not know what the player saw", tst["autoFailedBy"])
		}
		if tst["difficulty"] != float64(15) || tst["total"] != float64(12) || tst["autoFailed"] != true {
			t.Fatalf("player test = %+v", tst)
		}
	})
}
