package game_test

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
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
	return newBarTableWithSkill(t, enum.Legerity, legerity, false)
}

func newBarTableWithSkill(t *testing.T, name enum.SkillName, level int, board bool) *barTable {
	t.Helper()
	f := newSkillTestFixture(t, nil, nil)
	sheet, err := f.session.GetCharSheet(f.attackerID)
	if err != nil {
		t.Fatal(err)
	}
	skill := sheet.GetPhysicalSkills()[name]
	for range level {
		xp := skill.GetNextLvlAggregateExp() - skill.GetExpPoints()
		if err := sheet.IncreaseExpForSkill(experience.NewUpgradeCascade(xp), name); err != nil {
			t.Fatal(err)
		}
	}
	if got := skill.GetValueForTest(); got != level {
		t.Fatalf("%s = %d, want %d", name, got, level)
	}
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	b := &barTable{combatFixture: f}
	if board {
		f.seedStatusBoard(t, statusNPCInSight)
		b.master, b.owner, b.other, b.mc, b.pc, b.bc = f.connectTable(t)
	} else {
		b.master, b.owner, b.other, b.mc, b.pc, b.bc = f.connectNoBoard(t)
	}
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
	return b.declare(t, a, faces...)
}

func (b *barTable) declare(t *testing.T, a game.ActionPayload, faces ...int) uuid.UUID {
	t.Helper()
	b.inRoomLock(t, func() { b.setRollSource(&scriptedFaces{faces: faces}) })
	n := b.mc.count(game.MsgTypeActionQueued)
	conn, client := b.owner, b.pc
	if a.ActorID == b.bystanderID {
		conn, client = b.other, b.bc
	}
	sendWS(t, conn, "enqueue_action", a)
	if !awaitCount(b.mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
		t.Fatalf("enqueue: %v", errorCodes(t, client))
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
	var live game.BarsUpdatedPayload
	if b.bc.count(game.MsgTypeBarsUpdated) > 0 {
		live = lastBarsUpdated(t, b.bc)
	} else {
		// Quem já reconheceu a finta não recebe uma cópia idêntica ao liquidar.
		prev, _ := fullStateFrom(t, "observer", b.bc)
		live = prev.Bars
	}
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

func TestWaitingFeintBarsAcrossTurnsAndReconnect(t *testing.T) {
	for _, tc := range []struct {
		name              string
		attack, perceived bool
		feint, move       int
	}{
		{"move", false, false, 12, 12},
		{"combined", true, false, 12, 10},
		{"target sees through move", false, true, 8, 8},
		{"target sees through combined", true, true, 8, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBarTable(t, 0)
			x, y := b.attackerID, b.victimID
			b.next(t, b.enqueue(t, y, true, true, false, 8, 8, 8, 8))
			faces := []int{tc.feint / 2, tc.feint / 2}
			if tc.attack {
				faces = append(faces, tc.move/2, tc.move/2)
			}
			id := b.enqueue(t, x, tc.attack, true, true, faces...)
			b.next(t, uuid.Nil)
			wantAction := 16
			if tc.attack {
				wantAction = tc.feint
			}
			check := func(stage string, revealed bool) {
				t.Helper()
				view := b.observerBars(t)
				row := barsByChar(view)[x]
				act, move := wantAction, tc.move
				if revealed {
					act, move = tc.feint, 16
				}
				if row.ActionCarry != float64(act) || row.MoveCarry != float64(move) {
					t.Errorf("%s: observer carry %v/%v, want %d/%d", stage, row.ActionCarry, row.MoveCarry, act, move)
				}
				for _, c := range []*collector{b.mc, b.pc} {
					owner := barsByChar(lastBarsUpdated(t, c))[x]
					if owner.ActionCarry != float64(tc.feint) || owner.MoveCarry != 11 {
						t.Errorf("%s: owner/master carry %v/%v", stage, owner.ActionCarry, owner.MoveCarry)
					}
				}
				if stage == "wait" {
					return
				}
				real := map[string]int{"action": tc.feint, "move": 18}
				shown := map[string]int{"action": 18, "move": tc.move}
				if tc.attack {
					shown["action"] = tc.feint
				}
				if revealed {
					shown = real
				}
				if !maps.Equal(view.Prices, shown) || !maps.Equal(lastBarsUpdated(t, b.pc).Prices, real) || !maps.Equal(lastBarsUpdated(t, b.mc).Prices, real) {
					t.Errorf("%s: observer prices %v, want %v, real %v", stage, view.Prices, shown, lastBarsUpdated(t, b.mc).Prices)
				}
				if stage == "other" {
					if len(row.ActionSpeeds)+len(row.MoveSpeeds) != 0 {
						t.Errorf("pending speeds reached observer: %+v", row)
					}
					return
				}
				if revealed {
					if !slices.Equal(row.ActionSpeeds, []int{tc.feint}) || len(row.MoveSpeeds) != 0 {
						t.Errorf("%s: real payment %+v", stage, row)
					}
				} else if !slices.Equal(row.MoveSpeeds, []int{tc.move}) || (len(row.ActionSpeeds) != 0) != tc.attack {
					t.Errorf("%s: imitated payment %+v", stage, row)
				}
			}
			check("wait", false)
			// Y congela os preços antes de X, mesmo quando X já pode pagar.
			other := b.enqueue(t, y, true, true, false, 9, 9, 9, 9)
			sendWS(t, b.master, "pull_action", map[string]any{"actionId": other})
			if !awaitCount(b.mc, game.MsgTypeTurnOpened, 2, 2*time.Second) {
				t.Fatal("missing other opening")
			}
			check("other", false)
			b.next(t, id)
			if !b.bc.await(game.MsgTypeTurnOpened, 2*time.Second) || (lastTurnOpened(t, b.bc).Action.Feint != nil) != tc.perceived {
				t.Fatalf("wrong feint audience")
			}
			check("open", tc.perceived)
			closeTurnAndWait(t, b.master, b.mc)
			check("settled", true)
		})
	}
}

// Cancelar a pendente ou usá-la numa reação ainda fechada é privado.
// A mesa vê os mesmos saldos e preços que veria com o movimento real.
func TestWaitingFeintRemovalStaysPrivate(t *testing.T) {
	for _, command := range []string{"cancel_action", "attach_reaction"} {
		for _, fake := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/feint_%t", command, fake), func(t *testing.T) {
				b := newBarTable(t, 0)
				x, y := b.attackerID, b.victimID
				b.next(t, b.enqueue(t, y, true, true, false, 8, 8, 8, 8))
				id := b.enqueue(t, x, false, true, fake, 6, 6)
				b.next(t, uuid.Nil)
				b.inRoomLock(t, func() { b.setRollSource(faceSource(9)) })
				n := b.mc.count(game.MsgTypeActionQueued)
				sendWS(t, b.owner, "enqueue_action", game.ActionPayload{
					ActorID: y, TargetID: []uuid.UUID{x},
					Attack: &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}},
					Move:   &game.MovePayload{Category: string(enum.Dash), Position: [3]int{1, 2}},
				})
				if !awaitCount(b.mc, game.MsgTypeActionQueued, n+1, 2*time.Second) {
					t.Fatal("missing attack")
				}
				attack := lastActionQueuedID(t, b.mc)
				sendWS(t, b.master, "pull_action", map[string]any{"actionId": attack})
				if !awaitCount(b.mc, game.MsgTypeTurnOpened, 2, 2*time.Second) {
					t.Fatal("missing pull")
				}
				before := b.observerBars(t)
				prev := barsByChar(before)[x]
				if before.Prices["action"] != 18 || before.Prices["move"] != 12 || prev.ActionCarry != 16 || prev.MoveCarry != 12 {
					t.Fatalf("unexpected initial prices %v, X %+v", before.Prices, prev)
				}
				b.inRoomLock(t, func() { b.setRollSource(faceSource(4)) })
				if command == "cancel_action" {
					sendWS(t, b.owner, command, map[string]any{"actionId": id})
					if !b.mc.await(game.MsgTypeActionCancelled, 2*time.Second) {
						t.Fatalf("cancel failed: %v", errorCodes(t, b.pc))
					}
				} else {
					sword := "Sword"
					sendWS(t, b.owner, command, game.ActionPayload{ActorID: x, ReactToID: attack,
						ReactionKind: "repel", Repel: &game.RepelPayload{Weapon: &sword}})
					if !b.mc.await(game.MsgTypeReactionAttached, 2*time.Second) {
						t.Fatalf("reaction failed: %v", errorCodes(t, b.pc))
					}
				}
				chatBarrier(t, b.owner, b.mc, b.pc, b.bc)
				sent := b.bc.count(game.MsgTypeBarsUpdated)
				after := b.observerBars(t)
				if sent != 0 || !maps.Equal(before.Prices, after.Prices) || !reflect.DeepEqual(before.Characters, after.Characters) {
					t.Errorf("private change sent %d updates, prices %v, X %+v", sent, after.Prices, barsByChar(after)[x])
				}
				if command == "cancel_action" {
					b.next(t, uuid.Nil)
					if row := barsByChar(b.observerBars(t))[x]; row.ActionCarry != 18 || row.MoveCarry != 12 {
						t.Errorf("idle round at the frozen price: %+v", row)
					}
					b.next(t, b.enqueue(t, y, true, true, false, 10, 10, 10, 10))
					b.next(t, uuid.Nil)
					if row := barsByChar(b.observerBars(t))[x]; row.ActionCarry != 40 || row.MoveCarry != 40 {
						t.Errorf("removed declaration still limits waiting credit: %+v", row)
					}
				}
			})
		}
	}
}

// Mudar o regime mantém o round. A nova cena leva só os saldos. Nenhum
// dos dois comandos liquida uma finta que ainda estava na fila.
func TestWaitingFeintStaysPrivateWhenBattleEnds(t *testing.T) {
	for _, command := range []string{"change_round_mode", "change_scene"} {
		for _, kind := range []string{"movement", "cancelled", "pending"} {
			t.Run(command+"/"+kind, func(t *testing.T) {
				b := newBarTable(t, 0)
				x, y := b.attackerID, b.victimID
				id := b.enqueue(t, x, false, true, kind != "movement", 6, 6)
				other := b.enqueue(t, y, true, true, false, 9, 9, 9, 9)
				sendWS(t, b.master, "pull_action", map[string]any{"actionId": other})
				if !b.mc.await(game.MsgTypeTurnOpened, 2*time.Second) {
					t.Fatal("pull", errorCodes(t, b.mc))
				}
				closeTurnAndWait(t, b.master, b.mc)
				if kind != "pending" {
					sendWS(t, b.owner, "cancel_action", map[string]any{"actionId": id})
					if !b.mc.await(game.MsgTypeActionCancelled, 2*time.Second) {
						t.Fatal("cancel", errorCodes(t, b.pc))
					}
				}
				check := func(stage string, fresh bool) {
					t.Helper()
					v := b.observerBars(t)
					want := map[string]int{"action": 18, "move": 12}
					if fresh {
						want = nil
					}
					r := barsByChar(v)[y]
					if !maps.Equal(v.Prices, want) || r.ActionBalance != 0 || r.MoveBalance != 6 {
						t.Errorf("%s prices %v and Y %g/%g, want %v and 0/6", stage, v.Prices, r.ActionBalance, r.MoveBalance, want)
					}
				}
				check("before", false)
				scene := command == "change_scene"
				if scene {
					sendWS(t, b.master, command, game.ChangeScenePayload{Category: string(enum.Roleplay), BriefInitialDescription: "Ponte"})
					if !b.mc.await(game.MsgTypeSceneChanged, 2*time.Second) {
						t.Fatal("scene", errorCodes(t, b.mc))
					}
				} else {
					sendWS(t, b.master, command, game.ChangeRoundModePayload{Mode: string(enum.Free)})
					if !b.mc.await(game.MsgTypeRoundModeChanged, 2*time.Second) {
						t.Fatal("mode", errorCodes(t, b.mc))
					}
				}
				check("after", scene)
				n := b.mc.count(game.MsgTypeRoundModeChanged)
				sendWS(t, b.master, "change_round_mode", game.ChangeRoundModePayload{Mode: string(enum.Race)})
				if !awaitCount(b.mc, game.MsgTypeRoundModeChanged, n+1, 2*time.Second) {
					t.Fatal("mode again", errorCodes(t, b.mc))
				}
				check("race again", scene)
			})
		}
	}
}
