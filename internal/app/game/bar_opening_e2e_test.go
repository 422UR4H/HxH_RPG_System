package game_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
)

// Se a primeira sucessora foi cancelada, o golpe mais rápido é independente.
// Sem cancelamento, o alvo precisa ver a velocidade do golpe que abrirá.
func TestWaitingCreditMatchesNextStrike(t *testing.T) {
	for _, tc := range []struct {
		name         string
		fake, cancel bool
		want         int
	}{
		{"two strikes", false, false, 14},
		{"linked strike", true, false, 12},
		{"cancelled link", true, true, 14},
	} {
		for _, move := range []int{0, 16} {
			t.Run(fmt.Sprintf("%s/move_%d", tc.name, move), func(t *testing.T) {
				b := newBarTableWithSkill(t, enum.Brake, 0, true)
				x, y, target := b.attackerID, b.victimID, b.bystanderID
				b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
				first := b.queue(t, x, target, 12, move, tc.fake)
				var drop uuid.UUID
				if tc.cancel {
					drop = b.queue(t, x, target, 4, 0, false)
				}
				next := b.queue(t, x, target, 14, 0, false)
				if tc.cancel {
					sendWS(t, b.owner, "cancel_action", game.CancelActionPayload{ActionID: drop})
					if !b.mc.await(game.MsgTypeActionCancelled, 2*time.Second) {
						t.Fatal("cancel failed", errorCodes(t, b.pc))
					}
				}
				b.next(t, uuid.Nil)
				wantMove := 40
				if move != 0 {
					wantMove = move
				}
				carry := barPair{float64(tc.want), float64(wantMove)}
				real := barPair{float64(tc.want), 11}
				if !tc.fake && move != 0 {
					real.m = float64(move)
				}
				b.checkCarry(t, "wait", real, carry)
				if tc.fake && !tc.cancel {
					next = first
				}
				b.next(t, next)
				chatBarrier(t, b.master, b.bc)
				opened := lastTurnOpened(t, b.bc)
				if speed := opened.Action.Speed.RollCheck.Result; opened.ActionID != next || opened.Action.Feint != nil || speed == nil || *speed != tc.want {
					t.Fatalf("target expected strike at %d, got %+v", tc.want, opened)
				}
				view := b.checkCarry(t, "opened", real, carry)
				if row := barsByChar(view)[x]; !slices.Equal(row.ActionSpeeds, []int{tc.want}) || view.Prices["action"] != 12 {
					t.Errorf("paid %v at prices %v", row.ActionSpeeds, view.Prices)
				}
				full, _ := fullStateFrom(t, "target", b.bc)
				if full.OpenTurn == nil || full.OpenTurn.ActionID != next {
					t.Fatal("missing opening on reconnect")
				}
				assertSameActionJSON(t, opened.Action, full.OpenTurn.Action, "turn_opened", "openTurn")
				n := b.mc.count(game.MsgTypeTurnClosed)
				sendWS(t, b.master, "close_turn", game.CloseTurnPayload{Confirm: true})
				if !awaitCount(b.mc, game.MsgTypeTurnClosed, n+1, 2*time.Second) {
					t.Fatal("turn did not close")
				}
				if tc.fake && !tc.cancel {
					carry.m = 40
				}
				b.checkCarry(t, "settled", real, carry)
			})
		}
	}
}

// O movimento de 1 segura a combinada. Com +6 ela pode pagar 14,
// perde a margem e dá 1 + 8 de ação. Sem margem, a finta de 11
// deixou uma dívida de 5 e a combinada de 8 só a cobre até 3.
func TestExpiredFeintCreditAndNextOpening(t *testing.T) {
	for _, npc := range []bool{false, true} {
		for _, feint := range []int{11, 17} {
			t.Run(fmt.Sprintf("npc_%t/feint_%d", npc, feint), func(t *testing.T) {
				b := newBarTableWithSkill(t, enum.Brake, 0, true)
				x, y := b.attackerID, b.victimID
				target := y
				if npc {
					target = b.npcID
				}
				b.next(t, b.queue(t, y, uuid.Nil, 16, 16, false))
				b.queue(t, x, uuid.Nil, 0, 1, false)
				origin := b.queue(t, x, target, feint, 0, true)
				want, price := barPair{9, 2}, 14
				if feint == 11 {
					b.pull(t, origin)
					want, price = barPair{3, 2}, 8
				} else {
					b.next(t, origin)
				}
				combo := b.queue(t, x, target, 8, 8, false)
				if got := queuedSpeed(t, b.mc, combo); got != price {
					t.Fatalf("initial combo %d, want %d", got, price)
				}
				b.next(t, uuid.Nil)
				initial := barPair{float64(feint - 16), 1}
				b.checkCarry(t, "initial", initial, initial)
				b.next(t, b.queue(t, y, uuid.Nil, 16, 16, false))
				if p := b.observerBars(t).Prices; p["action"] != price || p["move"] != price {
					t.Fatalf("prices %v, want %d/%d", p, price, price)
				}
				b.next(t, uuid.Nil)
				b.checkCarry(t, "expired", want, want)
				if got := queuedSpeed(t, b.mc, combo); got != 8 {
					t.Errorf("queued speed %d after expiry", got)
				}
				_ = b.owner.Close()
				b.owner = connectWS(t, b.server.URL, b.playerUUID, b.matchUUID)
				b.pc = collectFrom(b.owner)
				full, _ := fullStateFrom(t, "owner", b.pc)
				row := barsByChar(full.Bars)[x]
				if got := (barPair{row.ActionCarry, row.MoveCarry}); got != want {
					t.Errorf("owner on reconnect got %v, want %v", got, want)
				}
				b.queue(t, x, target, 6, 0, false)
				b.next(t, b.queue(t, y, uuid.Nil, 16, 16, false))
			})
		}
	}
}

// Na mesma espera, a conta de Z gastou o bônus do repelir e a de X o guardou.
// Divulgar ao próprio Z o saldo calculado a 17 exporia a passiva de X.
func TestOwnCarryUsesVisiblePrice(t *testing.T) {
	b := newBarTableWithSkill(t, enum.Brake, 0, true)
	x, y, z := b.attackerID, b.victimID, b.bystanderID
	hit := b.queue(t, y, x, 16, 16, false)
	b.next(t, hit)
	b.repel(t, hit, 3)
	b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
	simple := b.queue(t, x, b.npcID, 17, 0, false)
	combo := b.queue(t, x, y, 16, 5, false)
	b.next(t, uuid.Nil)
	b.checkCarry(t, "wait", barPair{17, 16}, barPair{19, 21})
	strike := b.queue(t, z, uuid.Nil, 19, 0, false)
	b.next(t, strike)
	visible := b.observerBars(t)
	if p := lastBarsUpdated(t, b.mc).Prices; p["action"] != 17 || visible.Prices["action"] != 16 {
		t.Fatalf("price %v for master and %v for owner", p, visible.Prices)
	}
	b.next(t, simple)
	b.next(t, combo)
	b.next(t, uuid.Nil)
	visible = b.observerBars(t)
	owner, master := barsByChar(visible)[z], barsByChar(lastBarsUpdated(t, b.mc))[z]
	if owner.ActionCarry != 16 || owner.MoveCarry != 5 || master.ActionCarry != 17 || master.MoveCarry != 5 {
		t.Fatalf("expected 16/5 for Z and 17/5 for master, got %v/%v and %v/%v", owner.ActionCarry, owner.MoveCarry, master.ActionCarry, master.MoveCarry)
	}
}
