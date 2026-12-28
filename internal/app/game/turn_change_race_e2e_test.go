package game_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Comandos de goroutines diferentes (o mestre, um jogador, o tick do tempo real) que se cruzam
// numa troca de turno: a última leitura de uma corrente fica por último na tela, e o que
// aconteceu num turno é gravado nele.

// slowRoundRepo segura o próximo PersistTurnClose até soltarem.
type slowRoundRepo struct {
	*mockRoundRepoHandler
	mu      sync.Mutex
	hold    chan struct{}
	entered chan struct{}
}

func (s *slowRoundRepo) arm() (entered chan struct{}, release func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := make(chan struct{})
	s.hold, s.entered = h, make(chan struct{}, 1)
	return s.entered, func() { close(h) }
}

func (s *slowRoundRepo) PersistTurnClose(ctx context.Context, d appmatch.TurnCloseData) error {
	s.mu.Lock()
	h, e := s.hold, s.entered
	s.hold = nil
	s.mu.Unlock()
	if h != nil {
		e <- struct{}{}
		<-h
	}
	return s.mockRoundRepoHandler.PersistTurnClose(ctx, d)
}

func slowCloseFixture(t *testing.T, extra ...combatOpt) (*combatFixture, *slowRoundRepo) {
	slow := &slowRoundRepo{}
	opts := append([]combatOpt{withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.ChainTestsUC = appmatch.NewChainTestsUC()
		slow.mockRoundRepoHandler = d.RoundRepo.(*mockRoundRepoHandler)
		d.RoundRepo = slow
	})}, extra...)
	f := newCombatFixture(t, opts...)
	f.setRollSource(faceSource(3))
	return f, slow
}

// O mestre abre a ação 2 enquanto o banco grava o turno 1; nesse intervalo um jogador rola um
// teste e a falha derruba a corrente recém-aberta.
func TestChainUpdate_ALateOneNeverReplacesANewer(t *testing.T) {
	f, slow := slowCloseFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	f.enqueueAttackAt(t, master, f.npcID, f.victimID)
	if !awaitCount(mc, game.MsgTypeActionQueued, 1, 2*time.Second) {
		t.Fatal("queue")
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	f.setMargin(t, m, -9)
	req := skillRequest(999, f.attackerID)
	req["failure"] = map[string]any{"statuses": []map[string]any{{"kind": "weakened", "aptitude": "physical", "params": map[string]any{"penalty": 3}}}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)

	entered, release := slow.arm()
	before := pc.count(game.MsgTypeActionChainUpdated)
	sendWS(t, master, "open_next_action", struct{}{})
	<-entered
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitChainCount(t, "owner", pc, before+1)
	chatBarrier(t, player, mc, pc, bc)
	release()
	awaitCount(mc, game.MsgTypeTurnOpened, 2, 2*time.Second)
	chatBarrier(t, master, mc, pc, bc)

	var truth bool
	f.inRoomLock(t, func() {
		c := f.session.Chain(uuid.MustParse(m.ActionID.String()))
		truth = c.Tests[0].Breaks
	})
	for who, c := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
		var seq []bool
		for _, u := range chainUpdates(t, c) {
			if u.Chain.Happened {
				seq = append(seq, isTrue(u.Chain.Tests[0].Breaks))
			}
		}
		if len(seq) > 0 && seq[len(seq)-1] != truth {
			t.Errorf("%s ended with the older reading", who)
		}
	}
}

// A falha de um teste que o jogador rola quebra a corrente do turno aberto. O mestre puxa a
// próxima ação antes de o comando do jogador acabar: a Guarda é do turno em que ela entrou.
func TestOpenGuard_FromARolledTestIsWrittenInItsTurn(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
	chatBarrier(t, master, mc, pc, bc)
	f.setMargin(t, m, -9)
	openNext(t, master, mc)
	t1 := lastTurnOpened(t, mc).TurnID
	chatBarrier(t, master, mc, pc, bc)
	n := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttackAt(t, master, f.npcID, f.victimID)
	if !awaitCount(mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("no queue %v", errorCodes(t, mc))
	}
	next := lastActionQueuedID(t, mc)
	req := skillRequest(999, f.attackerID)
	req["failure"] = map[string]any{"statuses": []map[string]any{{"kind": "weakened", "aptitude": "physical", "params": map[string]any{"penalty": 3}}}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)
	r, _ := f.hub.GetRoom(f.matchUUID)
	unlock := r.PauseResolutionForTest()
	done := false
	defer func() {
		if !done {
			unlock()
		}
	}()
	b := mc.count(game.MsgTypeSkillTestBatchUpdated)
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitSkillTestCount(t, "master", mc, b+1)
	time.Sleep(50 * time.Millisecond)
	sendWS(t, master, "pull_action", game.PullActionPayload{ActionID: next})
	for end := time.Now().Add(3 * time.Second); ; {
		var cur uuid.UUID
		f.inRoomLock(t, func() { cur = f.session.CurrentTurnID() })
		if cur != t1 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("not pulled: %v", errorCodes(t, mc))
		}
		time.Sleep(2 * time.Millisecond)
	}
	unlock()
	done = true
	f.awaitPersistedTurn(t, t1)
	in1 := false
	for _, w := range lastCloseStatusOps(t, f) {
		in1 = in1 || w.Effect.Kind == "openGuard"
	}
	chatBarrier(t, player, mc, pc, bc)
	chatBarrier(t, master, mc, pc, bc)
	t2 := lastTurnOpened(t, mc).TurnID
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, t2)
	for _, w := range lastCloseStatusOps(t, f) {
		if w.Effect.Kind == "openGuard" {
			t.Errorf("the Guard of the first turn was written in the second")
		}
	}
	if !in1 {
		t.Errorf("the Guard was not written in the first turn")
	}
}

func chargedChainClockFixture(t *testing.T) *clockFixture {
	cf := newClockFixture(t, false, time.Hour, withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.ChainTestsUC = appmatch.NewChainTestsUC()
	}))
	cf.setRollSource(faceSource(3))
	return cf
}

// Golpe carregado com falta 10 por causa de um Debilitado que se recupera: o tempo real o tira, a
// falta cai para 7 e a Guarda sai. A mesa fica sabendo no próprio tick, e a saída é do turno 1.
func TestOpenGuard_RemovedByRealTimeIsToldAndWrittenInItsTurn(t *testing.T) {
	cf := chargedChainClockFixture(t)
	f := cf.combatFixture
	mc, pc := cf.connectCollectors(t)
	master, player := cf.masterConn, cf.playerConn
	applyAndWait(t, master, mc, map[string]any{
		"characterIds": []string{f.attackerID.String()}, "kind": "weakened", "aptitude": "physical",
		"params": map[string]any{"penalty": 3, "disadvantage": 0, "exit": "recovery", "points": 1},
	})
	m := openChainSetup(t, f, player, mc, map[string]any{"tests": []map[string]any{{"skill": "Charge", "chargePoints": 5}}})
	ck := m.Chain.Tests[0]
	sendWS(t, master, "edit_chain_test", map[string]any{"testId": ck.ID, "modifier": 5 - ck.Outcome.Total, "public": true})
	awaitChainCount(t, "master", mc, 2)
	openNext(t, master, mc)
	t1 := lastTurnOpened(t, mc).TurnID
	chatBarrier(t, master, mc, pc)
	if !hasOpenGuard(t, mc, f.attackerID) {
		t.Fatal("setup: no guard")
	}
	guardID := lastEffectID(t, mc, f.attackerID, "openGuard")
	n := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttackAt(t, master, f.npcID, f.victimID)
	if !awaitCount(mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("not queued: %v", errorCodes(t, mc))
	}
	sendWS(t, master, "play_clock", map[string]any{})
	awaitClockChanged(t, mc, 1)
	chatBarrier(t, master, mc, pc)

	chains := mc.count(game.MsgTypeActionChainUpdated)
	room, _ := f.hub.GetRoom(f.matchUUID)
	cf.now.advance(time.Second)
	room.ChargeRealTimeForTest()
	// Nenhum outro comando: só o tick pode ter avisado.
	awaitChainCount(t, "master", mc, chains+1)
	if got := *lastChainUpdate(t, "master", mc).Chain.Tests[0].ChargeShortfall; got != 7 {
		t.Errorf("shortfall on screen = %d, want 7", got)
	}

	sendWS(t, master, "open_next_action", struct{}{})
	f.awaitPersistedTurn(t, t1)
	if !awaitCount(mc, game.MsgTypeTurnOpened, 2, 2*time.Second) {
		t.Fatalf("not opened: %v", errorCodes(t, mc))
	}
	if hasOpenGuard(t, mc, f.attackerID) {
		t.Error("the master still sees the Guard the tick removed")
	}
	t2 := lastTurnOpened(t, mc).TurnID
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, t2)
	for _, w := range lastCloseStatusOps(t, f) {
		if w.Effect.ID == guardID {
			t.Error("the Guard of the first turn was written in the second")
		}
	}
}

// Entre a abertura e o anúncio dela, a gravação do turno anterior deixa outro comando entrar. O
// movimento é o que a corrente decidiu ao abrir: a peça anda mesmo se ela quebrar logo depois.
func TestOpenedMove_IsTheOneTheChainAllowedAtTheOpening(t *testing.T) {
	f, slow := slowCloseFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	f.enqueueAttackAt(t, master, f.npcID, f.victimID)
	if !awaitCount(mc, game.MsgTypeActionQueued, 1, 2*time.Second) {
		t.Fatalf("not queued: %v", errorCodes(t, mc))
	}
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	m := openChainSetup(t, f, player, mc, map[string]any{
		"tests": chainTests("Acrobatics"),
		"chain": []map[string]any{{"kind": "test", "test": 0}, {"kind": "move"}, {"kind": "attack"}},
		"move":  map[string]any{"category": string(enum.Dash), "position": [3]int{15, 4, 0}},
	})
	f.setMargin(t, m, -9)
	req := skillRequest(999, f.attackerID)
	req["failure"] = map[string]any{"statuses": []map[string]any{{"kind": "weakened", "aptitude": "physical", "params": map[string]any{"penalty": 3}}}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)

	entered, release := slow.arm()
	chains, moved := pc.count(game.MsgTypeActionChainUpdated), mc.count(game.MsgTypePieceMoved)
	sendWS(t, master, "open_next_action", struct{}{})
	<-entered
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitChainCount(t, "owner", pc, chains+1)
	chatBarrier(t, player, mc, pc, bc)
	release()
	if !awaitCount(mc, game.MsgTypeTurnOpened, 2, 2*time.Second) {
		t.Fatalf("not opened: %v", errorCodes(t, mc))
	}
	chatBarrier(t, master, mc, pc, bc)
	if mc.count(game.MsgTypePieceMoved) != moved+1 {
		t.Error("the piece did not make the move turn_opened announced")
	}
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, lastTurnOpened(t, mc).TurnID)
	closes := f.roundRepo.closeData()
	if last := closes[len(closes)-1]; len(last.MoveViews) == 0 {
		t.Error("the history lost who saw the move")
	}
}

// O que uma corrente fez e ninguém recolheu ainda é do turno que está fechando, nos três verbos.
func TestOpenGuard_StillPendingIsWrittenInTheTurnThatCloses(t *testing.T) {
	for _, verb := range []string{"close_turn", "open_next_action", "pull_action"} {
		t.Run(verb, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, nil)
			master, player, blind, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck
			m := openChainSetup(t, f, player, mc, map[string]any{"tests": chainTests("Acrobatics")})
			chatBarrier(t, master, mc, pc, bc)
			f.setMargin(t, m, -9)
			openNext(t, master, mc)
			t1 := lastTurnOpened(t, mc).TurnID
			f.enqueueAttackAt(t, master, f.npcID, f.victimID)
			if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
				t.Fatalf("not queued: %v", errorCodes(t, mc))
			}
			payload := map[string]any{}
			if verb == "pull_action" {
				payload["actionId"] = lastActionQueuedID(t, mc)
			}
			chatBarrier(t, master, mc, pc, bc)
			chatBarrier(t, player, mc, pc, bc)
			f.inRoomLock(t, func() {
				f.session.ReplaceStatusEffects(f.attackerID, []statuseffect.Effect{{
					ID: uuid.New(), CharacterID: f.attackerID, Kind: statuseffect.KindWeakened,
					Aptitude: statuseffect.AptitudePhysical, Params: statuseffect.Params{Penalty: 3},
				}})
				f.session.DropRefusedByStatusWithReactions(f.attackerID)
			})
			sendWS(t, master, verb, payload)
			f.awaitPersistedTurn(t, t1)
			found := false
			for _, w := range lastCloseStatusOps(t, f) {
				found = found || w.Effect.Kind == statuseffect.KindOpenGuard
			}
			if !found {
				t.Error("the Guard was not written in the turn it happened in")
			}
		})
	}
}

func TestReconnectWhileStealthIsOpening(t *testing.T) {
	for _, verb := range []string{"open_next_action", "pull_action"} {
		t.Run(verb, func(t *testing.T) {
			f, slow := slowCloseFixture(t)
			m, p, b, mc, pc, bc := f.connectNoBoard(t)
			defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
			h := hiddenTable{f, m, p, b, mc, pc, bc}
			h.openPCAttackOnNPC(t)
			intent := attemptPayload(f.npcID)
			intent["stealth"] = true
			sendWS(t, m, "enqueue_action", intent)
			if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
				t.Fatal(errorCodes(t, mc))
			}
			entered, unlock := slow.arm()
			release := sync.OnceFunc(unlock)
			defer release()
			sendWS(t, m, verb, game.PullActionPayload{ActionID: lastActionQueuedID(t, mc)})
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal(errorCodes(t, mc))
			}
			_ = b.Close()
			b = connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			bc = collectFrom(b)
			if !bc.await(game.MsgTypeMatchFullState, 2*time.Second) {
				t.Fatal("reconnect blocked on previous turn")
			}
			before := rawLast(t, "third", bc, game.MsgTypeMatchFullState)
			if v := before["openTurn"]; len(v) > 0 && string(v) != "null" {
				t.Errorf("premature opening in snapshot: %s", v)
			}
			release()
			if !bc.await(game.MsgTypeTurnOpened, 2*time.Second) {
				t.Fatal("missing opening")
			}
			assertReduced(t, "third", rawLast(t, "third", bc, game.MsgTypeTurnOpened), "actorId", "actionId", "action")
		})
	}
}

func TestChainReadersFollowStealthAtOpening(t *testing.T) {
	f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
	f.seedStatusBoard(t, statusNPCInSight)
	m, p, b, mc, pc, bc := f.connectTable(t)
	defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
	h := hiddenTable{f, m, p, b, mc, pc, bc}
	h.hide(t, f.attackerID, map[string]any{"mode": "public"})
	intent := attemptPayload(f.attackerID)
	intent["move"] = map[string]any{"category": "Shift", "position": [3]int{15, 4}}
	intent["tests"] = chainTests("Acrobatics")
	sendWS(t, p, "enqueue_action", intent)
	awaitChainCount(t, "master", mc, 1)
	f.setMargin(t, lastChainUpdate(t, "master", mc), 1)
	openNext(t, m, mc)
	chatBarrier(t, m, mc, pc, bc)
	assertReduced(t, "third", rawLast(t, "third", bc, game.MsgTypeTurnOpened), "actorId", "actionId", "action")
	if bc.count(game.MsgTypeActionChainUpdated) != 0 || pc.count(game.MsgTypeActionChainUpdated) == 0 {
		t.Fatalf("chain after stealth renewal: third %d, owner %d", bc.count(game.MsgTypeActionChainUpdated), pc.count(game.MsgTypeActionChainUpdated))
	}
}

// Duas conexões sucessivas do mestre podem ter comandos em andamento.
// Mesmo na nova conexão, fechar só pode gravar o turno depois da abertura.
func TestMasterReconnectCannotCloseBeforeOpeningStealth(t *testing.T) {
	f, _ := slowCloseFixture(t)
	m, p, b, mc, pc, bc := f.connectNoBoard(t)
	defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
	h := hiddenTable{f, m, p, b, mc, pc, bc}
	first := h.openPCAttackOnNPC(t)
	intent := attemptPayload(f.bystanderID)
	intent["stealth"] = true
	sendWS(t, b, "enqueue_action", intent)
	if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal(errorCodes(t, bc))
	}
	room, _ := f.hub.GetRoom(f.matchUUID)
	release := sync.OnceFunc(room.PauseResolutionForTest())
	defer release()
	sendWS(t, m, "open_next_action", struct{}{})
	f.awaitPersistedTurn(t, first)
	var second uuid.UUID
	f.inRoomLock(t, func() { second = f.session.CurrentTurnID() })
	if second == uuid.Nil || second == first {
		t.Fatal("missing second turn")
	}
	next := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer func() { _ = next.Close() }()
	c := collectFrom(next)
	if !c.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("master failed to reconnect")
	}
	sendWS(t, next, "close_turn", game.CloseTurnPayload{Confirm: true})
	// O turno anterior já foi gravado, mas a primeira conexão ainda deve
	// anunciar sua resolução e abrir o seguinte antes que a nova o feche.
	if c.await(game.MsgTypeTurnClosed, 150*time.Millisecond) {
		t.Error("second connection closed the turn before stealth was resolved")
	}
	release()
	f.awaitPersistedTurn(t, second)
	data := lastClose(t, f)
	if len(data.Observations) != 1 || data.Observations[0].ActorID != f.bystanderID ||
		data.Observations[0].TurnID != second || data.Observations[0].Kind != "stealth" {
		t.Errorf("lost stealth on reconnect: %+v", data.Observations)
	}
}

func TestMovingFromManualHiddenDefersRepliesUntilAmbush(t *testing.T) {
	f, slow := slowCloseFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	m, p, b, mc, pc, bc := f.connectTable(t)
	defer func() { _ = m.Close(); _ = p.Close(); _ = b.Close() }()
	h := hiddenTable{f, m, p, b, mc, pc, bc}
	h.hide(t, f.attackerID, nil)
	search := attemptPayload(f.npcID)
	search["search"] = "Hearing"
	sendWS(t, m, "enqueue_action", search)
	h.openNext(t)
	enqueueChainAttack(t, p, f.attackerID, f.victimID, map[string]any{
		"move": map[string]any{"category": "Shift", "position": [3]int{15, 4, 0}},
	})
	if !awaitCount(mc, game.MsgTypeActionQueued, 2, 2*time.Second) {
		t.Fatal(errorCodes(t, pc))
	}
	id := lastActionQueuedID(t, mc)
	entered, unlock := slow.arm()
	release := sync.OnceFunc(unlock)
	defer release()
	sendWS(t, m, "pull_action", game.PullActionPayload{ActionID: id})
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal(errorCodes(t, mc))
	}
	// O jogador já conhece o ID pela ficha que atacou. A eventual
	// Furtividade do deslocamento ainda não foi rolada para a outra ficha.
	sendWS(t, p, "attach_reaction", game.ActionPayload{ActorID: f.victimID, ReactToID: id, ReactionKind: "dodge", Dodge: &game.DodgePayload{}})
	chatBarrier(t, p, mc, pc, bc)
	if pc.count(game.MsgTypeReactionAttached) != 0 || errorCodesSince(t, pc, 0, "game_error") != 1 {
		t.Errorf("unexpected early reaction: %v", errorCodes(t, pc))
	}
	release()
	if !awaitCount(mc, game.MsgTypeTurnOpened, 2, 2*time.Second) {
		t.Fatal("attack did not open")
	}
	if o := lastOf[ambushReport](t, mc, game.MsgTypePerceptionUpdated); o.Kind != "ambush" || len(o.Readings) != 1 || o.Readings[0].Grade != "none" {
		t.Fatalf("expected an ambush after movement: %+v", o)
	}
}
