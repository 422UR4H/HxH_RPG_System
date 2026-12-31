package game_test

import (
	"fmt"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// As duas fichas que disputam as barras têm o mesmo dono. O terceiro
// acompanha as barras e se reconecta sem acesso à fila de nenhuma delas.
type barTable struct {
	*combatFixture
	master, owner, other *websocket.Conn
	mc, pc, bc           *collector
}

func newBarTable(t *testing.T, legerity int) *barTable {
	t.Helper()
	f := newSkillTestFixture(t, nil, nil)
	sheet, err := f.session.GetCharSheet(f.attackerID)
	if err != nil {
		t.Fatal(err)
	}
	skill := sheet.GetPhysicalSkills()[enum.Legerity]
	for range legerity {
		xp := skill.GetNextLvlAggregateExp() - skill.GetExpPoints()
		if err := sheet.IncreaseExpForSkill(experience.NewUpgradeCascade(xp), enum.Legerity); err != nil {
			t.Fatal(err)
		}
	}
	if got := skill.GetValueForTest(); got != legerity {
		t.Fatalf("legerity = %d, want %d", got, legerity)
	}
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	b := &barTable{combatFixture: f}
	b.master, b.owner, b.other, b.mc, b.pc, b.bc = f.connectNoBoard(t)
	t.Cleanup(func() {
		_ = b.master.Close()
		_ = b.owner.Close()
		_ = b.other.Close()
	})
	return b
}

// Só as faces variam entre as fichas. Acerto e dano não têm alvo real.
func (b *barTable) enqueue(t *testing.T, actor uuid.UUID, attack, move, feint bool, faces ...int) uuid.UUID {
	t.Helper()
	a := game.ActionPayload{ActorID: actor}
	if attack {
		a.Attack = &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}}
		faces = append(faces, 2, 3, 2, 2, 2)
	}
	if move {
		a.Move = &game.MovePayload{Category: string(enum.Dash), Position: [3]int{4, 5}}
	}
	if feint {
		a.Feint = &game.RollCheckPayload{}
		a.TargetID = []uuid.UUID{b.bystanderID}
	}
	b.inRoomLock(t, func() { b.setRollSource(&scriptedFaces{faces: faces}) })
	n := b.mc.count(game.MsgTypeActionQueued)
	sendWS(t, b.owner, "enqueue_action", a)
	if !awaitCount(b.mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("enqueue: %v", errorCodes(t, b.pc))
	}
	return lastActionQueuedID(t, b.mc)
}

func (b *barTable) next(t *testing.T, id uuid.UUID) {
	t.Helper()
	if id == uuid.Nil {
		n := b.mc.count(game.MsgTypeRoundClosed)
		sendWS(t, b.master, "open_next_action", struct{}{})
		if !awaitCount(b.mc, game.MsgTypeRoundClosed, n+1, 2*time.Second) {
			t.Fatalf("round did not close: %v", errorCodes(t, b.mc))
		}
	} else {
		openNext(t, b.master, b.mc)
		if got := lastTurnOpened(t, b.mc).ActionID; got != id {
			t.Fatalf("opened %s, want %s", got, id)
		}
	}
}

// Compara o retrato recebido ao vivo com o que chega depois de reconectar.
func (b *barTable) observerBars(t *testing.T) game.BarsUpdatedPayload {
	t.Helper()
	chatBarrier(t, b.master, b.mc, b.pc, b.bc)
	live := lastBarsUpdated(t, b.bc)
	_ = b.other.Close()
	b.other = connectWS(t, b.server.URL, b.bystanderUUID, b.matchUUID)
	b.bc = collectFrom(b.other)
	full, raw := fullStateFrom(t, "observer", b.bc)
	if !maps.Equal(live.Prices, full.Bars.Prices) || !reflect.DeepEqual(live.Characters, full.Bars.Characters) {
		t.Errorf("live %+v, reconnect %+v", live, full.Bars)
	}
	if len(live.Order) > 0 || len(live.ProvisionalPrices) > 0 || len(raw["queue"]) > 2 {
		t.Fatalf("private queue reached observer: %s, bars %+v", raw["queue"], live)
	}
	return live
}

func TestPublicWaitingChoiceHidesTheIdleSheet(t *testing.T) {
	for level := range 3 {
		t.Run(fmt.Sprintf("passive %d", 11+level), func(t *testing.T) {
			b := newBarTable(t, level)
			x, y := b.attackerID, b.victimID
			// X guarda 10 de movimento. Com os preços 5/10, a média
			// de 10 e 9 traz uma dívida de meio ponto em ação.
			b.next(t, b.enqueue(t, y, false, true, false, 5, 5))
			b.next(t, uuid.Nil)
			first := b.enqueue(t, y, true, true, false, 2, 3, 5, 5)
			combo := b.enqueue(t, x, true, true, false, 5, 5-level, 5, 5)
			simple := b.enqueue(t, x, true, false, false, 5, 4-level)
			b.next(t, combo)
			b.next(t, first)
			b.next(t, simple)
			b.next(t, uuid.Nil)
			b.next(t, b.enqueue(t, y, true, false, false, 8, 8))
			b.next(t, uuid.Nil)
			check := func(step string, real, visible, move float64) {
				t.Helper()
				other := barsByChar(b.observerBars(t))[x]
				if other.ActionBalance != visible || other.MoveBalance != move {
					t.Errorf("%s: observer %v/%v, want %v/%v", step, other.ActionBalance, other.MoveBalance, visible, move)
				}
				for _, c := range []*collector{b.mc, b.pc} {
					row := barsByChar(lastBarsUpdated(t, c))[x]
					if row.ActionCarry != real {
						t.Errorf("%s: master/owner carry %v, want %v", step, row.ActionCarry, real)
					}
				}
			}
			check("idle", 10.5+float64(level), 15.5, 10)
			simple = b.enqueue(t, x, true, false, false, 3, 3-level)
			combo = b.enqueue(t, x, true, true, false, 3, 4-level, 3, 4)
			for i := range 2 {
				b.next(t, b.enqueue(t, y, true, true, false, 10, 10, 10, 10))
				b.next(t, uuid.Nil)
				if i == 0 {
					check("first wait", []float64{17.5, 17.5, 18.5}[level], 21.5, 17)
				} else {
					check("second wait", 24.5, 27.5, 24)
				}
			}
			b.next(t, combo)
			check("combined", 24.5, 28.5, 24)
			b.next(t, simple)
			check("simple", 24.5, 22, 24)
		})
	}
}
