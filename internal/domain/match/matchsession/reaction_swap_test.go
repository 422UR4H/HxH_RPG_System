package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// B is attacked by A while B's own Dash to (2,2) waits in the queue; B escapes. Fleeing to
// where the queued move was going is not a swap (owner decision, 2026-10-11): it still
// consumes the move, but costs no Disadvantage. Anywhere else, or over an action that did
// more than move, the swap Disadvantage stays.
func swapSetup(t *testing.T, queuedFor func(actor uuid.UUID) *action.Action) (*matchsession.MatchSession, uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	return swapSetupWithDice(t, queuedFor, nil)
}

// swapSetupWithDice is swapSetup with the dice scripted from the start; nil faces keep the
// session's own source (real rolls).
func swapSetupWithDice(t *testing.T, queuedFor func(actor uuid.UUID) *action.Action, faces []int) (*matchsession.MatchSession, uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	playerA, playerB := uuid.New(), uuid.New()
	s, chars := raceSessionWithSheets(t, enum.Race, playerA, playerB)
	if faces != nil {
		s.SetRollSource(&scriptedFaces{faces: faces})
	}
	a := makeActionWithSpeed(chars[0], 10)
	a.TargetID = []uuid.UUID{chars[1]}
	if err := s.EnqueueAction(playerA, a); err != nil {
		t.Fatalf("enqueue attack: %v", err)
	}
	opened := mustOpen(t, s)
	act := opened.GetAction()
	if err := s.EnqueueAction(playerB, queuedFor(chars[1])); err != nil {
		t.Fatalf("enqueue B's own action: %v", err)
	}
	return s, playerB, chars[1], act.GetID()
}

func escapeTo(actor, reactTo uuid.UUID, col, row int) *action.Action {
	r := action.NewAction(actor, nil, reactTo, nil, action.ActionSpeed{}, nil,
		&action.Move{Category: enum.Dash, Position: [3]int{col, row, 0}}, nil, nil, &action.Dodge{}, nil, nil)
	r.ReactionKind = action.ReactEscape
	return r
}

func TestMatchSession_EscapeToTheQueuedDestinationIsNotASwap(t *testing.T) {
	t.Run("same destination: consumed, no Disadvantage", func(t *testing.T) {
		s, playerB, b, actID := swapSetup(t, dashAction)
		r := escapeTo(b, actID, 2, 2)
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if len(r.ConsumedActionIDs) != 1 {
			t.Fatalf("ConsumedActionIDs = %v, want the queued move", r.ConsumedActionIDs)
		}
		if r.SystemBias != 0 {
			t.Errorf("SystemBias = %d, want 0 — the flight is the move that was queued", r.SystemBias)
		}
	})

	t.Run("another destination: the swap Disadvantage stays", func(t *testing.T) {
		s, playerB, b, actID := swapSetup(t, dashAction)
		r := escapeTo(b, actID, 3, 2)
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if r.SystemBias != -1 {
			t.Errorf("SystemBias = %d, want -1", r.SystemBias)
		}
	})

	t.Run("a queued move that also attacked is a swap, same square or not", func(t *testing.T) {
		combined := func(actor uuid.UUID) *action.Action {
			a := dashAction(actor)
			sword := enum.Sword
			a.Attack = &action.Attack{Weapon: &sword}
			a.TargetID = []uuid.UUID{uuid.New()}
			return a
		}
		s, playerB, b, actID := swapSetup(t, combined)
		r := escapeTo(b, actID, 2, 2)
		if _, err := s.AttachReaction(playerB, r); err != nil {
			t.Fatalf("AttachReaction: %v", err)
		}
		if r.SystemBias != -1 {
			t.Errorf("SystemBias = %d, want -1", r.SystemBias)
		}
	})
}

// The master's Advantage on the movement of an escape that carries the system's Disadvantage:
// the two cancel (bias -1 + 1 = 0) and the roll reads the PRIMARY set — neutral, not
// "advantage". When the primary set was already the worse one, nothing moves.
//
// Dados roteirizados sem 1 nem 10: nenhum par mantido é crítico, então o total é a soma.
func TestMatchSession_MasterAdvantageCancelsTheSwapDisadvantage(t *testing.T) {
	s, playerB, b, actID := swapSetupWithDice(t, dashAction, []int{4, 6, 2, 8, 3, 7, 5})
	r := escapeTo(b, actID, 5, 5)
	if _, err := s.AttachReaction(playerB, r); err != nil {
		t.Fatalf("AttachReaction: %v", err)
	}
	if r.SystemBias != -1 {
		t.Fatalf("SystemBias = %d, want -1 (a real swap)", r.SystemBias)
	}
	att := r.Move.Speed.Attempts
	skill := r.Move.Speed.SkillValue
	if len(att.Extra) != 1 {
		t.Fatalf("Extra = %v, want exactly the one die the swap's level asks for", att.Extra)
	}
	pool := slices.Sorted(slices.Values(append(slices.Clone(att.Primary), att.Extra...)))
	worse := pool[0] + pool[1]
	if got := r.Move.Speed.Result; got != skill+worse {
		t.Fatalf("with the swap Disadvantage: moveSpeed = %d, want skill %d + the worst pair %d", got, skill, worse)
	}

	edit := action.NewMasterAction()
	edit.ActionID = r.GetID()
	edit.Conditions = []action.ConditionEdit{{Field: action.FieldMoveSpeed, Condition: action.RollCondition{Bias: 1}}}
	if _, err := s.ApplyMasterAction(edit, uuid.Nil); err != nil {
		t.Fatalf("ApplyMasterAction: %v", err)
	}
	if got := r.Move.Speed.Result; got != skill+sum(att.Primary) {
		t.Errorf("Advantage over the Disadvantage: moveSpeed = %d, want skill %d + the primary set %d (neutral)",
			got, skill, sum(att.Primary))
	}
}

func sum(d []int) int {
	t := 0
	for _, v := range d {
		t += v
	}
	return t
}

func TestRepelSpeed(t *testing.T) {
	open := func(t *testing.T, mode enum.RoundMode) (*duelRig, *action.Action) {
		t.Helper()
		d := newDuelRig(t, mode)
		atk := d.enqueue(t, d.py, presetAttack(d.y, [2]int{4, 5}, d.x))
		mustOpen(t, d.s)
		return d, repelTo(d.x, atk.GetID(), [2]int{6, 7})
	}

	t.Run("keeps the queued roll and charges the original speed once", func(t *testing.T) {
		d, rep := open(t, enum.Race)
		d.s.SetRollSource(fixedSource{face: 9})
		queued := d.enqueue(t, d.px, attackOn(d.x, d.y))
		master := uuid.New()
		edit := conditionOn(queued.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 3})
		if _, err := d.s.ApplyMasterAction(edit, master); err != nil {
			t.Fatal(err)
		}
		src := &countingSource{face: 4}
		d.s.SetRollSource(src)
		rep.Repel.Attempts = action.RollAttempts{}
		d.attach(t, d.px, rep)
		if src.rolls != 2 || !slices.Equal(rep.Repel.Attempts.Primary, []int{4, 4}) {
			t.Errorf("só o Repelir devia rolar dois dados, caíram %d", src.rolls)
		}
		if rep.Speed.Result != 21 || !slices.Equal(rep.Speed.Attempts.Primary, []int{9, 9}) {
			t.Fatalf("velocidade herdada = %+v, queria 9 + 9 + 3", rep.Speed)
		}
		if queued.Speed.Context.Condition != nil || &rep.Speed.Attempts.Primary[0] == &queued.Speed.Attempts.Primary[0] {
			t.Error("a reação deve ter dados próprios e a ação consumida deve sair sem edição")
		}
		ovs := d.s.PeekOverridesFor(d.s.GetActiveRound().CurrentTurn())
		if len(ovs) != 1 || ovs[0].ActionID != rep.GetID() || ovs[0].MasterUUID != master || ovs[0].Field != "speed.condition" {
			t.Errorf("a edição do mestre precisa acompanhar a velocidade herdada, veio %+v", ovs)
		}
		if _, speeds := d.s.PublicBarState(d.x, action.BarAction); len(speeds) != 0 {
			t.Errorf("velocidade exposta antes de abrir a reação, veio %v", speeds)
		}
		if _, _, err := d.s.OpenReaction(rep.GetID()); err != nil {
			t.Fatal(err)
		}
		if _, err := d.s.ApplyMasterAction(conditionOn(rep.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 5}), master); err != nil {
			t.Fatal(err)
		}
		if got := d.liveReaction(t, rep.GetID()).Speed.Result; got != 23 || src.rolls != 2 {
			t.Errorf("releitura = %d, dados = %d, queria 23 sem nova rolagem", got, src.rolls)
		}
		if _, speeds := d.s.PublicBarState(d.x, action.BarAction); !slices.Equal(speeds, []int{21}) {
			t.Errorf("velocidades públicas = %v, queria só 21", speeds)
		}
	})

	for _, tc := range []struct {
		name         string
		mode         enum.RoundMode
		move         bool
		speed, rolls int
	}{
		{"no pending action rolls Legerity", enum.Race, false, 14, 2},
		{"a pure move stays queued", enum.Race, true, 14, 2},
		{"free round uses passive Legerity", enum.Free, false, 11, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, rep := open(t, tc.mode)
			var move *action.Action
			if tc.move {
				move = d.enqueue(t, d.px, dashAction(d.x))
			}
			src := &countingSource{face: 7}
			d.s.SetRollSource(src)
			d.attach(t, d.px, rep)
			if rep.Speed.SkillName != enum.Legerity.String() || rep.Speed.Result != tc.speed || src.rolls != tc.rolls || rep.SystemBias != 0 {
				t.Errorf("velocidade = %+v, dados = %d, viés = %d", rep.Speed, src.rolls, rep.SystemBias)
			}
			if len(rep.ConsumedActionIDs) != 0 || (move != nil && !d.s.IsQueued(move.GetID())) {
				t.Errorf("consumo inesperado de %v", rep.ConsumedActionIDs)
			}
		})
	}

	t.Run("switching to a race rolls the previously passive speed only once", func(t *testing.T) {
		d := newDuelRig(t, enum.Free)
		queued := d.enqueue(t, d.px, attackOn(d.x, d.y))
		if _, err := d.s.ApplyMasterAction(conditionOn(queued.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 3}), uuid.New()); err != nil {
			t.Fatal(err)
		}
		setMode(t, d.s, enum.Race)
		if queued.Speed.Result != 14 || !queued.Speed.Attempts.IsEmpty() {
			t.Errorf("before conversion: speed %+v, want passive 11 + 3 without dice", queued.Speed)
		}
		atk := d.enqueue(t, d.py, presetAttack(d.y, [2]int{4, 5}, d.x))
		if _, err := d.s.PullAction(atk.GetID()); err != nil {
			t.Fatal(err)
		}
		rep := repelTo(d.x, atk.GetID(), [2]int{6, 7})
		src := &countingSource{face: 7}
		d.s.SetRollSource(src)
		d.attach(t, d.px, rep)
		if src.rolls != 2 || rep.Speed.Result != 17 {
			t.Errorf("velocidade = %d, dados = %d, queria 7 + 7 + 3 com um único par", rep.Speed.Result, src.rolls)
		}
	})

	t.Run("combined action keeps the edited speed and cancels its stack once", func(t *testing.T) {
		d, rep := open(t, enum.Race)
		head := d.enqueue(t, d.px, pureMove(d.x))
		combined := attackOn(d.x, d.y)
		combined.Move = &action.Move{Category: enum.Shift, Position: [3]int{2, 1}}
		d.s.SetRollSource(fixedSource{face: 8})
		d.enqueue(t, d.px, combined)
		tail := d.enqueue(t, d.px, dashAction(d.x))
		edit := conditionOn(combined.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 4})
		if _, err := d.s.ApplyMasterAction(edit, uuid.New()); err != nil {
			t.Fatal(err)
		}
		src := &countingSource{face: 3}
		d.s.SetRollSource(src)
		_, cancelled, err := d.s.AttachReactionWithCancels(d.px, rep)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(rep.ConsumedActionIDs, []uuid.UUID{combined.GetID()}) || !slices.Equal(idsOf(cancelled), []uuid.UUID{tail.GetID()}) || !slices.Equal(pendingIDsOf(d.s), []uuid.UUID{head.GetID()}) {
			t.Errorf("consumo = %v, canceladas = %v, fila = %v", rep.ConsumedActionIDs, idsOf(cancelled), pendingIDsOf(d.s))
		}
		if rep.Speed.Result != 15 || src.rolls != 1 || rep.SystemBias != -1 {
			t.Errorf("velocidade = %+v, dados = %d, queria 8 + 3 + 4 com um dado extra", rep.Speed, src.rolls)
		}
	})

	t.Run("keeps the skill behind the consumed speed", func(t *testing.T) {
		d, rep := open(t, enum.Race)
		d.s.SetRollSource(fixedSource{face: 8})
		queued := d.enqueue(t, d.px, attackOn(d.x, d.z))
		// Simula uma velocidade de Finta já na fila, antes da declaração de finta da fase 3.
		queued.Speed.SkillName = enum.Feint.String()
		d.attach(t, d.px, rep)
		if rep.Speed.SkillName != enum.Feint.String() || rep.Speed.Result != 16 {
			t.Errorf("queria preservar a velocidade de Finta, veio %+v", rep.Speed)
		}
	})

	t.Run("previous cancellation and swap share one disadvantage", func(t *testing.T) {
		d, rep := open(t, enum.Race)
		first := d.enqueue(t, d.px, attackOn(d.x, d.y))
		if _, err := d.s.CancelAction(d.px, first.GetID()); err != nil {
			t.Fatal(err)
		}
		d.s.SetRollSource(fixedSource{face: 8})
		d.enqueue(t, d.px, attackOn(d.x, d.z))
		src := &countingSource{face: 3}
		d.s.SetRollSource(src)
		d.attach(t, d.px, rep)
		if rep.SystemBias != -1 || !slices.Equal(rep.Speed.Attempts.Extra, []int{8}) || src.rolls != 0 || rep.Speed.Result != 16 {
			t.Errorf("velocidade = %+v, dados = %d, queria manter os três dados da ação", rep.Speed, src.rolls)
		}
	})
}
