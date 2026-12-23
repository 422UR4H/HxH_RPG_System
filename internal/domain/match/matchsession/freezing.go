package matchsession

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

var coldSteps = [...]struct {
	test     se.TestRef
	children []se.Draft
}{
	{},
	{se.TestRef{Skill: enum.Tenacity}, []se.Draft{
		{Kind: se.KindSlowed},
		{Kind: se.KindSense, Sense: se.SenseTact, Params: se.ParamsInput{Level: se.SenseImpaired, Faces: []se.TouchFace{se.FaceTouch}}},
	}},
	{se.TestRef{Skill: enum.Energy}, []se.Draft{{Kind: se.KindWeakened, Aptitude: se.AptitudePhysical}}},
	{se.TestRef{Attribute: enum.Resilience}, []se.Draft{{Kind: se.KindWeakened, Aptitude: se.AptitudeMental}}},
	{se.TestRef{Skill: enum.WillPower}, []se.Draft{{Kind: se.KindWeakened, Aptitude: se.AptitudeSpiritual}}},
	{se.TestRef{Skill: enum.Vitality}, []se.Draft{{Kind: se.KindUnconscious}}},
}

// ColdChildren percorre os degraus atravessados, inclusive ao aplicar ou tirar o frio à mão.
// O Caído que acompanha o Inconsciente é independente. No Tato já afetado só se empresta o toque.
func ColdChildren(effects []se.Effect, cold se.Effect, from, to int, now time.Time) ([]se.Effect, []se.Write) {
	next := cloneEffects(effects)
	var writes []se.Write
	for from != to {
		step := from
		entering := from < to
		if entering {
			from++
			step = from
		} else {
			from--
		}
		for _, d := range coldSteps[step].children {
			key := se.Effect{Kind: d.Kind, Sense: d.Sense, Aptitude: d.Aptitude}.Identity()
			i := slices.IndexFunc(next, func(e se.Effect) bool { return e.Identity() == key })
			if i < 0 {
				if !entering {
					continue
				}
				updated, added, _, err := se.Apply(next, cold.CharacterID, d, uuid.New, now)
				if err != nil {
					panic(err)
				} // Os rascunhos são fixos e validados pelos testes da escada.
				added[0].Params.ColdSource = cold.ID
				updated[len(next)] = added[0].Clone()
				next = updated
				writes = append(writes, se.ApplyWrites(added, nil)...)
				continue
			}
			e := next[i]
			e.UpdatedAt = now
			switch {
			case entering:
				if d.Sense != se.SenseTact || slices.Contains(e.Params.Faces, se.FaceTouch) {
					continue
				}
				e.Params.Faces = append(e.Params.Faces, se.FaceTouch)
				e.Params.ColdTouch = true
				e.Params.ColdSource = cold.ID
			case e.Params.ColdSource != cold.ID:
				continue
			case e.Params.ColdTouch:
				e.Params.Faces = slices.DeleteFunc(e.Params.Faces, func(f se.TouchFace) bool { return f == se.FaceTouch })
				e.Params.ColdTouch = false
				e.Params.ColdSource = uuid.Nil
			default:
				next = slices.Delete(next, i, i+1)
				writes = append(writes, se.Write{Effect: e, Delete: true, Event: &se.Event{Change: se.ChangeRemoved}})
				continue
			}
			next[i] = e
			writes = append(writes, se.ApplyWrites(nil, &e)...)
		}
	}
	return next, writes
}

// A morte pelo frio é previsível antes de rolar a Cura ou uma recuperação no mesmo segundo.
func (c *simChar) freezesNext() bool {
	for _, e := range c.effects {
		if e.Kind != se.KindFreezing {
			continue
		}
		state := e.Params.Cold
		return state.Mode == "cold" && state.Step == 5 && state.UnconsciousRises == 29 && se.AdvanceCold(&e.Params, 1) > 0
	}
	return false
}

func (s *MatchSession) chargeCold(p *ChargePlan, c *simChar, t time.Time) {
	i := slices.IndexFunc(c.effects, func(e se.Effect) bool { return e.Kind == se.KindFreezing })
	if i < 0 {
		return
	}
	e := &c.effects[i]
	if se.AdvanceCold(&e.Params, 1) == 0 {
		return
	}
	state := &e.Params.Cold
	before := state.Step
	if state.Mode == "cold" {
		state.Bar++
		if before == 5 {
			state.UnconsciousRises++
			if state.UnconsciousRises == 30 {
				c.diedAt = &t
				c.coldDeath = true
			}
		} else {
			ck := s.automaticCheck(p, c, *e, coldSteps[before+1].test)
			ck.NoDifficulty = false
			ck.Difficulty.Value = state.Bar
			if !ck.Passed() {
				state.Step++
			}
		}
	} else {
		state.Bar--
		if state.Step > 0 {
			state.Descents++
			if state.Bar == 0 || state.Descents == 5 {
				state.Step--
				if state.Bar == 0 {
					state.Step = 0
				}
				state.Descents = 0
				state.UnconsciousRises = 0
			}
		}
	}
	cold := e.Clone()
	if state.Bar == 0 {
		c.remove(i, cold)
	} else {
		c.transitions = append(c.transitions, se.ApplyWrites(nil, &cold)...)
	}
	if before != cold.Params.Cold.Step {
		next, writes := ColdChildren(c.effects, cold, before, cold.Params.Cold.Step, time.Time{})
		c.effects = next
		c.transitions = append(c.transitions, writes...)
	}
}

// skipColdSeconds só pula segundos sem perda de Vida, testes ou transições.
func (p *ChargePlan) skipColdSeconds(limit int) int {
	if limit <= 1 {
		return 0
	}
	var active []*se.Params
	for _, c := range p.chars {
		if c.diedAt != nil {
			continue
		}
		for i, e := range c.effects {
			if se.LosesHP(e.Kind) {
				return 0
			}
			if _, ok := se.RecoveryOf(e); ok && !c.stalled[e.ID] {
				return 0
			}
			if e.Kind == se.KindFreezing {
				limit = min(limit, se.ColdInterval(e.Params)-e.Params.Cold.Elapsed-1)
				if limit <= 0 {
					return 0
				}
				active = append(active, &c.effects[i].Params)
			}
		}
	}
	for _, params := range active {
		se.AdvanceCold(params, limit)
	}
	return limit
}
