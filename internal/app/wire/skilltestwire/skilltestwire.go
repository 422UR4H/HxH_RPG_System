// Package skilltestwire é a forma de um lote de testes de perícia no fio, a mesma para a sala (WS,
// skill_test_batch_updated) e para o histórico (REST, skillTestBatch): os dois projetam o mesmo
// lote por leitor, e duas cópias do mapeamento divergiriam. O corte por modo de mostrar continua
// no domínio (skilltest.ViewFor); aqui só se escreve o que ele deixou passar.
package skilltestwire

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/statuswire"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Subject é o que o teste mede: skill OU attribute (os nomes do enum, ex.:
// "Acrobatics", "Resilience"); face só com a perícia Tact.
type Subject struct {
	Skill     string `json:"skill,omitempty"`
	Attribute string `json:"attribute,omitempty"`
	Face      string `json:"face,omitempty"`
}

// FailureStatus é um status que a falha aplica: o mesmo formato do
// apply_status_effect, sem characterIds e sem actionId.
type FailureStatus struct {
	Kind       string                 `json:"kind"`
	Sense      string                 `json:"sense,omitempty"`
	Aptitude   string                 `json:"aptitude,omitempty"`
	Params     statuswire.Params      `json:"params"`
	Alias      string                 `json:"alias,omitempty"`
	Visibility *statuswire.Visibility `json:"visibility,omitempty"`
	// BringAlong é o "traz junto" do apply_status_effect (ex.: {"prone": false}); ausente = tudo.
	BringAlong map[string]bool `json:"bringAlong,omitempty"`
}

// PlayerBatch é o lote como um jogador o vê: só os testes de que ele é leitor.
type PlayerBatch struct {
	ID          uuid.UUID    `json:"id"`
	DisplayMode string       `json:"displayMode"`
	CreatedAt   time.Time    `json:"createdAt"`
	ConcludedAt *time.Time   `json:"concludedAt,omitempty"`
	Tests       []PlayerTest `json:"tests"`
}

// PlayerTest é o skilltest.CheckView no fio: campo ausente = o leitor não o vê.
// autoFailedBy só vem numa falha automática, com os tipos de status que o leitor vê; vazio = um
// status que ele não conhece.
type PlayerTest struct {
	ID              uuid.UUID `json:"id"`
	CharacterID     uuid.UUID `json:"characterId"`
	Subject         Subject   `json:"subject"`
	State           string    `json:"state"`
	Producer        string    `json:"producer,omitempty"`
	Difficulty      *int      `json:"difficulty,omitempty"`
	Total           *int      `json:"total,omitempty"`
	Dice            []int     `json:"dice,omitempty"`
	Critical        bool      `json:"critical,omitempty"`
	CriticalFailure bool      `json:"criticalFailure,omitempty"`
	AutoFailed      bool      `json:"autoFailed,omitempty"`
	AutoFailedBy    *[]string `json:"autoFailedBy,omitempty"`
	Passed          *bool     `json:"passed,omitempty"`
	Margin          *int      `json:"margin,omitempty"`
	SwapTo          *Subject  `json:"swapTo,omitempty"`
	// Against é o efeito de status contra o qual o teste é (a corrente contra um status, o teste
	// automático); ausente = contra nenhum. Vai a todo leitor do teste.
	Against *uuid.UUID `json:"against,omitempty"`
}

// MasterBatch é o lote inteiro, como o mestre o vê.
type MasterBatch struct {
	ID          uuid.UUID    `json:"id"`
	DisplayMode string       `json:"displayMode"`
	Public      bool         `json:"public"`
	Passive     bool         `json:"passive"`
	CreatedAt   time.Time    `json:"createdAt"`
	ConcludedAt *time.Time   `json:"concludedAt,omitempty"`
	RollMissing *bool        `json:"rollMissing,omitempty"`
	Tests       []MasterTest `json:"tests"`
}

// MasterTest é um teste inteiro, como o mestre o vê.
type MasterTest struct {
	ID           uuid.UUID      `json:"id"`
	CharacterID  uuid.UUID      `json:"characterId"`
	Subject      Subject        `json:"subject"`
	State        string         `json:"state"`
	Producer     string         `json:"producer,omitempty"`
	Difficulty   DifficultyView `json:"difficulty"`
	Bias         int            `json:"bias"`
	Modifier     int            `json:"modifier"`
	Failure      *FailureView   `json:"failure,omitempty"`
	SwapTo       *Subject       `json:"swapTo,omitempty"`
	Outcome      *Outcome       `json:"outcome,omitempty"`
	Passed       *bool          `json:"passed,omitempty"`
	Margin       *int           `json:"margin,omitempty"`
	AutoFailedBy *[]string      `json:"autoFailedBy,omitempty"`
	Consequence  *Consequence   `json:"consequence,omitempty"`
	ResolvedAt   *time.Time     `json:"resolvedAt,omitempty"`
	// Against: como no PlayerTest.
	Against *uuid.UUID `json:"against,omitempty"`
}

// DifficultyView é a CD como o mestre a vê: value é a CD valendo (a soma, na rolada);
// dice e rolled só numa CD rolada.
type DifficultyView struct {
	Value  int   `json:"value"`
	Dice   []int `json:"dice,omitempty"`
	Rolled []int `json:"rolled,omitempty"`
}

// DamageView é o dano da falha como o mestre o vê (dados já rolados no pedido).
type DamageView struct {
	Value         int   `json:"value"`
	Dice          []int `json:"dice,omitempty"`
	Rolled        []int `json:"rolled,omitempty"`
	Defendable    bool  `json:"defendable"`
	HalfOnSuccess bool  `json:"halfOnSuccess"`
}

// FailureView é o que a falha causa, como o mestre pediu.
type FailureView struct {
	Statuses []FailureStatus `json:"statuses,omitempty"`
	Damage   *DamageView     `json:"damage,omitempty"`
}

// Outcome é a rolagem inteira (service.RollOutcome no fio).
type Outcome struct {
	SkillValue      int   `json:"skillValue"`
	Dice            []int `json:"dice"`
	Rolled          []int `json:"rolled,omitempty"`
	DiceTotal       int   `json:"diceTotal"`
	Bias            int   `json:"bias"`
	Modifier        int   `json:"modifier"`
	Passive         bool  `json:"passive"`
	Total           int   `json:"total"`
	Critical        bool  `json:"critical"`
	CriticalFailure bool  `json:"criticalFailure"`
	AutoFailed      bool  `json:"autoFailed"`
}

// Consequence é o que a falha de fato causou.
type Consequence struct {
	Applied []uuid.UUID       `json:"applied,omitempty"`
	Skipped []string          `json:"skipped,omitempty"`
	Damage  *DamageResultView `json:"damage,omitempty"`
	Died    bool              `json:"died,omitempty"`
}

// DamageResultView é o dano aplicado: bruto, defesa, final e o HP que ficou.
type DamageResultView struct {
	Raw         int      `json:"raw"`
	Defense     int      `json:"defense"`
	Final       int      `json:"final"`
	NewHP       int      `json:"newHp"`
	DefenseRoll *Outcome `json:"defenseRoll,omitempty"`
}

// SubjectOf é o assunto do teste no fio.
func SubjectOf(s skilltest.Subject) Subject {
	return Subject{Skill: string(s.Skill), Attribute: string(s.Attribute), Face: string(s.Face)}
}

// SidesOf são os lados dos dados; nil quando não há dado.
func SidesOf(dice []enum.DieSides) []int {
	if len(dice) == 0 {
		return nil
	}
	out := make([]int, 0, len(dice))
	for _, d := range dice {
		out = append(out, int(d))
	}
	return out
}

// OutcomeOf é a rolagem inteira no fio; nil quando não rolou.
func OutcomeOf(o *service.RollOutcome) *Outcome {
	if o == nil {
		return nil
	}
	dice := append([]int{}, o.Dice...)
	return &Outcome{
		SkillValue: o.SkillValue, Dice: dice, Rolled: append([]int(nil), o.Rolled...), DiceTotal: o.DiceTotal,
		Bias: o.Bias, Modifier: o.Modifier, Passive: o.Passive, Total: o.Total,
		Critical: o.IsCritical, CriticalFailure: o.IsCriticalFailure, AutoFailed: o.AutoFailed,
	}
}

// DraftOf é um status da falha no formato do pedido (o inverso do parse do apply_status_effect).
func DraftOf(d statuseffect.Draft) FailureStatus {
	p := FailureStatus{
		Kind: string(d.Kind), Sense: string(d.Sense), Aptitude: string(d.Aptitude), Alias: d.Alias,
	}
	in := d.Params
	p.Params = statuswire.Params{
		Level: string(in.Level), Points: in.Points, Intensity: in.Intensity, Penalty: in.Penalty,
		Disadvantage: in.Disadvantage, Conduct: in.Conduct, Irresistible: in.Irresistible,
		ControllerID: in.ControllerID, By: string(in.RestrainedBy), HolderID: in.HolderID,
		DifficultyDisplayMode: string(in.DisplayMode), Exit: string(in.Exit),
	}
	if in.RecoveryTest != nil {
		p.Params.RecoveryTest = statuswire.RecoveryTestOf(*in.RecoveryTest)
	}
	if len(in.InjuryLevels) > 0 {
		p.Params.InjuryLevels = make(map[string]int, len(in.InjuryLevels))
		for dm, n := range in.InjuryLevels {
			p.Params.InjuryLevels[string(dm)] = n
		}
	}
	// A CD como o mestre a pediu (número ou dados): a da falha só rola quando a falha vale.
	if dc := in.Difficulty; dc != nil {
		p.Params.Difficulty = &statuswire.Difficulty{Value: dc.Value, Dice: append([]int(nil), dc.Dice...)}
	}
	if len(d.BringAlong) > 0 {
		p.BringAlong = make(map[string]bool, len(d.BringAlong))
		for k, v := range d.BringAlong {
			p.BringAlong[string(k)] = v
		}
	}
	for _, dm := range in.Domains {
		p.Params.Domains = append(p.Params.Domains, string(dm))
	}
	if len(in.Injuries) > 0 {
		p.Params.Injuries = make(map[string]string, len(in.Injuries))
		for dm, l := range in.Injuries {
			p.Params.Injuries[string(dm)] = string(l)
		}
	}
	for _, f := range in.Faces {
		p.Params.Faces = append(p.Params.Faces, string(f))
	}
	if d.Audience != nil {
		v := statuswire.VisibilityOf(d.Audience)
		p.Visibility = &v
	}
	return p
}

// MasterBatchOf é o lote inteiro, como o mestre o vê.
func MasterBatchOf(b *skilltest.Batch) MasterBatch {
	out := MasterBatch{
		ID: b.ID, DisplayMode: string(b.Display), Public: b.Public, Passive: b.Passive,
		CreatedAt: b.CreatedAt, ConcludedAt: b.ConcludedAt, RollMissing: b.RollMissing,
		Tests: make([]MasterTest, 0, len(b.Checks)),
	}
	for _, c := range b.Checks {
		out.Tests = append(out.Tests, MasterTestOf(c))
	}
	return out
}

// MasterTestOf é um teste inteiro, como o mestre o vê (de lote ou de corrente).
func MasterTestOf(c *skilltest.Check) MasterTest {
	t := MasterTest{
		ID: c.ID, CharacterID: c.CharacterID, Subject: SubjectOf(c.Subject),
		State: string(c.State), Producer: string(c.Producer),
		Difficulty: DifficultyView{
			Value: c.Difficulty.Value, Dice: SidesOf(c.Difficulty.Dice),
			Rolled: append([]int(nil), c.Difficulty.Rolled...),
		},
		Bias: c.Condition.Bias, Modifier: c.Condition.Modifier,
		Outcome: OutcomeOf(c.Outcome), ResolvedAt: c.ResolvedAt, Against: cloneID(c.Against),
	}
	if len(c.Failure.Statuses) > 0 || c.Failure.Damage != nil {
		fv := &FailureView{}
		for _, d := range c.Failure.Statuses {
			fv.Statuses = append(fv.Statuses, DraftOf(d))
		}
		if dm := c.Failure.Damage; dm != nil {
			fv.Damage = &DamageView{
				Value: dm.Fixed, Dice: SidesOf(dm.Dice), Rolled: append([]int(nil), dm.Rolled...),
				Defendable: dm.Defendable, HalfOnSuccess: dm.HalfOnSuccess,
			}
		}
		t.Failure = fv
	}
	if c.SwapTo != nil {
		s := SubjectOf(*c.SwapTo)
		t.SwapTo = &s
	}
	// Sem CD (teste de corrente) não há "passou": só o total.
	if c.Resolved() && !c.NoDifficulty {
		passed := c.Passed()
		t.Passed = &passed
		if m, ok := c.Margin(); ok {
			t.Margin = &m
		}
	}
	if c.Outcome != nil && c.Outcome.AutoFailed {
		kinds := make([]string, 0, len(c.AutoFailKinds))
		for _, k := range c.AutoFailKinds {
			kinds = append(kinds, string(k))
		}
		t.AutoFailedBy = &kinds
	}
	if cons := c.Consequence; cons != nil {
		cp := &Consequence{Applied: append([]uuid.UUID(nil), cons.Applied...), Died: cons.Died}
		for _, k := range cons.Skipped {
			cp.Skipped = append(cp.Skipped, string(k))
		}
		if d := cons.Damage; d != nil {
			cp.Damage = &DamageResultView{
				Raw: d.Raw, Defense: d.Defense, Final: d.Final, NewHP: d.NewHP,
				DefenseRoll: OutcomeOf(d.DefenseRoll),
			}
		}
		t.Consequence = cp
	}
	return t
}

// PlayerBatchHeader é o lote de um jogador ainda sem testes: o chamador junta cada teste que o
// leitor vê (PlayerTestOf), e só manda o lote se sobrou algum.
func PlayerBatchHeader(b *skilltest.Batch) PlayerBatch {
	return PlayerBatch{
		ID: b.ID, DisplayMode: string(b.Display), CreatedAt: b.CreatedAt, ConcludedAt: b.ConcludedAt,
		Tests: []PlayerTest{},
	}
}

// PlayerTestOf é o teste que o leitor vê (skilltest.ViewFor). autoFailedBy são os tipos de status
// da falha automática que o leitor conhece (nunca nil; vazio = um status que ele não conhece);
// só entra quando o teste falhou automaticamente.
func PlayerTestOf(v skilltest.CheckView, autoFailedBy []string) PlayerTest {
	t := PlayerTest{
		ID: v.ID, CharacterID: v.CharacterID, Subject: SubjectOf(v.Subject),
		State: string(v.State), Producer: string(v.Producer),
		Difficulty: v.Difficulty, Total: v.Total, Dice: v.Dice,
		Critical: v.Critical, CriticalFailure: v.CriticalFailure, AutoFailed: v.AutoFailed,
		Passed: v.Passed, Margin: v.Margin, Against: cloneID(v.Against),
	}
	if v.SwapTo != nil {
		s := SubjectOf(*v.SwapTo)
		t.SwapTo = &s
	}
	if v.AutoFailed {
		if autoFailedBy == nil {
			autoFailedBy = []string{}
		}
		t.AutoFailedBy = &autoFailedBy
	}
	return t
}

func cloneID(p *uuid.UUID) *uuid.UUID {
	if p == nil {
		return nil
	}
	id := *p
	return &id
}

// AutomaticMasterTest é um teste automático (E9) como o mestre o lê no automatic_tests e no
// histórico: o MasterTest mais a leva.
type AutomaticMasterTest struct {
	MasterTest
	AutomaticExtras
}

// AutomaticPlayerTest é um teste automático como um leitor o lê: o PlayerTest (o corte do
// ViewFor no modo afterRoll) mais a leva.
type AutomaticPlayerTest struct {
	PlayerTest
	AutomaticExtras
}

// AutomaticExtras é o que todo leitor de um teste automático recebe além do teste: o modo
// (sempre afterRoll), se está sem CD, a origem (sempre automatic), a causa, o turno (só hit), o
// lote (só skillTest) e a sobra (só quando vale, na cobrança do round disputado).
type AutomaticExtras struct {
	Display      string     `json:"display"`
	NoDifficulty bool       `json:"noDifficulty,omitempty"`
	Origin       string     `json:"origin"`
	Cause        string     `json:"cause"`
	TurnID       *uuid.UUID `json:"turnId,omitempty"`
	BatchID      *uuid.UUID `json:"batchId,omitempty"`
	Leftover     *int       `json:"leftover,omitempty"`
}

// AutomaticExtrasOf é a leva do teste. turnID é o turno que fechou (só para cause hit: o Check
// não o guarda; quem chama o sabe).
func AutomaticExtrasOf(c *skilltest.Check, turnID uuid.UUID) AutomaticExtras {
	x := AutomaticExtras{
		Display: string(skilltest.DisplayAfterRoll), NoDifficulty: c.NoDifficulty,
		Origin: string(skilltest.OriginAutomatic), Cause: string(c.Cause),
	}
	if c.Cause == skilltest.CauseHit && turnID != uuid.Nil {
		id := turnID
		x.TurnID = &id
	}
	if c.Cause == skilltest.CauseSkillTest && c.Origin.BatchID != uuid.Nil {
		id := c.Origin.BatchID
		x.BatchID = &id
	}
	if c.Leftover > 0 {
		n := c.Leftover
		x.Leftover = &n
	}
	return x
}

// AutomaticMasterTestOf é o teste automático inteiro, como o mestre o lê.
func AutomaticMasterTestOf(c *skilltest.Check, turnID uuid.UUID) AutomaticMasterTest {
	return AutomaticMasterTest{MasterTest: MasterTestOf(c), AutomaticExtras: AutomaticExtrasOf(c, turnID)}
}

// AutomaticPlayerTestOf é o teste automático como um leitor o lê (já cortado por ViewFor no
// modo afterRoll); autoFailedBy como no PlayerTestOf.
func AutomaticPlayerTestOf(c *skilltest.Check, v skilltest.CheckView, autoFailedBy []string, turnID uuid.UUID) AutomaticPlayerTest {
	return AutomaticPlayerTest{PlayerTest: PlayerTestOf(v, autoFailedBy), AutomaticExtras: AutomaticExtrasOf(c, turnID)}
}
