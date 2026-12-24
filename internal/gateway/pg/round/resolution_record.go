package round

import (
	"encoding/json"
	"log"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// The persisted shape of a settled resolution.
//
// It is an EXPLICIT record rather than json.Marshal on service.TurnResolution, for two
// reasons that are not style:
//
//   - battle.Blow has none of its fields exported, so it would serialize as {} — a silent
//     hole. It is also derived and carries no numbers (see its own doc), so it is dropped
//     here on purpose rather than half-written.
//   - match.Scope keeps kind and id private, so a Payout's Against would be lost the same
//     silent way. It travels through Scope.Kind()/ID() and comes back through ScopeFrom.
//
// Being explicit cuts both ways: every omission below is CHOSEN, not accidental, and has to
// be justified in this comment or in the record's own fields. Three fields of
// service.TurnResolution are dropped on purpose:
//
//   - Blows ([]*battle.Blow) — the same reason as above: Blow carries no numbers by its own
//     doc, only the shape of the exchange. The arithmetic it points at is already on
//     CharacterResult, which this record does keep.
//   - PendingReactions ([]service.PendingReaction) — transient master-side to-do state (see
//     its own doc comment on TurnResolution): the reactions attached but not yet given the
//     floor. It describes what has NOT happened yet, not an outcome of the collision, so it
//     has nothing to persist once the turn is closed and settled.
//   - Conditions ([]service.CheckCondition) — the master's conditions in force on the OPEN
//     turn (the resolver does not even fill it once settled). Each one already lives in the
//     actions table, inside the RollCheck it bends; a copy here would be a second source of
//     truth that can diverge (spec 2026-10-09 D5).
//
// (One more, ReactionResults, used to be listed here as an unimplemented stub. It no longer
// exists on TurnResolution at all — every reaction outcome is on the CharacterResult of the
// target that sent it, and this record already keeps those.)
//
// Tags are camelCase, like every other wire shape in this repo.
type resolutionRecord struct {
	FeintActionID  uuid.UUID          `json:"feintActionId,omitzero"`
	FeintActorID   uuid.UUID          `json:"feintActorId,omitzero"`
	Counterattacks []counterRecord    `json:"counterattacks,omitempty"`
	Suspended      map[uuid.UUID]bool `json:"suspended,omitempty"`
	Return         *returnRecord      `json:"return,omitempty"`
	IsSettled      bool               `json:"isSettled"`
	// DamageSkill is what measured the damage (always "Force" now; rows from before the swap
	// went away may say "Grab" or "None", read as stored). Absent on a turn with no attack.
	DamageSkill  string                  `json:"damageSkill,omitempty"`
	ActionResult rollResultRecord        `json:"actionResult"`
	Characters   []characterResultRecord `json:"characters"`
	// WallResults holds the wall's ID, not its full mapentity.WallSegment: the wall's
	// geometry and live state already live in the map tables, and copying them into a turn
	// snapshot would create a second source of truth that drifts the moment the wall
	// changes again. Only the outcome of THIS turn's hit on it is this record's business.
	WallResults []wallResultRecord `json:"wallResults,omitempty"`
	// Errors is what the engine could NOT compute for this turn. It is persisted rather than
	// dropped because a missing-sheet fault means a target the action aimed at produced no
	// characterResultRecord at all — and a history that kept the silence would read back, a
	// year later, as a turn that simply never targeted them.
	Errors []resolutionErrorRecord `json:"errors,omitempty"`
}

type resolutionErrorRecord struct {
	// Subject: omitempty is a no-op on a uuid.UUID ([16]byte), same as ReactionID and
	// modifierRecord.AgainstID below.
	Subject uuid.UUID `json:"subject"`
	Kind    string    `json:"kind"`
	Detail  string    `json:"detail,omitempty"`
}

type rollResultRecord struct {
	SkillName         string `json:"skillName"`
	SkillValue        int    `json:"skillValue"`
	DiceRolled        []int  `json:"diceRolled"`
	Total             int    `json:"total"`
	IsCritical        bool   `json:"isCritical"`
	IsCriticalFailure bool   `json:"isCriticalFailure"`
	Margin            *int   `json:"margin,omitempty"`
	AutoFailed        bool   `json:"autoFailed,omitempty"`
}

// rollOutcomeRecord mirrors service.RollOutcome field-for-field, in order, for the same
// direct-type-conversion reason as rollResultRecord below: RollOutcome and RollResult are
// different structs (RollOutcome carries Bias/Modifier/Passive/DiceTotal, the DERIVED numbers
// the action's own RollCheck.Attempts JSON does not have) and must not be conflated. This is
// what Task 6 exists to save for Hit/Dodge/Defense: the dice themselves are already
// persisted via the action row; the ladder-independent roll math is not, without this.
type rollOutcomeRecord struct {
	SkillName         string `json:"skillName"`
	SkillValue        int    `json:"skillValue"`
	Dice              []int  `json:"dice,omitempty"`
	DiceTotal         int    `json:"diceTotal"`
	Bias              int    `json:"bias"`
	Modifier          int    `json:"modifier"`
	Passive           bool   `json:"passive"`
	Total             int    `json:"total"`
	IsCritical        bool   `json:"isCritical"`
	IsCriticalFailure bool   `json:"isCriticalFailure"`
	Rolled            []int  `json:"rolled,omitempty"`
	AutoFailed        bool   `json:"autoFailed,omitempty"`
	// Short não é gravado: é o pedido de dados de um Derive, sem sentido depois do fechamento.
	Short int `json:"-"`
}

// A Defesa do atacante pertence ao alvo que devolveu o dano. A soma
// pertence ao turno. A Tenacidade é remontada pelo teste automático
// para que o histórico respeite os leitores gravados no fechamento.
type returnedDamageRecord struct {
	Raw     int               `json:"raw"`
	Defense rollOutcomeRecord `json:"defense"`
	Final   int               `json:"final"`
}

type counterRecord struct {
	ActionID uuid.UUID             `json:"actionId"`
	ActorID  uuid.UUID             `json:"actorId"`
	Result   characterResultRecord `json:"result"`
	Return   *returnRecord         `json:"return,omitempty"`
}
type returnRecord struct {
	ActorID uuid.UUID `json:"actorId"`
	Final   int       `json:"final"`
	Dies    bool      `json:"dies,omitempty"`
}

// A disputa não carrega holderId. O vínculo pertence ao efeito Preso.
type grabRecord struct {
	Contact           bool              `json:"contact"`
	Held              bool              `json:"held,omitempty"`
	ApplyRestraint    bool              `json:"applyRestraint,omitempty"`
	AlreadyRestrained bool              `json:"alreadyRestrained,omitempty"`
	Vetoed            bool              `json:"vetoed,omitempty"`
	ResistanceSkill   string            `json:"resistanceSkill,omitempty"`
	Grab              rollOutcomeRecord `json:"grab"`
	Resistance        rollOutcomeRecord `json:"resistance"`
	Defense           rollOutcomeRecord `json:"defense"`
}

type characterResultRecord struct {
	Grab     *grabRecord           `json:"grab,omitempty"`
	Returned *returnedDamageRecord `json:"returned,omitempty"`
	TargetID uuid.UUID             `json:"targetId"`
	// ReactionID is a real sentinel, not an omission: uuid.Nil already means "no reaction
	// was opened" throughout this codebase (see action.Action.ReactToID), so it is written
	// as-is rather than elided — omitempty is a no-op on a fixed-size [16]byte array anyway
	// (see modifierRecord.AgainstID below).
	ReactionID          uuid.UUID `json:"reactionId"`
	ReactionKind        string    `json:"reactionKind,omitempty"`
	ReactionTotal       int       `json:"reactionTotal,omitempty"`
	ReactionStopsAttack bool      `json:"reactionStopsAttack,omitempty"`
	AttackStopped       bool      `json:"attackStopped,omitempty"`
	Avoided             bool      `json:"avoided"`
	Defended            bool      `json:"defended"`
	// Hit, Dodge and Defense are the derived roll math Task 6 exists to save — see
	// rollOutcomeRecord's own doc. Defense is the zero value when a dodge already stopped
	// the attack, same as on service.CharacterResult itself.
	Hit             rollOutcomeRecord `json:"hit"`
	Dodge           rollOutcomeRecord `json:"dodge"`
	Defense         rollOutcomeRecord `json:"defense"`
	Ladder          ladderRecord      `json:"ladder"`
	DamageDice      []int             `json:"damageDice,omitempty"`
	RawDamage       int               `json:"rawDamage"`
	DefenseApplied  int               `json:"defenseApplied"`
	EffectiveDamage int               `json:"effectiveDamage"`
	CriticalDamage  bool              `json:"criticalDamage,omitempty"`
	Dies            bool              `json:"dies,omitempty"`
	Payouts         []modifierRecord  `json:"payouts,omitempty"`
	// Escape is the escape's verdict and, when it failed, where the master put the piece —
	// what the history needs to say why a piece moved or did not (B13). nil outside the
	// escapes, and written as absent rather than as a zero verdict: an empty record would read
	// back as "an escape that failed both halves", which is a different claim.
	Escape *escapeRecord `json:"escape,omitempty"`
}

// escapeRecord mirrors service.EscapeResult field for field. AwaitsMaster is NOT stored: it
// is a wire derivation (failed and no landing), recomputed wherever it is shown.
//
// LandingViews is NOT part of service.EscapeResult: it is who saw where the piece ENDED live —
// a failed escape's Landing, or an escaped one's own destination (its reaction's
// move.position) — recorded at the close by the settled resolution_updated's own landing gate
// (owner decision, 2026-10-01): {"<playerUUID>": "full"}, master and the escaper's owner never
// in it. It travels beside the resolution (TurnCloseData.LandingViews,
// HistoryTurn.LandingViews) rather than inside the domain's result, where every other reader
// of it would have to remember to drop it. Absent on an escape whose piece did not move and on
// every row written before it existed: the history then shows where the piece went to nobody
// but the master and the owner (fails closed).
type escapeRecord struct {
	MovePassed   bool                            `json:"movePassed"`
	DodgePassed  bool                            `json:"dodgePassed"`
	Escaped      bool                            `json:"escaped"`
	Landing      *[3]int                         `json:"landing,omitempty"`
	LandingViews map[uuid.UUID]masteraction.View `json:"landingViews,omitempty"`
}

type ladderRecord struct {
	Rung       string `json:"rung,omitempty"`
	Margin     int    `json:"margin,omitempty"`
	Difference int    `json:"difference,omitempty"`
}

type modifierRecord struct {
	Amount      int    `json:"amount"`
	Bias        int    `json:"bias"`
	Applies     string `json:"applies"`
	Source      string `json:"source"`
	AgainstKind string `json:"againstKind"`
	// AgainstID: omitempty is a no-op here (uuid.UUID is [16]byte; encoding/json never
	// elides a fixed-size array), and it is written as-is like ReactionID above — the zero
	// UUID is exactly what ScopeAnyone/ScopeAllBut's own "no single target" case already
	// means, not a hole in the data.
	AgainstID uuid.UUID `json:"againstId"`
	ExpiresAt string    `json:"expiresAt"`
	Reason    string    `json:"reason,omitempty"`
	// MadeWith fica de fora: a arma do bônus do repelir só serve à sessão, que decide se o
	// próximo golpe o usa, e o payout ao vivo também não a mostra.
}

// wallResultRecord is one wall's outcome from this turn's attack — the wall's own current
// geometry/HP/open/locked state is NOT copied here; that lives in the map tables and is
// read from there. See resolutionRecord.WallResults for why.
type wallResultRecord struct {
	WallID          string `json:"wallId"`
	EffectiveDamage int    `json:"effectiveDamage"`
	ReboundDamage   int    `json:"reboundDamage"`
	Kind            string `json:"kind"`
	Failure         string `json:"failure,omitempty"`
	// HiddenSecretDoor: the wall was a secret door nobody but the master had been shown when
	// the turn closed. Kept so the history's projection can still withhold it — the row has the
	// id only, not the wall.
	HiddenSecretDoor bool `json:"hiddenSecretDoor,omitempty"`
}

// encodeResolution returns nil (SQL NULL) for a nil resolution. A turn that resolved nothing
// stores nothing — a zero-value record would read back as "a collision that produced zero",
// which is a different claim.
//
// landingViews (keyed by the escaping character, CharacterResult.TargetID) goes into each
// escape entry whose piece moved — a landing, or escaped — see escapeRecord.LandingViews.
func encodeResolution(res *service.TurnResolution, landingViews map[uuid.UUID]map[uuid.UUID]masteraction.View, reactions ...action.Action) ([]byte, error) {
	if res == nil {
		return nil, nil
	}
	rec := resolutionRecord{
		FeintActionID: res.FeintActionID, FeintActorID: res.FeintActorID,
		IsSettled:    res.IsSettled,
		DamageSkill:  res.DamageSkill,
		ActionResult: rollResultRecord(res.ActionResult),
		Characters:   make([]characterResultRecord, 0, len(res.CharacterResults)),
	}
	for _, re := range reactions {
		if re.StrikeSuspended {
			if rec.Suspended == nil {
				rec.Suspended = map[uuid.UUID]bool{}
			}
			rec.Suspended[re.GetID()] = true
		}
	}
	toReturn := func(r *service.ReturnResult) *returnRecord {
		if r == nil {
			return nil
		}
		return &returnRecord{ActorID: r.ActorID, Final: r.Final, Dies: r.Dies}
	}
	character := func(cr service.CharacterResult) characterResultRecord {
		out := characterResultRecord{
			TargetID: cr.TargetID, ReactionID: cr.ReactionID,
			ReactionKind: cr.ReactionKind, ReactionTotal: cr.ReactionTotal,
			ReactionStopsAttack: cr.ReactionStopsAttack, AttackStopped: cr.AttackStopped,
			Avoided: cr.Avoided, Defended: cr.Defended,
			Hit: rollOutcomeRecord(cr.Hit), Dodge: rollOutcomeRecord(cr.Dodge),
			Defense: rollOutcomeRecord(cr.Defense),
			Ladder: ladderRecord{
				Rung: string(cr.Ladder.Rung), Margin: cr.Ladder.Margin,
				Difference: cr.Ladder.Difference,
			},
			DamageDice: cr.DamageDice, RawDamage: cr.RawDamage,
			DefenseApplied: cr.DefenseApplied, EffectiveDamage: cr.EffectiveDamage,
			CriticalDamage: cr.CriticalDamage, Dies: cr.Dies,
		}
		if g := cr.Grab; g != nil {
			out.Grab = &grabRecord{
				Contact: g.Contact, Held: g.Held, ApplyRestraint: g.ApplyRestraint,
				AlreadyRestrained: g.AlreadyRestrained, Vetoed: g.Vetoed, ResistanceSkill: g.ResistanceSkill,
				Grab: rollOutcomeRecord(g.Grab), Resistance: rollOutcomeRecord(g.Resistance), Defense: rollOutcomeRecord(g.Defense),
			}
		}
		if r := cr.Returned; r != nil {
			out.Returned = &returnedDamageRecord{Raw: r.Raw, Defense: rollOutcomeRecord(r.Defense), Final: r.Final}
		}
		if cr.Escape != nil {
			out.Escape = &escapeRecord{
				MovePassed: cr.Escape.MovePassed, DodgePassed: cr.Escape.DodgePassed,
				Escaped: cr.Escape.Escaped, Landing: copyPosition(cr.Escape.Landing),
			}
			if cr.Escape.Landing != nil || cr.Escape.Escaped {
				out.Escape.LandingViews = landingViews[cr.TargetID]
			}
		}
		for _, m := range cr.Payouts {
			out.Payouts = append(out.Payouts, modifierRecord{
				Amount: m.Amount, Bias: m.Bias, Applies: string(m.Applies),
				Source: string(m.Source), AgainstKind: m.Against.Kind(),
				AgainstID: m.Against.ID(), ExpiresAt: string(m.ExpiresAt), Reason: m.Reason,
			})
		}
		return out
	}
	rec.Return = toReturn(res.Return)
	for _, cr := range res.CharacterResults {
		rec.Characters = append(rec.Characters, character(cr))
	}
	for _, strike := range res.Counterattacks {
		rec.Counterattacks = append(rec.Counterattacks, counterRecord{ActionID: strike.ActionID, ActorID: strike.ActorID, Result: character(strike.Result), Return: toReturn(strike.Return)})
	}
	for _, e := range res.Errors {
		rec.Errors = append(rec.Errors, resolutionErrorRecord{
			Subject: e.Subject, Kind: string(e.Kind), Detail: e.Detail,
		})
	}
	for _, wr := range res.WallResults {
		rec.WallResults = append(rec.WallResults, wallResultRecord{
			WallID: wr.UpdatedWall.ID, EffectiveDamage: wr.EffectiveDamage,
			ReboundDamage: wr.ReboundDamage, Kind: string(wr.Kind), Failure: wr.Failure,
			HiddenSecretDoor: wr.UpdatedWall.WallType == mapentity.WallTypeSecretDoor && !wr.UpdatedWall.Revealed,
		})
	}
	return json.Marshal(rec)
}

// DecodeResolution rebuilds a settled resolution read back from turns.resolution. Exported
// because the history read path in this package and its tests both need it.
//
// A row that will not decode returns nil and logs: a turn whose stored collision is
// unreadable is still a turn that happened, and the history must show the declaration rather
// than fail the whole match's history over one bad row.
func DecodeResolution(raw []byte) *service.TurnResolution {
	if len(raw) == 0 {
		return nil
	}
	var rec resolutionRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		log.Printf("DecodeResolution: %v", err)
		return nil
	}
	out := &service.TurnResolution{
		FeintActionID: rec.FeintActionID, FeintActorID: rec.FeintActorID,
		IsSettled:        rec.IsSettled,
		DamageSkill:      rec.DamageSkill,
		ActionResult:     service.RollResult(rec.ActionResult),
		CharacterResults: make([]service.CharacterResult, 0, len(rec.Characters)),
	}
	toReturn := func(r *returnRecord) *service.ReturnResult {
		if r == nil {
			return nil
		}
		return &service.ReturnResult{ActorID: r.ActorID, Final: r.Final, Dies: r.Dies}
	}
	character := func(c characterResultRecord) service.CharacterResult {
		cr := service.CharacterResult{
			TargetID: c.TargetID, ReactionID: c.ReactionID,
			ReactionKind: c.ReactionKind, ReactionTotal: c.ReactionTotal,
			ReactionStopsAttack: c.ReactionStopsAttack, AttackStopped: c.AttackStopped,
			Avoided: c.Avoided, Defended: c.Defended,
			Hit: service.RollOutcome(c.Hit), Dodge: service.RollOutcome(c.Dodge),
			Defense: service.RollOutcome(c.Defense),
			Ladder: service.LadderOutcome{
				Rung: service.LadderRung(c.Ladder.Rung), Margin: c.Ladder.Margin,
				Difference: c.Ladder.Difference,
			},
			DamageDice: c.DamageDice, RawDamage: c.RawDamage,
			DefenseApplied: c.DefenseApplied, EffectiveDamage: c.EffectiveDamage,
			CriticalDamage: c.CriticalDamage, Dies: c.Dies,
		}
		if g := c.Grab; g != nil {
			cr.Grab = &service.GrabOutcome{
				Contact: g.Contact, Held: g.Held, ApplyRestraint: g.ApplyRestraint,
				AlreadyRestrained: g.AlreadyRestrained, Vetoed: g.Vetoed, ResistanceSkill: g.ResistanceSkill,
				Grab: service.RollOutcome(g.Grab), Resistance: service.RollOutcome(g.Resistance), Defense: service.RollOutcome(g.Defense),
			}
		}
		if r := c.Returned; r != nil {
			cr.Returned = &service.ReturnedDamage{Raw: r.Raw, Defense: service.RollOutcome(r.Defense), Final: r.Final}
		}
		if c.Escape != nil {
			cr.Escape = &service.EscapeResult{
				MovePassed: c.Escape.MovePassed, DodgePassed: c.Escape.DodgePassed,
				Escaped: c.Escape.Escaped, Landing: copyPosition(c.Escape.Landing),
			}
		}
		for _, m := range c.Payouts {
			cr.Payouts = append(cr.Payouts, match.Modifier{
				Amount: m.Amount, Bias: m.Bias, Applies: match.Dimension(m.Applies),
				Source: match.Source(m.Source), Against: match.ScopeFrom(m.AgainstKind, m.AgainstID),
				ExpiresAt: match.Lifetime(m.ExpiresAt), Reason: m.Reason,
			})
		}
		return cr
	}
	out.Return = toReturn(rec.Return)
	for _, cr := range rec.Characters {
		out.CharacterResults = append(out.CharacterResults, character(cr))
	}
	for _, strike := range rec.Counterattacks {
		out.Counterattacks = append(out.Counterattacks, service.CounterattackResult{ActionID: strike.ActionID, ActorID: strike.ActorID, Result: character(strike.Result), Return: toReturn(strike.Return)})
	}
	for _, e := range rec.Errors {
		out.Errors = append(out.Errors, service.ResolutionError{
			Subject: e.Subject, Kind: service.ResolutionErrorKind(e.Kind), Detail: e.Detail,
		})
	}
	for _, wr := range rec.WallResults {
		wall := mapentity.WallSegment{ID: wr.WallID}
		if wr.HiddenSecretDoor {
			wall.WallType = mapentity.WallTypeSecretDoor // unrevealed: ProjectResolution withholds it
		}
		out.WallResults = append(out.WallResults, service.WallResult{
			UpdatedWall:     wall,
			EffectiveDamage: wr.EffectiveDamage,
			ReboundDamage:   wr.ReboundDamage,
			Kind:            service.WallResultKind(wr.Kind),
			Failure:         wr.Failure,
		})
	}
	return out
}

// decodeTurnViews recupera quem viu os pousos e quais reações ficaram suspensas.
func decodeTurnViews(raw []byte) (map[uuid.UUID]map[uuid.UUID]masteraction.View, map[uuid.UUID]bool) {
	if len(raw) == 0 {
		return nil, nil
	}
	var rec resolutionRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, nil
	}
	var out map[uuid.UUID]map[uuid.UUID]masteraction.View
	for _, strike := range rec.Counterattacks {
		rec.Characters = append(rec.Characters, strike.Result)
	}
	for _, c := range rec.Characters {
		if c.Escape == nil || c.Escape.LandingViews == nil {
			continue
		}
		if out == nil {
			out = map[uuid.UUID]map[uuid.UUID]masteraction.View{}
		}
		out[c.TargetID] = c.Escape.LandingViews
	}
	return out, rec.Suspended
}

// copyPosition copies a grid position so the record and the resolution never share one.
func copyPosition(p *[3]int) *[3]int {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}
