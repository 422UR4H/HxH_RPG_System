package game_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// A corrente de testes na sala (fase 2, Tarefa 7): a declaração vai ao dono, o
// action_chain_updated vai ao mestre a cada mudança e a cada jogador só depois de a corrente
// acontecer (com os testes de que ele é leitor), a abertura não anda a peça quando o movimento
// caiu e põe a Guarda aberta, e o fechamento grava a corrente com os leitores.

// chainMsg lê o action_chain_updated dos dois lados (MasterCheck e PlayerCheck têm os campos
// que o teste olha).
type chainMsg struct {
	ActionID uuid.UUID  `json:"actionId"`
	TurnID   *uuid.UUID `json:"turnId"`
	Chain    struct {
		Origin  string    `json:"origin"`
		ActorID uuid.UUID `json:"actorId"`
		Steps   []struct {
			Kind   string     `json:"kind"`
			TestID *uuid.UUID `json:"testId"`
		} `json:"steps"`
		Tests []struct {
			Hold            *skilltestwire.MasterHold `json:"hold"`
			ChargePoints    int                       `json:"chargePoints"`
			ChargeBonus     *int                      `json:"chargeBonus"`
			ChargeShortfall *int                      `json:"chargeShortfall"`
			StrikeSpeed     *int                      `json:"strikeSpeed"`
			ID              uuid.UUID                 `json:"id"`
			Subject         struct {
				Skill string `json:"skill"`
			} `json:"subject"`
			State   string `json:"state"`
			Public  bool   `json:"public"`
			Total   *int   `json:"total"`
			Bonus   *int   `json:"bonus"`
			Breaks  *bool  `json:"breaks"`
			Outcome *struct {
				Total int `json:"total"`
			} `json:"outcome"`
		} `json:"tests"`
		Happened bool `json:"happened"`
		Effect   *struct {
			Bonus       int  `json:"bonus"`
			Skipped     bool `json:"skipped"`
			MoveSkipped bool `json:"moveSkipped"`
		} `json:"effect"`
	} `json:"chain"`
}

func chainUpdates(t *testing.T, c *collector) []chainMsg {
	t.Helper()
	var out []chainMsg
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeActionChainUpdated {
			continue
		}
		var p chainMsg
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal action_chain_updated: %v", err)
		}
		out = append(out, p)
	}
	return out
}

func isTrue(b *bool) bool { return b != nil && *b }

func lastChainUpdate(t *testing.T, who string, c *collector) chainMsg {
	t.Helper()
	all := chainUpdates(t, c)
	if len(all) == 0 {
		t.Fatalf("%s: no action_chain_updated arrived", who)
	}
	return all[len(all)-1]
}

func awaitChainCount(t *testing.T, who string, c *collector, n int) {
	t.Helper()
	if !awaitCount(c, game.MsgTypeActionChainUpdated, n, 2*time.Second) {
		t.Fatalf("%s: got %d action_chain_updated, want %d; errors: %v",
			who, c.count(game.MsgTypeActionChainUpdated), n, errorCodes(t, c))
	}
}

// enqueueChainAttack manda um ataque do atacante na vítima com a corrente pedida.
func enqueueChainAttack(t *testing.T, conn *websocket.Conn, actor, target uuid.UUID, extra map[string]any) {
	t.Helper()
	p := map[string]any{
		"actorId":  actor.String(),
		"targetId": []string{target.String()},
		"speed":    map[string]any{"bar": 0, "rollCheck": map[string]any{"skillName": enum.Legerity.String()}},
		"attack": map[string]any{
			"weapon": "Sword",
			"hit":    map[string]any{"skillName": enum.Accuracy.String()},
			"damage": map[string]any{"skillName": enum.Force.String()},
		},
	}
	for k, v := range extra {
		p[k] = v
	}
	sendWS(t, conn, "enqueue_action", p)
}

func chainTests(skills ...string) []map[string]any {
	out := make([]map[string]any, 0, len(skills))
	for _, s := range skills {
		out = append(out, map[string]any{"skill": s})
	}
	return out
}

// editChainTest faz, direto na sessão, o que o comando edit_chain_test faz pelo fio, sob a trava
// da sala (inRoomLock): a barreira antes não basta, porque todo comando ainda recolhe as correntes
// depois de responder (drainChainsAfterCommand) e correria junto com a edição.
func (f *combatFixture) editChainTest(t *testing.T, testID uuid.UUID, e matchsession.ChainTestEdit) {
	t.Helper()
	var err error
	f.inRoomLock(t, func() { _, _, err = f.session.EditChainTest(testID, e) })
	if err != nil {
		t.Fatalf("edit chain test: %v", err)
	}
}

// inRoomLock roda fn sob a trava de escrita da sala viva da partida.
func (f *combatFixture) inRoomLock(t *testing.T, fn func()) {
	t.Helper()
	room, ok := f.hub.GetRoom(f.matchUUID)
	if !ok {
		t.Fatal("no live room for the match")
	}
	room.WithSessionLockForTest(fn)
}

// breakAt dá ao teste a CD que deixa a margem em margin (o total previsto que o mestre viu).
func (f *combatFixture) setMargin(t *testing.T, m chainMsg, margin int) {
	t.Helper()
	tt := m.Chain.Tests[0]
	if tt.Outcome == nil {
		t.Fatalf("master: chain test without outcome: %+v", m)
	}
	cd := tt.Outcome.Total - margin
	f.editChainTest(t, tt.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: cd}})
}

func payloadOf(t *testing.T, c *collector, typ game.MessageType) string {
	t.Helper()
	for _, m := range c.snapshotMessages() {
		if m.Type == typ {
			return string(m.Payload)
		}
	}
	t.Fatalf("no %s arrived", typ)
	return ""
}

func TestEnqueueWithChainOwnerSeesDeclarationOnly(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	enqueueChainAttack(t, player, f.attackerID, f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
	if !awaitCount(pc, game.MsgTypeActionEnqueued, 1, 2*time.Second) {
		t.Fatalf("owner: no action_enqueued; errors: %v", errorCodes(t, pc))
	}
	awaitChainCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)

	raw := payloadOf(t, pc, game.MsgTypeActionEnqueued)
	var ack game.ActionEnqueuedPayload
	if err := json.Unmarshal([]byte(raw), &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Chain == nil || len(ack.Chain.Tests) != 1 || len(ack.Chain.Steps) != 2 {
		t.Fatalf("owner: action_enqueued chain = %s, want the declaration (2 steps, 1 test)", raw)
	}
	for _, leak := range []string{"total", "dice", "margin", "breaks", "outcome", "bonus", "passed"} {
		if strings.Contains(raw, `"`+leak+`"`) {
			t.Errorf("owner: action_enqueued leaks %q before the chain happened: %s", leak, raw)
		}
	}
	if n := pc.count(game.MsgTypeActionChainUpdated); n != 0 {
		t.Fatalf("owner: got %d action_chain_updated before the chain happened, want 0", n)
	}
	if n := bc.count(game.MsgTypeActionChainUpdated); n != 0 {
		t.Fatalf("bystander: got %d action_chain_updated, want 0", n)
	}

	// Reconexão: a fila própria traz a mesma declaração, e nenhuma corrente acontecida.
	player.Close() //nolint:errcheck
	late := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer late.Close()   //nolint:errcheck
	readMessage(t, late) // room_state
	lc := collectFrom(late)
	if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("owner: no match_full_state on reconnect")
	}
	fullRaw := payloadOf(t, lc, game.MsgTypeMatchFullState)
	var full game.MatchFullStatePayload
	if err := json.Unmarshal([]byte(fullRaw), &full); err != nil {
		t.Fatal(err)
	}
	if full.OwnQueue == nil || len(*full.OwnQueue) != 1 || (*full.OwnQueue)[0].Chain == nil ||
		len((*full.OwnQueue)[0].Chain.Tests) != 1 {
		t.Fatalf("owner: ownQueue without the declared chain: %+v", full.OwnQueue)
	}
	if full.Chains == nil || len(full.Chains) != 0 {
		t.Fatalf("owner: chains = %+v, want [] (nothing happened)", full.Chains)
	}
	for _, leak := range []string{`"outcome"`, `"breaks"`, `"margin"`} {
		if strings.Contains(fullRaw, leak) {
			t.Errorf("owner: match_full_state leaks %s before the chain happened", leak)
		}
	}
}

func TestMasterGetsChainUpdatedOnEnqueue(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	enqueueChainAttack(t, player, f.attackerID, f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
	awaitChainCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)

	m := lastChainUpdate(t, "master", mc)
	if m.TurnID != nil || m.Chain.Happened || m.Chain.ActorID != f.attackerID || m.Chain.Origin != "action" {
		t.Fatalf("master: chain = %+v, want the queued, not happened chain of the attacker", m)
	}
	if len(m.Chain.Tests) != 1 || m.Chain.Tests[0].Outcome == nil || m.Chain.Effect == nil {
		t.Fatalf("master: chain without the predicted result: %+v", m.Chain)
	}
	if got := []string{m.Chain.Steps[0].Kind, m.Chain.Steps[1].Kind}; !slices.Equal(got, []string{"test", "attack"}) {
		t.Fatalf("master: steps = %v, want the default order [test attack]", got)
	}

	t.Run("an invalid chain is refused with skill_test_invalid", func(t *testing.T) {
		enqueueChainAttack(t, player, f.attackerID, f.victimID, map[string]any{
			"tests": chainTests("Acrobatics"),
			"chain": []map[string]any{{"kind": "attack"}},
		})
		awaitSkillTestError(t, "owner", pc, "skill_test_invalid")
	})
}

// openWithChain põe na fila o ataque do atacante com os testes pedidos, espera a previsão do
// mestre e devolve a última.
func openChainSetup(t *testing.T, f *combatFixture, player *websocket.Conn, mc *collector, extra map[string]any) chainMsg {
	t.Helper()
	enqueueChainAttack(t, player, f.attackerID, f.victimID, extra)
	awaitChainCount(t, "master", mc, 1)
	return lastChainUpdate(t, "master", mc)
}

func openNext(t *testing.T, master *websocket.Conn, mc *collector) {
	t.Helper()
	n := mc.count(game.MsgTypeTurnOpened)
	sendWS(t, master, "open_next_action", map[string]any{})
	if !awaitCount(mc, game.MsgTypeTurnOpened, n+1, 2*time.Second) {
		t.Fatalf("master: the turn never opened; errors: %v", errorCodes(t, mc))
	}
}

func TestChainHappensOnOpenPlayersSeeIt(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics", "Vision")})
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	awaitChainCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)

	own := lastChainUpdate(t, "owner", pc)
	if !own.Chain.Happened || own.TurnID == nil || len(own.Chain.Tests) != 2 {
		t.Fatalf("owner: chain = %+v, want the happened chain with both tests", own)
	}
	if own.Chain.Effect != nil {
		t.Fatalf("owner: got the master-only effect: %+v", own.Chain.Effect)
	}
	if own.Chain.Tests[0].Total == nil {
		t.Fatalf("owner: the Acrobatics test has no total after it happened: %+v", own.Chain.Tests[0])
	}
	by := lastChainUpdate(t, "bystander", bc)
	if len(by.Chain.Tests) != 1 || by.Chain.Tests[0].Subject.Skill != "Acrobatics" {
		t.Fatalf("bystander: tests = %+v, want only the public Acrobatics (Vision is the owner's)", by.Chain.Tests)
	}
	// Os passos só levam os testes que o leitor lê (spec §4.3): a Visão é só do dono.
	if len(by.Chain.Steps) != 2 || by.Chain.Steps[0].Kind != "test" || *by.Chain.Steps[0].TestID != by.Chain.Tests[0].ID || by.Chain.Steps[1].Kind != "attack" {
		t.Fatalf("bystander: steps = %+v, want [test(Acrobatics), attack]", by.Chain.Steps)
	}
	if len(own.Chain.Steps) != 3 {
		t.Fatalf("owner: steps = %+v, want all three steps (he reads both tests)", own.Chain.Steps)
	}
	if m := lastChainUpdate(t, "master", mc); !m.Chain.Happened || m.TurnID == nil {
		t.Fatalf("master: chain after open = %+v, want happened in the open turn", m)
	}
}

func TestChainSkillEditKeepsPublicChoiceAndReaders(t *testing.T) {
	for _, skill := range []string{"Vision", "Hearing"} {
		t.Run(skill, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
			m, p, b, mc, pc, bc := f.connectNoBoard(t)
			defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
			h := hiddenTable{f, m, p, b, mc, pc, bc}
			h.openNPCAttack(t)
			actor := h.f.npcID
			hidden := h.hide(t, actor, map[string]any{"mode": "players", "playerIds": []uuid.UUID{h.f.playerUUID}})
			sendWS(t, h.master, "add_chain_test", map[string]any{
				"actionId": lastTurnOpened(t, h.mc).ActionID, "position": 0,
				"subject": map[string]any{"skill": "Acrobatics"}, "public": true,
			})
			awaitChainCount(t, "reader", h.pc, 1)
			before := lastChainUpdate(t, "reader", h.pc).Chain.Tests
			if len(before) != 1 || before[0].Subject.Skill != "Acrobatics" {
				t.Fatalf("original reader got %+v, want Acrobatics", before)
			}
			id := before[0].ID

			// O outro jogador passa a enxergar o NPC entre a inclusão e a troca de perícia.
			sendWS(t, h.master, "edit_status_effect", map[string]any{
				"statusEffectId": hidden, "visibility": map[string]any{"mode": "public"},
			})
			awaitStatusCount(t, "newcomer", h.bc, 1)
			assertKinds(t, "newcomer", lastStatusUpdateFor(t, h.bc, actor).StatusEffects, "hidden")
			sendWS(t, h.master, "edit_chain_test", map[string]any{
				"testId": id, "subject": map[string]any{"skill": skill},
			})
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			if got := lastChainUpdate(t, "master", h.mc).Chain.Tests; len(got) != 1 || !got[0].Public || got[0].Subject.Skill != skill {
				t.Errorf("master got %+v, want public %s", got, skill)
			}
			if got := lastChainUpdate(t, "reader", h.pc).Chain.Tests; len(got) != 1 || got[0].ID != id || got[0].Subject.Skill != skill {
				t.Errorf("original reader got %+v, want the same test with %s", got, skill)
			}
			for _, u := range chainUpdates(t, h.bc) {
				if len(u.Chain.Tests) != 0 {
					t.Errorf("newcomer received tests: %+v", u.Chain.Tests)
				}
			}
		})
	}
}

func TestSecretChainTestReachesNoPlayer(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	secret := skilltest.DisplaySecret
	f.editChainTest(t, m.Chain.Tests[0].ID, matchsession.ChainTestEdit{Display: &secret})
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	awaitChainCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)

	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		got := lastChainUpdate(t, who, c)
		if len(got.Chain.Tests) != 0 {
			t.Errorf("%s: got the secret test: %+v", who, got.Chain.Tests)
		}
		// Secreto: nem o passo do teste chega (o jogador nem sabe que houve teste, spec §4.3).
		if len(got.Chain.Steps) != 1 || got.Chain.Steps[0].Kind != "attack" {
			t.Errorf("%s: steps = %+v, want only the attack step", who, got.Chain.Steps)
		}
	}
	if got := lastChainUpdate(t, "master", mc); len(got.Chain.Tests) != 1 {
		t.Fatalf("master: tests = %+v, want the secret test", got.Chain.Tests)
	}
}

// O bônus de uma CD oculta superada aparece; a falta de uma que falhou, não.
func TestChainPlayerGetsTheBonusOfAPassedHiddenTest(t *testing.T) {
	for _, margin := range []int{5, -5} {
		t.Run(fmt.Sprint(margin), func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			master, player, blind, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck

			m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics", "Vision")})
			chatBarrier(t, master, mc, pc, bc)
			f.setMargin(t, m, margin)
			hidden := skilltest.DisplayHidden
			for _, tt := range m.Chain.Tests {
				f.editChainTest(t, tt.ID, matchsession.ChainTestEdit{Display: &hidden})
			}
			openNext(t, master, mc)
			awaitChainCount(t, "owner", pc, 1)
			chatBarrier(t, master, mc, pc, bc)

			tests := lastChainUpdate(t, "owner", pc).Chain.Tests
			if len(tests) != 2 || tests[0].Total == nil {
				t.Fatalf("owner: tests = %+v, want both, the first with its total", tests)
			}
			if bonus, shown := tests[1].Bonus, margin > 0; (bonus != nil) != shown || (tests[1].Total != nil) != shown || (shown && *bonus != margin) {
				t.Errorf("owner: second test = %+v, want bonus and total shown = %v", tests[1], shown)
			}
			mas := lastChainUpdate(t, "master", mc).Chain.Tests
			if mas[1].Bonus == nil || *mas[1].Bonus != margin || mas[0].Breaks == nil {
				t.Fatalf("master: tests = %+v, want bonus %d on the second and breaks on the first", mas, margin)
			}
		})
	}
}

func TestChainAfterRollTestShowsBonusAndBreaksToItsReader(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, 5)
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)

	for who, c := range map[string]*collector{"owner": pc, "master": mc} {
		got := lastChainUpdate(t, who, c)
		tt := got.Chain.Tests[0]
		if tt.Bonus == nil || tt.Breaks == nil {
			t.Errorf("%s: afterRoll test read with its margin lacks bonus/breaks: %+v", who, tt)
		}
	}
}

func TestBrokenChainBeforeMoveDoesNotMovePiece(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.seedStatusBoard(t, statusNPCBehindWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{
		"tests": chainTests("Acrobatics"),
		"chain": []map[string]any{{"kind": "test", "test": 0}, {"kind": "move"}, {"kind": "attack"}},
		"move":  map[string]any{"category": string(enum.Dash), "position": [3]int{15, 4, 0}},
	})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	nMoved := mc.count(game.MsgTypePieceMoved)
	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)

	if n := mc.count(game.MsgTypePieceMoved); n != nMoved {
		t.Fatalf("master: got %d piece_moved after opening a chain that fell before the move, want none", n-nMoved)
	}
	got := lastChainUpdate(t, "master", mc)
	if got.Chain.Effect == nil || !got.Chain.Effect.MoveSkipped || !got.Chain.Effect.Skipped {
		t.Fatalf("master: effect = %+v, want the move and the attack skipped", got.Chain.Effect)
	}

	// O movimento não aconteceu: o histórico não pode guardar quem o viu.
	turnID := *got.TurnID
	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	f.awaitPersistedTurn(t, turnID)
	found := false
	for _, d := range f.roundRepo.closeData() {
		if d.Turn.GetID() != turnID {
			continue
		}
		found = true
		if len(d.MoveViews) != 0 {
			t.Fatalf("move views recorded for a move the chain skipped: %v", d.MoveViews)
		}
	}
	if !found {
		t.Fatalf("turn %s never reached PersistTurnClose", turnID)
	}
}

func TestBrokenChainAppliesOpenGuardOnOpen(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	start := len(mc.snapshotMessages())
	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, 1, 2*time.Second) {
		t.Fatal("master: no resolution_updated")
	}
	chatBarrier(t, master, mc, pc, bc)

	var order []game.MessageType
	var guard bool
	for _, msg := range mc.snapshotMessages()[start:] {
		switch msg.Type {
		case game.MsgTypeTurnOpened, game.MsgTypeActionChainUpdated, game.MsgTypeResolutionUpdate:
			order = append(order, msg.Type)
		case game.MsgTypeStatusEffectsUpdated:
			var p game.StatusEffectsUpdatedPayload
			if err := json.Unmarshal(msg.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.CharacterID == f.attackerID && slices.ContainsFunc(p.StatusEffects, func(e game.StatusEffectPayload) bool { return e.Kind == "openGuard" }) {
				guard = true
				order = append(order, msg.Type)
			}
		}
	}
	want := []game.MessageType{
		game.MsgTypeTurnOpened, game.MsgTypeActionChainUpdated,
		game.MsgTypeStatusEffectsUpdated, game.MsgTypeResolutionUpdate,
	}
	if !guard {
		t.Fatalf("master: the attacker never got the open guard; order %v", order)
	}
	if !slices.Equal(order[:min(len(order), 4)], want) {
		t.Fatalf("master: order after open = %v, want %v", order, want)
	}
	if got := lastChainUpdate(t, "owner", pc); !isTrue(got.Chain.Tests[0].Breaks) {
		t.Fatalf("owner: the test does not say it broke: %+v", got.Chain.Tests[0])
	}
}

func TestChainPersistedWithTurnClose(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics", "Vision")})
	openNext(t, master, mc)
	sendWS(t, master, "close_turn", map[string]any{"confirm": true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatalf("master: the turn never closed; errors: %v", errorCodes(t, mc))
	}
	chatBarrier(t, master, mc, pc, bc)

	closes := f.roundRepo.closeData()
	if len(closes) != 1 {
		t.Fatalf("got %d PersistTurnClose, want 1", len(closes))
	}
	chains := closes[0].Chains
	if len(chains) != 1 || chains[0].ActionID != m.ActionID || len(chains[0].Tests) != 2 {
		t.Fatalf("persisted chains = %+v, want the action's chain with its two tests", chains)
	}
	viewers := func(ck *skilltest.Check) []uuid.UUID {
		var out []uuid.UUID
		for _, v := range ck.Viewers {
			out = append(out, v.PlayerID)
		}
		return out
	}
	acro, vision := chains[0].Tests[0], chains[0].Tests[1]
	if v := viewers(acro); !slices.Contains(v, f.playerUUID) || !slices.Contains(v, f.bystanderUUID) {
		t.Errorf("Acrobatics viewers = %v, want the owner and the bystander", v)
	}
	if v := viewers(vision); !slices.Equal(v, []uuid.UUID{f.playerUUID}) {
		t.Errorf("Vision viewers = %v, want only the owner", v)
	}
	if n := len(f.session.Chains()); n != 0 {
		t.Fatalf("the session still holds %d chain(s) after the close was written", n)
	}
}

func TestFullStateCarriesChains(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer player.Close() //nolint:errcheck

	enqueueChainAttack(t, player, f.attackerID, f.victimID, map[string]any{"tests": chainTests("Acrobatics")})
	awaitChainCount(t, "master", mc, 1)
	enqueueChainAttack(t, player, f.victimID, f.attackerID, map[string]any{"tests": chainTests("Acrobatics")})
	awaitChainCount(t, "master", mc, 2)
	openNext(t, master, mc)
	awaitChainCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)

	full := func(t *testing.T, conn *websocket.Conn, who string, id uuid.UUID) game.MatchFullStatePayload {
		t.Helper()
		conn.Close() //nolint:errcheck
		late := connectWS(t, f.server.URL, id, f.matchUUID)
		t.Cleanup(func() { late.Close() }) //nolint:errcheck
		readMessage(t, late)               // room_state
		lc := collectFrom(late)
		if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
			t.Fatalf("%s: no match_full_state on reconnect", who)
		}
		var p game.MatchFullStatePayload
		if err := json.Unmarshal([]byte(payloadOf(t, lc, game.MsgTypeMatchFullState)), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	b := full(t, blind, "bystander", f.bystanderUUID)
	if len(b.Chains) != 1 || !b.Chains[0].Chain.Happened || b.Chains[0].TurnID == nil {
		t.Fatalf("bystander: chains = %+v, want only the happened one", b.Chains)
	}
	mst := full(t, master, "master", f.masterUUID)
	if len(mst.Chains) != 2 {
		t.Fatalf("master: chains = %+v, want the open turn's and the queued one", mst.Chains)
	}
	var inTurn int
	for _, c := range mst.Chains {
		if c.TurnID != nil {
			inTurn++
		}
	}
	if inTurn != 1 {
		t.Fatalf("master: %d chain(s) in the open turn, want 1", inTurn)
	}
}

// TestStatusApplyOnHappenedChainAnnouncesGuard: um status aplicado ao ator depois de a corrente
// acontecer a anda de novo (rederiveForStatus); se ela passa a cair, a Guarda aberta entra e a
// sala a anuncia (TakeChainHappening drenado depois do comando).
func TestStatusApplyOnHappenedChainAnnouncesGuard(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -9)
	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)
	if got := lastChainUpdate(t, "master", mc); isTrue(got.Chain.Tests[0].Breaks) {
		t.Fatalf("master: the chain broke at -9: %+v", got.Chain.Tests[0])
	}

	nChain := mc.count(game.MsgTypeActionChainUpdated)
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.attackerID.String()},
		"kind":         "weakened", "aptitude": "physical",
		"params": map[string]any{"penalty": 3},
	})
	awaitChainCount(t, "master", mc, nChain+1)
	chatBarrier(t, master, mc, pc, bc)

	var guard bool
	for _, u := range statusUpdates(t, mc) {
		if u.CharacterID == f.attackerID && slices.ContainsFunc(u.StatusEffects, func(e game.StatusEffectPayload) bool { return e.Kind == "openGuard" }) {
			guard = true
		}
	}
	if !guard {
		t.Fatal("master: the open guard the chain put after the status never reached the master")
	}
	if got := lastChainUpdate(t, "master", mc); !isTrue(got.Chain.Tests[0].Breaks) {
		t.Fatalf("master: the chain does not say it broke after the penalty: %+v", got.Chain.Tests[0])
	}
	if got := lastChainUpdate(t, "owner", pc); !isTrue(got.Chain.Tests[0].Breaks) {
		t.Fatalf("owner: the chain does not say it broke after the penalty: %+v", got.Chain.Tests[0])
	}
}

// advancingClock é um relógio que anda 1 ms a cada leitura: o relógio fixo dos outros testes
// escondia que a sessão carimba o teste e a sala dá os leitores em leituras diferentes.
func advancingClock() func() time.Time {
	var mu sync.Mutex
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		at = at.Add(time.Millisecond)
		return at
	}
}

func TestChainReadersSeeTheirTestsInHistoryWithAnAdvancingClock(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.ChainTestsUC = appmatch.NewChainTestsUC()
		d.Now = advancingClock()
	}))
	f.setRollSource(faceSource(3))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics", "Vision")})
	chatBarrier(t, master, mc, pc, bc)
	// Acrobacia derruba: Visão fica pulada e precisa do instante dela também.
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	sendWS(t, master, "close_turn", map[string]any{"confirm": true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatalf("master: the turn never closed; errors: %v", errorCodes(t, mc))
	}
	chatBarrier(t, master, mc, pc, bc)

	closes := f.roundRepo.closeData()
	if len(closes) != 1 || len(closes[0].Chains) != 1 {
		t.Fatalf("persisted closes = %+v, want one chain", closes)
	}
	ch := closes[0].Chains[0]
	acro, vision := ch.Tests[0], ch.Tests[1]
	if vision.State != skilltest.StateSkipped {
		t.Fatalf("Vision state = %s, want skipped", vision.State)
	}
	for _, ck := range ch.Tests {
		if ck.ResolvedAt == nil {
			t.Fatalf("test %s has no ResolvedAt (history would fall back to now)", ck.Subject.Skill)
		}
	}
	if !skilltest.SeesInHistory(acro, f.playerUUID) || !skilltest.SeesInHistory(acro, f.bystanderUUID) {
		t.Errorf("Acrobatics: owner/bystander do not see it in history; viewers %+v resolvedAt %v", acro.Viewers, acro.ResolvedAt)
	}
	if !skilltest.SeesInHistory(vision, f.playerUUID) {
		t.Errorf("Vision (skipped): owner does not see it in history; viewers %+v resolvedAt %v", vision.Viewers, vision.ResolvedAt)
	}
	proj, ok := skilltest.ProjectChainFor(&ch, skilltest.ChainReader{
		Player: f.playerUUID, Perceives: true, History: true,
		Owns: func(c uuid.UUID) bool { return c == f.attackerID },
	})
	if !ok || len(proj.Tests) != 2 {
		t.Fatalf("owner's history projection = %+v (ok %v), want both tests", proj, ok)
	}
}

// TestOwnQueueKeepsTheDeclarationAsSent: antes de a corrente acontecer o dono só tem a
// declaração como a mandou; uma mudança do mestre na fila não aparece no match_full_state dele.
func TestOwnQueueKeepsTheDeclarationAsSent(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	tests := chainTests("Acrobatics", "Charge")
	tests[1]["chargePoints"] = 5
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": tests})
	sendWS(t, master, "edit_chain_test", map[string]any{
		"testId": m.Chain.Tests[0].ID, "subject": map[string]any{"skill": "Vision"},
	})
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)

	player.Close() //nolint:errcheck
	late := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer late.Close()   //nolint:errcheck
	readMessage(t, late) // room_state
	lc := collectFrom(late)
	if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("owner: no match_full_state on reconnect")
	}
	var full game.MatchFullStatePayload
	if err := json.Unmarshal([]byte(payloadOf(t, lc, game.MsgTypeMatchFullState)), &full); err != nil {
		t.Fatal(err)
	}
	if full.OwnQueue == nil || len(*full.OwnQueue) != 1 || (*full.OwnQueue)[0].Chain == nil {
		t.Fatalf("owner: ownQueue without the declared chain: %+v", full.OwnQueue)
	}
	raw, _ := json.Marshal((*full.OwnQueue)[0].Chain)
	if !strings.Contains(string(raw), `"chargePoints":5`) || strings.Contains(string(raw), `"strikeSpeed"`) || !strings.Contains(string(raw), "Acrobatics") || strings.Contains(string(raw), "Vision") {
		t.Fatalf("owner: declared chain = %s, want Acrobatics as he sent it (the master's Vision is not his)", raw)
	}
}

// TestSkippedMoveLeavesThePlayersOpenedAction: o movimento que a corrente pulou na abertura não
// vai ao jogador (turn_opened e openTurn do match_full_state); o mestre fica com move e effect.
// Vale o valor da abertura: a marca do mestre que desfaz a queda depois não devolve o move (a
// peça nunca andou, §17.3d).
func TestSkippedMoveLeavesThePlayersOpenedAction(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.seedStatusBoard(t, statusNPCBehindWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{
		"tests": chainTests("Acrobatics"),
		"chain": []map[string]any{{"kind": "test", "test": 0}, {"kind": "move"}, {"kind": "attack"}},
		"move":  map[string]any{"category": string(enum.Dash), "position": [3]int{15, 4, 0}},
	})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)

	if got := unmarshalTurnOpened(t, mc); got.Action.Move == nil {
		t.Fatal("master: turn_opened lost the move (he keeps it with the effect)")
	}
	if got := unmarshalTurnOpened(t, pc); got.Action.Move != nil {
		t.Fatalf("owner: turn_opened carries the move the chain skipped: %+v", got.Action.Move)
	}

	// O mestre desliga a queda depois: o movimento continua fora para o jogador.
	no := matchsession.BreaksNo
	f.editChainTest(t, m.Chain.Tests[0].ID, matchsession.ChainTestEdit{Breaks: &no})
	chatBarrier(t, master, mc, pc, bc)

	player.Close() //nolint:errcheck
	late := connectWS(t, f.server.URL, f.playerUUID, f.matchUUID)
	defer late.Close()   //nolint:errcheck
	readMessage(t, late) // room_state
	lc := collectFrom(late)
	if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("owner: no match_full_state on reconnect")
	}
	var full game.MatchFullStatePayload
	if err := json.Unmarshal([]byte(payloadOf(t, lc, game.MsgTypeMatchFullState)), &full); err != nil {
		t.Fatal(err)
	}
	if full.OpenTurn == nil || full.OpenTurn.Action.Move != nil {
		t.Fatalf("owner: openTurn after reconnect = %+v, want no move (skipped at the opening)", full.OpenTurn)
	}
}

func TestChargedStrikeDeclaration(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	tests := chainTests("Vision", "Charge")
	tests[1]["chargePoints"] = 5
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": tests})
	chatBarrier(t, master, mc, pc, bc)
	raw := payloadOf(t, pc, game.MsgTypeActionEnqueued)
	if !strings.Contains(raw, `"chargePoints":5`) || strings.Contains(raw, `"chargeBonus"`) ||
		strings.Contains(raw, `"chargeShortfall"`) || strings.Contains(raw, `"strikeSpeed"`) {
		t.Fatalf("unexpected charge declaration: %s", raw)
	}
	if m.Chain.Tests[1].ChargePoints != 5 || m.Chain.Tests[1].ChargeBonus == nil || m.Chain.Tests[0].ChargePoints != 0 {
		t.Fatalf("incorrect charge preview: %+v", m.Chain.Tests)
	}
}

func TestChargedStrikeAddedByMaster(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	enqueueChainAttack(t, player, f.attackerID, f.victimID, nil)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("attack not queued")
	}
	id := lastActionQueuedID(t, mc)
	openNext(t, master, mc)
	sendWS(t, master, "add_chain_test", map[string]any{
		"actionId": id, "position": 0, "subject": map[string]any{"skill": "Charge"}, "chargePoints": 5, "displayMode": "hidden",
	})
	awaitChainCount(t, "master", mc, 1)
	added := lastChainUpdate(t, "master", mc).Chain.Tests[0]
	if added.ChargePoints != 5 || added.ChargeBonus == nil {
		t.Fatalf("missing charge added by master: %+v", added)
	}
	awaitChainCount(t, "owner", pc, 1)
	got := lastChainUpdate(t, "owner", pc).Chain.Tests[0]
	if got.ChargePoints != 0 || got.ChargeBonus != nil || got.ChargeShortfall != nil || got.StrikeSpeed != nil {
		t.Fatalf("unexpected hidden charge: %+v", got)
	}
}

func TestChargedStrikeRejectsPointEdit(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 5}}})
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "chargePoints": 6})
	awaitSkillTestError(t, "master", mc, "skill_test_invalid")
}

type chargedStrikeRolls struct{ count atomic.Int32 }

func (r *chargedStrikeRolls) RollDie(d enum.DieSides) int {
	r.count.Add(1)
	return faceSource(3).RollDie(d)
}

func TestPhase4TurnCloseChargedStrikeFailure(t *testing.T) {
	for _, verb := range []string{"close_turn", "open_next_action", "pull_action"} {
		t.Run(verb, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			rolls := new(chargedStrikeRolls)
			f.setRollSource(rolls)
			master, player, blind, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
			m := openChainSetup(t, f, player, mc, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 10}}})
			check := m.Chain.Tests[0]
			if check.Outcome == nil {
				t.Fatalf("no preview: %+v", check)
			}
			sendWS(t, master, "edit_chain_test", map[string]any{"testId": check.ID, "modifier": 10 - check.Outcome.Total, "public": true})
			awaitChainCount(t, "master", mc, 2)
			openNext(t, master, mc)
			awaitChainCount(t, "master", mc, 3)
			awaitChainCount(t, "owner", pc, 1)
			awaitChainCount(t, "observer", bc, 1)
			chatBarrier(t, master, mc, pc, bc)
			effect := lastChainUpdate(t, "master", mc).Chain.Effect
			if !hasOpenGuard(t, mc, f.attackerID) || effect == nil || effect.Skipped || len(lastResolutionUpdated(t, mc).Targets) != 1 {
				t.Fatal("severe failure must open guard and keep the strike")
			}
			for who, c := range map[string]*collector{"master": mc, "owner": pc, "observer": bc} {
				got := lastChainUpdate(t, who, c).Chain.Tests[0]
				if got.ChargePoints != 10 || got.ChargeShortfall == nil || *got.ChargeShortfall != 10 || got.ChargeBonus == nil || *got.ChargeBonus != 0 || got.StrikeSpeed == nil || isTrue(got.Breaks) {
					t.Fatalf("%s incorrect charge: %+v", who, got)
				}
			}
			var body any = struct{}{}
			switch verb {
			case "close_turn":
				before := rolls.count.Load()
				full := reconnectMatchFullState(t, f, player, f.playerUUID)
				if rolls.count.Load() != before || len(full.Chains) != 1 || !full.Chains[0].Chain.Happened || len(full.Chains[0].Chain.Tests) != 1 {
					t.Fatal("reconnect rerolled or lost the charged strike")
				}
				got := full.Chains[0].Chain.Tests[0].(map[string]any)
				if got["chargePoints"] != float64(10) || got["chargeShortfall"] != float64(10) || got["chargeBonus"] != float64(0) || got["strikeSpeed"] == nil {
					t.Fatalf("wrong charge on reconnect: %+v", got)
				}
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
			if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) || !awaitSettled(mc, 2*time.Second) {
				t.Fatalf("turn not closed: %v", errorCodes(t, mc))
			}
			f.awaitPersisted(t)
			writes := f.roundRepo.closeData()
			if len(writes) != 1 || len(writes[0].Chains) != 1 || len(writes[0].Chains[0].Tests) != 1 || writes[0].Chains[0].Tests[0].ChargeShortfall != 10 {
				t.Fatal("charge not persisted exactly once")
			}
		})
	}
}

func TestChargedStrikeSpeedUpdate(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.setRollSource(faceSource(4))
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 5}}})
	speed := *m.Chain.Tests[0].StrikeSpeed
	edit := func(mod int) {
		sendWS(t, master, "edit_action", map[string]any{"actionId": m.ActionID, "conditions": []map[string]any{{"field": "speed", "modifier": mod}}})
	}
	edit(5)
	awaitChainCount(t, "master", mc, 2)
	if got := lastChainUpdate(t, "master", mc).Chain.Tests[0].StrikeSpeed; got == nil || *got != speed+5 || pc.count(game.MsgTypeActionChainUpdated) != 0 {
		t.Fatal("queued speed edit must reach only master")
	}
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	edit(8)
	awaitChainCount(t, "owner", pc, 2)
	if got := lastChainUpdate(t, "owner", pc).Chain.Tests[0].StrikeSpeed; got == nil || *got != speed+8 {
		t.Fatal("owner did not receive new strike speed")
	}
}

func TestOwnQueueKeepsRemovedChargeOnReconnect(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 8}}})
	sendWS(t, master, "remove_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID})
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)
	if len(lastChainUpdate(t, "master", mc).Chain.Tests) != 0 {
		t.Fatal("master still sees the charge")
	}
	var ack game.ActionEnqueuedPayload
	if err := json.Unmarshal([]byte(payloadOf(t, pc, game.MsgTypeActionEnqueued)), &ack); err != nil {
		t.Fatal(err)
	}
	full := reconnectMatchFullState(t, f, player, f.playerUUID)
	if full.OwnQueue == nil || len(*full.OwnQueue) != 1 || ack.Chain == nil ||
		!reflect.DeepEqual((*full.OwnQueue)[0].Chain, ack.Chain) || len(full.Chains) != 0 {
		t.Fatalf("owner did not receive the original charge: queue %+v, chains %+v", full.OwnQueue, full.Chains)
	}
}

func TestOwnReactionKeepsDeclarationAfterTestReplacement(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	f.openAttackTurn(t, master, player, mc)
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: f.victimID, ReactToID: lastTurnOpened(t, mc).ActionID, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
		Tests: []game.ChainTestPayload{{Subject: skilltestwire.Subject{Skill: "Acrobatics"}}},
	})
	awaitChainCount(t, "master", mc, 1)
	m := lastChainUpdate(t, "master", mc)
	sendWS(t, master, "remove_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID})
	awaitChainCount(t, "master", mc, 2)
	sendWS(t, master, "add_chain_test", map[string]any{
		"actionId": m.ActionID, "subject": map[string]any{"skill": "Vision"}, "position": 0,
	})
	awaitChainCount(t, "master", mc, 3)
	chatBarrier(t, master, mc, pc, bc)
	if got := lastChainUpdate(t, "master", mc).Chain.Tests; len(got) != 1 || got[0].Subject.Skill != "Vision" {
		t.Fatalf("master sees %+v, want only Vision", got)
	}
	ack := lastReactionAttached(t, pc)
	full := reconnectMatchFullState(t, f, player, f.playerUUID)
	if len(full.OwnReactions) != 1 || ack.Chain == nil || !reflect.DeepEqual(full.OwnReactions[0].Chain, ack.Chain) || len(full.Chains) != 0 {
		t.Fatalf("owner did not receive the original reaction: %+v, chains %+v", full.OwnReactions, full.Chains)
	}
}

func TestChainGuardEditAfterMoveKeepsPiece(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.seedStatusBoard(t, statusNPCBehindWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{
		"tests": chainTests("Acrobatics"),
		"move":  map[string]any{"category": string(enum.Dash), "position": [3]int{15, 4, 0}},
	})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	moves := mc.count(game.MsgTypePieceMoved)
	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)
	if !hasOpenGuard(t, mc, f.attackerID) || mc.count(game.MsgTypePieceMoved) != moves+1 {
		t.Fatal("expected a move followed by a body break")
	}

	// O mestre traz a queda para antes do movimento e troca a perícia sem mudar a CD.
	id := m.Chain.Tests[0].ID
	sendWS(t, master, "reorder_chain", map[string]any{"actionId": m.ActionID, "order": []map[string]any{
		{"kind": "test", "testId": id}, {"kind": "move"}, {"kind": "attack"},
	}})
	awaitChainCount(t, "master", mc, 3)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": id, "subject": map[string]any{"skill": "Vision"}})
	awaitChainCount(t, "master", mc, 4)
	chatBarrier(t, master, mc, pc, bc)
	got := lastChainUpdate(t, "master", mc)
	if got.Chain.Effect == nil || !got.Chain.Effect.MoveSkipped || !got.Chain.Effect.Skipped || hasOpenGuard(t, mc, f.attackerID) || mc.count(game.MsgTypePieceMoved) != moves+1 {
		t.Fatalf("expected a perception break with no guard or further movement, got %+v", got.Chain.Effect)
	}

	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	f.awaitPersistedTurn(t, *got.TurnID)
	for _, d := range f.roundRepo.closeData() {
		if d.Turn.GetID() != *got.TurnID || d.Board == nil {
			continue
		}
		for _, p := range d.Board.Pieces {
			if p.ID == attackerPieceID {
				if p.Coord.Slot != (mapentity.SquareCoord{Kind: "square", Col: 15, Row: 4}) {
					t.Fatalf("saved attacker at %+v, want (15, 4)", p.Coord)
				}
				return
			}
		}
	}
	t.Fatal("attacker missing from the saved board")
}

// A peça fica na origem. Na retomada e na liquidação, nenhum jogador recebe
// sequer a categoria do movimento pulado, mesmo que a corrente já seja outra.
func TestSkippedMoveSurvivesChainChanges(t *testing.T) {
	for _, edit := range []string{"disable break", "remove last test", "replace chain"} {
		t.Run(edit, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			rolls := new(chargedStrikeRolls)
			f.setRollSource(rolls)
			f.seedStatusBoard(t, statusNPCBehindWall)
			master, owner, other, mc, pc, bc := f.connectTable(t)
			defer master.Close() //nolint:errcheck
			defer owner.Close()  //nolint:errcheck
			defer other.Close()  //nolint:errcheck
			from, to := [3]int{14, 4, 0}, [3]int{15, 4, 0}
			m := openChainSetup(t, f, owner, mc, map[string]any{
				"tests": chainTests("Acrobatics"),
				"chain": []map[string]any{{"kind": "test", "test": 0}, {"kind": "move"}, {"kind": "attack"}},
				"move":  map[string]any{"category": string(enum.Dash), "position": to},
			})
			if len(m.Chain.Tests) != 1 || m.Chain.Tests[0].Outcome == nil {
				t.Fatalf("missing Acrobatics preview: %+v", m.Chain.Tests)
			}
			acro := m.Chain.Tests[0]
			sendWS(t, master, "edit_chain_test", map[string]any{
				"testId": acro.ID, "difficulty": map[string]any{"value": acro.Outcome.Total + 10},
			})
			awaitChainCount(t, "master", mc, 2)
			openNext(t, master, mc)
			awaitChainCount(t, "master", mc, 3)
			chatBarrier(t, master, mc, pc, bc)
			if e := lastChainUpdate(t, "master", mc).Chain.Effect; e == nil || !e.MoveSkipped {
				t.Fatalf("expected skipped move, got %+v", e)
			}
			opened := lastTurnOpened(t, mc)
			checkDash := func(who string, raw json.RawMessage) {
				t.Helper()
				move := rawMoveAt(t, raw, "action", "move")
				assertMoveShape(t, who, move, moveShape{true, true}, from, to)
				if string(move["category"]) != `"Dash"` {
					t.Errorf("%s: expected Dash, got %s", who, move["category"])
				}
			}
			checkDash("master", findMessage(t, mc.snapshotMessages(), game.MsgTypeTurnOpened).Payload)
			for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
				checkSkippedAction(t, who, findMessage(t, c.snapshotMessages(), game.MsgTypeTurnOpened).Payload, m.ActionID)
			}

			before := rolls.count.Load()
			if edit == "disable break" {
				sendWS(t, master, "edit_chain_test", map[string]any{"testId": acro.ID, "breaks": "no"})
			} else {
				sendWS(t, master, "remove_chain_test", map[string]any{"testId": acro.ID})
			}
			awaitChainCount(t, "master", mc, 4)
			if edit == "replace chain" {
				sendWS(t, master, "add_chain_test", map[string]any{
					"actionId": m.ActionID, "subject": map[string]any{"skill": "Vision"}, "position": 0,
				})
				awaitChainCount(t, "master", mc, 5)
				before = rolls.count.Load() // Visão é um teste novo.
			}
			chatBarrier(t, master, mc, pc, bc)
			for who, c := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
				if c.count(game.MsgTypePieceMoved) != 0 {
					t.Fatalf("%s: skipped move relayed before reconnect", who)
				}
			}
			owner, pc, _, _ = f.reconnectSight(t, owner, f.playerUUID)
			_, bc, _, _ = f.reconnectSight(t, other, f.bystanderUUID)
			master, mc, _, _ = f.reconnectSight(t, master, f.masterUUID)
			if rolls.count.Load() != before {
				t.Fatal("editing or reconnecting rolled dice again")
			}
			checkDash("master", rawLast(t, "master", mc, game.MsgTypeMatchFullState)["openTurn"])
			for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
				checkSkippedAction(t, who, rawLast(t, who, c, game.MsgTypeMatchFullState)["openTurn"], m.ActionID)
			}
			if edit == "remove last test" {
				checkEscapeAfterSkippedMove(t, f, owner, master, mc, pc, bc, m.ActionID)
			}
			checkSkippedMoveClose(t, f, master, mc, pc, bc, opened.TurnID, from, to)

			// A mesma declaração de movimento no turno seguinte anda e chega a todos.
			f.enqueueDash(t, owner, from, to)
			if !pc.await(game.MsgTypeActionEnqueued, 2*time.Second) {
				t.Fatalf("next dash not queued: %v", errorCodes(t, pc))
			}
			openNext(t, master, mc)
			chatBarrier(t, master, mc, pc, bc)
			for who, c := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
				if c.count(game.MsgTypePieceMoved) != 1 {
					t.Fatalf("%s: next turn did not move exactly once", who)
				}
				checkDash(who, findMessage(t, c.snapshotMessages(), game.MsgTypeTurnOpened).Payload)
			}
			sendWS(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
			if !awaitCount(mc, game.MsgTypeTurnClosed, 2, 2*time.Second) {
				t.Fatal("next turn did not close")
			}
		})
	}
}

func checkSkippedAction(t *testing.T, who string, raw json.RawMessage, id uuid.UUID) {
	t.Helper()
	if string(rawMoveAt(t, raw)["actionId"]) != mustJSON(id) {
		t.Fatalf("%s: expected open action %s, got %s", who, id, raw)
	}
	if move, ok := rawMoveAt(t, raw, "action")["move"]; ok {
		t.Errorf("%s: skipped move on the wire: %s", who, move)
	}
}

// O movimento da fuga pertence à reação, mesmo quando a ação pulou o seu.
// A fuga falha sem pouso, portanto a peça também não anda no fechamento.
func checkEscapeAfterSkippedMove(t *testing.T, f *combatFixture, owner, master *websocket.Conn, mc, pc, bc *collector, id uuid.UUID) {
	t.Helper()
	to := [3]int{17, 4, 0}
	reaction := f.attachDashEscape(t, owner, mc, id, [3]int{18, 4, 0}, to)
	f.setEscapeReading(t, master, mc, reaction, false, false)
	sendWS(t, master, "open_reaction", game.OpenReactionPayload{ReactionID: reaction})
	chatBarrier(t, master, mc, pc, bc)
	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		_, _, _, raw := reactionOpenedTo(t, who, c)
		assertMoveShape(t, who, rawMoveAt(t, raw, "move"), moveShape{position: true}, [3]int{}, to)
	}
}

func checkSkippedMoveClose(t *testing.T, f *combatFixture, master *websocket.Conn, mc, pc, bc *collector, turnID uuid.UUID, from, to [3]int) {
	t.Helper()
	closeTurnAndWait(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	for who, c := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
		raw := string(lastSettledRaw(t, who, c))
		if !strings.Contains(raw, `"turnId":"`+turnID.String()+`"`) || strings.Contains(raw, `"move":`) || c.count(game.MsgTypePieceMoved) != 0 {
			t.Errorf("%s: unexpected movement or settlement: %s", who, raw)
		}
	}
	saved := lastClose(t, f)
	move := saved.Turn.GetAction().Move
	if move == nil || move.From == nil || *move.From != from || move.Position != to || move.Category != enum.Dash || len(saved.MoveViews) != 0 {
		t.Fatalf("history lost declaration or recorded viewers: %+v, %v", move, saved.MoveViews)
	}
	if saved.Board == nil || !slices.ContainsFunc(saved.Board.Pieces, func(p mapentity.Piece) bool {
		return p.ID == attackerPieceID && p.Coord.Slot == (mapentity.SquareCoord{Kind: "square", Col: from[0], Row: from[1]})
	}) {
		t.Fatal("piece did not stay at the origin")
	}
}

func TestChainAutoFailOnlyNamesVisibleCause(t *testing.T) {
	for _, tc := range []struct{ audience, want string }{
		{"owner", `[]`}, {"public", `["sense"]`},
	} {
		t.Run(tc.audience, func(t *testing.T) {
			f := newSkillTestFixture(t, &fakeSkillTestStore{}, &fakeStatusEffectStore{})
			m, p, b, mc, pc, bc := f.connectNoBoard(t)
			defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
			h := hiddenTable{f, m, p, b, mc, pc, bc}
			h.nullifySense(t, f.attackerID, "vision", "public")
			cause := h.nullifySense(t, f.attackerID, "hearing", tc.audience)
			h.openPCAttackOnNPC(t)
			sendWS(t, m, "add_chain_test", map[string]any{
				"actionId": lastTurnOpened(t, mc).ActionID, "position": 0,
				"subject": map[string]any{"skill": "Hearing"}, "public": true,
			})
			awaitChainCount(t, "master", mc, 1)
			id := lastChainUpdate(t, "master", mc).Chain.Tests[0].ID
			for who, reader := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
				awaitChainCount(t, who, reader, 1)
				want := `["sense"]`
				if who == "bystander" {
					want = tc.want
				}
				assertHearingFailure(t, who, rawLast(t, who, reader, game.MsgTypeActionChainUpdated)["chain"], id, cause, want)
			}
			full := reconnectMatchFullState(t, f, b, f.bystanderUUID)
			if len(full.Chains) != 1 {
				t.Fatalf("bystander lost the open chain: %+v", full.Chains)
			}
			assertHearingFailure(t, "bystander on reconnect", full.Chains[0].Chain, id, cause, tc.want)
		})
	}
}
