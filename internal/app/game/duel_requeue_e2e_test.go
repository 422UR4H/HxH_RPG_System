package game_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Os testes deste arquivo provam que o mestre vê as velocidades novas da fila quando as mecânicas
// do fluxo disputado (o bônus do repelir, a penalidade do aparar, a reserva da esquiva fechada)
// nascem, são gastas ou caem (dono e PO, 2026-12-19): a sala re-descreve a ação da fila num
// action_queued, como numa velocidade editada ou numa mudança de status.

// queuedSpeed é a actionSpeed derivada do action_queued mais recente da ação.
func queuedSpeed(t *testing.T, c *collector, actionID uuid.UUID) int {
	t.Helper()
	msgs := c.snapshotMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type != game.MsgTypeActionQueued {
			continue
		}
		var p game.ActionQueuedPayload
		if err := json.Unmarshal(msgs[i].Payload, &p); err != nil {
			t.Fatalf("unmarshal action_queued: %v", err)
		}
		if p.ActionID != actionID {
			continue
		}
		if p.Action.Speed.RollCheck.Result == nil {
			t.Fatalf("action_queued for %v has no derived actionSpeed", actionID)
		}
		return *p.Action.Speed.RollCheck.Result
	}
	t.Fatalf("no action_queued for %v", actionID)
	return 0
}

// queuedCountFor conta os action_queued que o mestre recebeu para a ação.
func queuedCountFor(t *testing.T, c *collector, actionID uuid.UUID) int {
	t.Helper()
	n := 0
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeActionQueued {
			continue
		}
		var p game.ActionQueuedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal action_queued: %v", err)
		}
		if p.ActionID == actionID {
			n++
		}
	}
	return n
}

// repelWithGreatSuccess abre o ataque do atacante na vítima com acerto baixo (dado 1) e responde
// com um repelir alto (dado 10): a margem passa de 10, sucesso grande. Depois a vítima põe na fila
// n ataques no atacante (o oponente repelido), com dado 2, enquanto o turno segue aberto. Devolve
// os ids das ações da vítima na fila, na ordem.
func (f *combatFixture) repelWithGreatSuccess(
	t *testing.T, master, player *websocket.Conn, mc *collector, n int,
) []uuid.UUID {
	t.Helper()
	f.setRollSource(faceSource(1))
	attackID := f.openAttackOn(t, player, master, mc)

	f.setRollSource(faceSource(10))
	attached := mc.count(game.MsgTypeReactionAttached)
	sword := "Sword"
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: f.victimID, ReactToID: attackID, ReactionKind: "repel",
		Repel: &game.RepelPayload{Weapon: &sword},
	})
	if !awaitCount(mc, game.MsgTypeReactionAttached, attached+1, 2*time.Second) {
		t.Fatalf("the repel never attached; errors: %v", errorCodes(t, mc))
	}

	f.setRollSource(faceSource(2))
	ids := make([]uuid.UUID, 0, n)
	for range n {
		queued := mc.count(game.MsgTypeActionQueued)
		f.enqueueAttackAt(t, player, f.victimID, f.attackerID)
		if !awaitCount(mc, game.MsgTypeActionQueued, queued+1, 2*time.Second) {
			t.Fatalf("the victim's attack never reached the queue; errors: %v", errorCodes(t, mc))
		}
		ids = append(ids, lastActionQueuedID(t, mc))
	}
	return ids
}

// closeTurnAndAwait fecha o turno aberto (com a reação ainda não aberta, confirmado) e espera o
// turn_closed do mestre.
func closeTurnAndAwait(t *testing.T, master *websocket.Conn, mc *collector) {
	t.Helper()
	closed := mc.count(game.MsgTypeTurnClosed)
	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	if !awaitCount(mc, game.MsgTypeTurnClosed, closed+1, 2*time.Second) {
		t.Fatalf("the turn never closed; errors: %v", errorCodes(t, mc))
	}
}

// O bônus do repelir nasce no fechamento do turno: a ação da vítima que espera na fila já o
// carrega, e o mestre recebe o action_queued com a velocidade nova (e as barras).
func TestDuelRequeue_BonusBornAtTheCloseReachesTheMaster(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	ids := f.repelWithGreatSuccess(t, master, player, mc, 1)
	before := queuedSpeed(t, mc, ids[0])
	nPlayerQueued := pc.count(game.MsgTypeActionQueued)

	closeTurnAndAwait(t, master, mc)
	if !awaitQueuedFor(t, mc, ids[0], 2, 2*time.Second) {
		t.Fatal("the master never got the action_queued that carries the repel bonus")
	}
	if after := queuedSpeed(t, mc, ids[0]); after <= before {
		t.Fatalf("queued speed after the great success = %d, want more than %d", after, before)
	}
	chatBarrier(t, master, mc, pc)
	if n := pc.count(game.MsgTypeActionQueued); n != nPlayerQueued {
		t.Fatalf("the player got %d new action_queued, want none (master-only)", n-nPlayerQueued)
	}
}

// A primeira ação da vítima abre e gasta o bônus: a OUTRA ação dela que espera na fila volta à
// velocidade sem o bônus, e o mestre a recebe re-descrita.
func TestDuelRequeue_SpendingTheBonusRedescribesTheOtherQueuedAction(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc := collectFrom(master)

	ids := f.repelWithGreatSuccess(t, master, player, mc, 2)
	plain := map[uuid.UUID]int{ids[0]: queuedSpeed(t, mc, ids[0]), ids[1]: queuedSpeed(t, mc, ids[1])}

	closeTurnAndAwait(t, master, mc)
	for _, id := range ids {
		if !awaitQueuedFor(t, mc, id, 2, 2*time.Second) {
			t.Fatalf("the master never got the bonus on %v", id)
		}
	}

	opened := mc.count(game.MsgTypeTurnOpened)
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !awaitCount(mc, game.MsgTypeTurnOpened, opened+1, 2*time.Second) {
		t.Fatalf("the victim's attack never opened; errors: %v", errorCodes(t, mc))
	}
	openedID := lastTurnOpened(t, mc).ActionID
	var other uuid.UUID
	switch openedID {
	case ids[0]:
		other = ids[1]
	case ids[1]:
		other = ids[0]
	default:
		t.Fatalf("opened %v, want one of the victim's attacks %v", openedID, ids)
	}
	if !awaitQueuedFor(t, mc, other, 3, 2*time.Second) {
		t.Fatal("the master never got the other queued action without the spent bonus")
	}
	if got := queuedSpeed(t, mc, other); got != plain[other] {
		t.Fatalf("the other action's speed after the spend = %d, want %d (no bonus left)", got, plain[other])
	}
}

// O fim da batalha (Race → Free) derruba o bônus (item 2c): a troca de regime só anota no
// acumulador da sessão, e a sala o recolhe e re-descreve a ação da fila.
func TestDuelRequeue_BattleEndDropsTheBonusOnTheQueue(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc := collectFrom(master)

	switchMode(t, master, mc, enum.Race)
	ids := f.repelWithGreatSuccess(t, master, player, mc, 1)
	plain := queuedSpeed(t, mc, ids[0])

	closeTurnAndAwait(t, master, mc)
	if !awaitQueuedFor(t, mc, ids[0], 2, 2*time.Second) {
		t.Fatal("the master never got the bonus on the queued action")
	}
	if got := queuedSpeed(t, mc, ids[0]); got <= plain {
		t.Fatalf("queued speed with the bonus = %d, want more than %d", got, plain)
	}

	switchMode(t, master, mc, enum.Free)
	if !awaitQueuedFor(t, mc, ids[0], 3, 2*time.Second) {
		t.Fatal("the master never got the queued action without the bonus the battle end dropped")
	}
	if got := queuedSpeed(t, mc, ids[0]); got != plain {
		t.Fatalf("queued speed after the battle end = %d, want %d", got, plain)
	}
}

func switchMode(t *testing.T, master *websocket.Conn, mc *collector, mode enum.RoundMode) {
	t.Helper()
	n := mc.count(game.MsgTypeRoundModeChanged)
	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{Mode: string(mode)})
	if !awaitCount(mc, game.MsgTypeRoundModeChanged, n+1, 2*time.Second) {
		t.Fatalf("the regime switch to %s was never announced; errors: %v", mode, errorCodes(t, mc))
	}
}

// awaitQueuedFor espera até o mestre ter recebido n action_queued da ação.
func awaitQueuedFor(t *testing.T, c *collector, actionID uuid.UUID, n int, d time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if queuedCountFor(t, c, actionID) >= n {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// O mestre puxa uma das ações da vítima (pull_action): ela abre e gasta o bônus, e a OUTRA ação
// dela na fila volta à velocidade sem ele, re-descrita ao mestre.
func TestDuelRequeue_PullSpendsTheBonusAndRedescribesTheOther(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc := collectFrom(master)

	ids := f.repelWithGreatSuccess(t, master, player, mc, 2)
	plain := queuedSpeed(t, mc, ids[1])
	closeTurnAndAwait(t, master, mc)
	for _, id := range ids {
		if !awaitQueuedFor(t, mc, id, 2, 2*time.Second) {
			t.Fatalf("the master never got the bonus on %v", id)
		}
	}

	opened := mc.count(game.MsgTypeTurnOpened)
	sendWS(t, master, string(game.MsgTypePullAction), game.PullActionPayload{ActionID: ids[0]})
	if !awaitCount(mc, game.MsgTypeTurnOpened, opened+1, 2*time.Second) {
		t.Fatalf("the pulled action never opened; errors: %v", errorCodes(t, mc))
	}
	if !awaitQueuedFor(t, mc, ids[1], 3, 2*time.Second) {
		t.Fatal("the master never got the other queued action without the spent bonus")
	}
	if got := queuedSpeed(t, mc, ids[1]); got != plain {
		t.Fatalf("the other action's speed after the pull = %d, want %d (no bonus left)", got, plain)
	}
}

// A vítima, com o bônus e duas ações na fila, responde a um ataque novo do atacante com um
// repelir (reação que usa velocidade de ação): o envio gasta o bônus — attach_reaction só anota
// no acumulador da sessão — e a ação dela que sobrou na fila volta à velocidade sem ele. O
// repelir consome uma das ações da fila; a que sobra é a que o mestre recebe re-descrita.
func TestDuelRequeue_AttachedReactionSpendsTheBonus(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	ids := f.repelWithGreatSuccess(t, master, player, mc, 2)
	plain := map[uuid.UUID]int{ids[0]: queuedSpeed(t, mc, ids[0]), ids[1]: queuedSpeed(t, mc, ids[1])}
	closeTurnAndAwait(t, master, mc)
	for _, id := range ids {
		if !awaitQueuedFor(t, mc, id, 2, 2*time.Second) {
			t.Fatalf("the master never got the bonus on %v", id)
		}
	}

	// Um ataque novo do atacante, puxado para abrir antes das ações (mais rápidas) da vítima.
	f.setRollSource(faceSource(1))
	queued := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttack(t, player)
	if !awaitCount(mc, game.MsgTypeActionQueued, queued+1, 2*time.Second) {
		t.Fatalf("the second attack never reached the queue; errors: %v", errorCodes(t, mc))
	}
	attackID := lastActionQueuedID(t, mc)
	opened := mc.count(game.MsgTypeTurnOpened)
	sendWS(t, master, string(game.MsgTypePullAction), game.PullActionPayload{ActionID: attackID})
	if !awaitCount(mc, game.MsgTypeTurnOpened, opened+1, 2*time.Second) {
		t.Fatalf("the second attack never opened; errors: %v", errorCodes(t, mc))
	}
	for _, id := range ids {
		if got := queuedSpeed(t, mc, id); got <= plain[id] {
			t.Fatalf("%v speed before the reaction = %d, want the bonus over %d", id, got, plain[id])
		}
	}
	counts := map[uuid.UUID]int{ids[0]: queuedCountFor(t, mc, ids[0]), ids[1]: queuedCountFor(t, mc, ids[1])}

	attached := mc.count(game.MsgTypeReactionAttached)
	sword := "Sword"
	sendWS(t, player, string(game.MsgTypeAttachReaction), game.ActionPayload{
		ActorID: f.victimID, ReactToID: attackID, ReactionKind: "repel",
		Repel: &game.RepelPayload{Weapon: &sword},
	})
	if !awaitCount(mc, game.MsgTypeReactionAttached, attached+1, 2*time.Second) {
		t.Fatalf("the repel never attached; errors: %v", errorCodes(t, mc))
	}
	// Delivery to the master does not guarantee that the player has received
	// the reaction yet. Read the matching projection before checking consumption.
	if !awaitCount(pc, game.MsgTypeReactionAttached, attached+1, 2*time.Second) {
		t.Fatal("player never received repel")
	}
	consumed := lastReactionAttached(t, pc).ConsumedActionIDs
	if len(consumed) != 1 {
		t.Fatalf("consumedActionIds = %v, want one of the victim's queued actions", consumed)
	}
	var left uuid.UUID
	switch consumed[0] {
	case ids[0]:
		left = ids[1]
	case ids[1]:
		left = ids[0]
	default:
		t.Fatalf("the repel consumed %v, want one of %v", consumed[0], ids)
	}
	if !awaitQueuedFor(t, mc, left, counts[left]+1, 2*time.Second) {
		t.Fatal("the master never got the remaining queued action without the spent bonus")
	}
	if got := queuedSpeed(t, mc, left); got != plain[left] {
		t.Fatalf("the remaining action's speed after the reaction = %d, want %d (no bonus left)", got, plain[left])
	}
}
