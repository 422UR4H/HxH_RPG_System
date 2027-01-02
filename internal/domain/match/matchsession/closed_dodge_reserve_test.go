package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A reserva precisa nascer de uma reação aberta na mesa. Os testes de consumo
// em duel_modifiers_test injetam uma reserva já existente.
func TestClosedDodgeReserveRequiresRace(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mode    enum.RoundMode
		evasion []int
		want    int
	}{
		{"free", enum.Free, []int{9, 4}, 0},
		{"race", enum.Race, []int{9, 4}, 5},
		{"race tie", enum.Race, []int{9, 9}, 0},
	} {
		for _, kind := range []action.ReactionKind{action.ReactClosedDodge, action.ReactClosedEscape} {
			t.Run(tc.name+"/"+string(kind), func(t *testing.T) {
				r := newDuelRig(t, tc.mode)
				attack := r.enqueue(t, r.py, presetAttack(r.y, [2]int{5, 5}, r.x))
				mustOpen(t, r.s)
				re := reactionBy(r.x, attack.GetID(), kind)
				re.Dodge.Attempts.Primary = []int{10, 8}
				re.Skills[0].Attempts.Primary = tc.evasion
				r.attach(t, r.px, re)
				_, res, err := r.s.OpenReaction(re.GetID())
				if err != nil {
					t.Fatal(err)
				}
				if got := dodgeTotalOf(t, res, r.x); got != tc.evasion[0]+tc.evasion[1] {
					t.Errorf("dodge %d, want lower of Reflex and Evasion", got)
				}
				payouts := res.CharacterResults[0].Payouts
				if tc.want == 0 && len(payouts) != 0 || tc.want != 0 && (len(payouts) != 1 || payouts[0].Amount != tc.want) {
					t.Errorf("preview payouts %+v, want reserve %d", payouts, tc.want)
				}
				// O turno aberto preserva o regime da prévia até a liquidação.
				assertModeRefusedWithOpenTurn(t, r.s, enum.Free)
				assertModeRefusedWithOpenTurn(t, r.s, enum.Race)
				if _, err := r.s.CloseOpenTurn(); err != nil {
					t.Fatal(err)
				}
				reserve := func(against uuid.UUID) int {
					return r.status(t, r.x).Ledger.TotalAmount(match.DimDodge, []uuid.UUID{against})
				}
				if got := reserve(r.y); got != 0 {
					t.Errorf("reserve against original attacker %d, want 0", got)
				}
				if got := reserve(r.z); got != tc.want {
					t.Errorf("reserve against third party %d, want %d", got, tc.want)
				}
				if tc.mode == enum.Free {
					if _, err := r.s.SetRoundMode(enum.Race); err != nil {
						t.Fatal(err)
					}
					if got := reserve(r.z); got != 0 {
						t.Errorf("race inherited reserve %d", got)
					}
				}
			})
		}
	}
}

func TestClosedEscapeKeepsReserveAfterRecovery(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	attack := r.enqueue(t, r.py, presetAttack(r.y, [2]int{5, 5}, r.x))
	mustOpen(t, r.s)
	dodge := reactionBy(r.x, attack.GetID(), action.ReactClosedDodge)
	dodge.Dodge.Attempts.Primary = []int{10, 8}
	dodge.Skills[0].Attempts.Primary = []int{9, 4}
	r.attach(t, r.px, dodge)
	if _, _, err := r.s.OpenReaction(dodge.GetID()); err != nil {
		t.Fatal(err)
	}
	mustCloseOpenTurn(t, r.s)

	// X ganhou 5 contra terceiros no último turno. Ao fechar o round, tira 10
	// na recuperação de 1 ponto de Atordoado e leva 9 para a próxima barra.
	r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{stunnedOf(r.x, 1)})
	r.s.SetRollSource(fixedSource{face: 5})
	if _, _, err := r.s.CloseRoundWithCharge(); err != nil {
		t.Fatal(err)
	}
	ledger := &r.status(t, r.x).Ledger
	assertBalance := func(reserve, credit int) {
		t.Helper()
		if ledger.TotalAmount(match.DimDodge, []uuid.UUID{r.y}) != 0 ||
			ledger.TotalAmount(match.DimDodge, []uuid.UUID{r.z}) != reserve || r.s.RecoveryBonus(r.x) != credit {
			t.Fatalf("ledger %+v, want reserve %d against Z only and credit %d", ledger.All(), reserve, credit)
		}
	}
	assertBalance(5, 9)

	// A fuga fechada gasta só a sobra. A padrão seguinte gasta a reserva,
	// que ainda vale para a própria fuga até a liquidação.
	for _, kind := range []action.ReactionKind{action.ReactClosedEscape, action.ReactEscape} {
		r.s.SetRollSource(fixedSource{face: 9})
		attack = r.enqueue(t, r.pz, presetAttack(r.z, [2]int{8, 8}, r.x))
		mustOpen(t, r.s)
		re := reactionBy(r.x, attack.GetID(), kind)
		re.Dodge.Attempts.Primary = []int{6, 6}
		wantReserve := 0
		if kind == action.ReactClosedEscape {
			re.Skills[0].Attempts.Primary = []int{6, 6}
			wantReserve = 5
		}
		assertEscape := func(phase string, res *service.TurnResolution) {
			t.Helper()
			cr := res.CharacterResults[0]
			if cr.Hit.Total != 16 || cr.Dodge.Total != 17 || !cr.Avoided || cr.Escape == nil || !cr.Escape.Escaped {
				t.Errorf("%s at %s: hit %d, dodge %d, escape %+v, want 17 against 16 and escape",
					kind, phase, cr.Hit.Total, cr.Dodge.Total, cr.Escape)
			}
		}
		assertEscape("attachment", r.attach(t, r.px, re))
		assertBalance(wantReserve, 0)
		if move := r.liveReaction(t, re.GetID()).Move.FinalSpeed; kind == action.ReactClosedEscape && move != 20 {
			t.Errorf("shift speed %d, want 11 + 9", move)
		}
		_, opened, err := r.s.OpenReaction(re.GetID())
		if err != nil {
			t.Fatal(err)
		}
		assertEscape("opening", opened)
		tr, err := r.s.CloseOpenTurn()
		if err != nil {
			t.Fatal(err)
		}
		assertEscape("closing", tr.ClosedResolution)
		assertBalance(wantReserve, 0)
		if _, err := r.s.CloseRound(); err != nil {
			t.Fatal(err)
		}
	}
}
