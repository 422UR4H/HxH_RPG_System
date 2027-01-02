// internal/gateway/pg/skilltest/codec.go
package pgskilltest

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Formato de armazenamento do lote e do teste (JSON camelCase, tags próprias): o domínio não
// carrega tags e o que está no banco não muda quando um campo do domínio é renomeado. Listas
// vazias voltam como nil (o domínio não distingue as duas); a exceção é a audiência de um
// rascunho de status, onde [] (só o mestre) é diferente de ausente (padrão do tipo).

type batchBody struct {
	Display     string     `json:"display"`
	Public      bool       `json:"public"`
	Passive     bool       `json:"passive"`
	MasterID    uuid.UUID  `json:"masterId"`
	CreatedAt   time.Time  `json:"createdAt"`
	ConcludedAt *time.Time `json:"concludedAt,omitempty"`
	RollMissing *bool      `json:"rollMissing,omitempty"`
	Version     int        `json:"version"`
}

type subjectBody struct {
	Skill     string `json:"skill,omitempty"`
	Attribute string `json:"attribute,omitempty"`
	Face      string `json:"face,omitempty"`
}

type difficultyBody struct {
	Value  int   `json:"value"`
	Dice   []int `json:"dice,omitempty"`
	Rolled []int `json:"rolled,omitempty"`
}

// damageBody não tem mais halfOnSuccess (dono, 2026-12-22); a migração 20261223000000 tirou a
// chave das linhas gravadas, e uma linha que ainda a tenha decodifica igual (chave ignorada).
type damageBody struct {
	Fixed      int   `json:"fixed,omitempty"`
	Dice       []int `json:"dice,omitempty"`
	Rolled     []int `json:"rolled,omitempty"`
	Defendable bool  `json:"defendable,omitempty"`
}

type coldDraft struct {
	Mode            string `json:"mode"`
	IntervalSeconds int    `json:"intervalSeconds,omitempty"`
	Bar             int    `json:"bar"`
	Step            int    `json:"step"`
}

type paramsBody struct {
	Cold         *coldDraft        `json:"cold,omitempty"`
	Domains      []string          `json:"domains,omitempty"`
	Injuries     map[string]string `json:"injuries,omitempty"`
	Level        string            `json:"level,omitempty"`
	Faces        []string          `json:"faces,omitempty"`
	Points       *int              `json:"points,omitempty"`
	Intensity    *int              `json:"intensity,omitempty"`
	Penalty      *int              `json:"penalty,omitempty"`
	Disadvantage *int              `json:"disadvantage,omitempty"`
	Conduct      string            `json:"conduct,omitempty"`
	Irresistible *bool             `json:"irresistible,omitempty"`
	ControllerID *uuid.UUID        `json:"controllerId,omitempty"`
	By           string            `json:"by,omitempty"`
	HolderID     *uuid.UUID        `json:"holderId,omitempty"`
	// Difficulty é a CD do Preso por coisa. Com rolled, é a CD já rolada (RolledDifficulty) e os
	// dice dizem também como o mestre a pediu; sem rolled e com dice, é o pedido ainda não rolado;
	// só value é a CD por número (pedida e resolvida são a mesma).
	Difficulty  *difficultyBody `json:"difficulty,omitempty"`
	DisplayMode string          `json:"difficultyDisplayMode,omitempty"`
	// Fase 3, PR 2 (sem reserva: o rascunho não a tem). Ausentes leem como antes.
	Exit         string         `json:"exit,omitempty"`
	RecoveryTest *subjectBody   `json:"recoveryTest,omitempty"`
	InjuryLevels map[string]int `json:"injuryLevels,omitempty"`
}

type audienceBody struct {
	Everyone bool         `json:"everyone,omitempty"`
	Owner    bool         `json:"owner,omitempty"`
	Players  *[]uuid.UUID `json:"players,omitempty"`
}

type draftBody struct {
	Kind     string        `json:"kind"`
	Sense    string        `json:"sense,omitempty"`
	Aptitude string        `json:"aptitude,omitempty"`
	Params   paramsBody    `json:"params"`
	Alias    string        `json:"alias,omitempty"`
	Audience *audienceBody `json:"audience,omitempty"`
	// BringAlong: o que o status traz junto (kind → bool); ausente = traz tudo.
	BringAlong map[string]bool `json:"bringAlong,omitempty"`
}

type failureBody struct {
	Statuses []draftBody `json:"statuses,omitempty"`
	Damage   *damageBody `json:"damage,omitempty"`
}

type outcomeBody struct {
	SkillName         string `json:"skillName"`
	SkillValue        int    `json:"skillValue"`
	Dice              []int  `json:"dice,omitempty"`
	DiceTotal         int    `json:"diceTotal"`
	Bias              int    `json:"bias"`
	Modifier          int    `json:"modifier"`
	Passive           bool   `json:"passive,omitempty"`
	Total             int    `json:"total"`
	IsCritical        bool   `json:"isCritical,omitempty"`
	IsCriticalFailure bool   `json:"isCriticalFailure,omitempty"`
	Rolled            []int  `json:"rolled,omitempty"`
	AutoFailed        bool   `json:"autoFailed,omitempty"`
}

type damageResultBody struct {
	Raw         int          `json:"raw"`
	Defense     int          `json:"defense"`
	Final       int          `json:"final"`
	NewHP       int          `json:"newHp"`
	DefenseRoll *outcomeBody `json:"defenseRoll,omitempty"`
}

type consequenceBody struct {
	Applied []uuid.UUID       `json:"applied,omitempty"`
	Skipped []string          `json:"skipped,omitempty"`
	Damage  *damageResultBody `json:"damage,omitempty"`
	Died    bool              `json:"died,omitempty"`
}

type holdBody struct {
	HolderID    uuid.UUID   `json:"holderId"`
	Grab        outcomeBody `json:"grab"`
	Tied        bool        `json:"tied,omitempty"`
	Unavailable bool        `json:"unavailable,omitempty"`
}

type checkBody struct {
	Hold          *holdBody        `json:"hold,omitempty"`
	OriginKind    string           `json:"originKind"`
	OriginBatchID uuid.UUID        `json:"originBatchId"`
	Subject       subjectBody      `json:"subject"`
	Difficulty    difficultyBody   `json:"difficulty"`
	Bias          int              `json:"bias,omitempty"`
	Modifier      int              `json:"modifier,omitempty"`
	Description   string           `json:"description,omitempty"`
	Failure       failureBody      `json:"failure"`
	Primary       []int            `json:"primary,omitempty"`
	Extra         []int            `json:"extra,omitempty"`
	Producer      string           `json:"producer"`
	State         string           `json:"state"`
	SwapTo        *subjectBody     `json:"swapTo,omitempty"`
	Outcome       *outcomeBody     `json:"outcome,omitempty"`
	AutoFailKinds []string         `json:"autoFailKinds,omitempty"`
	Consequence   *consequenceBody `json:"consequence,omitempty"`
	ResolvedAt    *time.Time       `json:"resolvedAt,omitempty"`

	AutoFailEffectIDs []uuid.UUID `json:"autoFailEffectIds,omitempty"`

	// Campos do teste de corrente (zeros num teste de lote, por isso omitempty).
	NoDifficulty   bool   `json:"noDifficulty,omitempty"`
	Display        string `json:"display,omitempty"`
	Public         bool   `json:"public,omitempty"`
	Bonus          int    `json:"bonus,omitempty"`
	BreaksOverride *bool  `json:"breaksOverride,omitempty"`
	Breaks         bool   `json:"breaks,omitempty"`

	ChargePoints    int `json:"chargePoints,omitempty"`
	ChargeBonus     int `json:"chargeBonus,omitempty"`
	ChargeShortfall int `json:"chargeShortfall,omitempty"`
	StrikeSpeed     int `json:"strikeSpeed,omitempty"`

	// Fase 3, PR 2: contra qual efeito (corrente ou automático), a leva e a sobra do automático.
	Against  *uuid.UUID `json:"against,omitempty"`
	Cause    string     `json:"cause,omitempty"`
	Leftover int        `json:"leftover,omitempty"`
}

// stepBody é um passo de actions.chain.
type stepBody struct {
	Kind   string     `json:"kind"`
	TestID *uuid.UUID `json:"testId,omitempty"`
}

func encodeSteps(steps []skilltest.Step) ([]byte, error) {
	body := make([]stepBody, 0, len(steps))
	for _, st := range steps {
		sb := stepBody{Kind: string(st.Kind)}
		if st.TestID != uuid.Nil {
			id := st.TestID
			sb.TestID = &id
		}
		body = append(body, sb)
	}
	return json.Marshal(body)
}

func decodeSteps(raw []byte) ([]skilltest.Step, error) {
	var body []stepBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	var out []skilltest.Step
	for _, sb := range body {
		st := skilltest.Step{Kind: skilltest.StepKind(sb.Kind)}
		if sb.TestID != nil {
			st.TestID = *sb.TestID
		}
		out = append(out, st)
	}
	return out, nil
}

func encodeBatch(b skilltest.Batch) ([]byte, error) {
	return json.Marshal(batchBody{
		Display: string(b.Display), Public: b.Public, Passive: b.Passive, MasterID: b.MasterID,
		CreatedAt: b.CreatedAt.UTC(), ConcludedAt: utcPtr(b.ConcludedAt), RollMissing: b.RollMissing,
		Version: b.Version,
	})
}

// decodeBatch preenche a configuração do lote; os ids vêm das colunas.
func decodeBatch(raw []byte, b *skilltest.Batch) error {
	var body batchBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	b.Display, b.Public, b.Passive, b.MasterID = skilltest.DisplayMode(body.Display), body.Public, body.Passive, body.MasterID
	b.CreatedAt, b.ConcludedAt, b.RollMissing, b.Version = body.CreatedAt.UTC(), utcPtr(body.ConcludedAt), body.RollMissing, body.Version
	return nil
}

func encodeCheck(c *skilltest.Check) ([]byte, error) {
	body := checkBody{
		OriginKind: string(c.Origin.Kind), OriginBatchID: c.Origin.BatchID,
		Subject: encodeSubject(c.Subject),
		Difficulty: difficultyBody{
			Value: c.Difficulty.Value, Dice: encodeDice(c.Difficulty.Dice), Rolled: nilIfEmpty(c.Difficulty.Rolled),
		},
		Bias: c.Condition.Bias, Modifier: c.Condition.Modifier, Description: c.Condition.Description,
		Failure: failureBody{Damage: encodeDamage(c.Failure.Damage)},
		Primary: nilIfEmpty(c.Attempts.Primary), Extra: nilIfEmpty(c.Attempts.Extra),
		Producer: string(c.Producer), State: string(c.State),
		Outcome: encodeOutcome(c.Outcome), Consequence: encodeConsequence(c.Consequence),
		ResolvedAt: utcPtr(c.ResolvedAt), AutoFailEffectIDs: c.AutoFailEffectIDs,
		NoDifficulty: c.NoDifficulty, Display: string(c.Display), Public: c.Public, Bonus: c.Bonus,
		BreaksOverride: c.BreaksOverride, Breaks: c.Breaks,
		ChargePoints: c.ChargePoints, ChargeBonus: c.ChargeBonus,
		ChargeShortfall: c.ChargeShortfall, StrikeSpeed: c.StrikeSpeed,
		Against: c.Against, Cause: string(c.Cause), Leftover: c.Leftover,
	}
	if h := c.Hold; h != nil {
		body.Hold = &holdBody{
			HolderID: h.HolderID, Grab: *encodeOutcome(&h.Grab),
			Tied: h.Tied, Unavailable: h.Unavailable,
		}
	}
	for _, d := range c.Failure.Statuses {
		body.Failure.Statuses = append(body.Failure.Statuses, encodeDraft(d))
	}
	if c.SwapTo != nil {
		s := encodeSubject(*c.SwapTo)
		body.SwapTo = &s
	}
	for _, k := range c.AutoFailKinds {
		body.AutoFailKinds = append(body.AutoFailKinds, string(k))
	}
	return json.Marshal(body)
}

// decodeCheck preenche o teste; id, personagem e viewers vêm das colunas e da tabela de viewers.
func decodeCheck(raw []byte, c *skilltest.Check) error {
	var body checkBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	c.Origin = skilltest.Origin{Kind: skilltest.OriginKind(body.OriginKind), BatchID: body.OriginBatchID}
	c.Subject = decodeSubject(body.Subject)
	c.Difficulty = skilltest.Difficulty{
		Value: body.Difficulty.Value, Dice: decodeDice(body.Difficulty.Dice), Rolled: body.Difficulty.Rolled,
	}
	c.Condition = action.RollCondition{Bias: body.Bias, Modifier: body.Modifier, Description: body.Description}
	c.Failure = skilltest.Failure{Damage: decodeDamage(body.Failure.Damage)}
	for _, d := range body.Failure.Statuses {
		c.Failure.Statuses = append(c.Failure.Statuses, decodeDraft(d))
	}
	c.Attempts = action.RollAttempts{Primary: body.Primary, Extra: body.Extra}
	c.Producer, c.State = skilltest.Producer(body.Producer), skilltest.State(body.State)
	if body.SwapTo != nil {
		s := decodeSubject(*body.SwapTo)
		c.SwapTo = &s
	}
	c.Outcome = decodeOutcome(body.Outcome)
	c.AutoFailEffectIDs = body.AutoFailEffectIDs
	for _, k := range body.AutoFailKinds {
		c.AutoFailKinds = append(c.AutoFailKinds, statuseffect.Kind(k))
	}
	c.Consequence = decodeConsequence(body.Consequence)
	c.ResolvedAt = utcPtr(body.ResolvedAt)
	c.NoDifficulty, c.Display, c.Public = body.NoDifficulty, skilltest.DisplayMode(body.Display), body.Public
	c.Bonus, c.BreaksOverride, c.Breaks = body.Bonus, body.BreaksOverride, body.Breaks
	c.ChargePoints, c.ChargeBonus = body.ChargePoints, body.ChargeBonus
	c.ChargeShortfall, c.StrikeSpeed = body.ChargeShortfall, body.StrikeSpeed
	c.Against, c.Cause, c.Leftover = body.Against, skilltest.Cause(body.Cause), body.Leftover
	c.Hold = nil
	if h := body.Hold; h != nil {
		c.Hold = &skilltest.HoldContest{
			HolderID: h.HolderID, Grab: *decodeOutcome(&h.Grab),
			Tied: h.Tied, Unavailable: h.Unavailable,
		}
	}
	return nil
}

func encodeSubject(s skilltest.Subject) subjectBody {
	return subjectBody{Skill: string(s.Skill), Attribute: string(s.Attribute), Face: string(s.Face)}
}

func decodeSubject(b subjectBody) skilltest.Subject {
	return skilltest.Subject{
		Skill: enum.SkillName(b.Skill), Attribute: enum.AttributeName(b.Attribute),
		Face: statuseffect.TouchFace(b.Face),
	}
}

func encodeDice(d []enum.DieSides) []int {
	var out []int
	for _, s := range d {
		out = append(out, int(s))
	}
	return out
}

func decodeDice(d []int) []enum.DieSides {
	var out []enum.DieSides
	for _, s := range d {
		out = append(out, enum.DieSides(s))
	}
	return out
}

func encodeDamage(d *skilltest.Damage) *damageBody {
	if d == nil {
		return nil
	}
	return &damageBody{
		Fixed: d.Fixed, Dice: encodeDice(d.Dice), Rolled: nilIfEmpty(d.Rolled),
		Defendable: d.Defendable,
	}
}

func decodeDamage(b *damageBody) *skilltest.Damage {
	if b == nil {
		return nil
	}
	return &skilltest.Damage{
		Fixed: b.Fixed, Dice: decodeDice(b.Dice), Rolled: b.Rolled,
		Defendable: b.Defendable,
	}
}

func encodeDraft(d statuseffect.Draft) draftBody {
	p := d.Params
	pb := paramsBody{
		Level: string(p.Level), Points: p.Points, Intensity: p.Intensity, Penalty: p.Penalty,
		Disadvantage: p.Disadvantage, Conduct: p.Conduct, Irresistible: p.Irresistible,
		ControllerID: p.ControllerID, By: string(p.RestrainedBy), HolderID: p.HolderID,
		Difficulty: encodeDraftDifficulty(p), DisplayMode: string(p.DisplayMode),
		Exit: string(p.Exit),
	}
	if c := p.Cold; c != nil {
		pb.Cold = &coldDraft{Mode: c.Mode, IntervalSeconds: c.IntervalSeconds, Bar: c.Bar, Step: c.Step}
	}
	if rt := p.RecoveryTest; rt != nil {
		b := subjectBody{Skill: string(rt.Skill), Attribute: string(rt.Attribute), Face: string(rt.Face)}
		pb.RecoveryTest = &b
	}
	if len(p.InjuryLevels) > 0 {
		pb.InjuryLevels = make(map[string]int, len(p.InjuryLevels))
		for k, v := range p.InjuryLevels {
			pb.InjuryLevels[string(k)] = v
		}
	}
	for _, x := range p.Domains {
		pb.Domains = append(pb.Domains, string(x))
	}
	for _, f := range p.Faces {
		pb.Faces = append(pb.Faces, string(f))
	}
	if len(p.Injuries) > 0 {
		pb.Injuries = make(map[string]string, len(p.Injuries))
		for k, v := range p.Injuries {
			pb.Injuries[string(k)] = string(v)
		}
	}
	out := draftBody{
		Kind: string(d.Kind), Sense: string(d.Sense), Aptitude: string(d.Aptitude),
		Params: pb, Alias: d.Alias,
	}
	if d.BringAlong != nil {
		out.BringAlong = make(map[string]bool, len(d.BringAlong))
		for k, v := range d.BringAlong {
			out.BringAlong[string(k)] = v
		}
	}
	if a := d.Audience; a != nil {
		ab := audienceBody{Everyone: a.Everyone, Owner: a.Owner}
		if a.Players != nil {
			players := a.Players
			ab.Players = &players
		}
		out.Audience = &ab
	}
	return out
}

func decodeDraft(b draftBody) statuseffect.Draft {
	p := b.Params
	pi := statuseffect.ParamsInput{
		Level: statuseffect.SenseLevel(p.Level), Points: p.Points, Intensity: p.Intensity,
		Penalty: p.Penalty, Disadvantage: p.Disadvantage, Conduct: p.Conduct,
		Irresistible: p.Irresistible, ControllerID: p.ControllerID,
		RestrainedBy: statuseffect.Restraint(p.By), HolderID: p.HolderID,
		DisplayMode: statuseffect.DifficultyDisplay(p.DisplayMode),
		Exit:        statuseffect.Exit(p.Exit),
	}
	if c := p.Cold; c != nil {
		pi.Cold = &statuseffect.ColdState{Mode: c.Mode, IntervalSeconds: c.IntervalSeconds, Bar: c.Bar, Step: c.Step}
	}
	if rt := p.RecoveryTest; rt != nil {
		pi.RecoveryTest = &statuseffect.TestRef{
			Skill: enum.SkillName(rt.Skill), Attribute: enum.AttributeName(rt.Attribute),
			Face: statuseffect.TouchFace(rt.Face),
		}
	}
	if len(p.InjuryLevels) > 0 {
		pi.InjuryLevels = make(map[statuseffect.Domain]int, len(p.InjuryLevels))
		for k, v := range p.InjuryLevels {
			pi.InjuryLevels[statuseffect.Domain(k)] = v
		}
	}
	// Um Preso gravado sem "by" (antes da fase 3) é por coisa.
	if statuseffect.Kind(b.Kind) == statuseffect.KindRestrained && pi.RestrainedBy == "" {
		pi.RestrainedBy = statuseffect.RestraintThing
	}
	pi.Difficulty, pi.RolledDifficulty = decodeDraftDifficulty(p.Difficulty)
	for _, x := range p.Domains {
		pi.Domains = append(pi.Domains, statuseffect.Domain(x))
	}
	for _, f := range p.Faces {
		pi.Faces = append(pi.Faces, statuseffect.TouchFace(f))
	}
	if len(p.Injuries) > 0 {
		pi.Injuries = make(map[statuseffect.Domain]statuseffect.InjuryLevel, len(p.Injuries))
		for k, v := range p.Injuries {
			pi.Injuries[statuseffect.Domain(k)] = statuseffect.InjuryLevel(v)
		}
	}
	out := statuseffect.Draft{
		Kind: statuseffect.Kind(b.Kind), Sense: statuseffect.Sense(b.Sense),
		Aptitude: statuseffect.Aptitude(b.Aptitude), Params: pi, Alias: b.Alias,
	}
	if b.BringAlong != nil {
		out.BringAlong = make(map[statuseffect.Kind]bool, len(b.BringAlong))
		for k, v := range b.BringAlong {
			out.BringAlong[statuseffect.Kind(k)] = v
		}
	}
	if a := b.Audience; a != nil {
		aud := &statuseffect.Audience{Everyone: a.Everyone, Owner: a.Owner}
		if a.Players != nil {
			aud.Players = *a.Players
			if aud.Players == nil {
				aud.Players = []uuid.UUID{}
			}
		}
		out.Audience = aud
	}
	return out
}

func encodeOutcome(o *service.RollOutcome) *outcomeBody {
	if o == nil {
		return nil
	}
	return &outcomeBody{
		SkillName: o.SkillName, SkillValue: o.SkillValue, Dice: nilIfEmpty(o.Dice), DiceTotal: o.DiceTotal,
		Bias: o.Bias, Modifier: o.Modifier, Passive: o.Passive, Total: o.Total,
		IsCritical: o.IsCritical, IsCriticalFailure: o.IsCriticalFailure,
		Rolled: nilIfEmpty(o.Rolled), AutoFailed: o.AutoFailed,
	}
}

// decodeOutcome não restaura Short: o domínio o recalcula e nunca o grava.
func decodeOutcome(b *outcomeBody) *service.RollOutcome {
	if b == nil {
		return nil
	}
	return &service.RollOutcome{
		SkillName: b.SkillName, SkillValue: b.SkillValue, Dice: b.Dice, DiceTotal: b.DiceTotal,
		Bias: b.Bias, Modifier: b.Modifier, Passive: b.Passive, Total: b.Total,
		IsCritical: b.IsCritical, IsCriticalFailure: b.IsCriticalFailure,
		Rolled: b.Rolled, AutoFailed: b.AutoFailed,
	}
}

func encodeConsequence(c *skilltest.Consequence) *consequenceBody {
	if c == nil {
		return nil
	}
	out := &consequenceBody{Applied: nilIfEmpty(c.Applied), Died: c.Died}
	for _, k := range c.Skipped {
		out.Skipped = append(out.Skipped, string(k))
	}
	if d := c.Damage; d != nil {
		out.Damage = &damageResultBody{
			Raw: d.Raw, Defense: d.Defense, Final: d.Final, NewHP: d.NewHP,
			DefenseRoll: encodeOutcome(d.DefenseRoll),
		}
	}
	return out
}

func decodeConsequence(b *consequenceBody) *skilltest.Consequence {
	if b == nil {
		return nil
	}
	out := &skilltest.Consequence{Applied: b.Applied, Died: b.Died}
	for _, k := range b.Skipped {
		out.Skipped = append(out.Skipped, statuseffect.Kind(k))
	}
	if d := b.Damage; d != nil {
		out.Damage = &skilltest.DamageResult{
			Raw: d.Raw, Defense: d.Defense, Final: d.Final, NewHP: d.NewHP,
			DefenseRoll: decodeOutcome(d.DefenseRoll),
		}
	}
	return out
}

func nilIfEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// encodeDraftDifficulty grava a CD rolada, se houver; senão o pedido (número ou dados).
func encodeDraftDifficulty(p statuseffect.ParamsInput) *difficultyBody {
	if r := p.RolledDifficulty; r != nil {
		return &difficultyBody{Value: r.Value, Dice: nilIfEmpty(r.Dice), Rolled: nilIfEmpty(r.Rolled)}
	}
	in := p.Difficulty
	if in == nil {
		return nil
	}
	b := &difficultyBody{Dice: nilIfEmpty(in.Dice)}
	if in.Value != nil {
		b.Value = *in.Value
	}
	return b
}

// decodeDraftDifficulty refaz o pedido e a CD rolada (ver paramsBody.Difficulty). Uma CD por
// número volta com as duas: resolver um número é ele mesmo.
func decodeDraftDifficulty(b *difficultyBody) (*statuseffect.DifficultyInput, *statuseffect.Difficulty) {
	if b == nil {
		return nil, nil
	}
	if len(b.Dice) > 0 {
		in := &statuseffect.DifficultyInput{Dice: slices.Clone(b.Dice)}
		if len(b.Rolled) == 0 {
			return in, nil
		}
		return in, &statuseffect.Difficulty{Value: b.Value, Dice: b.Dice, Rolled: b.Rolled}
	}
	v := b.Value
	return &statuseffect.DifficultyInput{Value: &v}, &statuseffect.Difficulty{Value: b.Value}
}
