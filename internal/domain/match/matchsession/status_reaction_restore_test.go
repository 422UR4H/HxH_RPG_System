package matchsession_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A reação que um status desfeito no turno trocou volta como estava (D3, revisão final): o
// mesmo id, os mesmos dados, o mesmo lugar — revalidada contra o turno de agora, nunca repetida.

func reactionIDsOf(t *testing.T, f *defaultFixture) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	for _, r := range f.turn.GetReactions() {
		out = append(out, r.GetID())
	}
	return out
}

// stunAndDropB atordoa B e refaz as pendências dele; devolve as reações trocadas.
func stunAndDropB(t *testing.T, f *defaultFixture, extra ...statuseffect.Effect) []matchsession.ReactionDrop {
	t.Helper()
	setEffects(f.session, f.b, append([]statuseffect.Effect{kindOnly(f.b, statuseffect.KindStunned)}, extra...)...)
	_, swapped := f.session.DropRefusedByStatusWithReactions(f.b)
	return swapped
}

// undoStun tira o Atordoado de B (os outros efeitos ficam) e refaz as pendências, como a
// remoção faz antes do desfazer.
func undoStun(f *defaultFixture, keep ...statuseffect.Effect) {
	setEffects(f.session, f.b, keep...)
	f.session.DropRefusedByStatusWithReactions(f.b)
}

func TestRestoreSwappedReactions_ComesBackWithTheSameIDAndValues(t *testing.T) {
	f := newDefaultFixture(t)
	bDodge, err := f.react(t, f.playerB, f.b, action.ReactDodge)
	if err != nil {
		t.Fatalf("B dodge: %v", err)
	}
	if _, err := f.react(t, f.playerC, f.c, action.ReactDodge); err != nil {
		t.Fatalf("C dodge: %v", err)
	}
	live := f.turn.ReactionRef(bDodge.GetID())
	if live == nil || live.Dodge.Attempts.IsEmpty() {
		t.Fatalf("B's dodge = %+v, want rolled", live)
	}
	want := *live
	order := reactionIDsOf(t, f)

	swapped := stunAndDropB(t, f)
	if len(swapped) != 1 || swapped[0].Reaction.GetID() != bDodge.GetID() {
		t.Fatalf("swapped = %+v, want B's dodge", swapped)
	}
	if f.turn.ReactionRef(bDodge.GetID()) != nil {
		t.Fatal("B's dodge is still on the turn under the stun")
	}
	undoStun(f)
	seat := f.turn.SeatedFor(f.b)
	if seat == nil || seat.ReactionKind != action.ReactDefault {
		t.Fatalf("after the removal B seated = %+v, want the default", seat)
	}
	// SeatedFor aponta para dentro do turno: o id é lido agora, antes de o turno mudar.
	seatID := seat.GetID()
	f.session.TakeAnchorMoves()

	restored, refused := f.session.RestoreSwappedReactions(swapped)
	if len(refused) != 0 {
		t.Fatalf("refused = %+v, want none", refused)
	}
	if len(restored) != 1 || restored[0].Reaction.GetID() != bDodge.GetID() || restored[0].Replaced != seatID {
		t.Fatalf("restored = %+v, want B's dodge in place of the seat %s", restored, seatID)
	}
	got := f.turn.ReactionRef(bDodge.GetID())
	if got == nil {
		t.Fatal("B's dodge did not come back")
	}
	if f.turn.IsSeated(got.GetID()) {
		t.Fatal("B's own dodge came back as a seat")
	}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("restored = %+v, want exactly %+v", *got, want)
	}
	if f.turn.SeatedFor(f.b) != nil {
		t.Fatal("the seat stayed next to the restored reaction")
	}
	if now := reactionIDsOf(t, f); !slices.Equal(now, order) {
		t.Fatalf("reactions = %v, want the original order %v", now, order)
	}
	// A âncora que tinha seguido a reação para a sentada volta com ela.
	moves := f.session.TakeAnchorMoves()
	if len(moves) != 1 || moves[0].From != seatID || moves[0].To != bDodge.GetID() || moves[0].TurnID != f.turn.GetID() {
		t.Fatalf("anchor moves = %+v, want the seat → B's dodge", moves)
	}
	if again, refused := f.session.RestoreSwappedReactions(swapped); len(again) != 0 || len(refused) != 1 {
		t.Fatalf("second restore = %+v / %+v, want one refusal (idempotent)", again, refused)
	}
	if _, err := f.session.CloseOpenTurn(); err != nil {
		t.Fatalf("CloseOpenTurn: %v", err)
	}
}

func TestRestoreSwappedReactions_ASeatComesBackWithTheMastersEdits(t *testing.T) {
	f := newDefaultFixture(t)
	seat := f.turn.SeatedFor(f.b)
	if seat == nil {
		t.Fatal("B has no seat")
	}
	seatID := seat.GetID()
	swapped := stunAndDropB(t, f)
	if len(swapped) != 1 || swapped[0].Reaction.GetID() != seatID {
		t.Fatalf("swapped = %+v, want B's seated default", swapped)
	}
	undoStun(f)
	if s := f.turn.SeatedFor(f.b); s == nil || s.GetID() == seatID {
		t.Fatalf("after the removal B seated = %+v, want a fresh default", s)
	}
	restored, refused := f.session.RestoreSwappedReactions(swapped)
	if len(refused) != 0 || len(restored) != 1 {
		t.Fatalf("restore = %+v / %+v, want the seat back", restored, refused)
	}
	if s := f.turn.SeatedFor(f.b); s == nil || s.GetID() != seatID {
		t.Fatalf("B seated = %+v, want the original seat %s back as a seat", s, seatID)
	}
}

func TestRestoreSwappedReactions_RefusedWhenTheReactorSentAnother(t *testing.T) {
	f := newDefaultFixture(t)
	bDodge, err := f.react(t, f.playerB, f.b, action.ReactDodge)
	if err != nil {
		t.Fatalf("B dodge: %v", err)
	}
	swapped := stunAndDropB(t, f)
	// Atordoado, B só pode mandar um nothing — que é dele, não da sessão.
	resent, err := f.react(t, f.playerB, f.b, action.ReactNothing)
	if err != nil {
		t.Fatalf("B nothing: %v", err)
	}
	undoStun(f)
	restored, refused := f.session.RestoreSwappedReactions(swapped)
	if len(restored) != 0 || len(refused) != 1 || refused[0].ReactionID != bDodge.GetID() {
		t.Fatalf("restore = %+v / %+v, want B's dodge refused", restored, refused)
	}
	if !strings.Contains(refused[0].Reason, "outra reação") {
		t.Fatalf("reason = %q, want it to say B sent another reaction", refused[0].Reason)
	}
	if f.turn.ReactionRef(resent.GetID()) == nil || f.turn.ReactionRef(bDodge.GetID()) != nil {
		t.Fatal("the reaction B re-sent must stay, the old one must not come back")
	}
}

func TestRestoreSwappedReactions_RefusedWhileAnotherStatusBlocksIt(t *testing.T) {
	f := newDefaultFixture(t)
	bDodge, err := f.react(t, f.playerB, f.b, action.ReactDodge)
	if err != nil {
		t.Fatalf("B dodge: %v", err)
	}
	para := paralyzedIn(f.b, statuseffect.DomainDodge)
	swapped := stunAndDropB(t, f, para)
	undoStun(f, para)
	restored, refused := f.session.RestoreSwappedReactions(swapped)
	if len(restored) != 0 || len(refused) != 1 {
		t.Fatalf("restore = %+v / %+v, want one refusal", restored, refused)
	}
	if !slices.Equal(refused[0].BlockedBy, []statuseffect.Kind{statuseffect.KindParalyzed}) {
		t.Fatalf("blocked by = %v, want [paralyzed]", refused[0].BlockedBy)
	}
	if refused[0].Drop.Reaction.GetID() != bDodge.GetID() {
		t.Fatalf("the refusal must carry the drop back, got %+v", refused[0].Drop)
	}
	// Sem o Paralisado, o mesmo registro devolve a esquiva.
	undoStun(f)
	if restored, _ := f.session.RestoreSwappedReactions([]matchsession.ReactionDrop{refused[0].Drop}); len(restored) != 1 {
		t.Fatalf("restore after the second removal = %+v, want B's dodge", restored)
	}
}

func TestRestoreSwappedReactions_RefusedOnceTheTurnIsNoLongerOpen(t *testing.T) {
	f := newDefaultFixture(t)
	if _, err := f.react(t, f.playerB, f.b, action.ReactDodge); err != nil {
		t.Fatalf("B dodge: %v", err)
	}
	swapped := stunAndDropB(t, f)
	undoStun(f)
	if _, err := f.session.CloseOpenTurn(); err != nil {
		t.Fatalf("CloseOpenTurn: %v", err)
	}
	restored, refused := f.session.RestoreSwappedReactions(swapped)
	if len(restored) != 0 || len(refused) != 1 || !strings.Contains(refused[0].Reason, "turno") {
		t.Fatalf("restore = %+v / %+v, want a refusal naming the turn", restored, refused)
	}
}

func TestRestoreSwappedReactions_RefusedWhenTheSeatInItsPlaceWasOpened(t *testing.T) {
	f := newDefaultFixture(t)
	if _, err := f.react(t, f.playerB, f.b, action.ReactDodge); err != nil {
		t.Fatalf("B dodge: %v", err)
	}
	swapped := stunAndDropB(t, f)
	seat := f.turn.SeatedFor(f.b)
	if _, _, err := f.session.OpenReaction(seat.GetID()); err != nil {
		t.Fatalf("OpenReaction: %v", err)
	}
	undoStun(f)
	restored, refused := f.session.RestoreSwappedReactions(swapped)
	if len(restored) != 0 || len(refused) != 1 || !strings.Contains(refused[0].Reason, "abriu") {
		t.Fatalf("restore = %+v / %+v, want a refusal: the master opened the seat", restored, refused)
	}
}

func checkPendingRepel(t *testing.T, res *service.TurnResolution, id uuid.UUID, margin, balance int) {
	t.Helper()
	cr := res.CharacterResults[0]
	if cr.ReactionID != id || cr.ReactionOpened {
		t.Fatalf("esperava a reação %v ainda não aberta, recebi %v, aberta %t", id, cr.ReactionID, cr.ReactionOpened)
	}
	if cr.Ladder.Margin != margin || len(cr.Payouts) != 1 || cr.Payouts[0].Amount != balance {
		t.Errorf("margem %d, saldo %+v, esperados %+d e %+d", cr.Ladder.Margin, cr.Payouts, margin, balance)
	}
}

// A velocidade de ação vem da pendente editada (8 + 8 + 2). O Repelir
// é outro teste (8 + 9 contra 12). Lento pede um dado em cada um.
func TestRestoreSwappedReactions_RepelReadsCurrentStatuses(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		slow, editTaste, undoSlow bool
	}{
		{name: "undo stun alone"},
		{name: "slow entered while the reaction was out", slow: true},
		{name: "editing taste cannot change the balance", slow: true, editTaste: true},
		{name: "undo slow before closing", slow: true, undoSlow: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDuelRig(t, enum.Race)
			d.s.SetRollSource(fixedSource{face: 8})
			attack := d.enqueue(t, d.py, presetAttack(d.y, [2]int{6, 6}, d.x))
			turn := mustOpen(t, d.s)
			queued := d.enqueue(t, d.px, attackOn(d.x, d.y))
			master := uuid.New()
			edit := conditionOn(queued.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 2})
			if _, err := d.s.ApplyMasterAction(edit, master); err != nil {
				t.Fatal(err)
			}
			rep := repelTo(d.x, attack.GetID(), [2]int{8, 9})
			d.attach(t, d.px, rep)
			id := rep.GetID()
			check := func(res *service.TurnResolution, speed, margin, balance int) {
				t.Helper()
				checkPendingRepel(t, res, id, margin, balance)
				if got := turn.ReactionRef(id).Speed.Result; got != speed {
					t.Errorf("velocidade %d, esperada %d", got, speed)
				}
				if _, paid := d.s.BarState(d.x, action.BarAction); !slices.Equal(paid, []int{18}) {
					t.Errorf("barra de ação %v, esperada [18]", paid)
				}
			}
			check(d.s.PeekTurnResolution(turn), 18, 5, 7)

			stun := kindOnly(d.x, statuseffect.KindStunned)
			taste := effectOf(d.x, statuseffect.KindSense, statuseffect.Params{Level: statuseffect.SenseImpaired, Penalty: 1})
			taste.Sense = statuseffect.SenseTaste
			setEffects(d.s, d.x, taste, stun)
			_, drops := d.s.DropRefusedByStatusWithReactions(d.x)
			if len(drops) != 1 || turn.ReactionRef(id) != nil {
				t.Fatal("o Atordoado deveria tirar o repelir do turno")
			}
			remaining := []statuseffect.Effect{taste}
			speed, margin, balance, rolls := 18, 5, 7, 0
			if tc.slow {
				remaining = append(remaining, slowedOf(d.x, 1))
				changeStatus(d.s, d.x, append(remaining, stun)...)
				// Velocidade 8 + 2 + 2. Aparo por 8 + 2 − 12. Saldo −2 + (12 − 16).
				speed, margin, balance, rolls = 12, -2, -6, 2
			}
			changeStatus(d.s, d.x, remaining...)
			seat := turn.SeatedFor(d.x)
			if seat == nil {
				t.Fatal("faltou a reação padrão antes da devolução")
			}
			seatID := seat.GetID()
			src := &countingSource{face: 2}
			d.s.SetRollSource(src)
			back, refused := d.s.RestoreSwappedReactions(drops)
			if len(refused) != 0 || len(back) != 1 || back[0].Reaction.GetID() != id || back[0].Seated || back[0].Replaced != seatID {
				t.Fatalf("devolução %+v, recusas %+v", back, refused)
			}
			if got := back[0].Reaction.Speed.Result; got != speed {
				t.Errorf("velocidade na devolução %d, esperada %d", got, speed)
			}
			check(d.s.ResolveOpenTurn(), speed, margin, balance)
			live := d.liveReaction(t, id)
			if !slices.Equal(live.ConsumedActionIDs, []uuid.UUID{queued.GetID()}) || turn.IsSeated(id) {
				t.Errorf("consumo %v, sentada %t", live.ConsumedActionIDs, turn.IsSeated(id))
			}
			edits := d.s.PeekOverridesFor(turn)
			if len(edits) != 1 || edits[0].MasterUUID != master || edits[0].ActionID != id || edits[0].Field != "speed.condition" {
				t.Errorf("edições do mestre na reação %v", edits)
			}
			if !slices.Equal(live.Speed.Attempts.Primary, []int{8, 8}) ||
				!slices.Equal(live.Repel.Attempts.Primary, []int{8, 9}) || src.rolls != rolls {
				t.Errorf("dados da velocidade %+v e do repelir %+v, rolagens %d, esperadas %d", live.Speed.Attempts, live.Repel.Attempts, src.rolls, rolls)
			}
			if _, public := d.s.PublicBarState(d.x, action.BarAction); len(public) != 0 {
				t.Errorf("velocidade exposta antes do fechamento %v", public)
			}
			if tc.editTaste {
				remaining[0].Params.Penalty++
				changeStatus(d.s, d.x, remaining...)
				check(d.s.ResolveOpenTurn(), 12, -2, -6)
			}
			if tc.undoSlow {
				changeStatus(d.s, d.x, taste)
				speed, margin, balance = 18, 5, 7
				check(d.s.ResolveOpenTurn(), speed, margin, balance)
			}
			check(d.s.PeekTurnResolution(turn), speed, margin, balance)
			tr, err := d.s.CloseOpenTurn()
			if err != nil {
				t.Fatal(err)
			}
			check(tr.ClosedResolution, speed, margin, balance)
			if _, public := d.s.PublicBarState(d.x, action.BarAction); !slices.Equal(public, []int{18}) || src.rolls != rolls {
				t.Errorf("barra pública %v e %d rolagens, esperadas [18] e %d", public, src.rolls, rolls)
			}
		})
	}
}

// A troca já custou um dado em cada velocidade. Enquanto a fuga está
// fora, Lento se soma à troca, mas Paralisado ainda impede a devolução.
func TestRestoreSwappedReactions_EscapeKeepsSwapDiceAndLanding(t *testing.T) {
	d := newDuelRig(t, enum.Race)
	d.s.SetRollSource(fixedSource{face: 6})
	attack := d.enqueue(t, d.py, presetAttack(d.y, [2]int{2, 3}, d.x))
	turn := mustOpen(t, d.s)
	d.enqueue(t, d.px, dashBy(d.x))
	escape := escapeTo(d.x, attack.GetID(), 3, 2)
	escape.Speed.Attempts.Primary = []int{9, 8}
	escape.Move.Speed = &action.RollCheck{Attempts: action.RollAttempts{Primary: []int{9, 8}}}
	d.attach(t, d.px, escape)
	id := escape.GetID()
	landing := [3]int{4, 3, 0}
	if _, err := d.s.SetEscapeLanding(id, &landing); err != nil {
		t.Fatal(err)
	}
	stun := kindOnly(d.x, statuseffect.KindStunned)
	setEffects(d.s, d.x, stun)
	_, drops := d.s.DropRefusedByStatusWithReactions(d.x)
	para, slow := paralyzedIn(d.x, statuseffect.DomainMovement), slowedOf(d.x, 1)
	changeStatus(d.s, d.x, stun, para, slow)
	changeStatus(d.s, d.x, para, slow)
	src := &countingSource{face: 2}
	d.s.SetRollSource(src)
	back, refused := d.s.RestoreSwappedReactions(drops)
	if len(back) != 0 || len(refused) != 1 || src.rolls != 0 ||
		!slices.Equal(refused[0].BlockedBy, []statuseffect.Kind{statuseffect.KindParalyzed}) {
		t.Fatalf("esperava recusa por Paralisado sem rolagens, recebi %+v, %+v e %d rolagens", back, refused, src.rolls)
	}
	changeStatus(d.s, d.x, slow)
	back, refused = d.s.RestoreSwappedReactions([]matchsession.ReactionDrop{refused[0].Drop})
	if len(back) != 1 || len(refused) != 0 || turn.EscapeLandings()[id] != landing {
		t.Fatalf("fuga %+v, recusas %+v, pouso %v", back, refused, turn.EscapeLandings())
	}
	live := d.liveReaction(t, id)
	if live.SystemBias != -1 || live.Speed.Result != 8 || live.Move.FinalSpeed != 8 || src.rolls != 2 {
		t.Errorf("troca %d, velocidades %d e %d, %d rolagens, esperados −1, 8 e 8, 2 rolagens", live.SystemBias, live.Speed.Result, live.Move.FinalSpeed, src.rolls)
	}
	for bar, dice := range map[action.Bar]action.RollAttempts{
		action.BarAction: live.Speed.Attempts,
		action.BarMove:   live.Move.Speed.Attempts,
	} {
		_, paid := d.s.BarState(d.x, bar)
		if !slices.Equal(dice.Primary, []int{9, 8}) || !slices.Equal(dice.Extra, []int{6, 2}) || !slices.Equal(paid, []int{14}) {
			t.Errorf("barra %s, dados %+v e cobrança %v", bar, dice, paid)
		}
	}
}
