package game_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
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
	mu    sync.Mutex
	calls []skillTestWrite
}

type skillTestWrite struct {
	batches []skilltest.Batch
	ops     []statuseffect.Write
	bars    []appmatch.SheetStatusBars
}

func (s *fakeSkillTestStore) Write(
	_ context.Context, batches []skilltest.Batch, ops []statuseffect.Write, bars []appmatch.SheetStatusBars,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, skillTestWrite{
		batches: append([]skilltest.Batch(nil), batches...),
		ops:     append([]statuseffect.Write(nil), ops...),
		bars:    append([]appmatch.SheetStatusBars(nil), bars...),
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
		Tests       []stTestMsg `json:"tests"`
	} `json:"batch"`
}

type stTestMsg struct {
	ID           uuid.UUID       `json:"id"`
	CharacterID  uuid.UUID       `json:"characterId"`
	State        string          `json:"state"`
	Difficulty   json.RawMessage `json:"difficulty"`
	Total        *int            `json:"total"`
	Passed       *bool           `json:"passed"`
	Margin       *int            `json:"margin"`
	AutoFailed   bool            `json:"autoFailed"`
	AutoFailedBy *[]string       `json:"autoFailedBy"`
	Outcome      *struct {
		Total int `json:"total"`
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
	if m := lastSkillTestUpdate(t, "master", mc); m.Batch.DisplayMode != "secret" {
		t.Fatalf("master: displayMode = %q, want secret", m.Batch.DisplayMode)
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
