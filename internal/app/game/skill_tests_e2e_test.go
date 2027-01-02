package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Testes de perícia ao vivo (fase 1, Task 5): o mestre pede (request_skill_test), o dono rola
// (roll_skill_test) e cada um recebe o skill_test_batch_updated que pode ver — o mestre o lote
// inteiro, o jogador só os testes de que é leitor, cortados pelo modo de mostrar. Mesa: a vítima
// (PC) é do jogador do fixture, o bystander tem o seu, e o NPC é do mestre.

// fakeSkillTestStore faz as vezes do pgskilltest.Repository: guarda cada chamada de Write.
type fakeSkillTestStore struct {
	beforeBarWrite func([]appmatch.SheetStatusBars)
	mu             sync.Mutex
	calls          []skillTestWrite
	fail           error
}

func (s *fakeSkillTestStore) setFail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

type skillTestWrite struct {
	batches []skilltest.Batch
	ops     []statuseffect.Write
	bars    []appmatch.SheetStatusBars
	auto    appmatch.AutomaticWrites
}

func (s *fakeSkillTestStore) Write(
	_ context.Context, batches []skilltest.Batch, ops []statuseffect.Write, bars []appmatch.SheetStatusBars,
	auto appmatch.AutomaticWrites,
) error {
	if len(bars) > 0 && s.beforeBarWrite != nil {
		s.beforeBarWrite(bars)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.calls = append(s.calls, skillTestWrite{
		batches: append([]skilltest.Batch(nil), batches...),
		ops:     append([]statuseffect.Write(nil), ops...),
		bars:    append([]appmatch.SheetStatusBars(nil), bars...),
		auto:    auto,
	})
	return nil
}

func (s *fakeSkillTestStore) snapshot() []skillTestWrite {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]skillTestWrite(nil), s.calls...)
}

// faceSource faz todo dado cair na mesma face: os totais ficam exatos sem crítico.
type faceSource int

func (f faceSource) RollDie(_ enum.DieSides) int { return int(f) }

// newSkillTestFixture monta a mesa com os casos de uso reais de status e de testes, e os dois
// repositórios falsos.
func newSkillTestFixture(t *testing.T, store *fakeSkillTestStore, statusStore *fakeStatusEffectStore) *combatFixture {
	t.Helper()
	f := newCombatFixture(t, withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.ChainTestsUC = appmatch.NewChainTestsUC()
		if statusStore != nil {
			d.StatusEffectRepo = statusStore
		}
		if store != nil {
			d.SkillTestRepo = store
		}
	}))
	f.setRollSource(faceSource(3))
	return f
}

// stBatchMsg/stTestMsg leem o skill_test_batch_updated dos dois lados (o do mestre e o do
// jogador); a CD é um objeto para o mestre e um número para o jogador, então fica crua.
type stBatchMsg struct {
	Batch struct {
		ID          uuid.UUID   `json:"id"`
		DisplayMode string      `json:"displayMode"`
		Public      *bool       `json:"public"`
		Passive     *bool       `json:"passive"`
		ConcludedAt *time.Time  `json:"concludedAt"`
		RollMissing *bool       `json:"rollMissing"`
		Tests       []stTestMsg `json:"tests"`
	} `json:"batch"`
}

type stTestMsg struct {
	ID          uuid.UUID `json:"id"`
	CharacterID uuid.UUID `json:"characterId"`
	Subject     struct {
		Skill     string `json:"skill"`
		Attribute string `json:"attribute"`
	} `json:"subject"`
	State        string          `json:"state"`
	Producer     string          `json:"producer"`
	Difficulty   json.RawMessage `json:"difficulty"`
	Total        *int            `json:"total"`
	Passed       *bool           `json:"passed"`
	Margin       *int            `json:"margin"`
	AutoFailed   bool            `json:"autoFailed"`
	AutoFailedBy *[]string       `json:"autoFailedBy"`
	Outcome      *struct {
		Total      int  `json:"total"`
		AutoFailed bool `json:"autoFailed"`
	} `json:"outcome"`
	Consequence json.RawMessage `json:"consequence"`
}

func sendRequestSkillTest(t *testing.T, conn *websocket.Conn, payload map[string]any) {
	t.Helper()
	sendWS(t, conn, string(game.MsgTypeRequestSkillTest), payload)
}

func sendRollSkillTest(t *testing.T, conn *websocket.Conn, testID uuid.UUID) {
	t.Helper()
	sendWS(t, conn, string(game.MsgTypeRollSkillTest), map[string]any{"testId": testID})
}

func skillTestUpdates(t *testing.T, c *collector) []stBatchMsg {
	t.Helper()
	var out []stBatchMsg
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeSkillTestBatchUpdated {
			continue
		}
		var p stBatchMsg
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal skill_test_batch_updated: %v", err)
		}
		out = append(out, p)
	}
	return out
}

func rawSkillTestUpdates(c *collector) []string {
	var out []string
	for _, m := range c.snapshotMessages() {
		if m.Type == game.MsgTypeSkillTestBatchUpdated {
			out = append(out, string(m.Payload))
		}
	}
	return out
}

func lastSkillTestUpdate(t *testing.T, who string, c *collector) stBatchMsg {
	t.Helper()
	all := skillTestUpdates(t, c)
	if len(all) == 0 {
		t.Fatalf("%s: no skill_test_batch_updated arrived", who)
	}
	return all[len(all)-1]
}

func awaitSkillTestCount(t *testing.T, who string, c *collector, n int) {
	t.Helper()
	if !awaitCount(c, game.MsgTypeSkillTestBatchUpdated, n, 2*time.Second) {
		t.Fatalf("%s: got %d skill_test_batch_updated, want %d", who, c.count(game.MsgTypeSkillTestBatchUpdated), n)
	}
}

func assertSkillTestCount(t *testing.T, who string, c *collector, n int) {
	t.Helper()
	if got := c.count(game.MsgTypeSkillTestBatchUpdated); got != n {
		t.Fatalf("%s: got %d skill_test_batch_updated, want %d", who, got, n)
	}
}

func testCharacters(b stBatchMsg) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(b.Batch.Tests))
	for _, tt := range b.Batch.Tests {
		out = append(out, tt.CharacterID)
	}
	return out
}

func assertTestCharacters(t *testing.T, who string, b stBatchMsg, want ...uuid.UUID) {
	t.Helper()
	got := testCharacters(b)
	if len(got) != len(want) {
		t.Fatalf("%s: tests for %v, want %v", who, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: tests for %v, want %v", who, got, want)
		}
	}
}

func awaitSkillTestError(t *testing.T, who string, c *collector, code string) {
	t.Helper()
	if !c.await(game.MsgTypeError, 2*time.Second) {
		t.Fatalf("%s: no error arrived, want %s", who, code)
	}
	if got := lastError(t, c); got.Code != code {
		t.Fatalf("%s: error code = %q (%q), want %q", who, got.Code, got.Message, code)
	}
}

// skillRequest é o pedido mínimo: Acrobacia (público por padrão), CD fixa.
func skillRequest(cd int, chars ...uuid.UUID) map[string]any {
	list := make([]map[string]any, 0, len(chars))
	for _, c := range chars {
		list = append(list, map[string]any{"characterId": c})
	}
	return map[string]any{
		"subject":    map[string]any{"skill": "Acrobatics"},
		"difficulty": map[string]any{"value": cd},
		"characters": list,
	}
}

func TestE2E_SkillTestRequestReachesOwnerAndViewers(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(10, f.victimID, f.npcID)
	req["public"] = true
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "master", mc, 1)
	awaitSkillTestCount(t, "owner", pc, 1)
	awaitSkillTestCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)

	m := lastSkillTestUpdate(t, "master", mc)
	assertTestCharacters(t, "master", m, f.victimID, f.npcID)
	if m.Batch.Public == nil || !*m.Batch.Public {
		t.Fatalf("master: public = %v, want true", m.Batch.Public)
	}
	// O NPC atrás da parede: nem o jogador nem o bystander o enxergam, então não leem o teste dele.
	assertTestCharacters(t, "owner", lastSkillTestUpdate(t, "owner", pc), f.victimID)
	b := lastSkillTestUpdate(t, "bystander", bc)
	assertTestCharacters(t, "bystander", b, f.victimID)
	if b.Batch.Public != nil || b.Batch.Passive != nil {
		t.Fatalf("bystander got the master's batch fields: %+v", b.Batch)
	}

	// Um lote só do NPC escondido não chega a jogador nenhum.
	req = skillRequest(10, f.npcID)
	req["public"] = true
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)
	assertSkillTestCount(t, "owner", pc, 1)
	assertSkillTestCount(t, "bystander", bc, 1)
}

func TestE2E_SkillTestRequestPrivateOnlyOwner(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(10, f.victimID, f.bystanderID)
	req["public"] = false
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "master", mc, 1)
	awaitSkillTestCount(t, "owner", pc, 1)
	awaitSkillTestCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)

	assertTestCharacters(t, "master", lastSkillTestUpdate(t, "master", mc), f.victimID, f.bystanderID)
	assertTestCharacters(t, "owner", lastSkillTestUpdate(t, "owner", pc), f.victimID)
	assertTestCharacters(t, "bystander", lastSkillTestUpdate(t, "bystander", bc), f.bystanderID)
}

func TestE2E_SkillTestRequestSecretOnlyMaster(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(10, f.victimID, f.bystanderID)
	req["displayMode"] = "secret"
	req["public"] = true
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertSkillTestCount(t, "owner", pc, 0)
	assertSkillTestCount(t, "bystander", bc, 0)
	m := lastSkillTestUpdate(t, "master", mc)
	if m.Batch.DisplayMode != "secret" {
		t.Fatalf("master: displayMode = %q, want secret", m.Batch.DisplayMode)
	}
	// O teste secreto de PJ é rolado pelo sistema no pedido (spec §4.3 modo 4, §16 L6): ninguém
	// espera um clique que o jogador não pode dar.
	for _, tm := range m.Batch.Tests {
		if tm.State != "rolled" || tm.Producer != "system" {
			t.Errorf("master: test of %s = %q/%q, want rolled/system", tm.CharacterID, tm.State, tm.Producer)
		}
	}
}

func TestE2E_SkillTestPlayerRollsAndSeesResult(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendRequestSkillTest(t, master, skillRequest(5, f.victimID))
	awaitSkillTestCount(t, "owner", pc, 1)
	awaitSkillTestCount(t, "bystander", bc, 1)
	before := lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0]
	if before.State != "awaiting" {
		t.Fatalf("owner: state = %q, want awaiting", before.State)
	}
	// afterRoll (o padrão): a CD não aparece antes da rolagem.
	if len(before.Difficulty) != 0 || before.Total != nil || before.Passed != nil {
		t.Fatalf("owner saw the result before rolling: %+v", before)
	}

	sendRollSkillTest(t, player, before.ID)
	awaitSkillTestCount(t, "master", mc, 2)
	awaitSkillTestCount(t, "owner", pc, 2)
	awaitSkillTestCount(t, "bystander", bc, 2)
	chatBarrier(t, master, mc, pc, bc)

	m := lastSkillTestUpdate(t, "master", mc).Batch.Tests[0]
	if m.State != "rolled" || m.Outcome == nil {
		t.Fatalf("master: state = %q outcome = %v, want rolled with an outcome", m.State, m.Outcome)
	}
	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		v := lastSkillTestUpdate(t, who, c).Batch.Tests[0]
		if v.State != "rolled" || string(v.Difficulty) != "5" {
			t.Fatalf("%s: state = %q difficulty = %s, want rolled and 5", who, v.State, v.Difficulty)
		}
		if v.Total == nil || *v.Total != m.Outcome.Total || v.Passed == nil || v.Margin == nil ||
			*v.Margin != m.Outcome.Total-5 {
			t.Fatalf("%s: total/passed/margin = %v/%v/%v, want the master's total %d", who, v.Total, v.Passed, v.Margin, m.Outcome.Total)
		}
	}
}

func TestE2E_SkillTestHiddenModeNeverSendsDifficulty(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(5, f.victimID)
	req["displayMode"] = "hidden"
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitSkillTestCount(t, "owner", pc, 2)
	awaitSkillTestCount(t, "bystander", bc, 2)
	chatBarrier(t, master, mc, pc, bc)

	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		for _, raw := range rawSkillTestUpdates(c) {
			if strings.Contains(raw, "difficulty") || strings.Contains(raw, "margin") {
				t.Fatalf("%s: hidden mode leaked the CD: %s", who, raw)
			}
		}
		v := lastSkillTestUpdate(t, who, c).Batch.Tests[0]
		if v.Total == nil || v.Passed == nil {
			t.Fatalf("%s: hidden mode still shows the total and the verdict, got %+v", who, v)
		}
	}
}

func TestE2E_SkillTestNotYourTest(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendRequestSkillTest(t, master, skillRequest(5, f.victimID))
	awaitSkillTestCount(t, "bystander", bc, 1)
	sendRollSkillTest(t, blind, lastSkillTestUpdate(t, "bystander", bc).Batch.Tests[0].ID)
	awaitSkillTestError(t, "bystander", bc, "forbidden")
	chatBarrier(t, master, mc, pc, bc)
	assertSkillTestCount(t, "owner", pc, 1)
}

func TestE2E_SkillTestDoubleRollRefused(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendRequestSkillTest(t, master, skillRequest(5, f.victimID))
	awaitSkillTestCount(t, "owner", pc, 1)
	id := lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID
	sendRollSkillTest(t, player, id)
	awaitSkillTestCount(t, "owner", pc, 2)
	first := *lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].Total

	f.setRollSource(faceSource(1))
	sendRollSkillTest(t, player, id)
	awaitSkillTestError(t, "owner", pc, "skill_test_state")
	chatBarrier(t, master, mc, pc, bc)
	assertSkillTestCount(t, "owner", pc, 2)
	if got := *lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].Total; got != first {
		t.Fatalf("total moved from %d to %d after a refused second roll", first, got)
	}
}

func TestE2E_SkillTestFailureAppliesStatusAndHP(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(999, f.victimID)
	req["failure"] = map[string]any{
		"statuses": []map[string]any{{"kind": "prone"}},
		"damage":   map[string]any{"value": 2, "defendable": false},
	}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitStatusCount(t, "owner", pc, 1)
	awaitStatusCount(t, "master", mc, 1)
	if !pc.await(game.MsgTypeCharacterHpChanged, 2*time.Second) || !mc.await(game.MsgTypeCharacterHpChanged, 2*time.Second) {
		t.Fatal("character_hp_changed never arrived")
	}
	assertKinds(t, "owner", lastStatusUpdate(t, pc).StatusEffects, "prone")

	// O lote vem antes dos status: a ordem do comando.
	msgs := pc.snapshotMessages()
	batchAt, statusAt := -1, -1
	for i, m := range msgs {
		if m.Type == game.MsgTypeSkillTestBatchUpdated {
			batchAt = i
		}
		if m.Type == game.MsgTypeStatusEffectsUpdated && statusAt < 0 {
			statusAt = i
		}
	}
	if batchAt > statusAt {
		t.Fatalf("owner: skill_test_batch_updated (%d) came after status_effects_updated (%d)", batchAt, statusAt)
	}
	mt := lastSkillTestUpdate(t, "master", mc).Batch.Tests[0]
	if len(mt.Consequence) == 0 || string(mt.Consequence) == "null" {
		t.Fatal("master: the failed test carries no consequence")
	}
}

func TestE2E_SkillTestFailureAppliesStatusBeforeDamage(t *testing.T) {
	for _, tc := range []struct {
		name           string
		sameFailure    bool
		defense, final int
	}{
		{"paralyzed by the failure", true, 0, 5},
		{"paralyzed after the failure", false, 11, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			f.setRollSource(faceSource(5))
			master, player, blind, mc, pc, _ := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck

			status := map[string]any{"kind": "paralyzed", "params": map[string]any{"domains": []string{"defense"}}}
			failure := map[string]any{"damage": map[string]any{"value": 5, "defendable": true}}
			if tc.sameFailure {
				failure["statuses"] = []map[string]any{status}
			}
			req := skillRequest(999, f.attackerID)
			req["failure"] = failure
			sendRequestSkillTest(t, master, req)
			awaitSkillTestCount(t, "owner", pc, 1)
			sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
			awaitSkillTestCount(t, "master", mc, 2)
			checkDamage := func(test stTestMsg) {
				t.Helper()
				var cons skilltestwire.Consequence
				if err := json.Unmarshal(test.Consequence, &cons); err != nil {
					t.Fatal(err)
				}
				d := cons.Damage
				wantHP := 20 - tc.final
				if d == nil || d.Raw != 5 || d.Defense != tc.defense || d.Final != tc.final ||
					d.NewHP != wantHP || (d.DefenseRoll == nil) != tc.sameFailure {
					t.Fatalf("damage = %s, want defense %d, final %d and HP %d", test.Consequence, tc.defense, tc.final, wantHP)
				}
			}
			checkDamage(lastSkillTestUpdate(t, "master", mc).Batch.Tests[0])
			if !tc.sameFailure {
				status["characterIds"] = []string{f.attackerID.String()}
				sendApplyStatus(t, master, status)
			}
			awaitStatusCount(t, "master", mc, 1)
			assertKinds(t, "master", lastStatusUpdate(t, mc).StatusEffects, "paralyzed")

			// A Defesa está paralisada nos dois casos agora. A volta deve preservar o dano original.
			state := reconnectMatchFullState(t, f, master, f.masterUUID)
			raw, err := json.Marshal(state.SkillTestBatches)
			if err != nil {
				t.Fatal(err)
			}
			var batches []struct{ Tests []stTestMsg }
			if err := json.Unmarshal(raw, &batches); err != nil || len(batches) != 1 || len(batches[0].Tests) != 1 {
				t.Fatalf("master: expected one check on reconnect, got %s (%v)", raw, err)
			}
			checkDamage(batches[0].Tests[0])
		})
	}
}

// O halfOnSuccess saiu (dono, 2026-12-22): quem passa não leva dano nenhum. Um pedido que ainda
// mande a chave é aceito e ela é ignorada; o teste que passa não tira Vida nem deixa consequência.
func TestE2E_SkillTestHalfOnSuccessIgnoredPassTakesNoDamage(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(1, f.victimID)
	req["failure"] = map[string]any{
		"damage": map[string]any{"value": 50, "defendable": false, "halfOnSuccess": true},
	}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitSkillTestCount(t, "master", mc, 2)
	awaitSkillTestCount(t, "owner", pc, 2)
	chatBarrier(t, master, mc, pc, bc)

	mt := lastSkillTestUpdate(t, "master", mc).Batch.Tests[0]
	if mt.Passed == nil || !*mt.Passed {
		t.Fatalf("test setup: the check must pass, got passed = %v", mt.Passed)
	}
	if len(mt.Consequence) != 0 && string(mt.Consequence) != "null" {
		t.Errorf("master: a passed test carries a consequence: %s", mt.Consequence)
	}
	if n := mc.count(game.MsgTypeCharacterHpChanged) + pc.count(game.MsgTypeCharacterHpChanged); n != 0 {
		t.Errorf("character_hp_changed sent %d times, want none", n)
	}
	for _, raw := range rawSkillTestUpdates(mc) {
		if strings.Contains(raw, "halfOnSuccess") {
			t.Fatalf("master: the batch still carries halfOnSuccess: %s", raw)
		}
	}
}

func TestE2E_SkillTestAutoFailHidesUnseenCause(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	// Audição anulada, visível só ao dono (padrão do tipo num PC).
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "sense", "sense": "hearing",
		"params": map[string]any{"level": "nullified"},
	})
	awaitStatusCount(t, "master", mc, 1)

	req := skillRequest(5, f.victimID)
	req["subject"] = map[string]any{"skill": "Hearing"}
	req["public"] = true
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "master", mc, 1)
	awaitSkillTestCount(t, "owner", pc, 1)
	awaitSkillTestCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)

	want := map[string][]string{"master": {"sense"}, "owner": {"sense"}, "bystander": {}}
	for who, c := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
		v := lastSkillTestUpdate(t, who, c).Batch.Tests[0]
		if v.State != "rolled" || v.AutoFailedBy == nil {
			t.Fatalf("%s: state = %q autoFailedBy = %v, want an automatic failure at the request", who, v.State, v.AutoFailedBy)
		}
		got := *v.AutoFailedBy
		if len(got) != len(want[who]) || (len(got) == 1 && got[0] != want[who][0]) {
			t.Fatalf("%s: autoFailedBy = %v, want %v", who, got, want[who])
		}
	}
}

func TestE2E_SkillTestWrittenOutOfTurn(t *testing.T) {
	store := &fakeSkillTestStore{}
	statusStore := &fakeStatusEffectStore{}
	f := newSkillTestFixture(t, store, statusStore)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(999, f.victimID)
	req["failure"] = map[string]any{
		"statuses": []map[string]any{{"kind": "prone"}},
		"damage":   map[string]any{"value": 2, "defendable": false},
	}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	if calls := store.snapshot(); len(calls) != 1 || len(calls[0].batches) != 1 {
		t.Fatalf("the request wrote %d call(s), want 1 with the batch", len(calls))
	}
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitSkillTestCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)

	calls := store.snapshot()
	if len(calls) != 2 {
		t.Fatalf("store got %d call(s), want 2 (request, roll)", len(calls))
	}
	roll := calls[1]
	if len(roll.batches) != 1 || roll.batches[0].Version < 2 {
		t.Fatalf("roll call batches = %+v, want the rolled batch", roll.batches)
	}
	assertOps(t, "roll", roll.ops, op(f.victimID, "prone"))
	if len(roll.bars) != 1 || roll.bars[0].CharacterID != f.victimID {
		t.Fatalf("roll call bars = %+v, want the victim's", roll.bars)
	}
	if writes, attempts := statusStore.snapshot(); len(writes) != 0 || attempts != 0 {
		t.Fatalf("the status repo got %d write(s): the skill test command writes in one call", len(writes))
	}
}

func TestE2E_SkillTestHeldInOpenTurn(t *testing.T) {
	store := &fakeSkillTestStore{}
	f := newSkillTestFixture(t, store, &fakeStatusEffectStore{})
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	turnID := f.openAttackTurn(t, master, player, mc)

	sendRequestSkillTest(t, master, skillRequest(5, f.bystanderID))
	awaitSkillTestCount(t, "master", mc, 1)
	batchID := lastSkillTestUpdate(t, "master", mc).Batch.ID
	if calls := store.snapshot(); len(calls) != 0 {
		t.Fatalf("store got %d call(s) with the turn open, want none", len(calls))
	}
	_ = pc

	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turnID)
	closes := f.roundRepo.closeData()
	last := closes[len(closes)-1]
	if len(last.SkillTests) != 1 || last.SkillTests[0].ID != batchID {
		t.Fatalf("TurnCloseData.SkillTests = %+v, want the batch %s", last.SkillTests, batchID)
	}
	if calls := store.snapshot(); len(calls) != 0 {
		t.Fatalf("store got %d call(s), want none — the batch rides the close", len(calls))
	}
}

func TestE2E_SkillTestPlayerCannotRequest(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendRequestSkillTest(t, player, skillRequest(5, f.victimID))
	awaitSkillTestError(t, "player", pc, "forbidden")
	chatBarrier(t, master, mc, pc, bc)
	assertSkillTestCount(t, "master", mc, 0)
}

// ─── Task 6: troca, concluir, preferência, reconexão, fim de partida ───────

// fakeUserPrefs faz as vezes do pguserpref.Repository: devolve rollMissing e guarda cada Set.
type fakeUserPrefs struct {
	mu          sync.Mutex
	rollMissing bool
	readErr     error
	sets        []bool
	setUsers    []uuid.UUID
}

func (p *fakeUserPrefs) SkillTestRollMissing(_ context.Context, _ uuid.UUID) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rollMissing, p.readErr
}

func (p *fakeUserPrefs) SetSkillTestRollMissing(_ context.Context, user uuid.UUID, v bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sets = append(p.sets, v)
	p.setUsers = append(p.setUsers, user)
	p.rollMissing = v
	return nil
}

func (p *fakeUserPrefs) snapshot() ([]bool, []uuid.UUID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]bool(nil), p.sets...), append([]uuid.UUID(nil), p.setUsers...)
}

func sendDecideSwap(t *testing.T, conn *websocket.Conn, payload map[string]any) {
	t.Helper()
	sendWS(t, conn, string(game.MsgTypeDecideSkillTestSwap), payload)
}

func sendConclude(t *testing.T, conn *websocket.Conn, batchID uuid.UUID, rollMissing bool) {
	t.Helper()
	sendWS(t, conn, string(game.MsgTypeConcludeSkillTestBatch), map[string]any{"batchId": batchID, "rollMissing": rollMissing})
}

func testOf(t *testing.T, who string, b stBatchMsg, char uuid.UUID) stTestMsg {
	t.Helper()
	for _, tt := range b.Batch.Tests {
		if tt.CharacterID == char {
			return tt
		}
	}
	t.Fatalf("%s: no test for %s in %+v", who, char, b.Batch.Tests)
	return stTestMsg{}
}

// swapRequested monta um lote da vítima e do bystander (público) e a vítima rola pedindo troca
// para Evasion. Devolve o id do teste da vítima e do lote.
func swapRequested(t *testing.T, f *combatFixture, master, player *websocket.Conn, mc, pc, bc *collector) (testID, batchID uuid.UUID) {
	t.Helper()
	sendRequestSkillTest(t, master, skillRequest(5, f.victimID, f.bystanderID))
	awaitSkillTestCount(t, "owner", pc, 1)
	awaitSkillTestCount(t, "bystander", bc, 1)
	b := lastSkillTestUpdate(t, "owner", pc)
	testID, batchID = testOf(t, "owner", b, f.victimID).ID, b.Batch.ID
	sendWS(t, player, string(game.MsgTypeRollSkillTest), map[string]any{
		"testId": testID, "swapTo": map[string]any{"skill": "Evasion"},
	})
	awaitSkillTestCount(t, "master", mc, 2)
	awaitSkillTestCount(t, "owner", pc, 2)
	chatBarrier(t, master, mc, pc, bc)
	v := testOf(t, "owner", lastSkillTestUpdate(t, "owner", pc), f.victimID)
	if v.State != "swapRequested" || v.Total != nil || v.Passed != nil {
		t.Fatalf("owner saw the result before the decision: %+v", v)
	}
	return testID, batchID
}

func TestE2E_SkillTestSwapAccept(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	testID, _ := swapRequested(t, f, master, player, mc, pc, bc)

	// O resto do lote segue: o bystander rola o dele com a troca pendente.
	bt := testOf(t, "bystander", lastSkillTestUpdate(t, "bystander", bc), f.bystanderID)
	nb := len(skillTestUpdates(t, bc))
	sendRollSkillTest(t, blind, bt.ID)
	awaitSkillTestCount(t, "bystander", bc, nb+1)
	if got := testOf(t, "bystander", lastSkillTestUpdate(t, "bystander", bc), f.bystanderID); got.State != "rolled" {
		t.Fatalf("bystander: state = %q, want rolled while the swap waits", got.State)
	}

	// Jogador não decide troca.
	sendDecideSwap(t, player, map[string]any{"testId": testID, "decision": "accept"})
	awaitSkillTestError(t, "player", pc, "forbidden")

	np, nm := len(skillTestUpdates(t, pc)), len(skillTestUpdates(t, mc))
	sendDecideSwap(t, master, map[string]any{"testId": testID, "decision": "accept"})
	awaitSkillTestCount(t, "master", mc, nm+1)
	awaitSkillTestCount(t, "owner", pc, np+1)
	chatBarrier(t, master, mc, pc, bc)

	m := testOf(t, "master", lastSkillTestUpdate(t, "master", mc), f.victimID)
	if m.State != "rolled" || m.Subject.Skill != "Evasion" || m.Outcome == nil {
		t.Fatalf("master: %+v, want rolled with Evasion", m)
	}
	v := testOf(t, "owner", lastSkillTestUpdate(t, "owner", pc), f.victimID)
	if v.State != "rolled" || v.Total == nil || *v.Total != m.Outcome.Total || v.Passed == nil {
		t.Fatalf("owner: %+v, want the result now", v)
	}

	// Decidir de novo: não há troca pendente.
	sendDecideSwap(t, master, map[string]any{"testId": testID, "decision": "deny"})
	awaitSkillTestError(t, "master", mc, "skill_test_state")
}

func TestE2E_SkillTestSwapDeny(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	testID, _ := swapRequested(t, f, master, player, mc, pc, bc)

	np := len(skillTestUpdates(t, pc))
	// difficulty e bias são ignorados na negação.
	sendDecideSwap(t, master, map[string]any{"testId": testID, "decision": "deny", "difficulty": map[string]any{"value": 999}})
	awaitSkillTestCount(t, "owner", pc, np+1)
	chatBarrier(t, master, mc, pc, bc)

	m := testOf(t, "master", lastSkillTestUpdate(t, "master", mc), f.victimID)
	if m.State != "rolled" || m.Subject.Skill != "Acrobatics" || string(m.Difficulty) == "" {
		t.Fatalf("master: %+v, want rolled with Acrobatics", m)
	}
	if !strings.Contains(string(m.Difficulty), `"value":5`) {
		t.Fatalf("master: difficulty = %s, want the original 5", m.Difficulty)
	}
	if v := testOf(t, "owner", lastSkillTestUpdate(t, "owner", pc), f.victimID); v.State != "rolled" || v.Total == nil {
		t.Fatalf("owner: %+v, want the result now", v)
	}
}

func TestE2E_SkillTestSwapReplace(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	testID, _ := swapRequested(t, f, master, player, mc, pc, bc)

	// replace sem assunto é recusado.
	sendDecideSwap(t, master, map[string]any{"testId": testID, "decision": "replace"})
	awaitSkillTestError(t, "master", mc, "skill_test_invalid")
	// CD com número e dados juntos é malformada.
	sendDecideSwap(t, master, map[string]any{
		"testId": testID, "decision": "replace", "subject": map[string]any{"skill": "Reflex"},
		"difficulty": map[string]any{"value": 3, "dice": []int{6}},
	})
	if !awaitCount(mc, game.MsgTypeError, 2, 2*time.Second) {
		t.Fatal("master: the second refusal never arrived")
	}
	if got := lastError(t, mc); got.Code != "invalid_payload" {
		t.Fatalf("master: error code = %q, want invalid_payload", got.Code)
	}

	np := len(skillTestUpdates(t, pc))
	sendDecideSwap(t, master, map[string]any{
		"testId": testID, "decision": "replace", "subject": map[string]any{"skill": "Reflex"},
		"difficulty": map[string]any{"value": 2}, "bias": 0,
	})
	awaitSkillTestCount(t, "owner", pc, np+1)
	chatBarrier(t, master, mc, pc, bc)

	m := testOf(t, "master", lastSkillTestUpdate(t, "master", mc), f.victimID)
	if m.State != "rolled" || m.Subject.Skill != "Reflex" || !strings.Contains(string(m.Difficulty), `"value":2`) {
		t.Fatalf("master: %+v (difficulty %s), want rolled with Reflex at CD 2", m, m.Difficulty)
	}
	v := testOf(t, "owner", lastSkillTestUpdate(t, "owner", pc), f.victimID)
	if v.State != "rolled" || v.Subject.Skill != "Reflex" || string(v.Difficulty) != "2" {
		t.Fatalf("owner: %+v, want Reflex at CD 2", v)
	}
}

func TestE2E_SkillTestConcludeRollMissing(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendRequestSkillTest(t, master, skillRequest(5, f.victimID, f.bystanderID))
	awaitSkillTestCount(t, "master", mc, 1)
	awaitSkillTestCount(t, "owner", pc, 1)
	batchID := lastSkillTestUpdate(t, "master", mc).Batch.ID

	sendConclude(t, player, batchID, true)
	awaitSkillTestError(t, "player", pc, "forbidden")

	sendConclude(t, master, batchID, true)
	awaitSkillTestCount(t, "master", mc, 2)
	awaitSkillTestCount(t, "owner", pc, 2)
	chatBarrier(t, master, mc, pc, bc)

	m := lastSkillTestUpdate(t, "master", mc)
	if m.Batch.ConcludedAt == nil || m.Batch.RollMissing == nil || !*m.Batch.RollMissing {
		t.Fatalf("master: concludedAt/rollMissing = %v/%v", m.Batch.ConcludedAt, m.Batch.RollMissing)
	}
	for _, tt := range m.Batch.Tests {
		if tt.State != "rolled" || tt.Producer != "system" || tt.Outcome == nil {
			t.Fatalf("master: %+v, want rolled by the system", tt)
		}
	}
	if v := lastSkillTestUpdate(t, "owner", pc); v.Batch.ConcludedAt == nil || testOf(t, "owner", v, f.victimID).Total == nil {
		t.Fatalf("owner: %+v, want the concluded batch with the total", v.Batch)
	}

	// Concluído some da memória: concluir de novo não o acha.
	sendConclude(t, master, batchID, true)
	awaitSkillTestError(t, "master", mc, "skill_test_not_found")
}

func TestE2E_SkillTestConcludeWithoutRolling(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(5, f.victimID)
	req["failure"] = map[string]any{"statuses": []map[string]any{{"kind": "prone"}}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "master", mc, 1)
	sendConclude(t, master, lastSkillTestUpdate(t, "master", mc).Batch.ID, false)
	awaitSkillTestCount(t, "master", mc, 2)
	awaitStatusCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)

	m := testOf(t, "master", lastSkillTestUpdate(t, "master", mc), f.victimID)
	if m.State != "notRolled" || len(m.Consequence) == 0 || string(m.Consequence) == "null" {
		t.Fatalf("master: %+v, want notRolled with the failure applied", m)
	}
	assertKinds(t, "owner", lastStatusUpdate(t, pc).StatusEffects, "prone")
}

func TestE2E_SkillTestConcludeSavesPreference(t *testing.T) {
	prefs := &fakeUserPrefs{rollMissing: true}
	f := newCombatFixture(t, withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.UserPrefRepo = prefs
	}))
	f.setRollSource(faceSource(3))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendRequestSkillTest(t, master, skillRequest(5, f.victimID))
	awaitSkillTestCount(t, "master", mc, 1)
	sendConclude(t, master, lastSkillTestUpdate(t, "master", mc).Batch.ID, false)
	awaitSkillTestCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)

	sets, users := prefs.snapshot()
	if len(sets) != 1 || sets[0] || users[0] != f.masterUUID {
		t.Fatalf("preference sets = %v for %v, want [false] for the master", sets, users)
	}
	// A reconexão do mestre lê a preferência nova (o cache da sala).
	p := reconnectMatchFullState(t, f, master, f.masterUUID)
	if p.SkillTestRollMissing == nil || *p.SkillTestRollMissing {
		t.Fatalf("skillTestRollMissing = %v, want false", p.SkillTestRollMissing)
	}
}

// reconnectMatchFullState fecha a conexão de who, liga de novo e devolve o match_full_state.
func reconnectMatchFullState(t *testing.T, f *combatFixture, old *websocket.Conn, who uuid.UUID) game.MatchFullStatePayload {
	t.Helper()
	_ = old.Close()
	conn := connectWS(t, f.server.URL, who, f.matchUUID)
	t.Cleanup(func() { _ = conn.Close() })
	c := collectFrom(conn)
	if !c.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("no match_full_state on reconnect")
	}
	var p game.MatchFullStatePayload
	if err := json.Unmarshal(findMessage(t, c.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &p); err != nil {
		t.Fatalf("unmarshal match_full_state: %v", err)
	}
	return p
}

func rawMatchFullState(t *testing.T, c *collector) map[string]json.RawMessage {
	t.Helper()
	var p map[string]json.RawMessage
	if err := json.Unmarshal(findMessage(t, c.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &p); err != nil {
		t.Fatalf("unmarshal match_full_state: %v", err)
	}
	return p
}

func TestE2E_SkillTestMasterFullStateCarriesPreference(t *testing.T) {
	for _, tc := range []struct {
		name  string
		prefs *fakeUserPrefs
		want  bool
	}{
		{"saved false", &fakeUserPrefs{rollMissing: false}, false},
		{"read error defaults to true", &fakeUserPrefs{readErr: context.DeadlineExceeded}, true},
		{"no repository defaults to true", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t, withBystander, withRoomDeps(func(d *game.RoomDeps) {
				d.SkillTestsUC = appmatch.NewSkillTestsUC()
				if tc.prefs != nil {
					d.UserPrefRepo = tc.prefs
				}
			}))
			master, player, blind, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck

			m := rawMatchFullState(t, mc)
			if string(m["skillTestRollMissing"]) != map[bool]string{true: "true", false: "false"}[tc.want] {
				t.Fatalf("master: skillTestRollMissing = %s, want %v", m["skillTestRollMissing"], tc.want)
			}
			var priv struct {
				Skills     []string `json:"skills"`
				Attributes []string `json:"attributes"`
				TactFaces  []string `json:"tactFaces"`
			}
			if err := json.Unmarshal(m["skillTestPrivateByDefault"], &priv); err != nil ||
				!slicesContain(priv.Skills, "Hearing") || len(priv.Attributes) == 0 || len(priv.TactFaces) == 0 {
				t.Fatalf("master: skillTestPrivateByDefault = %s", m["skillTestPrivateByDefault"])
			}
			if string(m["skillTestBatches"]) != "[]" {
				t.Fatalf("master: skillTestBatches = %s, want []", m["skillTestBatches"])
			}
			for who, c := range map[string]*collector{"player": pc, "bystander": bc} {
				p := rawMatchFullState(t, c)
				if _, ok := p["skillTestRollMissing"]; ok {
					t.Fatalf("%s got skillTestRollMissing", who)
				}
				if _, ok := p["skillTestPrivateByDefault"]; ok {
					t.Fatalf("%s got skillTestPrivateByDefault", who)
				}
			}
		})
	}
}

func slicesContain(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestE2E_SkillTestReconnectGetsOpenBatches(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	// Lote 1, privado: cada dono só lê o seu. Lote 2, secreto: só o mestre. Lote 3, concluído.
	req := skillRequest(5, f.victimID, f.bystanderID)
	req["public"] = false
	sendRequestSkillTest(t, master, req)
	req = skillRequest(5, f.victimID)
	req["displayMode"] = "secret"
	sendRequestSkillTest(t, master, req)
	sendRequestSkillTest(t, master, skillRequest(5, f.bystanderID))
	awaitSkillTestCount(t, "master", mc, 3)
	sendConclude(t, master, lastSkillTestUpdate(t, "master", mc).Batch.ID, true)
	awaitSkillTestCount(t, "master", mc, 4)
	chatBarrier(t, master, mc, pc, bc)

	p := reconnectMatchFullState(t, f, player, f.playerUUID)
	raw, _ := json.Marshal(p.SkillTestBatches)
	var batches []json.RawMessage
	if err := json.Unmarshal(raw, &batches); err != nil {
		t.Fatalf("unmarshal batches: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("player: %d batch(es), want only the private one: %s", len(batches), raw)
	}
	var b stBatchMsg
	if err := json.Unmarshal([]byte(`{"batch":`+string(batches[0])+`}`), &b); err != nil {
		t.Fatalf("unmarshal batch: %v", err)
	}
	assertTestCharacters(t, "player", b, f.victimID)
	if strings.Contains(string(batches[0]), `"public"`) {
		t.Fatalf("player got the master's fields: %s", batches[0])
	}

	mp := reconnectMatchFullState(t, f, master, f.masterUUID)
	raw, _ = json.Marshal(mp.SkillTestBatches)
	if err := json.Unmarshal(raw, &batches); err != nil || len(batches) != 2 {
		t.Fatalf("master: batches = %s, want the two open ones", raw)
	}
}

func TestE2E_EndMatchWritesPendingSkillTests(t *testing.T) {
	store := &fakeSkillTestStore{}
	now := &fakeNow{t: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)}
	ends := &fakeMatchEndRepo{}
	f := newCombatFixture(t, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.SkillTestRepo = store
		d.ClockUC = appmatch.NewClockCommandsUC(fakeMatchGetter{storyStart: time.Date(1999, 4, 1, 0, 0, 0, 0, time.UTC)})
		d.ClockRepo = &fakeClockRepo{}
		d.Now = now.Now
		d.MatchEndRepo = ends
	}))
	f.session.SetClock(clock.NewAt(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc := collectFrom(master)
	if !mc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the master never got match_full_state")
	}

	store.setFail(errors.New("connection reset"))
	sendRequestSkillTest(t, master, skillRequest(5, f.victimID))
	awaitSkillTestCount(t, "master", mc, 1)
	batchID := lastSkillTestUpdate(t, "master", mc).Batch.ID

	sendWS(t, master, string(game.MsgTypeEndMatch), map[string]any{"storyAt": "2000-01-01T05:00:00"})
	awaitMatchEnded(t, mc)
	ws := ends.writes()
	if len(ws) != 1 || len(ws[0].SkillTests) != 1 || ws[0].SkillTests[0].ID != batchID {
		t.Fatalf("PersistMatchEnd = %+v, want one call with the pending batch %s", ws, batchID)
	}
	// D11: o lote aberto fica como está.
	if ws[0].SkillTests[0].Concluded() {
		t.Fatal("the end concluded the open batch")
	}
}

// Sem o gravador de lotes a sala não pode confirmar só as consequências.
// O fechamento posterior tem como gravar a unidade inteira.
func TestSkillTestRecoveryWithMissingWriter(t *testing.T) {
	for _, missing := range []string{"batch", "status"} {
		t.Run(missing, func(t *testing.T) {
			store, statuses := &fakeSkillTestStore{}, &fakeStatusEffectStore{}
			if missing == "batch" {
				store = nil
			} else {
				statuses = nil
			}
			f := newSkillTestFixture(t, store, statuses)
			master, player, blind, mc, pc, _ := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
			req := skillRequest(999, f.victimID)
			req["failure"] = map[string]any{
				"statuses": []map[string]any{{"kind": "prone"}},
				"damage":   map[string]any{"value": 2, "defendable": false},
			}
			sendRequestSkillTest(t, master, req)
			awaitSkillTestCount(t, "owner", pc, 1)
			id := lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID
			sendRollSkillTest(t, player, id)
			awaitStatusCount(t, "owner", pc, 1)
			var w skillTestWrite
			if missing == "batch" {
				if _, attempts := statuses.snapshot(); attempts != 0 {
					t.Error("o gravador de status recebeu uma rolagem sem lote")
				}
				turn := f.openAttackTurn(t, master, player, mc)
				closeTurnAndWait(t, master, mc)
				f.awaitPersistedTurn(t, turn)
				data := f.roundRepo.closeData()[0]
				w = skillTestWrite{batches: data.SkillTests, ops: data.StatusEffects, bars: data.StatusBars}
			} else {
				ws := store.snapshot()
				if len(ws) != 2 {
					t.Fatalf("gravações de lote = %d, esperava pedido e rolagem", len(ws))
				}
				w = ws[1]
			}
			if len(w.batches) != 1 || w.batches[0].Version != 3 || len(w.batches[0].Checks) != 1 || w.batches[0].Checks[0].ID != id {
				t.Fatalf("lote recuperado = %+v", w.batches)
			}
			assertOps(t, "falha", w.ops, op(f.victimID, "prone"))
			if _, ok := barsOf(w.bars, f.victimID); !ok {
				t.Error("o dano ficou de fora da recuperação")
			}
		})
	}
}

// A Visão e a Audição anuladas têm o mesmo tipo, mas só uma causa a falha.
func (h *hiddenTable) nullifySense(t *testing.T, char uuid.UUID, sense, audience string) uuid.UUID {
	t.Helper()
	p := applyAndWait(t, h.master, h.mc, map[string]any{
		"characterIds": []uuid.UUID{char}, "kind": "sense", "sense": sense,
		"params": map[string]any{"level": "nullified"}, "visibility": map[string]any{"mode": audience},
	})
	for _, e := range p.StatusEffects {
		if e.Sense == sense && e.ID != uuid.Nil {
			return e.ID
		}
	}
	t.Fatalf("missing %s in %+v", sense, p)
	return uuid.Nil
}

// O teste continua visível. Só a explicação varia entre leitores e entre envios.
func assertHearingFailure(t *testing.T, who string, payload any, testID, cause uuid.UUID, want string) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var p struct{ Tests []stTestMsg }
	if err := json.Unmarshal(raw, &p); err != nil || len(p.Tests) != 1 {
		t.Fatalf("%s: expected one test, got %s (%v)", who, raw, err)
	}
	c := p.Tests[0]
	failed := c.AutoFailed && c.Total != nil && *c.Total == 0
	if who == "master" {
		failed = c.Outcome != nil && c.Outcome.AutoFailed
	}
	if c.ID != testID || c.Subject.Skill != "Hearing" || c.State != "rolled" || !failed {
		t.Fatalf("%s: expected the failed Hearing check %s, got %s", who, testID, raw)
	}
	if strings.Contains(string(raw), cause.String()) || strings.Contains(string(raw), "autoFailEffectIds") {
		t.Errorf("%s: test exposed the effect id: %s", who, raw)
	}
	if got, _ := json.Marshal(c.AutoFailedBy); string(got) != want {
		t.Errorf("%s: autoFailedBy = %s, want %s", who, got, want)
	}
}

func TestE2E_SkillTestAutoFailNeedsCurrentSight(t *testing.T) {
	for _, tc := range []struct {
		name, audience string
		hidden         bool
		want           string
	}{
		{"public hearing in sight", "public", false, `["sense"]`},
		{"public hearing out of sight", "public", true, `[]`},
		{"private hearing beside public vision", "owner", false, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, &fakeSkillTestStore{}, &fakeStatusEffectStore{})
			m, p, b, mc, pc, bc := f.connectNoBoard(t)
			defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
			h := hiddenTable{f, m, p, b, mc, pc, bc}
			req := skillRequest(5, f.victimID)
			req["subject"], req["public"] = map[string]any{"skill": "Hearing"}, true
			sendRequestSkillTest(t, m, req)
			awaitSkillTestCount(t, "bystander", bc, 1)
			start := lastSkillTestUpdate(t, "bystander", bc).Batch.Tests[0]
			if start.State != "awaiting" {
				t.Fatalf("test already resolved at request: %+v", start)
			}

			if tc.hidden {
				h.hide(t, f.victimID, nil)
			}
			h.nullifySense(t, f.victimID, "vision", "public")
			cause := h.nullifySense(t, f.victimID, "hearing", tc.audience)
			sendRollSkillTest(t, p, start.ID)
			for who, reader := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
				awaitSkillTestCount(t, who, reader, 2)
				want := `["sense"]`
				if who == "bystander" {
					want = tc.want
				}
				assertHearingFailure(t, who, rawLast(t, who, reader, game.MsgTypeSkillTestBatchUpdated)["batch"], start.ID, cause, want)
			}
			full := reconnectMatchFullState(t, f, b, f.bystanderUUID)
			if len(full.SkillTestBatches) != 1 {
				t.Fatalf("bystander lost the open batch: %+v", full.SkillTestBatches)
			}
			assertHearingFailure(t, "bystander on reconnect", full.SkillTestBatches[0], start.ID, cause, tc.want)
		})
	}
}

func TestE2E_SkillTestAutoFailRechecksOriginalEffect(t *testing.T) {
	for _, change := range []string{"share", "revoke", "remove", "replace", "legacy"} {
		t.Run(change, func(t *testing.T) {
			f := newSkillTestFixture(t, &fakeSkillTestStore{}, &fakeStatusEffectStore{})
			m, p, b, mc, pc, bc := f.connectNoBoard(t)
			defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
			h := hiddenTable{f, m, p, b, mc, pc, bc}
			cause := h.nullifySense(t, f.victimID, "hearing", "owner")
			req := skillRequest(5, f.victimID)
			req["subject"], req["public"] = map[string]any{"skill": "Hearing"}, true
			sendRequestSkillTest(t, m, req)
			awaitSkillTestCount(t, "owner", pc, 1)
			id := lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID
			assertHearingFailure(t, "owner", rawLast(t, "owner", pc, game.MsgTypeSkillTestBatchUpdated)["batch"], id, cause, `["sense"]`)

			want := `[]`
			switch change {
			case "remove", "replace":
				sendWS(t, m, "remove_status_effect", map[string]any{"statusEffectId": cause})
				awaitStatusCount(t, "master", mc, 2)
				if change == "replace" && h.nullifySense(t, f.victimID, "hearing", "public") == cause {
					t.Fatal("reapplication must create a distinct effect")
				}
			case "share", "revoke":
				visibility := map[string]any{"mode": "players", "playerIds": []uuid.UUID{}}
				if change == "share" {
					visibility, want = map[string]any{"mode": "public"}, `["sense"]`
				}
				sendWS(t, m, "edit_status_effect", map[string]any{"statusEffectId": cause, "visibility": visibility})
				awaitStatusCount(t, "master", mc, 2)
			case "legacy":
				// O registro antigo só conhecia o tipo, mesmo quando o efeito atual parece ser o mesmo.
				f.inRoomLock(t, func() {
					f.session.SkillTestBatches()[0].Checks[0].AutoFailEffectIDs = nil
				})
			}
			for who, reader := range map[string]struct {
				old *websocket.Conn
				id  uuid.UUID
			}{
				"owner": {p, f.playerUUID}, "bystander": {b, f.bystanderUUID}, "master": {m, f.masterUUID},
			} {
				full := reconnectMatchFullState(t, f, reader.old, reader.id)
				if len(full.SkillTestBatches) != 1 {
					t.Fatalf("%s lost the open batch: %+v", who, full.SkillTestBatches)
				}
				expected := want
				if who == "master" {
					expected = `["sense"]`
				}
				assertHearingFailure(t, who, full.SkillTestBatches[0], id, cause, expected)
			}
		})
	}
}
