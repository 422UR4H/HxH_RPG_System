package skilltest

import (
	"maps"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Batch é o pedido do mestre: um ou mais testes com o mesmo modo de mostrar.
type Batch struct {
	ID, MatchID, MasterID uuid.UUID
	SceneID, RoundID      uuid.UUID
	TurnID                *uuid.UUID // turno aberto no pedido (o histórico o põe nele)
	Display               DisplayMode
	Public, Passive       bool
	Checks                []*Check
	CreatedAt             time.Time
	ConcludedAt           *time.Time
	RollMissing           *bool // como foi concluído
	Version               int   // sobe a cada mudança (D4)
}

// Check devolve o teste com esse id, ou nil.
func (b *Batch) Check(id uuid.UUID) *Check {
	for _, c := range b.Checks {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Concluded diz se o mestre já concluiu o lote.
func (b *Batch) Concluded() bool { return b.ConcludedAt != nil }

// Clone faz cópia profunda: o retrato tirado sob a trava pode ser gravado depois, sem que uma
// escrita da sessão o altere.
func (b *Batch) Clone() Batch {
	c := *b
	c.TurnID = clonePtr(b.TurnID)
	c.ConcludedAt = clonePtr(b.ConcludedAt)
	c.RollMissing = clonePtr(b.RollMissing)
	if b.Checks != nil {
		c.Checks = make([]*Check, len(b.Checks))
		for i, ch := range b.Checks {
			c.Checks[i] = ch.clone()
		}
	}
	return c
}

func (c *Check) clone() *Check {
	if c == nil {
		return nil
	}
	out := *c
	out.Difficulty.Dice = slices.Clone(c.Difficulty.Dice)
	out.Difficulty.Rolled = slices.Clone(c.Difficulty.Rolled)
	if c.Failure.Statuses != nil {
		out.Failure.Statuses = make([]statuseffect.Draft, len(c.Failure.Statuses))
		for i, d := range c.Failure.Statuses {
			out.Failure.Statuses[i] = cloneDraft(d)
		}
	}
	if c.Failure.Damage != nil {
		d := *c.Failure.Damage
		d.Dice = slices.Clone(d.Dice)
		d.Rolled = slices.Clone(d.Rolled)
		out.Failure.Damage = &d
	}
	out.Attempts.Primary = slices.Clone(c.Attempts.Primary)
	out.Attempts.Extra = slices.Clone(c.Attempts.Extra)
	out.PastSubjects = slices.Clone(c.PastSubjects)
	out.SwapTo = clonePtr(c.SwapTo)
	out.Outcome = cloneOutcome(c.Outcome)
	if c.Hold != nil {
		h := *c.Hold
		h.Grab = *cloneOutcome(&c.Hold.Grab)
		h.Viewers = slices.Clone(h.Viewers)
		out.Hold = &h
	}
	out.AutoFailKinds = slices.Clone(c.AutoFailKinds)
	if c.Consequence != nil {
		q := *c.Consequence
		q.Applied = slices.Clone(q.Applied)
		q.Skipped = slices.Clone(q.Skipped)
		if q.Damage != nil {
			d := *q.Damage
			d.DefenseRoll = cloneOutcome(d.DefenseRoll)
			q.Damage = &d
		}
		q.Stun = q.Stun.clone()
		out.Consequence = &q
	}
	out.Viewers = slices.Clone(c.Viewers)
	out.ResolvedAt = clonePtr(c.ResolvedAt)
	out.BreaksOverride = clonePtr(c.BreaksOverride)
	out.Against = clonePtr(c.Against)
	if c.ThingRestraint != nil {
		e := c.ThingRestraint.Clone()
		out.ThingRestraint = &e
	}
	out.ThingViewers = slices.Clone(c.ThingViewers)
	return &out
}

func cloneOutcome(o *service.RollOutcome) *service.RollOutcome {
	if o == nil {
		return nil
	}
	c := *o
	c.Dice = slices.Clone(o.Dice)
	c.Rolled = slices.Clone(o.Rolled)
	return &c
}

func cloneDraft(d statuseffect.Draft) statuseffect.Draft {
	c := d
	p := &c.Params
	p.Domains = slices.Clone(d.Params.Domains)
	p.Faces = slices.Clone(d.Params.Faces)
	if d.Params.Injuries != nil {
		p.Injuries = make(map[statuseffect.Domain]statuseffect.InjuryLevel, len(d.Params.Injuries))
		for k, v := range d.Params.Injuries {
			p.Injuries[k] = v
		}
	}
	p.Points = clonePtr(d.Params.Points)
	p.Intensity = clonePtr(d.Params.Intensity)
	p.Cold = clonePtr(d.Params.Cold)
	p.Penalty = clonePtr(d.Params.Penalty)
	p.Disadvantage = clonePtr(d.Params.Disadvantage)
	p.Irresistible = clonePtr(d.Params.Irresistible)
	p.ControllerID = clonePtr(d.Params.ControllerID)
	p.HolderID = clonePtr(d.Params.HolderID)
	p.RecoveryTest = clonePtr(d.Params.RecoveryTest)
	p.InjuryLevels = maps.Clone(d.Params.InjuryLevels)
	if d.Params.Difficulty != nil {
		in := *d.Params.Difficulty
		in.Value = clonePtr(in.Value)
		in.Dice = slices.Clone(in.Dice)
		p.Difficulty = &in
	}
	if d.Params.RolledDifficulty != nil {
		rd := d.Params.RolledDifficulty.Clone()
		p.RolledDifficulty = &rd
	}
	if d.BringAlong != nil {
		c.BringAlong = maps.Clone(d.BringAlong)
	}
	if d.Audience != nil {
		a := *d.Audience
		a.Players = slices.Clone(a.Players)
		c.Audience = &a
	}
	return c
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
