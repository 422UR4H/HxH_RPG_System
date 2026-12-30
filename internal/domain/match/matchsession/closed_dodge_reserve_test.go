package matchsession_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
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
