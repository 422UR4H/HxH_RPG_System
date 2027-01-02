package matchsession_test

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
)

// A Visão passiva de 11 não reconhece as fintas deste sorteio. O movimento
// tem a velocidade do ataque, para a combinação não mudar a disputa.
func TestWaitingCreditMatchesRandomOpenings(t *testing.T) {
	const seed, games = 20270102, 32
	for _, combined := range []bool{false, true} {
		for _, fake := range []bool{false, true} {
			t.Run(fmt.Sprintf("combined_%t/feint_%t", combined, fake), func(t *testing.T) {
				rng := rand.New(rand.NewSource(seed))
				faster, mismatches := 0, 0
				for i := range games {
					r := newDuelRig(t, enum.Race)
					r.s.SetRollSource(fixedSource{face: 10})
					r.enqueue(t, r.py, attackMoveBy(r.y, r.z))
					mustOpen(t, r.s)
					first, second := 12+rng.Intn(8), 12+rng.Intn(8)
					if second > first {
						faster++
					}
					strike := func(speed int, feint, move bool) *action.Action {
						a := attackOn(r.x, r.z)
						if feint {
							a.Feint = &action.RollCheck{}
						}
						faces := []int{speed / 2, speed - speed/2}
						if move {
							a.Move = dashBy(r.x).Move
							faces = append(faces, faces...)
						}
						r.s.SetRollSource(&scriptedFaces{faces: append(faces, 2, 3, 2, 2, 2)})
						return r.enqueue(t, r.px, a)
					}
					a, b := strike(first, fake, combined), strike(second, false, false)
					closeRoundWhenNoActionCanPay(t, r.s)
					credit := charView(t, r.s.PlayerBarsView(r.pz, nil), r.x).Action.Carry
					opened := mustOpen(t, r.s)
					want, speed := a, first
					if !fake && second > first {
						want, speed = b, second
					}
					if opened == nil || opened.ActionRef().GetID() != want.GetID() {
						t.Fatalf("game %d: wrong opening for %d/%d", i, first, second)
					}
					shown := r.s.ProjectOpenAction(r.pz, *opened.ActionRef(), service.Viewer{})
					if shown.Feint != nil || shown.Speed.Result != speed {
						t.Fatalf("game %d: shown strike %+v, want %d", i, shown, speed)
					}
					if credit != float64(speed) {
						mismatches++
					}
				}
				t.Logf("seed %d, games %d, faster follow-ups %d, mismatches %d", seed, games, faster, mismatches)
				if mismatches > 0 {
					t.Errorf("waiting credit contradicted %d openings", mismatches)
				}
			})
		}
	}
}

// X ainda tinha +5 contra Z quando repeliu Y. A resposta perde o
// bônus antigo e rende +3 contra Y. Só a próxima espera usa o novo.
func TestReaderReplacesRepelBonusOnReaction(t *testing.T) {
	for _, againstY := range []bool{false, true} {
		t.Run(fmt.Sprintf("against_Y_%t", againstY), func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.grant(t, r.x, repelBonus(r.z, 5))
			r.s.SetRollSource(fixedSource{face: 8})
			hit := r.enqueue(t, r.py, presetAttack(r.y, [2]int{3, 2}, r.x))
			openSequence(t, r, hit)
			rep := repelTo(r.x, hit.GetID(), [2]int{4, 4})
			r.attach(t, r.px, rep)
			if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
				t.Fatal(err)
			}
			closeRoundWhenNoActionCanPay(t, r.s)
			r.s.SetRollSource(fixedSource{face: 10})
			openSequence(t, r, r.enqueue(t, r.py, attackMoveBy(r.y, r.z)))
			r.s.SetRollSource(fixedSource{face: 4})
			target, want := r.z, 8
			if againstY {
				target, want = r.y, 11
			}
			q := r.enqueue(t, r.px, attackOn(r.x, target))
			if q.Speed.Result != want {
				t.Fatalf("strike speed %d, want %d", q.Speed.Result, want)
			}
			closeRoundWhenNoActionCanPay(t, r.s)
			real, _ := r.s.BarState(r.x, action.BarAction)
			owner := charView(t, r.s.PlayerBarsView(r.px, nil), r.x).Action.Carry
			if real != float64(want) || owner != real {
				t.Errorf("actual %g, owner %g, want %d", real, owner, want)
			}
		})
	}
}

// O movimento aproveita a vez e repassa −9 ao próximo golpe. Um
// repelir entre os dois encerra o elo, inclusive na conta do dono.
func TestReaderMarginAfterMoveAndReaction(t *testing.T) {
	for _, repel := range []bool{false, true} {
		t.Run(fmt.Sprintf("repel_%t", repel), func(t *testing.T) {
			r := moveKeepsMargin(t)
			hit := r.enqueue(t, r.pz, sequenceAction(r.z, r.x, 12, false))
			if _, err := r.s.PullAction(hit.GetID()); err != nil {
				t.Fatal(err)
			}
			want := 11
			if repel {
				rep := repelTo(r.x, hit.GetID(), [2]int{5, 5})
				r.attach(t, r.px, rep)
				if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
					t.Fatal(err)
				}
				want = 20
			}
			next := sequenceAction(r.x, r.y, 20, false)
			next.Move = dashBy(r.x).Move
			r.enqueue(t, r.px, next)
			if next.Speed.Result != want {
				t.Fatalf("strike speed %d, want %d", next.Speed.Result, want)
			}
			closeRoundWhenNoActionCanPay(t, r.s)
			openSequence(t, r, r.enqueue(t, r.py, sequenceAction(r.y, r.z, 40, false)))
			price := r.s.RoundPrices()[action.BarAction]
			owner := r.s.PlayerBarsView(r.px, nil).Prices[action.BarAction]
			if price != want || owner != want {
				t.Errorf("price %d, owner %d, want %d", price, owner, want)
			}
		})
	}
}

// A finta de 12 deixa passar o bônus para o golpe vinculado de 16.
// Só o ataque aparente de 12 usa +3 na espera de quem vê a imitação.
func TestImitatedStrikeWaitUsesProjectedSpeedBeforeItsFollowUp(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.grant(t, r.x, repelBonus(r.y, 3))
	r.s.SetRollSource(fixedSource{face: 10})
	openSequence(t, r, r.enqueue(t, r.py, attackMoveBy(r.y, r.z)))
	r.s.SetRollSource(fixedSource{face: 6})
	first := r.enqueue(t, r.px, fakeAttack(r.x, r.y))
	r.s.SetRollSource(fixedSource{face: 8})
	next := r.enqueue(t, r.px, attackOn(r.x, r.y))
	closeRoundWhenNoActionCanPay(t, r.s)
	real, _ := r.s.BarState(r.x, action.BarAction)
	target := charView(t, r.s.PlayerBarsView(r.py, nil), r.x).Action.Carry
	if real != 12 || target != 15 || next.Speed.Result != 19 {
		t.Fatalf("actual %g, target %g, following strike %d, want 12, 15 and 19", real, target, next.Speed.Result)
	}
	openSequence(t, r, first)
}
