package matchsession_test

import (
	"slices"
	"testing"
	"time"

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
		src := &scriptedFaces{faces: []int{7, 8, 2, 3, 10, 10, 4, 4, 4, 4}}
		r.s.SetRollSource(src)
		a := fakeAttack(r.x, r.y)
		a.Move = dashBy(r.x).Move
		r.enqueue(t, r.px, a)
		if src.i != 6 || a.Speed.SkillName != "Feint" || a.Speed.Result != 15 || a.Feint.Result != 15 ||
			!slices.Equal(a.Attack.Hit.Attempts.Primary, []int{10, 10}) || !a.Attack.Damage.Attempts.IsEmpty() {
			t.Fatalf("dados = %d, velocidade = %+v, finta = %+v, ataque = %+v", src.i, a.Speed, a.Feint, a.Attack)
		}
		tr := mustOpenNext(t, r.s)
		cr := tr.OpenedResolution.CharacterResults[0]
		if !cr.Hit.IsCritical || cr.Hit.Total != 40 || cr.EffectiveDamage != 0 || cr.Stun != nil || src.i != 6 {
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

func openFeint30(t *testing.T, r *duelRig, move bool) *action.Action {
	t.Helper()
	a := fakeAttack(r.x, r.y)
	if move {
		a.Attack = nil
		a.Move = dashBy(r.x).Move
	}
	a.Feint.Context.Condition = &action.RollCondition{Modifier: 18}
	r.enqueue(t, r.px, a)
	live := mustOpen(t, r.s).ActionRef()
	if live.Feint.Result != 30 {
		t.Fatalf("Finta = %d", live.Feint.Result)
	}
	return live
}

func setFeintReading(t *testing.T, r *duelRig, a *action.Action, total int) {
	t.Helper()
	ck := r.s.Chain(a.GetID()).FeintChecks[0]
	if _, _, err := r.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Modifier: intPtr(total - 11)}); err != nil {
		t.Fatal(err)
	}
	if ck.Outcome.Total != total || !ck.Outcome.Passive {
		t.Fatalf("leitura do alvo = %+v", ck.Outcome)
	}
}

func TestFeintExposure(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		vision               int
		move, repel, counter bool
	}{
		{"deceived", 24, false, true, false},
		{"perceived", 42, false, false, true},
		{"threshold", 40, false, false, true},
		{"no opening", 39, false, false, false},
		{"tie", 30, false, false, false},
		{"fake move", 42, true, false, false},
		{"deceptive move", 24, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			src := &countingSource{face: 6}
			r.s.SetRollSource(src)
			a := openFeint30(t, r, tc.move)
			setFeintReading(t, r, a, tc.vision)
			assertFeintEdge(t, r, 30-tc.vision, tc.counter)
			kinds := r.s.ReactionChoices(r.y, a.GetID(), true)
			if slices.Contains(kinds, action.ReactRepel) != tc.repel || slices.Contains(kinds, action.ReactCounterattack) != tc.counter {
				t.Errorf("opções = %v", kinds)
			}
			if r.s.CounterattackAvailable(r.y, a.GetID(), false) || r.s.CounterattackAvailable(r.z, a.GetID(), true) {
				t.Fatal("oferta sem alcance ou a terceiro")
			}
			before := src.rolls
			if !tc.repel {
				if _, err := r.s.AttachReaction(r.py, repelTo(r.y, a.GetID(), [2]int{4, 5})); err == nil || before != src.rolls {
					t.Fatal("repelir inválido foi aceito ou rolou dados")
				}
			}
		})
	}
}

func assertFeintEdge(t *testing.T, r *duelRig, margin int, exposed bool) {
	t.Helper()
	if edge, ok := r.s.FeintAgainst(r.x, r.y); !ok || edge.Margin != margin || edge.Exposed != exposed {
		t.Fatalf("margem e Guarda = %+v, existe = %v", edge, ok)
	}
	if _, ok := r.s.FeintAgainst(r.x, r.z); ok {
		t.Fatal("margem contra terceiro")
	}
}

func TestFeintExposureEdits(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	src := &countingSource{face: 6}
	r.s.SetRollSource(src)
	blind := effectOf(r.y, statuseffect.KindSense, statuseffect.Params{Level: statuseffect.SenseNullified})
	blind.Sense = statuseffect.SenseVision
	changeStatus(r.s, r.y, blind)
	a := openFeint30(t, r, false)
	assertFeintEdge(t, r, 0, false)
	if !slices.Contains(r.s.ReactionChoices(r.y, a.GetID(), true), action.ReactRepel) {
		t.Fatal("Visão anulada revelou a finta")
	}
	ck := r.s.Chain(a.GetID()).FeintChecks[0]
	if m, ok := ck.Margin(); ok {
		t.Errorf("Visão anulada inventou uma margem de %d", m)
	}
	if _, _, err := r.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Subject: &skilltest.Subject{Skill: enum.Hearing}, Modifier: intPtr(31)}); err != nil {
		t.Fatal(err)
	}
	assertFeintEdge(t, r, -12, true)
	setFeintReading(t, r, a, 39)
	assertFeintEdge(t, r, -9, false)
	setFeintReading(t, r, a, 24)
	assertFeintEdge(t, r, 6, false)
	before := src.rolls
	for _, target := range []uuid.UUID{r.z, r.y} {
		edit := action.NewMasterAction()
		edit.ActionID, edit.TargetID = a.GetID(), []uuid.UUID{target}
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err != nil {
			t.Fatal(err)
		}
		got := slices.Contains(r.s.ReactionChoices(target, a.GetID(), true), action.ReactRepel)
		if got != (target == r.z) {
			t.Fatalf("repelir após trocar alvo = %v", got)
		}
	}
	for range 3 {
		r.s.ResolveOpenTurn()
		r.s.PeekTurnResolution(r.s.GetActiveRound().CurrentTurn())
		assertFeintEdge(t, r, 6, false)
	}
	if src.rolls != before || len(r.s.StatusEffectsOf(r.x)) != 0 || len(r.s.TakeChainHappening().Writes) != 0 {
		t.Fatal("releitura rolou dados ou alterou o status público")
	}
}

func TestFeintExposureCarry(t *testing.T) {
	for _, move := range []bool{true, false} {
		r := newDuelRig(t, enum.Race)
		r.s.SetRollSource(fixedSource{face: 6})
		first := openFeint30(t, r, false)
		setFeintReading(t, r, first, 42)
		next := fakeAttack(r.x, r.y)
		if move {
			next.Attack = nil
			next.Move = dashBy(r.x).Move
		}
		next.Feint.Context.Condition = &action.RollCondition{Modifier: 20}
		r.enqueue(t, r.px, next)
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		assertFeintEdge(t, r, -12, true)
		tr, err := r.s.PullAction(next.GetID())
		if err != nil {
			t.Fatal(err)
		}
		second := tr.Opened.ActionRef()
		setFeintReading(t, r, second, second.Feint.Result+9)
		assertFeintEdge(t, r, -9, true)
		if r.s.CounterattackAvailable(r.y, second.GetID(), true) {
			t.Fatal("a margem de -9 renovou a oportunidade")
		}
		setFeintReading(t, r, second, second.Feint.Result)
		assertFeintEdge(t, r, 0, false)
		setFeintReading(t, r, second, second.Feint.Result+9)
		assertFeintEdge(t, r, -9, true)
	}
}

func TestFeintExposureCounter(t *testing.T) {
	for _, tc := range []struct {
		name              string
		paidRepel, public bool
	}{{"paid repel", true, false}, {"direct", false, false}, {"public too", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			src := &countingSource{face: 6}
			r.s.SetRollSource(src)
			reach := true
			r.s.SetStrikeReach(func(from, to uuid.UUID, _ *enum.WeaponName) bool { return reach && from == r.y && to == r.x })
			if tc.public {
				changeStatus(r.s, r.x, effectOf(r.x, statuseffect.KindOpenGuard, statuseffect.Params{}))
			}
			a := openFeint30(t, r, false)
			strike := counterChoice(r.y, a.GetID())
			if tc.paidRepel {
				strike = repelTo(r.y, a.GetID(), [2]int{9, 9})
				r.attach(t, r.py, strike)
				setFeintReading(t, r, a, 39)
				if res := r.s.ResolveOpenTurn(); res.CharacterResults[0].ReactionTotal != 18 {
					t.Fatalf("perdeu a reação já paga = %+v", res)
				}
			}
			setFeintReading(t, r, a, 42)
			if !tc.paidRepel {
				r.attach(t, r.py, strike)
			}
			live, res, err := r.s.OpenReaction(strike.GetID())
			if err != nil || len(res.Counterattacks) != 1 || live.ReactionKind != action.ReactCounterattack {
				t.Fatalf("contra-ataque = %+v, erro = %v", res, err)
			}
			if len(res.DiceShort) != 0 || res.CharacterResults[0].Dodge.SkillName != "" {
				t.Error("contra-ataque gerou uma esquiva ao acerto falso")
			}
			defense := res.Counterattacks[0].Result
			if defense.Dodge.SkillName != "" || defense.Defense.Passive || defense.Defense.SkillName == "" {
				t.Fatalf("defesa sem Guarda = %+v", defense)
			}
			if _, err := r.s.AttachReaction(r.px, dodgeTo(r.x, strike.GetID(), action.ReactDodge)); err == nil {
				t.Fatal("esquiva por reflexo aceita")
			}
			escape := escapeTo(r.x, strike.GetID(), 2, 3)
			res = r.attach(t, r.px, escape)
			live = r.liveReaction(t, strike.GetID())
			if len(escape.Move.Speed.Attempts.Extra) != 1 || res.Counterattacks[0].Result.Dodge.Bias != -1 {
				t.Fatalf("desvantagem no escape = %+v, %+v", escape.Move.Speed, res.Counterattacks)
			}
			before := src.rolls
			reach = false
			if got := r.s.ResolveOpenTurn(); !live.StrikeSuspended || len(got.Counterattacks) != 0 {
				t.Fatal("golpe fora de alcance")
			}
			reach = true
			setFeintReading(t, r, a, 24)
			res = r.s.ResolveOpenTurn()
			if len(res.Counterattacks) != 0 || !r.liveReaction(t, escape.GetID()).StrikeSuspended || live.StrikeSuspended {
				t.Fatalf("reconciliação = %+v", live)
			}
			if !tc.paidRepel && live.ReactionKind != action.ReactDefault {
				t.Fatalf("sem brecha e sem repelir cabe a padrão, não %s", live.ReactionKind)
			}
			if tc.paidRepel && (live.ReactionKind != action.ReactRepel || res.CharacterResults[0].ReactionTotal != 18) {
				t.Fatal("perdeu o repelir convertido")
			}
			if tc.public && len(r.s.StatusEffectsOf(r.x)) != 1 {
				t.Fatal("fechar a brecha removeu a Guarda pública")
			}
			setFeintReading(t, r, a, 42)
			res = r.s.ResolveOpenTurn()
			if _, acts := r.s.BarState(r.y, action.BarAction); len(acts) != 1 || before != src.rolls || len(res.Counterattacks) != 1 || res.Counterattacks[0].Result.ReactionID != escape.GetID() {
				t.Fatalf("dados, custo ou defesa alterados = %+v", res)
			}
			closed, err := r.s.CloseOpenTurn()
			if err != nil || len(closed.ClosedResolution.Counterattacks) != 1 || closed.ClosedResolution.Counterattacks[0].Result.Dodge.Bias != -1 {
				t.Fatalf("fechamento = %+v, erro = %v", closed, err)
			}
		})
	}
}

func TestFeintExposureOnlyAgainstReader(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 6})
	a := openFeint30(t, r, false)
	setFeintReading(t, r, a, 42)
	next := fakeAttack(r.x, r.y)
	next.Feint.Context.Condition = &action.RollCondition{Modifier: 50}
	r.enqueue(t, r.px, next)
	for _, enemy := range []struct {
		actor, player uuid.UUID
		restricted    bool
	}{{r.z, r.pz, false}, {r.y, r.py, true}} {
		q := r.enqueue(t, enemy.player, presetAttack(enemy.actor, [2]int{6, 6}, r.x))
		tr, err := r.s.PullAction(q.GetID())
		if err != nil {
			t.Fatal(err)
		}
		kinds := r.s.ReactionChoices(r.x, q.GetID(), true)
		for _, k := range []action.ReactionKind{action.ReactRepel, action.ReactClosedDodge, action.ReactDodge} {
			if slices.Contains(kinds, k) == enemy.restricted {
				t.Errorf("restrição incorreta para %s", k)
			}
		}
		cr := tr.OpenedResolution.CharacterResults[0]
		if cr.Defense.Passive == enemy.restricted || (cr.Dodge.SkillName == "") != enemy.restricted {
			t.Fatalf("defesa = %+v", cr)
		}
		if enemy.restricted {
			if _, err := r.s.AttachReaction(r.px, repelTo(r.x, q.GetID(), [2]int{8, 7})); err == nil || !r.s.IsQueued(next.GetID()) {
				t.Fatal("repelir na brecha foi aceito ou consumiu a ação seguinte")
			}
		}
	}
}

func TestFeintExposureRestoresEditedEscapeSpeed(t *testing.T) {
	for _, opened := range []bool{false, true} {
		r := newDuelRig(t, enum.Race)
		src := &countingSource{face: 6}
		r.s.SetRollSource(src)
		r.s.SetStrikeReach(func(uuid.UUID, uuid.UUID, *enum.WeaponName) bool { return true })
		a := openFeint30(t, r, false)
		setFeintReading(t, r, a, 42)
		counter := counterChoice(r.y, a.GetID())
		r.attach(t, r.py, counter)
		if _, _, err := r.s.OpenReaction(counter.GetID()); err != nil {
			t.Fatal(err)
		}

		// A troca e a Guarda dão uma desvantagem cada. Com ambas o
		// movimento usa 7 e 1. Sem a Guarda, usaria 7 e 8.
		r.enqueue(t, r.px, dashBy(r.x))
		escape := escapeTo(r.x, counter.GetID(), 4, 5)
		escape.Move.Speed = &action.RollCheck{Attempts: action.RollAttempts{Primary: []int{9, 8}, Extra: []int{7, 1}}}
		r.attach(t, r.px, escape)
		if opened {
			if _, _, err := r.s.OpenReaction(escape.GetID()); err != nil {
				t.Fatal(err)
			}
		}
		live := r.liveReaction(t, escape.GetID())
		if live.SystemBias != -1 || live.Move.FinalSpeed != 8 {
			t.Fatalf("velocidade inicial = %d, viés = %d", live.Move.FinalSpeed, live.SystemBias)
		}
		before := src.rolls
		setFeintReading(t, r, a, 24)
		r.s.ResolveOpenTurn()
		if !live.StrikeSuspended {
			t.Fatal("a fuga deveria ter sido suspensa")
		}
		edit := conditionOn(escape.GetID(), action.FieldMoveSpeed, action.RollCondition{Modifier: 1})
		if _, err := r.s.ApplyMasterAction(edit, uuid.Nil); err != nil {
			t.Fatal(err)
		}
		setFeintReading(t, r, a, 42)
		res := r.s.ResolveOpenTurn()
		cr := res.Counterattacks[0].Result
		if live.StrikeSuspended || live.Move.FinalSpeed != 9 || live.SystemBias != -1 || cr.Dodge.Bias != -1 || cr.Escape == nil || cr.Escape.MovePassed || src.rolls != before {
			t.Errorf("aberta = %t, movimento = %d, viés = %d, fuga = %+v, dados novos = %d", opened, live.Move.FinalSpeed, live.SystemBias, cr.Escape, src.rolls-before)
		}
	}
}

// Ao gastar a continuação no contra-ataque, a Guarda particular ainda
// limita a defesa contra o golpe em curso, inclusive após editar a queda.
func TestFeintExposureSurvivesRushGuardRemoval(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 6})
	r.s.SetStrikeReach(func(uuid.UUID, uuid.UUID, *enum.WeaponName) bool { return true })
	a := openFeint30(t, r, false)
	setFeintReading(t, r, a, 42)
	r.s.SetRollSource(fixedSource{face: 5})
	q := attackOn(r.x, r.y)
	q.Speed.Context.Condition = &action.RollCondition{Modifier: 50}
	spec := &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Charge}}, ChargePoints: []*int{intPtr(10)}}
	if err := r.s.EnqueueActionWithChain(r.px, q, spec); err != nil {
		t.Fatal(err)
	}
	attack := attackOn(r.y, r.x)
	if err := r.s.EnqueueActionWithChain(r.py, attack, &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Acrobatics}}}); err != nil {
		t.Fatal(err)
	}
	fall := r.s.Chain(attack.GetID()).Tests[0]
	if _, _, err := r.s.EditChainTest(fall.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 20}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.PullAction(attack.GetID()); err != nil {
		t.Fatal(err)
	}
	assertFeintEdge(t, r, -12, true)
	counter := counterChoice(r.x, attack.GetID())
	r.attach(t, r.px, counter)
	if _, _, err := r.s.OpenReaction(counter.GetID()); err != nil {
		t.Fatal(err)
	}
	live := r.liveReaction(t, counter.GetID())
	if live.Chain.ChargeShortfall != 10 || len(r.s.StatusEffectsOf(r.x)) != 1 || r.s.Chain(counter.GetID()).GuardEffectID == nil {
		t.Fatal("a Carga às pressas deveria ter aberto a Guarda pública")
	}
	if _, _, err := r.s.EditChainTest(fall.ID, matchsession.ChainTestEdit{Difficulty: &skilltest.Difficulty{Value: 10}}); err != nil {
		t.Fatal(err)
	}
	res := r.s.ResolveOpenTurn()
	if live.StrikeSuspended || live.ReactionKind != action.ReactDefault || !live.WithoutReflexDodge || len(res.Counterattacks) != 0 || len(r.s.StatusEffectsOf(r.x)) != 0 {
		t.Fatalf("reação após retirar a Carga = %s, suspensa = %t", live.ReactionKind, live.StrikeSuspended)
	}
}

func sequenceAction(actor, target uuid.UUID, speed int, fake bool) *action.Action {
	a := presetAttack(actor, [2]int{4, 6}, target)
	cond := &action.RollCondition{Modifier: speed - 12}
	if fake {
		a.Feint = &action.RollCheck{}
		a.Feint.Context.Condition = cond
	} else {
		a.Speed.Context.Condition = cond
	}
	return a
}

func sequenceRig(t *testing.T) *duelRig {
	t.Helper()
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 6})
	return r
}

func expectSequence(t *testing.T, s *matchsession.MatchSession, keys ...float64) {
	t.Helper()
	order := s.BarsView(true).Order
	var got []float64
	for _, slot := range order {
		got = append(got, slot.Key)
	}
	if !slices.Equal(got, keys) {
		t.Fatalf("prioridades = %v, esperadas %v", got, keys)
	}
}

func openSequence(t *testing.T, r *duelRig, a *action.Action) *matchsession.TurnTransition {
	t.Helper()
	tr := mustOpenNext(t, r.s)
	if tr.Opened == nil || tr.Opened.ActionRef().GetID() != a.GetID() {
		t.Fatalf("não abriu %s, sem saldo = %v", a.GetID(), tr.NoActionCanPay)
	}
	return tr
}

func TestFeintSequence(t *testing.T) {
	t.Run("project and play the same four declarations", func(t *testing.T) {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, true))
		g := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 15, true)) // +13 contra Visão 11
		a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 31, false))
		b := r.enqueue(t, r.py, sequenceAction(r.y, r.z, 19, false))
		expectSequence(t, r.s, 24, 20, 19, 17)
		if _, err := r.s.PullAction(g.GetID()); err == nil || r.s.RoundTurnCount() != 0 {
			t.Fatal("a segunda finta ultrapassou a primeira")
		}
		openSequence(t, r, f)
		expectSequence(t, r.s, 20, 19, 17)
		openSequence(t, r, g)
		expectSequence(t, r.s, 19, 17)
		openSequence(t, r, b)
		expectSequence(t, r.s, 17)
		openSequence(t, r, a)
		if _, acted := r.s.BarState(r.x, action.BarAction); !slices.Equal(acted, []int{24, 28, 31}) {
			t.Fatalf("média sem as três velocidades: %v", acted)
		}
	})

	t.Run("one margin per link even after repeated edits", func(t *testing.T) {
		r := sequenceRig(t)
		first := openFeint30(t, r, false)
		setFeintReading(t, r, first, 26)
		second := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 10, true))
		last := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 13, false))
		setFeintReading(t, r, first, 25)
		setFeintReading(t, r, first, 26)
		second = openSequence(t, r, second).Opened.ActionRef()
		if second.Speed.Result != 14 {
			t.Fatalf("Finta com +4 = %d", second.Speed.Result)
		}
		assertFeintEdge(t, r, 3, false)
		tr := openSequence(t, r, last)
		if hit := tr.OpenedResolution.CharacterResults[0].Hit.Total; hit != 13 {
			t.Fatalf("acerto = %d", hit)
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("margem sobreviveu ao golpe")
		}
	})

	t.Run("close without opening and movement saves only the penalty", func(t *testing.T) {
		r := sequenceRig(t)
		first := openFeint30(t, r, false)
		setFeintReading(t, r, first, 39)
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		m := r.enqueue(t, r.px, dashBy(r.x))
		expectSequence(t, r.s, 30)
		openSequence(t, r, m)
		assertFeintEdge(t, r, -9, false)
		atk := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 30, false))
		expectSequence(t, r.s)
		tr, err := r.s.PullAction(atk.GetID())
		if err != nil {
			t.Fatal(err)
		}
		if hit := tr.OpenedResolution.CharacterResults[0].Hit.Total; hit != 1 {
			t.Fatalf("acerto = %d", hit)
		}
	})

	t.Run("combined action gets both speeds once and no hit bonus", func(t *testing.T) {
		r := sequenceRig(t)
		first := openFeint30(t, r, false)
		setFeintReading(t, r, first, 27)
		a := sequenceAction(r.x, r.y, 18, false)
		a.Move = dashBy(r.x).Move
		r.enqueue(t, r.px, a)
		for _, mod := range []int{10, 8, 6} {
			if _, err := r.s.ApplyMasterAction(conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: mod}), uuid.Nil); err != nil {
				t.Fatal(err)
			}
		}
		tr := openSequence(t, r, a)
		got := tr.Opened.ActionRef()
		if got.Speed.Result != 21 || got.Move.FinalSpeed != 15 || tr.OpenedResolution.CharacterResults[0].Hit.Total != 10 {
			t.Fatalf("velocidades e acerto = %d, %d, %d", got.Speed.Result, got.Move.FinalSpeed, tr.OpenedResolution.CharacterResults[0].Hit.Total)
		}
	})

	t.Run("another target discards the edge", func(t *testing.T) {
		r := sequenceRig(t)
		openFeint30(t, r, false)
		a := r.enqueue(t, r.px, sequenceAction(r.x, r.z, 21, false))
		if tr := openSequence(t, r, a); tr.OpenedResolution.CharacterResults[0].Hit.Total != 10 {
			t.Fatal("acerto mudou contra um terceiro")
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("margem não descartada")
		}
	})

	t.Run("no accidental third successor", func(t *testing.T) {
		for _, before := range []bool{false, true} {
			r := sequenceRig(t)
			first := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, true))
			if !before {
				openSequence(t, r, first)
			}
			a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 15, false))
			r.enqueue(t, r.px, sequenceAction(r.x, r.y, 13, false))
			if _, err := r.s.CancelAction(r.px, a.GetID()); err != nil {
				t.Fatal(err)
			}
			if before {
				openSequence(t, r, first)
			}
			if _, err := r.s.CloseOpenTurn(); err != nil {
				t.Fatal(err)
			}
			expectSequence(t, r.s)
			if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
				t.Fatal("a terceira herdou a margem")
			}
		}
	})

	t.Run("an earlier declaration is not linked and a late one misses", func(t *testing.T) {
		r := sequenceRig(t)
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 19, false))
		openFeint30(t, r, false)
		b := r.enqueue(t, r.py, sequenceAction(r.y, r.z, 22, false))
		openSequence(t, r, b)
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 27, false))
		expectSequence(t, r.s)
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("janela vencida")
		}
	})

	t.Run("eight feints can run into debt", func(t *testing.T) {
		r := sequenceRig(t)
		var acts []*action.Action
		for range 8 {
			acts = append(acts, r.enqueue(t, r.px, sequenceAction(r.x, r.y, 11, true)))
		}
		for _, a := range acts {
			openSequence(t, r, a)
		}
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("round não fechou")
		}
		if carry, _ := r.s.BarState(r.x, action.BarAction); carry != -77 {
			t.Fatalf("saldo = %v", carry)
		}
	})

	t.Run("carry only the remaining delay once", func(t *testing.T) {
		r := sequenceRig(t)
		first := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 12, true))
		openSequence(t, r, first)
		a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 29, false))
		expectSequence(t, r.s)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("round deveria fechar")
		}
		expectSequence(t, r.s, 24)
		openSequence(t, r, a)
	})
}

func TestFeintSequenceStops(t *testing.T) {
	for _, stop := range []string{"scene", "battle", "match", "status"} {
		t.Run(stop, func(t *testing.T) {
			r := sequenceRig(t)
			first := openFeint30(t, r, false)
			setFeintReading(t, r, first, 42)
			next := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 30, true))
			other := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 16, false))
			if _, err := r.s.CloseOpenTurn(); err != nil {
				t.Fatal(err)
			}
			var err error
			switch stop {
			case "scene":
				_, _, _, err = r.s.ChangeScene(enum.Roleplay, "x", matchsession.SceneClose{})
			case "battle":
				_, err = r.s.SetRoundMode(enum.Free)
			case "match":
				now := time.Now()
				_, err = r.s.EndMatchAt(r.s.Clock().Now(now).Add(2*time.Second), true, now)
			case "status":
				r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{kindOnly(r.x, statuseffect.KindUnconscious)})
				drops := r.s.DropRefusedByStatus(r.x)
				r.s.ReplaceStatusEffects(r.x, nil)
				if _, err = r.s.SetRoundMode(enum.Free); err == nil {
					_, err = r.s.SetRoundMode(enum.Race)
				}
				if restored, refused := r.s.RestoreCancelledByStatus(drops); len(restored) != 0 || len(refused) != 1 {
					t.Fatal("finta voltou de batalha anterior")
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := r.s.FeintAgainst(r.x, r.y); ok || r.s.IsQueued(next.GetID()) || stop != "match" && !r.s.IsQueued(other.GetID()) {
				t.Fatal("fim do fluxo não limpou apenas as fintas")
			}
		})
	}
}

func TestFeintSequenceInterruptions(t *testing.T) {
	t.Run("expired guard cannot reach next attack", func(t *testing.T) {
		r := sequenceRig(t)
		first := openFeint30(t, r, false)
		setFeintReading(t, r, first, 42)
		a := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 31, false))
		tr := openSequence(t, r, a)
		if !tr.OpenedResolution.CharacterResults[0].Dodge.Passive || !slices.Contains(r.s.ReactionChoices(r.x, a.GetID(), true), action.ReactRepel) {
			t.Fatalf("a Guarda vencida limitou outro confronto: %+v, %v", tr.OpenedResolution.CharacterResults[0], r.s.ReactionChoices(r.x, a.GetID(), true))
		}
	})

	t.Run("a move consumed before the feint leaves no successor", func(t *testing.T) {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 30, true))
		m := r.enqueue(t, r.px, dashBy(r.x))
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 18, false))
		a := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 34, false))
		openSequence(t, r, a)
		escape := dodgeTo(r.x, a.GetID(), action.ReactClosedEscape)
		escape.Skills = escape.ReactionKind.WithRequiredSkills(nil)
		r.attach(t, r.px, escape)
		if r.s.IsQueued(m.GetID()) || !r.s.IsQueued(f.GetID()) {
			t.Fatal("a fuga deveria consumir apenas o movimento")
		}
		openSequence(t, r, f)
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("o golpe posterior herdou a margem")
		}
		expectSequence(t, r.s)
	})

	t.Run("neutral reaction preserves the link and repel consumes it", func(t *testing.T) {
		for _, active := range []bool{true, false} {
			r := sequenceRig(t)
			openFeint30(t, r, false)
			next := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 45, false))
			enemy := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 31, false))
			openSequence(t, r, enemy)
			if active {
				r.attach(t, r.px, repelTo(r.x, enemy.GetID(), [2]int{5, 7}))
			} else {
				r.attach(t, r.px, dodgeTo(r.x, enemy.GetID(), action.ReactDodge))
			}
			if _, ok := r.s.FeintAgainst(r.x, r.y); ok == active || r.s.IsQueued(next.GetID()) == active {
				t.Fatalf("continuação incorreta, reação ativa = %v", active)
			}
		}
	})

	t.Run("move twice without accelerating the next attack", func(t *testing.T) {
		r := sequenceRig(t)
		first := openFeint30(t, r, false)
		setFeintReading(t, r, first, 39)
		m := r.enqueue(t, r.px, dashBy(r.x))
		n := r.enqueue(t, r.px, dashBy(r.x))
		a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 20, false))
		openSequence(t, r, m)
		expectSequence(t, r.s)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("round deveria fechar")
		}
		if _, err := r.s.PullAction(n.GetID()); err != nil {
			t.Fatal(err)
		}
		expectSequence(t, r.s, 20)
		if hit := openSequence(t, r, a).OpenedResolution.CharacterResults[0].Hit.Total; hit != 1 {
			t.Fatalf("acerto = %d", hit)
		}
	})

	t.Run("the round can close before the next declaration", func(t *testing.T) {
		r := sequenceRig(t)
		openFeint30(t, r, false)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("round deveria fechar")
		}
		// Faltaram 10 para os 30 da finta: coube no round que fechou, nada passa.
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 40, false))
		expectSequence(t, r.s, 40)
	})

	t.Run("a bluff cannot restart in another battle", func(t *testing.T) {
		r := sequenceRig(t)
		f := openFeint30(t, r, false)
		setFeintReading(t, r, f, 42)
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 20, true))
		if !r.s.CounterattackAvailable(r.y, f.GetID(), true) {
			t.Fatal("missing counterattack opening before refusal")
		}
		assertModeRefusedWithOpenTurn(t, r.s, enum.Free)
		if res := r.s.ResolveOpenTurn(); res.CharacterResults[0].EffectiveDamage != 0 || !r.s.CounterattackAvailable(r.y, f.GetID(), true) {
			t.Fatal("refusal changed the feint or its counterattack opening")
		}
		mustCloseOpenTurn(t, r.s)
		for _, mode := range []enum.RoundMode{enum.Free, enum.Race} {
			if _, err := r.s.SetRoundMode(mode); err != nil {
				t.Fatal(err)
			}
			if r.s.CounterattackAvailable(r.y, f.GetID(), true) {
				t.Fatal("battle switch revived a closed feint")
			}
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("sequência reativada")
		}
		if a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 20, false)); a.SystemBias != 0 {
			t.Fatal("o sistema marcou troca")
		}
	})
}

func TestFeintSequenceHitIsPerTarget(t *testing.T) {
	r := sequenceRig(t)
	first := openFeint30(t, r, false)
	setFeintReading(t, r, first, 27)
	attack := r.enqueue(t, r.px, presetAttack(r.x, [2]int{4, 6}, r.y, r.z))
	res := openSequence(t, r, attack).OpenedResolution
	if len(res.CharacterResults) != 2 {
		t.Fatal("faltou um alvo")
	}
	for _, cr := range res.CharacterResults {
		want := 10
		if cr.TargetID == r.y {
			want = 13
		}
		if cr.Hit.Total != want {
			t.Errorf("acerto no alvo %s = %d, esperado %d", cr.TargetID, cr.Hit.Total, want)
		}
	}
	if res.ActionResult.Total != 10 {
		t.Fatalf("a leitura do primeiro alvo vazou para o acerto comum = %d", res.ActionResult.Total)
	}
}

func TestFeintSequenceDeepDebt(t *testing.T) {
	r := sequenceRig(t)
	for range 6 {
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 11, true))
	}
	last := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 25, false))
	for range 6 {
		if tr := mustOpenNext(t, r.s); tr.Opened == nil || tr.Opened.ActionRef().Feint == nil {
			t.Fatal("não abriu a finta")
		}
	}
	if !openNextOrCloseRound(t, r.s) {
		t.Fatal("round deveria fechar")
	}
	// Saldo -55, velocidade 25 e atraso excedente 3.
	expectSequence(t, r.s, -33)
	openSequence(t, r, last)
}

func TestFeintSequenceAfterRoundWithoutSuccessor(t *testing.T) {
	for _, tc := range []struct {
		speed, charge int
		key           float64
	}{{29, 0, 24}, {24, 0, 24}, {23, 0, 23}, {18, 0, 18}, {12, 0, 12}, {29, 10, 14}} {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 12, true))
		openSequence(t, r, f)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("o round deveria fechar sem sucessora")
		}
		a := sequenceAction(r.x, r.y, tc.speed, false)
		if tc.charge == 0 {
			r.enqueue(t, r.px, a)
		} else {
			spec := &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Charge}}, ChargePoints: []*int{intPtr(tc.charge)}}
			if err := r.s.EnqueueActionWithChain(r.px, a, spec); err != nil {
				t.Fatal(err)
			}
		}
		expectSequence(t, r.s, tc.key)
		openSequence(t, r, a)
	}
}

// A sobra do atraso é a mesma se a sucessora chegou antes ou depois da virada, e continua a
// mesma quando ela atravessa outro round: nem some, nem engole a dívida da barra.
func TestFeintSequenceLateExcessSurvivesAnotherRound(t *testing.T) {
	for _, late := range []bool{false, true} {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 12, true))
		if !late {
			r.enqueue(t, r.px, sequenceAction(r.x, r.y, 29, false))
		}
		openSequence(t, r, f)
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("o round deveria fechar")
		}
		if late {
			r.enqueue(t, r.px, sequenceAction(r.x, r.y, 29, false))
		}
		expectSequence(t, r.s, 24)
		if _, err := r.s.CloseRound(); err != nil {
			t.Fatal(err)
		}
		expectSequence(t, r.s, 24)
	}
}

// A falta é a da velocidade de agora, também quando o mestre a edita depois da virada.
func TestFeintSequenceSpeedEditAfterRound(t *testing.T) {
	for _, late := range []bool{false, true} {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 12, true))
		openSequence(t, r, f)
		var a *action.Action
		if !late {
			a = r.enqueue(t, r.px, sequenceAction(r.x, r.y, 29, false))
		}
		if !openNextOrCloseRound(t, r.s) {
			t.Fatal("o round deveria fechar")
		}
		if late {
			a = r.enqueue(t, r.px, sequenceAction(r.x, r.y, 29, false))
		}
		expectSequence(t, r.s, 24)
		for _, edit := range [][2]int{{34, 24}, {18, 18}, {29, 24}} {
			if _, err := r.s.ApplyMasterAction(conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: edit[0] - 12}), uuid.Nil); err != nil {
				t.Fatal(err)
			}
			expectSequence(t, r.s, float64(edit[1]))
		}
	}
}

// O mestre encerra o round com a sucessora ainda por abrir. A falta de 10 cabia nos 30 da finta,
// então ela entra inteira no round novo, tenha chegado antes ou depois.
func TestFeintSequencePositivePriorityCarriesNothing(t *testing.T) {
	for _, late := range []bool{false, true} {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 30, true))
		openSequence(t, r, f)
		if !late {
			r.enqueue(t, r.px, sequenceAction(r.x, r.y, 40, false))
			expectSequence(t, r.s, 20)
		}
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatal(err)
		}
		if _, err := r.s.CloseRound(); err != nil {
			t.Fatal(err)
		}
		if late {
			r.enqueue(t, r.px, sequenceAction(r.x, r.y, 40, false))
		}
		expectSequence(t, r.s, 40)
	}
}

func TestFeintSequenceRestorePendingOrigin(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 11, true))
		r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{paralyzedIn(r.x, statuseffect.DomainAttack)})
		drops := r.s.DropRefusedByStatus(r.x)
		m := r.enqueue(t, r.px, dashBy(r.x))
		if cancel {
			if _, err := r.s.CancelAction(r.px, m.GetID()); err != nil {
				t.Fatal(err)
			}
		}
		r.s.ReplaceStatusEffects(r.x, nil)
		if restored, _ := r.s.RestoreCancelledByStatus(drops); len(restored) != 1 {
			t.Fatal("a finta deveria voltar")
		}
		if !cancel {
			if _, err := r.s.PullAction(m.GetID()); err == nil {
				t.Fatal("o movimento ultrapassou a finta restaurada")
			}
		}
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 10, false))
		openSequence(t, r, f)
		if cancel {
			expectSequence(t, r.s)
		} else {
			expectSequence(t, r.s, 10)
			openSequence(t, r, m)
		}
	}
}

// Um status posto por engano e desfeito no mesmo turno não tira a continuação da finta aberta:
// nem a vez, nem a margem. O que se passou no meio (a abertura de outro turno, uma ação nova do
// personagem) prevalece.
func TestFeintSequenceSurvivesStatusUndo(t *testing.T) {
	stunned := func(id uuid.UUID) statuseffect.Effect { return kindOnly(id, statuseffect.KindStunned) }
	paralyzed := func(id uuid.UUID) statuseffect.Effect { return paralyzedIn(id, statuseffect.DomainAttack) }
	setup := func(t *testing.T, effect statuseffect.Effect) (*duelRig, *action.Action, func() ([]*action.Action, []matchsession.RestoreRefusal)) {
		r := sequenceRig(t)
		f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, true))
		a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 26, false))
		r.enqueue(t, r.pz, sequenceAction(r.z, r.y, 10, false))
		openSequence(t, r, f)
		expectSequence(t, r.s, 22, 10)
		effect.CharacterID = r.x
		r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{effect})
		drops := r.s.DropRefusedByStatus(r.x)
		if len(drops) != 1 {
			t.Fatalf("saídas = %d", len(drops))
		}
		return r, a, func() ([]*action.Action, []matchsession.RestoreRefusal) {
			r.s.ReplaceStatusEffects(r.x, nil)
			return r.s.RestoreCancelledByStatus(drops)
		}
	}
	for name, effect := range map[string]statuseffect.Effect{"attack blocked": paralyzed(uuid.Nil), "cannot act": stunned(uuid.Nil)} {
		t.Run(name, func(t *testing.T) {
			r, a, undo := setup(t, effect)
			if back, refused := undo(); len(back) != 1 || len(refused) != 0 {
				t.Fatal(back, refused)
			}
			expectSequence(t, r.s, 22, 10)
			if a.Chain.Feint.Amount != 13 {
				t.Fatalf("margem = %+v", a.Chain.Feint)
			}
			if _, ok := r.s.FeintAgainst(r.x, r.y); !ok {
				t.Fatal("a leitura da finta não voltou")
			}
			openSequence(t, r, a)
		})
	}
	t.Run("the continuation was not declared yet", func(t *testing.T) {
		r := sequenceRig(t)
		openSequence(t, r, r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, true)))
		r.s.ResolveOpenTurn()
		first, second := stunned(r.x), stunned(r.x)
		second.Kind = statuseffect.KindUnconscious
		r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{first, second})
		r.s.DropRefusedByStatus(r.x)
		r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{second})
		r.s.ResumeFeint(r.x, first.ID)
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("voltou com outro status ainda impedindo de agir")
		}
		r.s.ReplaceStatusEffects(r.x, nil)
		r.s.ResumeFeint(r.x, uuid.New())
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("voltou por um efeito que não a interrompeu")
		}
		r.s.ResumeFeint(r.x, second.ID)
		a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 26, false))
		expectSequence(t, r.s, 22)
		if a.Chain.Feint.Amount != 13 {
			t.Fatalf("margem = %+v", a.Chain.Feint)
		}
	})
	t.Run("two statuses undone in any order", func(t *testing.T) {
		for _, firstOut := range []int{0, 1} {
			r := sequenceRig(t)
			openSequence(t, r, r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, true)))
			r.s.ResolveOpenTurn()
			effects := []statuseffect.Effect{stunned(r.x), kindOnly(r.x, statuseffect.KindUnconscious)}
			for i := range effects {
				r.s.ReplaceStatusEffects(r.x, effects[:i+1])
				r.s.DropRefusedByStatus(r.x)
			}
			for i, out := range []int{firstOut, 1 - firstOut} {
				left := effects[1-out : 2-out]
				if i == 1 {
					left = nil
				}
				r.s.ReplaceStatusEffects(r.x, left)
				r.s.ResumeFeint(r.x, effects[out].ID)
				if _, ok := r.s.FeintAgainst(r.x, r.y); ok != (i == 1) {
					t.Errorf("primeiro a sair = %d, passo %d: sequência viva = %t", firstOut, i, ok)
				}
			}
		}
	})
	t.Run("an action bar reaction ends it for good", func(t *testing.T) {
		r := sequenceRig(t)
		r.s.SetStrikeReach(func(uuid.UUID, uuid.UUID, *enum.WeaponName) bool { return true })
		f := openFeint30(t, r, false)
		setFeintReading(t, r, f, 42)
		r.enqueue(t, r.px, sequenceAction(r.x, r.y, 26, false))
		counter := counterChoice(r.y, f.GetID())
		r.attach(t, r.py, counter)
		if _, _, err := r.s.OpenReaction(counter.GetID()); err != nil {
			t.Fatal(err)
		}
		r.s.ReplaceStatusEffects(r.x, []statuseffect.Effect{paralyzed(r.x)})
		drops := r.s.DropRefusedByStatus(r.x)
		r.attach(t, r.px, escapeTo(r.x, counter.GetID(), 4, 5))
		r.s.ReplaceStatusEffects(r.x, nil)
		if back, _ := r.s.RestoreCancelledByStatus(drops); len(back) != 1 {
			t.Fatal("a ação deveria voltar")
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("a sequência voltou depois de uma reação que a interrompe")
		}
	})
	t.Run("a later opening keeps the sequence over", func(t *testing.T) {
		r, _, undo := setup(t, paralyzed(uuid.Nil))
		mustOpenNext(t, r.s)
		if back, _ := undo(); len(back) != 1 {
			t.Fatal("a ação deveria voltar")
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("a sequência voltou depois de outra abertura")
		}
	})
	t.Run("the end of the battle keeps the sequence over", func(t *testing.T) {
		r, _, undo := setup(t, paralyzed(uuid.Nil))
		assertModeRefusedWithOpenTurn(t, r.s, enum.Free)
		// Ainda no mesmo turno, a recusa preserva a possibilidade de desfazer.
		if back, refused := undo(); len(back) != 1 || len(refused) != 0 {
			t.Fatal(back, refused)
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); !ok {
			t.Fatal("refusal prevented the undo from restoring the sequence")
		}
		mustCloseOpenTurn(t, r.s)
		for _, mode := range []enum.RoundMode{enum.Free, enum.Race} {
			if _, err := r.s.SetRoundMode(mode); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
			t.Fatal("a sequência voltou depois da batalha")
		}
	})
}

func TestFeintSequenceProjectionAfterMove(t *testing.T) {
	r := sequenceRig(t)
	f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, true))
	m := r.enqueue(t, r.px, dashBy(r.x))
	g := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 12, true))
	b := r.enqueue(t, r.pz, sequenceAction(r.z, r.y, 12, false))
	expectSequence(t, r.s, 24, 24, 12.5, 12)
	openSequence(t, r, f)
	expectSequence(t, r.s, 24, 12.5, 12)
	openSequence(t, r, m)
	expectSequence(t, r.s, 12.5, 12)
	openSequence(t, r, g)
	openSequence(t, r, b)
}

func TestFeintSequenceInterruptedOpening(t *testing.T) {
	for _, paid := range []bool{false, true} {
		r := sequenceRig(t)
		r.s.SetStrikeReach(func(uuid.UUID, uuid.UUID, *enum.WeaponName) bool { return true })
		f := openFeint30(t, r, false)
		setFeintReading(t, r, f, 42)
		a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 25, false))
		counter := counterChoice(r.y, f.GetID())
		if paid {
			r.attach(t, r.py, counter)
		}
		if _, err := r.s.CancelAction(r.px, a.GetID()); err != nil {
			t.Fatal(err)
		}
		setFeintReading(t, r, f, 43)
		if r.s.HasCounterattackOpeningFor(f, r.y) || r.s.CounterattackAvailable(r.y, f.GetID(), true) {
			t.Error("a oferta sobreviveu à interrupção")
		}
		if !paid {
			if _, err := r.s.AttachReaction(r.py, counter); err == nil {
				t.Fatal("novo contra-ataque aceito")
			}
		} else {
			if _, res, err := r.s.OpenReaction(counter.GetID()); err != nil || len(res.Counterattacks) != 1 {
				t.Fatalf("perdeu o golpe pago: %v", err)
			}
		}
	}
}

func TestFeintSequenceProjectionInterruptedAfterMove(t *testing.T) {
	for _, tc := range []struct {
		name         string
		speed, price int
		keys         []float64
	}{
		{"last feint opens", 7, 7, []float64{23, 23, 15, 10, 3}},
		{"last feint falls below the floor", 4, 10, []float64{23, 23, 12, 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRig(t)
			breaker := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 21, false))
			f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 23, true))
			m := r.enqueue(t, r.px, dashBy(r.x))
			g := r.enqueue(t, r.px, sequenceAction(r.x, r.y, tc.speed, true))
			b := r.enqueue(t, r.pz, sequenceAction(r.z, r.y, 10, false))
			// A segunda finta aguarda com +12. O ataque já declarado interrompe
			// a sequência antes de ela poder aproveitar a margem.
			expectSequence(t, r.s, tc.keys...)
			openSequence(t, r, f)
			if price := r.s.RoundPrices()[action.BarAction]; price != tc.price {
				t.Fatalf("price = %d, want %d", price, tc.price)
			}
			expectSequence(t, r.s, tc.keys[1:]...)
			openSequence(t, r, m)
			expectSequence(t, r.s, tc.keys[2:]...)
			if g.Speed.Result != tc.speed+12 {
				t.Fatalf("queued feint speed = %d, want %d with the margin", g.Speed.Result, tc.speed+12)
			}
			openSequence(t, r, breaker)
			expectSequence(t, r.s, tc.keys[3:]...)
			if g.Speed.Result != tc.speed {
				t.Fatalf("margin survived interruption: speed %d, want %d", g.Speed.Result, tc.speed)
			}
			openSequence(t, r, b)
			expectSequence(t, r.s, tc.keys[4:]...)
			if tc.speed == 4 {
				if tr := mustOpenNext(t, r.s); !tr.NoActionCanPay || !r.s.IsQueued(g.GetID()) {
					t.Fatal("the unpaid feint must wait in the queue")
				}
				return
			}
			openSequence(t, r, g)
		})
	}
}

func TestFeintSequenceMarginOnlyLosesTie(t *testing.T) {
	r := sequenceRig(t)
	f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 23, true))
	m := r.enqueue(t, r.px, dashBy(r.x))
	b := r.enqueue(t, r.pz, sequenceAction(r.z, r.y, 12, false))
	g := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 11, true))
	// Após a Finta de 23, a próxima recebe +12. Média 23, preço 11.
	// No empate de 12 a declaração anterior mantém o lugar.
	expectSequence(t, r.s, 23, 23, 12, 12)
	openSequence(t, r, f)
	openSequence(t, r, m)
	if order := r.s.BarsView(true).Order; len(order) != 2 || order[0].ActorID != r.z {
		t.Fatalf("ordem no empate = %+v", order)
	}
	openSequence(t, r, b)
	openSequence(t, r, g)
}

func TestFeintSequenceProjectsOwnActOnce(t *testing.T) {
	for _, tc := range []struct {
		name           string
		penalty, bonus int
		second         bool
	}{
		{"parry penalty", 3, 0, false},
		{"repel bonus", 0, 7, false},
		{"both over two feints", 3, 7, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRig(t)
			if tc.penalty > 0 {
				r.grant(t, r.x, parryPenalty(tc.penalty))
			}
			if tc.bonus > 0 {
				r.grant(t, r.x, repelBonusWith(r.y, tc.bonus, nil))
			}
			f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24+tc.penalty, true))
			var g *action.Action
			keys := []float64{24, 19, 17}
			if tc.second {
				g = r.enqueue(t, r.px, sequenceAction(r.x, r.y, 15, true)) // 15 + 13 contra Visão 11
				keys = []float64{24, 20, 19, 17}
			}
			a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 31-tc.bonus, false))
			b := r.enqueue(t, r.pz, sequenceAction(r.z, r.y, 19, false))
			for range 2 {
				expectSequence(t, r.s, keys...)
				if a.Speed.Result != 31-tc.penalty || f.Speed.Result != 24 || !r.holdsOwnAct(t, r.x) {
					t.Fatalf("prévia alterou velocidades ou gastou o saldo: %d e %d", f.Speed.Result, a.Speed.Result)
				}
			}
			openSequence(t, r, f)
			expectSequence(t, r.s, keys[1:]...)
			if g != nil {
				if got := openSequence(t, r, g).Opened.ActionRef().Speed.Result; got != 28 {
					t.Fatalf("segunda finta = %d", got)
				}
				expectSequence(t, r.s, 19, 17)
			}
			openSequence(t, r, b)
			expectSequence(t, r.s, 17)
			if got := openSequence(t, r, a).Opened.ActionRef().Speed.Result; got != 31 || r.holdsOwnAct(t, r.x) {
				t.Fatalf("golpe = %d, saldo restante = %v", got, r.holdsOwnAct(t, r.x))
			}
		})
	}
}

func TestFeintSequenceProjectsBonusLostByEarlierMove(t *testing.T) {
	r := sequenceRig(t)
	r.grant(t, r.x, repelBonusWith(r.y, 7, nil))
	move := dashBy(r.x)
	move.Move.Speed = &action.RollCheck{Context: action.RollContext{Condition: &action.RollCondition{Modifier: 20}}}
	r.enqueue(t, r.px, move)
	f := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, true))
	a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, false))
	b := r.enqueue(t, r.pz, sequenceAction(r.z, r.y, 19, false))
	expectSequence(t, r.s, 32, 24, 24, 19)
	if a.Speed.Result != 31 {
		t.Fatalf("prévia gastou o bônus da fila: %d", a.Speed.Result)
	}
	openSequence(t, r, move)
	expectSequence(t, r.s, 24, 24, 19)
	openSequence(t, r, f)
	openSequence(t, r, a)
	openSequence(t, r, b)
}

// A Guarda particular aberta diante de um alvo não limita a defesa contra outro.
func TestFeintGuardDoesNotFollowNewTarget(t *testing.T) {
	r := sequenceRig(t)
	first := openFeint30(t, r, false)
	setFeintReading(t, r, first, 42)
	next := r.enqueue(t, r.px, sequenceAction(r.x, r.z, 30, true))
	second := openSequence(t, r, next).Opened.ActionRef()
	setFeintReading(t, r, second, second.Feint.Result+5)
	if e, ok := r.s.FeintAgainst(r.x, r.z); !ok || e.Exposed || e.Margin != -5 {
		t.Fatalf("%+v %v", e, ok)
	}
}

func moveKeepsMargin(t *testing.T) *duelRig {
	r := sequenceRig(t)
	first := openFeint30(t, r, false)
	setFeintReading(t, r, first, 39)
	m := r.enqueue(t, r.px, dashBy(r.x))
	openSequence(t, r, m)
	return r
}

// O movimento aproveita a vez e guarda a margem, que não vence com o turno de um terceiro.
func TestFeintMoveMarginSurvivesThirdTurn(t *testing.T) {
	r := moveKeepsMargin(t)
	b := r.enqueue(t, r.py, sequenceAction(r.y, r.z, 35, false))
	openSequence(t, r, b)
	assertFeintEdge(t, r, -9, false)
}

// Uma reação que gasta a barra de ação encerra a margem guardada.
func TestFeintMoveMarginEndsWithActiveReaction(t *testing.T) {
	r := moveKeepsMargin(t)
	b := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 35, false))
	openSequence(t, r, b)
	r.attach(t, r.px, repelTo(r.x, b.GetID(), [2]int{5, 7}))
	if _, ok := r.s.FeintAgainst(r.x, r.y); ok {
		t.Fatal("margem sobreviveu ao repelir")
	}
}

// A ação composta mede a falta pela menor das duas velocidades, seja qual for a barra.
func TestFeintSequenceCompositeUsesSlowerBar(t *testing.T) {
	r := sequenceRig(t)
	first := openFeint30(t, r, false)
	setFeintReading(t, r, first, 30)
	a := sequenceAction(r.x, r.y, 10, false)
	a.Move = dashBy(r.x).Move
	a.Move.Speed = &action.RollCheck{Context: action.RollContext{Condition: &action.RollCondition{Modifier: 40}}}
	r.enqueue(t, r.px, a)
	if a.Speed.Result != 10 || a.Move.FinalSpeed <= 30 {
		t.Fatalf("velocidades = %d/%d", a.Speed.Result, a.Move.FinalSpeed)
	}
	expectSequence(t, r.s, 30)
}

// Prioridade zero já não cabe no round.
func TestFeintSequenceZeroPriorityWaits(t *testing.T) {
	r := sequenceRig(t)
	first := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 12, true))
	first = openSequence(t, r, first).Opened.ActionRef()
	setFeintReading(t, r, first, 12)
	r.enqueue(t, r.px, sequenceAction(r.x, r.y, 24, false))
	expectSequence(t, r.s)
}

// Um repelir suspenso contra a finta não aconteceu, então não rende saldo.
func TestFeintSuspendedRepelEarnsNothing(t *testing.T) {
	r := sequenceRig(t)
	reach := true
	r.s.SetStrikeReach(func(_, _ uuid.UUID, _ *enum.WeaponName) bool { return reach })
	f := openFeint30(t, r, false)
	setFeintReading(t, r, f, 20)
	rep := repelTo(r.y, f.GetID(), [2]int{9, 9})
	r.attach(t, r.py, rep)
	reach = false
	setFeintReading(t, r, f, 42)
	res := r.s.ResolveOpenTurn()
	if live := r.s.GetActiveRound().CurrentTurn().ReactionRef(rep.GetID()); !live.StrikeSuspended {
		t.Fatalf("não suspenso: %+v", live)
	}
	if p := res.CharacterResults[0].Payouts; len(p) != 0 {
		t.Fatalf("saldo de golpe suspenso: %+v", p)
	}
}

// A margem guardada só vence no fim de um round em que o autor podia agir e não agiu. O round do
// próprio movimento conta como ação, e o golpe que a dívida segura na fila não conta contra ele.
func TestFeintMoveMarginRoundWindow(t *testing.T) {
	for _, indebted := range []bool{false, true} {
		r := moveKeepsMargin(t)
		for i, want := range []bool{true, indebted} {
			b := r.enqueue(t, r.py, sequenceAction(r.y, r.z, 35, false))
			openSequence(t, r, b)
			if i == 0 {
				// Com saldo de sobra, só o movimento feito explica a margem continuar.
				r.status(t, r.x).BarFor(action.BarAction).Balance = 300
			}
			if i == 1 && indebted {
				r.status(t, r.x).BarFor(action.BarAction).Balance = -300
				r.enqueue(t, r.px, sequenceAction(r.x, r.y, 20, false))
			}
			if !openNextOrCloseRound(t, r.s) {
				t.Fatal("round deveria fechar")
			}
			if _, ok := r.s.FeintAgainst(r.x, r.y); ok != want {
				t.Fatalf("em dívida = %t, round %d: margem viva = %t", indebted, i+1, ok)
			}
		}
	}
}

// O excedente não passa da soma das faltas: a dívida com que a finta abriu já está na barra, e
// cobrá-la também no atraso contaria duas vezes.
func TestFeintSequenceExcessIsCappedByDelays(t *testing.T) {
	for _, tc := range []struct {
		feints []int
		speed  int
		delay  float64
	}{{[]int{12}, 20, 8}, {[]int{12}, 12, 0}, {[]int{12, 15}, 26, 14}} { // a 2ª finta leva +1 da margem: faltam 4 e depois 10
		r := sequenceRig(t)
		status, err := r.s.GetCharacterStatus(r.x)
		if err != nil {
			t.Fatal(err)
		}
		status.BarFor(action.BarAction).Balance = -200
		var acts []*action.Action
		for _, speed := range tc.feints {
			acts = append(acts, r.enqueue(t, r.px, sequenceAction(r.x, r.y, speed, true)))
		}
		last := r.enqueue(t, r.px, sequenceAction(r.x, r.y, tc.speed, false))
		for _, f := range acts {
			openSequence(t, r, f)
			if !openNextOrCloseRound(t, r.s) {
				t.Fatal("a continuação deveria esperar o round seguinte")
			}
		}
		carry, _ := r.s.BarState(r.x, action.BarAction)
		expectSequence(t, r.s, carry+float64(last.Speed.Result)-tc.delay)
	}
}

// A imitação de um ataque com movimento mostra uma velocidade de movimento própria. Ela não muda
// a vez, as barras nem o mapa.
func TestFeintCompositeShowsItsOwnMoveSpeed(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	src := &scriptedFaces{faces: []int{7, 8, 2, 3, 6, 6}}
	r.s.SetRollSource(src)
	a := fakeAttack(r.x, r.y)
	a.Move = dashBy(r.x).Move
	r.enqueue(t, r.px, a)
	if a.Move.Speed == nil || a.Move.Speed.SkillName != enum.Accelerate.String() || !slices.Equal(a.Move.Speed.Attempts.Primary, []int{2, 3}) ||
		a.Move.FinalSpeed == a.Speed.Result || a.SpeedOn(action.BarMove) != 0 || src.i != 6 {
		t.Fatalf("velocidade falsa = %+v (%d), dados = %d", a.Move.Speed, a.Move.FinalSpeed, src.i)
	}
	fake := a.Move.FinalSpeed
	mustOpen(t, r.s)
	if _, moves := r.s.BarState(r.x, action.BarMove); len(moves) != 0 {
		t.Fatalf("a imitação pagou movimento: %v", moves)
	}
	seen := service.ProjectAction(*a, service.Viewer{}, false)
	if seen.Feint != nil || seen.Speed.Result != 15 || seen.Move.FinalSpeed != fake || seen.Move.Speed.Result != fake || len(seen.Move.Speed.Attempts.Primary) != 0 {
		t.Fatalf("vista da mesa = %+v, %+v", seen.Speed, seen.Move)
	}
	for _, c := range r.s.PlayerBarsView(r.pz, func(uuid.UUID) bool { return true }).Characters {
		if c.CharacterID == r.x && (!slices.Equal(c.Action.Acted, []int{15}) || !slices.Equal(c.Move.Acted, []int{fake})) {
			t.Fatalf("barras da mesa = %+v", c)
		}
	}
}

// Sem ninguém que consiga pagar, a ação de maior prioridade abre e a dívida segue. Só vale para o
// round que ainda não teve turno: depois dele, o round fecha como sempre.
func TestRoundOfDebtorsOpensTheBestAction(t *testing.T) {
	r := sequenceRig(t)
	for id, debt := range map[uuid.UUID]float64{r.x: -40, r.y: -50} {
		status, err := r.s.GetCharacterStatus(id)
		if err != nil {
			t.Fatal(err)
		}
		status.BarFor(action.BarAction).Balance = debt
	}
	r.enqueue(t, r.py, sequenceAction(r.y, r.x, 20, false))
	a := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 14, false))
	expectSequence(t, r.s, -26)
	openSequence(t, r, a)
	if !openNextOrCloseRound(t, r.s) {
		t.Fatal("o round com um turno deveria fechar")
	}
	if carry, _ := r.s.BarState(r.x, action.BarAction); carry != -40 {
		t.Fatalf("dívida = %v", carry)
	}
}
