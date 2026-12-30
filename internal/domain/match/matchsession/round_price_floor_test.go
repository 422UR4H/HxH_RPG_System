package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestPriceFloorCadence(t *testing.T) {
	for _, tc := range []struct {
		name          string
		control, idle bool
	}{
		{"book", false, false},
		{"waiting in queue with control", true, false},
		{"standing still with control", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t)
			if _, err := f.s.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			chars := append(slices.Clone(f.chars), f.npc)
			owners := append(slices.Clone(f.players), f.master)
			speeds := []int{1, 10, 12, 13}
			if tc.control {
				// Sem A, a menor seria 10. O controle mantém o preço em 4 nos dois cenários.
				extra := uuid.New()
				if err := f.s.AddNPC(extra, buildPlainSheet(t), f.master); err != nil {
					t.Fatal(err)
				}
				chars = append(chars, extra)
				owners = append(owners, f.master)
				speeds = append(speeds, 4)
			}
			if tc.idle {
				// A passiva de A cai de 11 para 1. Só há declaração nos rounds em que age.
				weak := effectOf(chars[0], statuseffect.KindWeakened, statuseffect.Params{Penalty: 10})
				weak.Aptitude = statuseffect.AptitudePhysical
				changeStatus(f.s, chars[0], weak)
			}
			enqueue := func(i int) *action.Action {
				t.Helper()
				a := bareAction(chars[i])
				if err := f.s.EnqueueAction(owners[i], a); err != nil {
					t.Fatal(err)
				}
				if delta := speeds[i] - a.Speed.Result; delta != 0 {
					edit := conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: delta})
					if _, err := f.s.ApplyMasterAction(edit, f.master); err != nil {
						t.Fatal(err)
					}
				}
				if a.Speed.Result != speeds[i] {
					t.Fatalf("actor %d, speed got %d want %d", i, a.Speed.Result, speeds[i])
				}
				return a
			}
			pending := make([]*action.Action, len(chars))
			var played []int
			for r := 1; r <= 8; r++ {
				carry, _ := f.s.BarState(chars[0], action.BarAction)
				for i, a := range pending {
					if a == nil {
						if i != 0 || !tc.idle || carry+float64(speeds[i]) >= 4 {
							pending[i] = enqueue(i)
						}
					} else if !f.s.IsQueued(a.GetID()) || a.Speed.Result != speeds[i] {
						t.Fatalf("round %d: missing or changed actor %d", r, i)
					}
				}
				if got := f.s.BarsView(true).Provisional[action.BarAction]; got != 4 {
					t.Fatalf("round %d: provisional price %d, want 4", r, got)
				}
				for turn := 0; ; turn++ {
					if turn > 40 {
						t.Fatal("unexpected number of actions")
					}
					tr, err := f.s.OpenNextAction()
					if err != nil {
						t.Fatal(err)
					}
					if tr.NoActionCanPay {
						break
					}
					if tr.Opened == nil {
						t.Fatal("missing turn")
					}
					a := tr.Opened.ActionRef()
					i := slices.Index(chars, a.GetActorID())
					if i < 0 || pending[i] == nil || pending[i].GetID() != a.GetID() || a.Speed.Result != speeds[i] {
						t.Fatalf("bad opening, actor %d", i)
					}
					if r == 1 && turn == 0 && i != 3 {
						t.Fatalf("first actor %d, want D", i)
					}
					if i == 0 {
						played = append(played, r)
						if tc.idle {
							pending[i] = nil
							continue
						}
					}
					pending[i] = enqueue(i)
				}
				if got := f.s.RoundPrices()[action.BarAction]; got != 4 {
					t.Fatalf("round %d: frozen price %d, want 4", r, got)
				}
				if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
					t.Fatal(err)
				}
				after, _ := f.s.BarState(chars[0], action.BarAction)
				if want := float64(r % 4); after != want {
					t.Errorf("round %d: carry %.1f, want %.1f", r, after, want)
				}
			}
			if !slices.Equal(played, []int{4, 8}) {
				t.Errorf("A acted in rounds %v, want [4 8]", played)
			}
		})
	}
}

func TestPriceFloorForFeintView(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(&scriptedFaces{faces: []int{8, 9, 1, 2, 6, 6, 6, 7}})
	a := fakeAttack(r.x, r.y)
	a.Move = dashBy(r.x).Move
	r.enqueue(t, r.px, a)
	other := r.enqueue(t, r.py, dashBy(r.y))
	if a.Move.FinalSpeed != 3 || other.Move.FinalSpeed != 13 {
		t.Fatalf("move speeds %d, %d", a.Move.FinalSpeed, other.Move.FinalSpeed)
	}
	mustOpen(t, r.s)
	if got := r.s.PlayerBarsView(r.pz, func(uuid.UUID) bool { return true }).Prices[action.BarMove]; got != 4 {
		t.Errorf("shown price %d, want 4", got)
	}
	if got := r.s.RoundPrices()[action.BarMove]; got != 13 {
		t.Errorf("real price %d, want 13", got)
	}
}

func TestIdleSpeedDoesNotSetPriceOrRollDice(t *testing.T) {
	f := newChainFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	id := f.chars[0]
	weak := effectOf(id, statuseffect.KindWeakened, statuseffect.Params{Penalty: 10})
	weak.Aptitude = statuseffect.AptitudePhysical
	changeStatus(f.s, id, weak)
	if err := f.s.EnqueueAction(f.players[1], bareAction(f.chars[1])); err != nil {
		t.Fatal(err)
	}
	rolls := f.src.rolls
	mustOpen(t, f.s)
	if got := f.s.RoundPrices()[action.BarAction]; got != 10 {
		t.Fatalf("price includes idle character: %d, want 10", got)
	}
	if tr, err := f.s.OpenNextAction(); err != nil || !tr.NoActionCanPay {
		t.Fatalf("unexpected turn %v, %v", tr, err)
	}
	if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.BarState(id, action.BarAction); got != 1 {
		t.Errorf("carry %v, want 1", got)
	}
	if got, _ := f.s.BarState(id, action.BarMove); got != 0 {
		t.Errorf("unpriced move carry %v", got)
	}
	if f.src.rolls != rolls {
		t.Errorf("unexpected dice %d", f.src.rolls-rolls)
	}
}

func TestIdleSpeedReadsEachSkillOnTheSheet(t *testing.T) {
	f := newSkillTestFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	id := f.chars[0]
	f.raise(t, id, enum.Brake)
	// Os preços altos isolam o limite da ficha nas duas barras.
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		f.s.GetActiveRound().FreezePrice(bar, 100)
	}
	if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
		t.Fatal(err)
	}
	for bar, skill := range map[action.Bar]enum.SkillName{action.BarAction: enum.Legerity, action.BarMove: enum.Brake} {
		value, err := f.sheets[id].GetValueForTestOfSkill(skill)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := f.s.BarState(id, bar); got != float64(value+11) {
			t.Errorf("bar %v carry %v, want %v", bar, got, value+11)
		}
	}
}

func TestIdleCreditUsesNextActionAcrossBothBars(t *testing.T) {
	f := newSkillTestFixture(t)
	if _, err := f.s.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	a, b := f.chars[0], f.chars[1]
	// Combinada 3/1 tem chave 1. A ação simples de chave 2 vem antes dela.
	for _, tc := range []struct {
		owner uuid.UUID
		act   *action.Action
		speed int
	}{
		{f.players[0], attackMoveBy(a, b), 3},
		{f.players[0], bareAction(a), 2},
		{f.players[1], bareAction(b), 16},
	} {
		if err := f.s.EnqueueAction(tc.owner, tc.act); err != nil {
			t.Fatal(err)
		}
		edit := conditionOn(tc.act.GetID(), action.FieldSpeed, action.RollCondition{Modifier: tc.speed - tc.act.Speed.Result})
		if tc.act.Move != nil {
			edit.Conditions = append(edit.Conditions, action.ConditionEdit{Field: action.FieldMoveSpeed, Condition: action.RollCondition{Modifier: 1 - tc.act.Move.FinalSpeed}})
		}
		if _, err := f.s.ApplyMasterAction(edit, f.master); err != nil {
			t.Fatal(err)
		}
	}
	mustOpen(t, f.s)
	if got := f.s.RoundPrices()[action.BarAction]; got != 4 {
		t.Fatalf("price %d, want 4", got)
	}
	if tr, err := f.s.OpenNextAction(); err != nil || !tr.NoActionCanPay {
		t.Fatalf("unexpected opening %v %v", tr, err)
	}
	if _, _, err := f.s.CloseRoundWithCharge(); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.BarState(a, action.BarAction); got != 2 {
		t.Errorf("action credit %v, want 2", got)
	}
	if got, _ := f.s.BarState(a, action.BarMove); got != 1 {
		t.Errorf("move credit %v, want 1", got)
	}
}
