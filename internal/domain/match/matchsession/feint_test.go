package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func fakeAttack(actor, target uuid.UUID) *action.Action {
	a := attackOn(actor, target)
	a.Feint = &action.RollCheck{}
	return a
}

func TestFeintAction(t *testing.T) {
	t.Run("one speed check and a separate fake hit", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		src := &scriptedFaces{faces: []int{7, 8, 10, 10, 4, 4, 4, 4, 4, 4}}
		r.s.SetRollSource(src)
		a := fakeAttack(r.x, r.y)
		a.Move = dashBy(r.x).Move
		r.enqueue(t, r.px, a)
		if src.i != 4 || a.Speed.SkillName != "Feint" || a.Speed.Result != 15 || a.Feint.Result != 15 ||
			!slices.Equal(a.Attack.Hit.Attempts.Primary, []int{10, 10}) || !a.Attack.Damage.Attempts.IsEmpty() {
			t.Fatalf("dados = %d, velocidade = %+v, finta = %+v, ataque = %+v", src.i, a.Speed, a.Feint, a.Attack)
		}
		tr := mustOpenNext(t, r.s)
		cr := tr.OpenedResolution.CharacterResults[0]
		if !cr.Hit.IsCritical || cr.Hit.Total != 40 || cr.EffectiveDamage != 0 || cr.Stun != nil || src.i != 4 {
			t.Fatalf("colisão = %+v, dados = %d", cr, src.i)
		}
		closed, err := r.s.CloseOpenTurn()
		if err != nil || len(closed.Damaged)+len(closed.StunTests)+len(closed.Deaths)+len(closed.Restraints) != 0 {
			t.Fatalf("fechamento = %+v, erro = %v", closed, err)
		}
	})
	for _, tc := range []struct {
		name       string
		face, want int
	}{{"critical", 10, 40}, {"critical failure", 1, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			src := &countingSource{face: tc.face}
			r.s.SetRollSource(src)
			a := fakeAttack(r.x, r.y)
			a.Attack = nil
			a.Move = dashBy(r.x).Move
			r.enqueue(t, r.px, a)
			if a.Speed.Result != tc.want || a.Feint.Result != tc.want || src.rolls != 2 || a.SpeedOn(action.BarMove) != 0 || r.s.MoveChainTail(r.x) != nil {
				t.Fatalf("dados = %d, ação = %+v", src.rolls, a)
			}
			tr := mustOpenNext(t, r.s)
			_, moves := r.s.BarState(r.x, action.BarMove)
			_, acts := r.s.BarState(r.x, action.BarAction)
			if len(tr.OpenedResolution.CharacterResults) != 0 || len(moves) != 0 || !slices.Equal(acts, []int{tc.want}) {
				t.Fatalf("barras = %v, %v", acts, moves)
			}
		})
	}
	t.Run("movement stack ignores simulated segments", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		head := r.enqueue(t, r.px, dashBy(r.x))
		a := fakeAttack(r.x, r.y)
		a.Move = dashBy(r.x).Move
		a.Move.Position = [3]int{8, 8}
		r.enqueue(t, r.px, a)
		tail := r.enqueue(t, r.px, dashBy(r.x))
		if tail.Move.StackedOn != head.GetID() || a.Move.StackedOn != uuid.Nil || a.Move.Vector != nil {
			t.Fatalf("pilha inclui finta: %+v, %+v", a.Move, tail.Move)
		}
		r.s.RebaseMoves(func(uuid.UUID) *[3]int { return &[3]int{2, 2} })
		if a.Move.Position != [3]int{8, 8} || a.Move.Unplaced {
			t.Fatalf("a finta foi reprojetada: %+v", a.Move)
		}
	})
	t.Run("edits use one check and preserve paid speed", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		src := &countingSource{face: 6}
		r.s.SetRollSource(src)
		r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{slowedOf(r.x, 1)})
		a := r.enqueue(t, r.px, fakeAttack(r.x, r.y))
		edit := action.NewMasterAction()
		edit.ActionID = a.GetID()
		set := func(field action.ConditionField, n int) {
			t.Helper()
			edit.Conditions = []action.ConditionEdit{{Field: field, Condition: action.RollCondition{Modifier: n}}}
			if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err != nil {
				t.Fatal(err)
			}
		}
		set(action.FieldFeint, 7)
		if a.Speed.Result != 19 || a.Feint.Result != 19 || len(a.Speed.Attempts.Extra) != 1 || src.rolls != 5 {
			t.Fatalf("na fila = %+v, %+v, dados = %d", a.Speed, a.Feint, src.rolls)
		}
		opened := mustOpen(t, r.s)
		set(action.FieldSpeed, 3)
		live := opened.ActionRef()
		check := r.s.Chain(a.GetID()).FeintChecks[0]
		if check.Difficulty.Value != 15 || live.Feint.Result != 15 || live.Speed.Result != 15 || a.Feint.Result != 19 || len(service.ActionConditions(*live)) != 1 || src.rolls != 5 {
			t.Fatalf("edição = %+v, %+v, CD = %v, dados = %d", live.Speed, live.Feint, check.Difficulty, src.rolls)
		}
		set(action.FieldFeint, 0)
		if len(r.s.PeekOverridesFor(opened)) != 0 || live.Speed.Result != 12 || check.Difficulty.Value != 12 {
			t.Fatalf("condição ficou após desfazer: %+v", live.Speed)
		}
		_, acted := r.s.BarState(r.x, action.BarAction)
		if !slices.Equal(acted, []int{19}) {
			t.Fatalf("barra alterada = %v", acted)
		}
	})
	t.Run("duel bonus waits for the real attack", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.s.SetRollSource(fixedSource{face: 7})
		r.grant(t, r.x, repelBonus(r.y, 6))
		r.grant(t, r.x, parryPenalty(2))
		a := r.enqueue(t, r.px, fakeAttack(r.x, r.y))
		if a.Speed.Result != 12 {
			t.Fatalf("velocidade com penalidade = %d", a.Speed.Result)
		}
		mustOpen(t, r.s)
		b := r.enqueue(t, r.px, attackOn(r.x, r.y))
		if b.Speed.Result != 20 {
			t.Fatalf("velocidade do ataque = %d", b.Speed.Result)
		}
		if _, err := r.s.PullAction(b.GetID()); err != nil {
			t.Fatal(err)
		}
		_, acted := r.s.BarState(r.x, action.BarAction)
		if !slices.Equal(acted, []int{12, 20}) || r.holdsOwnAct(t, r.x) {
			t.Fatalf("média ou gasto incorreto: %v", acted)
		}
	})
	t.Run("repel inherits the consumed feint and one swap", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		r.enqueue(t, r.px, attackOn(r.x, r.y))
		parent := mustOpen(t, r.s).ActionRef()
		src := &scriptedFaces{faces: []int{8, 9, 5, 6, 2, 7, 7, 7, 7, 7}}
		r.s.SetRollSource(src)
		a := r.enqueue(t, r.py, fakeAttack(r.y, r.x))
		edit := action.NewMasterAction()
		edit.ActionID = a.GetID()
		edit.Conditions = []action.ConditionEdit{{Field: action.FieldFeint, Condition: action.RollCondition{Modifier: 4}}}
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err != nil {
			t.Fatal(err)
		}
		rep := repelTo(r.y, parent.GetID(), [2]int{5, 6})
		r.attach(t, r.py, rep)
		if rep.Speed.SkillName != "Feint" || rep.Speed.Result != 14 || rep.SystemBias != -1 || !slices.Equal(rep.Speed.Attempts.Primary, []int{8, 9}) || src.i != 5 {
			t.Fatalf("repelir = %+v, dados = %d", rep.Speed, src.i)
		}
	})
}

func TestFeintActionValidation(t *testing.T) {
	extra := &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Feint}}}
	for _, tc := range []struct {
		name   string
		change func(*action.Action)
		spec   *matchsession.ChainSpec
	}{
		{"free round", nil, nil},
		{"missing target", func(a *action.Action) { a.TargetID = nil }, nil},
		{"two targets", func(a *action.Action) { a.TargetID = append(a.TargetID, a.TargetID[0]) }, nil},
		{"self", func(a *action.Action) { a.TargetID = []uuid.UUID{a.GetActorID()} }, nil},
		{"unknown", func(a *action.Action) { a.TargetID = []uuid.UUID{uuid.New()} }, nil},
		{"no gesture", func(a *action.Action) { a.Attack = nil }, nil},
		{"charge", func(a *action.Action) { a.Attack.Charge = &action.RollCheck{} }, nil},
		{"grab", func(a *action.Action) { a.Attack.Grab = "Grab" }, nil},
		{"interaction", func(a *action.Action) { a.Interact = &action.Interact{} }, nil},
		{"legacy tests", func(a *action.Action) { withSkills(a, enum.Feint) }, nil},
		{"duplicate test", func(a *action.Action) {}, extra},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			src := &countingSource{face: 5}
			r.s.SetRollSource(src)
			a := fakeAttack(r.x, r.y)
			if tc.change == nil {
				if _, err := r.s.SetRoundMode(enum.Free); err != nil {
					t.Fatal(err)
				}
			} else {
				tc.change(a)
			}
			if err := r.s.EnqueueActionWithChain(r.px, a, tc.spec); err == nil || src.rolls != 0 || len(r.s.PendingActions()) != 0 {
				t.Fatalf("erro = %v, dados = %d", err, src.rolls)
			}
		})
	}
	t.Run("standalone skill", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		a := bareAction(r.x)
		if err := r.s.EnqueueActionWithChain(r.px, a, extra); err != nil || a.Feint != nil || len(r.s.Chain(a.GetID()).Tests) != 1 {
			t.Fatalf("teste avulso = %+v, erro = %v", a, err)
		}
	})
	t.Run("edit checks before changing the target", func(t *testing.T) {
		r := newDuelRig(t, enum.Race)
		a := r.enqueue(t, r.px, fakeAttack(r.x, r.y))
		edit := action.NewMasterAction()
		edit.ActionID = a.GetID()
		edit.TargetID = []uuid.UUID{r.z}
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err == nil || !slices.Equal(a.TargetID, []uuid.UUID{r.y}) {
			t.Fatal("a fila permitiu trocar o alvo")
		}
		live := mustOpen(t, r.s).ActionRef()
		edit.Conditions = []action.ConditionEdit{{Field: action.FieldDamage, Condition: action.RollCondition{Modifier: 20}}}
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err == nil || !slices.Equal(live.TargetID, []uuid.UUID{r.y}) {
			t.Fatal("edição de dano falso alterou o alvo")
		}
		edit.Conditions = nil
		original := r.s.Chain(a.GetID()).FeintChecks[0]
		bias := 1
		if _, _, err := r.s.EditChainTest(original.ID, matchsession.ChainTestEdit{Bias: &bias}); err != nil {
			t.Fatal(err)
		}
		if original.Attempts.IsEmpty() {
			t.Fatal("Visão com viés precisa de dados")
		}
		edit.TargetID = []uuid.UUID{r.z, r.y}
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err == nil || !slices.Equal(live.TargetID, []uuid.UUID{r.y}) {
			t.Fatalf("edição inválida: %v, %v", live.TargetID, err)
		}
		edit.TargetID = []uuid.UUID{r.z}
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err != nil {
			t.Fatal(err)
		}
		checks := r.s.Chain(a.GetID()).FeintChecks
		if len(checks) != 1 || checks[0].CharacterID != r.z || checks[0].Outcome == nil {
			t.Fatalf("Visão = %+v", checks)
		}
		if _, _, _, err := r.s.AddChainTest(a.GetID(), skilltest.Subject{Skill: enum.Charge}, 0, matchsession.ChainTestEdit{}); err == nil {
			t.Fatal("mestre adicionou um teste real")
		}
		re := repelTo(r.z, a.GetID(), [2]int{6, 5})
		re.Feint = &action.RollCheck{}
		if _, err := r.s.AttachReaction(r.pz, re); err == nil {
			t.Fatal("reação com finta aceita")
		}
		src := &countingSource{face: 4}
		r.s.SetRollSource(src)
		edit.TargetID = []uuid.UUID{r.y}
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err != nil {
			t.Fatal(err)
		}
		if got := r.s.Chain(a.GetID()).FeintChecks[0]; got.ID != original.ID || got.Attempts.IsEmpty() || src.rolls != 0 {
			t.Fatalf("Visão ao voltar = %+v, dados novos = %d", got, src.rolls)
		}
	})
}

func TestFeintActionEscapeChangesIntent(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.enqueue(t, r.px, attackOn(r.x, r.y))
	parent := mustOpen(t, r.s).ActionRef()
	a := dashBy(r.y)
	a.Feint = &action.RollCheck{}
	a.TargetID = []uuid.UUID{r.x}
	r.enqueue(t, r.py, a)
	escape := escapeTo(r.y, parent.GetID(), 2, 2)
	r.attach(t, r.py, escape)
	if !slices.Equal(escape.ConsumedActionIDs, []uuid.UUID{a.GetID()}) || escape.SystemBias != -1 {
		t.Fatalf("a fuga para a casa imitada deveria contar como troca: %+v", escape)
	}
	for _, bar := range []action.Bar{action.BarAction, action.BarMove} {
		if _, acted := r.s.BarState(r.y, bar); len(acted) != 1 {
			t.Errorf("barra %s da fuga = %v", bar, acted)
		}
	}
}
