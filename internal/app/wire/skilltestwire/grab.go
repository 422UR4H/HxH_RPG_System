package skilltestwire

import "github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"

// Grab é a disputa no WS e no histórico. Só o mestre lê dados e o veto.
type Grab struct {
	Contact           bool     `json:"contact"`
	Held              bool     `json:"held,omitempty"`
	ApplyRestraint    bool     `json:"applyRestraint,omitempty"`
	AlreadyRestrained bool     `json:"alreadyRestrained,omitempty"`
	Vetoed            bool     `json:"vetoed,omitempty"`
	ResistanceSkill   string   `json:"resistanceSkill,omitempty"`
	Grab              *Outcome `json:"grab,omitempty"`
	Resistance        *Outcome `json:"resistance,omitempty"`
	Defense           *Outcome `json:"defense,omitempty"`
	GrabTotal         *int     `json:"grabTotal,omitempty"`
	ResistanceTotal   *int     `json:"resistanceTotal,omitempty"`
	DefenseTotal      *int     `json:"defenseTotal,omitempty"`
}

func GrabOf(g *service.GrabOutcome, master bool) *Grab {
	if g == nil {
		return nil
	}
	out := &Grab{Contact: g.Contact}
	if !g.Contact {
		return out
	}
	out.Held = g.Held
	out.ResistanceSkill = g.ResistanceSkill
	if master {
		out.ApplyRestraint = g.ApplyRestraint
		out.AlreadyRestrained = g.AlreadyRestrained
		out.Vetoed = g.Vetoed
		out.Grab = OutcomeOf(&g.Grab)
		out.Resistance = OutcomeOf(&g.Resistance)
		out.Defense = OutcomeOf(&g.Defense)
	} else {
		out.GrabTotal = &g.Grab.Total
		out.ResistanceTotal = &g.Resistance.Total
		out.DefenseTotal = &g.Defense.Total
	}
	return out
}
