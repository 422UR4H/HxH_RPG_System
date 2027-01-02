package game_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
)

// A e M são os totais dos dados. Os extremos são críticos (1 + 1 ou 10 + 10).
func (b *barTable) queue(t *testing.T, actor, target uuid.UUID, a, m int, fake bool) uuid.UUID {
	t.Helper()
	p := game.ActionPayload{ActorID: actor}
	if target != uuid.Nil && (a > 0 || fake) {
		p.TargetID = []uuid.UUID{target}
	}
	if fake {
		p.Feint = &game.RollCheckPayload{}
	}
	var faces []int
	for _, speed := range []int{a, m} {
		switch speed {
		case 1:
			speed = 2
		case 40:
			speed = 20
		}
		if speed > 0 {
			faces = append(faces, speed/2, speed-speed/2)
		}
	}
	if m > 0 {
		col := 14
		if actor == b.victimID {
			col = 18
		}
		p.Move = &game.MovePayload{Category: string(enum.Dash), Position: [3]int{col, 5 + m%3}}
	}
	if a > 0 {
		sword := "Sword"
		p.Attack = &game.AttackPayload{Hit: game.RollCheckPayload{SkillName: enum.Accuracy.String()}, Weapon: &sword}
		faces = append(faces, 2, 3, 2, 2, 2)
	}
	return b.declare(t, p, faces...)
}

func (b *barTable) pull(t *testing.T, id uuid.UUID) {
	t.Helper()
	n := b.mc.count(game.MsgTypeTurnOpened)
	sendWS(t, b.master, "pull_action", game.PullActionPayload{ActionID: id})
	if !awaitCount(b.mc, game.MsgTypeTurnOpened, n+1, 2*time.Second) || lastTurnOpened(t, b.mc).ActionID != id {
		t.Fatalf("missing pull: %v", errorCodes(t, b.mc))
	}
}

type barPair struct{ a, m float64 }

// Nenhum número da fila entra no cálculo esperado. A leitura ao vivo e
// a da reconexão são comparadas em observerBars, incluindo as outras fichas.
func (b *barTable) checkCarry(t *testing.T, step string, real, public barPair) game.BarsUpdatedPayload {
	t.Helper()
	view := b.observerBars(t)
	for _, test := range []struct {
		name string
		view game.BarsUpdatedPayload
		want barPair
	}{
		{"observer", view, public}, {"owner", lastBarsUpdated(t, b.pc), real}, {"master", lastBarsUpdated(t, b.mc), real},
	} {
		row, ok := barsByChar(test.view)[b.attackerID]
		if got := (barPair{row.ActionCarry, row.MoveCarry}); !ok || got != test.want {
			t.Errorf("%s %s carry %v, want %v", step, test.name, got, test.want)
		}
	}
	return view
}

func TestFeintPriorityHidesIdleActionSpeed(t *testing.T) {
	for level := range 3 {
		t.Run(fmt.Sprintf("passive_%d", 11+level), func(t *testing.T) {
			b := newBarTableWithSkill(t, enum.Legerity, level, true)
			x, y := b.attackerID, b.victimID
			// O segundo movimento entra depois do congelamento a 6.
			first := b.queue(t, x, uuid.Nil, 0, 14, false)
			other := b.queue(t, y, uuid.Nil, 0, 6, false)
			b.next(t, first)
			second := b.queue(t, x, uuid.Nil, 0, 4, false)
			b.next(t, other)
			b.next(t, second)
			b.next(t, uuid.Nil)
			b.checkCarry(t, "A", barPair{0, -3}, barPair{0, -3})
			b.next(t, b.queue(t, y, uuid.Nil, 16, 0, false))
			b.next(t, uuid.Nil)
			b.checkCarry(t, "B", barPair{float64(11 + level), -3}, barPair{16, -3})
			b.next(t, b.queue(t, y, uuid.Nil, 14, 0, false))
			b.next(t, b.queue(t, x, b.npcID, 3, 0, true))
			b.next(t, uuid.Nil)
			b.checkCarry(t, "C", barPair{float64(level), -3}, barPair{5, -3})
			// Com prioridade pública 19 a falta de 16 cabe. O movimento
			// limita a chave da combinada a 16, acima dos 5 + 10 da simples.
			combo := b.queue(t, x, uuid.Nil, 19-level, 19, false)
			b.next(t, b.queue(t, y, uuid.Nil, 19, 0, false))
			b.queue(t, x, uuid.Nil, 10-level, 0, false)
			b.next(t, uuid.Nil)
			b.checkCarry(t, "D", barPair{19, 16}, barPair{19, 16})
			b.next(t, combo)
			row := barsByChar(b.observerBars(t))[x]
			if !slices.Equal(row.ActionSpeeds, []int{19}) || !slices.Equal(row.MoveSpeeds, []int{19}) {
				t.Errorf("E payment %v/%v", row.ActionSpeeds, row.MoveSpeeds)
			}
		})
	}
}

// A primeira corrida de X impede a combinada de abrir. Com o movimento
// público de 16, a combinada podia pagar e a margem vence no fechamento.
// Com Freio passivo 11, só na conta real a margem de 6 continua viva.
func TestFeintMarginExpiresAtEachReadersGate(t *testing.T) {
	for level := range 3 {
		t.Run(fmt.Sprintf("passive_%d", 11+level), func(t *testing.T) {
			b := newBarTableWithSkill(t, enum.Brake, level, true)
			x, y := b.attackerID, b.victimID
			b.next(t, b.queue(t, y, x, 16, 16, false))
			b.next(t, uuid.Nil)
			b.checkCarry(t, "idle", barPair{11, float64(11 + level)}, barPair{16, 16})
			b.queue(t, x, uuid.Nil, 0, 1, false)
			f := b.queue(t, x, y, 17, 0, true)
			second := b.queue(t, y, x, 16, 16, false)
			b.next(t, f)
			combo := b.queue(t, x, y, 8, 1, false)
			if got := queuedSpeed(t, b.mc, combo); got != 14 {
				t.Fatalf("speed with margin %d, want 14", got)
			}
			b.next(t, second)
			b.next(t, uuid.Nil)
			b.next(t, b.queue(t, y, x, 40, 40, false))
			v := b.observerBars(t)
			if !maps.Equal(v.Prices, map[string]int{"action": 40, "move": 40}) || barsByChar(v)[y].ActionBalance != 0 {
				t.Errorf("observer after expiry: prices %v, balance %g", v.Prices, barsByChar(v)[y].ActionBalance)
			}
			price := 40
			if level == 0 {
				price = 14
			}
			for _, c := range []*collector{b.mc, b.pc} {
				if p := lastBarsUpdated(t, c).Prices; p["action"] != price || p["move"] != 40 {
					t.Errorf("real prices %v, want %d/40", p, price)
				}
			}
		})
	}
}

func (b *barTable) repel(t *testing.T, hit uuid.UUID, bonus int) {
	t.Helper()
	x := b.attackerID
	sword := "Sword"
	b.inRoomLock(t, func() { b.setRollSource(&scriptedFaces{faces: []int{8, 8, 2 + bonus, 3}}) })
	sendWS(t, b.owner, "attach_reaction", game.ActionPayload{ActorID: x, ReactToID: hit, ReactionKind: "repel", Repel: &game.RepelPayload{Weapon: &sword}})
	if !b.mc.await(game.MsgTypeReactionAttached, 2*time.Second) {
		t.Fatal("repel", errorCodes(t, b.pc))
	}
	sendWS(t, b.master, "open_reaction", game.OpenReactionPayload{ReactionID: lastReactionAttached(t, b.mc).ReactionID})
	if !b.mc.await(game.MsgTypeReactionOpened, 2*time.Second) {
		t.Fatal("open reaction", errorCodes(t, b.mc))
	}

	b.next(t, uuid.Nil)
}

func TestRepelPriceHidesIdleMovementSpeed(t *testing.T) {
	for _, bonus := range []int{0, 3} {
		for _, move := range []int{5, 6} {
			for level := range 3 {
				t.Run(fmt.Sprintf("bonus_%d/move_%d/passive_%d", bonus, move, 11+level), func(t *testing.T) {
					b := newBarTableWithSkill(t, enum.Brake, level, true)
					x, y := b.attackerID, b.victimID
					hit := b.queue(t, y, x, 16, 16, false)
					b.next(t, hit)
					b.repel(t, hit, bonus)
					passive := 11 + level
					b.checkCarry(t, "repel", barPair{0, float64(passive)}, barPair{0, 16})
					b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
					simple := b.queue(t, x, b.npcID, 17, 0, false)
					combo := b.queue(t, x, y, 19-bonus, move, false)
					if got := queuedSpeed(t, b.mc, combo); got != 19 {
						t.Fatalf("initial combined speed %d, want 19", got)
					}
					b.next(t, uuid.Nil)
					// Empate em 17 favorece a simples. Para o terceiro o
					// movimento parte de 16, então a combinada sempre vence.
					earned, paid, price := 17, 16, 17
					if passive+move > 17 {
						earned = 19
						price = 16
					}
					if bonus == 0 {
						paid, price = 19, 17
					}
					b.checkCarry(t, "wait", barPair{float64(earned), float64(passive + move)}, barPair{19, float64(16 + move)})
					publicPrice, balance := 16, 3.5
					if bonus == 0 {
						publicPrice, balance = 17, 3
					}
					b.next(t, simple)
					initial := b.observerBars(t)
					if c := barsByChar(initial)[x]; initial.Prices["action"] != publicPrice || initial.Prices["move"] != move || c.ActionBalance != float64(19+17-publicPrice) || !slices.Equal(c.ActionSpeeds, []int{17}) {
						t.Errorf("opening price %v, row %+v", initial.Prices, c)
					}
					b.next(t, combo)
					v := b.observerBars(t)
					row := barsByChar(v)[x]
					if !maps.Equal(v.Prices, map[string]int{"action": publicPrice, "move": move}) || !slices.Equal(row.ActionSpeeds, []int{17, paid}) || !slices.Equal(row.MoveSpeeds, []int{move}) || row.ActionBalance != balance {
						t.Errorf("public prices %v, speeds %v/%v, balance %v, want action price %d, speeds [17 %d]/[%d] and balance %v", v.Prices, row.ActionSpeeds, row.MoveSpeeds, row.ActionBalance, publicPrice, paid, move, balance)
					}
					realBalance := float64(earned-2*price) + float64(17+paid)/2
					for _, c := range []*collector{b.pc, b.mc} {
						paidView := lastBarsUpdated(t, c)
						if p := paidView.Prices; p["action"] != price || p["move"] != move {
							t.Errorf("real prices %v, want %d/%d", p, price, move)
						}
						if row := barsByChar(paidView)[x]; row.ActionBalance != realBalance || !slices.Equal(row.ActionSpeeds, []int{17, paid}) || !slices.Equal(row.MoveSpeeds, []int{move}) {
							t.Errorf("real payment %+v", row)
						}
					}
					b.next(t, uuid.Nil)
					b.checkCarry(t, "settled", barPair{realBalance, float64(move)}, barPair{balance, float64(move)})
				})
			}
		}
	}
}

// O mesmo ataque de 8 contra quem X repeliu, com a mesma arma. Se a
// espera gastou os 3, a abertura vale 8. Se abriu de saída, vale 11.
// Só a conta real conserva o bônus de quem na verdade fintou.
func TestImitatedStrikeUsesVisibleBonusOnlyOnce(t *testing.T) {
	for _, fake := range []bool{false, true} {
		for _, timing := range []string{"before pricing", "after pricing", "immediate"} {
			t.Run(fmt.Sprintf("feint_%t/%s", fake, timing), func(t *testing.T) {
				b := newBarTableWithSkill(t, enum.Brake, 0, true)
				x, y := b.attackerID, b.victimID
				hit := b.queue(t, y, x, 16, 0, false)
				b.next(t, hit)
				b.repel(t, hit, 3)
				declare := func() uuid.UUID { return b.queue(t, x, y, 8, 5, fake) }
				var strike uuid.UUID
				if timing != "after pricing" {
					strike = declare()
				}
				wantSpeed := 11
				wantCarry := barPair{}
				if timing != "immediate" {
					wantSpeed = 8
					for i := range 3 {
						b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
						if i == 0 && timing == "after pricing" {
							strike = declare()
						}
						price := 40
						if i == 0 && timing == "before pricing" {
							price = 11
						}
						if got := b.observerBars(t).Prices; got["action"] != price || got["move"] != 40 {
							t.Errorf("wait %d prices %v, want %d/40", i+1, got, price)
						}
						b.next(t, uuid.Nil)
						wantCarry = barPair{float64(11 + i*8), float64((i + 1) * 5)}
						real := wantCarry
						if fake {
							real = barPair{float64((i + 1) * 8), float64((i + 1) * 11)}
						}
						b.checkCarry(t, fmt.Sprintf("wait %d", i+1), real, wantCarry)
					}
				}
				b.next(t, strike)
				chatBarrier(t, b.master, b.mc, b.pc, b.bc)
				open := lastTurnOpened(t, b.bc)
				if p := open.Action.Speed.RollCheck.Result; p == nil || *p != wantSpeed || open.Action.Feint != nil {
					t.Errorf("opened speed %+v, want %d", open.Action.Speed.RollCheck, wantSpeed)
				}
				v := b.observerBars(t)
				full, _ := fullStateFrom(t, "observer", b.bc)
				if full.OpenTurn == nil {
					t.Fatal("open turn missing after reconnect")
				}
				assertSameActionJSON(t, open.Action, full.OpenTurn.Action, "turn_opened", "openTurn")
				row := barsByChar(v)[x]
				if v.Prices["action"] != wantSpeed || v.Prices["move"] != 5 || !slices.Equal(row.ActionSpeeds, []int{wantSpeed}) || !slices.Equal(row.MoveSpeeds, []int{5}) || row.ActionBalance != wantCarry.a || row.MoveBalance != wantCarry.m {
					t.Errorf("opened prices %v, row %+v, want %d/5 and balance %v", v.Prices, row, wantSpeed, wantCarry)
				}
				if fake {
					for _, c := range []*collector{b.pc, b.mc} {
						real := lastBarsUpdated(t, c)
						r := barsByChar(real)[x]
						if !slices.Equal(r.ActionSpeeds, []int{8}) || len(r.MoveSpeeds) > 0 || len(real.Prices) != 1 || real.Prices["action"] != 8 {
							t.Errorf("real prices %v and speeds %v/%v", real.Prices, r.ActionSpeeds, r.MoveSpeeds)
						}
					}
				}
				b.next(t, uuid.Nil)
				next := b.queue(t, x, y, 8, 0, false)
				wantNext := 8
				if fake {
					wantNext = 11
				}
				if got := queuedSpeed(t, b.mc, next); got != wantNext {
					t.Errorf("next attack speed %d, want %d", got, wantNext)
				}
			})
		}
	}
}

// A primeira finta deixa +3 na sucessora. Quem vê uma combinada
// aplica a diferença ao movimento também, mesmo que ela seja uma finta.
func TestImitatedCombinationReceivesMarginOnBothBars(t *testing.T) {
	for _, fake := range []bool{false, true} {
		t.Run(fmt.Sprintf("feint_%t", fake), func(t *testing.T) {
			b := newBarTableWithSkill(t, enum.Brake, 0, true)
			x, y := b.attackerID, b.victimID
			b.queue(t, x, uuid.Nil, 0, 1, false)
			first := b.queue(t, x, y, 14, 0, true)
			b.queue(t, x, y, 6, 8, fake)
			b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
			b.next(t, first)
			b.next(t, uuid.Nil)
			b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
			if got := b.observerBars(t).Prices; got["action"] != 40 || got["move"] != 11 {
				t.Errorf("observer prices %v, want 40/11", got)
			}
			move := 11
			if fake {
				move = 40
			}
			for _, c := range []*collector{b.pc, b.mc} {
				if got := lastBarsUpdated(t, c).Prices; got["action"] != 40 || got["move"] != move {
					t.Errorf("real prices %v, want 40/%d", got, move)
				}
			}
		})
	}
}

// Antes de abrir a finta, o vínculo com a pendente seguinte é segredo.
// O ataque de 8 concorre normalmente depois de um movimento imitado.
// Se a finta imita um ataque, ela limita o crédito de ação antes dele.
func TestImitatedQueueKeepsTheNextAttackIndependent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		a, m, next  int
		real, shown barPair
	}{
		{"move", 0, 6, 8, barPair{6, 11}, barPair{8, 6}},
		{"combined", 6, 6, 8, barPair{6, 11}, barPair{8, 6}},
		{"attack", 12, 0, 14, barPair{12, 11}, barPair{14, 40}},
	} {
		for _, first := range []bool{false, true} {
			if first && tc.m == 0 {
				continue
			}
			for _, fake := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/declared_first_%t/fake_%t", tc.name, first, fake), func(t *testing.T) {
					b := newBarTableWithSkill(t, enum.Legerity, 0, true)
					x, y := b.attackerID, b.victimID
					price := 16
					if first || tc.m == 0 {
						price = 40
					}
					open := func() { b.next(t, b.queue(t, y, uuid.Nil, price, price, false)) }
					if !first {
						open()
					}
					origin := b.queue(t, x, b.npcID, tc.a, tc.m, fake)
					b.queue(t, x, b.npcID, tc.next, 0, false)
					if tc.a == 0 {
						b.queue(t, x, b.npcID, 4, 0, false)
					}
					if first {
						open()
					}
					b.next(t, uuid.Nil)
					real := tc.real
					if !fake {
						real.a = tc.shown.a
						if tc.m > 0 {
							real.m = tc.shown.m
						}
					}
					shown := tc.shown
					if fake && tc.a != 0 {
						shown.a = float64(tc.a)
					}
					b.checkCarry(t, "wait", real, shown)
					if tc.m == 0 {
						b.pull(t, origin)
						v := b.checkCarry(t, "open", real, shown)
						row := barsByChar(v)[x]
						if row.ActionBalance != shown.a || !slices.Equal(row.ActionSpeeds, []int{12}) || v.Prices["action"] != 12 {
							t.Errorf("attack revealed early: %+v prices %v", row, v.Prices)
						}
						closeTurnAndWait(t, b.master, b.mc)
						b.checkCarry(t, "settled", real, shown)
					}
				})
			}
		}
	}
}

func TestImitatedMovementLeadsTheStack(t *testing.T) {
	for _, target := range []string{"observer", "npc"} {
		for _, fake := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fake_%t", target, fake), func(t *testing.T) {
				b := newBarTableWithSkill(t, enum.Legerity, 0, true)
				x, y := b.attackerID, b.victimID
				to := b.npcID
				if target == "observer" {
					to = b.bystanderID
				}
				b.next(t, b.queue(t, y, uuid.Nil, 5, 0, false))
				b.next(t, uuid.Nil)
				b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
				head := b.queue(t, x, to, 0, 12, fake)
				b.queue(t, x, uuid.Nil, 3, 0, false)
				b.queue(t, x, uuid.Nil, 0, 14, false)
				b.next(t, uuid.Nil)
				real := barPair{8, 12}
				if fake {
					real = barPair{17, 14}
				}
				b.checkCarry(t, "wait", real, barPair{8, 12})
				b.next(t, head)
				chatBarrier(t, b.master, b.bc)
				if open := lastTurnOpened(t, b.bc); open.Action.Feint != nil || open.Action.Move == nil || *open.Action.Move.FinalSpeed != 12 {
					t.Fatalf("expected an apparent move at 12, got %+v", open.Action)
				}
				v := b.checkCarry(t, "open", real, barPair{8, 12})
				row := barsByChar(v)[x]
				if !maps.Equal(v.Prices, map[string]int{"action": 3, "move": 12}) || !slices.Equal(row.MoveSpeeds, []int{12}) || len(row.ActionSpeeds) > 0 {
					t.Errorf("prices %v and speeds %v/%v", v.Prices, row.ActionSpeeds, row.MoveSpeeds)
				}
			})
		}
	}
}

func TestImitatedMovementWaitsBehindTheStack(t *testing.T) {
	for _, fake := range []bool{false, true} {
		t.Run(fmt.Sprintf("fake_%t", fake), func(t *testing.T) {
			b := newBarTableWithSkill(t, enum.Legerity, 0, true)
			x, y := b.attackerID, b.victimID
			b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
			head := b.queue(t, x, uuid.Nil, 0, 6, false)
			b.next(t, uuid.Nil)
			b.checkCarry(t, "head", barPair{11, 6}, barPair{40, 6})
			b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
			next := b.queue(t, x, b.npcID, 0, 12, fake)
			b.next(t, uuid.Nil)
			real := barPair{22, 12}
			if fake {
				real.a = 23
			}
			shown := barPair{40, 12}
			b.checkCarry(t, "both", real, shown)
			sendWS(t, b.owner, "cancel_action", game.CancelActionPayload{ActionID: next})
			if !b.mc.await(game.MsgTypeActionCancelled, 2*time.Second) {
				t.Fatal("cancel", errorCodes(t, b.pc))
			}
			chatBarrier(t, b.owner, b.bc)
			if n := b.bc.count(game.MsgTypeBarsUpdated); n > 0 {
				t.Errorf("cancel emitted %d updates", n)
			}
			b.checkCarry(t, "cancel", real, shown)
			b.next(t, head)
			b.checkCarry(t, "head opens", real, shown)
		})
	}
}

// A ação acumulada torna a finta 12 mais rápida que o movimento de
// 14. Mesmo assim ela precisa esperar o movimento anterior abrir.
func TestImitatedCombinedActionCannotOvertakeMovement(t *testing.T) {
	for _, fake := range []bool{false, true} {
		t.Run(fmt.Sprintf("fake_%t", fake), func(t *testing.T) {
			b := newBarTableWithSkill(t, enum.Legerity, 0, true)
			x, y := b.attackerID, b.victimID
			b.next(t, b.queue(t, y, uuid.Nil, 10, 0, false))
			b.next(t, uuid.Nil)
			b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
			head := b.queue(t, x, uuid.Nil, 0, 14, false)
			b.next(t, uuid.Nil)
			b.checkCarry(t, "head", barPair{21, 14}, barPair{40, 14})
			next := b.queue(t, x, b.bystanderID, 12, 16, fake)
			chatBarrier(t, b.owner, b.mc, b.bc)
			before := lastBarsUpdated(t, b.mc)
			if len(before.Order) != 2 || !slices.Equal(before.Order[0].Bars, []string{"move"}) {
				t.Errorf("expected 14 before 12/16 in preview, got %v", before.Order)
			}
			if n := b.bc.count(game.MsgTypeBarsUpdated); n != 0 {
				t.Errorf("private declaration emitted %d updates", n)
			}
			b.next(t, head)
			v := b.observerBars(t)
			if row := barsByChar(v)[x]; !slices.Equal(row.MoveSpeeds, []int{14}) || len(row.ActionSpeeds) > 0 {
				t.Fatalf("first payment %+v", row)
			}
			b.next(t, next)
			chatBarrier(t, b.master, b.bc)
			if open := lastTurnOpened(t, b.bc); open.Action.Feint != nil || open.Action.Move == nil || *open.Action.Move.FinalSpeed != 16 || *open.Action.Speed.RollCheck.Result != 12 {
				t.Fatalf("expected an apparent strike at 12/16, got %+v", open.Action)
			}
			v = b.observerBars(t)
			if row := barsByChar(v)[x]; !slices.Equal(row.MoveSpeeds, []int{14, 16}) || !slices.Equal(row.ActionSpeeds, []int{12}) {
				t.Errorf("second payment %+v", row)
			}
			for _, c := range []*collector{b.mc, b.pc} {
				want := []int{14, 16}
				if fake {
					want = []int{14}
				}
				if row := barsByChar(lastBarsUpdated(t, c))[x]; !slices.Equal(row.MoveSpeeds, want) || !slices.Equal(row.ActionSpeeds, []int{12}) {
					t.Errorf("real payment %+v", row)
				}
			}
		})
	}
}

// O bônus que a imitação não usa não transforma os dados de Finta
// numa nova leitura do Freio passivo.
func TestImitatedShiftKeepsItsRollWithRepelBonus(t *testing.T) {
	for level := range 3 {
		t.Run(fmt.Sprintf("passive_%d", 11+level), func(t *testing.T) {
			b := newBarTableWithSkill(t, enum.Brake, level, true)
			x, y := b.attackerID, b.victimID
			hit := b.queue(t, y, x, 16, 0, false)
			b.next(t, hit)
			b.repel(t, hit, 3)
			b.next(t, b.queue(t, y, uuid.Nil, 40, 40, false))
			shift := b.declare(t, game.ActionPayload{ActorID: x, TargetID: []uuid.UUID{y}, Feint: &game.RollCheckPayload{}, Move: &game.MovePayload{Category: "Shift", Position: [3]int{5, 4}}}, 4, 4)
			b.next(t, uuid.Nil)
			b.checkCarry(t, "shift", barPair{8, float64(11 + level)}, barPair{40, 8})
			b.next(t, shift)
			v := b.observerBars(t)
			row := barsByChar(v)[x]
			if len(v.Prices) != 1 || v.Prices["move"] != 8 || !slices.Equal(row.MoveSpeeds, []int{8}) || len(row.ActionSpeeds) != 0 {
				t.Errorf("prices %v, speeds %v/%v", v.Prices, row.ActionSpeeds, row.MoveSpeeds)
			}
		})
	}
}

// A Visão enfrenta a Finta. Se enfrentasse o ataque imitado de 13,
// o alvo com passiva 11 perderia a leitura da Finta de 10.
func TestRepelBonusLeavesTheActualVisionCheckUnchanged(t *testing.T) {
	for _, total := range []int{10, 14} {
		t.Run(fmt.Sprintf("feint_%d", total), func(t *testing.T) {
			b := newBarTableWithSkill(t, enum.Brake, 0, true)
			x, y := b.attackerID, b.bystanderID
			hit := b.queue(t, y, x, 16, 0, false)
			b.next(t, hit)
			b.repel(t, hit, 3)
			b.next(t, b.queue(t, x, y, total, 0, true))
			chatBarrier(t, b.master, b.mc, b.pc, b.bc)
			known := total == 10
			check := func(known bool) {
				t.Helper()
				want := total
				if !known {
					want += 3
				}
				v := b.observerBars(t)
				row := barsByChar(v)[x]
				if v.Prices["action"] != want || !slices.Equal(row.ActionSpeeds, []int{want}) {
					t.Errorf("known %v prices %v, speeds %v, want %d", known, v.Prices, row.ActionSpeeds, want)
				}
				full, _ := fullStateFrom(t, "target", b.bc)
				if full.OpenTurn == nil || (full.OpenTurn.Action.Feint != nil) != known {
					t.Fatalf("known %v after reconnect, open %+v", known, full.OpenTurn)
				}
				if speed := full.OpenTurn.Action.Speed.RollCheck.Result; !known && (speed == nil || *speed != want) {
					t.Errorf("reconnected attack %+v, want %d", full.OpenTurn.Action.Speed.RollCheck, want)
				}
			}
			if open := lastTurnOpened(t, b.bc); (open.Action.Feint != nil) != known {
				t.Fatalf("unexpected recognition %+v", open.Action)
			}
			check(known)
			if !known {
				ck := lastOf[game.ActionChainUpdatedPayload](t, b.mc, game.MsgTypeActionChainUpdated).Chain.FeintChecks[0]
				sendWS(t, b.master, "edit_chain_test", map[string]any{"testId": ck.ID, "modifier": 80})
				if !b.bc.await("feint_perceived", 2*time.Second) {
					t.Fatalf("missing recognition %v", errorCodes(t, b.mc))
				}
				check(true)
			}
		})
	}
}

// Trocar o alvo de uma ação aberta só pode reaplicar o bônus que o
// golpe usou. O preço e o pagamento ficam no alvo da abertura.
func TestImitatedStrikeRetargetReadsOnlySpentModifiers(t *testing.T) {
	for _, fake := range []bool{false, true} {
		for _, move := range []int{0, 12} {
			for _, tc := range []struct {
				repelledFirst bool
				bonus, paid   int
			}{
				{false, 0, 14}, {true, 0, 14}, {false, 3, 14}, {true, 3, 17},
			} {
				name := fmt.Sprintf("feint_%t/move_%d/bonus_%d/repelled_first_%t", fake, move, tc.bonus, tc.repelledFirst)
				t.Run(name, func(t *testing.T) {
					b := newBarTableWithSkill(t, enum.Brake, 0, true)
					x, y := b.attackerID, b.victimID
					hit := b.queue(t, y, x, 16, 0, false)
					b.next(t, hit)
					b.repel(t, hit, tc.bonus)
					initial, other := b.npcID, y
					if tc.repelledFirst {
						initial, other = other, initial
					}
					strike := b.queue(t, x, initial, 14, move, fake)
					b.next(t, strike)
					chatBarrier(t, b.master, b.mc, b.pc, b.bc)
					open := lastTurnOpened(t, b.bc)
					if p := open.Action.Speed.RollCheck.Result; p == nil || *p != tc.paid || open.Action.Feint != nil {
						t.Fatalf("opening %+v, want attack of %d", open.Action, tc.paid)
					}
					realPaid, realMove, wantNext := tc.paid, move, 8
					if fake {
						realPaid, realMove, wantNext = 14, 0, 8+tc.bonus
					}
					checkPayment := func(bars game.BarsUpdatedPayload, a, m int) {
						t.Helper()
						var moves []int
						if m != 0 {
							moves = []int{m}
						}
						row := barsByChar(bars)[x]
						if bars.Prices["action"] != a || bars.Prices["move"] != m || !slices.Equal(row.ActionSpeeds, []int{a}) || !slices.Equal(row.MoveSpeeds, moves) {
							t.Errorf("prices %v, paid %v/%v, want %d/%d", bars.Prices, row.ActionSpeeds, row.MoveSpeeds, a, m)
						}
					}
					for _, edit := range []struct {
						target uuid.UUID
						speed  int
					}{{other, 14}, {initial, tc.paid}} {
						sendWS(t, b.master, "edit_action", map[string]any{"targetIds": []uuid.UUID{edit.target}})
						v := b.observerBars(t)
						full, _ := fullStateFrom(t, "observer", b.bc)
						if full.OpenTurn == nil || full.OpenTurn.ActionID != strike || full.OpenTurn.Action.Feint != nil || !slices.Equal(full.OpenTurn.Action.TargetID, []uuid.UUID{edit.target}) {
							t.Fatalf("retarget to %v failed: %v", edit.target, errorCodes(t, b.mc))
						}
						roll := full.OpenTurn.Action.Speed.RollCheck
						if roll.Result == nil {
							t.Fatal("missing attack speed after retarget")
						}
						if *roll.Result != edit.speed {
							t.Errorf("after retarget to %v, speed %d, want %d", edit.target, *roll.Result, edit.speed)
						}
						checkPayment(v, tc.paid, move)
						checkPayment(lastBarsUpdated(t, b.mc), realPaid, realMove)
						checkPayment(lastBarsUpdated(t, b.pc), realPaid, realMove)
					}
					b.next(t, uuid.Nil)
					next := b.queue(t, x, y, 8, 0, false)
					if got := queuedSpeed(t, b.mc, next); got != wantNext {
						t.Errorf("real follow-up speed %d, want %d", got, wantNext)
					}
				})
			}
		}
	}
}
