package matchsession_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestFeintGuardReading(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		third, cancel, public bool
		vision, margin, bias  int
	}{
		{name: "reader", vision: 17, margin: 3, bias: -1},
		{name: "third party", third: true, vision: 21, margin: -1},
		{name: "cancelled continuation", cancel: true, vision: 21, margin: -1},
		{name: "public and private only once", public: true, vision: 17, margin: 3, bias: -1},
		{name: "public after cancellation", cancel: true, public: true, vision: 17, margin: 3, bias: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRig(t)
			first := openFeint30(t, r, false)
			setFeintReading(t, r, first, 42)
			next := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 65, true))
			if tc.cancel {
				if _, err := r.s.CancelAction(r.px, next.GetID()); err != nil {
					t.Fatal(err)
				}
			}
			if tc.public {
				changeStatus(r.s, r.x, effectOf(r.x, statuseffect.KindOpenGuard, statuseffect.Params{}))
			}
			actor, player := r.y, r.py
			if tc.third {
				actor, player = r.z, r.pz
			}
			reply := r.enqueue(t, player, sequenceAction(actor, r.x, 20, true))
			dice := &scriptedFaces{faces: []int{3, 4, 9, 6, 6, 6, 6}}
			r.s.SetRollSource(dice)
			if _, err := r.s.PullAction(reply.GetID()); err != nil {
				t.Fatal(err)
			}
			ck := r.s.Chain(reply.GetID()).FeintChecks[0]
			if ck.Difficulty.Value != 20 || ck.Outcome.Bias != tc.bias {
				t.Errorf("opening: CD %d, bias %d, want 20 and %d", ck.Difficulty.Value, ck.Outcome.Bias, tc.bias)
			}
			replay := &countingSource{face: 1}
			r.s.SetRollSource(replay)
			edit := func(bias, want, margin int) {
				t.Helper()
				if _, _, err := r.s.EditChainTest(ck.ID, matchsession.ChainTestEdit{Modifier: intPtr(10), Bias: &bias}); err != nil {
					t.Fatal(err)
				}
				edge, ok := r.s.FeintAgainst(actor, r.x)
				if !ok || ck.Outcome.Total != want || edge.Margin != margin || replay.rolls != 0 {
					t.Fatalf("edit +%d: vision %d, margin %d, new dice %d, want %d, %d, 0", bias, ck.Outcome.Total, edge.Margin, replay.rolls, want, margin)
				}
			}
			edit(0, tc.vision, tc.margin)
			if tc.bias != 0 {
				edit(1, 21, -1) // A vantagem do mestre cancela a desvantagem.
				edit(0, 17, 3)
				if !slices.Equal(ck.Outcome.Rolled, []int{3, 4, 9}) {
					t.Fatalf("dice %v", ck.Outcome.Rolled)
				}
			}
			if !tc.public && len(r.s.StatusEffectsOf(r.x)) != 0 {
				t.Fatal("private guard became a public status")
			}
		})
	}
}

func TestFeintGuardProjection(t *testing.T) {
	for _, tc := range []struct {
		name              string
		reading, speed    int
		feint, cancel     bool
		predicted, actual int
	}{
		{"reader acts first", 42, 65, true, false, 21, 34},
		{"no follow-up", 42, 0, false, false, 30, 30},
		{"spent on a strike", 42, 29, false, false, 30, 30},
		{"second feint ties", 42, 23, true, false, 30, 30},
		{"second feint still short by nine", 42, 14, true, false, 21, 34},
		{"second feint opens the guard", 39, 10, true, false, 21, 34},
		{"third action cancelled before the second feint", 42, 14, true, true, 30, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRig(t)
			first := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 30, true))
			reply := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 20, true))
			follow := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 21, true))
			openSequence(t, r, first)
			setFeintReading(t, r, first, tc.reading)
			if tc.speed != 0 {
				r.enqueue(t, r.px, sequenceAction(r.x, r.y, tc.speed, tc.feint))
				if tc.feint {
					strike := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 75, false))
					if tc.cancel {
						if _, err := r.s.CancelAction(r.px, strike.GetID()); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			dice := &scriptedFaces{faces: []int{3, 4, 9, 6, 6, 6, 6}}
			r.s.SetRollSource(dice)
			// A prévia só passa 20 − 11 à próxima Finta quando a Visão dispensa dados.
			for range 2 {
				pending := charView(t, r.s.BarsView(true), r.y).Action.Pending
				if !slices.Equal(pending, []int{20, tc.predicted}) || dice.i != 0 {
					t.Errorf("preview %v, %d dice, want [20 %d] and no dice", pending, dice.i, tc.predicted)
					break
				}
			}
			if tc.speed > 0 && tc.speed < 30 {
				mustOpenNext(t, r.s)
			}
			openSequence(t, r, reply)
			if follow.Speed.Result != tc.actual {
				t.Fatalf("actual speed %d, want %d", follow.Speed.Result, tc.actual)
			}
		})
	}
}

func TestFeintGuardProjectionAcrossMove(t *testing.T) {
	for _, tc := range []struct {
		name              string
		linked            bool
		predicted, actual int
	}{
		{"earlier move interrupts the sequence", false, 30, 30},
		{"linked move keeps the guard", true, 21, 34},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRig(t)
			move := dashBy(r.x)
			move.Move.Speed = &action.RollCheck{Context: action.RollContext{Condition: &action.RollCondition{Modifier: 13}}}
			if !tc.linked {
				r.enqueue(t, r.px, move)
			}
			first := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 30, true))
			reply := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 20, true))
			follow := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 21, true))
			openSequence(t, r, first)
			setFeintReading(t, r, first, 42)
			if tc.linked {
				r.enqueue(t, r.px, move)
			} else {
				r.enqueue(t, r.px, sequenceAction(r.x, r.y, 65, true))
				r.enqueue(t, r.px, sequenceAction(r.x, r.y, 75, false))
			}
			dice := &scriptedFaces{faces: []int{3, 4, 9, 6, 6, 6, 6}}
			r.s.SetRollSource(dice)
			pending := charView(t, r.s.BarsView(true), r.y).Action.Pending
			if !slices.Equal(pending, []int{20, tc.predicted}) || dice.i != 0 {
				t.Errorf("preview %v, %d dice, want [20 %d] and no dice", pending, dice.i, tc.predicted)
			}
			openSequence(t, r, move)
			openSequence(t, r, reply)
			if follow.Speed.Result != tc.actual {
				t.Fatalf("actual speed %d, want %d", follow.Speed.Result, tc.actual)
			}
		})
	}
}

func sequenceRigWithVision32(t *testing.T) *duelRig {
	t.Helper()
	r := sequenceRig(t)
	sheet, err := r.s.GetCharSheet(r.y)
	if err != nil {
		t.Fatal(err)
	}
	// Visão passiva 32. A progressão também soma 4 à Finta de B.
	if err := sheet.IncreaseExpForSkill(experience.NewUpgradeCascade(2704), enum.Vision); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFeintGuardProjectionAcrossIndependentSequences(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reverse bool
	}{
		{"22 declared first", false},
		{"30 declared first", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRigWithVision32(t)
			// A terceira ficha fixa o preço antes de os golpes de 75 entrarem na fila.
			opening := r.enqueue(t, r.pz, sequenceAction(r.z, r.x, 10, true))
			openSequence(t, r, opening)
			f22 := sequenceAction(r.x, r.y, 22, true)
			f30 := sequenceAction(r.x, r.y, 30, true)
			order := []*action.Action{f22, f30}
			if tc.reverse {
				slices.Reverse(order)
			}
			for _, feint := range order {
				r.enqueue(t, r.px, feint)
				r.enqueue(t, r.px, sequenceAction(r.x, r.y, 75, false))
			}
			reply := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 10-4, true))
			follow := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 11-4, true))
			dice := &scriptedFaces{faces: []int{3, 4, 9, 6, 6, 6, 6}}
			r.s.SetRollSource(dice)

			// Com preço 10, a Finta 30 abre primeiro e a 22 fica com chave 16.
			openSequence(t, r, f30)
			assertFeintEdge(t, r, -2, false)
			view := r.s.BarsView(true)
			if len(view.Order) == 0 || view.Order[0].Key != 16 {
				t.Fatalf("order %v, want priority 16 for the second feint", view.Order)
			}
			pending := charView(t, view, r.y).Action.Pending
			if !slices.Equal(pending, []int{10, 11}) || dice.i != 0 {
				t.Errorf("preview %v, %d dice, want [10 11] and no dice", pending, dice.i)
			}
			openSequence(t, r, f22)
			assertFeintEdge(t, r, -10, true)
			openSequence(t, r, reply)
			vision := r.s.Chain(reply.GetID()).FeintChecks[0].Outcome.Total
			if vision != 7 || follow.Speed.Result != 14 {
				t.Fatalf("vision %d, speed %d, want 7 and 14", vision, follow.Speed.Result)
			}
		})
	}
}

func TestFeintGuardProjectionAfterLinkedMove(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		linked                        bool
		feint, pending, vision, speed int
	}{
		{"independent feint loses the old guard", false, 23, 10, 11, 10},
		{"continuation keeps the old guard", true, 35, 11, 7, 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRigWithVision32(t)
			second := sequenceAction(r.x, r.y, tc.feint, true)
			declarePair := func() {
				r.enqueue(t, r.px, second)
				r.enqueue(t, r.px, sequenceAction(r.x, r.y, 39, false))
			}
			if !tc.linked {
				declarePair()
			}
			first := r.enqueue(t, r.px, sequenceAction(r.x, r.y, 30, true))
			move := r.enqueue(t, r.px, dashBy(r.x))
			reply := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 10-4, true))
			follow := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 11-4, true))
			openSequence(t, r, first)
			check := r.s.Chain(first.GetID()).FeintChecks[0]
			if _, _, err := r.s.EditChainTest(check.ID, matchsession.ChainTestEdit{Modifier: intPtr(10)}); err != nil {
				t.Fatal(err)
			}
			assertFeintEdge(t, r, -12, true)
			if tc.linked {
				declarePair()
			}

			// Só a Finta declarada depois do movimento herda −12. Ambas abrem
			// em 23 contra 32, mas a falta de 9 só conserva uma Guarda da própria sequência.
			dice := &scriptedFaces{faces: []int{3, 4, 9, 6, 6, 6, 6}}
			r.s.SetRollSource(dice)
			checkPreview := func(view matchsession.BarsView) {
				t.Helper()
				pending := charView(t, view, r.y).Action.Pending
				if !slices.Equal(pending, []int{10, tc.pending}) || dice.i != 0 {
					t.Errorf("preview %v, %d dice, want [10 %d] and no dice", pending, dice.i, tc.pending)
				}
			}
			checkPreview(r.s.BarsView(true))
			openSequence(t, r, move)
			view := r.s.BarsView(true)
			if len(view.Order) == 0 || view.Order[0].Key != 16.5 {
				t.Fatalf("order %v, want priority 16.5 for the second feint", view.Order)
			}
			checkPreview(view)
			openSequence(t, r, second)
			assertFeintEdge(t, r, -9, tc.linked)
			openSequence(t, r, reply)
			vision := r.s.Chain(reply.GetID()).FeintChecks[0].Outcome.Total
			if vision != tc.vision || follow.Speed.Result != tc.speed {
				t.Fatalf("vision %d, speed %d, want %d and %d", vision, follow.Speed.Result, tc.vision, tc.speed)
			}
		})
	}
}

func TestFeintGuardAmbush(t *testing.T) {
	for _, tc := range []struct {
		name          string
		third         bool
		vision, rolls int
		surprised     bool
	}{
		{"reader", false, 15, 3, true},
		{"third party", true, 16, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sequenceRig(t)
			actor, player := r.y, r.py
			if tc.third {
				actor, player = r.z, r.pz
			}
			r.s.SetPerceptionPath(unobstructedSight)
			r.s.SetRollSource(fixedSource{face: 8})
			o, _, err := r.s.Hide(actor, uuid.New(), uuid.New(), false, unobstructedSight)
			if err != nil || o.Stealth.Outcome.Total != 16 {
				t.Fatalf("stealth %+v, %v", o.Stealth, err)
			}
			r.s.SetRollSource(fixedSource{face: 6})
			first := openFeint30(t, r, false)
			setFeintReading(t, r, first, 42)
			r.enqueue(t, r.px, sequenceAction(r.x, r.y, 65, true))
			strike := r.enqueue(t, player, sequenceAction(actor, r.x, 20, false))
			tr, err := r.s.PullAction(strike.GetID())
			if err != nil {
				t.Fatal(err)
			}
			dice := &scriptedFaces{faces: []int{9, 7, 8, 1}}
			r.s.SetRollSource(dice)
			report, _, err := r.s.Ambush(actor, tr.Opened.GetID(), strike.GetID(), strike.TargetID)
			if err != nil || report == nil || len(report.Readings) != 1 {
				t.Fatalf("ambush %+v, %v", report, err)
			}
			ck := report.Readings[0].Check
			surprised := r.s.Surprised(strike.GetID(), r.x)
			if ck.Subject.Skill != enum.Vision || ck.Outcome.Passive || ck.Outcome.Total != tc.vision || dice.i != tc.rolls || surprised != tc.surprised {
				t.Fatalf("vision %+v, %d dice, surprised %v, want %d, %d, %v", ck.Outcome, dice.i, surprised, tc.vision, tc.rolls, tc.surprised)
			}
		})
	}
}

func TestFeintGuardNullifiedSight(t *testing.T) {
	r := sequenceRig(t)
	first := openFeint30(t, r, false)
	setFeintReading(t, r, first, 42)
	r.enqueue(t, r.px, sequenceAction(r.x, r.y, 65, true))
	blind := effectOf(r.x, statuseffect.KindSense, statuseffect.Params{Level: statuseffect.SenseNullified})
	blind.Sense = statuseffect.SenseVision
	changeStatus(r.s, r.x, blind)
	reply := r.enqueue(t, r.py, sequenceAction(r.y, r.x, 20, true))
	if _, err := r.s.PullAction(reply.GetID()); err != nil {
		t.Fatal(err)
	}
	ck := r.s.Chain(reply.GetID()).FeintChecks[0]
	if !ck.Outcome.AutoFailed || !ck.Attempts.IsEmpty() || !slices.Equal(ck.AutoFailKinds, []statuseffect.Kind{statuseffect.KindSense}) {
		t.Fatalf("nullified vision %+v, dice %+v, causes %v", ck.Outcome, ck.Attempts, ck.AutoFailKinds)
	}
}

func TestFeintGuardPerHiddenOpponent(t *testing.T) {
	r := sequenceRig(t)
	first := openFeint30(t, r, false)
	setFeintReading(t, r, first, 42)
	r.enqueue(t, r.px, sequenceAction(r.x, r.y, 65, true))
	for _, actor := range []uuid.UUID{r.y, r.z} {
		o, _, err := r.s.Hide(actor, uuid.New(), uuid.New(), false, unobstructedSight)
		if err != nil || len(o.Readings) != 2 {
			t.Fatalf("hide %+v, %v", o, err)
		}
		for _, reading := range o.Readings {
			ck := reading.Check
			want := 0
			if actor == r.y && ck.CharacterID == r.x {
				want = -1
			}
			if !ck.Outcome.Passive || ck.Outcome.Bias != want {
				t.Errorf("ordinary vision %+v, want bias %d", ck.Outcome, want)
			}
		}
	}
	dice := &scriptedFaces{faces: []int{9, 7, 8, 1}}
	r.s.SetRollSource(dice)
	o, err := r.s.Search(r.x, uuid.New(), uuid.New(), enum.Vision, unobstructedSight)
	if err != nil || len(o.Readings) != 2 || dice.i != 3 {
		t.Fatalf("search %v, %d targets, %d dice", err, len(o.Readings), dice.i)
	}
	for _, reading := range o.Readings {
		want := 16
		if reading.TargetID == r.y {
			want = 15
		}
		if out := reading.Check.Outcome; out.Total != want {
			t.Errorf("search %+v, want %d", out, want)
		}
	}
}
