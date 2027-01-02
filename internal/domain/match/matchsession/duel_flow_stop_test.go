package matchsession_test

import (
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Os testes deste arquivo provam quando as mecânicas do fluxo disputado caem sem serem gastas
// (dono e PO, 2026-12-19, itens 2b e 2c): no fim de um round disputado em que o dono podia agir
// e não agiu nem reagiu (R2: "podia agir" é lido na barra de AÇÃO; R3: o round em que ganhou só
// conta se abriu turno depois), e quando a batalha acaba, a cena troca ou a partida acaba. O
// round livre nunca derruba no fechamento (R4).

// earnRepelBonus monta o duelo de TestDuelModifiers_RepelBonusReordersTheQueueInTime: Y ataca X
// a 9+9 = 18 (acerto 3+2), X repele com 9+9 (velocidade 18, margem 13: +13 contra Y). Com
// zFace > 0, Z põe uma ação nua a 2×zFace antes de o turno de Y abrir (o preço congela no menor).
// Devolve com o repelir aberto e o turno de Y ainda aberto: o bônus nasce no fechamento dele.
func earnRepelBonus(t *testing.T, r *duelRig, zFace int) {
	t.Helper()
	r.s.SetRollSource(fixedSource{face: 9})
	yAtk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{3, 2}, r.x))
	if zFace > 0 {
		r.s.SetRollSource(fixedSource{face: zFace})
		r.enqueue(t, r.pz, bareAction(r.z))
	}
	if opened := mustOpenNext(t, r.s).Opened; opened == nil || opened.ActionRef().GetActorID() != r.y {
		t.Fatal("first opener should be Y")
	}
	r.s.SetRollSource(fixedSource{face: 9})
	rep := repelTo(r.x, yAtk.GetID(), [2]int{9, 9})
	r.attach(t, r.px, rep)
	if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
		t.Fatalf("OpenReaction: %v", err)
	}
	r.s.TakeLedgerChanged()
}

// openNextOrCloseRound abre a próxima ação; quando nenhuma pode pagar, fecha o round (como a sala
// faz) e diz que fechou.
func openNextOrCloseRound(t *testing.T, s *matchsession.MatchSession) (closed bool) {
	t.Helper()
	tr, err := s.OpenNextAction()
	if err != nil {
		t.Fatalf("OpenNextAction: %v", err)
	}
	if !tr.NoActionCanPay {
		return false
	}
	if _, err := s.CloseRound(); err != nil {
		t.Fatalf("CloseRound: %v", err)
	}
	return true
}

func TestDuelFlowStop_RaceRoundClose(t *testing.T) {
	t.Run("X could act after earning and did nothing: the bonus is gone at the round close", func(t *testing.T) {
		// Z a 3+3 = 6: o preço congela em 6. X agiu uma vez (o repelir a 18), sobra 18 − 6 = 12 ≥ 6.
		r := newDuelRig(t, enum.Race)
		earnRepelBonus(t, r, 3)
		if openNextOrCloseRound(t, r.s) {
			t.Fatal("Z's action should open after Y's turn")
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("the bonus is born at the close of Y's turn")
		}
		r.s.TakeLedgerChanged()
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("the round should close after Z's turn")
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("X could act in a turn after earning and did not: the flow stopped for him")
		}
		if changed := r.s.TakeLedgerChanged(); !slices.Contains(changed, r.x) {
			t.Errorf("TakeLedgerChanged = %v, want X (dropped at the round close)", changed)
		}
	})

	t.Run("earned at the close of the round's last turn: kept (R3)", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		earnRepelBonus(t, r, 0)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("the round should close in the same open-next that closes Y's turn")
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("no turn opened after the bonus was born: X had no moment to act")
		}
	})

	t.Run("X already acted and the leftover is below the price: kept", func(t *testing.T) {
		// Z a 9+9 = 18: o preço congela em 18. O repelir de X a 18 deixa 18 − 18 = 0 < 18.
		r := newDuelRig(t, enum.Race)
		earnRepelBonus(t, r, 9)
		if openNextOrCloseRound(t, r.s) {
			t.Fatal("Z's action should open after Y's turn")
		}
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("the round should close after Z's turn")
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("X's bar could not pay a second action: he could not act")
		}
	})

	t.Run("a pure move after earning loses the repel bonus", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		earnRepelBonus(t, r, 3)
		r.s.SetRollSource(fixedSource{face: 5})
		mv := r.enqueue(t, r.px, pureMove(r.x))
		for !openNextOrCloseRound(t, r.s) {
		}
		if slices.ContainsFunc(r.s.PendingActions(), func(p *action.Action) bool { return p.GetID() == mv.GetID() }) {
			t.Fatal("X's pure move should have opened in the round")
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("a pure move is neither the repelling blow nor a neutral reaction: the bonus is lost")
		}
	})

	t.Run("a pure move keeps the parry penalty; a whole round of nothing then drops it", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.grant(t, r.x, parryPenalty(3))
		r.s.SetRollSource(fixedSource{face: 5})
		r.enqueue(t, r.pz, bareAction(r.z))
		mv := r.enqueue(t, r.px, pureMove(r.x))
		for !openNextOrCloseRound(t, r.s) {
		}
		if slices.ContainsFunc(r.s.PendingActions(), func(p *action.Action) bool { return p.GetID() == mv.GetID() }) {
			t.Fatal("X's pure move should have opened in the round")
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("a pure move does not spend the penalty, but it is acting: it is kept")
		}

		r.s.SetRollSource(fixedSource{face: 5})
		r.enqueue(t, r.pz, bareAction(r.z))
		for !openNextOrCloseRound(t, r.s) {
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the next round X could act and did nothing: the penalty is gone")
		}
	})

	t.Run("a pending action the gate refuses at the round close: kept", func(t *testing.T) {
		cases := []struct {
			name     string
			xPending bool
			wantKept bool
		}{
			{"with X's refused action waiting", true, true},
			{"without it (control)", false, false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				r := newDuelRig(t, enum.Race)
				r.grant(t, r.x, repelBonus(r.y, 7))
				// Y a 9+9 = 18 abre e congela o preço em 18.
				r.s.SetRollSource(fixedSource{face: 9})
				r.enqueue(t, r.py, bareAction(r.y))
				mustOpenNext(t, r.s)
				if tc.xPending {
					// Um ataque em Z a 1+1 = 2 (o bônus é contra Y): 0 + 2 < 18, o portão recusa.
					r.s.SetRollSource(fixedSource{face: 1})
					r.enqueue(t, r.px, attackOn(r.x, r.z))
				}
				if !openNextOrCloseRound(t, r.s) {
					t.Fatal("nothing else can pay: the round should close")
				}
				if got := r.holdsOwnAct(t, r.x); got != tc.wantKept {
					t.Errorf("bonus kept = %v, want %v", got, tc.wantKept)
				}
			})
		}
	})

	t.Run("prevented by a status, but the bar allowed: dropped", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.grant(t, r.x, repelBonus(r.y, 7))
		setEffects(r.s, r.x, kindOnly(r.x, statuseffect.KindStunned))
		r.s.SetRollSource(fixedSource{face: 9})
		r.enqueue(t, r.py, bareAction(r.y))
		mustOpenNext(t, r.s)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("the round should close after Y's turn")
		}
		// O round disputado contado também cobra o Atordoado (fase 3 dos testes): a recuperação que
		// zera os pontos põe a sobra no mesmo ledger. O que este caso olha é o bônus do repelir.
		if got := r.status(t, r.x).Ledger.TotalAmount(match.DimActionSpeed, []uuid.UUID{r.y}); got != 0 {
			t.Fatalf("did not act for any reason, a status included: the flow stopped for him (bonus %d left)", got)
		}
	})

	t.Run("a round with no turn opened does not count", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.grant(t, r.x, repelBonus(r.y, 7))
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("an empty Race round has nothing that can pay")
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("no turn opened: nobody had a moment to act")
		}
	})
}

func TestDuelFlowStop_FreeRoundCloseNeverDrops(t *testing.T) {
	r := newDuelRig(t, enum.Free)
	r.grant(t, r.x, repelBonus(r.y, 7))
	r.enqueue(t, r.py, bareAction(r.y))
	mustOpen(t, r.s)
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatalf("CloseOpenTurn: %v", err)
	}
	if _, err := r.s.CloseRound(); err != nil {
		t.Fatalf("CloseRound: %v", err)
	}
	if !r.holdsOwnAct(t, r.x) {
		t.Fatal("2b only runs at the close of a disputed round (R4)")
	}
}

// TestDuelFlowStop_FreeCloseResetsTheWindow: o fechamento do round livre não derruba (R4), mas a
// janela do round recomeça — o modificador ganho no livre enfrenta o 2b num round disputado
// seguinte, contado do início dele.
func TestDuelFlowStop_FreeCloseResetsTheWindow(t *testing.T) {
	// raceRoundWithOneTurnByY troca o round novo para disputado, abre uma ação de Y e fecha o round.
	raceRoundWithOneTurnByY := func(t *testing.T, r *duelRig) {
		t.Helper()
		if _, err := r.s.SetRoundMode(enum.Race); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		r.s.SetRollSource(fixedSource{face: 9})
		r.enqueue(t, r.py, bareAction(r.y))
		mustOpenNext(t, r.s)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("the Race round should close after Y's turn")
		}
	}
	closeFreeRound := func(t *testing.T, r *duelRig) {
		t.Helper()
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		if _, err := r.s.CloseRound(); err != nil {
			t.Fatalf("CloseRound: %v", err)
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("a Free close never drops (R4)")
		}
	}

	t.Run("earned late in a Free round, then a Race round where X does nothing: dropped", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		// Ganho no turno 5 do round livre; o round disputado seguinte terá só 1 turno.
		r.status(t, r.x).Ledger.AddEarned(repelBonus(r.y, 7), 5)
		r.enqueue(t, r.py, bareAction(r.y))
		mustOpen(t, r.s)
		closeFreeRound(t, r)
		raceRoundWithOneTurnByY(t, r)
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the Race round counts from its start: X could act and did nothing")
		}
	})

	t.Run("a pure move in a Free round, then a Race round where X does nothing: dropped", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		// A penalidade: a fuga e o movimento puro perdem o bônus do repelir, mas só contam como
		// "agiu" para ela.
		r.grant(t, r.x, parryPenalty(3))
		r.enqueue(t, r.px, pureMove(r.x))
		mustOpen(t, r.s)
		closeFreeRound(t, r)
		raceRoundWithOneTurnByY(t, r)
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the pure move was acting in the Free round, not in the Race one")
		}
	})
}

func TestDuelFlowStop_BattleEnds(t *testing.T) {
	t.Run("Race → Free drops it and re-derives X's queued action without it", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.grant(t, r.x, repelBonus(r.y, 7))
		r.grant(t, r.x, dodgeReserve(r.y, 5))
		// Um preço alto congelado primeiro, para o ataque de X ficar na fila.
		r.s.SetRollSource(fixedSource{face: 9})
		r.enqueue(t, r.py, bareAction(r.y))
		mustOpenNext(t, r.s)
		r.s.SetRollSource(fixedSource{face: 2})
		xAtk := r.enqueue(t, r.px, attackOn(r.x, r.y))
		if xAtk.Speed.Result != 4+7 {
			t.Fatalf("queued speed = %d, want %d", xAtk.Speed.Result, 4+7)
		}
		mustCloseOpenTurn(t, r.s)
		if _, err := r.s.SetRoundMode(enum.Free); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the battle ended: the flow stopped")
		}
		if xAtk.Speed.Result != 4 {
			t.Errorf("queued speed after the battle = %d, want 4 — the rolled dice stay, the bonus goes", xAtk.Speed.Result)
		}
		if changed := r.s.TakeLedgerChanged(); !slices.Contains(changed, r.x) {
			t.Errorf("TakeLedgerChanged = %v, want X", changed)
		}
		editCheck(t, r.s, xAtk, action.FieldHit, action.RollCondition{Modifier: 1})
		if xAtk.Speed.Result != 4 || !slices.Equal(xAtk.Speed.Attempts.Primary, []int{2, 2}) {
			t.Fatalf("speed after hit edit = %+v, want the original 2 + 2 without the duel bonus", xAtk.Speed)
		}
		other := r.enqueue(t, r.py, bareAction(r.y))
		if mustOpen(t, r.s).ActionRef().GetID() != other.GetID() {
			t.Fatal("the new passive 11 must open before the rolled 4")
		}
	})

	t.Run("Free → Race keeps it", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		if _, err := r.s.SetRoundMode(enum.Race); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("a battle starting does not stop the flow")
		}
	})

	t.Run("a scene change drops it and re-derives the queue", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		xAtk := r.enqueue(t, r.px, attackOn(r.x, r.y))
		if xAtk.Speed.Result != freeSpeed+7 {
			t.Fatalf("queued speed = %d, want %d", xAtk.Speed.Result, freeSpeed+7)
		}
		if _, _, _, err := r.s.ChangeScene(enum.Roleplay, "x", matchsession.SceneClose{}); err != nil {
			t.Fatalf("ChangeScene: %v", err)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the scene changed: the flow stopped")
		}
		if xAtk.Speed.Result != freeSpeed {
			t.Errorf("queued speed after the scene change = %d, want %d", xAtk.Speed.Result, freeSpeed)
		}
		if changed := r.s.TakeLedgerChanged(); !slices.Contains(changed, r.x) {
			t.Errorf("TakeLedgerChanged = %v, want X", changed)
		}
	})

	t.Run("the match end drops it", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		real := time.Now()
		storyAt := r.s.Clock().Now(real).Add(time.Second)
		if _, err := r.s.EndMatchAt(storyAt, true, real); err != nil {
			t.Fatalf("EndMatchAt: %v", err)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the match ended: the flow stopped")
		}
	})
}
