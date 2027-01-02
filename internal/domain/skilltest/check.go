package skilltest

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Difficulty é a CD do teste: um número, ou dados rolados pelo sistema no pedido.
type Difficulty struct {
	Value  int
	Dice   []enum.DieSides // não vazio = CD rolada
	Rolled []int           // as faces que caíram (só na rolada)
}

// Damage é o dano que a falha causa. Quem passa no teste não leva dano nenhum (dono, 2026-12-22).
type Damage struct {
	Fixed      int
	Dice       []enum.DieSides
	Rolled     []int
	Defendable bool
}

// Raw é o dano bruto: o fixo mais a soma dos dados que caíram.
func (d Damage) Raw() int {
	total := d.Fixed
	for _, r := range d.Rolled {
		total += r
	}
	return total
}

// Failure é o que a falha causa: status e/ou dano.
type Failure struct {
	Statuses []statuseffect.Draft
	Damage   *Damage
}

// Producer é quem produziu os dados do teste (D2): a fonte é trocável, o Derive não muda.
type Producer string

const (
	ProducerSystem Producer = "system"
	ProducerPlayer Producer = "player"
)

// State é onde o teste está.
type State string

const (
	StateAwaiting      State = "awaiting"
	StateRolled        State = "rolled"
	StateSwapRequested State = "swapRequested"
	StateNotRolled     State = "notRolled"
	// StateSkipped: o teste veio depois da queda da corrente e não aconteceu. Os dados ficam
	// guardados (o mestre pode desligar a marca e ele volta a valer), mas ninguém o vê.
	StateSkipped State = "skipped"
)

// OriginKind diz de onde o teste nasceu. A fase 3 acrescenta automatic.
type OriginKind string

const (
	OriginRequest  OriginKind = "request"
	OriginAction   OriginKind = "action"
	OriginReaction OriginKind = "reaction"
	OriginFeint    OriginKind = "feint" // o teste do alvo contra a finta
	// OriginAutomatic: rolado pelo sistema (E9). O contêiner é um só dos três: a linha do livro
	// de cobranças (TickID), a ação do golpe (ActionID) ou o lote da falha (BatchID).
	OriginAutomatic OriginKind = "automatic"
)

// Origin é o contêiner do teste: o pedido do mestre (o lote), a ação/reação dona ou, num teste
// automático, a cobrança.
type Origin struct {
	Kind     OriginKind
	BatchID  uuid.UUID
	ActionID uuid.UUID // a ação/reação dona; Nil num lote
	TickID   uuid.UUID // a cobrança (status_ticks) de um teste automático; Nil fora dela
}

// Viewer é um jogador que vê o teste, e desde quando (D3).
type Viewer struct {
	PlayerID  uuid.UUID
	GrantedAt time.Time
}

// DamageResult é o dano da falha já aplicado.
type DamageResult struct {
	Raw, Defense, Final, NewHP int
	DefenseRoll                *service.RollOutcome
}

// Consequence é o que a falha de fato causou.
type Consequence struct {
	Applied []uuid.UUID         // ids dos efeitos aplicados
	Skipped []statuseffect.Kind // já estavam no personagem (D6)
	Damage  *DamageResult
	Died    bool
	// Stun é o teste automático de Tenacidade contra o dano final (o atordoamento depois do dano,
	// E10; Origin = o lote, Cause "skillTest"); nil sem dano final ou com o Morto. Gravado à parte
	// (skill_tests de origem automática), não no corpo deste teste.
	Stun *Check
}

// Check é um teste de um personagem. O lote é só o primeiro contêiner dele (D1).
type Check struct {
	ChargePoints, ChargeBonus, ChargeShortfall, StrikeSpeed int

	Hold            *HoldContest
	ID, CharacterID uuid.UUID
	Origin          Origin
	Subject         Subject
	Difficulty      Difficulty
	Condition       action.RollCondition // viés + modificador do mestre
	Failure         Failure
	Attempts        action.RollAttempts
	Producer        Producer
	State           State
	SwapTo          *Subject             // pedido do jogador (só perícia ou atributo)
	PastSubjects    []Subject            // assuntos que o mestre trocou, com os mesmos dados; só em memória
	Outcome         *service.RollOutcome // nil até resolver
	AutoFailKinds   []statuseffect.Kind  // quem causou a falha automática
	Consequence     *Consequence
	Viewers         []Viewer
	ResolvedAt      *time.Time

	// Campos de teste fora de lote (corrente); zerados num teste de lote.
	NoDifficulty   bool        // o mestre ainda não deu a CD (§17.2)
	Display        DisplayMode // só fora de lote (no lote vale Batch.Display)
	Public         bool        // só fora de lote
	Bonus          int         // a margem que chegou a este teste (entra no total)
	BreaksOverride *bool       // a marca do mestre; nil = automático
	Breaks         bool        // resultado: este teste derrubou a corrente (Walk escreve)
	// ViewersFixed: só em memória (não é gravado). Os leitores já foram fixados pela sala (no
	// instante em que a corrente aconteceu, ou em que o teste foi acrescentado depois): mudar
	// "Público" ou o modo depois não tira nem dá linhas (a regra da fase 1, quem viu, viu).
	ViewersFixed bool

	// Against é o efeito de status contra o qual o teste é (a corrente contra um status, E12, ou
	// o efeito que pediu o teste automático, E9); nil = contra nenhum.
	Against *uuid.UUID
	// ThingRestraint é o Preso por coisa na disputa, antes de uma possível remoção.
	// Só em memória, até a sala fixar os leitores da CD. A lista vazia não dá acesso.
	ThingRestraint *statuseffect.Effect
	ThingViewers   []uuid.UUID
	// AgainstSettled: só em memória (não é gravado). O teste da corrente contra um status já
	// passou pelo instante em que a corrente aconteceu: pesou no efeito (ou não pesou, porque
	// foi pulado, não rolou ou o efeito já tinha saído). Nunca pesa duas vezes, e mudar a
	// corrente depois não o desfaz (E12).
	AgainstSettled bool
	// Cause é a leva de um teste automático (cause.go); "" num teste que não é automático.
	Cause Cause
	// Leftover é a sobra de uma recuperação que zerou os pontos na cobrança do round disputado
	// (E4); 0 = não vale.
	Leftover int
}

// OppositionViewers separa os leitores da oposição dos leitores do próprio teste.
func (c *Check) OppositionViewers() []uuid.UUID {
	if c.Hold != nil {
		return c.Hold.Viewers
	}
	return c.ThingViewers
}

// Resolved diz se o teste já tem desfecho: rolou ou ficou sem rolar.
func (c *Check) Resolved() bool {
	return c.State == StateRolled || c.State == StateNotRolled
}

// Passed diz se o teste passou: rolou, não falhou sozinho e o total atingiu a CD (igual passa, salvo na disputa para sair).
func (c *Check) Passed() bool {
	if c.NoDifficulty || c.State != StateRolled || c.Outcome == nil || c.Outcome.AutoFailed {
		return false
	}
	if c.Hold != nil {
		return !c.Hold.Unavailable && c.Outcome.Total > c.Difficulty.Value
	}
	return c.Outcome.Total >= c.Difficulty.Value
}

// Margin é o total menos a CD. Um teste sem resultado e a falha
// automática ao ler uma finta não têm diferença numérica.
func (c *Check) Margin() (int, bool) {
	if c.NoDifficulty || c.State != StateRolled || c.Outcome == nil || (c.Origin.Kind == OriginFeint && c.Outcome.AutoFailed) {
		return 0, false
	}
	return c.Outcome.Total - c.Difficulty.Value, true
}

// HoldContest fixa a oposição de quem segura no instante da tentativa de sair.
// Unavailable indica vínculo alterado ou nova tentativa impedida pelo empate.
type HoldContest struct {
	HolderID    uuid.UUID
	Grab        service.RollOutcome
	Tied        bool
	Unavailable bool
	Viewers     []uuid.UUID
	// Restraint é o Preso como estava na disputa, com a lista de quem o vê: decide Viewers. Só em
	// memória.
	Restraint *statuseffect.Effect
}
