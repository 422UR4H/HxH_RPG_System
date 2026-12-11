package game_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/google/uuid"
)

// Os comandos do mestre sobre a corrente (Tarefa 8): edit_chain_test, remove_chain_test,
// add_chain_test e reorder_chain, pelo fio, com o que cada um anuncia e grava.

func hasOpenGuard(t *testing.T, c *collector, charID uuid.UUID) bool {
	t.Helper()
	guard := false
	for _, u := range statusUpdates(t, c) {
		if u.CharacterID == charID {
			guard = slices.ContainsFunc(u.StatusEffects, func(e game.StatusEffectPayload) bool { return e.Kind == "openGuard" })
		}
	}
	return guard
}

func TestPlayerCannotEditChain(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	id := m.Chain.Tests[0].ID
	n := pc.count(game.MsgTypeError)
	cmds := map[string]map[string]any{
		"edit_chain_test":   {"testId": id, "breaks": "yes"},
		"remove_chain_test": {"testId": id},
		"add_chain_test":    {"actionId": m.ActionID, "subject": map[string]any{"skill": "Vision"}, "position": 0},
		"reorder_chain":     {"actionId": m.ActionID, "order": []map[string]any{{"kind": "attack"}}},
	}
	i := 0
	for typ, payload := range cmds {
		i++
		sendWS(t, player, typ, payload)
		if !awaitCount(pc, game.MsgTypeError, n+i, 2*time.Second) {
			t.Fatalf("player: no error for %s", typ)
		}
		got := lastError(t, pc)
		if got.Code != "forbidden" || got.Message != "Só o mestre mexe na corrente." {
			t.Fatalf("player: %s error = %+v, want forbidden with the master-only sentence", typ, got)
		}
	}
	chatBarrier(t, master, mc, pc, bc)
	if n := len(chainUpdates(t, mc)); n != 1 {
		t.Fatalf("master: got %d action_chain_updated, want only the enqueue one (nothing changed)", n)
	}
	if len(f.session.Chain(m.ActionID).Tests) != 1 {
		t.Fatal("the player changed the chain")
	}
}

func TestEditChainTestGivesDifficultyUpdatesResolution(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, 1, 2*time.Second) {
		t.Fatal("master: no resolution_updated on open")
	}
	chatBarrier(t, master, mc, pc, bc)
	opened := lastChainUpdate(t, "master", mc)
	if opened.Chain.Tests[0].Outcome == nil {
		t.Fatalf("master: no predicted outcome: %+v", opened.Chain.Tests[0])
	}
	nChain, nRes := mc.count(game.MsgTypeActionChainUpdated), mc.count(game.MsgTypeResolutionUpdate)

	// Uma CD muito acima do total: a margem passa de -10 e a corrente cai.
	cd := opened.Chain.Tests[0].Outcome.Total + 30
	sendWS(t, master, "edit_chain_test", map[string]any{
		"testId": m.Chain.Tests[0].ID, "difficulty": map[string]any{"value": cd},
	})
	awaitChainCount(t, "master", mc, nChain+1)
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, nRes+1, 2*time.Second) {
		t.Fatal("master: no resolution_updated after the edit")
	}
	chatBarrier(t, master, mc, pc, bc)

	got := lastChainUpdate(t, "master", mc)
	if !isTrue(got.Chain.Tests[0].Breaks) || got.Chain.Effect == nil || !got.Chain.Effect.Skipped {
		t.Fatalf("master: chain after the CD = %+v, want it broken, attack skipped", got.Chain)
	}
	if own := lastChainUpdate(t, "owner", pc); !isTrue(own.Chain.Tests[0].Breaks) {
		t.Fatalf("owner: the chain does not say it broke: %+v", own.Chain.Tests[0])
	}
	if !hasOpenGuard(t, mc, f.attackerID) {
		t.Fatal("master: the broken chain did not put the open guard")
	}
	// A CD nova não re-rolou nada: o total é o mesmo.
	if got.Chain.Tests[0].Outcome.Total != opened.Chain.Tests[0].Outcome.Total {
		t.Fatalf("total changed from %d to %d: the dice must not fall again",
			opened.Chain.Tests[0].Outcome.Total, got.Chain.Tests[0].Outcome.Total)
	}

	t.Run("a bad payload and an unknown test are refused", func(t *testing.T) {
		sendWS(t, master, "edit_chain_test", map[string]any{"testId": uuid.New(), "breaks": "yes"})
		awaitSkillTestError(t, "master", mc, "skill_test_not_found")
		n := mc.count(game.MsgTypeError)
		sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "displayMode": "explicit"})
		if !awaitCount(mc, game.MsgTypeError, n+1, 2*time.Second) || lastError(t, mc).Code != "skill_test_invalid" {
			t.Fatalf("master: explicit display not refused with skill_test_invalid: %v", errorCodes(t, mc))
		}
		sendWS(t, master, "edit_chain_test", map[string]any{"breaks": "yes"})
		if !awaitCount(mc, game.MsgTypeError, n+2, 2*time.Second) || lastError(t, mc).Code != "invalid_payload" {
			t.Fatalf("master: missing testId not refused with invalid_payload: %v", errorCodes(t, mc))
		}
	})
}

func TestAddChainTestOnOpenTurnRollsAndShows(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	// Uma ação sem corrente nenhuma; o teste nasce com o mestre, depois de aberta.
	enqueueChainAttack(t, player, f.attackerID, f.victimID, nil)
	if !awaitCount(pc, game.MsgTypeActionEnqueued, 1, 2*time.Second) {
		t.Fatalf("owner: not enqueued; errors: %v", errorCodes(t, pc))
	}
	if !awaitCount(mc, game.MsgTypeActionQueued, 1, 2*time.Second) {
		t.Fatal("master: no action_queued")
	}
	chatBarrier(t, master, mc, pc, bc)
	actionID := f.session.PendingActions()[0].GetID()

	t.Run("before the turn opens it is refused", func(t *testing.T) {
		sendWS(t, master, "add_chain_test", map[string]any{
			"actionId": actionID, "subject": map[string]any{"skill": "Acrobatics"}, "position": 0,
		})
		awaitSkillTestError(t, "master", mc, "skill_test_invalid")
	})

	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	nOwn, nBy, nMaster := len(chainUpdates(t, pc)), len(chainUpdates(t, bc)), len(chainUpdates(t, mc))
	sendWS(t, master, "add_chain_test", map[string]any{
		"actionId": actionID, "subject": map[string]any{"skill": "Acrobatics"}, "position": 0,
		"difficulty": map[string]any{"value": 1},
	})
	awaitChainCount(t, "master", mc, nMaster+1)
	awaitChainCount(t, "owner", pc, nOwn+1)
	awaitChainCount(t, "bystander", bc, nBy+1)
	chatBarrier(t, master, mc, pc, bc)

	for who, c := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
		got := lastChainUpdate(t, who, c)
		rolled := got.Chain.Tests[0].Total != nil || got.Chain.Tests[0].Outcome != nil // jogador: total; mestre: outcome
		if len(got.Chain.Tests) != 1 || !rolled || got.Chain.Tests[0].State != "rolled" {
			t.Fatalf("%s: chain tests = %+v, want the added test already rolled", who, got.Chain.Tests)
		}
		if got.Chain.Steps[0].Kind != "test" {
			t.Fatalf("%s: steps = %+v, want the test first", who, got.Chain.Steps)
		}
	}
}

func TestRemoveOnlyTestDeniesQueuedAction(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	// Ação só de teste: nenhum movimento nem ataque.
	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID.String(),
		"speed":   map[string]any{"bar": 0, "rollCheck": map[string]any{"skillName": "Legerity"}},
		"tests":   chainTests("Acrobatics"),
	})
	if !awaitCount(pc, game.MsgTypeActionEnqueued, 1, 2*time.Second) {
		t.Fatalf("owner: the test-only action was not enqueued; errors: %v", errorCodes(t, pc))
	}
	awaitChainCount(t, "master", mc, 1)
	m := lastChainUpdate(t, "master", mc)
	if len(f.session.PendingActions()) != 1 {
		t.Fatalf("queue = %d actions, want 1", len(f.session.PendingActions()))
	}

	sendWS(t, master, "remove_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID})
	if !awaitCount(mc, game.MsgTypeActionCancelled, 1, 2*time.Second) {
		t.Fatalf("master: no action_cancelled; errors: %v", errorCodes(t, mc))
	}
	if !awaitCount(pc, game.MsgTypeActionCancelled, 1, 2*time.Second) {
		t.Fatal("owner: no action_cancelled")
	}
	chatBarrier(t, master, mc, pc, bc)
	var p game.ActionCancelledPayload
	if err := json.Unmarshal([]byte(payloadOf(t, mc, game.MsgTypeActionCancelled)), &p); err != nil || p.ActionID != m.ActionID {
		t.Fatalf("master: action_cancelled = %+v (%v), want the denied action", p, err)
	}
	if n := bc.count(game.MsgTypeActionCancelled); n != 0 {
		t.Fatalf("bystander: got %d action_cancelled, want 0 (the queue is secret)", n)
	}
	if len(f.session.PendingActions()) != 0 || f.session.Chain(m.ActionID) != nil {
		t.Fatal("the denied action or its chain is still in the session")
	}
	// Fora de turno: gravada na hora, como um cancelamento do mestre.
	recs := f.cancelled.await(t, 1, 2*time.Second)
	if len(recs) != 1 || recs[0].UUID != m.ActionID || recs[0].CancelledBy != f.masterUUID {
		t.Fatalf("cancelled_actions = %+v, want the denied action cancelled by the master", recs)
	}
}

// A ação só de teste negada é gravada como negada (denied), sem causa de status, e o aviso ao
// mestre e ao dono leva denied: true.
func TestDeniedActionRecordedAsDenied(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendWS(t, player, "enqueue_action", map[string]any{
		"actorId": f.attackerID.String(),
		"speed":   map[string]any{"bar": 0, "rollCheck": map[string]any{"skillName": "Legerity"}},
		"tests":   chainTests("Acrobatics"),
	})
	if !awaitCount(pc, game.MsgTypeActionEnqueued, 1, 2*time.Second) {
		t.Fatalf("owner: the action was not enqueued; errors: %v", errorCodes(t, pc))
	}
	awaitChainCount(t, "master", mc, 1)
	m := lastChainUpdate(t, "master", mc)
	sendWS(t, master, "remove_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID})
	if !awaitCount(mc, game.MsgTypeActionCancelled, 1, 2*time.Second) || !awaitCount(pc, game.MsgTypeActionCancelled, 1, 2*time.Second) {
		t.Fatal("master or owner got no action_cancelled")
	}
	chatBarrier(t, master, mc, pc, bc)
	for who, c := range map[string]*collector{"master": mc, "owner": pc} {
		var p game.ActionCancelledPayload
		if err := json.Unmarshal([]byte(payloadOf(t, c, game.MsgTypeActionCancelled)), &p); err != nil || !p.Denied || p.ByStatus || len(p.BlockedBy) != 0 {
			t.Fatalf("%s: action_cancelled = %+v (%v), want denied and not by status", who, p, err)
		}
	}
	recs := f.cancelled.await(t, 1, 2*time.Second)
	if len(recs) != 1 || !recs[0].Denied || recs[0].Blocked != nil || recs[0].CancelledBy != f.masterUUID {
		t.Fatalf("cancelled_actions = %+v, want one record: denied, no status cause, by the master", recs)
	}
}

func TestReorderChainAfterOpen(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics", "Vision")})
	t0, t1 := m.Chain.Tests[0].ID, m.Chain.Tests[1].ID
	order := []map[string]any{{"kind": "attack"}, {"kind": "test", "testId": t1}, {"kind": "test", "testId": t0}}

	// Antes de abrir não reordena.
	sendWS(t, master, "reorder_chain", map[string]any{"actionId": m.ActionID, "order": order})
	awaitSkillTestError(t, "master", mc, "skill_test_invalid")

	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)
	nMaster, nOwn := len(chainUpdates(t, mc)), len(chainUpdates(t, pc))
	nRes := mc.count(game.MsgTypeResolutionUpdate)

	sendWS(t, master, "reorder_chain", map[string]any{"actionId": m.ActionID, "order": order})
	awaitChainCount(t, "master", mc, nMaster+1)
	awaitChainCount(t, "owner", pc, nOwn+1)
	if !awaitCount(mc, game.MsgTypeResolutionUpdate, nRes+1, 2*time.Second) {
		t.Fatal("master: no resolution_updated after the reorder")
	}
	chatBarrier(t, master, mc, pc, bc)
	for who, c := range map[string]*collector{"master": mc, "owner": pc} {
		got := lastChainUpdate(t, who, c)
		kinds := []string{got.Chain.Steps[0].Kind, got.Chain.Steps[1].Kind, got.Chain.Steps[2].Kind}
		if !slices.Equal(kinds, []string{"attack", "test", "test"}) || *got.Chain.Steps[1].TestID != t1 {
			t.Fatalf("%s: steps = %+v, want [attack, test(Vision), test(Acrobatics)]", who, got.Chain.Steps)
		}
	}

	t.Run("an order that does not match is refused", func(t *testing.T) {
		n := mc.count(game.MsgTypeError)
		sendWS(t, master, "reorder_chain", map[string]any{"actionId": m.ActionID, "order": order[:2]})
		if !awaitCount(mc, game.MsgTypeError, n+1, 2*time.Second) || lastError(t, mc).Code != "skill_test_invalid" {
			t.Fatalf("master: short order not refused with skill_test_invalid: %v", errorCodes(t, mc))
		}
	})
}

// TestUnmarkBreaksSameTurnErasesGuard: a corrente quebrada na abertura põe a Guarda aberta; o
// mestre desliga a marca no mesmo turno aberto e a Guarda sai; no fechamento nada da Guarda é
// gravado (a mesma regra de um efeito aplicado e removido no mesmo turno).
func TestUnmarkBreaksSameTurnErasesGuard(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	awaitChainCount(t, "master", mc, 2)
	chatBarrier(t, master, mc, pc, bc)
	if !hasOpenGuard(t, mc, f.attackerID) {
		t.Fatal("master: the broken chain did not put the open guard")
	}
	turnID := *lastChainUpdate(t, "master", mc).TurnID

	nChain := mc.count(game.MsgTypeActionChainUpdated)
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "breaks": "no"})
	awaitChainCount(t, "master", mc, nChain+1)
	chatBarrier(t, master, mc, pc, bc)
	if hasOpenGuard(t, mc, f.attackerID) {
		t.Fatal("master: the open guard stayed after the mark was turned off")
	}
	if isTrue(lastChainUpdate(t, "master", mc).Chain.Tests[0].Breaks) {
		t.Fatal("master: the test still says it breaks")
	}

	sendWS(t, master, "close_turn", map[string]any{"confirm": true})
	f.awaitPersistedTurn(t, turnID)
	for _, d := range f.roundRepo.closeData() {
		if d.Turn.GetID() != turnID {
			continue
		}
		for _, w := range d.StatusEffects {
			if w.Effect.Kind == "openGuard" {
				t.Fatalf("the close recorded the guard that was applied and removed in the same turn: %+v", w)
			}
		}
		return
	}
	t.Fatalf("turn %s never reached PersistTurnClose", turnID)
}

// testIDs são os ids dos testes de um action_chain_updated.
func testIDs(m chainMsg) []uuid.UUID {
	var out []uuid.UUID
	for _, tt := range m.Chain.Tests {
		out = append(out, tt.ID)
	}
	return out
}

// TestRemoveChainTestUpdatesPlayersWhoReadIt: quem lia o teste tirado recebe a corrente sem ele,
// e continua vendo o que ainda lê; quem lia só o tirado recebe tests: [].
func TestRemoveChainTestUpdatesPlayersWhoReadIt(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics", "Vision")})
	acro, vision := m.Chain.Tests[0].ID, m.Chain.Tests[1].ID
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	awaitChainCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)
	nOwn, nBy := len(chainUpdates(t, pc)), len(chainUpdates(t, bc))

	sendWS(t, master, "remove_chain_test", map[string]any{"testId": acro})
	awaitChainCount(t, "owner", pc, nOwn+1)
	awaitChainCount(t, "bystander", bc, nBy+1)
	chatBarrier(t, master, mc, pc, bc)

	own := lastChainUpdate(t, "owner", pc)
	if ids := testIDs(own); !slices.Equal(ids, []uuid.UUID{vision}) {
		t.Fatalf("owner: tests after the removal = %v, want only Vision %s", ids, vision)
	}
	by := lastChainUpdate(t, "bystander", bc)
	if len(by.Chain.Tests) != 0 {
		t.Fatalf("bystander: tests = %+v, want [] (the Acrobatics he read is gone, Vision was never his)", by.Chain.Tests)
	}
	// Ele ainda percebe o ator: fica o passo do ataque; o da Visão nunca foi dele (spec §4.3).
	if len(by.Chain.Steps) != 1 || by.Chain.Steps[0].Kind != "attack" {
		t.Fatalf("bystander: steps = %+v, want only the attack step (he still perceives the actor)", by.Chain.Steps)
	}
}

// TestRemoveLastChainTestSendsGoneToPlayers: a corrente sai da sessão; quem a lia recebe a forma
// "sumiu": tests: [] e steps: [].
func TestRemoveLastChainTestSendsGoneToPlayers(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	awaitChainCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)
	nOwn, nBy, nMaster := len(chainUpdates(t, pc)), len(chainUpdates(t, bc)), len(chainUpdates(t, mc))

	sendWS(t, master, "remove_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID})
	awaitChainCount(t, "master", mc, nMaster+1)
	awaitChainCount(t, "owner", pc, nOwn+1)
	awaitChainCount(t, "bystander", bc, nBy+1)
	chatBarrier(t, master, mc, pc, bc)

	if f.session.Chain(m.ActionID) != nil {
		t.Fatal("the chain is still in the session")
	}
	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		got := lastChainUpdate(t, who, c)
		if len(got.Chain.Tests) != 0 || len(got.Chain.Steps) != 0 || got.ActionID != m.ActionID {
			t.Fatalf("%s: got %+v, want the gone form (tests [] and steps [])", who, got)
		}
	}
	if got := lastChainUpdate(t, "master", mc); len(got.Chain.Tests) != 0 {
		t.Fatalf("master: tests = %+v, want []", got.Chain.Tests)
	}
}

// TestRemoveBrokenChainTestSendsGoneAndDropsGuard: a corrente quebrada perde o único teste; a
// Guarda que ela pôs sai com ele, a corrente sai da sessão e quem a lia recebe a forma "sumiu".
func TestRemoveBrokenChainTestSendsGoneAndDropsGuard(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -10)
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	awaitChainCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)
	if !hasOpenGuard(t, mc, f.attackerID) {
		t.Fatal("master: the broken chain did not put the open guard")
	}
	nOwn, nBy := len(chainUpdates(t, pc)), len(chainUpdates(t, bc))

	sendWS(t, master, "remove_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID})
	awaitChainCount(t, "owner", pc, nOwn+1)
	awaitChainCount(t, "bystander", bc, nBy+1)
	chatBarrier(t, master, mc, pc, bc)

	if hasOpenGuard(t, mc, f.attackerID) {
		t.Fatal("master: the guard stayed after the broken test was removed")
	}
	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		got := lastChainUpdate(t, who, c)
		if len(got.Chain.Tests) != 0 || len(got.Chain.Steps) != 0 {
			t.Fatalf("%s: got %+v, want the gone form", who, got.Chain)
		}
	}
}

// TestEditHidingLastReadableTestUpdatesReaders: o mestre torna secreto o único teste que o
// jogador lia; ele recebe a corrente sem o teste (tests: []), sem vazar nada dele.
func TestEditHidingLastReadableTestUpdatesReaders(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	openNext(t, master, mc)
	awaitChainCount(t, "owner", pc, 1)
	awaitChainCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)
	nOwn, nBy := len(chainUpdates(t, pc)), len(chainUpdates(t, bc))

	sendWS(t, master, "edit_chain_test", map[string]any{"testId": m.Chain.Tests[0].ID, "displayMode": "secret"})
	awaitChainCount(t, "owner", pc, nOwn+1)
	awaitChainCount(t, "bystander", bc, nBy+1)
	chatBarrier(t, master, mc, pc, bc)
	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		if got := lastChainUpdate(t, who, c); len(got.Chain.Tests) != 0 {
			t.Fatalf("%s: tests = %+v, want [] after the test turned secret", who, got.Chain.Tests)
		}
	}
}

// TestSeatedChainTestFollowsTheDeclaredReaction: o teste que o mestre pôs na reação sentada não
// se perde quando o alvo declara a reação dele: o mestre recebe a corrente da reação nova com o
// teste e a da sentada vazia (a forma "sumida").
func TestSeatedChainTestFollowsTheDeclaredReaction(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	enqueueChainAttack(t, player, f.attackerID, f.victimID, nil)
	if !awaitCount(mc, game.MsgTypeActionQueued, 1, 2*time.Second) {
		t.Fatalf("master: the attack never queued; errors: %v", errorCodes(t, mc))
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	var actionID, seatedID uuid.UUID
	f.inRoomLock(t, func() {
		turn := f.session.GetActiveRound().CurrentTurn()
		actionID = turn.ActionRef().GetID()
		if seated := turn.SeatedFor(f.victimID); seated != nil {
			seatedID = seated.GetID()
		}
	})
	if seatedID == uuid.Nil {
		t.Fatal("no seated default reaction for the victim")
	}

	n := len(chainUpdates(t, mc))
	sendWS(t, master, "add_chain_test", map[string]any{
		"actionId": seatedID, "subject": map[string]any{"skill": "Vision"}, "position": 0,
	})
	awaitChainCount(t, "master", mc, n+1)
	added := lastChainUpdate(t, "master", mc)
	if added.ActionID != seatedID || len(added.Chain.Tests) != 1 {
		t.Fatalf("master: chain after add = %+v, want the seated reaction's test", added)
	}
	testID := added.Chain.Tests[0].ID

	n = len(chainUpdates(t, mc))
	sword := "Sword"
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: f.victimID, ReactToID: actionID, ReactionKind: "repel",
		Repel: &game.RepelPayload{Weapon: &sword},
	})
	if !pc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatalf("the reactor never got reaction_attached; errors: %v", errorCodes(t, pc))
	}
	reactionID := lastReactionAttached(t, pc).ReactionID
	awaitChainCount(t, "master", mc, n+2)
	chatBarrier(t, master, mc, pc, bc)

	var gone, carried bool
	for _, u := range chainUpdates(t, mc)[n:] {
		switch u.ActionID {
		case seatedID:
			gone = len(u.Chain.Tests) == 0
		case reactionID:
			carried = len(u.Chain.Tests) == 1 && u.Chain.Tests[0].ID == testID
		}
	}
	if !gone || !carried {
		t.Fatalf("master: updates after the declaration = %+v, want the seated chain emptied and the test on %s", chainUpdates(t, mc)[n:], reactionID)
	}
	var carriedInSession bool
	f.inRoomLock(t, func() {
		c := f.session.Chain(reactionID)
		carriedInSession = c != nil && c.Test(testID) != nil
	})
	if !carriedInSession {
		t.Fatal("session: the declared reaction's chain lacks the master's test")
	}
}
